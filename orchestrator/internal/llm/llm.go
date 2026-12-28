// Package llm is the platform's one door to the companies whose models it
// uses. Provider is what the rest of the platform needs of such a company;
// anthropic.go and openai.go each implement it, and nothing outside this
// package knows a provider's addresses, key formats, request shapes or error
// codes. Adding a provider is a new implementation and its part of
// catalog.json.
//
// No provider holds a key: every call is made with the key it is given.
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Provider is one company's models, reached with a person's own API key.
type Provider interface {
	// ID names the provider in the database, the API and addresses.
	ID() string
	// Name is how people know the company.
	Name() string
	// Engine is the worker engine that runs an agent on this provider's models.
	Engine() string
	// Key says what a person needs to know to get a key.
	Key() KeyHelp

	// CheckFormat refuses text that is not an ordinary API key, before
	// anything is sent. The error is written for the person who typed it.
	CheckFormat(key string) error
	// Models are the models a key can use for agents, newest first. Listing
	// costs nothing, so it is also how a key is checked.
	Models(ctx context.Context, key string) ([]Model, error)
	// Probe makes the smallest call that costs anything, to learn whether
	// the account behind a key can pay.
	Probe(ctx context.Context, key, model string) error
	// Complete answers a request, carrying out the tools it offers.
	Complete(ctx context.Context, key KeySource, r Request) (Response, error)
	// Standing reads an error answer: whether it says that the key itself
	// can no longer pay.
	Standing(status int, body []byte) (Standing, string)

	// BaseURL is where the provider's API is.
	BaseURL() *url.URL
	// Allowed says whether a worker may reach a path of the API with a
	// person's key: what running an agent needs, and nothing that reads or
	// changes the rest of their account.
	Allowed(method, path string) bool
	// Authorize puts a key on a request, in place of anything the sender
	// said about who they are.
	Authorize(h http.Header, key string)
	// WorkerEnv tells the engine in a worker to reach the API at base with
	// its run token.
	WorkerEnv(base, token string) []string
}

// Meter is implemented by a provider whose engine cannot stop itself at a
// spending limit. The proxy then counts what each answer cost.
type Meter interface {
	// Watch reports what an answer used, before its last part is passed on.
	Watch(resp *http.Response, report func(model string, u Usage))
}

type KeyHelp struct {
	Prefix     string // what every key begins with
	ConsoleURL string // where a person makes one
}

// Model is a model as the provider's list has it.
type Model struct {
	ID, Name string
	Line     string // the family it belongs to; empty when it has none
	Released time.Time
	Retiring bool // it still works, and has an end date
}

// Usage counts tokens. Input is what was neither read from nor written to a
// cache; Output includes reasoning.
type Usage struct{ Input, CacheRead, CacheWrite, Output int64 }

func (u Usage) TotalInput() int64 { return u.Input + u.CacheRead + u.CacheWrite }

func (u *Usage) add(v Usage) {
	u.Input += v.Input
	u.CacheRead += v.CacheRead
	u.CacheWrite += v.CacheWrite
	u.Output += v.Output
}

// KeySource gives the key for the next request. It is asked every time, so
// a key taken away in the middle of a long answer is not used again.
type KeySource func(context.Context) (string, error)

// Request is one question to a model.
type Request struct {
	Model, System string
	Content       []Part // the user's turn
	MaxTokens     int64  // of the answer, without reasoning
	// Thorough asks for more thought than the model gives by itself.
	Thorough bool
	// Schema is a JSON Schema the answer must match. The answer is then JSON.
	Schema string
	// Tools the model may call. Act carries one out; what it returns goes
	// back to the model.
	Tools []Tool
	Act   func(name string, input json.RawMessage) (result string, failed bool)
	// WebSearches is how often the model may search the web.
	WebSearches int64
}

// Part is a piece of the user's turn: text, or a file.
type Part struct {
	Text string
	File *File
}

func Text(s string) []Part { return []Part{{Text: s}} }

const PDF = "application/pdf"

type File struct {
	Name, MediaType string
	Content         []byte
	Note            string // what the file is, for the model
}

type Tool struct {
	Name, Description string
	Properties        map[string]any
	Required          []string
}

type Response struct {
	Text  string
	Usage Usage
}

// Rounds bound how often one request goes back to the model.
const maxRounds = 8

var (
	// ErrDeclined is returned when the model declines to answer at all.
	ErrDeclined = errors.New("the model declined to answer")
	ErrTooLong  = errors.New("the answer was too long; try a shorter text or split it")
	ErrShape    = errors.New("the model's answer was not in the right form; try again")
	ErrRounds   = errors.New("the model did not finish answering")
)

// Standing is how a key stands with its provider.
type Standing string

const (
	Unchanged   Standing = ""
	Valid       Standing = "valid"
	Invalid     Standing = "invalid"
	OutOfCredit Standing = "out_of_credit"
)

// APIError is an error answer from a provider.
type APIError struct {
	Provider string
	Status   int
	Key      string // the key the request was sent with
	Standing Standing
	Detail   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s answered %d: %s", e.Provider, e.Status, e.Detail)
}

// Refused reports whether the provider does not accept the key at all.
func (e *APIError) Refused() bool {
	return e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden
}

// CleanPath is the API path of a request a worker sent under prefix. It is
// taken as it was sent: anything encoded ("%2e"), any dot segment and any
// extra slash is refused, so a path cannot pass Allowed and mean something
// else to the provider.
func CleanPath(u *url.URL, prefix string) (string, bool) {
	sent := u.EscapedPath()
	if !strings.HasPrefix(sent, prefix+"/") || strings.ContainsAny(sent, `%\`) || strings.Contains(sent, "..") || strings.Contains(sent, "//") {
		return "", false
	}
	return strings.TrimPrefix(sent, prefix), true
}

// modelID is one path segment naming a model.
var modelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func mustURL(s string) *url.URL {
	u, err := url.Parse(strings.TrimRight(s, "/"))
	if err != nil || u.Host == "" {
		panic("not an address: " + s)
	}
	return u
}

// looksLikeKey is what every provider's key has in common.
func looksLikeKey(key, prefix string) bool {
	return strings.HasPrefix(key, prefix) && len(key) >= 20 && !strings.ContainsAny(key, " \t\r\n")
}
