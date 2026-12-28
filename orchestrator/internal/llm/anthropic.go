package llm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const anthropicURL = "https://api.anthropic.com"

type anthropicProvider struct{ base *url.URL }

// NewAnthropic is Anthropic, at its own address unless baseURL names another.
func NewAnthropic(baseURL string) Provider {
	if baseURL == "" {
		baseURL = anthropicURL
	}
	return &anthropicProvider{mustURL(baseURL)}
}

func (a *anthropicProvider) ID() string        { return "anthropic" }
func (a *anthropicProvider) Name() string      { return "Anthropic" }
func (a *anthropicProvider) Engine() string    { return "claude" }
func (a *anthropicProvider) BaseURL() *url.URL { return a.base }
func (a *anthropicProvider) Key() KeyHelp {
	return KeyHelp{Prefix: "sk-ant-", ConsoleURL: "https://platform.claude.com/settings/keys"}
}

// CheckFormat takes only a Claude Console API key: a subscription sign-in
// token may not be used in another product, and an admin key can do far more
// than this needs.
func (a *anthropicProvider) CheckFormat(key string) error {
	switch {
	case strings.HasPrefix(key, "sk-ant-oat"):
		return errors.New("That is a Claude subscription sign-in token, which Anthropic does not allow in other products. Create an API key in the Claude Console (platform.claude.com) and paste that.")
	case strings.HasPrefix(key, "sk-ant-admin"):
		return errors.New("That is an admin key, which can manage your whole organisation. Create an ordinary API key in the Claude Console and paste that.")
	case !looksLikeKey(key, a.Key().Prefix):
		return errors.New("That does not look like an Anthropic API key. It starts with \"" + a.Key().Prefix + "\".")
	}
	return nil
}

func (a *anthropicProvider) client(key string, opts ...option.RequestOption) anthropic.Client {
	return anthropic.NewClient(append([]option.RequestOption{option.WithAPIKey(key), option.WithBaseURL(a.base.String())}, opts...)...)
}

// failed turns the SDK's error into the package's.
func (a *anthropicProvider) failed(key string, err error) error {
	var api *anthropic.Error
	if !errors.As(err, &api) {
		return err
	}
	standing, detail := a.Standing(api.StatusCode, []byte(api.RawJSON()))
	if detail == "" {
		detail = err.Error()
	}
	return &APIError{Provider: a.Name(), Status: api.StatusCode, Key: key, Standing: standing, Detail: detail}
}

// Models leaves out what cannot do everything the platform asks of a model.
func (a *anthropicProvider) Models(ctx context.Context, key string) ([]Model, error) {
	client := a.client(key, option.WithMaxRetries(1))
	out := []Model{}
	pages := client.Models.ListAutoPaging(ctx, anthropic.ModelListParams{})
	for pages.Next() {
		m := pages.Current()
		if m.Lifecycle == anthropic.ModelInfoLifecycleRetired || !m.Capabilities.Effort.Supported || !m.Capabilities.StructuredOutputs.Supported {
			continue
		}
		out = append(out, Model{ID: m.ID, Name: m.DisplayName, Line: string(m.Line), Released: m.CreatedAt,
			Retiring: m.Lifecycle == anthropic.ModelInfoLifecycleDeprecated})
	}
	if err := pages.Err(); err != nil {
		return nil, a.failed(key, err)
	}
	sortNewest(out)
	return out, nil
}

func (a *anthropicProvider) Probe(ctx context.Context, key, model string) error {
	client := a.client(key, option.WithMaxRetries(1))
	_, err := client.Messages.New(ctx, anthropic.MessageNewParams{Model: model, MaxTokens: 1,
		Messages: []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("ok"))}})
	if err != nil {
		return a.failed(key, err)
	}
	return nil
}

func (a *anthropicProvider) Complete(ctx context.Context, keys KeySource, r Request) (Response, error) {
	var total Response
	params := anthropic.MessageNewParams{
		Model:     r.Model,
		MaxTokens: r.MaxTokens,
		System:    []anthropic.TextBlockParam{{Text: r.System}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropicParts(r.Content)...)},
	}
	if r.Thorough {
		params.OutputConfig.Effort = "high"
	}
	if r.Schema != "" {
		// Current models reject a forced tool choice, so this is how a
		// one-shot call gets a guaranteed shape.
		var schema map[string]any
		if err := json.Unmarshal([]byte(r.Schema), &schema); err != nil {
			return total, err
		}
		params.OutputConfig.Format = anthropic.JSONOutputFormatParam{Schema: schema}
	}
	for _, t := range r.Tools {
		u := anthropic.ToolUnionParamOfTool(anthropic.ToolInputSchemaParam{Properties: t.Properties, Required: t.Required}, t.Name)
		u.OfTool.Description = anthropic.String(t.Description)
		params.Tools = append(params.Tools, u)
	}
	if r.WebSearches > 0 {
		params.Tools = append(params.Tools, anthropic.ToolUnionParam{OfWebSearchTool20260209: &anthropic.WebSearchTool20260209Param{MaxUses: anthropic.Int(r.WebSearches)}})
	}
	for range maxRounds {
		key, err := keys(ctx)
		if err != nil {
			return total, err
		}
		client := a.client(key)
		resp, err := client.Messages.New(ctx, params)
		if err != nil {
			return total, a.failed(key, err)
		}
		total.Usage.add(Usage{Input: resp.Usage.InputTokens, CacheRead: resp.Usage.CacheReadInputTokens,
			CacheWrite: resp.Usage.CacheCreationInputTokens, Output: resp.Usage.OutputTokens})
		switch resp.StopReason {
		case "refusal":
			return total, ErrDeclined
		case "schema_enforcement_failed":
			// Since the 5.6 models: what came back is not the shape asked for.
			return total, ErrShape
		case "max_tokens":
			if r.Schema != "" {
				return total, ErrTooLong
			}
		case "pause_turn": // a long search ended the turn early; go on with it
			params.Messages = append(params.Messages, resp.ToParam())
			continue
		}
		var text strings.Builder
		var results []anthropic.ContentBlockParamUnion
		for _, block := range resp.Content {
			switch b := block.AsAny().(type) {
			case anthropic.TextBlock:
				text.WriteString(b.Text)
			case anthropic.ToolUseBlock:
				if r.Act != nil {
					out, failed := r.Act(b.Name, b.Input)
					results = append(results, anthropic.NewToolResultBlock(b.ID, out, failed))
				}
			}
		}
		if len(results) == 0 {
			total.Text = strings.TrimSpace(text.String())
			return total, nil
		}
		params.Messages = append(params.Messages, resp.ToParam(), anthropic.NewUserMessage(results...))
	}
	return total, ErrRounds
}

func anthropicParts(parts []Part) []anthropic.ContentBlockParamUnion {
	var out []anthropic.ContentBlockParamUnion
	for _, p := range parts {
		if p.File == nil {
			out = append(out, anthropic.NewTextBlock(p.Text))
			continue
		}
		var b anthropic.ContentBlockParamUnion
		if p.File.MediaType == PDF {
			b = anthropic.NewDocumentBlock(anthropic.Base64PDFSourceParam{Data: base64.StdEncoding.EncodeToString(p.File.Content)})
		} else {
			b = anthropic.NewDocumentBlock(anthropic.PlainTextSourceParam{Data: string(p.File.Content)})
		}
		b.OfDocument.Title = anthropic.String(p.File.Name)
		b.OfDocument.Context = anthropic.String(p.File.Note)
		out = append(out, b)
	}
	return out
}

func (a *anthropicProvider) Standing(status int, body []byte) (Standing, string) {
	var e struct {
		Error struct{ Type, Message string } `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	switch {
	case status == http.StatusUnauthorized || e.Error.Type == "authentication_error":
		return Invalid, e.Error.Message
	// The older answer for no credit is a 400 that begins with this sentence.
	// Only the beginning counts: later text of a 400 can repeat what the
	// caller sent, and a worker must not be able to get a key marked.
	case status == http.StatusPaymentRequired || e.Error.Type == "billing_error",
		status == http.StatusBadRequest && e.Error.Type == "invalid_request_error" &&
			strings.HasPrefix(e.Error.Message, "Your credit balance is too low"):
		return OutOfCredit, e.Error.Message
	}
	return Unchanged, e.Error.Message
}

func (a *anthropicProvider) Allowed(method, path string) bool {
	switch {
	case method == http.MethodPost && (path == "/v1/messages" || path == "/v1/messages/count_tokens"):
		return true
	case method == http.MethodGet && path == "/v1/models":
		return true
	case method == http.MethodGet && strings.HasPrefix(path, "/v1/models/"):
		return modelID.MatchString(strings.TrimPrefix(path, "/v1/models/"))
	}
	return false
}

func (a *anthropicProvider) Authorize(h http.Header, key string) {
	h.Del("Authorization")
	h.Set("x-api-key", key)
}

func (a *anthropicProvider) WorkerEnv(base, token string) []string {
	return []string{"ANTHROPIC_BASE_URL=" + base, "ANTHROPIC_API_KEY=" + token}
}
