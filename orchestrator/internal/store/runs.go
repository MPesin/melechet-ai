package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// --- agent runs ---

// Run is one agent run. It belongs to a ticket, or to one start of a work
// schedule (ScheduleRunID set, TicketID empty).
type Run struct {
	ID, ProjectID, TicketID, AgentSlug, Purpose, Provider, Model, Status, Workdir string
	TaskID, TaskKey, ContainerID, Result, Error                                   *string
	ScheduleRunID                                                                 *string
	Output                                                                        json.RawMessage
	InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens                  int64
	CostUSD                                                                       float64
	BudgetUSD                                                                     *float64 // the most it may cost; nil in runs from before this was kept
	Turns, MessagesSent                                                           int
	HeartbeatAt, StartedAt, FinishedAt                                            *time.Time
	CreatedAt                                                                     time.Time
}

// Live reports whether the run has not finished.
func (r Run) Live() bool { return r.Status == "queued" || r.Status == "running" }

const runCols = `r.id, r.project_id, coalesce(r.ticket_id::text,''), r.schedule_run_id, r.agent_slug, r.purpose, r.provider, r.model, r.status, r.workdir,
	r.task_id, k.key, r.container_id, r.result, r.error, r.output, r.input_tokens, r.output_tokens, r.cache_read_tokens,
	r.cache_write_tokens, r.cost_usd::float8, r.budget_usd::float8, r.turns, r.messages_sent, r.heartbeat_at, r.started_at, r.finished_at, r.created_at`

const runFrom = ` from agent_runs r left join tasks k on k.id=r.task_id `

func scanRun(row pgx.Row) (Run, error) {
	var r Run
	var out []byte
	err := row.Scan(&r.ID, &r.ProjectID, &r.TicketID, &r.ScheduleRunID, &r.AgentSlug, &r.Purpose, &r.Provider, &r.Model, &r.Status, &r.Workdir,
		&r.TaskID, &r.TaskKey, &r.ContainerID, &r.Result, &r.Error, &out, &r.InputTokens, &r.OutputTokens, &r.CacheReadTokens,
		&r.CacheWriteTokens, &r.CostUSD, &r.BudgetUSD, &r.Turns, &r.MessagesSent, &r.HeartbeatAt, &r.StartedAt, &r.FinishedAt, &r.CreatedAt)
	r.Output = out
	return r, notFound(err)
}

func (q Q) runs(ctx context.Context, where string, args ...any) ([]Run, error) {
	rows, err := q.q.Query(ctx, `select `+runCols+runFrom+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Run, error) { return scanRun(r) })
}

func (q Q) Run(ctx context.Context, id string) (Run, error) {
	return scanRun(q.q.QueryRow(ctx, `select `+runCols+runFrom+`where r.id=$1`, id))
}

func (q Q) RunByToken(ctx context.Context, tokenHash []byte) (Run, error) {
	return scanRun(q.q.QueryRow(ctx, `select `+runCols+runFrom+`where r.token_hash=$1`, tokenHash))
}

func (q Q) TicketRuns(ctx context.Context, ticketID string) ([]Run, error) {
	return q.runs(ctx, `where r.ticket_id=$1 order by r.created_at`, ticketID)
}

// ScheduleRunRuns are the agent runs of one start of a work schedule.
func (q Q) ScheduleRunRuns(ctx context.Context, scheduleRunID string) ([]Run, error) {
	return q.runs(ctx, `where r.schedule_run_id=$1 order by r.created_at`, scheduleRunID)
}

// HasLiveScheduleRun reports whether an agent is working on a schedule run.
func (q Q) HasLiveScheduleRun(ctx context.Context, scheduleRunID string) (bool, error) {
	var ok bool
	err := q.q.QueryRow(ctx, `select exists(select 1 from agent_runs where schedule_run_id=$1 and status in ('queued','running'))`, scheduleRunID).Scan(&ok)
	return ok, err
}

func (q Q) LiveRuns(ctx context.Context) ([]Run, error) {
	return q.runs(ctx, `where r.status in ('queued','running') order by r.created_at`)
}

// LiveRunsFor are the runs under way in the projects a person is a member of.
func (q Q) LiveRunsFor(ctx context.Context, userID string) ([]Run, error) {
	return q.runs(ctx, `where r.status in ('queued','running')
		and exists (select 1 from project_members m where m.project_id=r.project_id and m.user_id=$1) order by r.created_at`, userID)
}

// NewRun is a run to record. TicketID is empty for a schedule run's agent.
type NewRun struct {
	ProjectID, TicketID, AgentSlug, Purpose, Provider, Model, Workdir string
	PayerUserID                                                       string // whose key is charged; empty means the project's owner
	TaskID, ScheduleRunID                                             *string
	TokenHash                                                         []byte
	BudgetUSD                                                         float64
}

func (q Q) CreateRun(ctx context.Context, n NewRun) (string, error) {
	var id string
	err := q.q.QueryRow(ctx, `insert into agent_runs(project_id,ticket_id,schedule_run_id,task_id,agent_slug,purpose,provider,model,workdir,token_hash,payer_user_id,budget_usd)
		values($1,nullif($2,'')::uuid,$3,$4,$5,$6,$7,$8,$9,$10,nullif($11,'')::uuid,nullif($12::numeric,0)) returning id`,
		n.ProjectID, n.TicketID, n.ScheduleRunID, n.TaskID, n.AgentSlug, n.Purpose, n.Provider, n.Model, n.Workdir, n.TokenHash, n.PayerUserID, n.BudgetUSD).Scan(&id)
	return id, err
}

func (q Q) MarkRunStarted(ctx context.Context, id, containerID string) error {
	_, err := q.q.Exec(ctx, `update agent_runs set status='running', container_id=$2, started_at=now(), heartbeat_at=now() where id=$1`, id, containerID)
	return err
}

// AddRunCost adds what one model call of a live run cost.
func (q Q) AddRunCost(ctx context.Context, id string, usd float64) error {
	_, err := q.q.Exec(ctx, `update agent_runs set cost_usd=cost_usd+$2 where id=$1`, id, usd)
	return err
}

func (q Q) Heartbeat(ctx context.Context, id string) error {
	_, err := q.q.Exec(ctx, `update agent_runs set heartbeat_at=now() where id=$1 and status='running'`, id)
	return err
}

// RunResult is what a finished run records.
type RunResult struct {
	Status, Result, Error                                        string
	Output                                                       json.RawMessage
	InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens int64
	CostUSD                                                      float64
	Turns                                                        int
	DetectSeconds                                                *float64
}

// FinishRun records the outcome once. It reports false when the run had
// already finished, so completion handling runs exactly once. The run token
// is revoked at the same moment.
func (q Q) FinishRun(ctx context.Context, id string, r RunResult) (bool, error) {
	var out []byte
	if len(r.Output) > 0 {
		out = r.Output
	}
	var errText *string
	if r.Error != "" {
		errText = &r.Error
	}
	tag, err := q.q.Exec(ctx, `update agent_runs set status=$2, result=$3, error=$4, output=$5, input_tokens=$6, output_tokens=$7,
		cache_read_tokens=$8, cache_write_tokens=$9, cost_usd=greatest(cost_usd,$10), turns=$11, detect_seconds=$12,
		finished_at=now(), token_hash=null where id=$1 and status in ('queued','running')`,
		id, r.Status, r.Result, errText, out, r.InputTokens, r.OutputTokens, r.CacheReadTokens, r.CacheWriteTokens, r.CostUSD, r.Turns, r.DetectSeconds)
	return tag.RowsAffected() == 1, err
}

// ModelCall is a finished model call the backend made itself, with no agent
// run: what it used and who paid.
type ModelCall struct {
	Payer         string // whose key was charged; empty means the project's owner
	Agent, Model  string
	Engine        string // the engine an agent on this model runs on
	Input, Output int64
	CostUSD       float64
}

// RecordDirectCall books a call made for a ticket (progress reports, answers
// in the thread), so spend is complete.
func (q Q) RecordDirectCall(ctx context.Context, projectID, ticketID, purpose, result string, c ModelCall) error {
	_, err := q.q.Exec(ctx, `insert into agent_runs(project_id,ticket_id,agent_slug,purpose,provider,model,status,result,input_tokens,output_tokens,cost_usd,turns,started_at,finished_at,payer_user_id)
		values($1,$2,$3,$4,$5,$6,'succeeded',$7,$8,$9,$10,1,now(),now(),nullif($11,'')::uuid)`,
		projectID, ticketID, c.Agent, purpose, c.Engine, c.Model, result, c.Input, c.Output, c.CostUSD, c.Payer)
	return err
}

func (q Q) IncrementMessagesSent(ctx context.Context, runID string) (int, error) {
	var n int
	err := q.q.QueryRow(ctx, `update agent_runs set messages_sent=messages_sent+1 where id=$1 returning messages_sent`, runID).Scan(&n)
	return n, err
}

func (q Q) HasLiveRun(ctx context.Context, ticketID, purpose string, taskID *string) (bool, error) {
	var ok bool
	err := q.q.QueryRow(ctx, `select exists(select 1 from agent_runs where ticket_id=$1 and purpose=$2
		and task_id is not distinct from $3 and status in ('queued','running'))`, ticketID, purpose, taskID).Scan(&ok)
	return ok, err
}

func (q Q) ProjectIntegrating(ctx context.Context, projectID string) (bool, error) {
	var ok bool
	err := q.q.QueryRow(ctx, `select exists(select 1 from agent_runs where project_id=$1 and purpose='integrate' and status in ('queued','running'))`, projectID).Scan(&ok)
	return ok, err
}

// ProjectPlanning reports whether a plan is being written for any ticket of
// the project. Plans are written one at a time so each sees the one before.
func (q Q) ProjectPlanning(ctx context.Context, projectID string) (bool, error) {
	var ok bool
	err := q.q.QueryRow(ctx, `select exists(select 1 from agent_runs where project_id=$1 and purpose='plan' and status in ('queued','running'))`, projectID).Scan(&ok)
	return ok, err
}

func (q Q) LiveRunForAgent(ctx context.Context, ticketID, slug string) (Run, error) {
	return scanRun(q.q.QueryRow(ctx, `select `+runCols+runFrom+`where r.ticket_id=$1 and r.agent_slug=$2 and r.status='running' order by r.created_at desc limit 1`, ticketID, slug))
}

func (q Q) CountLiveRuns(ctx context.Context) (int, error) {
	var n int
	err := q.q.QueryRow(ctx, `select count(*) from agent_runs where status in ('queued','running')`).Scan(&n)
	return n, err
}

// --- transcript events ---

type RunEvent struct {
	ID      int64
	RunID   string
	Seq     int
	TS      time.Time
	Type    string
	Payload json.RawMessage
}

func (q Q) AddRunEvent(ctx context.Context, runID string, seq int, ts time.Time, typ string, payload []byte) (int64, error) {
	var id int64
	err := q.q.QueryRow(ctx, `insert into run_events(run_id,seq,ts,type,payload_enc) values($1,$2,$3,$4,$5)
		on conflict (run_id, seq) do nothing returning id`, runID, seq, ts, typ, q.keys.SealTranscript(payload)).Scan(&id)
	if err == pgx.ErrNoRows {
		return 0, nil // duplicate delivery
	}
	return id, err
}

func (q Q) RunEvents(ctx context.Context, runID string, after int64) ([]RunEvent, error) {
	rows, err := q.q.Query(ctx, `select id, run_id, seq, ts, type, payload_enc from run_events where run_id=$1 and id>$2 order by id limit 2000`, runID, after)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (RunEvent, error) {
		var e RunEvent
		var enc []byte
		if err := r.Scan(&e.ID, &e.RunID, &e.Seq, &e.TS, &e.Type, &enc); err != nil {
			return e, err
		}
		plain, err := q.keys.OpenTranscript(enc)
		e.Payload = plain
		return e, err
	})
}

// --- messages ---

// Message is one chat message of a project. Channel is "" for the general
// chat or an agent's slug for the direct chat with that agent.
type Message struct {
	ID, ProjectID, AuthorKind, Author, Body, Channel string
	TicketID, Recipient                              *string
	TicketNumber                                     *int
	Reconstruction                                   bool
	CreatedAt                                        time.Time
}

// NewMessage needs TicketID or ProjectID; with a ticket the project follows.
// Read marks a message to an agent as already handled, so it is not also
// delivered to that agent's next run as steering.
type NewMessage struct {
	ProjectID, TicketID, AuthorKind, Author, Recipient, Body, Channel string
	Reconstruction, Read                                              bool
	RunID                                                             *string
}

func (q Q) AddMessage(ctx context.Context, n NewMessage) (Message, error) {
	m := Message{AuthorKind: n.AuthorKind, Author: n.Author, Body: n.Body, Channel: n.Channel, Reconstruction: n.Reconstruction}
	if n.Recipient != "" {
		m.Recipient = &n.Recipient
	}
	if n.TicketID != "" {
		m.TicketID = &n.TicketID
	}
	var project *string
	if n.ProjectID != "" {
		project = &n.ProjectID
	}
	err := q.q.QueryRow(ctx, `insert into messages(project_id,ticket_id,author_kind,author,recipient,body_enc,reconstruction,run_id,channel,read_at)
		values(coalesce($1::uuid,(select project_id from tickets where id=$2)),$2,$3,$4,$5,$6,$7,$8,$9,case when $10 then now() end)
		returning id, project_id, (select number from tickets where id=$2), created_at`,
		project, m.TicketID, n.AuthorKind, n.Author, m.Recipient, q.keys.SealTranscript([]byte(n.Body)), n.Reconstruction, n.RunID, n.Channel, n.Read).
		Scan(&m.ID, &m.ProjectID, &m.TicketNumber, &m.CreatedAt)
	return m, err
}

func (q Q) scanMessages(rows pgx.Rows, err error) ([]Message, error) {
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Message, error) {
		var m Message
		var enc []byte
		if err := r.Scan(&m.ID, &m.ProjectID, &m.TicketID, &m.TicketNumber, &m.AuthorKind, &m.Author, &m.Recipient, &enc, &m.Reconstruction, &m.Channel, &m.CreatedAt); err != nil {
			return m, err
		}
		plain, err := q.keys.OpenTranscript(enc)
		m.Body = string(plain)
		return m, err
	})
}

const messageCols = `m.id, m.project_id, m.ticket_id, (select number from tickets t where t.id=m.ticket_id), m.author_kind, m.author,
	m.recipient, m.body_enc, m.reconstruction, m.channel, m.created_at`

func (q Q) Messages(ctx context.Context, ticketID string) ([]Message, error) {
	return q.scanMessages(q.q.Query(ctx, `select `+messageCols+` from messages m where m.ticket_id=$1 order by m.created_at`, ticketID))
}

// ProjectMessages is the project's whole chat: every channel, every ticket.
func (q Q) ProjectMessages(ctx context.Context, projectID string) ([]Message, error) {
	return q.scanMessages(q.q.Query(ctx, `select `+messageCols+` from messages m where m.project_id=$1 order by m.created_at`, projectID))
}

// ChatRead is when a user last read one chat of a project.
type ChatRead struct {
	Channel string
	SeenAt  time.Time
}

func (q Q) ChatReads(ctx context.Context, userID, projectID string) ([]ChatRead, error) {
	rows, err := q.q.Query(ctx, `select channel, seen_at from chat_reads where user_id=$1 and project_id=$2 order by channel`, userID, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ChatRead, error) {
		var c ChatRead
		return c, r.Scan(&c.Channel, &c.SeenAt)
	})
}

// MarkChatRead moves a read mark forward; it never moves it back.
func (q Q) MarkChatRead(ctx context.Context, userID, projectID, channel string, at time.Time) (ChatRead, error) {
	c := ChatRead{Channel: channel}
	err := q.q.QueryRow(ctx, `insert into chat_reads(user_id,project_id,channel,seen_at) values($1,$2,$3,$4)
		on conflict (user_id,project_id,channel) do update set seen_at=greatest(chat_reads.seen_at, excluded.seen_at) returning seen_at`,
		userID, projectID, channel, at).Scan(&c.SeenAt)
	return c, err
}

// RecordChatCall books a call that belongs to no ticket: an answer in chat, a
// brief, or, with scheduleID, one made for a schedule.
func (q Q) RecordChatCall(ctx context.Context, projectID string, scheduleID *string, c ModelCall) error {
	_, err := q.q.Exec(ctx, `insert into chat_calls(project_id,schedule_id,agent_slug,model,input_tokens,output_tokens,cost_usd,payer_user_id) values($1,$2,$3,$4,$5,$6,$7,nullif($8,'')::uuid)`,
		projectID, scheduleID, c.Agent, c.Model, c.Input, c.Output, c.CostUSD, c.Payer)
	return err
}

// TakeInbox returns the unread messages addressed to an agent on a ticket and
// marks them read.
func (q Q) TakeInbox(ctx context.Context, ticketID, slug string) ([]Message, error) {
	return q.scanMessages(q.q.Query(ctx, `update messages m set read_at=now()
		where m.ticket_id=$1 and m.recipient=$2 and m.read_at is null returning `+messageCols, ticketID, slug))
}

// --- notifications and push ---

type Notification struct {
	ID, Kind, Title, Body string
	UserID                string // who it is for; set when it is created
	TicketID, URL         *string
	Read                  bool
	CreatedAt             time.Time
}

// AddNotification stores a notification for one person.
func (q Q) AddNotification(ctx context.Context, userID string, ticketID *string, kind, title, body string, url *string) (Notification, error) {
	n := Notification{UserID: userID, Kind: kind, Title: title, Body: body, TicketID: ticketID, URL: url}
	err := q.q.QueryRow(ctx, `insert into notifications(user_id,ticket_id,kind,title,body,url) values($1,$2,$3,$4,$5,$6) returning id, created_at`,
		userID, ticketID, kind, title, body, url).Scan(&n.ID, &n.CreatedAt)
	return n, err
}

// Notifications are a person's latest notifications.
func (q Q) Notifications(ctx context.Context, userID string) ([]Notification, error) {
	rows, err := q.q.Query(ctx, `select id, kind, title, body, ticket_id, url, read_at is not null, created_at from notifications
		where user_id=$1 order by created_at desc limit 100`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Notification, error) {
		var n Notification
		return n, r.Scan(&n.ID, &n.Kind, &n.Title, &n.Body, &n.TicketID, &n.URL, &n.Read, &n.CreatedAt)
	})
}

// MarkNotificationRead marks a person's own notification as read.
func (q Q) MarkNotificationRead(ctx context.Context, userID, id string) error {
	tag, err := q.q.Exec(ctx, `update notifications set read_at=coalesce(read_at, now()) where id=$1 and user_id=$2`, id, userID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

type PushSubscription struct {
	Endpoint string
	Data     json.RawMessage
}

func (q Q) AddPushSubscription(ctx context.Context, userID, endpoint string, data []byte) error {
	_, err := q.q.Exec(ctx, `insert into push_subscriptions(user_id,endpoint,data) values($1,$2,$3)
		on conflict (endpoint) do update set data=excluded.data, user_id=excluded.user_id`, userID, endpoint, data)
	return err
}

// PushSubscriptions are the devices one person asked to be notified on.
func (q Q) PushSubscriptions(ctx context.Context, userID string) ([]PushSubscription, error) {
	rows, err := q.q.Query(ctx, `select endpoint, data from push_subscriptions where user_id=$1`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (PushSubscription, error) {
		var p PushSubscription
		var data []byte
		err := r.Scan(&p.Endpoint, &data)
		p.Data = data
		return p, err
	})
}

func (q Q) DeletePushSubscription(ctx context.Context, endpoint string) error {
	_, err := q.q.Exec(ctx, `delete from push_subscriptions where endpoint=$1`, endpoint)
	return err
}

// --- fleet ---

func (q Q) AddFleetEvent(ctx context.Context, kind, detail string) error {
	_, err := q.q.Exec(ctx, `insert into fleet_events(kind,detail) values($1,$2)`, kind, detail)
	return err
}

type FleetStats struct {
	AgentsTotal, AgentsOwned, OrphansReaped, RunningRuns, Runs24h, FailedRuns24h, StuckRuns24h int
	MeanDetectSeconds, SpendToday, SpendMonth                                                  float64
}

// UsageRow is spend and tokens for one slice of usage: a day, a project, an
// agent or a model.
type UsageRow struct {
	Key, Label          string
	Calls               int
	InTokens, OutTokens int64
	CostUSD, BudgetUSD  float64
}

// usageSource is every model call made for the projects of one person ($1):
// agent runs, and chat answers that named no ticket.
const usageSource = `(select project_id, agent_slug, model, input_tokens + cache_read_tokens + cache_write_tokens as in_tokens, output_tokens as out_tokens, cost_usd, created_at from agent_runs
	union all select project_id, agent_slug, model, input_tokens, output_tokens, cost_usd, created_at from chat_calls) u`

// usageMine keeps the usage of projects the person ($1) is a member of.
const usageMine = `exists (select 1 from project_members m where m.project_id=u.project_id and m.user_id=$1)`

func (q Q) usageRows(ctx context.Context, sql string, args ...any) ([]UsageRow, error) {
	rows, err := q.q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (UsageRow, error) {
		var u UsageRow
		return u, r.Scan(&u.Key, &u.Label, &u.Calls, &u.InTokens, &u.OutTokens, &u.CostUSD, &u.BudgetUSD)
	})
}

const usageAgg = `count(u.cost_usd)::int, coalesce(sum(u.in_tokens),0)::bigint, coalesce(sum(u.out_tokens),0)::bigint, coalesce(sum(u.cost_usd),0)::float8`

// UsageByDay has one row per day for the last `days` days, today last, with
// zero rows for days without usage. Days are calendar days in timezone tz.
func (q Q) UsageByDay(ctx context.Context, userID string, days int, tz string) ([]UsageRow, error) {
	return q.usageRows(ctx, `select to_char(d, 'YYYY-MM-DD'), to_char(d, 'YYYY-MM-DD'), `+usageAgg+`, 0::float8
		from generate_series(date_trunc('day', now() at time zone $3) - make_interval(days => $2 - 1), date_trunc('day', now() at time zone $3), interval '1 day') d
		left join `+usageSource+` on date_trunc('day', u.created_at at time zone $3) = d and `+usageMine+` group by d order by d`, userID, days, tz)
}

func (q Q) UsageByProject(ctx context.Context, userID string) ([]UsageRow, error) {
	return q.usageRows(ctx, `select p.id::text, p.name, `+usageAgg+`, p.budget_usd::float8
		from projects p join project_members pm on pm.project_id=p.id and pm.user_id=$1
		left join `+usageSource+` on u.project_id = p.id group by p.id order by 6 desc, p.name`, userID)
}

func (q Q) UsageByAgent(ctx context.Context, userID string) ([]UsageRow, error) {
	return q.usageRows(ctx, `select u.agent_slug, u.agent_slug, `+usageAgg+`, 0::float8 from `+usageSource+` where `+usageMine+` group by u.agent_slug order by 6 desc, 1`, userID)
}

func (q Q) UsageByModel(ctx context.Context, userID string) ([]UsageRow, error) {
	return q.usageRows(ctx, `select u.model, u.model, `+usageAgg+`, 0::float8 from `+usageSource+` where `+usageMine+` group by u.model order by 6 desc, 1`, userID)
}

// UsageTotals returns one row each for today, this month and all time, where
// today and this month are in timezone tz.
func (q Q) UsageTotals(ctx context.Context, userID, tz string) ([]UsageRow, error) {
	return q.usageRows(ctx, `select s.key, s.key, `+usageAgg+`, 0::float8
		from (values ('today', date_trunc('day', now() at time zone $2), 1), ('month', date_trunc('month', now() at time zone $2), 2), ('all', '-infinity'::timestamp, 3)) s(key, since, ord)
		left join `+usageSource+` on (u.created_at at time zone $2) >= s.since and `+usageMine+` group by s.key, s.ord order by s.ord`, userID, tz)
}

// FleetStats is the fleet dashboard's figures for one person: the runs and
// spend of the projects they are a member of. Spend today and this month
// count from midnight and the 1st in timezone tz, as the Usage page does.
// Orphans reaped is a figure about the platform, shown only to an admin.
func (q Q) FleetStats(ctx context.Context, userID, tz string, admin bool) (FleetStats, error) {
	var f FleetStats
	err := q.q.QueryRow(ctx, `select
		(select count(*) from agent_definitions a where a.stage<>'retired' and (a.created_by='system' or a.owner_user_id=$2 or a.owner_user_id in
			(select p.owner_user_id from projects p join project_members pm on pm.project_id=p.id where pm.user_id=$2))),
		(select count(*) from agent_definitions a where a.stage<>'retired' and a.owner_user_id is not null and (a.created_by='system' or a.owner_user_id=$2 or a.owner_user_id in
			(select p.owner_user_id from projects p join project_members pm on pm.project_id=p.id where pm.user_id=$2))),
		(select count(*) from fleet_events where $3 and kind='orphan_reaped' and created_at > now()-interval '24 hours'),
		(select count(*) from agent_runs where status='running' and exists (select 1 from project_members m where m.project_id=agent_runs.project_id and m.user_id=$2)),
		(select count(*) from agent_runs where container_id is not null and created_at > now()-interval '24 hours' and exists (select 1 from project_members m where m.project_id=agent_runs.project_id and m.user_id=$2)),
		(select count(*) from agent_runs where container_id is not null and status in ('failed','stuck') and created_at > now()-interval '24 hours' and exists (select 1 from project_members m where m.project_id=agent_runs.project_id and m.user_id=$2)),
		(select count(*) from agent_runs where status='stuck' and created_at > now()-interval '24 hours' and exists (select 1 from project_members m where m.project_id=agent_runs.project_id and m.user_id=$2)),
		coalesce((select avg(detect_seconds) from agent_runs where detect_seconds is not null and created_at > now()-interval '30 days' and exists (select 1 from project_members m where m.project_id=agent_runs.project_id and m.user_id=$2)),0)::float8,
		(coalesce((select sum(cost_usd) from agent_runs where (created_at at time zone $1) >= date_trunc('day', now() at time zone $1) and exists (select 1 from project_members m where m.project_id=agent_runs.project_id and m.user_id=$2)),0)
			+ coalesce((select sum(cost_usd) from chat_calls where (created_at at time zone $1) >= date_trunc('day', now() at time zone $1) and exists (select 1 from project_members m where m.project_id=chat_calls.project_id and m.user_id=$2)),0))::float8,
		(coalesce((select sum(cost_usd) from agent_runs where (created_at at time zone $1) >= date_trunc('month', now() at time zone $1) and exists (select 1 from project_members m where m.project_id=agent_runs.project_id and m.user_id=$2)),0)
			+ coalesce((select sum(cost_usd) from chat_calls where (created_at at time zone $1) >= date_trunc('month', now() at time zone $1) and exists (select 1 from project_members m where m.project_id=chat_calls.project_id and m.user_id=$2)),0))::float8`, tz, userID, admin).
		Scan(&f.AgentsTotal, &f.AgentsOwned, &f.OrphansReaped, &f.RunningRuns, &f.Runs24h, &f.FailedRuns24h, &f.StuckRuns24h,
			&f.MeanDetectSeconds, &f.SpendToday, &f.SpendMonth)
	return f, err
}
