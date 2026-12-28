package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"melechetai/internal/store"
)

const goodKey = "sk-ant-api03-good-models-000000"

// A default model is the newest of its line without anyone choosing it, until
// the admin holds it at another.
func TestDefaultsFollowTheNewestModel(t *testing.T) {
	w := newKeyWorld(t)
	ctx := context.Background()
	admin := w.person("admin", goodKey)
	anthropic := w.e.cfg.Providers[0]
	now := func() string { return w.e.tierModel(ctx, admin, anthropic, "opus") }
	set := func(tier, provider, model string) error {
		return w.e.SetTiers(ctx, admin, []TierChange{{tier, provider, model}})
	}
	t.Cleanup(func() { _ = set("opus", "anthropic", "") }) // the database is shared with the other tests

	if got := now(); got != "claude-opus-5-6" {
		t.Errorf("opus is %s, want the newest", got)
	}
	c := w.e.ModelCatalog(ctx, admin)
	if len(c.Available) != 5 {
		t.Fatalf("offered %d models, want the 5 that support effort: %+v", len(c.Available), c.Available)
	}
	if len(c.Tiers[0].Choices) != 1 || !c.Tiers[0].Choices[0].Automatic || len(c.Tiers[0].Choices[0].Options) != 2 {
		t.Errorf("the choices for Opus are %+v", c.Tiers[0].Choices)
	}

	for _, bad := range [][3]string{{"opus", "anthropic", "claude-sonnet-5-6"}, {"sonnet", "anthropic", "claude-nothing"},
		{"best", "anthropic", "claude-opus-5-6"}, {"opus", "nobody", "claude-opus-5-6"}, {"opus", "openai", "gpt-6.3-astra"}} {
		if err := set(bad[0], bad[1], bad[2]); !errors.As(err, &ErrInvalid{}) {
			t.Errorf("%v was accepted: %v", bad, err)
		}
	}
	if err := set("opus", "anthropic", "claude-opus-5-5"); err != nil {
		t.Fatal(err)
	}
	if got := now(); got != "claude-opus-5-5" {
		t.Errorf("held at Opus 5.5, opus is %s", got)
	}
	// It survives a restart.
	again := New(w.e.cfg, w.st, w.pii, w.e.hub, w.e.notify)
	if err := again.loadTiers(ctx); err != nil || again.heldAt("anthropic", "opus") != "claude-opus-5-5" {
		t.Errorf("after a restart opus is held at %q (%v)", again.heldAt("anthropic", "opus"), err)
	}
	if err := set("opus", "anthropic", ""); err != nil || now() != "claude-opus-5-6" {
		t.Errorf("released, opus is %s (%v)", now(), err)
	}

	// A model released while the platform runs is picked up by itself.
	w.stub.mu.Lock()
	w.stub.models = strings.Replace(stubModels, `"data":[`, `"data":[{"type": "model", "id": "claude-opus-7", "display_name": "Claude Opus 7", "line": "opus", "created_at": "2027-06-01T00:00:00Z", "lifecycle": "active", "capabilities": {"effort": {"supported": true}, "structured_outputs": {"supported": true}}},`, 1)
	w.stub.mu.Unlock()
	of := keyOf{admin, "anthropic"}
	v, _ := w.e.offers.Load(of)
	old := v.(offeredList)
	old.until = time.Now().Add(-time.Second)
	w.e.offers.Store(of, old)
	now() // answers from the old list and asks for a new one
	for range 100 {
		if now() == "claude-opus-7" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("a new model was not picked up; opus is still %s", now())
}

func TestEditingAnAgent(t *testing.T) {
	w := newKeyWorld(t)
	ctx, q := context.Background(), w.st.Q()
	alice := w.person("alice", goodKey)
	keySeq++
	slug := fmt.Sprintf("editable-%d", keySeq)
	w.agentOf(alice, slug)
	agent := func() store.Agent { return must(q.Agent(ctx, slug)) }

	if err := w.e.UpdateAgent(ctx, alice, agent(), store.AgentPatch{Model: ptr("claude-opus-5-6"), Instructions: ptr(" New text. "),
		PlannerPicksModel: ptr(false), Tools: []string{}, Skills: []string{"Copy Writing", "copy-writing"}}); err != nil {
		t.Fatal(err)
	}
	a := agent()
	if a.Model != "claude-opus-5-6" || a.Instructions != "New text." || a.PlannerPicksModel || len(a.Skills) != 1 || a.Name != slug {
		t.Errorf("stored %+v", a)
	}
	if a.ApprovedAt == nil {
		t.Error("editing withdrew the approval")
	}
	// The planner's tier counts only for an agent that lets it.
	k := store.Task{ModelTier: "haiku"}
	if got := TaskModel(k, a); got != "claude-opus-5-6" {
		t.Errorf("an agent with a model of its own runs on %s", got)
	}
	a.PlannerPicksModel = true
	if got := TaskModel(k, a); got != "haiku" {
		t.Errorf("the planner's choice was ignored: %s", got)
	}
	for what, p := range map[string]store.AgentPatch{
		"an empty name":        {Name: ptr("  ")},
		"a name of two lines":  {Name: ptr("a\nb")},
		"an unknown model":     {Model: ptr("claude-nothing")},
		"an unknown tool":      {Tools: []string{"Sudo"}},
		"no skills":            {Skills: []string{}},
		"endless instructions": {Instructions: ptr(strings.Repeat("x", 20001))},
	} {
		if err := w.e.UpdateAgent(ctx, alice, agent(), p); !errors.As(err, &ErrInvalid{}) {
			t.Errorf("%s was accepted: %v", what, err)
		}
	}
}

// A built-in agent keeps the admin's text when the platform starts again,
// until it is given its original back.
func TestAnEditedBuiltInAgentSurvivesRestart(t *testing.T) {
	w := newKeyWorld(t)
	ctx, q := context.Background(), w.st.Q()
	if err := w.e.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	builder := must(q.Agent(ctx, "builder"))
	t.Cleanup(func() {
		_ = q.UpdateAgent(ctx, "builder", store.AgentPatch{Model: &builder.Model, PlannerPicksModel: &builder.PlannerPicksModel})
		_ = w.e.ResetAgent(ctx, builder)
	})
	if err := w.e.UpdateAgent(ctx, "", builder, store.AgentPatch{Model: ptr("opus")}); err != nil {
		t.Fatal(err)
	}
	if TaskModel(store.Task{ModelTier: "haiku"}, must(q.Agent(ctx, "builder"))) != "opus" {
		t.Error("the planner still overrides the model chosen for the agent")
	}
	if must(q.Agent(ctx, "builder")).EditedAt != nil {
		t.Error("changing only the model stops the instructions from being updated")
	}
	if err := w.e.UpdateAgent(ctx, "", builder, store.AgentPatch{Instructions: ptr("Mine.")}); err != nil {
		t.Fatal(err)
	}
	if err := w.e.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	if a := must(q.Agent(ctx, "builder")); a.Instructions != "Mine." || a.Model != "opus" || a.EditedAt == nil {
		t.Errorf("after a restart: %q on %s", a.Instructions, a.Model)
	}
	if err := w.e.ResetAgent(ctx, builder); err != nil {
		t.Fatal(err)
	}
	if a := must(q.Agent(ctx, "builder")); a.Instructions != builder.Instructions || a.EditedAt != nil || a.Model != "opus" {
		t.Errorf("after restoring: %q on %s", a.Instructions, a.Model)
	}
	if err := w.e.UpdateAgent(ctx, "", builder, store.AgentPatch{Tools: []string{"Read"}}); err == nil {
		t.Error("the tools of a built-in agent were changed")
	}
}
