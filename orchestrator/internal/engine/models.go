package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"melechetai/api"
	"melechetai/internal/llm"
	"melechetai/internal/store"
)

// Models. An agent is set to a tier (opus, sonnet, haiku: the default models)
// or to one exact model.
//
// A tier stands for one model of each provider, and whoever pays decides the
// provider: a person's defaults are the models of the company they have a key
// for. Which model that is follows the provider's own list, always the newest
// of the tier's line, so a model released tomorrow is used without a change
// here. The admin can hold a tier at one model instead (Admin page).
//
// An exact model belongs to one provider. When the payer has no key for it,
// the agent runs on their default model instead.

// The tiers the platform itself asks for.
const (
	workTier  = "sonnet" // chat answers, briefings, and an agent whose own model the payer cannot use
	cheapTier = "haiku"  // the acceptance check, and trying a key
)

func tierOr(name, fallback string) string {
	if llm.IsTier(name) {
		return name
	}
	return fallback
}

func tierSetting(provider, tier string) string { return "model:" + provider + ":" + tier }

// loadTiers reads the admin's choices at start-up.
func (e *Engine) loadTiers(ctx context.Context) error {
	for _, p := range e.cfg.Providers {
		for _, tier := range llm.Tiers() {
			key := tierSetting(p.ID(), tier)
			id, err := e.st.Q().Setting(ctx, key)
			if errors.Is(err, store.ErrNotFound) {
				continue
			} else if err != nil {
				return err
			}
			e.held.Store(key, id)
		}
	}
	return nil
}

// heldAt is the model the admin holds a tier at, or empty when it follows
// the newest.
func (e *Engine) heldAt(provider, tier string) string {
	id, _ := e.held.Load(tierSetting(provider, tier))
	s, _ := id.(string)
	return s
}

// providerOf is whose models a person's defaults are.
func (e *Engine) providerOf(ctx context.Context, userID string) llm.Provider {
	if u, err := e.st.Q().User(ctx, userID); err == nil && u.ModelProvider != "" {
		if p, err := e.provider(u.ModelProvider); err == nil {
			return p
		}
	}
	if keys, err := e.pii.APIKeys(ctx, userID); err == nil {
		for _, p := range e.cfg.Providers {
			if _, ok := keys[p.ID()]; ok {
				return p
			}
		}
	}
	return e.cfg.Providers[0]
}

// tierModel is the model a tier stands for when a person pays.
func (e *Engine) tierModel(ctx context.Context, userID string, p llm.Provider, tier string) string {
	if id := e.heldAt(p.ID(), tier); id != "" {
		return id
	}
	models, _ := e.offeredTo(ctx, userID, p)
	if id := llm.Newest(p.ID(), tier, models); id != "" {
		return id
	}
	return llm.Fallback(p.ID(), tier)
}

// pick decides what a call or run uses: the provider and the exact model,
// for an agent set to choice when payer pays.
func (e *Engine) pick(ctx context.Context, payer string, agent store.Agent, choice string) (llm.Provider, string) {
	if !llm.IsTier(choice) {
		for _, p := range e.cfg.Providers {
			if p.Engine() != agent.Provider {
				continue
			}
			if _, err := e.pii.APIKeyInfo(ctx, payer, p.ID()); !errors.Is(err, store.ErrNotFound) {
				return p, choice
			}
		}
		choice = workTier
	}
	p := e.providerOf(ctx, payer)
	return p, e.tierModel(ctx, payer, p, choice)
}

// ModelFor is the engine and model an agent set to choice uses when a person
// pays, for showing it.
func (e *Engine) ModelFor(ctx context.Context, userID string, agent store.Agent, choice string) (engine, model string) {
	p, model := e.pick(ctx, userID, agent, choice)
	return p.Engine(), model
}

// TaskModel is what a ticket's task runs on: the tier the planner picked for
// it, unless its agent always runs on its own model.
func TaskModel(k store.Task, agent store.Agent) string {
	if llm.IsTier(k.ModelTier) && agent.PlannerPicksModel {
		return k.ModelTier
	}
	return agent.Model
}

type offeredList struct {
	models []llm.Model
	err    error
	until  time.Time
}

// offeredTo is which models a person's key can use, newest first. The answer
// is kept for a while. When it is old, it is still given at once and a new
// one is fetched behind it: the scheduler asks while it holds its lock.
func (e *Engine) offeredTo(ctx context.Context, userID string, p llm.Provider) ([]llm.Model, error) {
	of := keyOf{userID, p.ID()}
	if v, ok := e.offers.Load(of); ok {
		c := v.(offeredList)
		if time.Now().After(c.until) {
			if _, busy := e.asking.LoadOrStore(of, true); !busy {
				go func() {
					defer e.asking.Delete(of)
					e.askOffers(context.WithoutCancel(ctx), userID, p, c.models)
				}()
			}
		}
		if len(c.models) > 0 {
			return c.models, nil
		}
		return nil, c.err
	}
	return e.askOffers(ctx, userID, p, nil)
}

func (e *Engine) askOffers(ctx context.Context, userID string, p llm.Provider, old []llm.Model) ([]llm.Model, error) {
	key, err := e.usableKey(ctx, userID, p.ID())
	if err != nil {
		return old, ErrKey{e.keyTroubleWith(ctx, userID, p)}
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	models, err := p.Models(ctx, key)
	if err != nil {
		e.noteError(ctx, p, userID, err)
		slog.Warn("could not list models", "provider", p.ID(), "err", err)
		e.offers.Store(keyOf{userID, p.ID()}, offeredList{old, err, time.Now().Add(time.Minute)})
		return old, err
	}
	e.offers.Store(keyOf{userID, p.ID()}, offeredList{models, nil, time.Now().Add(10 * time.Minute)})
	return models, nil
}

func modelOption(p llm.Provider, id, name string) api.ModelOption {
	o := api.ModelOption{Id: id, Name: name, Provider: p.ID(), ProviderName: p.Name()}
	if price, known := llm.PriceOf(p.ID(), id); known {
		o.InputUsd, o.OutputUsd = &price.Input, &price.Output
	}
	return o
}

// noOffers says why the list of models could not be read.
func noOffers(p llm.Provider, err error) string {
	var key ErrKey
	if errors.As(err, &key) {
		return "The list of models comes from " + p.Name() + " through your own API key, and you have no usable one. Add it under Settings."
	}
	return p.Name() + " could not be reached for the list of models. Try again in a moment."
}

// withKeys are the providers a person has a key for.
func (e *Engine) withKeys(ctx context.Context, userID string) []llm.Provider {
	keys, _ := e.pii.APIKeys(ctx, userID)
	var out []llm.Provider
	for _, p := range e.cfg.Providers {
		if _, ok := keys[p.ID()]; ok {
			out = append(out, p)
		}
	}
	return out
}

// ModelCatalog is what each tier stands for and what else there is, as the
// person's own keys see it. The caller fills in CanChange.
func (e *Engine) ModelCatalog(ctx context.Context, userID string) api.ModelCatalog {
	out := api.ModelCatalog{Tiers: []api.ModelTier{}, Available: []api.ModelOption{}, Tools: agentTools}
	providers := e.withKeys(ctx, userID)
	var notes []string
	if len(providers) == 0 {
		notes = append(notes, "The list of models comes from the model providers through your own API key, and you have none yet. Add one under Settings.")
	}
	offers := map[string][]llm.Model{}
	for _, p := range providers {
		models, err := e.offeredTo(ctx, userID, p)
		if err != nil && len(models) == 0 {
			notes = append(notes, noOffers(p, err))
		}
		offers[p.ID()] = models
		for _, m := range models {
			out.Available = append(out.Available, modelOption(p, m.ID, m.Name))
		}
	}
	if len(notes) > 0 {
		note := strings.Join(notes, " ")
		out.Note = &note
	}
	mine := e.providerOf(ctx, userID)
	for _, tier := range llm.Tiers() {
		t := api.ModelTier{Tier: api.ModelTierName(tier), Choices: []api.ModelTierChoice{}}
		option := func(p llm.Provider, id string) api.ModelOption {
			for _, m := range offers[p.ID()] {
				if m.ID == id {
					return modelOption(p, id, m.Name)
				}
			}
			return modelOption(p, id, id)
		}
		t.Model = option(mine, e.tierModel(ctx, userID, mine, tier))
		for _, p := range providers {
			c := api.ModelTierChoice{Provider: p.ID(), ProviderName: p.Name(), Options: []api.ModelOption{},
				Model: option(p, e.tierModel(ctx, userID, p, tier)), Automatic: e.heldAt(p.ID(), tier) == ""}
			for _, m := range llm.OfTier(p.ID(), tier, offers[p.ID()]) {
				c.Options = append(c.Options, modelOption(p, m.ID, m.Name))
			}
			t.Choices = append(t.Choices, c)
		}
		out.Tiers = append(out.Tiers, t)
	}
	return out
}

// TierChange holds a tier at one model of a provider, or with no model lets
// it follow the provider's newest.
type TierChange struct{ Tier, Provider, Model string }

// SetTiers changes the default models, for the whole platform.
func (e *Engine) SetTiers(ctx context.Context, userID string, changes []TierChange) error {
	for _, c := range changes {
		if !llm.IsTier(c.Tier) {
			return invalid("there is no default model %q", c.Tier)
		}
		p, err := e.provider(c.Provider)
		if err != nil {
			return err
		}
		if c.Model == "" || c.Model == e.heldAt(c.Provider, c.Tier) {
			continue
		}
		models, err := e.offeredTo(ctx, userID, p)
		if err != nil {
			return invalid("%s", noOffers(p, err))
		}
		if !slices.ContainsFunc(llm.OfTier(p.ID(), c.Tier, models), func(m llm.Model) bool { return m.ID == c.Model }) {
			return invalid("%q is not a model that this default can stand for and your %s API key can use", c.Model, p.Name())
		}
	}
	err := e.st.Tx(ctx, func(q store.Q) error {
		for _, c := range changes {
			if err := q.SetSetting(ctx, tierSetting(c.Provider, c.Tier), c.Model); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, c := range changes {
		was := e.heldAt(c.Provider, c.Tier)
		e.held.Store(tierSetting(c.Provider, c.Tier), c.Model)
		if was != c.Model {
			_ = e.st.Q().AddFleetEvent(ctx, "model", fmt.Sprintf("%s (%s): %s -> %s", c.Tier, c.Provider, orNewest(was), orNewest(c.Model)))
		}
	}
	e.hub.ActivityAll(ctx, "agent")
	return nil
}

func orNewest(id string) string {
	if id == "" {
		return "the newest"
	}
	return id
}

// --- editing an agent ---

// agentTools are the built-in tools an agent can be given.
var agentTools = []string{"Read", "Write", "Edit", "Glob", "Grep", "Bash", "WebSearch", "WebFetch"}

var control = regexp.MustCompile(`[\x00-\x1f\x7f]`)

// text checks one text field of an agent and trims it.
func text(field **string, what string, most int) error {
	if *field == nil {
		return nil
	}
	s := strings.TrimSpace(**field)
	switch {
	case s == "":
		return invalid("%s cannot be empty", what)
	case len([]rune(s)) > most:
		return invalid("%s can be at most %d characters", what, most)
	case strings.ContainsRune(s, 0):
		return invalid("%s has a character that cannot be stored", what)
	}
	*field = &s
	return nil
}

// UpdateAgent changes an agent's definition for the runs that start from now
// on. The caller has checked that the person may change it.
func (e *Engine) UpdateAgent(ctx context.Context, userID string, a store.Agent, p store.AgentPatch) error {
	if err := errors.Join(text(&p.Name, "The name", 60), text(&p.Purpose, "The purpose", 2000), text(&p.Instructions, "The instructions", 20000)); err != nil {
		return invalid("%s", err)
	}
	// The name signs the agent's commits.
	if p.Name != nil && (control.MatchString(*p.Name) || strings.ContainsAny(*p.Name, "<>")) {
		return invalid("The name must be one line, without < or >")
	}
	if a.CreatedBy == "system" && (p.Tools != nil || p.Skills != nil) {
		return invalid("The tools and skills of the built-in team cannot be changed: its checks depend on them")
	}
	if p.PlannerPicksModel != nil && a.Role != "implementer" {
		return invalid("The planner picks models only for agents that do tasks")
	}
	if p.Tools != nil {
		for _, tool := range p.Tools {
			if !slices.Contains(agentTools, tool) && !slices.Contains(a.Tools, tool) {
				return invalid("There is no tool %q", tool)
			}
		}
		p.Tools = unique(p.Tools)
	}
	if p.Skills != nil {
		skills := []string{}
		for _, s := range p.Skills {
			if s = slugify(s); s != "" {
				skills = append(skills, s)
			}
		}
		if skills = unique(skills); len(skills) == 0 || len(skills) > 20 {
			return invalid("An agent needs between 1 and 20 skills: the planner matches tasks to them")
		}
		p.Skills = skills
	}
	if p.Model != nil && *p.Model != a.Model && !llm.IsTier(*p.Model) {
		engine, err := e.engineOf(ctx, userID, *p.Model)
		if err != nil {
			return err
		}
		p.Engine = &engine
	}
	// Whoever chooses a model for an agent wants it used in tickets too.
	if p.Model != nil && p.PlannerPicksModel == nil && a.Role == "implementer" {
		p.PlannerPicksModel = new(bool)
	}
	if err := e.st.Q().UpdateAgent(ctx, a.Slug, p); err != nil {
		return err
	}
	_ = e.st.Q().AddFleetEvent(ctx, "edit", a.Slug+" was edited")
	e.agentChanged(ctx, a)
	return nil
}

// engineOf finds the engine that runs an exact model, among the models a
// person's keys can use.
func (e *Engine) engineOf(ctx context.Context, userID, model string) (string, error) {
	why := "Add an API key under Settings to choose a model"
	for _, p := range e.withKeys(ctx, userID) {
		models, err := e.offeredTo(ctx, userID, p)
		if err != nil {
			why = noOffers(p, err)
			continue
		}
		if slices.ContainsFunc(models, func(m llm.Model) bool { return m.ID == model }) {
			return p.Engine(), nil
		}
		why = fmt.Sprintf("%q is not a model your API key can use", model)
	}
	return "", invalid("%s", why)
}

func unique(list []string) []string {
	out := []string{}
	for _, s := range list {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// ResetAgent gives a built-in agent the text the platform ships.
func (e *Engine) ResetAgent(ctx context.Context, a store.Agent) error {
	for _, original := range builtinTeam() {
		if original.Slug != a.Slug || a.CreatedBy != "system" {
			continue
		}
		if err := e.st.Q().ResetAgent(ctx, original); err != nil {
			return err
		}
		_ = e.st.Q().AddFleetEvent(ctx, "edit", a.Slug+" was restored to the original")
		e.agentChanged(ctx, a)
		return nil
	}
	return invalid("Only a built-in agent has an original to go back to")
}
