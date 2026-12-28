package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const openaiURL = "https://api.openai.com"

// reasoningRoom is added to the length asked of an answer, because OpenAI
// counts reasoning as part of it and advises to leave at least this much.
const reasoningRoom = 25000

type openaiProvider struct {
	base *url.URL
	http *http.Client
}

// NewOpenAI is OpenAI, at its own address unless baseURL names another.
// Its models run agents through the Codex CLI.
func NewOpenAI(baseURL string) Provider {
	if baseURL == "" {
		baseURL = openaiURL
	}
	return &openaiProvider{mustURL(baseURL), &http.Client{Timeout: 15 * time.Minute}}
}

func (o *openaiProvider) ID() string        { return "openai" }
func (o *openaiProvider) Name() string      { return "OpenAI" }
func (o *openaiProvider) Engine() string    { return "codex" }
func (o *openaiProvider) BaseURL() *url.URL { return o.base }
func (o *openaiProvider) Key() KeyHelp {
	return KeyHelp{Prefix: "sk-", ConsoleURL: "https://platform.openai.com/api-keys"}
}

func (o *openaiProvider) CheckFormat(key string) error {
	switch {
	case strings.HasPrefix(key, "sk-ant-"):
		return errors.New("That is an Anthropic key. Save it under Anthropic, and paste an OpenAI API key here.")
	case strings.HasPrefix(key, "sk-admin-"):
		return errors.New("That is an admin key, which can manage your whole organisation. Create an ordinary API key on the OpenAI platform and paste that.")
	case !looksLikeKey(key, o.Key().Prefix):
		return errors.New("That does not look like an OpenAI API key. It starts with \"" + o.Key().Prefix + "\". Signing in with a ChatGPT plan is not supported: create an API key on the OpenAI platform.")
	}
	return nil
}

// call sends one request and reads its JSON answer. What may pass by itself
// (too many requests, a server error) is tried again.
func (o *openaiProvider) call(ctx context.Context, key, method, path string, in, out any) error {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
	}
	for try := 1; ; try++ {
		req, err := http.NewRequestWithContext(ctx, method, o.base.String()+path, bytes.NewReader(body))
		if err != nil {
			return err
		}
		o.Authorize(req.Header, key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := o.http.Do(req)
		if err != nil {
			return err
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		resp.Body.Close()
		if err != nil {
			return err
		}
		if resp.StatusCode < 300 {
			return json.Unmarshal(raw, out)
		}
		standing, detail := o.Standing(resp.StatusCode, raw)
		if detail == "" {
			detail = http.StatusText(resp.StatusCode)
		}
		passing := standing == Unchanged && (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500)
		if !passing || try == 3 {
			return &APIError{Provider: o.Name(), Status: resp.StatusCode, Key: key, Standing: standing, Detail: detail}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(try*try) * time.Second):
		}
	}
}

// Models reads which listed models are for agents, and their line, from
// their ids: OpenAI's list has no other information about them.
func (o *openaiProvider) Models(ctx context.Context, key string) ([]Model, error) {
	var list struct {
		Data []struct {
			ID           string  `json:"id"`
			Created      int64   `json:"created"`
			ShutdownDate *string `json:"shutdown_date"`
		} `json:"data"`
	}
	if err := o.call(ctx, key, http.MethodGet, "/v1/models", nil, &list); err != nil {
		return nil, err
	}
	out := []Model{}
	for _, m := range list.Data {
		line, name, ok := catalog.Providers[o.ID()].parse(m.ID)
		if !ok {
			continue
		}
		out = append(out, Model{ID: m.ID, Name: name, Line: line, Released: time.Unix(m.Created, 0).UTC(), Retiring: m.ShutdownDate != nil})
	}
	sortNewest(out)
	return out, nil
}

func (o *openaiProvider) Probe(ctx context.Context, key, model string) error {
	var out json.RawMessage
	return o.call(ctx, key, http.MethodPost, "/v1/responses",
		map[string]any{"model": model, "input": "ok", "max_output_tokens": 16, "store": false}, &out)
}

// openaiUsage is how OpenAI counts: its input includes what the cache gave
// and took, its output includes reasoning.
type openaiUsage struct {
	Input   int64 `json:"input_tokens"`
	Output  int64 `json:"output_tokens"`
	Details struct {
		Cached  int64 `json:"cached_tokens"`
		Written int64 `json:"cache_write_tokens"`
	} `json:"input_tokens_details"`
}

func (u openaiUsage) usage() Usage {
	return Usage{Input: max(0, u.Input-u.Details.Cached-u.Details.Written), CacheRead: u.Details.Cached, CacheWrite: u.Details.Written, Output: u.Output}
}

type openaiResponse struct {
	Model  string            `json:"model"`
	Status string            `json:"status"`
	Output []json.RawMessage `json:"output"`
	Usage  *openaiUsage      `json:"usage"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
	Incomplete *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
}

type object = map[string]any

func (o *openaiProvider) Complete(ctx context.Context, keys KeySource, r Request) (Response, error) {
	var total Response
	input := []any{object{"role": "user", "content": openaiParts(r.Content)}}
	body := object{
		"model":             r.Model,
		"instructions":      r.System,
		"max_output_tokens": r.MaxTokens + reasoningRoom,
		"store":             false, // nothing of a project is kept at OpenAI for later requests
	}
	if r.Thorough {
		body["reasoning"] = object{"effort": "high"}
	}
	if r.Schema != "" {
		body["text"] = object{"format": object{"type": "json_schema", "name": "answer", "strict": true, "schema": json.RawMessage(r.Schema)}}
	}
	var tools []any
	for _, t := range r.Tools {
		required := t.Required
		if required == nil {
			required = []string{}
		}
		properties := t.Properties
		if properties == nil {
			properties = object{}
		}
		// Not strict: that would make every optional field required.
		tools = append(tools, object{"type": "function", "name": t.Name, "description": t.Description, "strict": false,
			"parameters": object{"type": "object", "properties": properties, "required": required}})
	}
	if r.WebSearches > 0 {
		tools = append(tools, object{"type": "web_search"})
		body["max_tool_calls"] = r.WebSearches
	}
	if tools != nil {
		body["tools"] = tools
	}
	for range maxRounds {
		key, err := keys(ctx)
		if err != nil {
			return total, err
		}
		body["input"] = input
		var resp openaiResponse
		if err := o.call(ctx, key, http.MethodPost, "/v1/responses", body, &resp); err != nil {
			return total, err
		}
		if resp.Usage != nil {
			total.Usage.add(resp.Usage.usage())
		}
		switch {
		case resp.Error != nil:
			return total, errors.New(resp.Error.Message)
		case resp.Incomplete != nil && resp.Incomplete.Reason == "content_filter":
			return total, ErrDeclined
		case resp.Incomplete != nil && r.Schema != "":
			return total, ErrTooLong
		}
		text, results, declined := o.read(resp.Output, r)
		if declined {
			return total, ErrDeclined
		}
		if len(results) == 0 {
			total.Text = strings.TrimSpace(text)
			return total, nil
		}
		// Nothing is stored there, so everything the model said, reasoning
		// included, goes back with the results.
		for _, item := range resp.Output {
			input = append(input, item)
		}
		input = append(input, results...)
	}
	return total, ErrRounds
}

// read takes an answer's text and carries out the tools it calls.
func (o *openaiProvider) read(items []json.RawMessage, r Request) (text string, results []any, declined bool) {
	for _, raw := range items {
		var item struct {
			Type, Name, Arguments string
			CallID                string `json:"call_id"`
			Content               []struct{ Type, Text string }
		}
		if json.Unmarshal(raw, &item) != nil {
			continue
		}
		switch item.Type {
		case "message":
			for _, c := range item.Content {
				switch c.Type {
				case "output_text":
					text += c.Text
				case "refusal":
					declined = true
				}
			}
		case "function_call":
			if r.Act != nil {
				out, _ := r.Act(item.Name, json.RawMessage(item.Arguments))
				results = append(results, object{"type": "function_call_output", "call_id": item.CallID, "output": out})
			}
		}
	}
	return text, results, declined
}

func openaiParts(parts []Part) []any {
	var out []any
	for _, p := range parts {
		switch {
		case p.File == nil:
			out = append(out, object{"type": "input_text", "text": p.Text})
		case p.File.MediaType == PDF:
			out = append(out, object{"type": "input_text", "text": p.File.Note + ": " + p.File.Name},
				object{"type": "input_file", "filename": p.File.Name, "file_data": "data:" + PDF + ";base64," + base64.StdEncoding.EncodeToString(p.File.Content)})
		default:
			out = append(out, object{"type": "input_text", "text": p.File.Note + ": " + p.File.Name + "\n<file>\n" + string(p.File.Content) + "\n</file>"})
		}
	}
	return out
}

// noCredit are the codes that say an account cannot pay until its owner
// does something; the other codes of the same status pass by themselves.
var noCredit = []string{"credit_balance_exhausted", "insufficient_quota", "billing_not_active", "api_key_spend_limit_exceeded",
	"project_spend_limit_exceeded", "organization_spend_limit_exceeded", "organization_usage_limit_exceeded"}

func (o *openaiProvider) Standing(status int, body []byte) (Standing, string) {
	var e struct {
		Error struct {
			Type, Message string
			Code          any `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	code, _ := e.Error.Code.(string)
	switch {
	case status == http.StatusUnauthorized:
		return Invalid, e.Error.Message
	case status == http.StatusTooManyRequests && (slices.Contains(noCredit, code) || slices.Contains(noCredit, e.Error.Type)):
		return OutOfCredit, e.Error.Message
	}
	return Unchanged, e.Error.Message
}

// Allowed is the one path the Codex CLI uses.
func (o *openaiProvider) Allowed(method, path string) bool {
	return method == http.MethodPost && path == "/v1/responses"
}

func (o *openaiProvider) Authorize(h http.Header, key string) {
	for _, name := range []string{"x-api-key", "OpenAI-Organization", "OpenAI-Project"} {
		h.Del(name)
	}
	h.Set("Authorization", "Bearer "+key)
}

func (o *openaiProvider) WorkerEnv(base, token string) []string {
	return []string{"CODEX_BASE_URL=" + base + "/v1", "CODEX_API_KEY=" + token}
}

// Watch reads the usage that comes with the end of an answer, streamed or
// not.
func (o *openaiProvider) Watch(resp *http.Response, report func(string, Usage)) {
	if resp.StatusCode >= 300 {
		return
	}
	resp.Body = &usageReader{ReadCloser: resp.Body, stream: strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream"), report: report}
}

type usageReader struct {
	io.ReadCloser
	stream bool
	line   []byte
	report func(string, Usage)
}

func (u *usageReader) Read(p []byte) (int, error) {
	n, err := u.ReadCloser.Read(p)
	u.line = append(u.line, p[:n]...)
	if u.stream {
		for {
			i := bytes.IndexByte(u.line, '\n')
			if i < 0 {
				break
			}
			u.event(u.line[:i])
			u.line = u.line[i+1:]
		}
	}
	if err != nil {
		if u.stream {
			u.event(u.line)
		} else {
			var r openaiResponse
			if json.Unmarshal(u.line, &r) == nil && r.Usage != nil {
				u.report(r.Model, r.Usage.usage())
			}
		}
		u.line = nil
	}
	return n, err
}

func (u *usageReader) event(line []byte) {
	data, ok := bytes.CutPrefix(line, []byte("data:"))
	// Most events are pieces of text; only the last ones carry usage.
	if !ok || !bytes.Contains(data, []byte(`"usage"`)) {
		return
	}
	var ev struct {
		Type     string         `json:"type"`
		Response openaiResponse `json:"response"`
	}
	if json.Unmarshal(data, &ev) != nil || ev.Response.Usage == nil {
		return
	}
	switch ev.Type {
	case "response.completed", "response.incomplete", "response.failed":
		u.report(ev.Response.Model, ev.Response.Usage.usage())
	}
}
