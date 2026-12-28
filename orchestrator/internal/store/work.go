package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// --- agent definitions (the registry) ---

type Agent struct {
	Slug, Name, Purpose, Role, Provider, Model, Instructions, Image, Stage, CreatedBy string
	Skills, Tools                                                                     []string
	OwnerUserID, RetireReason, CreatedForTicket                                       *string
	ApprovedAt, RetiredAt                                                             *time.Time
	LastReviewedAt, CreatedAt                                                         time.Time
	Runs, FailedRuns                                                                  int
	CostUSD                                                                           float64
	// PlannerPicksModel: the model of each task is the planner's choice, not
	// Model. EditedAt is set once someone changed a built-in agent's text.
	PlannerPicksModel bool
	EditedAt          *time.Time
}

// Usable reports whether the definition may be run: in testing (once approved)
// or in production.
func (a Agent) Usable() bool {
	return a.ApprovedAt != nil && (a.Stage == "testing" || a.Stage == "production")
}

const agentCols = `a.slug, a.name, a.purpose, a.role, a.provider, a.model, a.instructions, a.image, a.stage, a.created_by,
	a.skills, a.tools, a.owner_user_id, a.retire_reason, a.created_for_ticket, a.approved_at, a.retired_at, a.last_reviewed_at, a.created_at,
	a.planner_picks_model, a.edited_at,
	(select count(*) from agent_runs r where r.agent_slug=a.slug),
	(select count(*) from agent_runs r where r.agent_slug=a.slug and r.status in ('failed','stuck')),
	coalesce((select sum(cost_usd) from agent_runs r where r.agent_slug=a.slug),0)::float8`

func scanAgent(r pgx.Row) (Agent, error) {
	var a Agent
	err := r.Scan(&a.Slug, &a.Name, &a.Purpose, &a.Role, &a.Provider, &a.Model, &a.Instructions, &a.Image, &a.Stage, &a.CreatedBy,
		&a.Skills, &a.Tools, &a.OwnerUserID, &a.RetireReason, &a.CreatedForTicket, &a.ApprovedAt, &a.RetiredAt, &a.LastReviewedAt, &a.CreatedAt,
		&a.PlannerPicksModel, &a.EditedAt,
		&a.Runs, &a.FailedRuns, &a.CostUSD)
	return a, notFound(err)
}

func (q Q) agents(ctx context.Context, where string, args ...any) ([]Agent, error) {
	rows, err := q.q.Query(ctx, `select `+agentCols+` from agent_definitions a `+where+` order by a.created_at, a.slug`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Agent, error) { return scanAgent(r) })
}

func (q Q) Agents(ctx context.Context) ([]Agent, error) { return q.agents(ctx, "") }

func (q Q) PendingAgents(ctx context.Context, ticketID string) ([]Agent, error) {
	return q.agents(ctx, `where a.created_for_ticket=$1 and a.approved_at is null and a.stage='testing'`, ticketID)
}

func (q Q) Agent(ctx context.Context, slug string) (Agent, error) {
	return scanAgent(q.q.QueryRow(ctx, `select `+agentCols+` from agent_definitions a where a.slug=$1`, slug))
}

// UpsertSystemAgent installs a built-in agent. Model, provider and stage are
// left alone when the row already exists, and so is the text of an agent
// someone has edited, so changes survive restarts and updates.
func (q Q) UpsertSystemAgent(ctx context.Context, a Agent) error {
	_, err := q.q.Exec(ctx, `insert into agent_definitions(slug,name,purpose,role,skills,provider,model,instructions,tools,image,stage,approved_at,created_by,owner_user_id)
		values($1,$2,$3,$4,coalesce($5::text[],'{}'),$6,$7,$8,coalesce($9::text[],'{}'),$10,'production',now(),'system',$11)
		on conflict (slug) do update set
		name=case when agent_definitions.edited_at is null then excluded.name else agent_definitions.name end,
		purpose=case when agent_definitions.edited_at is null then excluded.purpose else agent_definitions.purpose end,
		instructions=case when agent_definitions.edited_at is null then excluded.instructions else agent_definitions.instructions end,
		tools=excluded.tools, skills=excluded.skills, owner_user_id=coalesce(agent_definitions.owner_user_id, excluded.owner_user_id)`,
		a.Slug, a.Name, a.Purpose, a.Role, a.Skills, a.Provider, a.Model, a.Instructions, a.Tools, a.Image, a.OwnerUserID)
	return err
}

func (q Q) CreateAgent(ctx context.Context, a Agent) error {
	_, err := q.q.Exec(ctx, `insert into agent_definitions(slug,name,purpose,role,skills,provider,model,instructions,tools,image,stage,created_by,created_for_ticket,owner_user_id)
		values($1,$2,$3,$4,coalesce($5::text[],'{}'),$6,$7,$8,coalesce($9::text[],'{}'),$10,'testing',$11,$12,$13)`,
		a.Slug, a.Name, a.Purpose, a.Role, a.Skills, a.Provider, a.Model, a.Instructions, a.Tools, a.Image, a.CreatedBy, a.CreatedForTicket, a.OwnerUserID)
	return err
}

// AgentPatch changes the fields that are not nil.
type AgentPatch struct {
	Name, Purpose, Instructions, Model *string
	Engine                             *string // set with an exact model: the engine that runs it
	PlannerPicksModel                  *bool
	Skills, Tools                      []string // nil: unchanged; empty: none
}

// UpdateAgent changes an agent's definition. A built-in agent whose text
// changes is marked as edited.
func (q Q) UpdateAgent(ctx context.Context, slug string, p AgentPatch) error {
	_, err := q.q.Exec(ctx, `update agent_definitions set
		edited_at = case when created_by='system' and (coalesce($2, name), coalesce($3, purpose), coalesce($4, instructions))
			is distinct from (name, purpose, instructions) then now() else edited_at end,
		name=coalesce($2, name), purpose=coalesce($3, purpose), instructions=coalesce($4, instructions),
		model=coalesce($5, model), planner_picks_model=coalesce($6, planner_picks_model),
		skills=coalesce($7::text[], skills), tools=coalesce($8::text[], tools),
		provider=case when provider='fake' then provider else coalesce($9, provider) end
		where slug=$1`, slug, p.Name, p.Purpose, p.Instructions, p.Model, p.PlannerPicksModel, p.Skills, p.Tools, p.Engine)
	return err
}

// ResetAgent gives a built-in agent its original text back.
func (q Q) ResetAgent(ctx context.Context, a Agent) error {
	_, err := q.q.Exec(ctx, `update agent_definitions set name=$2, purpose=$3, instructions=$4, edited_at=null
		where slug=$1 and created_by='system'`, a.Slug, a.Name, a.Purpose, a.Instructions)
	return err
}

func (q Q) ApproveAgent(ctx context.Context, slug string) error {
	_, err := q.q.Exec(ctx, `update agent_definitions set approved_at=now() where slug=$1 and approved_at is null`, slug)
	return err
}

func (q Q) SetAgentStage(ctx context.Context, slug, stage string, reason *string) error {
	_, err := q.q.Exec(ctx, `update agent_definitions set stage=$2,
		retired_at = case when $2='retired' then now() else null end,
		retire_reason = case when $2='retired' then $3 else null end,
		approved_at = case when $2 in ('production','testing') then coalesce(approved_at, now()) else approved_at end,
		last_reviewed_at = case when stage='review' and $2='production' then now() else last_reviewed_at end
		where slug=$1`, slug, stage, reason)
	return err
}

func (q Q) AdoptUnownedAgents(ctx context.Context, userID string) error {
	_, err := q.q.Exec(ctx, `update agent_definitions set owner_user_id=$1 where owner_user_id is null`, userID)
	return err
}

// --- tickets ---

type Story struct {
	Title           string   `json:"title"`
	Narrative       string   `json:"narrative"`
	AcceptanceTests []string `json:"acceptance_tests"`
}

type NeededAgent struct {
	Skill  string `json:"skill"`
	Reason string `json:"reason"`
}

// AcceptanceCheck is what the automatic check found for one acceptance test.
// Result is pass, fail or cannot_check.
type AcceptanceCheck struct {
	Test     string `json:"test"`
	Result   string `json:"result"`
	Evidence string `json:"evidence"`
}

// Overlap is where a plan touches the same ground as another ticket of the project.
type Overlap struct {
	Ticket int    `json:"ticket"`
	Note   string `json:"note"`
}

type Ticket struct {
	ID, ProjectID, Title, Request, Status                  string
	Number, Attempt                                        int
	Story                                                  *Story
	PlanSummary, Feedback, FailedFrom, PausedReason, Error *string
	NeedsPlan                                              bool
	NeededAgents                                           []NeededAgent
	Overlaps                                               []Overlap
	CostUSD                                                float64
	Progress                                               TaskProgress
	CreatedAt, UpdatedAt                                   time.Time
	// Set for tickets a schedule created, or that name who should do the work.
	// Tickets from schedules are history: schedules now run without tickets.
	ScheduleID, ScheduleName      *string
	PreferredAgent, NewAgentBrief string
	MaxCostUSD                    *float64
	// What the automatic check found, one entry per acceptance test. Nil
	// when no check of the current work has finished.
	AcceptanceChecks []AcceptanceCheck
}

// TaskProgress counts a ticket's tasks: all of them, and those done, being
// worked on by an agent, and failed.
type TaskProgress struct{ Total, Done, Active, Failed int }

const ticketCols = `t.id, t.project_id, t.number, t.title, t.request, t.status, t.story, t.plan_summary, t.feedback, t.needs_plan,
	t.needed_agents, t.overlap_notes, t.attempt, t.failed_from, t.paused_reason, t.error,
	coalesce((select sum(cost_usd) from agent_runs r where r.ticket_id=t.id),0)::float8,
	(select count(*) from tasks k where k.ticket_id=t.id)::int,
	(select count(*) from tasks k where k.ticket_id=t.id and k.status='done')::int,
	(select count(*) from tasks k where k.ticket_id=t.id and k.status in ('implementing','reviewing','security_review','integrating'))::int,
	(select count(*) from tasks k where k.ticket_id=t.id and k.status='failed')::int,
	t.created_at, t.updated_at,
	t.schedule_id, (select sc.name from schedules sc where sc.id=t.schedule_id), t.preferred_agent, t.new_agent_brief, t.max_cost_usd::float8, t.acceptance_checks`

func scanTicket(r pgx.Row) (Ticket, error) {
	var t Ticket
	var story, needed, overlaps, checks []byte
	err := r.Scan(&t.ID, &t.ProjectID, &t.Number, &t.Title, &t.Request, &t.Status, &story, &t.PlanSummary, &t.Feedback, &t.NeedsPlan,
		&needed, &overlaps, &t.Attempt, &t.FailedFrom, &t.PausedReason, &t.Error, &t.CostUSD,
		&t.Progress.Total, &t.Progress.Done, &t.Progress.Active, &t.Progress.Failed, &t.CreatedAt, &t.UpdatedAt,
		&t.ScheduleID, &t.ScheduleName, &t.PreferredAgent, &t.NewAgentBrief, &t.MaxCostUSD, &checks)
	if err != nil {
		return t, notFound(err)
	}
	if len(checks) > 0 {
		_ = json.Unmarshal(checks, &t.AcceptanceChecks)
	}
	if story != nil {
		t.Story = &Story{}
		if err := json.Unmarshal(story, t.Story); err != nil {
			return t, err
		}
	}
	if needed != nil {
		if err := json.Unmarshal(needed, &t.NeededAgents); err != nil {
			return t, err
		}
	}
	if overlaps != nil {
		if err := json.Unmarshal(overlaps, &t.Overlaps); err != nil {
			return t, err
		}
	}
	return t, nil
}

func (q Q) tickets(ctx context.Context, where string, args ...any) ([]Ticket, error) {
	rows, err := q.q.Query(ctx, `select `+ticketCols+` from tickets t `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Ticket, error) { return scanTicket(r) })
}

func (q Q) ProjectTickets(ctx context.Context, projectID string) ([]Ticket, error) {
	return q.tickets(ctx, `where t.project_id=$1 order by t.number desc`, projectID)
}

// ActiveTickets are the tickets the engine has work to do on.
func (q Q) ActiveTickets(ctx context.Context) ([]Ticket, error) {
	// A ticket waiting for acceptance whose tests no agent has checked yet
	// (it got there before the check existed) still has that run to come.
	return q.tickets(ctx, `where t.status in ('intake','planning','in_progress')
		or (t.status='acceptance' and t.acceptance_checks is null) order by t.created_at`)
}

func (q Q) Ticket(ctx context.Context, id string) (Ticket, error) {
	return scanTicket(q.q.QueryRow(ctx, `select `+ticketCols+` from tickets t where t.id=$1`, id))
}

// LockTicket loads a ticket and holds a row lock until the transaction ends.
func (q Q) LockTicket(ctx context.Context, id string) (Ticket, error) {
	if _, err := q.q.Exec(ctx, `select 1 from tickets where id=$1 for update`, id); err != nil {
		return Ticket{}, err
	}
	return q.Ticket(ctx, id)
}

func (q Q) CreateTicket(ctx context.Context, projectID, request string) (Ticket, error) {
	return q.CreateTicketWith(ctx, NewTicket{ProjectID: projectID, Request: request})
}

// NewTicket is a ticket to create, with who should do it.
type NewTicket struct {
	ProjectID, Request, Title     string
	PreferredAgent, NewAgentBrief string
}

func (q Q) CreateTicketWith(ctx context.Context, n NewTicket) (Ticket, error) {
	var id string
	err := q.q.QueryRow(ctx, `insert into tickets(project_id, number, request, title, preferred_agent, new_agent_brief)
		values($1, (select coalesce(max(number),0)+1 from tickets where project_id=$1), $2, $3, $4, $5) returning id`,
		n.ProjectID, n.Request, n.Title, n.PreferredAgent, n.NewAgentBrief).Scan(&id)
	if err != nil {
		return Ticket{}, err
	}
	return q.Ticket(ctx, id)
}

// SetAcceptanceChecks stores what the automatic check found. An empty list
// records a check that gave no usable result; nil means no check was made.
func (q Q) SetAcceptanceChecks(ctx context.Context, id string, checks []AcceptanceCheck) error {
	var raw []byte
	if checks != nil {
		raw, _ = json.Marshal(checks)
	}
	_, err := q.q.Exec(ctx, `update tickets set acceptance_checks=$2::jsonb where id=$1`, id, raw)
	return err
}

// TicketPatch lists the columns an update may change. Nil fields are left alone.
type TicketPatch struct {
	Status, Title, PlanSummary *string
	Story                      *Story
	NeedsPlan                  *bool
	Attempt                    *int
	// The Set* flags allow writing NULL.
	Feedback, FailedFrom, PausedReason, Error             *string
	SetFeedback, SetFailedFrom, SetPausedReason, SetError bool
	NeededAgents                                          []NeededAgent
	SetNeededAgents                                       bool
	Overlaps                                              []Overlap
	SetOverlaps                                           bool
}

func (q Q) UpdateTicket(ctx context.Context, id string, p TicketPatch) error {
	var story, needed, overlaps []byte
	if p.SetOverlaps && len(p.Overlaps) > 0 {
		overlaps, _ = json.Marshal(p.Overlaps)
	}
	if p.Story != nil {
		story, _ = json.Marshal(p.Story)
	}
	if p.SetNeededAgents && len(p.NeededAgents) > 0 {
		needed, _ = json.Marshal(p.NeededAgents)
	}
	_, err := q.q.Exec(ctx, `update tickets set
		status=coalesce($2,status), title=coalesce($3,title), plan_summary=coalesce($4,plan_summary), story=coalesce($5,story),
		needs_plan=coalesce($6,needs_plan), attempt=coalesce($7,attempt),
		feedback=case when $8 then $9 else feedback end,
		failed_from=case when $10 then $11 else failed_from end,
		paused_reason=case when $12 then $13 else paused_reason end,
		error=case when $14 then $15 else error end,
		needed_agents=case when $16 then $17::jsonb else needed_agents end,
		overlap_notes=case when $18 then $19::jsonb else overlap_notes end,
		updated_at=now() where id=$1`,
		id, p.Status, p.Title, p.PlanSummary, story, p.NeedsPlan, p.Attempt,
		p.SetFeedback, p.Feedback, p.SetFailedFrom, p.FailedFrom, p.SetPausedReason, p.PausedReason, p.SetError, p.Error,
		p.SetNeededAgents, needed, p.SetOverlaps, overlaps)
	return err
}

// --- tasks ---

type Task struct {
	ID, TicketID, Key, Title, Description, Skill, AgentSlug, ModelTier, Acceptance, Status, Branch, HeadSHA string
	DependsOn, WaitsFor                                                                                     []string
	Attempt, ReviewRounds                                                                                   int
	Feedback, ResultSummary                                                                                 *string
	CostUSD                                                                                                 float64
	CreatedAt                                                                                               time.Time
}

const taskCols = `k.id, k.ticket_id, k.key, k.title, k.description, k.skill, k.agent_slug, k.model_tier, k.acceptance, k.status,
	k.branch, k.head_sha, k.depends_on, k.waits_for, k.attempt, k.review_rounds, k.feedback, k.result_summary,
	coalesce((select sum(cost_usd) from agent_runs r where r.task_id=k.id),0)::float8, k.created_at`

func scanTask(r pgx.Row) (Task, error) {
	var k Task
	err := r.Scan(&k.ID, &k.TicketID, &k.Key, &k.Title, &k.Description, &k.Skill, &k.AgentSlug, &k.ModelTier, &k.Acceptance, &k.Status,
		&k.Branch, &k.HeadSHA, &k.DependsOn, &k.WaitsFor, &k.Attempt, &k.ReviewRounds, &k.Feedback, &k.ResultSummary, &k.CostUSD, &k.CreatedAt)
	return k, notFound(err)
}

func (q Q) Tasks(ctx context.Context, ticketID string) ([]Task, error) {
	rows, err := q.q.Query(ctx, `select `+taskCols+` from tasks k where k.ticket_id=$1 order by k.created_at, length(k.key), k.key`, ticketID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Task, error) { return scanTask(r) })
}

func (q Q) Task(ctx context.Context, id string) (Task, error) {
	return scanTask(q.q.QueryRow(ctx, `select `+taskCols+` from tasks k where k.id=$1`, id))
}

func (q Q) CreateTask(ctx context.Context, k Task) error {
	_, err := q.q.Exec(ctx, `insert into tasks(ticket_id,key,title,description,skill,agent_slug,model_tier,acceptance,depends_on,waits_for)
		values($1,$2,$3,$4,$5,$6,$7,$8,coalesce($9::text[],'{}'),coalesce($10::text[],'{}'))`,
		k.TicketID, k.Key, k.Title, k.Description, k.Skill, k.AgentSlug, k.ModelTier, k.Acceptance, k.DependsOn, k.WaitsFor)
	return err
}

// DeleteUnstartedTasks removes the tasks of a rejected plan; finished work stays.
func (q Q) DeleteUnstartedTasks(ctx context.Context, ticketID string) error {
	_, err := q.q.Exec(ctx, `delete from tasks where ticket_id=$1 and status in ('pending','ready')`, ticketID)
	return err
}

type TaskPatch struct {
	Status, AgentSlug, Branch, HeadSHA, ResultSummary *string
	Attempt, ReviewRounds                             *int
	Feedback                                          *string
	SetFeedback                                       bool
}

func (q Q) UpdateTask(ctx context.Context, id string, p TaskPatch) error {
	_, err := q.q.Exec(ctx, `update tasks set status=coalesce($2,status), agent_slug=coalesce($3,agent_slug), branch=coalesce($4,branch),
		head_sha=coalesce($5,head_sha), result_summary=coalesce($6,result_summary), attempt=coalesce($7,attempt),
		review_rounds=coalesce($8,review_rounds), feedback=case when $9 then $10 else feedback end, updated_at=now() where id=$1`,
		id, p.Status, p.AgentSlug, p.Branch, p.HeadSHA, p.ResultSummary, p.Attempt, p.ReviewRounds, p.SetFeedback, p.Feedback)
	return err
}

// ClaimTask moves a task from one status to another atomically. It reports
// whether this caller won the claim.
func (q Q) ClaimTask(ctx context.Context, id, from, to string) (bool, error) {
	tag, err := q.q.Exec(ctx, `update tasks set status=$3, updated_at=now() where id=$1 and status=$2`, id, from, to)
	return tag.RowsAffected() == 1, err
}

// PromoteReadyTasks marks pending tasks as ready once their dependencies are
// done: every depends_on task of the same ticket, and every waits_for task of
// another ticket. A waited-for task that was cancelled or no longer exists
// (its plan was redone) stops blocking, so nothing waits forever on it.
func (q Q) PromoteReadyTasks(ctx context.Context, ticketID string) (int64, error) {
	tag, err := q.q.Exec(ctx, `update tasks k set status='ready', updated_at=now()
		where k.ticket_id=$1 and k.status='pending' and not exists (
			select 1 from unnest(k.depends_on) dep
			where not exists (select 1 from tasks d where d.ticket_id=k.ticket_id and d.key=dep and d.status='done'))
		and not exists (
			select 1 from unnest(k.waits_for) w
			join tickets me on me.id=k.ticket_id
			join tickets ot on ot.project_id=me.project_id and split_part(w,'/',1) = '#'||ot.number
			join tasks d on d.ticket_id=ot.id and d.key=split_part(w,'/',2)
			where ot.status<>'cancelled' and d.status not in ('done','cancelled'))`, ticketID)
	return tag.RowsAffected(), err
}

// ProjectTask is a task with the ticket it belongs to, for looking across tickets.
type ProjectTask struct {
	Task
	TicketNumber int
	TicketStatus string
}

// Ref is how other tickets name this task: "#3/T2".
func (k ProjectTask) Ref() string { return fmt.Sprintf("#%d/%s", k.TicketNumber, k.Key) }

// ProjectTasks lists every task of a project's tickets.
func (q Q) ProjectTasks(ctx context.Context, projectID string) ([]ProjectTask, error) {
	rows, err := q.q.Query(ctx, `select `+taskCols+`, t.number, t.status from tasks k join tickets t on t.id=k.ticket_id
		where t.project_id=$1 order by t.number, k.created_at, length(k.key), k.key`, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ProjectTask, error) {
		var k ProjectTask
		err := r.Scan(&k.ID, &k.TicketID, &k.Key, &k.Title, &k.Description, &k.Skill, &k.AgentSlug, &k.ModelTier, &k.Acceptance, &k.Status,
			&k.Branch, &k.HeadSHA, &k.DependsOn, &k.WaitsFor, &k.Attempt, &k.ReviewRounds, &k.Feedback, &k.ResultSummary, &k.CostUSD, &k.CreatedAt,
			&k.TicketNumber, &k.TicketStatus)
		return k, err
	})
}

func (q Q) AssignAgentBySkill(ctx context.Context, ticketID, skill, slug string) error {
	_, err := q.q.Exec(ctx, `update tasks set agent_slug=$3 where ticket_id=$1 and skill=$2 and agent_slug=''`, ticketID, skill, slug)
	return err
}

func (q Q) CancelOpenTasks(ctx context.Context, ticketID string) error {
	_, err := q.q.Exec(ctx, `update tasks set status='cancelled', updated_at=now() where ticket_id=$1 and status not in ('done','failed','cancelled')`, ticketID)
	return err
}

// --- decisions, artifacts ---

type Decision struct {
	ID, TicketID, AgentSlug, Title, Decision, Rationale string
	TaskKey, Alternatives                               *string
	CreatedAt                                           time.Time
}

func (q Q) AddDecision(ctx context.Context, ticketID string, taskID *string, runID, agent, title, decision, rationale, alternatives string) error {
	var alt *string
	if alternatives != "" {
		alt = &alternatives
	}
	_, err := q.q.Exec(ctx, `insert into decisions(ticket_id,task_id,run_id,agent_slug,title,decision,rationale,alternatives)
		values($1,$2,$3,$4,$5,$6,$7,$8)`, ticketID, taskID, runID, agent, title, decision, rationale, alt)
	return err
}

func (q Q) Decisions(ctx context.Context, ticketID string) ([]Decision, error) {
	rows, err := q.q.Query(ctx, `select d.id, d.ticket_id, d.agent_slug, d.title, d.decision, d.rationale, k.key, d.alternatives, d.created_at
		from decisions d left join tasks k on k.id=d.task_id where d.ticket_id=$1 order by d.created_at`, ticketID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Decision, error) {
		var d Decision
		return d, r.Scan(&d.ID, &d.TicketID, &d.AgentSlug, &d.Title, &d.Decision, &d.Rationale, &d.TaskKey, &d.Alternatives, &d.CreatedAt)
	})
}

// Artifact is a working document of a ticket, or a file a ticket or a
// schedule run produced. A file's TicketID is nil when a schedule run made it.
type Artifact struct {
	ID, Kind, Name, Content  string
	TicketID                 *string
	TaskKey                  *string
	ScheduleID, ScheduleName *string // for a file a schedule run made
	CreatedAt                time.Time
}

func (q Q) AddArtifact(ctx context.Context, ticketID string, taskID, runID *string, kind, name, content string) error {
	_, err := q.q.Exec(ctx, `insert into artifacts(project_id,ticket_id,task_id,run_id,kind,name,content)
		values((select project_id from tickets where id=$1),$1,$2,$3,$4,$5,$6)`,
		ticketID, taskID, runID, kind, name, content)
	return err
}

// SetFileArtifact stores the current content of a file the ticket's work
// produced, replacing any earlier copy of the same path.
func (q Q) SetFileArtifact(ctx context.Context, ticketID string, taskID *string, path, content string) error {
	if _, err := q.q.Exec(ctx, `delete from artifacts where ticket_id=$1 and kind='file' and name=$2`, ticketID, path); err != nil {
		return err
	}
	return q.AddArtifact(ctx, ticketID, taskID, nil, "file", path, content)
}

// SetScheduleFile stores the current content of a file a schedule run
// produced. The schedule keeps one copy of each path: its latest.
func (q Q) SetScheduleFile(ctx context.Context, projectID, scheduleRunID, path, content string) error {
	if _, err := q.q.Exec(ctx, `delete from artifacts a using schedule_runs r, schedule_runs mine
		where a.schedule_run_id=r.id and mine.id=$1 and r.schedule_id=mine.schedule_id and a.kind='file' and a.name=$2`, scheduleRunID, path); err != nil {
		return err
	}
	_, err := q.q.Exec(ctx, `insert into artifacts(project_id,schedule_run_id,kind,name,content) values($1,$2,'file',$3,$4)`,
		projectID, scheduleRunID, path, content)
	return err
}

// ArtifactFile says which project a file artifact belongs to and its path there.
func (q Q) ArtifactFile(ctx context.Context, id string) (projectID, name string, err error) {
	err = q.q.QueryRow(ctx, `select a.project_id, a.name from artifacts a where a.id=$1 and a.kind='file'`, id).Scan(&projectID, &name)
	return projectID, name, notFound(err)
}

// DoneTasksWithoutFiles lists merged tasks of tickets that have no file
// artifacts yet: work finished before deliverables were recorded.
func (q Q) DoneTasksWithoutFiles(ctx context.Context) ([]Task, error) {
	rows, err := q.q.Query(ctx, `select `+taskCols+` from tasks k where k.status='done' and k.head_sha<>''
		and not exists (select 1 from artifacts a where a.ticket_id=k.ticket_id and a.kind='file') order by k.updated_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Task, error) { return scanTask(r) })
}

const artifactCols = `a.id, a.ticket_id, a.kind, a.name, a.content, k.key, sr.schedule_id, sc.name, a.created_at`

const artifactFrom = ` from artifacts a left join tasks k on k.id=a.task_id
	left join schedule_runs sr on sr.id=a.schedule_run_id left join schedules sc on sc.id=sr.schedule_id `

func scanArtifacts(rows pgx.Rows, err error) ([]Artifact, error) {
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Artifact, error) {
		var a Artifact
		return a, r.Scan(&a.ID, &a.TicketID, &a.Kind, &a.Name, &a.Content, &a.TaskKey, &a.ScheduleID, &a.ScheduleName, &a.CreatedAt)
	})
}

// ProjectFiles lists the files produced across a project's tickets and
// schedule runs, the newest copy of each path.
func (q Q) ProjectFiles(ctx context.Context, projectID string) ([]Artifact, error) {
	return scanArtifacts(q.q.Query(ctx, `select distinct on (a.name) `+artifactCols+artifactFrom+`
		where a.project_id=$1 and a.kind='file' order by a.name, a.created_at desc`, projectID))
}

// ScheduleRunFiles lists the files one schedule run changed.
func (q Q) ScheduleRunFiles(ctx context.Context, scheduleRunID string) ([]Artifact, error) {
	return scanArtifacts(q.q.Query(ctx, `select `+artifactCols+artifactFrom+`where a.schedule_run_id=$1 and a.kind='file' order by a.name`, scheduleRunID))
}

func (q Q) Artifacts(ctx context.Context, ticketID string) ([]Artifact, error) {
	return scanArtifacts(q.q.Query(ctx, `select `+artifactCols+artifactFrom+`where a.ticket_id=$1 order by a.created_at`, ticketID))
}
