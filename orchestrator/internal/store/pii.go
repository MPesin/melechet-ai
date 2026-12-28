package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"melechetai/internal/secure"
)

// PII wraps the app_pii database: encrypted profile fields and an audit log
// of every read and write.
type PII struct {
	db   *pgxpool.Pool
	keys *secure.Keys
}

// Profile is a person's name and address. EmailConfirmed says the address
// is proven theirs (they followed a link sent to it, Google vouched for it,
// or the admin set it on the server); only then can the person be
// found by it (invitations, sharing). An unconfirmed address is kept to show
// the person, and matches nothing.
type Profile struct {
	Email, Name    string
	EmailConfirmed bool
}

func OpenPII(ctx context.Context, url string, keys *secure.Keys) (*PII, error) {
	db, err := connect(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := migrate(ctx, db, piiMigrations, "piimigrations"); err != nil {
		return nil, err
	}
	return &PII{db: db, keys: keys}, nil
}

func (p *PII) Close() { p.db.Close() }

func (p *PII) audit(ctx context.Context, actor, userID, action string) error {
	_, err := p.db.Exec(ctx, `insert into pii_audit(actor,user_id,action,fields) values($1,$2,$3,$4)`,
		actor, userID, action, []string{"email", "name"})
	return err
}

// SaveProfile encrypts and stores a user's profile under a fresh data key.
func (p *PII) SaveProfile(ctx context.Context, actor, userID string, profile Profile) error {
	dk, wrapped, err := p.keys.NewDataKey()
	if err != nil {
		return err
	}
	var hash []byte
	if profile.EmailConfirmed {
		hash = p.keys.EmailHash(profile.Email)
	}
	if _, err := p.db.Exec(ctx, `insert into user_profiles(user_id,wrapped_key,email_enc,name_enc,email_hash) values($1,$2,$3,$4,$5)
		on conflict (user_id) do update set wrapped_key=excluded.wrapped_key, email_enc=excluded.email_enc,
		name_enc=excluded.name_enc, email_hash=excluded.email_hash, updated_at=now()`,
		userID, wrapped, dk.Seal(profile.Email), dk.Seal(profile.Name), hash); err != nil {
		return taken(err) // another account has this confirmed address
	}
	return p.audit(ctx, actor, userID, "write")
}

// Profile decrypts a user's profile. The read is audited before data is returned.
func (p *PII) Profile(ctx context.Context, actor, userID string) (Profile, error) {
	var wrapped, email, name []byte
	if err := p.db.QueryRow(ctx, `select wrapped_key,email_enc,name_enc from user_profiles where user_id=$1`, userID).
		Scan(&wrapped, &email, &name); err != nil {
		return Profile{}, notFound(err)
	}
	if err := p.audit(ctx, actor, userID, "read"); err != nil {
		return Profile{}, err
	}
	dk, err := p.keys.UnwrapDataKey(wrapped)
	if err != nil {
		return Profile{}, err
	}
	var out Profile
	if out.Email, err = dk.Open(email); err != nil {
		return Profile{}, err
	}
	if out.Name, err = dk.Open(name); err != nil {
		return Profile{}, err
	}
	return out, nil
}

// EmailHashOf is the keyed hash of a person's own address, to match
// invitations against. It is empty when they have no address.
func (p *PII) EmailHashOf(ctx context.Context, userID string) ([]byte, error) {
	var hash []byte
	err := p.db.QueryRow(ctx, `select email_hash from user_profiles where user_id=$1`, userID).Scan(&hash)
	return hash, notFound(err)
}

// DeleteUser removes a person's profile, API key and how they signed in.
func (p *PII) DeleteUser(ctx context.Context, userID string) error {
	for _, table := range []string{"user_api_keys", "user_logins", "recovery_codes", "email_links"} {
		if _, err := p.db.Exec(ctx, `delete from `+table+` where user_id=$1`, userID); err != nil {
			return err
		}
	}
	if _, err := p.db.Exec(ctx, `delete from user_profiles where user_id=$1`, userID); err != nil {
		return err
	}
	return p.audit(ctx, "delete-account", userID, "write")
}

// ErrAmbiguous is returned when more than one account matches.
var ErrAmbiguous = errors.New("more than one match")

// UserByEmail finds the account with this confirmed email address. An
// address belongs to one account at most (a unique index); ErrAmbiguous is
// kept as a second guard, never a guess: picking one could let a stranger in
// under someone else's address.
func (p *PII) UserByEmail(ctx context.Context, email string) (string, error) {
	hash := p.keys.EmailHash(email)
	if hash == nil {
		return "", ErrNotFound
	}
	rows, err := p.db.Query(ctx, `select user_id from user_profiles where email_hash=$1 limit 2`, hash)
	if err != nil {
		return "", err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	switch {
	case err != nil:
		return "", err
	case len(ids) == 0:
		return "", ErrNotFound
	case len(ids) > 1:
		return "", ErrAmbiguous
	}
	return ids[0], nil
}

// AnyLogin reports whether any account can sign in at all.
func (p *PII) AnyLogin(ctx context.Context) (bool, error) {
	var ok bool
	err := p.db.QueryRow(ctx, `select exists(select 1 from user_logins where password_hash is not null or google_subject is not null)`).Scan(&ok)
	return ok, err
}
