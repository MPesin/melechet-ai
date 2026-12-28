package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Schedule starts something at set times. Kind is reminder (a notification),
// briefing (one agent writes an update) or work (an agent changes the
// project's files, the reviewer checks it and it is merged, unattended).
type Schedule struct {
	ID, ProjectID, ProjectName, Name, Kind, Instruction string
	AgentSlug                                           string
	AllProjects, WebSearch                              bool
	Days, Times                                         []string
	OnceDate                                            *string // YYYY-MM-DD
	Timezone, State                                     string
	PauseReason                                         *string
	NextFireAt, LastFiredAt                             *time.Time
	MaxRunUSD                                           float64 // work: a run that reaches this stops
	MonthlyUSD                                          *float64
	AllowedHosts                                        []string // work: sites its runs may reach; each allows its subdomains
	ConsecutiveFailures                                 int
	CreatedBy                                           string
	CreatedAt                                           time.Time
	// Derived.
	Runs       int
	SpentMonth float64
}

// The month for spend is the calendar month in the timezone of the
// project's owner (tz.name, from scheduleFrom).
const scheduleCols = `s.id, s.project_id, p.name, s.name, s.kind, s.instruction, s.agent_slug, s.all_projects, s.web_search,
	s.days, s.times, to_char(s.once_date, 'YYYY-MM-DD'), s.timezone, s.state, s.pause_reason, s.next_fire_at, s.last_fired_at,
	s.max_ticket_usd::float8, s.monthly_usd::float8, s.allowed_hosts, s.consecutive_failures, s.created_by, s.created_at,
	(select count(*) from schedule_runs r where r.schedule_id=s.id and r.status not in ('skipped','missed'))::int,
	(coalesce((select sum(ar.cost_usd) from agent_runs ar left join tickets t on t.id=ar.ticket_id left join schedule_runs sr on sr.id=ar.schedule_run_id
		where (t.schedule_id=s.id or sr.schedule_id=s.id) and (ar.created_at at time zone tz.name) >= date_trunc('month', now() at time zone tz.name)),0)
	 + coalesce((select sum(c.cost_usd) from chat_calls c
		where c.schedule_id=s.id and (c.created_at at time zone tz.name) >= date_trunc('month', now() at time zone tz.name)),0))::float8`

const scheduleFrom = ` from schedules s join projects p on p.id=s.project_id join users ou on ou.id=p.owner_user_id
	cross join lateral (select coalesce(nullif(ou.timezone,''),'UTC') as name) tz `

func scanSchedule(r pgx.Row) (Schedule, error) {
	var s Schedule
	err := r.Scan(&s.ID, &s.ProjectID, &s.ProjectName, &s.Name, &s.Kind, &s.Instruction, &s.AgentSlug, &s.AllProjects, &s.WebSearch,
		&s.Days, &s.Times, &s.OnceDate, &s.Timezone, &s.State, &s.PauseReason, &s.NextFireAt, &s.LastFiredAt,
		&s.MaxRunUSD, &s.MonthlyUSD, &s.AllowedHosts, &s.ConsecutiveFailures, &s.CreatedBy, &s.CreatedAt,
		&s.Runs, &s.SpentMonth)
	return s, notFound(err)
}

func (q Q) schedules(ctx context.Context, where string, args ...any) ([]Schedule, error) {
	rows, err := q.q.Query(ctx, `select `+scheduleCols+scheduleFrom+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Schedule, error) { return scanSchedule(r) })
}

// SchedulesFor are the schedules of every project a person is a member of.
func (q Q) SchedulesFor(ctx context.Context, userID string) ([]Schedule, error) {
	return q.schedules(ctx, `where exists (select 1 from project_members m where m.project_id=s.project_id and m.user_id=$1)
		order by (s.state='ended'), s.next_fire_at nulls last, s.created_at`, userID)
}

func (q Q) ProjectSchedules(ctx context.Context, projectID string) ([]Schedule, error) {
	return q.schedules(ctx, `where s.project_id=$1 order by (s.state='ended'), s.next_fire_at nulls last, s.created_at`, projectID)
}

// DueSchedules are the active schedules whose next start has come.
func (q Q) DueSchedules(ctx context.Context, now time.Time) ([]Schedule, error) {
	return q.schedules(ctx, `where s.state='active' and s.next_fire_at <= $1 order by s.next_fire_at`, now)
}

func (q Q) Schedule(ctx context.Context, id string) (Schedule, error) {
	return scanSchedule(q.q.QueryRow(ctx, `select `+scheduleCols+scheduleFrom+`where s.id=$1`, id))
}

func (q Q) CreateSchedule(ctx context.Context, s Schedule) (Schedule, error) {
	var id string
	err := q.q.QueryRow(ctx, `insert into schedules(project_id,name,kind,instruction,agent_slug,all_projects,web_search,
		days,times,once_date,timezone,next_fire_at,max_ticket_usd,monthly_usd,created_by,allowed_hosts)
		values($1,$2,$3,$4,$5,$6,$7,coalesce($8::text[],'{}'),$9,$10::date,$11,$12,$13,$14,$15,coalesce($16::text[],'{}')) returning id`,
		s.ProjectID, s.Name, s.Kind, s.Instruction, s.AgentSlug, s.AllProjects, s.WebSearch,
		s.Days, s.Times, s.OnceDate, s.Timezone, s.NextFireAt, s.MaxRunUSD, s.MonthlyUSD, s.CreatedBy, s.AllowedHosts).Scan(&id)
	if err != nil {
		return Schedule{}, err
	}
	return q.Schedule(ctx, id)
}

// SaveSchedule writes every changeable column of a schedule.
func (q Q) SaveSchedule(ctx context.Context, s Schedule) error {
	_, err := q.q.Exec(ctx, `update schedules set name=$2, instruction=$3, agent_slug=$4, all_projects=$5, web_search=$6,
		days=coalesce($7::text[],'{}'), times=$8, once_date=$9::date, timezone=$10, state=$11, pause_reason=$12, next_fire_at=$13, last_fired_at=$14,
		max_ticket_usd=$15, monthly_usd=$16, consecutive_failures=$17, allowed_hosts=coalesce($18::text[],'{}'), updated_at=now() where id=$1`,
		s.ID, s.Name, s.Instruction, s.AgentSlug, s.AllProjects, s.WebSearch,
		s.Days, s.Times, s.OnceDate, s.Timezone, s.State, s.PauseReason, s.NextFireAt, s.LastFiredAt,
		s.MaxRunUSD, s.MonthlyUSD, s.ConsecutiveFailures, s.AllowedHosts)
	return err
}

func (q Q) DeleteSchedule(ctx context.Context, id string) error {
	_, err := q.q.Exec(ctx, `delete from schedules where id=$1`, id)
	return err
}

// ScheduleRun is one start of a schedule, or one start that did not happen.
// A work run is done here, without a ticket: Step says where it stands.
// Runs of older, ticket-based work schedules keep their TicketID.
type ScheduleRun struct {
	ID, ScheduleID, Origin, Status, Detail string
	ScheduledFor, CreatedAt                time.Time
	TicketID                               *string
	CostUSD                                float64
	// Work runs.
	Step                      string // work, review, merge; "" once it has ended
	Attempt, ReviewRounds     int
	Branch, BaseSHA, HeadSHA  string
	Feedback                  *string
	Handoff, Review, Security string
	BlockedHosts              []string // sites its agents were refused
	// Derived from the ticket, when there is one.
	TicketNumber *int
	TicketTitle  *string
	TicketStatus *string
	TicketError  *string
	Agents       []string
}

const runCols2 = `r.id, r.schedule_id, r.origin, r.status, r.detail, r.scheduled_for, r.created_at, r.ticket_id,
	(r.cost_usd + coalesce((select sum(ar.cost_usd) from agent_runs ar where ar.ticket_id=r.ticket_id or ar.schedule_run_id=r.id),0))::float8,
	r.step, r.attempt, r.review_rounds, r.branch, r.base_sha, r.head_sha, r.feedback, r.handoff, r.review, r.security, r.blocked_hosts,
	t.number, t.title, t.status, t.error,
	coalesce((select array_agg(distinct ar.agent_slug) from agent_runs ar where ar.ticket_id=r.ticket_id or ar.schedule_run_id=r.id),
		case when sc.kind='briefing' and r.status in ('started','sent','failed') then array[sc.agent_slug] else '{}'::text[] end)`

func scanScheduleRun(r pgx.Row) (ScheduleRun, error) {
	var x ScheduleRun
	err := r.Scan(&x.ID, &x.ScheduleID, &x.Origin, &x.Status, &x.Detail, &x.ScheduledFor, &x.CreatedAt, &x.TicketID,
		&x.CostUSD, &x.Step, &x.Attempt, &x.ReviewRounds, &x.Branch, &x.BaseSHA, &x.HeadSHA, &x.Feedback, &x.Handoff, &x.Review, &x.Security, &x.BlockedHosts,
		&x.TicketNumber, &x.TicketTitle, &x.TicketStatus, &x.TicketError, &x.Agents)
	return x, notFound(err)
}

func (q Q) scheduleRuns(ctx context.Context, where string, args ...any) ([]ScheduleRun, error) {
	rows, err := q.q.Query(ctx, `select `+runCols2+` from schedule_runs r join schedules sc on sc.id=r.schedule_id left join tickets t on t.id=r.ticket_id `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ScheduleRun, error) { return scanScheduleRun(r) })
}

// ScheduleRuns is a schedule's history, newest first.
func (q Q) ScheduleRuns(ctx context.Context, scheduleID string, limit int) ([]ScheduleRun, error) {
	return q.scheduleRuns(ctx, `where r.schedule_id=$1 order by r.scheduled_for desc limit $2`, scheduleID, limit)
}

// OpenScheduleRuns are the runs whose outcome follows from a ticket or a
// briefing and is not known yet. Work runs in progress are WorkingScheduleRuns.
func (q Q) OpenScheduleRuns(ctx context.Context) ([]ScheduleRun, error) {
	// A failed run is looked at again for a week: its ticket may be retried.
	return q.scheduleRuns(ctx, `where (r.step='' and r.status in ('started','waiting'))
		or (r.status='failed' and t.status is not null and t.status<>'failed' and r.created_at > now() - interval '7 days')
		order by r.created_at`)
}

// WorkingScheduleRuns are the work runs still being done, oldest first.
func (q Q) WorkingScheduleRuns(ctx context.Context) ([]ScheduleRun, error) {
	return q.scheduleRuns(ctx, `where r.step<>'' and r.status='started' order by r.created_at`)
}

// ScheduleWorking is the schedule's work run still being done, if any.
func (q Q) ScheduleWorking(ctx context.Context, scheduleID string) (ScheduleRun, error) {
	rows, err := q.scheduleRuns(ctx, `where r.schedule_id=$1 and r.step<>'' and r.status='started' order by r.created_at limit 1`, scheduleID)
	if err != nil || len(rows) == 0 {
		return ScheduleRun{}, notFound(pgx.ErrNoRows)
	}
	return rows[0], nil
}

func (q Q) ScheduleRun(ctx context.Context, id string) (ScheduleRun, error) {
	rows, err := q.scheduleRuns(ctx, `where r.id=$1`, id)
	if err != nil || len(rows) == 0 {
		return ScheduleRun{}, notFound(pgx.ErrNoRows)
	}
	return rows[0], nil
}

// AddScheduleRun records a start. It reports false when that start time is
// already recorded: the unique key is what makes a start happen only once.
func (q Q) AddScheduleRun(ctx context.Context, scheduleID string, at time.Time, origin, status, detail string) (string, bool, error) {
	return q.addScheduleRun(ctx, scheduleID, at, origin, status, detail, "")
}

// AddWorkRun records the start of a work run at its first step.
func (q Q) AddWorkRun(ctx context.Context, scheduleID string, at time.Time, origin, detail string) (string, bool, error) {
	return q.addScheduleRun(ctx, scheduleID, at, origin, "started", detail, "work")
}

func (q Q) addScheduleRun(ctx context.Context, scheduleID string, at time.Time, origin, status, detail, step string) (string, bool, error) {
	var id string
	err := q.q.QueryRow(ctx, `insert into schedule_runs(schedule_id,scheduled_for,origin,status,detail,step) values($1,$2,$3,$4,$5,$6)
		on conflict (schedule_id, scheduled_for) do nothing returning id`, scheduleID, at, origin, status, detail, step).Scan(&id)
	if err == pgx.ErrNoRows {
		return "", false, nil
	}
	return id, err == nil, err
}

func (q Q) UpdateScheduleRun(ctx context.Context, id, status, detail string, ticketID *string, addCost float64) error {
	_, err := q.q.Exec(ctx, `update schedule_runs set status=$2, detail=$3, ticket_id=coalesce($4, ticket_id), cost_usd=cost_usd+$5 where id=$1`,
		id, status, detail, ticketID, addCost)
	return err
}

// SaveWorkRun writes where a work run stands. Ending it clears the step.
func (q Q) SaveWorkRun(ctx context.Context, r ScheduleRun) error {
	_, err := q.q.Exec(ctx, `update schedule_runs set status=$2, detail=$3, step=$4, attempt=$5, review_rounds=$6, branch=$7,
		base_sha=$8, head_sha=$9, feedback=$10, handoff=$11, review=$12, security=$13 where id=$1`,
		r.ID, r.Status, r.Detail, r.Step, r.Attempt, r.ReviewRounds, r.Branch, r.BaseSHA, r.HeadSHA, r.Feedback, r.Handoff, r.Review, r.Security)
	return err
}

// AddScheduleRunCost books the cost of a model call made for a run outside
// any agent run (the security check before merge) on the run itself.
func (q Q) AddScheduleRunCost(ctx context.Context, id string, cost float64) error {
	_, err := q.q.Exec(ctx, `update schedule_runs set cost_usd=cost_usd+$2 where id=$1`, id, cost)
	return err
}

// AddBlockedHost remembers a site a run's agents tried to reach and were
// refused, so the customer can allow it on the schedule.
func (q Q) AddBlockedHost(ctx context.Context, id, host string) (added bool, err error) {
	tag, err := q.q.Exec(ctx, `update schedule_runs set blocked_hosts=blocked_hosts||$2::text
		where id=$1 and not $2=any(blocked_hosts) and cardinality(blocked_hosts) < 50`, id, host)
	return tag.RowsAffected() > 0, err
}
