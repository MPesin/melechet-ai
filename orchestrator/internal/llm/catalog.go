package llm

import (
	_ "embed"
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"
)

// The catalog is what the providers' APIs do not say: which model line each
// default stands for, what models cost, and which model to use while a
// provider's list cannot be read. Everything else about models comes from
// the providers' own lists, so a new model needs no change here.

//go:embed catalog.json
var catalogJSON []byte

type catalogFile struct {
	Tiers     []string                    `json:"tiers"`
	Providers map[string]*providerCatalog `json:"providers"`
}

type providerCatalog struct {
	// Models picks the models meant for agents out of a list that has no
	// such information. Its groups "version" and "line" name a model's parts.
	Models    string            `json:"models"`
	NotAgents []string          `json:"not_agents"`
	Lines     map[string]string `json:"lines"`    // tier -> model line
	Fallback  map[string]string `json:"fallback"` // tier -> model id
	Prices    map[string]Price  `json:"prices"`
	// Guesses stand in for a model with no price yet, first match first: at
	// least the highest recent price of its line, so spending does not pass
	// a budget unseen.
	Guesses []struct {
		Match string `json:"match"`
		Price
	} `json:"guesses"`
	LongContext *struct {
		Above       int64   `json:"above"`
		InputTimes  float64 `json:"input_times"`
		OutputTimes float64 `json:"output_times"`
	} `json:"long_context"`

	pattern *regexp.Regexp
}

// Price is in USD per million tokens. A cached price left out is the input
// price.
type Price struct {
	Input      float64 `json:"input"`
	Cached     float64 `json:"cached"`
	CacheWrite float64 `json:"cache_write"`
	Output     float64 `json:"output"`
}

var catalog = func() catalogFile {
	var c catalogFile
	if err := json.Unmarshal(catalogJSON, &c); err != nil {
		panic("llm/catalog.json: " + err.Error())
	}
	for _, p := range c.Providers {
		if p.Models != "" {
			p.pattern = regexp.MustCompile(p.Models)
		}
	}
	return c
}()

// Tiers are the names of the default models, strongest first. Each stands
// for one model of every provider.
func Tiers() []string { return slices.Clone(catalog.Tiers) }

func IsTier(name string) bool { return slices.Contains(catalog.Tiers, name) }

// PriceOf is a model's price. known is false when it is a guess, which is
// good for limits and must not be shown as the model's price.
func PriceOf(provider, model string) (p Price, known bool) {
	c := catalog.Providers[provider]
	if c == nil {
		return Price{}, false
	}
	if p, ok := c.Prices[model]; ok {
		return p, true
	}
	// A dated snapshot costs what the model it is a snapshot of does.
	if m := snapshot.FindStringSubmatch(model); m != nil {
		if p, ok := c.Prices[m[1]]; ok {
			return p, true
		}
	}
	for _, g := range c.Guesses {
		if ok, _ := path.Match(g.Match, model); ok {
			return g.Price, false
		}
	}
	return Price{}, false
}

var snapshot = regexp.MustCompile(`^(.+?)-(?:\d{8}|\d{4}-\d{2}-\d{2})$`)

// Cost is what one request cost in USD.
func Cost(provider, model string, u Usage) float64 {
	p, _ := PriceOf(provider, model)
	if p.Cached == 0 {
		p.Cached = p.Input
	}
	if p.CacheWrite == 0 {
		p.CacheWrite = p.Input
	}
	in := float64(u.Input)*p.Input + float64(u.CacheRead)*p.Cached + float64(u.CacheWrite)*p.CacheWrite
	out := float64(u.Output) * p.Output
	if c := catalog.Providers[provider]; c != nil && c.LongContext != nil && u.TotalInput() > c.LongContext.Above {
		in *= c.LongContext.InputTimes
		out *= c.LongContext.OutputTimes
	}
	return (in + out) / 1e6
}

// Fallback is the model a tier stands for while the provider's list cannot
// be read.
func Fallback(provider, tier string) string { return catalog.Providers[provider].Fallback[tier] }

// OfTier are the models of a list that a tier can stand for, in the list's order.
func OfTier(provider, tier string, models []Model) []Model {
	line := catalog.Providers[provider].Lines[tier]
	var out []Model
	for _, m := range models {
		if m.Line != "" && m.Line == line {
			out = append(out, m)
		}
	}
	return out
}

// Newest is the model a tier stands for by itself: the newest of its line
// that the provider has not begun to retire. Empty when there is none.
func Newest(provider, tier string, models []Model) string {
	of := OfTier(provider, tier, models)
	for _, m := range of {
		if !m.Retiring {
			return m.ID
		}
	}
	if len(of) > 0 {
		return of[0].ID
	}
	return ""
}

// sortNewest puts the newest model first.
func sortNewest(models []Model) {
	slices.SortStableFunc(models, func(a, b Model) int { return b.Released.Compare(a.Released) })
}

// parse reads a model's line and display name from its id, for a provider
// whose list says neither. ok is false for a model that is not for agents.
func (c *providerCatalog) parse(id string) (line, name string, ok bool) {
	m := c.pattern.FindStringSubmatch(id)
	if m == nil {
		return "", "", false
	}
	line = m[c.pattern.SubexpIndex("line")]
	if slices.Contains(c.NotAgents, line) {
		return "", "", false
	}
	name = "GPT-" + m[c.pattern.SubexpIndex("version")]
	if line != "" {
		name += " " + strings.ToUpper(line[:1]) + line[1:]
	}
	return line, name, true
}
