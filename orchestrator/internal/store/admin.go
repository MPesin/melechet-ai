package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// --- invitations ---

// Invite is an invitation to a project, for whoever signs in with an email
// address.
type Invite struct {
	ID, ProjectID, ProjectName, InvitedBy, Email string
	EmailHash                                    []byte
	CreatedAt                                    time.Time
}

const inviteCols = `i.id, i.project_id, p.name, i.invited_by, i.email_enc, i.email_hash, i.created_at`
const inviteFrom = ` from project_invites i join projects p on p.id=i.project_id `

func (q Q) scanInvite(r pgx.Row) (Invite, error) {
	var i Invite
	var enc []byte
	if err := r.Scan(&i.ID, &i.ProjectID, &i.ProjectName, &i.InvitedBy, &enc, &i.EmailHash, &i.CreatedAt); err != nil {
		return i, notFound(err)
	}
	plain, err := q.keys.OpenTranscript(enc)
	i.Email = string(plain)
	return i, err
}

func (q Q) invites(ctx context.Context, where string, args ...any) ([]Invite, error) {
	rows, err := q.q.Query(ctx, `select `+inviteCols+inviteFrom+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Invite, error) { return q.scanInvite(r) })
}

// AddInvite invites an email address to a project. Inviting the same
// address again changes nothing; it reports whether this was a new one.
func (q Q) AddInvite(ctx context.Context, projectID, email, invitedBy string) (bool, error) {
	tag, err := q.q.Exec(ctx, `insert into project_invites(project_id,email_hash,email_enc,invited_by) values($1,$2,$3,$4)
		on conflict (project_id,email_hash) do nothing`, projectID, q.keys.EmailHash(email), q.keys.SealTranscript([]byte(email)), invitedBy)
	return err == nil && tag.RowsAffected() > 0, err
}

// DeclineInvite hides an invitation from the person it was for. The owner
// still sees it as unanswered: a vanished invitation would tell them that
// an account uses the address.
func (q Q) DeclineInvite(ctx context.Context, id string) error {
	_, err := q.q.Exec(ctx, `update project_invites set declined_at=now() where id=$1`, id)
	return err
}

// PayingIn is a project of someone else where a person pays for something.
type PayingIn struct{ OwnerUserID, ProjectID, ProjectName string }

// PayingFor lists the projects of other people in which a person's key pays
// for a ticket or a schedule.
func (q Q) PayingFor(ctx context.Context, userID string) ([]PayingIn, error) {
	rows, err := q.q.Query(ctx, `select distinct p.owner_user_id, p.id, p.name from projects p
		where p.owner_user_id<>$1 and (exists (select 1 from tickets t where t.project_id=p.id and t.payer_user_id=$1)
			or exists (select 1 from schedules s where s.project_id=p.id and s.payer_user_id=$1))`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (PayingIn, error) {
		var x PayingIn
		return x, r.Scan(&x.OwnerUserID, &x.ProjectID, &x.ProjectName)
	})
}

// DeletePushSubscriptions forgets the devices a person asked to be notified on.
func (q Q) DeletePushSubscriptions(ctx context.Context, userID string) error {
	_, err := q.q.Exec(ctx, `delete from push_subscriptions where user_id=$1`, userID)
	return err
}

// Invites are a project's invitations nobody has answered yet, oldest first.
func (q Q) Invites(ctx context.Context, projectID string) ([]Invite, error) {
	return q.invites(ctx, `where i.project_id=$1 order by i.created_at`, projectID)
}

// InvitesFor are the invitations a person may still answer, by the hash of
// their address: not declined, and from an owner whose account is active.
func (q Q) InvitesFor(ctx context.Context, emailHash []byte) ([]Invite, error) {
	if len(emailHash) == 0 {
		return nil, nil
	}
	return q.invites(ctx, `join users ou on ou.id=p.owner_user_id where i.email_hash=$1 and i.declined_at is null
		and ou.status='active' order by i.created_at`, emailHash)
}

func (q Q) Invite(ctx context.Context, id string) (Invite, error) {
	return q.scanInvite(q.q.QueryRow(ctx, `select `+inviteCols+inviteFrom+`where i.id=$1`, id))
}

// DeleteInvite withdraws or answers an invitation. With projectID set, only
// an invitation of that project.
func (q Q) DeleteInvite(ctx context.Context, id, projectID string) (bool, error) {
	sql, args := `delete from project_invites where id=$1`, []any{id}
	if projectID != "" {
		sql, args = sql+` and project_id=$2`, append(args, projectID)
	}
	tag, err := q.q.Exec(ctx, sql, args...)
	return err == nil && tag.RowsAffected() > 0, err
}

// EmailHash is the keyed hash of an address, as invitations store it.
func (q Q) EmailHash(email string) []byte { return q.keys.EmailHash(email) }

// --- the admin's view of the platform ---

// Account is a person as the platform's admin sees them: no content, only
// what running the platform needs.
type Account struct {
	ID, Status           string
	IsAdmin              bool
	CreatedAt            time.Time
	Projects, LiveRuns   int
	PaidMonth, DiskRuns  float64 // dollars their key was charged this month; hours of worker time this month
	LiveShares           int
}

// Accounts lists every account, oldest first.
func (q Q) Accounts(ctx context.Context) ([]Account, error) {
	rows, err := q.q.Query(ctx, `select u.id, u.status, u.is_admin, u.created_at,
		(select count(*) from projects p where p.owner_user_id=u.id)::int,
		(select count(*) from agent_runs r join projects p on p.id=r.project_id
			where r.status in ('queued','running') and r.container_id is not null and coalesce(r.payer_user_id, p.owner_user_id)=u.id)::int,
		(coalesce((select sum(r.cost_usd) from agent_runs r join projects p on p.id=r.project_id
			where not r.payer_gone and coalesce(r.payer_user_id, p.owner_user_id)=u.id and r.created_at >= date_trunc('month', now())),0)
		 + coalesce((select sum(c.cost_usd) from chat_calls c join projects p on p.id=c.project_id
			where not c.payer_gone and coalesce(c.payer_user_id, p.owner_user_id)=u.id and c.created_at >= date_trunc('month', now())),0))::float8,
		coalesce((select sum(extract(epoch from (coalesce(r.finished_at, now()) - r.started_at))) / 3600 from agent_runs r join projects p on p.id=r.project_id
			where r.started_at is not null and r.container_id is not null and coalesce(r.payer_user_id, p.owner_user_id)=u.id
				and r.created_at >= date_trunc('month', now())),0)::float8,
		(select count(*) from artifact_shares s where s.created_by=u.id and s.revoked_at is null and (s.expires_at is null or s.expires_at > now()))::int
		from users u order by u.created_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Account, error) {
		var a Account
		return a, r.Scan(&a.ID, &a.Status, &a.IsAdmin, &a.CreatedAt, &a.Projects, &a.LiveRuns, &a.PaidMonth, &a.DiskRuns, &a.LiveShares)
	})
}

// SetUserStatus suspends or restores an account. Suspending ends its sessions.
func (q Q) SetUserStatus(ctx context.Context, userID, status string) error {
	if _, err := q.q.Exec(ctx, `update users set status=$2 where id=$1`, userID, status); err != nil {
		return err
	}
	if status != "active" {
		_, err := q.q.Exec(ctx, `delete from sessions where user_id=$1`, userID)
		return err
	}
	return nil
}

// SetAdmin makes an account the platform's admin, or an ordinary one.
func (q Q) SetAdmin(ctx context.Context, userID string, admin bool) error {
	_, err := q.q.Exec(ctx, `update users set is_admin=$2 where id=$1`, userID, admin)
	return err
}

// AllShares is everything shared on the platform that still gives access,
// newest first, for the admin.
func (q Q) AllShares(ctx context.Context) ([]Share, error) {
	return q.shares(ctx, `where true`+shareLive+`order by s.created_at desc limit 500`)
}

// OwnedProjectIDs and their tickets, for removing an account's files.
func (q Q) OwnedProjectIDs(ctx context.Context, userID string) ([]string, error) {
	rows, err := q.q.Query(ctx, `select id from projects where owner_user_id=$1`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (q Q) ProjectTicketIDs(ctx context.Context, projectID string) ([]string, error) {
	rows, err := q.q.Query(ctx, `select id from tickets where project_id=$1`, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// DeleteUser removes an account and everything that belongs to it: its
// projects with all they hold, its own agents, its memberships, sessions,
// notifications and shares. What it paid for in other people's projects
// stays there, paid by their owners from now on. Run it in a transaction.
func (q Q) DeleteUser(ctx context.Context, userID string) error {
	for _, sql := range []string{
		`update agent_runs set payer_gone=true where payer_user_id=$1`,
		`update chat_calls set payer_gone=true where payer_user_id=$1`,
		`delete from projects where owner_user_id=$1`,
		`delete from agent_definitions where owner_user_id=$1 and created_by<>'system'`,
		`delete from chat_reads where user_id=$1`,
		`delete from users where id=$1`,
	} {
		if _, err := q.q.Exec(ctx, sql, userID); err != nil {
			return err
		}
	}
	return nil
}
