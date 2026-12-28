package store

import (
	"context"
	"time"
)

// CodeToken is what a person's git client signs in with for one project.
type CodeToken struct {
	ProjectID, UserID string
	Role              string // the person's role in the project now
	Active            bool   // false while the account is suspended
	CreatedAt         time.Time
	LastUsedAt        *time.Time
}

const codeTokenFrom = `select c.project_id, c.user_id, m.role, u.status='active', c.created_at, c.last_used_at
	from code_tokens c join project_members m on m.project_id=c.project_id and m.user_id=c.user_id join users u on u.id=c.user_id `

func (q Q) codeToken(ctx context.Context, where string, args ...any) (CodeToken, error) {
	var t CodeToken
	err := q.q.QueryRow(ctx, codeTokenFrom+where, args...).Scan(&t.ProjectID, &t.UserID, &t.Role, &t.Active, &t.CreatedAt, &t.LastUsedAt)
	return t, notFound(err)
}

// CodeToken is a person's token for a project, if they have one.
func (q Q) CodeToken(ctx context.Context, projectID, userID string) (CodeToken, error) {
	return q.codeToken(ctx, `where c.project_id=$1 and c.user_id=$2`, projectID, userID)
}

// UseCodeToken finds a token by its hash and notes that it was used.
func (q Q) UseCodeToken(ctx context.Context, hash []byte) (CodeToken, error) {
	t, err := q.codeToken(ctx, `where c.token_hash=$1`, hash)
	if err == nil && (t.LastUsedAt == nil || time.Since(*t.LastUsedAt) > time.Minute) {
		_, err = q.q.Exec(ctx, `update code_tokens set last_used_at=now() where token_hash=$1`, hash)
	}
	return t, err
}

// SetCodeToken stores a new token, in place of any the person had.
func (q Q) SetCodeToken(ctx context.Context, projectID, userID string, hash []byte) error {
	_, err := q.q.Exec(ctx, `insert into code_tokens(project_id,user_id,token_hash) values($1,$2,$3)
		on conflict (project_id,user_id) do update set token_hash=$3, created_at=now(), last_used_at=null`, projectID, userID, hash)
	return err
}

func (q Q) DeleteCodeToken(ctx context.Context, projectID, userID string) error {
	_, err := q.q.Exec(ctx, `delete from code_tokens where project_id=$1 and user_id=$2`, projectID, userID)
	return err
}

// HasTickets reports whether any ticket was ever made in a project.
func (q Q) HasTickets(ctx context.Context, projectID string) (bool, error) {
	var yes bool
	err := q.q.QueryRow(ctx, `select exists(select 1 from tickets where project_id=$1)`, projectID).Scan(&yes)
	return yes, err
}
