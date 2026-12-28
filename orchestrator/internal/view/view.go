// Package view converts stored rows into the API types generated from the
// OpenAPI contract.
package view

import (
	"melechetai/internal/schedule"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"melechetai/api"
	"melechetai/internal/store"
)

// ReviewEvery is how often an agent definition is due for a scheduled review.
const ReviewEvery = 90 * 24 * time.Hour

func ID(s string) uuid.UUID { return uuid.MustParse(s) }

func optID(s *string) *uuid.UUID {
	if s == nil {
		return nil
	}
	id := uuid.MustParse(*s)
	return &id
}

// Project shows a project with how many of its tickets are in the two queues
// that are still open.
func Project(p store.Project, tickets []store.TicketState) api.Project {
	var needsYou, working int
	for _, s := range tickets {
		switch queue(s.Status, s.Paused) {
		case api.TicketQueueNeedsYou:
			needsYou += s.Count
		case api.TicketQueueWorking:
			working += s.Count
		}
	}
	return api.Project{TicketsNeedingYou: needsYou, TicketsWorking: working, Id: ID(p.ID), Name: p.Name, Slug: p.Slug, Description: p.Description, TestCommand: p.TestCommand,
		BudgetUsd: p.BudgetUSD, SpentUsd: p.SpentUSD, CreatedAt: p.CreatedAt, Role: api.ProjectRole(p.Role)}
}

// Projects shows a person's projects, those with tickets that need them first;
// otherwise the order stays as given.
func Projects(ps []store.Project, tickets map[string][]store.TicketState) []api.Project {
	out := make([]api.Project, 0, len(ps))
	for _, p := range ps {
		out = append(out, Project(p, tickets[p.ID]))
	}
	rank := func(p api.Project) int {
		if p.TicketsNeedingYou > 0 {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(a, b api.Project) int { return rank(a) - rank(b) })
	return out
}

func Memory(m store.Memory) api.MemoryEntry {
	return api.MemoryEntry{Id: ID(m.ID), Body: m.Body, Source: api.MemoryEntrySource(m.Source), CreatedAt: m.CreatedAt}
}

// Queue says which list a ticket belongs in. Done and cancelled stay so even
// with a leftover pause; anything paused or at a review step needs the customer.
func Queue(t store.Ticket) api.TicketQueue { return queue(t.Status, t.PausedReason != nil) }

func queue(status string, paused bool) api.TicketQueue {
	switch status {
	case "done":
		return api.TicketQueueFinished
	case "cancelled":
		return api.TicketQueueCancelled
	case "intake", "planning", "in_progress":
		if !paused {
			return api.TicketQueueWorking
		}
	}
	return api.TicketQueueNeedsYou
}

var supportingPath = regexp.MustCompile(`(^|/)(tests?|__tests__|fixtures|spec|scripts|\.github)/|(^|/)\.[^/]*$|\.(test|spec)\.[a-z]+$|(^|/)test_[^/]*\.py$`)

// Supporting reports whether a produced file supports the work (tests,
// fixtures, scripts, dotfiles) rather than being what the customer asked for.
func Supporting(path string) bool { return supportingPath.MatchString(path) }

// Phase says what a ticket needs right now. It agrees with Queue: a pause
// left over on a ticket that has since reached a review step or ended does
// not count.
func Phase(t store.Ticket) api.TicketPhase {
	switch t.Status {
	case "done":
		return api.TicketPhaseDone
	case "cancelled":
		return api.TicketPhaseCancelled
	case "failed":
		return api.TicketPhaseFailed
	case "intake", "planning", "in_progress":
		if t.PausedReason != nil {
			return api.TicketPhasePaused
		}
		return api.TicketPhaseWorking
	}
	return api.TicketPhaseReview
}

// flow is the order a ticket moves through its statuses.
var flow = []struct {
	status         string
	gate, optional bool
}{
	{"intake", false, false}, {"story_review", true, false}, {"planning", false, false}, {"agent_review", true, true},
	{"plan_review", true, false}, {"in_progress", false, false}, {"acceptance", true, false}, {"done", false, false},
}

// Steps lays out the flow with where the ticket is. A failed ticket marks the
// step it failed at; a cancelled one did not record where it stopped.
func Steps(t store.Ticket) []api.TicketStep {
	at, failed := t.Status, false
	if t.Status == "failed" {
		failed = true
		if t.FailedFrom != nil {
			at = *t.FailedFrom
		}
	}
	pos := -1
	for i, f := range flow {
		if f.status == at {
			pos = i
		}
	}
	out := make([]api.TicketStep, 0, len(flow))
	for i, f := range flow {
		state := api.TicketStepState("todo")
		switch {
		case pos < 0:
		case i < pos || t.Status == "done":
			state = api.TicketStepState("past")
		case i == pos && failed:
			state = api.TicketStepState("failed")
		case i == pos:
			state = api.TicketStepState("current")
		}
		out = append(out, api.TicketStep{Status: api.TicketStatus(f.status), Gate: f.gate, Optional: f.optional, State: state})
	}
	return out
}

// Actions says what the customer may do, mirroring what the engine accepts.
func Actions(t store.Ticket) api.TicketActions {
	return api.TicketActions{
		Review: Phase(t) == api.TicketPhaseReview,
		Retry:  t.Status == "failed",
		Cancel: t.Status != "done" && t.Status != "cancelled",
	}
}

func progress(p store.TaskProgress) api.TaskProgress {
	return api.TaskProgress{Total: p.Total, Done: p.Done, Active: p.Active, Failed: p.Failed}
}

func optStatus(s *string) *api.TicketStatus {
	if s == nil {
		return nil
	}
	v := api.TicketStatus(*s)
	return &v
}

func Ticket(t store.Ticket) api.Ticket {
	var agent *string
	if t.PreferredAgent != "" {
		agent = &t.PreferredAgent
	}
	return api.Ticket{Phase: Phase(t), FailedFrom: optStatus(t.FailedFrom), Progress: progress(t.Progress), ScheduleId: optID(t.ScheduleID), ScheduleName: t.ScheduleName, Agent: agent, Queue: Queue(t), Id: ID(t.ID), ProjectId: ID(t.ProjectID), Number: t.Number, Title: t.Title, Request: t.Request,
		Status: api.TicketStatus(t.Status), PausedReason: t.PausedReason, Error: t.Error, CostUsd: t.CostUSD,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt}
}

// BlockedBy lists what still keeps a pending task from starting. It follows
// the rule in store.PromoteReadyTasks: every depends_on task of the same
// ticket must be done, and every waits_for task of another ticket must be
// done, cancelled (itself or its ticket) or gone.
func BlockedBy(k store.Task, project []store.ProjectTask) []api.TaskWait {
	out := []api.TaskWait{}
	if k.Status != "pending" {
		return out
	}
	number := 0
	for _, o := range project {
		if o.TicketID == k.TicketID {
			number = o.TicketNumber
			break
		}
	}
	for _, dep := range k.DependsOn {
		tid := ID(k.TicketID)
		tw := api.TaskWait{Ref: "#" + strconv.Itoa(number) + "/" + dep, TicketId: &tid, TicketNumber: number, Key: dep, Status: "missing"}
		for _, o := range project {
			if o.TicketID == k.TicketID && o.Key == dep {
				tw.Title, tw.Status = o.Title, o.Status
			}
		}
		if tw.Status != "done" {
			out = append(out, tw)
		}
	}
	for _, w := range waits(k, project) {
		if w.Status != "done" && w.Status != "cancelled" && w.Status != "gone" {
			out = append(out, w)
		}
	}
	return out
}

func waits(k store.Task, project []store.ProjectTask) []api.TaskWait {
	out := []api.TaskWait{}
	for _, w := range k.WaitsFor {
		tw := api.TaskWait{Ref: w, Status: "gone"}
		num, key, _ := strings.Cut(strings.TrimPrefix(w, "#"), "/")
		tw.TicketNumber, _ = strconv.Atoi(num)
		tw.Key = key
		for _, o := range project {
			if o.Ref() == w {
				id := ID(o.TicketID)
				tw.TicketId, tw.Title, tw.Status = &id, o.Title, o.Status
				if o.TicketStatus == "cancelled" {
					tw.Status = "cancelled"
				}
			}
		}
		out = append(out, tw)
	}
	return out
}

// ActiveRun is the short form of a run that is queued or running.
func ActiveRun(r store.Run) api.ActiveRun {
	since := r.CreatedAt
	if r.StartedAt != nil {
		since = *r.StartedAt
	}
	return api.ActiveRun{Id: ID(r.ID), AgentSlug: r.AgentSlug, Purpose: r.Purpose, Status: api.RunStatus(r.Status), Since: since}
}

// Task renders a task. project is every task of the project, used to say
// what the tasks it waits for or is blocked by are doing. runs are the
// ticket's runs, oldest first, used to say who is working on the task now.
func Task(k store.Task, project []store.ProjectTask, runs []store.Run) api.Task {
	out := task(k, project)
	for _, r := range runs {
		if r.Live() && r.TaskID != nil && *r.TaskID == k.ID {
			a := ActiveRun(r)
			out.ActiveRun = &a
		}
	}
	return out
}

func task(k store.Task, project []store.ProjectTask) api.Task {
	deps := k.DependsOn
	if deps == nil {
		deps = []string{}
	}
	var failure *string
	if k.Status == "failed" {
		failure = k.Feedback
	}
	return api.Task{WaitsFor: waits(k, project), BlockedBy: BlockedBy(k, project), Error: failure, Id: ID(k.ID), Key: k.Key, Title: k.Title, Description: k.Description, Skill: k.Skill, AgentSlug: k.AgentSlug,
		ModelTier: api.TaskModelTier(k.ModelTier), Acceptance: k.Acceptance, Status: api.TaskStatus(k.Status), DependsOn: deps,
		ReviewRounds: k.ReviewRounds, ResultSummary: k.ResultSummary, CostUsd: k.CostUSD}
}

// Failure says what a failed ticket failed on: the tasks that failed, each
// with its most recent run. It is nil for a ticket that has not failed.
func Failure(t store.Ticket, tasks []store.Task, runs []store.Run) *api.TicketFailure {
	if t.Status != "failed" {
		return nil
	}
	f := api.TicketFailure{Step: optStatus(t.FailedFrom), Tasks: []api.FailedTask{}}
	if t.Error != nil {
		f.Message = *t.Error
	}
	for _, k := range tasks {
		if k.Status != "failed" {
			continue
		}
		ft := api.FailedTask{Key: k.Key, Title: k.Title}
		if k.Feedback != nil {
			ft.Message = *k.Feedback
		}
		for _, r := range runs {
			if r.TaskID != nil && *r.TaskID == k.ID {
				ft.RunId = optID(&r.ID)
			}
		}
		f.Tasks = append(f.Tasks, ft)
	}
	return &f
}

// TicketDetail renders a ticket with its tasks. runs are the ticket's runs, oldest first.
func TicketDetail(t store.Ticket, tasks []store.Task, pending []store.Agent, owner string, siblings []store.Ticket, project []store.ProjectTask, runs []store.Run) api.TicketDetail {
	b := Ticket(t)
	d := api.TicketDetail{Phase: b.Phase, FailedFrom: b.FailedFrom, Progress: b.Progress,
		Steps: Steps(t), Actions: Actions(t), ActiveRuns: []api.Run{}, Failure: Failure(t, tasks, runs),
		ScheduleId: b.ScheduleId, ScheduleName: b.ScheduleName, Agent: b.Agent, Queue: api.TicketDetailQueue(b.Queue), Id: b.Id, ProjectId: b.ProjectId, Number: b.Number, Title: b.Title, Request: b.Request, Status: b.Status,
		PausedReason: b.PausedReason, Error: b.Error, CostUsd: b.CostUsd, CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt,
		PlanSummary: t.PlanSummary, Tasks: []api.Task{}, PendingAgents: []api.Agent{}}
	if t.Story != nil {
		tests := t.Story.AcceptanceTests
		if tests == nil {
			tests = []string{}
		}
		d.Story = &api.Story{Title: t.Story.Title, Narrative: t.Story.Narrative, AcceptanceTests: tests}
	}
	// The check is shown only for the work it was made on: at the acceptance
	// step and after, and only while it still matches the story's tests.
	if (t.Status == "acceptance" || t.Status == "done") && t.Story != nil && len(t.AcceptanceChecks) > 0 && len(t.AcceptanceChecks) == len(t.Story.AcceptanceTests) {
		list := []api.AcceptanceCheck{}
		for i, c := range t.AcceptanceChecks {
			list = append(list, api.AcceptanceCheck{Test: t.Story.AcceptanceTests[i], Result: api.AcceptanceCheckResult(c.Result), Evidence: c.Evidence})
		}
		d.AcceptanceChecks = &list
	}
	for _, k := range tasks {
		d.Tasks = append(d.Tasks, Task(k, project, runs))
	}
	for _, r := range runs {
		if r.Live() {
			d.ActiveRuns = append(d.ActiveRuns, Run(r))
		}
	}
	if len(t.Overlaps) > 0 {
		list := []api.Overlap{}
		for _, o := range t.Overlaps {
			ov := api.Overlap{TicketNumber: o.Ticket, Note: o.Note}
			for _, s := range siblings {
				if s.Number == o.Ticket {
					id := ID(s.ID)
					ov.TicketId, ov.Title = &id, s.Title
				}
			}
			list = append(list, ov)
		}
		d.Overlaps = &list
	}
	for _, a := range pending {
		d.PendingAgents = append(d.PendingAgents, Agent(a, owner))
	}
	return d
}

func Agent(a store.Agent, owner string) api.Agent {
	if a.OwnerUserID == nil {
		owner = ""
	}
	due := a.Stage != "retired" && time.Since(a.LastReviewedAt) > ReviewEvery
	skills, tools := a.Skills, a.Tools
	if skills == nil {
		skills = []string{}
	}
	if tools == nil {
		tools = []string{}
	}
	return api.Agent{Slug: a.Slug, Name: a.Name, Purpose: a.Purpose, Owner: owner, Role: api.AgentRole(a.Role), Skills: skills,
		Provider: api.AgentProvider(a.Provider), Model: a.Model, ModelChoice: a.Model, PlannerPicksModel: a.PlannerPicksModel, Edited: a.EditedAt != nil, Instructions: a.Instructions, Tools: tools, Image: a.Image,
		Stage: api.AgentStage(a.Stage), Approved: a.ApprovedAt != nil, CreatedBy: api.AgentCreatedBy(a.CreatedBy),
		RetireReason: a.RetireReason, ReviewDue: &due, Runs: a.Runs, FailedRuns: a.FailedRuns, CostUsd: a.CostUSD, CreatedAt: a.CreatedAt}
}

func Run(r store.Run) api.Run {
	var ticket *string
	if r.TicketID != "" {
		ticket = &r.TicketID
	}
	return api.Run{Id: ID(r.ID), TicketId: optID(ticket), ScheduleRunId: optID(r.ScheduleRunID), TaskId: optID(r.TaskID), TaskKey: r.TaskKey, AgentSlug: r.AgentSlug,
		Purpose: api.RunPurpose(r.Purpose), Provider: r.Provider, Model: r.Model, Status: api.RunStatus(r.Status), Result: r.Result,
		Error: r.Error, InputTokens: r.InputTokens + r.CacheReadTokens + r.CacheWriteTokens, OutputTokens: r.OutputTokens,
		CostUsd: r.CostUSD, Turns: r.Turns, CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt}
}

func RunEvent(e store.RunEvent) api.RunEvent {
	payload := map[string]any{}
	_ = json.Unmarshal(e.Payload, &payload)
	return api.RunEvent{Id: e.ID, RunId: ID(e.RunID), Seq: e.Seq, Ts: e.TS, Type: e.Type, Payload: payload}
}

func Message(m store.Message) api.Message {
	out := api.Message{Id: ID(m.ID), ProjectId: ID(m.ProjectID), TicketId: optID(m.TicketID), TicketNumber: m.TicketNumber,
		AuthorKind: api.MessageAuthorKind(m.AuthorKind), Author: m.Author, Recipient: m.Recipient, Body: m.Body, Channel: m.Channel, CreatedAt: m.CreatedAt}
	if m.Reconstruction {
		t := true
		out.Reconstruction = &t
	}
	return out
}

// ScheduleRun renders one start of a schedule.
func ScheduleRun(r store.ScheduleRun) api.ScheduleRun {
	agents := r.Agents
	if agents == nil {
		agents = []string{}
	}
	out := api.ScheduleRun{Id: ID(r.ID), ScheduleId: ID(r.ScheduleID), ScheduledFor: r.ScheduledFor, Origin: api.ScheduleRunOrigin(r.Origin),
		Status: api.ScheduleRunStatus(r.Status), Detail: r.Detail, TicketId: optID(r.TicketID), TicketNumber: r.TicketNumber, TicketTitle: r.TicketTitle,
		Agents: agents, CostUsd: r.CostUSD, CreatedAt: r.CreatedAt, Handoff: optText(r.Handoff), Review: optText(r.Review), Security: optText(r.Security)}
	if len(r.BlockedHosts) > 0 {
		hosts := r.BlockedHosts
		out.BlockedHosts = &hosts
	}
	if r.Step != "" {
		step := api.ScheduleRunStep(r.Step)
		out.Step = &step
	}
	return out
}

func optText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// ScheduleRunDetail is one start with its agent runs and the files it changed.
func ScheduleRunDetail(s store.Schedule, r store.ScheduleRun, runs []store.Run, files []store.Artifact) api.ScheduleRunDetail {
	out := api.ScheduleRunDetail{Run: ScheduleRun(r), ScheduleName: s.Name, Runs: []api.Run{}, Files: []api.Artifact{}}
	pid := ID(s.ProjectID)
	out.ProjectId = &pid
	for _, x := range runs {
		out.Runs = append(out.Runs, Run(x))
	}
	for _, a := range files {
		out.Files = append(out.Files, Artifact(a))
	}
	return out
}

// Schedule renders a schedule with its timetable in words and its next
// starts, so no client has to work those out.
func Schedule(s store.Schedule, last *store.ScheduleRun) api.Schedule {
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		loc = time.UTC
	}
	spec := schedule.Spec{Days: s.Days, Times: s.Times}
	if s.OnceDate != nil {
		spec.OnceDate = *s.OnceDate
	}
	days, times := s.Days, s.Times
	if days == nil {
		days = []string{}
	}
	if times == nil {
		times = []string{}
	}
	hosts := s.AllowedHosts
	if hosts == nil {
		hosts = []string{}
	}
	out := api.Schedule{Id: ID(s.ID), ProjectId: ID(s.ProjectID), ProjectName: s.ProjectName, Name: s.Name, Kind: api.ScheduleKind(s.Kind),
		Instruction: s.Instruction, Agent: s.AgentSlug, AllProjects: s.AllProjects, WebSearch: s.WebSearch,
		Days: days, Times: times, OnceDate: s.OnceDate, Timezone: s.Timezone, Sentence: schedule.Sentence(spec),
		State: api.ScheduleState(s.State), PauseReason: s.PauseReason, NextAt: s.NextFireAt, Upcoming: []time.Time{},
		MaxRunUsd: s.MaxRunUSD, AllowedHosts: hosts, MonthlyUsd: s.MonthlyUSD, SpentMonthUsd: s.SpentMonth,
		Runs: s.Runs, CreatedBy: s.CreatedBy, CreatedAt: s.CreatedAt}
	if s.State == "active" && s.NextFireAt != nil {
		out.Upcoming = append([]time.Time{*s.NextFireAt}, schedule.Upcoming(spec, loc, *s.NextFireAt, 2)...)
	}
	if last != nil {
		v := ScheduleRun(*last)
		out.LastRun = &v
	}
	return out
}

// TaskRef names a task the way chat and plans refer to it: "#3/T2".
func TaskRef(k store.ProjectTask) api.TaskWait {
	id := ID(k.TicketID)
	return api.TaskWait{Ref: k.Ref(), TicketId: &id, TicketNumber: k.TicketNumber, Key: k.Key, Title: k.Title, Status: k.Status}
}

func Decision(d store.Decision) api.Decision {
	return api.Decision{Id: ID(d.ID), TicketId: ID(d.TicketID), TaskKey: d.TaskKey, AgentSlug: d.AgentSlug, Title: d.Title,
		Decision: d.Decision, Rationale: d.Rationale, Alternatives: d.Alternatives, CreatedAt: d.CreatedAt}
}

// mediaTypes are the files shown as what they are, from their bytes, rather
// than from text: a document, a picture, a font. An SVG is text.
var mediaTypes = map[string]string{
	".pdf": "application/pdf",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".avif": "image/avif", ".bmp": "image/bmp", ".ico": "image/x-icon",
	".ttf": "font/ttf", ".otf": "font/otf", ".woff": "font/woff", ".woff2": "font/woff2",
}

// MediaType names the type of a file artifact whose content is not text, or
// "" for one shown from its content.
func MediaType(kind, name string) string {
	if kind != "file" {
		return ""
	}
	return mediaTypes[strings.ToLower(path.Ext(name))]
}

// MaxFileBytes is the largest file sent to a person straight from the repository.
const MaxFileBytes = 50 << 20

// BinaryNote and TooLargeNote stand in an artifact's content for a file whose
// text is not kept. NotShown reads them back.
func BinaryNote(size int) string {
	return fmt.Sprintf("(Binary file, %d bytes. It is in the project repository.)", size)
}

func TooLargeNote(size int) string {
	return fmt.Sprintf("(This file is %d KB, too large to show here. It is in the project repository.)", size/1024)
}

var note = regexp.MustCompile(`^\((?:Binary file, (\d+) bytes\.|This file is (\d+) KB, too large to show here\.) It is in the project repository\.\)$`)

// NotShown says why a file artifact's content is only a note, and the size of
// the file in bytes; "" when the content is the file's own text.
func NotShown(kind, content string) (reason api.ArtifactNotShown, size int64) {
	if kind != "file" {
		return "", 0
	}
	m := note.FindStringSubmatch(content)
	if m == nil {
		return "", 0
	}
	reason = api.Binary
	if m[1] != "" {
		size, _ = strconv.ParseInt(m[1], 10, 64)
	} else {
		reason = api.TooLarge
		size, _ = strconv.ParseInt(m[2], 10, 64)
		size *= 1024
	}
	if size > MaxFileBytes {
		reason = api.TooLargeToSend
	}
	return reason, size
}

func Artifact(a store.Artifact) api.Artifact {
	var media *string
	if m := MediaType(a.Kind, a.Name); m != "" {
		media = &m
	}
	var notShown *api.ArtifactNotShown
	var size *int64
	if why, n := NotShown(a.Kind, a.Content); why != "" {
		notShown, size = &why, &n
	}
	return api.Artifact{MediaType: media, NotShown: notShown, Size: size, Supporting: a.Kind == "file" && Supporting(a.Name), Id: ID(a.ID), TicketId: optID(a.TicketID), ScheduleId: optID(a.ScheduleID), ScheduleName: a.ScheduleName, TaskKey: a.TaskKey, Kind: a.Kind, Name: a.Name, Content: a.Content, CreatedAt: a.CreatedAt}
}

func Notification(n store.Notification) api.Notification {
	return api.Notification{Url: n.URL, Id: ID(n.ID), TicketId: optID(n.TicketID), Kind: n.Kind, Title: n.Title, Body: n.Body, Read: n.Read, CreatedAt: n.CreatedAt}
}
