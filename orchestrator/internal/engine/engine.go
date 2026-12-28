// Package engine is the orchestrator: it decides which agent runs next, starts
// worker containers, receives their events, and moves tickets and tasks
// through the workflow. The state machine lives here and in PostgreSQL, never
// inside a model.
package engine

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"melechetai/internal/hub"
	"melechetai/internal/llm"
	"melechetai/internal/notify"
	"melechetai/internal/secure"
	"melechetai/internal/store"
)

type Config struct {
	// Instance tells this orchestrator's worker containers from those of
	// another orchestrator on the same Docker host. Empty means the default.
	Instance      string
	DataDir       string // same path on the host and in this container, so worker bind mounts resolve
	DockerSocket  string
	WorkerImage   string
	WorkerNetwork string
	// RunNetworks gives every run a network of its own, so workers cannot
	// reach each other (runnet.go). WorkerNetwork is then not used for runs.
	RunNetworks bool
	// WorkerSubnets is the IPv4 range run networks are cut from.
	WorkerSubnets string
	// SelfContainer is this orchestrator's own container, which joins each
	// run's network.
	SelfContainer string
	// WorkerRuntime is the OCI runtime for workers, such as "runsc" for
	// gVisor. Empty means Docker's default.
	WorkerRuntime string
	// EgressMaxBytes is how much one run may move through the web proxy,
	// both ways together. 0 means no limit.
	EgressMaxBytes int64
	// MaxRepoBytes is the largest repository that may be imported.
	MaxRepoBytes int64
	InternalURL  string // how workers reach this process
	EgressURL    string // the forward proxy workers reach the internet through
	// Providers are the companies whose models can be used, the first being
	// the one shown to a person who has no key yet. There is no platform key:
	// every call uses the key of the person it is made for (keys.go).
	Providers []llm.Provider
	MaxRuns   int
	// MaxRunsPerPerson is how many agent runs one person's key may pay for
	// at the same time, so one person's work cannot take every worker.
	MaxRunsPerPerson int
	// MaxProjectsPerPerson is how many projects one person may own.
	MaxProjectsPerPerson int
	RunBudgetUSD         float64
	RunMaxTurns          int
	AllowFake            bool // lets agent definitions use the scripted test engine
}

type Engine struct {
	cfg    Config
	st     *store.Store
	hub    *hub.Hub
	notify *notify.Notifier
	docker *Docker
	pii    *store.PII
	keys   *keyRing
	names  sync.Map     // user id -> cachedKey holding a display name
	egress *egressProxy // set once the web proxy is serving

	// pushHooks is the directory with the check of what people push.
	pushHooks func() (string, error)
	// The models the admin holds default models at (models.go).
	held sync.Map
	// The models each person's keys can use, remembered for a while, and
	// which of them are being asked for again.
	offers, asking sync.Map

	mu   sync.Mutex // serialises every workflow transition
	kick chan struct{}
	// Briefs whose breakdown is being drafted right now.
	drafting sync.Map
	// Schedule runs whose change the security agent is checking in this process.
	checking sync.Map
}

func New(cfg Config, st *store.Store, pii *store.PII, h *hub.Hub, n *notify.Notifier) *Engine {
	if cfg.Instance != "" {
		runLabel = cfg.Instance + ".run-id"
	}
	e := &Engine{cfg: cfg, st: st, pii: pii, hub: h, notify: n, docker: NewDocker(cfg.DockerSocket),
		keys:      &keyRing{pii: pii, cache: map[keyOf]cachedKey{}, changes: map[keyOf]int{}},
		pushHooks: sync.OnceValues(hooksDir), kick: make(chan struct{}, 1)}
	return e
}

// Kick asks the scheduler to look for work now.
func (e *Engine) Kick() {
	select {
	case e.kick <- struct{}{}:
	default:
	}
}

// Run is the scheduler loop. It returns when ctx is cancelled.
func (e *Engine) Run(ctx context.Context) {
	e.reconcile(ctx)
	go e.backfillDeliverables(ctx)
	schedule := time.NewTicker(5 * time.Second)
	watchdog := time.NewTicker(15 * time.Second)
	defer schedule.Stop()
	defer watchdog.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-watchdog.C:
			e.watch(ctx)
		case <-schedule.C:
			e.fireDue(ctx, time.Now())
			e.tick(ctx)
		case <-e.kick:
			e.tick(ctx)
		}
	}
}

// --- starting runs ---

// RunSpec is everything needed to start one agent run. A run belongs to a
// ticket, or to one start of a work schedule (ScheduleRunID and ProjectID
// set, Ticket left empty).
type RunSpec struct {
	Ticket        store.Ticket
	ScheduleRunID *string
	ProjectID     string
	Task          *store.Task
	Agent         store.Agent
	Purpose       string
	Model         string
	Prompt        string
	Workdir       string
	OutputSchema  string
}

// workerTask is the JSON a worker receives. Keep in step with worker/src/events.ts.
type workerTask struct {
	RunID        string          `json:"runId"`
	Provider     string          `json:"provider"`
	Model        string          `json:"model"`
	Purpose      string          `json:"purpose"`
	AgentSlug    string          `json:"agentSlug"`
	Prompt       string          `json:"prompt"`
	Instructions string          `json:"instructions"`
	Tools        []string        `json:"tools,omitempty"`
	MaxTurns     int             `json:"maxTurns"`
	MaxBudgetUSD float64         `json:"maxBudgetUsd"`
	OutputSchema json.RawMessage `json:"outputSchema,omitempty"`
	// Unattended is a schedule's run, held to the sites its schedule lists.
	Unattended bool `json:"unattended,omitempty"`
}

func (e *Engine) hasCapacity(ctx context.Context) bool {
	n, err := e.st.Q().CountLiveRuns(ctx)
	return err == nil && n < e.cfg.MaxRuns
}

// maxSchedulesPerProject and maxMembersPerProject bound what one project may
// hold. They are far above ordinary use and only stop runaway growth.
const (
	maxSchedulesPerProject = 30
	MaxMembersPerProject   = 25
)

// roomFor reports whether another agent run may start for a ticket or a
// schedule: the platform has a free worker, and the person who pays is not
// already at their share. A run that must wait starts on a later tick.
func (e *Engine) roomFor(ctx context.Context, kind, id string) bool {
	if !e.hasCapacity(ctx) {
		return false
	}
	if e.cfg.MaxRunsPerPerson <= 0 {
		return true
	}
	payer, err := e.st.Q().Payer(ctx, kind, id)
	if err != nil {
		return false
	}
	n, err := e.st.Q().LiveRunsPaidBy(ctx, payer)
	return err == nil && n < e.cfg.MaxRunsPerPerson
}

// ErrNotOwner is returned when something only a project's owner may do is
// tried by someone else.
var ErrNotOwner = errors.New("only the project's owner can do that")

// ownerActs reports whether the acting person is the project's owner. With
// nobody acting (the workflow itself), it holds.
func (e *Engine) ownerActs(ctx context.Context, projectID string) error {
	actor := actorOf(ctx)
	if actor == "" {
		return nil
	}
	p, err := e.st.Q().Project(ctx, projectID)
	if err != nil {
		return err
	}
	if p.OwnerUserID != actor {
		return ErrNotOwner
	}
	return nil
}

// MayOwnAnotherProject is ErrInvalid when a person is at the limit of
// projects they may own.
func (e *Engine) MayOwnAnotherProject(ctx context.Context, userID string) error {
	if e.cfg.MaxProjectsPerPerson <= 0 {
		return nil
	}
	n, err := e.st.Q().OwnedProjects(ctx, userID)
	if err != nil {
		return err
	}
	if n >= e.cfg.MaxProjectsPerPerson {
		return invalid("you already have %d projects, the most one person may have here", n)
	}
	return nil
}

// startRun creates the run record and its container. Access is re-checked on
// every start: a definition that is not approved, or not in a runnable stage,
// does not run.
func (e *Engine) startRun(ctx context.Context, s RunSpec, budgetLeft float64) error {
	if !s.Agent.Usable() {
		return fmt.Errorf("agent %q is not approved for use (stage %s)", s.Agent.Slug, s.Agent.Stage)
	}
	if s.Agent.Provider == "fake" && !e.cfg.AllowFake {
		return fmt.Errorf("agent %q uses the test engine, which is disabled", s.Agent.Slug)
	}
	token := secure.NewToken()
	var taskID *string
	if s.Task != nil {
		taskID = &s.Task.ID
	}
	projectID := s.Ticket.ProjectID
	if s.ScheduleRunID != nil {
		projectID = s.ProjectID
	}
	q := e.st.Q()
	// Who is charged is kept with the run, for the record of what each key paid.
	payer := ""
	if s.ScheduleRunID != nil {
		if r, err := q.ScheduleRun(ctx, *s.ScheduleRunID); err == nil {
			payer, _ = q.Payer(ctx, "schedule", r.ScheduleID)
		}
	} else {
		payer, _ = q.Payer(ctx, "ticket", s.Ticket.ID)
	}
	// The payer's key decides the provider, and with it the engine.
	p, model := e.pick(ctx, payer, s.Agent, s.Model)
	engine := p.Engine()
	if s.Agent.Provider == "fake" {
		engine = s.Agent.Provider
	} else if why := e.keyTroubleWith(ctx, payer, p); why != "" {
		return ErrKey{why}
	}
	budget := max(min(e.cfg.RunBudgetUSD, budgetLeft), 0.10)
	runID, err := q.CreateRun(ctx, store.NewRun{ProjectID: projectID, TicketID: s.Ticket.ID, ScheduleRunID: s.ScheduleRunID, TaskID: taskID,
		AgentSlug: s.Agent.Slug, Purpose: s.Purpose, Provider: engine, Model: model, Workdir: s.Workdir,
		TokenHash: secure.HashToken(token), PayerUserID: payer, BudgetUSD: budget})
	if err != nil {
		return err
	}
	task := workerTask{RunID: runID, Provider: engine, Model: model, Purpose: s.Purpose, AgentSlug: s.Agent.Slug,
		Prompt: s.Prompt, Instructions: s.Agent.Instructions + "\n\n" + platformRules + "\n\n" + workerGuideRules, Tools: s.Agent.Tools,
		MaxTurns: e.cfg.RunMaxTurns, MaxBudgetUSD: budget,
		Unattended: s.ScheduleRunID != nil}
	if s.OutputSchema != "" {
		task.OutputSchema = json.RawMessage(s.OutputSchema)
	}
	taskJSON, _ := json.Marshal(task)
	env := []string{
		"TASK_B64=" + base64.StdEncoding.EncodeToString(taskJSON),
		"ORCHESTRATOR_URL=" + e.cfg.InternalURL,
		"RUN_TOKEN=" + token,
		"GIT_AUTHOR_NAME=" + s.Agent.Name, "GIT_AUTHOR_EMAIL=" + s.Agent.Slug + "@agents.local",
		"GIT_COMMITTER_NAME=" + s.Agent.Name, "GIT_COMMITTER_EMAIL=" + s.Agent.Slug + "@agents.local",
		// The worker network reaches nothing but this process; the web is
		// reached through its proxy, which decides per run where it may go.
		"HTTPS_PROXY=" + e.cfg.EgressURL, "HTTP_PROXY=" + e.cfg.EgressURL,
		"https_proxy=" + e.cfg.EgressURL, "http_proxy=" + e.cfg.EgressURL,
		"NO_PROXY=" + internalHost(e.cfg.InternalURL), "no_proxy=" + internalHost(e.cfg.InternalURL),
		// No telemetry, update checks or other calls the run does not need.
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
	}
	// The worker never holds the real key. Its run token is exchanged for
	// the key by the proxy in this process, and dies with the run.
	env = append(env, p.WorkerEnv(e.cfg.InternalURL+proxyPrefix(p), token)...)
	if e.cfg.AllowFake {
		env = append(env, "ALLOW_FAKE_PROVIDER=1")
	}
	// Only a built-in agent may name its own image. An agent a person or an
	// agent defined always runs in the platform's worker image: otherwise a
	// definition could start any container image on this host.
	image := e.cfg.WorkerImage
	if s.Agent.CreatedBy == "system" && s.Agent.Image != "" {
		image = s.Agent.Image
	}
	network := e.cfg.WorkerNetwork
	var containerID string
	if e.cfg.RunNetworks {
		network, err = e.openRunNetwork(ctx, runID)
	}
	if err == nil {
		containerID, err = e.docker.Create(ctx, ContainerSpec{
			Name: "agent-run-" + runID, Image: image, Network: network, Runtime: e.cfg.WorkerRuntime, Env: env,
			Labels: map[string]string{runLabel: runID, "melechet-ai.agent": s.Agent.Slug},
			Binds:  []string{s.Workdir + ":/workspace"}, MemoryBytes: 2 << 30, CPUs: 2,
		})
	}
	if err == nil {
		err = e.docker.Start(ctx, containerID)
	}
	if err != nil {
		if containerID != "" {
			_ = e.docker.Remove(ctx, containerID)
		}
		e.closeRunNetwork(ctx, runID)
		e.finishLocked(ctx, runID, store.RunResult{Status: "failed", Error: "could not start worker: " + err.Error()})
		return nil // the failure is handled like any failed run
	}
	if err := q.MarkRunStarted(ctx, runID, containerID); err != nil {
		return err
	}
	slog.Info("run started", "run", runID, "network", network, "agent", s.Agent.Slug, "purpose", s.Purpose, "ticket", s.Ticket.Number, "schedule_run", deref(s.ScheduleRunID))
	e.hub.Activity(ctx, "run", projectID, s.Ticket.ID)
	go e.watchContainer(context.WithoutCancel(ctx), runID, containerID)
	return nil
}

// watchContainer handles a worker that exits without reporting a result.
func (e *Engine) watchContainer(ctx context.Context, runID, containerID string) {
	code, err := e.docker.Wait(ctx, containerID)
	time.Sleep(2 * time.Second) // let a final event that is in flight land first
	if run, rerr := e.st.Q().Run(ctx, runID); rerr == nil && run.Live() {
		msg := fmt.Sprintf("worker exited with code %d before reporting a result", code)
		if err != nil {
			msg = "lost the worker container: " + err.Error()
		}
		if logs := strings.TrimSpace(e.docker.Logs(ctx, containerID)); logs != "" {
			msg += "\n" + logs
		}
		e.Finish(ctx, runID, store.RunResult{Status: "failed", Error: msg})
	}
	_ = e.docker.Remove(ctx, containerID)
	e.closeRunNetwork(ctx, runID)
	if e.egress != nil {
		e.egress.forget(runID)
	}
}

// --- finishing runs ---

// Finish records a run's outcome and advances the workflow. Safe to call more
// than once for the same run: only the first call has any effect.
func (e *Engine) Finish(ctx context.Context, runID string, r store.RunResult) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.finishLocked(ctx, runID, r)
}

func (e *Engine) finishLocked(ctx context.Context, runID string, r store.RunResult) {
	ctx = context.WithoutCancel(ctx)
	first, err := e.st.Q().FinishRun(ctx, runID, r)
	if err != nil {
		slog.Error("finish run", "run", runID, "err", err)
		return
	}
	if !first {
		return
	}
	run, err := e.st.Q().Run(ctx, runID)
	if err != nil {
		return
	}
	slog.Info("run finished", "run", runID, "agent", run.AgentSlug, "purpose", run.Purpose, "status", run.Status, "cost", run.CostUSD)
	// A run that failed because its payer's key stopped working is not the
	// agent's failure: it does not count as a try. The step stays where it
	// is, the next tick pauses the ticket, and it starts again once the key
	// works.
	if run.Status == "failed" && run.TicketID != "" {
		if payer, err := e.st.Q().Payer(ctx, "run", run.ID); err == nil && (e.payTrouble(ctx, payer, run.ProjectID) != "" || e.runKeyTrouble(ctx, payer, run)) {
			e.hub.Activity(ctx, "run", run.ProjectID, run.TicketID)
			e.Kick()
			return
		}
	}
	if run.TicketID == "" {
		// A work schedule's run, or one whose schedule was deleted meanwhile.
		if run.ScheduleRunID != nil {
			e.afterScheduleRun(ctx, run)
		}
		e.hub.Activity(ctx, "run", run.ProjectID, "")
		e.Kick()
		return
	}
	if err := e.afterRun(ctx, run); err != nil {
		slog.Error("workflow step failed", "run", runID, "err", err)
		if t, terr := e.st.Q().Ticket(ctx, run.TicketID); terr == nil {
			e.failTicket(ctx, t, "internal error after "+run.Purpose+": "+err.Error())
		}
	}
	e.hub.Activity(ctx, "run", run.ProjectID, run.TicketID)
	e.hub.Activity(ctx, "ticket", run.ProjectID, run.TicketID)
	e.Kick()
}

// runKeyTrouble reports whether the key a run worked with stopped working.
func (e *Engine) runKeyTrouble(ctx context.Context, payer string, run store.Run) bool {
	p := e.providerOfRun(run)
	return p != nil && e.keyTroubleWith(ctx, payer, p) != ""
}

// providerOfRun is whose models a run uses; nil for the test engine.
func (e *Engine) providerOfRun(run store.Run) llm.Provider {
	for _, p := range e.cfg.Providers {
		if p.Engine() == run.Provider {
			return p
		}
	}
	return nil
}

// StopRun cancels a live run at the user's request.
func (e *Engine) StopRun(ctx context.Context, runID string) error {
	run, err := e.st.Q().Run(ctx, runID)
	if err != nil {
		return err
	}
	if !run.Live() {
		return nil
	}
	if run.ContainerID != nil {
		_ = e.docker.Remove(ctx, *run.ContainerID)
	}
	e.Finish(ctx, runID, store.RunResult{Status: "cancelled", Error: "stopped by the user"})
	return nil
}

// failureText explains why a run did not succeed.
func failureText(run store.Run) string {
	switch {
	case run.Error != nil && *run.Error != "":
		return *run.Error
	case run.Result != nil && *run.Result != "":
		return *run.Result
	}
	return "run " + run.Status
}
