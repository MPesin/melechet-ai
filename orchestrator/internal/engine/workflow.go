package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"sort"
	"strings"

	"melechetai/internal/store"
)

const (
	maxAttempts     = 3 // tries per step before the ticket fails
	maxReviewRounds = 3 // send-backs per task before the ticket fails
)

// ErrWrongState is returned when an action does not fit the ticket's status.
var ErrWrongState = errors.New("the ticket is not waiting for that")

func ptr[T any](v T) *T { return &v }

// --- the scheduler: state says which run should exist ---

func (e *Engine) tick(ctx context.Context) {
	e.mu.Lock()
	defer e.mu.Unlock()
	tickets, err := e.st.Q().ActiveTickets(ctx)
	if err != nil {
		slog.Error("load active tickets", "err", err)
		return
	}
	// Tickets waiting for a single intake or planning run go first, so a ticket
	// with many tasks cannot keep a newer one from reaching its first gate.
	sort.SliceStable(tickets, func(i, j int) bool {
		return tickets[i].Status != "in_progress" && tickets[j].Status == "in_progress"
	})
	for _, t := range tickets {
		if err := e.advance(ctx, t); err != nil {
			slog.Error("advance ticket", "ticket", t.ID, "err", err)
			e.failTicket(ctx, t, err.Error())
		}
	}
	e.tickScheduleWork(ctx)
	e.tickBriefs(ctx)
}

func (e *Engine) advance(ctx context.Context, t store.Ticket) error {
	q := e.st.Q()
	p, err := q.Project(ctx, t.ProjectID)
	if err != nil {
		return err
	}
	left := p.BudgetUSD - p.SpentUSD
	// A ticket already waiting for acceptance without a check gets one now.
	// The customer can accept meanwhile, so nothing here pauses or fails it:
	// with no money or no way to start, the check is recorded as not made.
	if t.Status == "acceptance" {
		if t.Story == nil || len(t.Story.AcceptanceTests) == 0 || left <= 0 || (t.MaxCostUSD != nil && *t.MaxCostUSD <= t.CostUSD) {
			return q.SetAcceptanceChecks(ctx, t.ID, []store.AcceptanceCheck{})
		}
		if payer, err := q.Payer(ctx, "ticket", t.ID); err != nil || e.payTrouble(ctx, payer, t.ProjectID) != "" {
			return q.SetAcceptanceChecks(ctx, t.ID, []store.AcceptanceCheck{})
		}
		if err := e.ensureTicketRunOn(ctx, t, p, "accept", "reviewer", cheapTier, acceptSchema, left, func() string { return e.acceptPrompt(ctx, t, p) }); err != nil {
			slog.Warn("start acceptance check", "ticket", t.ID, "err", err)
			return q.SetAcceptanceChecks(ctx, t.ID, []store.AcceptanceCheck{})
		}
		return nil
	}
	if left <= 0 {
		// Also when it was paused for an API key until now: show why it is paused today.
		if t.PausedReason == nil || isKeyReason(*t.PausedReason) {
			reason := fmt.Sprintf("Budget reached: $%.2f spent of $%.2f. Raise the project budget to continue.", p.SpentUSD, p.BudgetUSD)
			_ = q.UpdateTicket(ctx, t.ID, store.TicketPatch{SetPausedReason: true, PausedReason: &reason})
			e.notify.Notify(ctx, t.ID, "budget", "Work paused: budget reached", reason)
			e.hub.Activity(ctx, "ticket", t.ProjectID, t.ID)
		}
		return nil
	}
	// Work needs the key of whoever pays for this ticket.
	payer, err := q.Payer(ctx, "ticket", t.ID)
	if err != nil {
		return err
	}
	if why := e.payTrouble(ctx, payer, t.ProjectID); why != "" {
		e.pauseForKey(ctx, t, why)
		return nil
	}
	// The next agent may need another of the payer's keys than their default.
	var key ErrKey
	if err := e.advanceStep(ctx, t, p, left); errors.As(err, &key) {
		e.pauseForKey(ctx, t, key.Error())
		return nil
	} else if err != nil {
		return err
	}
	if t.PausedReason != nil {
		_ = q.UpdateTicket(ctx, t.ID, store.TicketPatch{SetPausedReason: true})
		e.hub.Activity(ctx, "ticket", t.ProjectID, t.ID)
	}
	return nil
}

// pauseForKey says on a ticket which key it waits for.
func (e *Engine) pauseForKey(ctx context.Context, t store.Ticket, why string) {
	if t.PausedReason != nil && *t.PausedReason == why {
		return
	}
	_ = e.st.Q().UpdateTicket(ctx, t.ID, store.TicketPatch{SetPausedReason: true, PausedReason: &why})
	// The sentence may change with the key's state; people are told once per pause.
	if t.PausedReason == nil || !isKeyReason(*t.PausedReason) {
		e.notify.Notify(ctx, t.ID, "key", "Work paused: API key", why)
	}
	e.hub.Activity(ctx, "ticket", t.ProjectID, t.ID)
}

// advanceStep starts what a ticket's status calls for. It is ErrKey when the
// key that would pay for it cannot be used.
func (e *Engine) advanceStep(ctx context.Context, t store.Ticket, p store.Project, left float64) error {
	q := e.st.Q()
	// A ticket from a schedule has its own spending limit.
	if t.MaxCostUSD != nil {
		if rest := *t.MaxCostUSD - t.CostUSD; rest <= 0 {
			e.failTicket(ctx, t, fmt.Sprintf("Stopped at the schedule's limit of $%.2f per ticket. Raise the limit on the schedule, or retry.", *t.MaxCostUSD))
			return nil
		} else if rest < left {
			left = rest
		}
	}

	switch t.Status {
	case "intake":
		return e.ensureTicketRun(ctx, t, p, "intake", "manager", storySchema, left, func() string { return e.intakePrompt(ctx, t, p) })
	case "planning":
		if t.NeedsPlan {
			// One plan at a time per project: the next planner must see this one's tasks.
			if busy, err := q.ProjectPlanning(ctx, p.ID); err != nil || busy {
				return err
			}
			tasks, _ := q.Tasks(ctx, t.ID)
			return e.ensureTicketRun(ctx, t, p, "plan", "planner", planSchema, left, func() string { return e.planPrompt(ctx, t, p, tasks) })
		}
		if len(t.NeededAgents) > 0 {
			return e.ensureTicketRun(ctx, t, p, "create_agent", "team-builder", newAgentsSchema, left, func() string { return e.createAgentPrompt(ctx, t, p) })
		}
		return e.setStatus(ctx, t, "plan_review", "Plan ready for review", "The plan for \""+t.Title+"\" is waiting for your approval.")
	case "in_progress":
		return e.advanceTasks(ctx, t, p, left)
	}
	return nil
}

// ensureTicketRun starts a ticket-level run unless one is already live.
func (e *Engine) ensureTicketRun(ctx context.Context, t store.Ticket, p store.Project, purpose, slug, schema string, left float64, prompt func() string) error {
	return e.ensureTicketRunOn(ctx, t, p, purpose, slug, "", schema, left, prompt)
}

// ensureTicketRunOn is ensureTicketRun on a given model instead of the agent's own.
func (e *Engine) ensureTicketRunOn(ctx context.Context, t store.Ticket, p store.Project, purpose, slug, model, schema string, left float64, prompt func() string) error {
	q := e.st.Q()
	if live, err := q.HasLiveRun(ctx, t.ID, purpose, nil); err != nil || live || !e.roomFor(ctx, "ticket", t.ID) {
		return err
	}
	agent, err := q.ProjectAgent(ctx, t.ProjectID, slug)
	if err != nil {
		return fmt.Errorf("agent %s: %w", slug, err)
	}
	dir := e.workPath(t.ID, "_"+purpose)
	if err := e.freshClone(ctx, p.ID, dir); err != nil {
		return err
	}
	if model == "" {
		model = agent.Model
	}
	return e.startRun(ctx, RunSpec{Ticket: t, Agent: agent, Purpose: purpose, Model: model, Prompt: prompt(), Workdir: dir, OutputSchema: schema}, left)
}

func (e *Engine) setStatus(ctx context.Context, t store.Ticket, status, title, body string) error {
	if err := e.st.Q().UpdateTicket(ctx, t.ID, store.TicketPatch{Status: &status, Attempt: ptr(0)}); err != nil {
		return err
	}
	if title != "" {
		e.notify.Notify(ctx, t.ID, status, title, body)
	}
	e.hub.Activity(ctx, "ticket", t.ProjectID, t.ID)
	return nil
}

func (e *Engine) failTicket(ctx context.Context, t store.Ticket, reason string) {
	from := t.Status
	if t.Status == "failed" {
		return
	}
	_ = e.st.Q().UpdateTicket(ctx, t.ID, store.TicketPatch{Status: ptr("failed"), SetFailedFrom: true, FailedFrom: &from, SetError: true, Error: &reason})
	e.notify.Notify(ctx, t.ID, "failed", "Ticket failed: "+t.Title, clip(reason, 300))
	e.hub.Activity(ctx, "ticket", t.ProjectID, t.ID)
}

// --- tasks ---

func (e *Engine) advanceTasks(ctx context.Context, t store.Ticket, p store.Project, left float64) error {
	q := e.st.Q()
	if _, err := q.PromoteReadyTasks(ctx, t.ID); err != nil {
		return err
	}
	tasks, err := q.Tasks(ctx, t.ID)
	if err != nil {
		return err
	}
	done := 0
	for _, k := range tasks {
		switch k.Status {
		case "done":
			done++
		case "failed":
			e.failTicket(ctx, t, fmt.Sprintf("Task %s failed: %s", k.Key, deref(k.Feedback)))
			return nil
		}
	}
	if len(tasks) > 0 && done == len(tasks) {
		// An agent checks the acceptance tests first, so the customer is
		// asked only about the tests it could not pass. The customer still
		// decides, so the cheapest model does.
		return e.ensureTicketRunOn(ctx, t, p, "accept", "reviewer", cheapTier, acceptSchema, left, func() string { return e.acceptPrompt(ctx, t, p) })
	}
	var waiting error
	for _, k := range tasks {
		err = nil
		switch k.Status {
		case "ready":
			if !e.roomFor(ctx, "ticket", t.ID) {
				continue
			}
			if won, err := q.ClaimTask(ctx, k.ID, "ready", "implementing"); err != nil || !won {
				continue
			}
			k.Status = "implementing"
			fallthrough
		case "implementing":
			err = e.ensureTaskRun(ctx, t, p, k, tasks, "implement", left)
		case "reviewing":
			err = e.ensureTaskRun(ctx, t, p, k, tasks, "review", left)
		case "security_review":
			err = e.ensureTaskRun(ctx, t, p, k, tasks, "security", left)
		case "integrating":
			err = e.integrate(ctx, t, p, k, left)
		}
		if key := (ErrKey{}); errors.As(err, &key) {
			waiting = err // not the task's failure: the ticket pauses once the other tasks are looked at
		} else if err != nil {
			e.taskFailed(ctx, t, k, err.Error())
		}
	}
	e.hub.Activity(ctx, "task", t.ProjectID, t.ID)
	return waiting
}

func (e *Engine) ensureTaskRun(ctx context.Context, t store.Ticket, p store.Project, k store.Task, all []store.Task, purpose string, left float64) error {
	q := e.st.Q()
	if live, err := q.HasLiveRun(ctx, t.ID, purpose, &k.ID); err != nil || live || !e.roomFor(ctx, "ticket", t.ID) {
		return err
	}
	dir := e.workPath(t.ID, k.Key)
	switch purpose {
	case "review":
		agent, err := q.Agent(ctx, "reviewer")
		if err != nil {
			return err
		}
		return e.startRun(ctx, RunSpec{Ticket: t, Task: &k, Agent: agent, Purpose: "review", Model: agent.Model,
			Prompt: e.reviewPrompt(ctx, t, p, k, deref(k.ResultSummary)), Workdir: dir, OutputSchema: reviewSchema}, left)
	case "security":
		agent, err := q.Agent(ctx, "security")
		if err != nil {
			return err
		}
		return e.startRun(ctx, RunSpec{Ticket: t, Task: &k, Agent: agent, Purpose: "security", Model: agent.Model,
			Prompt: e.securityPrompt(ctx, t, p, k, deref(k.ResultSummary)), Workdir: dir, OutputSchema: reviewSchema}, left)
	}
	agent, err := q.ProjectAgent(ctx, t.ProjectID, k.AgentSlug)
	if err != nil {
		return fmt.Errorf("task %s is assigned to unknown agent %q", k.Key, k.AgentSlug)
	}
	if k.Branch == "" {
		// One isolated clone per task: agents cannot disturb each other's work.
		k.Branch = fmt.Sprintf("task/%d-%s", t.Number, strings.ToLower(k.Key))
		if err := e.freshClone(ctx, p.ID, dir); err != nil {
			return err
		}
		if _, err := git(ctx, dir, "checkout", "-b", k.Branch); err != nil {
			return err
		}
		if err := q.UpdateTask(ctx, k.ID, store.TaskPatch{Branch: &k.Branch}); err != nil {
			return err
		}
	}
	model := TaskModel(k, agent)
	return e.startRun(ctx, RunSpec{Ticket: t, Task: &k, Agent: agent, Purpose: "implement", Model: model,
		Prompt: e.implementPrompt(ctx, t, p, k, all), Workdir: dir, OutputSchema: handoffSchema}, left)
}

// taskFailed counts a failed try; after maxAttempts the task, and so the ticket, fails.
func (e *Engine) taskFailed(ctx context.Context, t store.Ticket, k store.Task, reason string) {
	q := e.st.Q()
	attempt := k.Attempt + 1
	patch := store.TaskPatch{Attempt: &attempt}
	if attempt >= maxAttempts {
		patch.Status = ptr("failed")
		patch.SetFeedback, patch.Feedback = true, &reason
	}
	_ = q.UpdateTask(ctx, k.ID, patch)
	slog.Warn("task attempt failed", "task", k.Key, "attempt", attempt, "reason", clip(reason, 200))
}

// sendBack returns a task to its implementer with required changes.
func (e *Engine) sendBack(ctx context.Context, k store.Task, feedback string) error {
	rounds := k.ReviewRounds + 1
	patch := store.TaskPatch{ReviewRounds: &rounds, SetFeedback: true, Feedback: &feedback, Attempt: ptr(0)}
	if rounds >= maxReviewRounds {
		patch.Status = ptr("failed")
		patch.Feedback = ptr(fmt.Sprintf("Not accepted after %d rounds. Last feedback: %s", rounds, feedback))
	} else {
		patch.Status = ptr("implementing")
	}
	return e.st.Q().UpdateTask(ctx, k.ID, patch)
}

// integrate merges a reviewed task into main. A clean merge with no test
// command needs no model at all; otherwise the Integrator agent takes over.
// One integration runs per project at a time, so main moves in a line.
func (e *Engine) integrate(ctx context.Context, t store.Ticket, p store.Project, k store.Task, left float64) error {
	q := e.st.Q()
	if live, err := q.HasLiveRun(ctx, t.ID, "integrate", &k.ID); err != nil || live {
		return err
	}
	if busy, err := q.ProjectIntegrating(ctx, p.ID); err != nil || busy {
		return err
	}
	dir := e.workPath(t.ID, "_integrate-"+k.Key)
	if err := e.freshClone(ctx, p.ID, dir); err != nil {
		return err
	}
	// A task that changed nothing (a scheduled run that found nothing new)
	// has nothing to merge: its branch is still at a commit main contains.
	if _, err := git(ctx, dir, "merge-base", "--is-ancestor", k.HeadSHA, "HEAD"); err == nil && k.HeadSHA != "" {
		if err := q.UpdateTask(ctx, k.ID, store.TaskPatch{Status: ptr("done"), SetFeedback: true}); err != nil {
			return err
		}
		_ = os.RemoveAll(dir)
		_ = os.RemoveAll(e.workPath(t.ID, k.Key))
		e.Kick()
		return nil
	}
	if _, err := git(ctx, dir, "fetch", e.workPath(t.ID, k.Key), k.Branch); err != nil {
		return err
	}
	_, mergeErr := git(ctx, dir, "merge", "--no-ff", "-m", fmt.Sprintf("Merge %s: %s", k.Key, k.Title), "FETCH_HEAD")
	if mergeErr == nil && p.TestCommand == "" {
		return e.landTask(ctx, t, p, k, dir)
	}
	if !e.roomFor(ctx, "ticket", t.ID) {
		return nil
	}
	agent, err := q.Agent(ctx, "release-manager")
	if err != nil {
		return err
	}
	return e.startRun(ctx, RunSpec{Ticket: t, Task: &k, Agent: agent, Purpose: "integrate", Model: agent.Model,
		Prompt: e.integratePrompt(ctx, p, fmt.Sprintf("task %s %s", k.Key, k.Title), k.Branch, mergeErr != nil), Workdir: dir, OutputSchema: integrationSchema}, left)
}

// landTask publishes an integration clone's main to the project repository
// after checking that it really contains the task and nothing is half-merged.
func (e *Engine) landTask(ctx context.Context, t store.Ticket, p store.Project, k store.Task, dir string) error {
	if status, err := git(ctx, dir, "status", "--porcelain"); err != nil || status != "" {
		return fmt.Errorf("integration left uncommitted changes: %s %v", clip(status, 200), err)
	}
	if _, err := git(ctx, dir, "merge-base", "--is-ancestor", k.HeadSHA, "HEAD"); err != nil {
		return fmt.Errorf("main does not contain the task's work after integration")
	}
	if _, err := git(ctx, dir, "push", "origin", "HEAD:main"); err != nil {
		if e.mainMoved(ctx, p.ID, dir) {
			e.Kick() // the task is still integrating: it starts again from the new main
			return nil
		}
		return err
	}
	if err := e.st.Q().UpdateTask(ctx, k.ID, store.TaskPatch{Status: ptr("done"), SetFeedback: true}); err != nil {
		return err
	}
	if err := e.recordDeliverables(ctx, p.ID, t.ID, k); err != nil {
		slog.Warn("record deliverables", "task", k.Key, "err", err)
	}
	e.hub.Activity(ctx, "task", t.ProjectID, t.ID)
	_ = os.RemoveAll(dir)
	_ = os.RemoveAll(e.workPath(t.ID, k.Key))
	go e.reportProgress(context.WithoutCancel(ctx), t.ID, k.Key)
	e.Kick()
	return nil
}

// --- what happens when a run ends ---

func (e *Engine) afterRun(ctx context.Context, run store.Run) error {
	q := e.st.Q()
	t, err := q.Ticket(ctx, run.TicketID)
	if err != nil {
		return err
	}
	switch t.Status {
	case "cancelled", "done", "failed":
		return nil // the ticket moved on while the agent worked
	}
	ok := run.Status == "succeeded"
	if run.TaskID == nil {
		if run.Purpose == "accept" {
			return e.afterAccept(ctx, t, run, ok)
		}
		if !ok {
			return e.ticketStepFailed(ctx, t, run)
		}
		var err error
		switch run.Purpose {
		case "intake":
			err = e.afterIntake(ctx, t, run)
		case "plan":
			err = e.afterPlan(ctx, t, run)
		case "create_agent":
			err = e.afterCreateAgent(ctx, t, run)
		}
		if err != nil { // the agent's output was unusable: count it as a failed try
			run.Error = ptr(err.Error())
			_ = q.UpdateTicket(ctx, t.ID, store.TicketPatch{SetFeedback: true, Feedback: ptr("Your previous answer was rejected: " + err.Error())})
			return e.ticketStepFailed(ctx, t, run)
		}
		return nil
	}

	k, err := q.Task(ctx, *run.TaskID)
	if err != nil {
		return err
	}
	if run.Status == "cancelled" {
		return q.UpdateTask(ctx, k.ID, store.TaskPatch{Status: ptr("failed"), SetFeedback: true, Feedback: ptr("stopped by the user")})
	}
	if !ok {
		e.taskFailed(ctx, t, k, failureText(run))
		return nil
	}
	p, err := q.Project(ctx, t.ProjectID)
	if err != nil {
		return err
	}
	switch run.Purpose {
	case "implement":
		err = e.afterImplement(ctx, t, k, run)
	case "review":
		err = e.afterReview(ctx, t, k, run)
	case "security":
		err = e.afterSecurity(ctx, t, k, run)
	case "integrate":
		err = e.afterIntegrate(ctx, t, p, k, run)
	}
	if err != nil {
		e.taskFailed(ctx, t, k, err.Error())
	}
	return nil
}

// afterAccept records what the automatic check of the acceptance tests found
// and opens the acceptance step. The customer confirms only the tests that
// did not pass the check; with no usable check they confirm all of them.
func (e *Engine) afterAccept(ctx context.Context, t store.Ticket, run store.Run, ok bool) error {
	q := e.st.Q()
	var out struct {
		Tests   []store.AcceptanceCheck
		Summary string
	}
	var tests []string
	if t.Story != nil {
		tests = t.Story.AcceptanceTests
	}
	// The result counts only for the work it was made on: the customer may
	// have commented and sent the ticket back while the check ran.
	waiting := t.Status == "acceptance"
	if (t.Status != "in_progress" && !waiting) || t.Progress.Total == 0 || t.Progress.Done != t.Progress.Total {
		return nil
	}
	checks := []store.AcceptanceCheck{}
	if ok && json.Unmarshal(run.Output, &out) == nil && len(tests) > 0 && len(out.Tests) == len(tests) {
		// The agent answers in the story's order; the story's own wording is kept.
		for i, r := range out.Tests {
			if r.Result != "pass" && r.Result != "fail" {
				r.Result = "cannot_check"
			}
			checks = append(checks, store.AcceptanceCheck{Test: tests[i], Result: r.Result, Evidence: clip(r.Evidence, 600)})
		}
	}
	if err := q.SetAcceptanceChecks(ctx, t.ID, checks); err != nil {
		return err
	}
	if len(checks) == 0 {
		if waiting {
			e.hub.Activity(ctx, "ticket", t.ProjectID, t.ID)
			return nil
		}
		if err := e.setStatus(ctx, t, "acceptance", "Ready for your acceptance", "All tasks for \""+t.Title+"\" are merged. The automatic check did not finish, so check the acceptance tests yourself."); err != nil {
			return err
		}
		go e.reportFinished(context.WithoutCancel(ctx), t.ID)
		return nil
	}
	passed, failed := 0, 0
	var open strings.Builder
	for i, c := range checks {
		switch c.Result {
		case "pass":
			passed++
			continue
		case "fail":
			failed++
			fmt.Fprintf(&open, "%d. Failed: %s\n   %s\n", i+1, clip(c.Test, 200), clip(c.Evidence, 300))
		default:
			fmt.Fprintf(&open, "%d. Needs you: %s\n   %s\n", i+1, clip(c.Test, 200), clip(c.Evidence, 300))
		}
	}
	var body, short string
	switch {
	case passed == len(checks):
		short = fmt.Sprintf("All %d acceptance tests passed the automatic check. Accept to close the ticket.", len(checks))
		body = short + "\n" + out.Summary
	case failed > 0:
		short = fmt.Sprintf("%d of %d acceptance tests passed the automatic check, %d failed and %d need you.", passed, len(checks), failed, len(checks)-passed-failed)
		body = short + "\n" + out.Summary + "\n" + open.String()
	default:
		short = fmt.Sprintf("%d of %d acceptance tests passed the automatic check. %d need you.", passed, len(checks), len(checks)-passed)
		body = short + "\n" + out.Summary + "\n" + open.String()
	}
	e.postMessage(ctx, store.NewMessage{TicketID: t.ID, AuthorKind: "agent", Author: run.AgentSlug, Recipient: "user", Body: strings.TrimSpace(body)})
	if waiting { // the customer was already told the ticket is ready
		e.hub.Activity(ctx, "ticket", t.ProjectID, t.ID)
		return nil
	}
	title := "Ready for your acceptance"
	if failed > 0 {
		title = "Needs you: " + t.Title
	}
	return e.setStatus(ctx, t, "acceptance", title, short)
}

func (e *Engine) ticketStepFailed(ctx context.Context, t store.Ticket, run store.Run) error {
	attempt := t.Attempt + 1
	if run.Status == "cancelled" || attempt >= maxAttempts {
		e.failTicket(ctx, t, fmt.Sprintf("%s failed: %s", run.Purpose, failureText(run)))
		return nil
	}
	return e.st.Q().UpdateTicket(ctx, t.ID, store.TicketPatch{Attempt: &attempt})
}

func (e *Engine) afterIntake(ctx context.Context, t store.Ticket, run store.Run) error {
	var story store.Story
	if err := json.Unmarshal(run.Output, &story); err != nil || story.Title == "" || len(story.AcceptanceTests) == 0 {
		return fmt.Errorf("the story needs a title and at least one acceptance test")
	}
	q := e.st.Q()
	patch := store.TicketPatch{Story: &story, Title: &story.Title, SetFeedback: true}
	if t.ScheduleID != nil && t.Title != "" {
		patch.Title = nil // a scheduled ticket keeps its "<schedule> · <date>" title
	}
	if err := q.UpdateTicket(ctx, t.ID, patch); err != nil {
		return err
	}
	_ = q.AddArtifact(ctx, t.ID, nil, &run.ID, "story", story.Title, storyText(&story))
	return e.setStatus(ctx, t, "story_review", "Story ready for review", "\""+story.Title+"\" is waiting for your approval.")
}

type planTask struct {
	Key, Title, Description, Skill, Agent, Acceptance string
	ModelTier                                         string   `json:"model_tier"`
	DependsOn                                         []string `json:"depends_on"`
	WaitsFor                                          []string `json:"waits_for"`
}

type plan struct {
	Summary   string
	Tasks     []planTask
	NewAgents []store.NeededAgent `json:"new_agents"`
	Overlaps  []store.Overlap     `json:"overlaps"`
}

func (e *Engine) afterPlan(ctx context.Context, t store.Ticket, run store.Run) error {
	var pl plan
	if err := json.Unmarshal(run.Output, &pl); err != nil {
		return fmt.Errorf("the plan was not valid JSON")
	}
	existing, err := e.st.Q().Tasks(ctx, t.ID)
	if err != nil {
		return err
	}
	others, err := e.st.Q().ProjectTasks(ctx, t.ProjectID)
	if err != nil {
		return err
	}
	if err := e.validatePlan(ctx, t, pl, existing, others); err != nil {
		return err
	}
	// Keep only overlaps that name another real ticket of this project.
	siblings, err := e.st.Q().ProjectTickets(ctx, t.ProjectID)
	if err != nil {
		return err
	}
	var overlaps []store.Overlap
	for _, o := range pl.Overlaps {
		for _, s := range siblings {
			if s.Number == o.Ticket && s.ID != t.ID && strings.TrimSpace(o.Note) != "" {
				overlaps = append(overlaps, o)
				break
			}
		}
	}
	var md strings.Builder
	md.WriteString(pl.Summary + "\n")
	for _, o := range overlaps {
		fmt.Fprintf(&md, "\nOverlap with ticket #%d: %s\n", o.Ticket, o.Note)
	}
	err = e.st.Tx(ctx, func(q store.Q) error {
		if err := q.DeleteUnstartedTasks(ctx, t.ID); err != nil {
			return err
		}
		for _, pt := range pl.Tasks {
			if err := q.CreateTask(ctx, store.Task{TicketID: t.ID, Key: pt.Key, Title: pt.Title, Description: pt.Description, Skill: pt.Skill,
				AgentSlug: pt.Agent, ModelTier: pt.ModelTier, Acceptance: pt.Acceptance, DependsOn: pt.DependsOn, WaitsFor: pt.WaitsFor}); err != nil {
				return err
			}
			fmt.Fprintf(&md, "\n### %s %s\n%s\n\nDone when: %s\nAgent: %s (%s). Depends on: %s\n", pt.Key, pt.Title, pt.Description, pt.Acceptance,
				pt.Agent, pt.ModelTier, strings.Join(append(append([]string{}, pt.DependsOn...), pt.WaitsFor...), ", "))
		}
		if err := q.AddArtifact(ctx, t.ID, nil, &run.ID, "plan", "Plan", md.String()); err != nil {
			return err
		}
		return q.UpdateTicket(ctx, t.ID, store.TicketPatch{PlanSummary: &pl.Summary, NeedsPlan: ptr(false), SetFeedback: true,
			SetNeededAgents: true, NeededAgents: pl.NewAgents, SetOverlaps: true, Overlaps: overlaps, Attempt: ptr(0)})
	})
	if err != nil {
		return err
	}
	if len(pl.NewAgents) == 0 {
		return e.setStatus(ctx, t, "plan_review", "Plan ready for review", "The plan for \""+t.Title+"\" is waiting for your approval.")
	}
	return nil // the next tick starts the Agent Creator
}

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,15}$`)

var waitPattern = regexp.MustCompile(`^#([0-9]{1,9})/([A-Za-z0-9][A-Za-z0-9_-]{0,15})$`)

// validatePlan checks a plan for ticket t. existing are t's current tasks;
// project is every task of every ticket in the project, t's included.
func (e *Engine) validatePlan(ctx context.Context, t store.Ticket, pl plan, existing []store.Task, project []store.ProjectTask) error {
	if len(pl.Tasks) == 0 {
		return fmt.Errorf("the plan has no tasks")
	}
	if len(pl.Tasks) > 30 {
		return fmt.Errorf("the plan has %d tasks; keep it to 30 or fewer", len(pl.Tasks))
	}
	keys := map[string]bool{}
	for _, k := range existing {
		if k.Status != "pending" && k.Status != "ready" {
			keys[k.Key] = true // finished or started work keeps its key
		}
	}
	newSkills := map[string]bool{}
	for _, n := range pl.NewAgents {
		newSkills[n.Skill] = true
	}
	deps := map[string][]string{}
	for _, pt := range pl.Tasks {
		if !keyPattern.MatchString(pt.Key) {
			return fmt.Errorf("task key %q is not a short id like T1", pt.Key)
		}
		if keys[pt.Key] {
			return fmt.Errorf("task key %q is used twice or belongs to an earlier task", pt.Key)
		}
		keys[pt.Key] = true
		deps[pt.Key] = pt.DependsOn
		if pt.Agent == "" {
			if !newSkills[pt.Skill] {
				return fmt.Errorf("task %s has no agent and its skill %q is not listed in new_agents", pt.Key, pt.Skill)
			}
			continue
		}
		a, err := e.st.Q().ProjectAgent(ctx, t.ProjectID, pt.Agent)
		if err != nil || a.Role != "implementer" || !a.Usable() {
			return fmt.Errorf("task %s names agent %q, which is not an available implementer", pt.Key, pt.Agent)
		}
	}
	for key, ds := range deps {
		for _, d := range ds {
			if !keys[d] {
				return fmt.Errorf("task %s depends on unknown task %q", key, d)
			}
		}
	}
	// Tasks of other tickets this plan waits for must exist and still be wanted.
	// From here on the graph spans the project, with tasks named "#3/T2".
	self := func(key string) string { return fmt.Sprintf("#%d/%s", t.Number, key) }
	graph := map[string][]string{}
	for _, o := range project {
		if o.TicketID == t.ID && (o.Status == "pending" || o.Status == "ready") {
			continue // replaced by this plan
		}
		edges := append([]string{}, o.WaitsFor...)
		for _, d := range o.DependsOn {
			edges = append(edges, fmt.Sprintf("#%d/%s", o.TicketNumber, d))
		}
		graph[o.Ref()] = edges
	}
	for _, pt := range pl.Tasks {
		edges := []string{}
		for _, d := range pt.DependsOn {
			edges = append(edges, self(d))
		}
		for _, w := range pt.WaitsFor {
			m := waitPattern.FindStringSubmatch(w)
			if m == nil {
				return fmt.Errorf("task %s: waits_for entry %q is not written as #<ticket number>/<task key>, like #3/T2", pt.Key, w)
			}
			if m[1] == fmt.Sprint(t.Number) {
				return fmt.Errorf("task %s: waits_for is for other tickets; use depends_on for %s", pt.Key, m[2])
			}
			found := false
			for _, o := range project {
				if o.Ref() == w {
					found = o.Status != "cancelled" && o.TicketStatus != "cancelled"
				}
			}
			if !found {
				return fmt.Errorf("task %s waits for %s, which is not an open task of another ticket in this project", pt.Key, w)
			}
			edges = append(edges, w)
		}
		graph[self(pt.Key)] = edges
	}
	deps = graph
	// Depth-first search for a dependency cycle.
	state := map[string]int{}
	var visit func(string) bool
	visit = func(k string) bool {
		switch state[k] {
		case 1:
			return false
		case 2:
			return true
		}
		state[k] = 1
		for _, d := range deps[k] {
			if !visit(d) {
				return false
			}
		}
		state[k] = 2
		return true
	}
	for k := range deps {
		if !visit(k) {
			return fmt.Errorf("the task dependencies form a cycle through %s", k)
		}
	}
	return nil
}

var slugPattern = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	return strings.Trim(slugPattern.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

func (e *Engine) afterCreateAgent(ctx context.Context, t store.Ticket, run store.Run) error {
	var out struct {
		Agents []struct {
			Skill, Slug, Name, Purpose, Instructions string
			Tools                                    []string
			ModelTier                                string `json:"model_tier"`
		}
	}
	if err := json.Unmarshal(run.Output, &out); err != nil || len(out.Agents) == 0 {
		return fmt.Errorf("no agent definitions were returned")
	}
	owner := ""
	if p, err := e.st.Q().Project(ctx, t.ProjectID); err == nil {
		owner = p.OwnerUserID
	}
	err := e.st.Tx(ctx, func(q store.Q) error {
		for _, a := range out.Agents {
			slug := slugify(a.Slug)
			if slug == "" || slug == "user" {
				slug = slugify(a.Skill) + "-agent"
			}
			for i := 2; ; i++ {
				if _, err := q.Agent(ctx, slug); errors.Is(err, store.ErrNotFound) {
					break
				}
				slug = fmt.Sprintf("%s-%d", slugify(a.Slug), i)
			}
			def := store.Agent{Slug: slug, Name: a.Name, Purpose: a.Purpose, Role: "implementer", Skills: []string{a.Skill}, Provider: "claude",
				Model: tierOr(a.ModelTier, workTier), Instructions: a.Instructions, Tools: a.Tools, CreatedBy: "agent_creator", CreatedForTicket: &t.ID}
			if owner != "" {
				def.OwnerUserID = &owner
			}
			if err := q.CreateAgent(ctx, def); err != nil {
				return err
			}
			if err := q.AssignAgentBySkill(ctx, t.ID, a.Skill, slug); err != nil {
				return err
			}
		}
		return q.UpdateTicket(ctx, t.ID, store.TicketPatch{SetNeededAgents: true})
	})
	if err != nil {
		return err
	}
	tasks, _ := e.st.Q().Tasks(ctx, t.ID)
	for _, k := range tasks {
		if k.AgentSlug == "" {
			return fmt.Errorf("no agent was defined for skill %q needed by task %s", k.Skill, k.Key)
		}
	}
	e.hub.Activity(ctx, "agent", t.ProjectID, t.ID)
	return e.setStatus(ctx, t, "agent_review", "New agent needs approval", "The plan for \""+t.Title+"\" needs a new agent. Review its definition.")
}

func (e *Engine) afterImplement(ctx context.Context, t store.Ticket, k store.Task, run store.Run) error {
	dir := e.workPath(t.ID, k.Key)
	if err := commitAll(ctx, dir, fmt.Sprintf("%s: %s", k.Key, k.Title)); err != nil {
		return err
	}
	head, err := git(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	var h struct {
		Summary, Notes string
		Changes        []string
		HowToVerify    string `json:"how_to_verify"`
	}
	_ = json.Unmarshal(run.Output, &h)
	if h.Summary == "" {
		h.Summary = deref(run.Result)
	}
	// The handoff is a structured brief saved as an artifact; the reviewer works from it.
	brief := fmt.Sprintf("%s\n\nChanged:\n- %s\n\nHow to verify:\n%s\n\nNotes:\n%s", h.Summary, strings.Join(h.Changes, "\n- "), h.HowToVerify, h.Notes)
	q := e.st.Q()
	_ = q.AddArtifact(ctx, t.ID, &k.ID, &run.ID, "handoff", k.Key+" handoff", brief)
	return q.UpdateTask(ctx, k.ID, store.TaskPatch{Status: ptr("reviewing"), HeadSHA: &head, ResultSummary: &brief, SetFeedback: true, Attempt: ptr(0)})
}

func (e *Engine) afterReview(ctx context.Context, t store.Ticket, k store.Task, run store.Run) error {
	// A reviewer must not change the work: put the branch back where it was.
	if _, err := git(ctx, e.workPath(t.ID, k.Key), "reset", "--hard", k.HeadSHA); err != nil {
		return err
	}
	verdict, text, err := parseVerdict(run.Output)
	if err != nil {
		return fmt.Errorf("the review had no verdict")
	}
	q := e.st.Q()
	_ = q.AddArtifact(ctx, t.ID, &k.ID, &run.ID, "review", k.Key+" review: "+verdict, text)
	if verdict == "approve" {
		// The security agent checks the change next, before it is merged.
		return q.UpdateTask(ctx, k.ID, store.TaskPatch{Status: ptr("security_review"), Attempt: ptr(0)})
	}
	return e.sendBack(ctx, k, text)
}

// afterSecurity applies the security agent's verdict on an approved task.
func (e *Engine) afterSecurity(ctx context.Context, t store.Ticket, k store.Task, run store.Run) error {
	if _, err := git(ctx, e.workPath(t.ID, k.Key), "reset", "--hard", k.HeadSHA); err != nil {
		return err
	}
	rv, text, err := parseVerdict(run.Output)
	if err != nil {
		return fmt.Errorf("the security check had no verdict")
	}
	q := e.st.Q()
	_ = q.AddArtifact(ctx, t.ID, &k.ID, &run.ID, "security", k.Key+" security: "+rv, text)
	if rv == "approve" {
		return q.UpdateTask(ctx, k.ID, store.TaskPatch{Status: ptr("integrating"), Attempt: ptr(0)})
	}
	return e.sendBack(ctx, k, "Security check: "+text)
}

// parseVerdict reads a review-shaped answer: the verdict, and the summary
// with the required changes as one text.
func parseVerdict(out []byte) (verdict, text string, err error) {
	var rv struct {
		Verdict, Summary string
		Comments         []string
	}
	if err := json.Unmarshal(out, &rv); err != nil || (rv.Verdict != "approve" && rv.Verdict != "changes_requested") {
		return "", "", fmt.Errorf("no verdict")
	}
	text = rv.Summary
	if len(rv.Comments) > 0 {
		text += "\n\nRequired changes:\n- " + strings.Join(rv.Comments, "\n- ")
	}
	return rv.Verdict, text, nil
}

func (e *Engine) afterIntegrate(ctx context.Context, t store.Ticket, p store.Project, k store.Task, run store.Run) error {
	var out struct {
		Merged      bool
		TestsPassed bool `json:"tests_passed"`
		Summary     string
	}
	if err := json.Unmarshal(run.Output, &out); err != nil {
		return fmt.Errorf("the integration report was not valid")
	}
	q := e.st.Q()
	_ = q.AddArtifact(ctx, t.ID, &k.ID, &run.ID, "integration", k.Key+" integration", out.Summary)
	if !out.Merged || !out.TestsPassed {
		return e.sendBack(ctx, k, "Integration was rejected: "+out.Summary)
	}
	if err := e.landTask(ctx, t, p, k, e.workPath(t.ID, "_integrate-"+k.Key)); err != nil {
		return e.sendBack(ctx, k, "Integration could not be completed: "+err.Error())
	}
	return nil
}

// --- the customer's decisions ---

// Review applies the customer's decision at the ticket's current gate.
func (e *Engine) Review(ctx context.Context, ticketID string, approve bool, feedback string) error {
	return e.review(ctx, ticketID, approve, feedback, true)
}

// review is Review; postComment is false when the comment is already in the
// chat because it was made from there.
func (e *Engine) review(ctx context.Context, ticketID string, approve bool, feedback string, postComment bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	q := e.st.Q()
	t, err := q.Ticket(ctx, ticketID)
	if err != nil {
		return err
	}
	if !approve && strings.TrimSpace(feedback) == "" {
		return fmt.Errorf("write a comment, or approve")
	}
	if t.Status == "agent_review" {
		if err := e.ownerActs(ctx, t.ProjectID); err != nil {
			return err
		}
	}
	commentable := map[string]bool{"story_review": true, "agent_review": true, "plan_review": true, "acceptance": true}
	if !approve && postComment && commentable[t.Status] {
		// A comment is part of the conversation: it shows on the ticket thread.
		e.postMessage(ctx, store.NewMessage{TicketID: t.ID, AuthorKind: "user", Author: "user", Body: feedback})
	}
	replan := func(fb string) error {
		if err := q.DeleteUnstartedTasks(ctx, t.ID); err != nil {
			return err
		}
		return q.UpdateTicket(ctx, t.ID, store.TicketPatch{Status: ptr("planning"), NeedsPlan: ptr(true), SetFeedback: true, Feedback: &fb,
			SetNeededAgents: true, SetOverlaps: true, Attempt: ptr(0)})
	}
	switch t.Status {
	case "story_review":
		if approve {
			err = q.UpdateTicket(ctx, t.ID, store.TicketPatch{Status: ptr("planning"), NeedsPlan: ptr(true), SetFeedback: true, Attempt: ptr(0)})
		} else {
			err = q.UpdateTicket(ctx, t.ID, store.TicketPatch{Status: ptr("intake"), SetFeedback: true, Feedback: &feedback, Attempt: ptr(0)})
		}
	case "agent_review":
		if err := e.ownerActs(ctx, t.ProjectID); err != nil {
			return err
		}
		pending, perr := q.PendingAgents(ctx, t.ID)
		if perr != nil {
			return perr
		}
		for _, a := range pending {
			if approve {
				err = q.ApproveAgent(ctx, a.Slug)
			} else {
				err = q.SetAgentStage(ctx, a.Slug, "retired", ptr("Not approved by the customer before first use: "+feedback))
			}
			if err != nil {
				return err
			}
		}
		if approve {
			err = e.setStatus(ctx, t, "plan_review", "", "")
		} else {
			err = replan("The customer commented on the proposed new agent(s) instead of approving them: " + feedback + "\nThose definitions are withdrawn. Plan with the existing agents unless the comment asks for a new or different agent.")
		}
	case "plan_review":
		if approve {
			err = q.UpdateTicket(ctx, t.ID, store.TicketPatch{Status: ptr("in_progress"), Attempt: ptr(0)})
		} else {
			err = replan("The customer commented on the plan: " + feedback)
		}
	case "acceptance":
		if approve {
			err = q.UpdateTicket(ctx, t.ID, store.TicketPatch{Status: ptr("done")})
			go e.rememberOutcome(context.WithoutCancel(ctx), t.ID)
		} else {
			// The extra work is checked afresh when it is merged.
			if err = q.SetAcceptanceChecks(ctx, t.ID, nil); err == nil {
				err = replan("The customer commented on the finished work instead of accepting it: " + feedback + "\nPlan only the additional work needed.")
			}
		}
	default:
		return ErrWrongState
	}
	if err != nil {
		return err
	}
	e.hub.Activity(ctx, "ticket", t.ProjectID, t.ID)
	e.Kick()
	return nil
}

// Cancel stops a ticket and every agent working on it.
func (e *Engine) Cancel(ctx context.Context, ticketID string) error {
	e.mu.Lock()
	q := e.st.Q()
	t, err := q.Ticket(ctx, ticketID)
	if err == nil && t.Status != "done" && t.Status != "cancelled" {
		err = q.UpdateTicket(ctx, t.ID, store.TicketPatch{Status: ptr("cancelled"), SetPausedReason: true})
		if err == nil {
			err = q.CancelOpenTasks(ctx, t.ID)
		}
	}
	e.mu.Unlock()
	if err != nil {
		return err
	}
	runs, _ := q.TicketRuns(ctx, ticketID)
	for _, r := range runs {
		if r.Live() {
			_ = e.StopRun(ctx, r.ID)
		}
	}
	e.hub.Activity(ctx, "ticket", t.ProjectID, t.ID)
	return nil
}

// Retry restarts a failed ticket from the step that failed.
func (e *Engine) Retry(ctx context.Context, ticketID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, err := e.st.Q().Ticket(ctx, ticketID)
	if err != nil {
		return err
	}
	if t.Status != "failed" {
		return ErrWrongState
	}
	from := "intake"
	if t.FailedFrom != nil {
		from = *t.FailedFrom
	}
	err = e.st.Tx(ctx, func(q store.Q) error {
		tasks, err := q.Tasks(ctx, t.ID)
		if err != nil {
			return err
		}
		for _, k := range tasks {
			if k.Status == "failed" {
				if err := q.UpdateTask(ctx, k.ID, store.TaskPatch{Status: ptr("implementing"), Attempt: ptr(0), ReviewRounds: ptr(0)}); err != nil {
					return err
				}
			}
		}
		return q.UpdateTicket(ctx, t.ID, store.TicketPatch{Status: &from, Attempt: ptr(0), SetError: true, SetFailedFrom: true})
	})
	if err != nil {
		return err
	}
	e.hub.Activity(ctx, "ticket", t.ProjectID, t.ID)
	e.Kick()
	return nil
}
