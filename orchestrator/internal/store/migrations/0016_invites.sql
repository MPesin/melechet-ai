-- A person joins a project by accepting an invitation, not by being added.
-- The owner invites an email address; whoever signs in with that address
-- sees the invitation and decides. The owner learns nothing from inviting:
-- the invitation looks the same whether or not an account uses the address.
-- The address is kept as a keyed hash to match on, and encrypted to show it
-- back to the owner who typed it.
create table project_invites (
    id         uuid primary key default gen_random_uuid(),
    project_id uuid not null references projects(id) on delete cascade,
    email_hash bytea not null,
    email_enc  bytea not null,
    invited_by uuid not null references users(id) on delete cascade,
    created_at timestamptz not null default now(),
    unique (project_id, email_hash)
);
create index project_invites_email on project_invites (email_hash);

-- An invitation that was declined stays, hidden from the person who declined
-- it: if it vanished, the owner would learn that an account uses the address.
alter table project_invites add column declined_at timestamptz;

-- When an account is deleted, what its key was charged must not turn into
-- someone else's spending. payer_user_id becomes null then, which otherwise
-- reads as "the project's owner"; this marks those rows as nobody's.
alter table agent_runs add column payer_gone boolean not null default false;
alter table chat_calls add column payer_gone boolean not null default false;
