package store

import (
	"context"
	"time"
)

// APIKey is what may be known about a person's API key for one provider
// without reading the key itself.
type APIKey struct {
	UserID, Provider, Last4, Status, LastError string
	CheckedAt, UpdatedAt                       time.Time
}

func (p *PII) auditKey(ctx context.Context, actor, userID, provider, action string) error {
	_, err := p.db.Exec(ctx, `insert into pii_audit(actor,user_id,action,fields) values($1,$2,$3,$4)`,
		actor, userID, action, []string{"api_key:" + provider})
	return err
}

// SaveAPIKey encrypts and stores a person's key, replacing any earlier one.
// The key is sealed with a fresh data key that the master key wraps.
func (p *PII) SaveAPIKey(ctx context.Context, actor, userID, provider, key string) error {
	dk, wrapped, err := p.keys.NewDataKey()
	if err != nil {
		return err
	}
	last4 := key
	if len(last4) > 4 {
		last4 = last4[len(last4)-4:]
	}
	if _, err := p.db.Exec(ctx, `insert into user_api_keys(user_id,provider,wrapped_key,key_enc,last4) values($1,$2,$3,$4,$5)
		on conflict (user_id,provider) do update set wrapped_key=excluded.wrapped_key, key_enc=excluded.key_enc, last4=excluded.last4,
		status='valid', last_error='', checked_at=now(), updated_at=now()`, userID, provider, wrapped, dk.Seal(key), last4); err != nil {
		return err
	}
	return p.auditKey(ctx, actor, userID, provider, "write")
}

// APIKeys says which keys a person has, by provider, and how each stands. It
// does not read the keys.
func (p *PII) APIKeys(ctx context.Context, userID string) (map[string]APIKey, error) {
	rows, err := p.db.Query(ctx, `select provider, last4, status, last_error, checked_at, updated_at from user_api_keys where user_id=$1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]APIKey{}
	for rows.Next() {
		k := APIKey{UserID: userID}
		if err := rows.Scan(&k.Provider, &k.Last4, &k.Status, &k.LastError, &k.CheckedAt, &k.UpdatedAt); err != nil {
			return nil, err
		}
		out[k.Provider] = k
	}
	return out, rows.Err()
}

// APIKeyInfo is how a person's key for one provider stands. It is
// ErrNotFound when they have none.
func (p *PII) APIKeyInfo(ctx context.Context, userID, provider string) (APIKey, error) {
	keys, err := p.APIKeys(ctx, userID)
	if err != nil {
		return APIKey{}, err
	}
	k, ok := keys[provider]
	if !ok {
		return APIKey{}, ErrNotFound
	}
	return k, nil
}

// APIKeySecret decrypts a person's key. The read is audited first.
func (p *PII) APIKeySecret(ctx context.Context, actor, userID, provider string) (string, error) {
	var wrapped, enc []byte
	if err := p.db.QueryRow(ctx, `select wrapped_key, key_enc from user_api_keys where user_id=$1 and provider=$2`, userID, provider).Scan(&wrapped, &enc); err != nil {
		return "", notFound(err)
	}
	if err := p.auditKey(ctx, actor, userID, provider, "read"); err != nil {
		return "", err
	}
	dk, err := p.keys.UnwrapDataKey(wrapped)
	if err != nil {
		return "", err
	}
	return dk.Open(enc)
}

// SetAPIKeyStatus records how a key stands after its provider answered a
// request made with it. It reports whether the status changed.
func (p *PII) SetAPIKeyStatus(ctx context.Context, userID, provider, status, lastError string) (bool, error) {
	tag, err := p.db.Exec(ctx, `update user_api_keys set status=$3, last_error=$4, checked_at=now() where user_id=$1 and provider=$2 and status<>$3`,
		userID, provider, status, lastError)
	return err == nil && tag.RowsAffected() > 0, err
}

func (p *PII) DeleteAPIKey(ctx context.Context, actor, userID, provider string) error {
	if _, err := p.db.Exec(ctx, `delete from user_api_keys where user_id=$1 and provider=$2`, userID, provider); err != nil {
		return err
	}
	return p.auditKey(ctx, actor, userID, provider, "write")
}
