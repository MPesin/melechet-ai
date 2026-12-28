-- The platform's own sign-in (docs/sign-in.md).

-- An address finds one account at most: it is what a person signs in with.
-- Only a confirmed address is hashed, so only a confirmed one is held.
-- Accounts from the identity provider could share a confirmed address; such
-- an address already matched none of them (ErrAmbiguous), so it becomes
-- unconfirmed on all of them rather than stop the index being made.
update user_profiles set email_hash = null
where email_hash in (select email_hash from user_profiles where email_hash is not null group by email_hash having count(*) > 1);
drop index if exists user_profiles_email_hash;
create unique index user_profiles_email_hash on user_profiles (email_hash) where email_hash is not null;

-- How a person signs in. password_hash is an argon2id string; null for an
-- account made with Google that never chose a password. The authenticator
-- secret is encrypted under a data key of its own. totp_last_step is the
-- last time step a code was accepted for, so no code works twice.
create table user_logins (
    user_id          uuid primary key,
    password_hash    text,
    google_subject   text unique,
    totp_wrapped_key bytea,
    totp_secret_enc  bytea,
    totp_on          boolean not null default false,
    totp_last_step   bigint not null default 0,
    updated_at       timestamptz not null default now()
);

-- One-time codes that stand in for the authenticator, kept as hashes.
create table recovery_codes (
    user_id   uuid not null,
    code_hash bytea not null,
    primary key (user_id, code_hash)
);

-- A link sent by email: to finish creating an account (the account exists
-- only once it is followed), or to choose a new password. Only the token's
-- hash is kept; the address is encrypted, and hashed to count how many
-- emails one address got.
create table email_links (
    token_hash  bytea primary key,
    purpose     text not null check (purpose in ('signup','reset')),
    email_hash  bytea not null,
    user_id     uuid,
    wrapped_key bytea not null,
    email_enc   bytea not null,
    created_at  timestamptz not null default now(),
    expires_at  timestamptz not null
);
create index email_links_email on email_links (email_hash, created_at);
