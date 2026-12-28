package engine

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"melechetai/internal/hub"
	"melechetai/internal/llm"
	"melechetai/internal/notify"
	"melechetai/internal/secure"
	"melechetai/internal/store"
)

// These tests need PostgreSQL and Redis: run scripts/test-db.sh.

// anthropicStub stands in for Anthropic's API. It records the key of every
// request and answers as scripted per key.
type anthropicStub struct {
	*httptest.Server
	mu     sync.Mutex
	seen   []string             // "METHOD path key"
	fails  map[string][2]string // key -> status, error type
	models string
}

// stubModels is Anthropic's list; the last one cannot be given an effort, so
// it is not offered for agents.
const stubModels = `{"has_more":false,"data":[
	{"type": "model", "id": "claude-opus-5-6", "display_name": "Claude Opus 5.6", "line": "opus", "created_at": "2026-12-01T00:00:00Z", "lifecycle": "active", "capabilities": {"effort": {"supported": true}, "structured_outputs": {"supported": true}}},
	{"type": "model", "id": "claude-sonnet-5-6", "display_name": "Claude Sonnet 5.6", "line": "sonnet", "created_at": "2026-12-01T00:00:00Z", "lifecycle": "active", "capabilities": {"effort": {"supported": true}, "structured_outputs": {"supported": true}}},
	{"type": "model", "id": "claude-opus-5-5", "display_name": "Claude Opus 5.5", "line": "opus", "created_at": "2026-08-01T00:00:00Z", "lifecycle": "active", "capabilities": {"effort": {"supported": true}, "structured_outputs": {"supported": true}}},
	{"type": "model", "id": "claude-sonnet-5-5", "display_name": "Claude Sonnet 5.5", "line": "sonnet", "created_at": "2026-08-01T00:00:00Z", "lifecycle": "active", "capabilities": {"effort": {"supported": true}, "structured_outputs": {"supported": true}}},
	{"type": "model", "id": "claude-haiku-5-5", "display_name": "Claude Haiku 5.5", "line": "haiku", "created_at": "2026-07-01T00:00:00Z", "lifecycle": "active", "capabilities": {"effort": {"supported": true}, "structured_outputs": {"supported": true}}},
	{"type": "model", "id": "claude-haiku-4-5", "display_name": "Claude Haiku 4.5", "line": "haiku", "created_at": "2025-10-01T00:00:00Z", "lifecycle": "active", "capabilities": {"effort": {"supported": false}, "structured_outputs": {"supported": true}}}]}`

func newAnthropicStub(t *testing.T) *anthropicStub {
	s := &anthropicStub{fails: map[string][2]string{}, models: stubModels}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The proxy sends x-api-key; the Go SDK sends the key as a bearer token.
		key := r.Header.Get("x-api-key")
		if key == "" {
			key = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		}
		s.mu.Lock()
		s.seen = append(s.seen, r.Method+" "+r.URL.Path+" "+key)
		fail, failing := s.fails[key]
		models := s.models
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case !strings.HasPrefix(key, "sk-ant-api03-good"):
			w.WriteHeader(401)
			io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
		case failing && r.URL.Path == "/v1/messages":
			var status int
			fmt.Sscan(fail[0], &status)
			w.WriteHeader(status)
			fmt.Fprintf(w, `{"type":"error","error":{"type":%q,"message":"Your credit balance is too low to access the Anthropic API."}}`, fail[1])
		case strings.HasPrefix(r.URL.Path, "/v1/models"):
			io.WriteString(w, models)
		default:
			io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"hello"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *anthropicStub) calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.seen...)
}

type keyWorld struct {
	t      *testing.T
	e      *Engine
	st     *store.Store
	pii    *store.PII
	stub   *anthropicStub
	openai *openaiStub
}

func newKeyWorld(t *testing.T) *keyWorld {
	t.Helper()
	dbURL, piiURL, redisURL := os.Getenv("TEST_DATABASE_URL"), os.Getenv("TEST_PII_DATABASE_URL"), os.Getenv("TEST_REDIS_URL")
	if dbURL == "" || piiURL == "" || redisURL == "" {
		t.Skip("needs TEST_DATABASE_URL, TEST_PII_DATABASE_URL and TEST_REDIS_URL; run scripts/test-db.sh")
	}
	ctx := context.Background()
	keyFile := filepath.Join(t.TempDir(), "master.key")
	if err := os.WriteFile(keyFile, []byte(base64.StdEncoding.EncodeToString(make([]byte, 32))), 0o600); err != nil {
		t.Fatal(err)
	}
	keys, err := secure.LoadKeys(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dbURL, keys)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	pii, err := store.OpenPII(ctx, piiURL, keys)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pii.Close)
	h, err := hub.New(ctx, redisURL, func(context.Context, string, string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	stub, other := newAnthropicStub(t), newOpenAIStub(t)
	e := New(Config{DataDir: t.TempDir(), RunBudgetUSD: 3, Providers: []llm.Provider{llm.NewAnthropic(stub.URL), llm.NewOpenAI(other.URL)}},
		st, pii, h, notify.New(st, h))
	return &keyWorld{t: t, e: e, st: st, pii: pii, stub: stub, openai: other}
}

var keySeq int

// person makes an account, with a saved key when key is not empty.
func (w *keyWorld) person(name, key string) string {
	w.t.Helper()
	ctx := context.Background()
	keySeq++
	var id string
	err := w.st.Tx(ctx, func(tx store.Q) (err error) { id, _, err = tx.CreateUser(ctx, false); return err })
	if err != nil {
		w.t.Fatal(err)
	}
	if err := w.pii.SaveProfile(ctx, "test", id, store.Profile{Email: fmt.Sprintf("%s-%d-%d@example.test", name, time.Now().UnixNano(), keySeq), Name: name, EmailConfirmed: true}); err != nil {
		w.t.Fatal(err)
	}
	if key != "" {
		provider := "openai"
		if strings.HasPrefix(key, "sk-ant-") {
			provider = "anthropic"
		}
		if err := w.e.SaveKey(ctx, id, provider, key); err != nil {
			w.t.Fatal(err)
		}
	}
	return id
}

// ticketBy makes a project of owner with a ticket created by actor, and a
// live run on it. It returns the ticket and the run's token.
func (w *keyWorld) ticketBy(owner, actor string) (store.Ticket, string) {
	w.t.Helper()
	ctx, q := WithActor(context.Background(), actor), w.st.Q()
	keySeq++
	p, err := q.CreateProject(ctx, owner, "p", fmt.Sprintf("p-%d", keySeq), "", "", 20)
	if err != nil {
		w.t.Fatal(err)
	}
	if actor != owner {
		if err := q.AddMember(ctx, p.ID, actor, owner); err != nil {
			w.t.Fatal(err)
		}
	}
	tk, err := w.e.CreateTicket(ctx, store.NewTicket{ProjectID: p.ID, Request: "do something"})
	if err != nil {
		w.t.Fatal(err)
	}
	token := secure.NewToken()
	if _, err := q.CreateRun(ctx, store.NewRun{ProjectID: p.ID, TicketID: tk.ID, AgentSlug: "builder", Purpose: "implement",
		Provider: "claude", Model: "m", Workdir: "/nowhere", TokenHash: secure.HashToken(token)}); err != nil {
		w.t.Fatal(err)
	}
	return tk, token
}

func (w *keyWorld) worker(token, method, path string) (int, string) {
	req := httptest.NewRequest(method, "/internal/anthropic"+path, strings.NewReader(`{}`))
	req.Header.Set("x-api-key", token) // as the Agent SDK sends it
	rec := httptest.NewRecorder()
	w.e.InternalHandler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func last(calls []string) string {
	if len(calls) == 0 {
		return ""
	}
	return calls[len(calls)-1]
}

// A worker's model calls go out with the key of whoever pays for its ticket:
// the person who created it when they have a key, otherwise the owner.
func TestWorkerCallsUseThePayersKey(t *testing.T) {
	w := newKeyWorld(t)
	owner := w.person("owner", "sk-ant-api03-good-owner-0000000001")
	keyed := w.person("keyed", "sk-ant-api03-good-member-000000002")
	keyless := w.person("keyless", "")

	for _, c := range []struct{ who, actor, wantKey string }{
		{"the owner's own ticket", owner, "sk-ant-api03-good-owner-0000000001"},
		{"a ticket by a member with a key", keyed, "sk-ant-api03-good-member-000000002"},
		{"a ticket by a member without a key", keyless, "sk-ant-api03-good-owner-0000000001"},
	} {
		_, token := w.ticketBy(owner, c.actor)
		status, body := w.worker(token, "POST", "/v1/messages")
		if status != 200 {
			t.Errorf("%s: status %d: %s", c.who, status, body)
		}
		if got := last(w.stub.calls()); got != "POST /v1/messages "+c.wantKey {
			t.Errorf("%s: Anthropic saw %q, want the key %s", c.who, got, c.wantKey)
		}
		if strings.Contains(strings.Join(w.stub.calls(), "\n"), token) {
			t.Errorf("%s: the run token reached Anthropic", c.who)
		}
	}
}

// A worker reaches only the paths an agent needs.
func TestWorkerReachesOnlyAgentPaths(t *testing.T) {
	w := newKeyWorld(t)
	owner := w.person("owner", "sk-ant-api03-good-owner-0000000003")
	_, token := w.ticketBy(owner, owner)
	before := len(w.stub.calls())
	for _, c := range []struct{ method, path string }{
		{"GET", "/v1/files"}, {"POST", "/v1/messages/batches"}, {"GET", "/v1/organizations/api_keys"},
		{"DELETE", "/v1/models/x"}, {"POST", "/v1/files"}, {"GET", "/v1/messages"},
		// Paths that pass a prefix check and mean another path upstream.
		{"GET", "/v1/models/%2e%2e/files"}, {"GET", "/v1/models/..%2Ffiles"}, {"GET", "/v1/models/a/b"},
		{"GET", "/v1/models/"}, {"POST", "/v1/messages%2Fbatches"},
	} {
		if status, _ := w.worker(token, c.method, c.path); status != 404 {
			t.Errorf("%s %s: status %d, want 404", c.method, c.path, status)
		}
	}
	if n := len(w.stub.calls()) - before; n != 0 {
		t.Errorf("%d refused requests reached Anthropic", n)
	}
	for _, c := range []struct{ method, path string }{{"POST", "/v1/messages/count_tokens"}, {"GET", "/v1/models"}, {"GET", "/v1/models/claude-haiku-5-5"}} {
		if status, body := w.worker(token, c.method, c.path); status != 200 {
			t.Errorf("%s %s: status %d: %s", c.method, c.path, status, body)
		}
	}
	if status, _ := w.worker("not-a-token", "POST", "/v1/messages"); status != 401 {
		t.Errorf("a request without a run token: status %d, want 401", status)
	}
}

// When Anthropic says a key cannot pay, the key is marked, its owner is told
// once, and nothing more is sent with it.
func TestRefusedKeyStopsBeingUsed(t *testing.T) {
	for _, c := range []struct{ status, kind, want string }{
		{"401", "authentication_error", "invalid"},
		{"402", "billing_error", "out_of_credit"},
		{"400", "invalid_request_error", "out_of_credit"}, // "credit balance is too low"
	} {
		w := newKeyWorld(t)
		key := "sk-ant-api03-good-" + c.status + "-00000000000"
		owner := w.person("owner", key)
		tk, token := w.ticketBy(owner, owner)
		w.stub.mu.Lock()
		w.stub.fails[key] = [2]string{c.status, c.kind}
		w.stub.mu.Unlock()

		w.worker(token, "POST", "/v1/messages")
		info, err := w.pii.APIKeyInfo(context.Background(), owner, "anthropic")
		if err != nil || info.Status != c.want {
			t.Errorf("after a %s %s: key status %q (%v), want %s", c.status, c.kind, info.Status, err, c.want)
			continue
		}
		before := len(w.stub.calls())
		if status, _ := w.worker(token, "POST", "/v1/messages"); status != 401 {
			t.Errorf("after a %s: the next request got %d, want 401 from the proxy", c.status, status)
		}
		if len(w.stub.calls()) != before {
			t.Errorf("after a %s: a request was still sent with the refused key", c.status)
		}
		notes, _ := w.st.Q().Notifications(context.Background(), owner)
		if len(notes) != 1 || notes[0].Kind != "key" {
			t.Errorf("after a %s: the key's owner has %d notifications, want one about the key", c.status, len(notes))
		}
		// The ticket pauses and is not failed; with a working key it goes on.
		w.e.mu.Lock()
		err = w.e.advance(context.Background(), tk)
		w.e.mu.Unlock()
		got, _ := w.st.Q().Ticket(context.Background(), tk.ID)
		if err != nil || got.PausedReason == nil || got.Status != "intake" {
			t.Errorf("after a %s: the ticket is %s, paused=%v, err=%v; want intake and paused", c.status, got.Status, got.PausedReason != nil, err)
		}
		w.stub.mu.Lock()
		delete(w.stub.fails, key)
		w.stub.mu.Unlock()
		if err := w.e.RecheckKey(context.Background(), owner, "anthropic"); err != nil {
			t.Errorf("check again: %v", err)
		}
		if status, _ := w.worker(token, "POST", "/v1/messages"); status != 200 {
			t.Errorf("after checking again: status %d, want 200", status)
		}
	}
}

func TestSaveKeyTakesOnlyConsoleKeys(t *testing.T) {
	w := newKeyWorld(t)
	u := w.person("u", "")
	ctx := context.Background()
	for _, bad := range []string{
		"sk-ant-oat01-subscription-token-0000000",
		"sk-ant-admin01-0000000000000000000000",
		"hello", "", "sk-ant-api03 with spaces 000000000000",
		"sk-ant-api03-bad-not-accepted-0000000", // Anthropic refuses it
	} {
		err := w.e.SaveKey(ctx, u, "anthropic", bad)
		if !errors.As(err, &ErrInvalid{}) {
			t.Errorf("SaveKey(%q) = %v, want it refused", bad, err)
		}
	}
	if _, err := w.pii.APIKeyInfo(ctx, u, "anthropic"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a refused key was stored: %v", err)
	}
	for _, c := range w.stub.calls() {
		if strings.Contains(c, "oat01") || strings.Contains(c, "admin01") {
			t.Errorf("a subscription token or admin key was sent to Anthropic: %s", c)
		}
	}
	const good = "  sk-ant-api03-good-console-key-0007\n"
	if err := w.e.SaveKey(ctx, u, "anthropic", good); err != nil {
		t.Fatal(err)
	}
	info, err := w.pii.APIKeyInfo(ctx, u, "anthropic")
	if err != nil || info.Last4 != "0007" || info.Status != "valid" {
		t.Fatalf("SaveKey(good) = %+v, %v", info, err)
	}
	if got, _ := w.e.keys.secret(ctx, u, "anthropic"); got != strings.TrimSpace(good) {
		t.Errorf("the stored key reads back as %q", got)
	}
	if err := w.e.DeleteKey(ctx, u, "anthropic"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.e.keys.secret(ctx, u, "anthropic"); err == nil {
		t.Error("a deleted key can still be read")
	}
}

// With no usable key between the person and the owner, nothing starts.
func TestNoKeyNoWork(t *testing.T) {
	w := newKeyWorld(t)
	owner, member := w.person("owner", ""), w.person("member", "")
	ctx := context.Background()
	p, err := w.st.Q().CreateProject(ctx, owner, "p", "nokey", "", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, actor := range []string{owner, member} {
		if _, err := w.e.PayerFor(WithActor(ctx, actor), p.ID); !errors.As(err, &ErrKey{}) {
			t.Errorf("PayerFor with no keys = %v, want ErrKey", err)
		}
	}
	if _, err := w.e.CreateBrief(WithActor(ctx, owner), p.ID, "t", "an idea", nil); !errors.As(err, &ErrKey{}) {
		t.Errorf("CreateBrief with no keys = %v, want ErrKey", err)
	}
	// The orchestrator's own calls have no key to fall back on either.
	if _, err := w.e.ask(ctx, store.Agent{Provider: "claude"}, workTier, llm.Request{System: "s", Content: llm.Text("u"), MaxTokens: 10}); !errors.As(err, &ErrKey{}) {
		t.Errorf("a model call with no payer = %v, want ErrKey", err)
	}
	if n := len(w.stub.calls()); n != 0 {
		t.Errorf("%d requests reached Anthropic with no key saved", n)
	}
}

// The orchestrator's own model calls use the payer's key too.
func TestOwnCallsUseThePayersKey(t *testing.T) {
	w := newKeyWorld(t)
	owner := w.person("owner", "sk-ant-api03-good-owner-0000000009")
	tk, _ := w.ticketBy(owner, owner)
	res, err := w.e.ask(w.e.paying(context.Background(), "ticket", tk.ID), store.Agent{Provider: "claude"}, workTier, llm.Request{System: "system", Content: llm.Text("user"), MaxTokens: 10})
	if err != nil || res.Text != "hello" {
		t.Fatalf("complete = %+v, %v", res, err)
	}
	if got := last(w.stub.calls()); got != "POST /v1/messages sk-ant-api03-good-owner-0000000009" {
		t.Errorf("Anthropic saw %q", got)
	}
}

// A chat answer is paid by whoever asked, also when the message is about a
// ticket that someone else pays for.
func TestChatIsPaidByWhoeverAsks(t *testing.T) {
	w := newKeyWorld(t)
	owner := w.person("owner", "sk-ant-api03-good-owner-0000000011")
	member := w.person("member", "sk-ant-api03-good-member-000000012")
	tk, _ := w.ticketBy(owner, owner) // the owner pays for this ticket
	ctx := context.Background()
	if err := w.st.Q().AddMember(ctx, tk.ProjectID, member, owner); err != nil {
		t.Fatal(err)
	}
	asked, err := w.e.payingFor(WithActor(ctx, member), tk.ProjectID, tk.ID)
	if err != nil || payerOf(asked) != member {
		t.Errorf("a member asking about the owner's ticket: payer %q (%v), want the member", payerOf(asked), err)
	}
	report, err := w.e.payingFor(ctx, tk.ProjectID, tk.ID)
	if err != nil || payerOf(report) != owner {
		t.Errorf("a report nobody asked for: payer %q (%v), want the ticket's payer", payerOf(report), err)
	}
}

// A key removed while it is being read is not put back in memory, and an
// answer about a replaced key does not mark the new one.
func TestKeyChangesAreNotUndone(t *testing.T) {
	w := newKeyWorld(t)
	ctx := context.Background()
	const first, second = "sk-ant-api03-good-first-00000000001", "sk-ant-api03-good-second-0000000002"
	u := w.person("u", first)
	if _, err := w.e.keys.secret(ctx, u, "anthropic"); err != nil {
		t.Fatal(err)
	}
	if err := w.e.SaveKey(ctx, u, "anthropic", second); err != nil {
		t.Fatal(err)
	}
	w.e.keyRefused(ctx, w.e.cfg.Providers[0], u, first, llm.Invalid, "about the old key")
	if info, _ := w.pii.APIKeyInfo(ctx, u, "anthropic"); info.Status != "valid" {
		t.Errorf("a refusal of the replaced key marked the new one %s", info.Status)
	}
	if got, _ := w.e.keys.secret(ctx, u, "anthropic"); got != second {
		t.Errorf("after replacing the key, %q is used", got)
	}
	if err := w.e.DeleteKey(ctx, u, "anthropic"); err != nil {
		t.Fatal(err)
	}
	if got, err := w.e.keys.secret(ctx, u, "anthropic"); err == nil {
		t.Errorf("a deleted key is still used: %q", got)
	}
}
