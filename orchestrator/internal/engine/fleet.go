package engine

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"melechetai/api"
	"melechetai/internal/hub"
	"melechetai/internal/store"
	"melechetai/internal/view"
)

// stuckAfter is how long a running agent may go without a heartbeat.
const stuckAfter = 2 * time.Minute

// reconcile runs once at start-up: runs whose worker did not survive a
// restart are failed, so the scheduler retries them.
func (e *Engine) reconcile(ctx context.Context) {
	live, err := e.st.Q().LiveRuns(ctx)
	if err != nil {
		return
	}
	containers, _ := e.docker.ListWorkers(ctx)
	running := map[string]string{}
	for _, c := range containers {
		if c.State == "running" {
			running[c.Labels[runLabel]] = c.Id
		}
	}
	for _, r := range live {
		if id, ok := running[r.ID]; ok {
			// A new orchestrator container is on none of the run networks
			// yet: join the worker's again, or it could not reach us.
			if e.cfg.RunNetworks {
				if err := e.docker.connect(ctx, runNetName(r.ID), e.cfg.SelfContainer, e.selfAliases()); err != nil {
					slog.Warn("rejoin run network", "run", r.ID, "err", err)
				}
			}
			go e.watchContainer(context.WithoutCancel(ctx), r.ID, id)
			continue
		}
		e.Finish(ctx, r.ID, store.RunResult{Status: "failed", Error: "the worker was gone after an orchestrator restart"})
	}
}

// watch is the health check: stuck agents are stopped and their work is
// rescheduled; containers nobody owns are removed.
func (e *Engine) watch(ctx context.Context) {
	q := e.st.Q()
	live, err := q.LiveRuns(ctx)
	if err != nil {
		return
	}
	owned := map[string]bool{}
	for _, r := range live {
		owned[r.ID] = true
		last := r.CreatedAt
		if r.HeartbeatAt != nil {
			last = *r.HeartbeatAt
		}
		if silent := time.Since(last); silent > stuckAfter {
			if r.ContainerID != nil {
				_ = e.docker.Remove(ctx, *r.ContainerID)
			}
			secs := silent.Seconds()
			slog.Warn("stuck run stopped", "run", r.ID, "agent", r.AgentSlug, "silent_seconds", int(secs))
			_ = q.AddFleetEvent(ctx, "stuck", fmt.Sprintf("%s run %s silent for %ds", r.AgentSlug, r.ID, int(secs)))
			e.Finish(ctx, r.ID, store.RunResult{Status: "stuck", Error: fmt.Sprintf("no heartbeat for %ds; the agent was stopped", int(secs)), DetectSeconds: &secs})
		}
	}
	containers, err := e.docker.ListWorkers(ctx)
	if err != nil {
		return
	}
	e.sweepRunNetworks(ctx, owned)
	for _, c := range containers {
		if !owned[c.Labels[runLabel]] && c.State == "running" {
			_ = e.docker.Remove(ctx, c.Id)
			_ = q.AddFleetEvent(ctx, "orphan_reaped", "container "+c.Id[:12]+" had no live run")
			slog.Warn("orphan container removed", "container", c.Id[:12])
		}
	}
	_ = q.DeleteExpiredSessions(ctx)
	_ = e.pii.DeleteExpiredEmailLinks(ctx)
}

// FleetSummary is the fleet dashboard as one person sees it: the health,
// error rate and spend of the projects they are a member of.
func (e *Engine) FleetSummary(ctx context.Context, userID string) (api.FleetSummary, error) {
	q := e.st.Q()
	u, err := q.User(ctx, userID)
	if err != nil {
		return api.FleetSummary{}, err
	}
	s, err := q.FleetStats(ctx, userID, q.UserTimezone(ctx, userID).String(), u.IsAdmin)
	if err != nil {
		return api.FleetSummary{}, err
	}
	out := api.FleetSummary{AgentsTotal: s.AgentsTotal, AgentsOwned: s.AgentsOwned, OrphansReaped: s.OrphansReaped, RunningRuns: s.RunningRuns,
		Runs24h: s.Runs24h, FailedRuns24h: s.FailedRuns24h, StuckRuns24h: s.StuckRuns24h, MeanDetectSeconds: s.MeanDetectSeconds,
		SpendTodayUsd: s.SpendToday, SpendMonthUsd: s.SpendMonth, ActiveRuns: []api.Run{}, Alerts: []string{}}
	if s.Runs24h > 0 {
		out.ErrorRate24h = float64(s.FailedRuns24h) / float64(s.Runs24h)
	}
	live, _ := q.LiveRunsFor(ctx, userID)
	for _, r := range live {
		out.ActiveRuns = append(out.ActiveRuns, view.Run(r))
	}
	if s.AgentsOwned < s.AgentsTotal {
		out.Alerts = append(out.Alerts, fmt.Sprintf("%d agent(s) have no owner.", s.AgentsTotal-s.AgentsOwned))
	}
	if s.Runs24h >= 5 && out.ErrorRate24h > 0.05 {
		out.Alerts = append(out.Alerts, fmt.Sprintf("Error rate is %.0f%% over the last 24 hours (target: under 5%%).", out.ErrorRate24h*100))
	}
	if s.StuckRuns24h > 0 {
		out.Alerts = append(out.Alerts, fmt.Sprintf("%d agent run(s) got stuck and were stopped in the last 24 hours.", s.StuckRuns24h))
	}
	agents, _ := q.AgentsFor(ctx, userID)
	for _, a := range agents {
		if a.Stage == "retired" {
			continue
		}
		if time.Since(a.LastReviewedAt) > view.ReviewEvery {
			out.Alerts = append(out.Alerts, fmt.Sprintf("Agent %s is due for its scheduled review.", a.Slug))
		}
		if a.Runs >= 5 && float64(a.FailedRuns)/float64(a.Runs) > 0.05 {
			out.Alerts = append(out.Alerts, fmt.Sprintf("Agent %s fails %d of %d runs.", a.Slug, a.FailedRuns, a.Runs))
		}
	}
	projects, _ := q.ProjectsFor(ctx, userID)
	for _, p := range projects {
		if p.BudgetUSD > 0 && p.SpentUSD >= 0.8*p.BudgetUSD {
			out.Alerts = append(out.Alerts, fmt.Sprintf("Project %s has spent $%.2f of its $%.2f budget.", p.Name, p.SpentUSD, p.BudgetUSD))
		}
	}
	return out, nil
}

// SetAgentStage moves an agent through its lifecycle. Retiring stops its runs:
// their tokens die with them, so a retired agent holds no credentials.
func (e *Engine) SetAgentStage(ctx context.Context, slug, stage, reason string) error {
	q := e.st.Q()
	a, err := q.Agent(ctx, slug)
	if err != nil {
		return err
	}
	if stage == "retired" && reason == "" {
		return fmt.Errorf("retiring an agent needs a reason")
	}
	if stage == "retired" && a.CreatedBy == "system" {
		return fmt.Errorf("%s is part of the core team and cannot be retired", slug)
	}
	var why *string
	if reason != "" {
		why = &reason
	}
	if err := q.SetAgentStage(ctx, slug, stage, why); err != nil {
		return err
	}
	_ = q.AddFleetEvent(ctx, "stage", fmt.Sprintf("%s: %s -> %s. %s", slug, a.Stage, stage, reason))
	if stage == "retired" || stage == "provisioning" || stage == "review" {
		live, _ := q.LiveRuns(ctx)
		for _, r := range live {
			if r.AgentSlug == slug {
				_ = e.StopRun(ctx, r.ID)
			}
		}
	}
	e.agentChanged(ctx, a)
	return nil
}

// agentChanged tells the open pages of the people who see an agent.
func (e *Engine) agentChanged(ctx context.Context, a store.Agent) {
	// The built-in team is the same for everyone; any other agent is its owner's.
	if a.CreatedBy != "system" && a.OwnerUserID != nil {
		what := "agent"
		e.hub.Publish(ctx, hub.User(*a.OwnerUserID), api.StreamEvent{Kind: api.StreamEventKindActivity, Activity: &what})
	} else {
		e.hub.ActivityAll(ctx, "agent")
	}
}
