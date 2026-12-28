package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestStanding(t *testing.T) {
	a, o := NewAnthropic(""), NewOpenAI("")
	for _, c := range []struct {
		p      Provider
		status int
		body   string
		want   Standing
	}{
		{a, 401, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`, Invalid},
		{a, 402, `{"type":"error","error":{"type":"billing_error","message":"x"}}`, OutOfCredit},
		{a, 400, `{"type":"error","error":{"type":"invalid_request_error","message":"Your credit balance is too low to access the API"}}`, OutOfCredit},
		{a, 400, `{"type":"error","error":{"type":"invalid_request_error","message":"messages: roles must alternate"}}`, Unchanged},
		// A worker cannot get a key marked by sending text that is echoed back.
		{a, 400, `{"type":"error","error":{"type":"invalid_request_error","message":"messages.0.content.0.type: unknown value 'Your credit balance is too low'"}}`, Unchanged},
		{a, 403, `{"type":"error","error":{"type":"permission_error","message":"x"}}`, Unchanged},
		{a, 404, `{"type":"error","error":{"type":"not_found_error","message":"model"}}`, Unchanged},
		{a, 429, `{"type":"error","error":{"type":"rate_limit_error","message":"x"}}`, Unchanged},
		{a, 401, `not json`, Invalid},
		{o, 401, `{"error":{"message":"Incorrect API key provided","code":"invalid_api_key"}}`, Invalid},
		{o, 429, `{"error":{"message":"x","type":"insufficient_quota","code":"credit_balance_exhausted"}}`, OutOfCredit},
		{o, 429, `{"error":{"message":"x","type":"insufficient_quota","code":null}}`, OutOfCredit},
		{o, 429, `{"error":{"message":"x","code":"project_spend_limit_exceeded"}}`, OutOfCredit},
		{o, 429, `{"error":{"message":"insufficient_quota","type":"tokens","code":"rate_limit_exceeded"}}`, Unchanged},
		{o, 400, `{"error":{"message":"insufficient_quota","code":"invalid_value"}}`, Unchanged},
	} {
		if got, _ := c.p.Standing(c.status, []byte(c.body)); got != c.want {
			t.Errorf("%s: Standing(%d, %s) = %q, want %q", c.p.ID(), c.status, c.body, got, c.want)
		}
	}
}

func TestCheckFormat(t *testing.T) {
	a, o := NewAnthropic(""), NewOpenAI("")
	for _, c := range []struct {
		p   Provider
		key string
		ok  bool
	}{
		{a, "sk-ant-api03-0000000000000000", true}, {a, "sk-ant-oat01-0000000000000000", false}, {a, "sk-ant-admin01-00000000000000", false}, {a, "sk-proj-00000000000000000000", false},
		{o, "sk-proj-00000000000000000000", true}, {o, "sk-svcacct-00000000000000000", true}, {o, "sk-ant-api03-0000000000000000", false}, {o, "sk-admin-0000000000000000000", false},
		{o, "eyJhbGciOi.a-chatgpt-sign-in.token", false}, {o, "sk-proj-000000 0000000000000", false},
	} {
		if err := c.p.CheckFormat(c.key); (err == nil) != c.ok {
			t.Errorf("%s: CheckFormat(%q) = %v", c.p.ID(), c.key, err)
		}
	}
}

func TestPrices(t *testing.T) {
	const m = 1_000_000
	for _, c := range []struct {
		provider, model string
		u               Usage
		want            float64
		known           bool
	}{
		{"anthropic", "claude-opus-5-6", Usage{Input: m, Output: m}, 24, true},
		{"anthropic", "claude-haiku-4-5-20251001", Usage{Input: m, Output: m}, 6, true},
		{"anthropic", "claude-opus-9", Usage{Input: m, Output: m}, 30, false},
		{"anthropic", "claude-something-new", Usage{Input: m, Output: m}, 60, false},
		{"openai", "gpt-6.2-sol", Usage{Input: 100_000, CacheRead: 100_000, Output: 100_000}, 0.2 + 0.01 + 1, true},
		{"openai", "gpt-6.2-sol-2026-11-01", Usage{Input: 100_000}, 0.2, true},
		// Above 272,000 tokens of input the whole request costs more.
		{"openai", "gpt-6.2-sol", Usage{Input: 300_000, Output: 100_000}, 1.2 + 1.5, true},
		{"openai", "gpt-7-sol", Usage{Output: m}, 20, false},
		{"openai", "gpt-7-nova", Usage{Output: m}, 50, false},
	} {
		if got := Cost(c.provider, c.model, c.u); got < c.want-1e-9 || got > c.want+1e-9 {
			t.Errorf("%s costs %v, want %v", c.model, got, c.want)
		}
		if _, known := PriceOf(c.provider, c.model); known != c.known {
			t.Errorf("%s: price known = %v", c.model, known)
		}
	}
}

// Every tier has a line and a priced fallback with every provider.
func TestTheCatalogIsComplete(t *testing.T) {
	for id, p := range catalog.Providers {
		for _, tier := range Tiers() {
			if _, known := PriceOf(id, Fallback(id, tier)); p.Lines[tier] == "" || !known {
				t.Errorf("%s: %s has line %q and fallback %q, priced: %v", id, tier, p.Lines[tier], Fallback(id, tier), known)
			}
		}
	}
}

func TestOpenAIModelsAreReadFromTheirIDs(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":[
			{"id":"gpt-6.2-sol","created":100,"shutdown_date":null},{"id":"gpt-7-sol","created":300},{"id":"gpt-8-sol","created":400,"shutdown_date":"2027-01-01"},
			{"id":"gpt-7-nova","created":200},{"id":"gpt-5.5","created":50},{"id":"gpt-6.2-sol-2026-11-01","created":100},
			{"id":"gpt-image-2","created":900},{"id":"gpt-6-realtime","created":900},{"id":"gpt-4.1-mini","created":1},{"id":"o4-mini","created":1},{"id":"text-embedding-3-large","created":1}]}`)
	}))
	defer s.Close()
	models, err := NewOpenAI(s.URL).Models(context.Background(), "k")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range models {
		ids = append(ids, m.ID)
	}
	if got := strings.Join(ids, " "); got != "gpt-8-sol gpt-7-sol gpt-7-nova gpt-6.2-sol gpt-5.5" {
		t.Errorf("offered %s", got)
	}
	if models[3].Name != "GPT-6.2 Sol" || models[4].Name != "GPT-5.5" {
		t.Errorf("named %q and %q", models[3].Name, models[4].Name)
	}
	// The newest that is not being retired.
	if got := Newest("openai", "sonnet", models); got != "gpt-7-sol" {
		t.Errorf("the middle default is %s", got)
	}
	if got := Newest("openai", "haiku", models); got != "" {
		t.Errorf("with no model of the line, the default is %s", got)
	}
}

// Tools are carried out, and everything the model said goes back with their
// results, because nothing is stored at OpenAI.
func TestOpenAICompleteUsesTools(t *testing.T) {
	var bodies []map[string]any
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		bodies = append(bodies, b)
		if len(bodies) == 1 {
			io.WriteString(w, `{"status":"completed","output":[{"type":"reasoning","id":"r1","encrypted_content":"secret"},{"type":"function_call","call_id":"c1","name":"add","arguments":"{\"a\":1}"}],"usage":{"input_tokens":10,"input_tokens_details":{"cached_tokens":4},"output_tokens":3}}`)
			return
		}
		io.WriteString(w, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":" done "}]}],"usage":{"input_tokens":20,"output_tokens":5}}`)
	}))
	defer s.Close()
	var called string
	res, err := NewOpenAI(s.URL).Complete(context.Background(), func(context.Context) (string, error) { return "k", nil }, Request{
		Model: "gpt-6.2-sol", System: "sys", Content: []Part{{Text: "hi"}, {File: &File{Name: "a.pdf", MediaType: PDF, Content: []byte("%PDF")}}}, MaxTokens: 100,
		Tools: []Tool{{Name: "add", Description: "adds"}},
		Act:   func(name string, in json.RawMessage) (string, bool) { called = name + string(in); return "2", false },
	})
	if err != nil || res.Text != "done" || called != `add{"a":1}` {
		t.Fatalf("answer %+v, %v; called %q", res, err, called)
	}
	if res.Usage != (Usage{Input: 26, CacheRead: 4, Output: 8}) {
		t.Errorf("usage %+v", res.Usage)
	}
	if bodies[0]["store"] != false {
		t.Error("the request may be stored at OpenAI")
	}
	sent, _ := json.Marshal(bodies[1]["input"])
	for _, want := range []string{`"encrypted_content":"secret"`, `"call_id":"c1"`, `"type":"function_call_output"`, `"output":"2"`, `data:application/pdf;base64,`} {
		if !bytes.Contains(sent, []byte(want)) {
			t.Errorf("the second request lacks %s: %s", want, sent)
		}
	}
}

func TestOpenAIRefusals(t *testing.T) {
	answer, status := "", 200
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status); io.WriteString(w, answer) }))
	defer s.Close()
	ask := func() error {
		_, err := NewOpenAI(s.URL).Complete(context.Background(), func(context.Context) (string, error) { return "k", nil }, Request{Model: "m", Schema: `{"type":"object"}`, MaxTokens: 10})
		return err
	}
	answer = `{"output":[{"type":"message","content":[{"type":"refusal","refusal":"no"}]}]}`
	if err := ask(); !errors.Is(err, ErrDeclined) {
		t.Errorf("a refusal = %v", err)
	}
	answer = `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[]}`
	if err := ask(); !errors.Is(err, ErrTooLong) {
		t.Errorf("an answer cut short = %v", err)
	}
	answer, status = `{"error":{"message":"bad key","code":"invalid_api_key"}}`, 401
	var api *APIError
	if err := ask(); !errors.As(err, &api) || api.Standing != Invalid || api.Key != "k" {
		t.Errorf("a refused key = %v", err)
	}
}

// A stream is passed on unchanged, and its usage is known before its end is.
func TestWatchReadsUsageFromAStream(t *testing.T) {
	text := "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"\\\"usage\\\"\"}\n\n" +
		"event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"model\":\"gpt-6-luna\",\"usage\":{\"input_tokens\":9,\"input_tokens_details\":{\"cached_tokens\":4,\"cache_write_tokens\":2},\"output_tokens\":7}}}\n\n"
	for _, size := range []int{1, 7, 4096} {
		resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream; charset=utf-8"}}, Body: io.NopCloser(iotestReader{strings.NewReader(text), size})}
		var got []Usage
		NewOpenAI("").(Meter).Watch(resp, func(model string, u Usage) {
			if model != "gpt-6-luna" {
				t.Errorf("model %q", model)
			}
			got = append(got, u)
		})
		out, _ := io.ReadAll(resp.Body)
		if string(out) != text {
			t.Errorf("read %d at a time, the stream changed", size)
		}
		if len(got) != 1 || got[0] != (Usage{Input: 3, CacheRead: 4, CacheWrite: 2, Output: 7}) {
			t.Errorf("read %d at a time: usage %+v", size, got)
		}
	}
}

type iotestReader struct {
	r    io.Reader
	size int
}

func (r iotestReader) Read(p []byte) (int, error) { return r.r.Read(p[:min(len(p), r.size)]) }

func TestCleanPath(t *testing.T) {
	for sent, want := range map[string]string{"/internal/x/v1/a": "/v1/a", "/internal/x/v1/%2e%2e/a": "", "/internal/x/../a": "", "/internal/x//a": "", "/internal/xy/a": "", "/internal/x": ""} {
		u, _ := url.Parse("http://h" + sent)
		if got, ok := CleanPath(u, "/internal/x"); got != want || ok != (want != "") {
			t.Errorf("CleanPath(%s) = %q, %v", sent, got, ok)
		}
	}
}
