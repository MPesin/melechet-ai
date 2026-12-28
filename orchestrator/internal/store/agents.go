package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Whose agents. The built-in team (created_by 'system') is shared by
// everyone. Every other agent belongs to one person (owner_user_id) and
// exists only in that person's projects: nobody else sees it, is offered it,
// or can have it run in theirs.
//
// A slug is still unique across the platform, so "@name" means one agent
// wherever it is written; a second person who wants a taken name gets a
// numbered one.

// inProject keeps the agents a project may use ($1 is the project).
const inProject = `(a.created_by='system' or a.owner_user_id=(select owner_user_id from projects where id=$1))`

// ProjectAgent is an agent as a project may use it: built in, or belonging
// to the project's owner. It is ErrNotFound for anyone else's agent.
func (q Q) ProjectAgent(ctx context.Context, projectID, slug string) (Agent, error) {
	return scanAgent(q.q.QueryRow(ctx, `select `+agentCols+` from agent_definitions a where `+inProject+` and a.slug=$2`, projectID, slug))
}

// ProjectAgents are the agents a project may use.
func (q Q) ProjectAgents(ctx context.Context, projectID string) ([]Agent, error) {
	return q.agents(ctx, `where `+inProject, projectID)
}

// The agents a person may see ($1): the built-in team, their own, and those
// of the owners of projects they are a member of. Runs and cost count only
// the projects that person is in.
const (
	visibleTo = `(a.created_by='system' or a.owner_user_id=$1 or a.owner_user_id in
		(select p.owner_user_id from projects p join project_members m on m.project_id=p.id where m.user_id=$1))`
	seenBy       = ` and exists (select 1 from project_members m where m.project_id=r.project_id and m.user_id=$1)`
	agentColsFor = `a.slug, a.name, a.purpose, a.role, a.provider, a.model, a.instructions, a.image, a.stage, a.created_by,
	a.skills, a.tools, a.owner_user_id, a.retire_reason, a.created_for_ticket, a.approved_at, a.retired_at, a.last_reviewed_at, a.created_at,
	a.planner_picks_model, a.edited_at,
	(select count(*) from agent_runs r where r.agent_slug=a.slug` + seenBy + `),
	(select count(*) from agent_runs r where r.agent_slug=a.slug and r.status in ('failed','stuck')` + seenBy + `),
	coalesce((select sum(cost_usd) from agent_runs r where r.agent_slug=a.slug` + seenBy + `),0)::float8`
)

// AgentsFor are the agents a person may see, with their own figures.
func (q Q) AgentsFor(ctx context.Context, userID string) ([]Agent, error) {
	rows, err := q.q.Query(ctx, `select `+agentColsFor+` from agent_definitions a where `+visibleTo+` order by a.created_at, a.slug`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Agent, error) { return scanAgent(r) })
}

// AgentFor is one agent as a person may see it, or ErrNotFound.
func (q Q) AgentFor(ctx context.Context, userID, slug string) (Agent, error) {
	return scanAgent(q.q.QueryRow(ctx, `select `+agentColsFor+` from agent_definitions a where `+visibleTo+` and a.slug=$2`, userID, slug))
}

// --- limits ---

// LiveRunsPaidBy counts the agent runs under way that one person's key pays for.
func (q Q) LiveRunsPaidBy(ctx context.Context, userID string) (int, error) {
	var n int
	err := q.q.QueryRow(ctx, `select count(*) from agent_runs r join projects p on p.id=r.project_id
		left join tickets t on t.id=r.ticket_id
		left join schedule_runs sr on sr.id=r.schedule_run_id left join schedules s on s.id=sr.schedule_id
		where r.status in ('queued','running') and r.container_id is not null
			and coalesce(t.payer_user_id, s.payer_user_id, p.owner_user_id)=$1`, userID).Scan(&n)
	return n, err
}

// OwnedProjects counts the projects that belong to a person.
func (q Q) OwnedProjects(ctx context.Context, userID string) (int, error) {
	var n int
	err := q.q.QueryRow(ctx, `select count(*) from projects where owner_user_id=$1`, userID).Scan(&n)
	return n, err
}

// LiveSchedules counts a project's schedules that can still start something.
func (q Q) LiveSchedules(ctx context.Context, projectID string) (int, error) {
	var n int
	err := q.q.QueryRow(ctx, `select count(*) from schedules where project_id=$1 and state<>'ended'`, projectID).Scan(&n)
	return n, err
}

// MemberCount counts the people in a project.
func (q Q) MemberCount(ctx context.Context, projectID string) (int, error) {
	var n int
	err := q.q.QueryRow(ctx, `select count(*) from project_members where project_id=$1`, projectID).Scan(&n)
	return n, err
}

// --- what a person's key paid ---

// UsagePaidBy is what one person's key was charged, in any project: one row
// each for today, this month and all time, in timezone tz.
func (q Q) UsagePaidBy(ctx context.Context, userID, tz string) ([]UsageRow, error) {
	return q.usageRows(ctx, `select s.key, s.key, `+usageAgg+`, 0::float8
		from (values ('today', date_trunc('day', now() at time zone $2), 1), ('month', date_trunc('month', now() at time zone $2), 2), ('all', '-infinity'::timestamp, 3)) s(key, since, ord)
		left join (
			select r.input_tokens + r.cache_read_tokens + r.cache_write_tokens as in_tokens, r.output_tokens as out_tokens, r.cost_usd, r.created_at
				from agent_runs r join projects p on p.id=r.project_id where not r.payer_gone and coalesce(r.payer_user_id, p.owner_user_id)=$1
			union all
			select c.input_tokens, c.output_tokens, c.cost_usd, c.created_at
				from chat_calls c join projects p on p.id=c.project_id where not c.payer_gone and coalesce(c.payer_user_id, p.owner_user_id)=$1
		) u on (u.created_at at time zone $2) >= s.since group by s.key, s.ord order by s.ord`, userID, tz)
}
