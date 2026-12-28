-- A person's own Anthropic API key. The key is encrypted with a data key of
-- its own, wrapped by the master key. Only its last four characters and its
-- standing are readable without decrypting it.
create table user_api_keys (
    user_id     uuid primary key,
    wrapped_key bytea not null,
    key_enc     bytea not null,
    last4       text not null,
    status      text not null default 'valid' check (status in ('valid','invalid','out_of_credit')),
    last_error  text not null default '',
    checked_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now()
);
