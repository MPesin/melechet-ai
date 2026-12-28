package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"melechetai/internal/llm"
	"melechetai/internal/secure"
	"melechetai/internal/store"
)

// openaiStub stands in for OpenAI's API, as anthropicStub does for
// Anthropic's.
type openaiStub struct {
	*httptest.Server
	mu   sync.Mutex
	seen []string
	fail string // the code of a 429 that every answer gets
}

func newOpenAIStub(t *testing.T) *openaiStub {
	s := &openaiStub{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		s.mu.Lock()
		s.seen = append(s.seen, r.Method+" "+r.URL.Path+" "+key)
		fail := s.fail
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case !strings.HasPrefix(key, "sk-proj-good"):
			w.WriteHeader(401)
			io.WriteString(w, `{"error":{"message":"Incorrect API key provided","type":"invalid_request_error","code":"invalid_api_key"}}`)
		case r.URL.Path == "/v1/models":
			io.WriteString(w, `{"object":"list","data":[{"id":"gpt-6-luna","created":10},{"id":"gpt-6.2-sol","created":30},{"id":"gpt-6.1-sol","created":20},{"id":"gpt-6.3-astra","created":40},{"id":"gpt-image-2","created":50}]}`)
		case fail != "":
			w.WriteHeader(429)
			fmt.Fprintf(w, `{"error":{"message":"no","type":"insufficient_quota","code":%q}}`, fail)
		default:
			body, _ := io.ReadAll(r.Body)
			const done = `{"model":"gpt-6.2-sol","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"hello"}]}],"usage":{"input_tokens":1000000,"input_tokens_details":{"cached_tokens":0},"output_tokens":0}}`
			if strings.Contains(string(body), `"stream":true`) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":%s}\n\n", done)
				return
			}
			io.WriteString(w, done)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *openaiStub) calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.seen...)
}

func (w *keyWorld) codexRun(owner string, budget float64) (runID, token string) {
	w.t.Helper()
	ctx, q := context.Background(), w.st.Q()
	tk, _ := w.ticketBy(owner, owner)
	token = secure.NewToken()
	runID, err := q.CreateRun(ctx, store.NewRun{ProjectID: tk.ProjectID, TicketID: tk.ID, AgentSlug: "builder", Purpose: "implement",
		Provider: "codex", Model: "gpt-6.2-sol", Workdir: "/nowhere", TokenHash: secure.HashToken(token), BudgetUSD: budget})
	if err != nil {
		w.t.Fatal(err)
	}
	return runID, token
}

func (w *keyWorld) codexCall(token, method, path string) (int, string) {
	req := httptest.NewRequest(method, "/internal/openai"+path, strings.NewReader(`{"stream":true}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	w.e.InternalHandler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

const openaiKey = "sk-proj-good-000000000000000001"

// A person with only an OpenAI key can have everything done with it.
func TestAnOpenAIKeyIsEnough(t *testing.T) {
	w := newKeyWorld(t)
	ctx := context.Background()
	owner := w.person("owner", openaiKey)
	tk, _ := w.ticketBy(owner, owner)

	p, model := w.e.pick(ctx, owner, store.Agent{Provider: "claude"}, "opus")
	if p.ID() != "openai" || model != "gpt-6.3-astra" {
		t.Errorf("their strongest default is %s of %s", model, p.ID())
	}
	// An agent the admin set to a Claude model runs on their default instead.
	if p, model := w.e.pick(ctx, owner, store.Agent{Provider: "claude"}, "claude-opus-5-6"); p.ID() != "openai" || model != "gpt-6.2-sol" {
		t.Errorf("an agent set to a Claude model runs on %s of %s", model, p.ID())
	}
	res, err := w.e.ask(w.e.paying(ctx, "ticket", tk.ID), store.Agent{Provider: "claude", Slug: "manager"}, workTier, llm.Request{System: "s", Content: llm.Text("u"), MaxTokens: 10})
	if err != nil || res.Text != "hello" || res.Call.CostUSD <= 0 || res.Call.Engine != "codex" {
		t.Errorf("ask = %+v, %v", res, err)
	}
	if n := len(w.stub.calls()); n != 0 {
		t.Errorf("%d requests went to Anthropic", n)
	}
}

// A second key does not move a person's defaults, and so the bill, to
// another company; they do that themselves.
func TestASecondKeyChangesNothingByItself(t *testing.T) {
	w := newKeyWorld(t)
	ctx := context.Background()
	u := w.person("u", openaiKey)
	defaults := func() string { return w.e.providerOf(ctx, u).ID() }
	if err := w.e.UseProvider(ctx, u, "anthropic"); !errors.As(err, &ErrInvalid{}) {
		t.Errorf("a provider without a key was accepted: %v", err)
	}
	if err := w.e.SaveKey(ctx, u, "anthropic", goodKey); err != nil {
		t.Fatal(err)
	}
	if defaults() != "openai" {
		t.Error("saving a second key moved the defaults")
	}
	if err := w.e.UseProvider(ctx, u, "anthropic"); err != nil || defaults() != "anthropic" {
		t.Errorf("after choosing Anthropic the defaults are %s (%v)", defaults(), err)
	}
	// With the chosen key refused, work waits: it does not move by itself.
	w.e.keyRefused(ctx, w.e.cfg.Providers[0], u, goodKey, llm.Invalid, "x")
	if w.e.keyTrouble(ctx, u) == "" {
		t.Error("with the default provider's key refused, work goes on")
	}
	if err := w.e.DeleteKey(ctx, u, "anthropic"); err != nil || defaults() != "openai" || w.e.keyTrouble(ctx, u) != "" {
		t.Errorf("after removing that key the defaults are %s (%v)", defaults(), err)
	}
}

// Codex has no spending limit of its own: the proxy counts and stops it.
func TestTheProxyHoldsCodexToItsBudget(t *testing.T) {
	w := newKeyWorld(t)
	ctx := context.Background()
	owner := w.person("owner", openaiKey)
	run, token := w.codexRun(owner, 5) // each answer of the stub costs $4: long context at twice $2

	for i, want := range []int{200, 200, 400} {
		status, body := w.codexCall(token, "POST", "/v1/responses")
		if status != want {
			t.Fatalf("call %d: status %d, want %d: %s", i+1, status, want, body)
		}
	}
	got, err := w.st.Q().Run(ctx, run)
	if err != nil || got.CostUSD != 8 {
		t.Errorf("booked $%v (%v), want $8", got.CostUSD, err)
	}
	if last := last(w.openai.calls()); last != "POST /v1/responses "+openaiKey {
		t.Errorf("OpenAI saw %q", last)
	}
	if strings.Contains(strings.Join(w.openai.calls(), "\n"), token) {
		t.Error("the run token reached OpenAI")
	}
	// What the proxy counted is kept when the worker reports no cost.
	w.e.Finish(ctx, run, store.RunResult{Status: "succeeded"})
	if got, _ := w.st.Q().Run(ctx, run); got.CostUSD != 8 {
		t.Errorf("after the run its cost is $%v", got.CostUSD)
	}
}

// A run reaches only its own provider, and only what an agent needs there.
func TestCodexReachesOnlyItsPath(t *testing.T) {
	w := newKeyWorld(t)
	owner := w.person("owner", openaiKey)
	_, claude := w.ticketBy(owner, owner)
	_, codex := w.codexRun(owner, 5)
	before := len(w.openai.calls())
	for _, c := range []struct{ token, method, path string }{
		{codex, "GET", "/v1/models"}, {codex, "GET", "/v1/files"}, {codex, "POST", "/v1/responses/../files"}, {codex, "GET", "/v1/responses/resp_1"},
		{codex, "POST", "/v1/chat/completions"}, {codex, "POST", "/v1//responses"}, {claude, "POST", "/v1/responses"},
	} {
		if status, _ := w.codexCall(c.token, c.method, c.path); status < 300 || status == 400 {
			t.Errorf("%s %s: status %d, want it refused", c.method, c.path, status)
		}
	}
	if status, _ := w.worker(codex, "POST", "/v1/messages"); status != 404 {
		t.Errorf("a Codex run reached Anthropic: %d", status)
	}
	if n := len(w.openai.calls()) - before; n != 0 {
		t.Errorf("%d refused requests reached OpenAI", n)
	}
}

func TestAnOpenAIAccountWithoutCreditPausesWork(t *testing.T) {
	w := newKeyWorld(t)
	ctx := context.Background()
	owner := w.person("owner", openaiKey)
	_, token := w.codexRun(owner, 5)
	set := func(code string) { w.openai.mu.Lock(); w.openai.fail = code; w.openai.mu.Unlock() }

	set("credit_balance_exhausted")
	w.codexCall(token, "POST", "/v1/responses")
	info, err := w.pii.APIKeyInfo(ctx, owner, "openai")
	if err != nil || info.Status != "out_of_credit" {
		t.Fatalf("the key is %q (%v)", info.Status, err)
	}
	if err := w.e.RecheckKey(ctx, owner, "openai"); !errors.As(err, &ErrInvalid{}) {
		t.Errorf("checking again without credit = %v", err)
	}
	set("")
	if err := w.e.RecheckKey(ctx, owner, "openai"); err != nil || w.e.keyTrouble(ctx, owner) != "" {
		t.Errorf("checking again with credit: %v, %s", err, w.e.keyTrouble(ctx, owner))
	}
}

// OpenAI enforces a schema only when every object closes its properties and
// requires them all.
func TestAnswerFormsSuitEveryProvider(t *testing.T) {
	var check func(name string, v any)
	check = func(name string, v any) {
		switch x := v.(type) {
		case []any:
			for _, y := range x {
				check(name, y)
			}
		case map[string]any:
			if props, ok := x["properties"].(map[string]any); ok && x["type"] == "object" {
				req, _ := x["required"].([]any)
				if x["additionalProperties"] != false || len(req) != len(props) {
					t.Errorf("%s: an object has %d properties and requires %d, additionalProperties=%v", name, len(props), len(req), x["additionalProperties"])
				}
			}
			for _, y := range x {
				check(name, y)
			}
		}
	}
	for name, schema := range map[string]string{"story": storySchema, "plan": planSchema, "agents": newAgentsSchema, "handoff": handoffSchema, "review": reviewSchema,
		"integration": integrationSchema, "accept": acceptSchema, "breakdown": breakdownSchema, "instruction": instructionCheckSchema} {
		var v any
		if err := json.Unmarshal([]byte(schema), &v); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		check(name, v)
	}
}
