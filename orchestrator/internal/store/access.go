package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Who may see what. A person reaches a project only as one of its members,
// and everything else (tickets, runs, briefs, schedules, files) belongs to a
// project. Every request is checked here before it is served.

// User is an account's standing on the platform.
type User struct {
	ID, Status, Timezone string
	ModelProvider        string // whose models their defaults are; empty when they have not said
	IsAdmin              bool
}

func (q Q) User(ctx context.Context, id string) (User, error) {
	u := User{ID: id}
	err := q.q.QueryRow(ctx, `select status, timezone, is_admin, coalesce(model_provider,'') from users where id=$1`, id).
		Scan(&u.Status, &u.Timezone, &u.IsAdmin, &u.ModelProvider)
	return u, notFound(err)
}

// SetModelProvider records whose models a person's default models are; empty
// clears it.
func (q Q) SetModelProvider(ctx context.Context, id, provider string) error {
	_, err := q.q.Exec(ctx, `update users set model_provider=nullif($2,'') where id=$1`, id, provider)
	return err
}

// CreateUser makes a new account. With asAdmin, it is the platform's admin
// when no account exists yet; it reports whether it became the admin. Run it
// in a transaction: the lock it takes is what stops two accounts made at the
// same moment from both becoming the admin.
func (q Q) CreateUser(ctx context.Context, asAdmin bool) (id string, admin bool, err error) {
	if _, err := q.q.Exec(ctx, `select pg_advisory_xact_lock(hashtext('melechet-ai:first-user'))`); err != nil {
		return "", false, err
	}
	err = q.q.QueryRow(ctx, `insert into users(is_admin) select $1 and not exists (select 1 from users) returning id, is_admin`, asAdmin).Scan(&id, &admin)
	return id, admin, err
}

// UserCount is how many accounts exist.
func (q Q) UserCount(ctx context.Context) (int, error) {
	var n int
	err := q.q.QueryRow(ctx, `select count(*) from users`).Scan(&n)
	return n, err
}

// DeleteSessionsOf ends a person's sessions, all but the one with keep (nil for all).
func (q Q) DeleteSessionsOf(ctx context.Context, userID string, keep []byte) error {
	_, err := q.q.Exec(ctx, `delete from sessions where user_id=$1 and ($2::bytea is null or token_hash <> $2)`, userID, keep)
	return err
}

// AdminUserID is the platform's admin: the first account that signed in.
func (q Q) AdminUserID(ctx context.Context) (string, error) {
	var id string
	err := q.q.QueryRow(ctx, `select id from users where is_admin order by created_at limit 1`).Scan(&id)
	return id, notFound(err)
}

func (q Q) SetUserTimezone(ctx context.Context, userID, tz string) error {
	_, err := q.q.Exec(ctx, `update users set timezone=$2 where id=$1`, userID, tz)
	return err
}

func location(name string) *time.Location {
	if name != "" {
		if loc, err := time.LoadLocation(name); err == nil {
			return loc
		}
	}
	return time.UTC
}

// UserTimezone is the timezone a person chose in their settings. Times shown
// to them use it; the server itself runs in UTC. It is UTC until they choose.
func (q Q) UserTimezone(ctx context.Context, userID string) *time.Location {
	var name string
	_ = q.q.QueryRow(ctx, `select timezone from users where id=$1`, userID).Scan(&name)
	return location(name)
}

// ProjectTimezone is the timezone of a project's owner. Agents working on the
// project, and its schedules by default, use it.
func (q Q) ProjectTimezone(ctx context.Context, projectID string) *time.Location {
	var name string
	_ = q.q.QueryRow(ctx, `select u.timezone from projects p join users u on u.id=p.owner_user_id where p.id=$1`, projectID).Scan(&name)
	return location(name)
}

// projectOf maps a kind of thing to the query that finds its project.
var projectOf = map[string]string{
	"project":      `select id from projects where id=$1`,
	"ticket":       `select project_id from tickets where id=$1`,
	"brief":        `select project_id from briefs where id=$1`,
	"proposal":     `select b.project_id from proposals p join briefs b on b.id=p.brief_id where p.id=$1`,
	"schedule":     `select project_id from schedules where id=$1`,
	"schedule_run": `select s.project_id from schedule_runs r join schedules s on s.id=r.schedule_id where r.id=$1`,
	"artifact":     `select project_id from artifacts where id=$1`,
	"run":          `select project_id from agent_runs where id=$1`,
}

// ProjectOf returns the project that the thing of this kind belongs to.
func (q Q) ProjectOf(ctx context.Context, kind, id string) (string, error) {
	sql, ok := projectOf[kind]
	if !ok {
		return "", fmt.Errorf("no project lookup for %q", kind)
	}
	var projectID string
	err := q.q.QueryRow(ctx, sql, id).Scan(&projectID)
	return projectID, notFound(err)
}

// ProjectRole is the person's role in a project: "owner" or "member". It is
// ErrNotFound when they are not a member, the same as for a project that
// does not exist, so a stranger cannot tell the two apart.
func (q Q) ProjectRole(ctx context.Context, userID, projectID string) (string, error) {
	var role string
	err := q.q.QueryRow(ctx, `select role from project_members where project_id=$1 and user_id=$2`, projectID, userID).Scan(&role)
	return role, notFound(err)
}

// MemberIDs are the people who may see a project, the owner first.
func (q Q) MemberIDs(ctx context.Context, projectID string) ([]string, error) {
	rows, err := q.q.Query(ctx, `select user_id from project_members where project_id=$1 order by (role<>'owner'), created_at`, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

type Member struct {
	UserID, Role string
	CreatedAt    time.Time
}

func (q Q) Members(ctx context.Context, projectID string) ([]Member, error) {
	rows, err := q.q.Query(ctx, `select user_id, role, created_at from project_members where project_id=$1 order by (role<>'owner'), created_at`, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Member, error) {
		var m Member
		return m, r.Scan(&m.UserID, &m.Role, &m.CreatedAt)
	})
}

// AddMember lets a person into a project. Adding someone already in it
// changes nothing.
func (q Q) AddMember(ctx context.Context, projectID, userID, addedBy string) error {
	_, err := q.q.Exec(ctx, `insert into project_members(project_id,user_id,role,added_by) values($1,$2,'member',$3)
		on conflict (project_id,user_id) do nothing`, projectID, userID, addedBy)
	return err
}

// RemoveMember takes a member out of a project, with what they kept there
// for themselves. The owner cannot be removed. It reports whether a member
// was removed.
func (q Q) RemoveMember(ctx context.Context, projectID, userID string) (bool, error) {
	tag, err := q.q.Exec(ctx, `delete from project_members where project_id=$1 and user_id=$2 and role='member'`, projectID, userID)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	_, err = q.q.Exec(ctx, `delete from chat_reads where project_id=$1 and user_id=$2`, projectID, userID)
	return true, err
}

// AllProjectsSchedules counts the project's schedules that cover every
// project of its people and can still run.
func (q Q) AllProjectsSchedules(ctx context.Context, projectID string) (int, error) {
	var n int
	err := q.q.QueryRow(ctx, `select count(*) from schedules where project_id=$1 and all_projects and state<>'ended'`, projectID).Scan(&n)
	return n, err
}

// NotificationOwner is the person a notification is for.
func (q Q) NotificationOwner(ctx context.Context, id string) (string, error) {
	var userID string
	err := q.q.QueryRow(ctx, `select user_id from notifications where id=$1`, id).Scan(&userID)
	return userID, notFound(err)
}
