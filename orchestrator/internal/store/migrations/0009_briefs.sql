-- A brief is the customer's idea or specification for work larger than one
-- ticket: written text and uploaded files. The manager proposes tickets from
-- it (a breakdown), the customer reviews them, and the engine opens each
-- approved proposal as a ticket once the ones it comes after are done.
create table briefs (
    id         uuid primary key default gen_random_uuid(),
    project_id uuid not null references projects(id) on delete cascade,
    title      text not null default '',
    -- The text is sensitive like chat: encrypted by the application.
    body_enc   bytea not null,
    status     text not null default 'drafting' check (status in ('drafting','review','approved','failed')),
    summary    text not null default '',
    questions  jsonb not null default '[]',
    uncovered  jsonb not null default '[]',
    feedback   text,
    error      text,
    attempt    integer not null default 0,
    -- Tickets from this brief that may be open at once.
    max_open   integer not null default 2 check (max_open between 1 and 10),
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now()
);
create index briefs_project on briefs (project_id, created_at);

create table brief_files (
    id          uuid primary key default gen_random_uuid(),
    brief_id    uuid not null references briefs(id) on delete cascade,
    name        text not null,
    media_type  text not null,
    size        integer not null,
    content_enc bytea not null,
    created_at  timestamptz not null default now()
);

-- One proposed ticket. "after" holds the keys of proposals of the same brief
-- whose tickets must be done before this one opens.
create table proposals (
    id        uuid primary key default gen_random_uuid(),
    brief_id  uuid not null references briefs(id) on delete cascade,
    key       text not null,
    position  integer not null,
    title     text not null,
    request   text not null,
    source    text not null default '',
    after     text[] not null default '{}',
    status    text not null default 'proposed' check (status in ('proposed','dropped','opened')),
    ticket_id uuid references tickets(id) on delete set null,
    opened_at timestamptz,
    unique (brief_id, key)
);

alter table tickets add column proposal_id uuid references proposals(id) on delete set null;
