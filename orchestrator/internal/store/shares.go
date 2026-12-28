package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Share is one artifact made available outside its project: to a named
// person (Mode "user") or to anyone holding a link (Mode "link").
type Share struct {
	ID, ProjectID, ProjectName, CreatedBy string
	TicketID                              *string
	TicketNumber                          *int
	Kind, Name, CommitSHA, Mode           string
	GranteeUserID                         *string
	CreatedAt                             time.Time
	ExpiresAt, RevokedAt                  *time.Time
}

// Live reports whether the share still gives access.
func (s Share) Live() bool {
	return s.RevokedAt == nil && (s.ExpiresAt == nil || s.ExpiresAt.After(time.Now()))
}

const shareCols = `s.id, s.project_id, p.name, s.created_by, s.ticket_id, (select t.number from tickets t where t.id=s.ticket_id), s.kind, s.name, s.commit_sha, s.mode, s.grantee_user_id, s.created_at, s.expires_at, s.revoked_at`
const shareFrom = ` from artifact_shares s join projects p on p.id=s.project_id `

func scanShare(r pgx.Row) (Share, error) {
	var s Share
	err := r.Scan(&s.ID, &s.ProjectID, &s.ProjectName, &s.CreatedBy, &s.TicketID, &s.TicketNumber, &s.Kind, &s.Name, &s.CommitSHA, &s.Mode, &s.GranteeUserID,
		&s.CreatedAt, &s.ExpiresAt, &s.RevokedAt)
	return s, notFound(err)
}

func (q Q) shares(ctx context.Context, where string, args ...any) ([]Share, error) {
	rows, err := q.q.Query(ctx, `select `+shareCols+shareFrom+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Share, error) { return scanShare(r) })
}

// ArtifactRef is what a share is made from.
type ArtifactRef struct {
	ProjectID, Kind, Name, Content string
	TicketID                       *string
}

// ArtifactRef returns an artifact's project, kind, name and stored text.
func (q Q) ArtifactRef(ctx context.Context, id string) (ArtifactRef, error) {
	var a ArtifactRef
	err := q.q.QueryRow(ctx, `select project_id, kind, name, content, ticket_id from artifacts where id=$1`, id).
		Scan(&a.ProjectID, &a.Kind, &a.Name, &a.Content, &a.TicketID)
	return a, notFound(err)
}

// WorksWith reports whether a person is in one of the projects an owner owns.
func (q Q) WorksWith(ctx context.Context, ownerID, userID string) (bool, error) {
	var yes bool
	err := q.q.QueryRow(ctx, `select exists(select 1 from project_members m join projects p on p.id=m.project_id
		where p.owner_user_id=$1 and m.user_id=$2)`, ownerID, userID).Scan(&yes)
	return yes, err
}

// NewShare is a share to store: Content for text, CommitSHA for a file that
// is not text.
type NewShare struct {
	ProjectID, CreatedBy, Kind, Name, CommitSHA, Mode string
	TicketID                                          *string
	Content                                           *string
	GranteeUserID                                     *string
	TokenHash                                         []byte
	ExpiresAt                                         *time.Time
}

func (q Q) AddShare(ctx context.Context, n NewShare) (Share, error) {
	var enc []byte
	if n.Content != nil {
		enc = q.keys.SealTranscript([]byte(*n.Content))
	}
	var id string
	err := q.q.QueryRow(ctx, `insert into artifact_shares(project_id,created_by,kind,name,commit_sha,content_enc,mode,grantee_user_id,token_hash,expires_at,ticket_id)
		values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) returning id`,
		n.ProjectID, n.CreatedBy, n.Kind, n.Name, n.CommitSHA, enc, n.Mode, n.GranteeUserID, n.TokenHash, n.ExpiresAt, n.TicketID).Scan(&id)
	if err != nil {
		return Share{}, err
	}
	return q.Share(ctx, id)
}

func (q Q) Share(ctx context.Context, id string) (Share, error) {
	return scanShare(q.q.QueryRow(ctx, `select `+shareCols+shareFrom+`where s.id=$1`, id))
}

// ShareByToken finds a link share by the hash of its token.
func (q Q) ShareByToken(ctx context.Context, tokenHash []byte) (Share, error) {
	return scanShare(q.q.QueryRow(ctx, `select `+shareCols+shareFrom+`where s.token_hash=$1`, tokenHash))
}

const shareLive = ` and s.revoked_at is null and (s.expires_at is null or s.expires_at > now()) `

// ArtifactShares are the shares of one artifact that still give access,
// newest first. The ticket is part of what names an artifact: a file's row
// is replaced when it changes, and every ticket has documents of the same
// names.
func (q Q) ArtifactShares(ctx context.Context, a ArtifactRef) ([]Share, error) {
	return q.shares(ctx, `where s.project_id=$1 and s.kind=$2 and s.name=$3 and s.ticket_id is not distinct from $4`+shareLive+
		`order by s.created_at desc`, a.ProjectID, a.Kind, a.Name, a.TicketID)
}

// ProjectShares is everything a project shares now, newest first: also what
// can no longer be reached from its artifact.
func (q Q) ProjectShares(ctx context.Context, projectID string) ([]Share, error) {
	return q.shares(ctx, `where s.project_id=$1`+shareLive+`order by s.created_at desc`, projectID)
}

// ShareWith finds the share of this artifact with this person that still
// gives access.
func (q Q) ShareWith(ctx context.Context, a ArtifactRef, granteeID string) (Share, error) {
	return scanShare(q.q.QueryRow(ctx, `select `+shareCols+shareFrom+`where s.project_id=$1 and s.kind=$2 and s.name=$3
		and s.ticket_id is not distinct from $4 and s.grantee_user_id=$5`+shareLive+`limit 1`,
		a.ProjectID, a.Kind, a.Name, a.TicketID, granteeID))
}

// SharedLately reports whether this project shared anything with this person
// in the last day, stopped since or not. It decides whether to notify them.
func (q Q) SharedLately(ctx context.Context, projectID, granteeID string) (bool, error) {
	var yes bool
	err := q.q.QueryRow(ctx, `select exists(select 1 from artifact_shares where project_id=$1 and grantee_user_id=$2
		and created_at > now() - interval '1 day')`, projectID, granteeID).Scan(&yes)
	return yes, err
}

// PruneShares deletes a project's shares that stopped giving access more
// than a month ago.
func (q Q) PruneShares(ctx context.Context, projectID string) error {
	_, err := q.q.Exec(ctx, `delete from artifact_shares where project_id=$1
		and (revoked_at < now() - interval '30 days' or expires_at < now() - interval '30 days')`, projectID)
	return err
}

// SharedWith are the shares a person may open, newest first.
func (q Q) SharedWith(ctx context.Context, userID string) ([]Share, error) {
	return q.shares(ctx, `where s.mode='user' and s.grantee_user_id=$1 and s.revoked_at is null
		and (s.expires_at is null or s.expires_at > now()) order by s.created_at desc`, userID)
}

// LiveShares counts a project's shares that still give access.
func (q Q) LiveShares(ctx context.Context, projectID string) (int, error) {
	var n int
	err := q.q.QueryRow(ctx, `select count(*) from artifact_shares where project_id=$1 and revoked_at is null
		and (expires_at is null or expires_at > now())`, projectID).Scan(&n)
	return n, err
}

// RevokeShare ends a share. It reports whether it was still giving access.
func (q Q) RevokeShare(ctx context.Context, id string) (bool, error) {
	// The copy of the text goes with it: what is no longer shared is no longer kept.
	tag, err := q.q.Exec(ctx, `update artifact_shares set revoked_at=now(), content_enc=null where id=$1 and revoked_at is null`, id)
	return err == nil && tag.RowsAffected() > 0, err
}

// ShareContent is the stored text of a shared working document.
func (q Q) ShareContent(ctx context.Context, id string) (string, error) {
	var enc []byte
	if err := q.q.QueryRow(ctx, `select content_enc from artifact_shares where id=$1`, id).Scan(&enc); err != nil {
		return "", notFound(err)
	}
	if enc == nil {
		return "", ErrNotFound
	}
	plain, err := q.keys.OpenTranscript(enc)
	return string(plain), err
}
