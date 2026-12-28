package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Login is how one person signs in (docs/sign-in.md). The authenticator
// secret is only ever decrypted by TOTPSecret.
type Login struct {
	UserID        string
	PasswordHash  string // empty when the account has no password
	GoogleSubject string
	TOTPOn        bool
	TOTPPending   bool // a secret was made but not confirmed with a code
	TOTPLastStep  int64
}

// ErrTaken is returned when an address or a Google account is already
// someone's.
var ErrTaken = errors.New("already in use")

func taken(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return ErrTaken
	}
	return err
}

// Login is a person's sign-in record. An account without a row (no way to
// sign in set yet) has the empty record, which is not an error.
func (p *PII) Login(ctx context.Context, userID string) (Login, error) {
	l := Login{UserID: userID}
	var pw, google *string
	err := p.db.QueryRow(ctx, `select password_hash, google_subject, totp_on, totp_secret_enc is not null and not totp_on, totp_last_step
		from user_logins where user_id=$1`, userID).Scan(&pw, &google, &l.TOTPOn, &l.TOTPPending, &l.TOTPLastStep)
	if pw != nil {
		l.PasswordHash = *pw
	}
	if google != nil {
		l.GoogleSubject = *google
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Login{UserID: userID}, nil
	}
	return l, err
}

// UserByGoogle is the account a Google account is connected to.
func (p *PII) UserByGoogle(ctx context.Context, subject string) (string, error) {
	var id string
	err := p.db.QueryRow(ctx, `select user_id from user_logins where google_subject=$1`, subject).Scan(&id)
	return id, notFound(err)
}

// SetPasswordHash replaces a person's password.
func (p *PII) SetPasswordHash(ctx context.Context, userID, hash string) error {
	_, err := p.db.Exec(ctx, `insert into user_logins(user_id, password_hash) values($1,$2)
		on conflict (user_id) do update set password_hash=excluded.password_hash, updated_at=now()`, userID, hash)
	return err
}

// ConnectGoogle connects a Google account, with its address, to a person.
// ErrTaken when that Google account is already connected to someone else.
func (p *PII) ConnectGoogle(ctx context.Context, userID, subject, email string) error {
	dk, wrapped, err := p.keys.NewDataKey()
	if err != nil {
		return err
	}
	_, err = p.db.Exec(ctx, `insert into user_logins(user_id, google_subject, google_wrapped_key, google_email_enc) values($1,$2,$3,$4)
		on conflict (user_id) do update set google_subject=excluded.google_subject, google_wrapped_key=excluded.google_wrapped_key,
			google_email_enc=excluded.google_email_enc, updated_at=now()`, userID, subject, wrapped, dk.Seal(email))
	return taken(err)
}

// DisconnectGoogle forgets the Google account a person connected.
func (p *PII) DisconnectGoogle(ctx context.Context, userID string) error {
	_, err := p.db.Exec(ctx, `update user_logins set google_subject=null, google_wrapped_key=null, google_email_enc=null, updated_at=now()
		where user_id=$1`, userID)
	return err
}

// SignInSummary is how a person signs in, for Settings, in one query: their
// login, their connected Google account's address (decrypted; empty when
// none, or connected before the address was kept) and how many recovery codes
// they have left.
func (p *PII) SignInSummary(ctx context.Context, userID string) (l Login, googleEmail string, codesLeft int, err error) {
	l = Login{UserID: userID}
	var pw, google *string
	var wrapped, enc []byte
	err = p.db.QueryRow(ctx, `select l.password_hash, l.google_subject, coalesce(l.totp_on, false),
			coalesce(l.totp_secret_enc is not null and not l.totp_on, false), coalesce(l.totp_last_step, 0),
			l.google_wrapped_key, l.google_email_enc,
			(select count(*) from recovery_codes where user_id=$1)
		from (select $1::uuid as id) me left join user_logins l on l.user_id = me.id`, userID).
		Scan(&pw, &google, &l.TOTPOn, &l.TOTPPending, &l.TOTPLastStep, &wrapped, &enc, &codesLeft)
	if err != nil {
		return l, "", 0, err
	}
	if pw != nil {
		l.PasswordHash = *pw
	}
	if google != nil {
		l.GoogleSubject = *google
	}
	if enc != nil {
		dk, err := p.keys.UnwrapDataKey(wrapped)
		if err != nil {
			return l, "", 0, err
		}
		if googleEmail, err = dk.Open(enc); err != nil {
			return l, "", 0, err
		}
	}
	return l, googleEmail, codesLeft, nil
}

// StartTOTP keeps a new authenticator secret, not yet on. It replaces one
// that was never confirmed; it does nothing while two-factor is on.
func (p *PII) StartTOTP(ctx context.Context, userID, secret string) error {
	dk, wrapped, err := p.keys.NewDataKey()
	if err != nil {
		return err
	}
	tag, err := p.db.Exec(ctx, `insert into user_logins(user_id, totp_wrapped_key, totp_secret_enc) values($1,$2,$3)
		on conflict (user_id) do update set totp_wrapped_key=excluded.totp_wrapped_key, totp_secret_enc=excluded.totp_secret_enc,
			totp_last_step=0, updated_at=now()
		where not user_logins.totp_on`, userID, wrapped, dk.Seal(secret))
	if err == nil && tag.RowsAffected() == 0 {
		return ErrTaken
	}
	return err
}

// TOTPSecret decrypts a person's authenticator secret, on or pending, and
// gives the last step a code was accepted for. ErrNotFound when there is none.
func (p *PII) TOTPSecret(ctx context.Context, userID string) (secret string, lastStep int64, err error) {
	var wrapped, enc []byte
	if err := p.db.QueryRow(ctx, `select totp_wrapped_key, totp_secret_enc, totp_last_step from user_logins
		where user_id=$1 and totp_secret_enc is not null`, userID).Scan(&wrapped, &enc, &lastStep); err != nil {
		return "", 0, notFound(err)
	}
	dk, err := p.keys.UnwrapDataKey(wrapped)
	if err != nil {
		return "", 0, err
	}
	secret, err = dk.Open(enc)
	return secret, lastStep, err
}

// UseTOTPStep records that a code for step was accepted. It fails when a
// code for that step or a later one was already accepted, so two requests
// racing with one code cannot both pass.
func (p *PII) UseTOTPStep(ctx context.Context, userID string, step int64) (bool, error) {
	tag, err := p.db.Exec(ctx, `update user_logins set totp_last_step=$2 where user_id=$1 and totp_last_step < $2`, userID, step)
	return err == nil && tag.RowsAffected() == 1, err
}

// EnableTOTP turns two-factor on with the pending secret and replaces the
// recovery codes.
func (p *PII) EnableTOTP(ctx context.Context, userID string, codeHashes [][]byte) error {
	return p.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `update user_logins set totp_on=true, updated_at=now() where user_id=$1 and totp_secret_enc is not null`, userID); err != nil {
			return err
		}
		return replaceCodes(ctx, tx, userID, codeHashes)
	})
}

// DisableTOTP turns two-factor off and forgets the secret and the codes.
func (p *PII) DisableTOTP(ctx context.Context, userID string) error {
	return p.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `update user_logins set totp_on=false, totp_wrapped_key=null, totp_secret_enc=null, totp_last_step=0,
			updated_at=now() where user_id=$1`, userID); err != nil {
			return err
		}
		return replaceCodes(ctx, tx, userID, nil)
	})
}

// ReplaceRecoveryCodes stores new recovery codes in place of the old ones.
func (p *PII) ReplaceRecoveryCodes(ctx context.Context, userID string, codeHashes [][]byte) error {
	return p.tx(ctx, func(tx pgx.Tx) error { return replaceCodes(ctx, tx, userID, codeHashes) })
}

func replaceCodes(ctx context.Context, tx pgx.Tx, userID string, hashes [][]byte) error {
	if _, err := tx.Exec(ctx, `delete from recovery_codes where user_id=$1`, userID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `insert into recovery_codes(user_id, code_hash) select $1, unnest($2::bytea[])`, userID, hashes)
	return err
}

// UseRecoveryCode spends a recovery code. It reports whether the code was one.
func (p *PII) UseRecoveryCode(ctx context.Context, userID string, codeHash []byte) (bool, error) {
	tag, err := p.db.Exec(ctx, `delete from recovery_codes where user_id=$1 and code_hash=$2`, userID, codeHash)
	return err == nil && tag.RowsAffected() == 1, err
}

func (p *PII) tx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// --- links sent by email ---

// EmailLink is a link that was sent: to finish creating an account
// (Purpose "signup") or to choose a new password ("reset", with UserID).
type EmailLink struct {
	Purpose, Email, UserID string
}

// EmailsSentTo counts the links sent to an address since a moment.
func (p *PII) EmailsSentTo(ctx context.Context, email string, since time.Time) (int, error) {
	var n int
	err := p.db.QueryRow(ctx, `select count(*) from email_links where email_hash=$1 and created_at > $2`, p.keys.EmailHash(email), since).Scan(&n)
	return n, err
}

// SaveEmailLink keeps a link's token hash until it is used or expires.
func (p *PII) SaveEmailLink(ctx context.Context, tokenHash []byte, link EmailLink, ttl time.Duration) error {
	dk, wrapped, err := p.keys.NewDataKey()
	if err != nil {
		return err
	}
	var uid *string
	if link.UserID != "" {
		uid = &link.UserID
	}
	_, err = p.db.Exec(ctx, `insert into email_links(token_hash,purpose,email_hash,user_id,wrapped_key,email_enc,expires_at)
		values($1,$2,$3,$4,$5,$6,$7)`, tokenHash, link.Purpose, p.keys.EmailHash(link.Email), uid, wrapped, dk.Seal(link.Email), time.Now().Add(ttl))
	return err
}

// EmailLinkFor reads a link that has not expired.
func (p *PII) EmailLinkFor(ctx context.Context, tokenHash []byte) (EmailLink, error) {
	var l EmailLink
	var uid *string
	var wrapped, enc []byte
	if err := p.db.QueryRow(ctx, `select purpose, user_id, wrapped_key, email_enc from email_links where token_hash=$1 and expires_at > now()`,
		tokenHash).Scan(&l.Purpose, &uid, &wrapped, &enc); err != nil {
		return l, notFound(err)
	}
	if uid != nil {
		l.UserID = *uid
	}
	dk, err := p.keys.UnwrapDataKey(wrapped)
	if err != nil {
		return l, err
	}
	l.Email, err = dk.Open(enc)
	return l, err
}

// UseEmailLink deletes a link. It reports whether it was still there, so a
// link followed twice at once works only once.
func (p *PII) UseEmailLink(ctx context.Context, tokenHash []byte) (bool, error) {
	tag, err := p.db.Exec(ctx, `delete from email_links where token_hash=$1 and expires_at > now()`, tokenHash)
	return err == nil && tag.RowsAffected() == 1, err
}

// ForgetEmailLinks deletes the other links that would set this person's
// password.
func (p *PII) ForgetEmailLinks(ctx context.Context, userID string) error {
	_, err := p.db.Exec(ctx, `delete from email_links where user_id=$1 and purpose='reset'`, userID)
	return err
}

// DeleteExpiredEmailLinks deletes links that expired long enough ago to no
// longer count toward the per-address limit (an hour).
func (p *PII) DeleteExpiredEmailLinks(ctx context.Context) error {
	_, err := p.db.Exec(ctx, `delete from email_links where expires_at < now() - interval '1 day'`)
	return err
}
