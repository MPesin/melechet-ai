-- Profile fields are encrypted per field (AES-256-GCM) with a per-user data
-- key, which is itself wrapped by the master key held outside the database.
create table user_profiles (
    user_id     uuid primary key,
    wrapped_key bytea not null,
    email_enc   bytea not null,
    name_enc    bytea not null,
    updated_at  timestamptz not null default now()
);

create table pii_audit (
    id      bigserial primary key,
    at      timestamptz not null default now(),
    actor   text not null,
    user_id uuid not null,
    action  text not null check (action in ('read','write')),
    fields  text[] not null
);
