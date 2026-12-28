create table users (
    id           uuid primary key default gen_random_uuid(),
    oidc_subject text not null unique,
    created_at   timestamptz not null default now()
);

create table sessions (
    token_hash bytea primary key,
    user_id    uuid not null references users(id) on delete cascade,
    created_at timestamptz not null default now(),
    expires_at timestamptz not null
);

create table settings (
    key   text primary key,
    value text not null
);

create table projects (
    id           uuid primary key default gen_random_uuid(),
    name         text not null,
    slug         text not null unique,
    description  text not null default '',
    test_command text not null default '',
    budget_usd   numeric(12,2) not null default 20,
    created_at   timestamptz not null default now()
);

create table project_memory (
    id         uuid primary key default gen_random_uuid(),
    project_id uuid not null references projects(id) on delete cascade,
    body       text not null,
    source     text not null check (source in ('user','agent')),
    created_at timestamptz not null default now()
);

create table agent_definitions (
    slug               text primary key,
    name               text not null,
    purpose            text not null,
    owner_user_id      uuid references users(id),
    role               text not null check (role in ('intake','planner','agent_creator','implementer','reviewer','integrator','reporter')),
    skills             text[] not null default '{}',
    provider           text not null default 'claude' check (provider in ('claude','codex','fake')),
    model              text not null,
    instructions       text not null,
    tools              text[] not null default '{}',
    image              text not null default '',
    stage              text not null default 'production' check (stage in ('provisioning','testing','production','review','retired')),
    approved_at        timestamptz,
    retired_at         timestamptz,
    retire_reason      text,
    last_reviewed_at   timestamptz not null default now(),
    created_by         text not null default 'system' check (created_by in ('system','agent_creator','user')),
    created_for_ticket uuid,
    created_at         timestamptz not null default now()
);

create table tickets (
    id            uuid primary key default gen_random_uuid(),
    project_id    uuid not null references projects(id) on delete cascade,
    number        integer not null,
    title         text not null default '',
    request       text not null,
    status        text not null default 'intake' check (status in ('intake','story_review','planning','agent_review','plan_review','in_progress','acceptance','done','failed','cancelled')),
    story         jsonb,
    plan_summary  text,
    feedback      text,
    needs_plan    boolean not null default true,
    needed_agents jsonb,
    attempt       integer not null default 0,
    failed_from   text,
    paused_reason text,
    error         text,
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now(),
    unique (project_id, number)
);
create index tickets_active on tickets (status) where status in ('intake','planning','in_progress');

create table tasks (
    id             uuid primary key default gen_random_uuid(),
    ticket_id      uuid not null references tickets(id) on delete cascade,
    key            text not null,
    title          text not null,
    description    text not null,
    skill          text not null default '',
    agent_slug     text not null default '',
    model_tier     text not null default 'sonnet' check (model_tier in ('opus','sonnet','haiku')),
    acceptance     text not null default '',
    status         text not null default 'pending' check (status in ('pending','ready','implementing','reviewing','integrating','done','failed','cancelled')),
    depends_on     text[] not null default '{}',
    attempt        integer not null default 0,
    review_rounds  integer not null default 0,
    feedback       text,
    branch         text not null default '',
    head_sha       text not null default '',
    result_summary text,
    created_at     timestamptz not null default now(),
    updated_at     timestamptz not null default now(),
    unique (ticket_id, key)
);

create table agent_runs (
    id                 uuid primary key default gen_random_uuid(),
    project_id         uuid not null references projects(id) on delete cascade,
    ticket_id          uuid not null references tickets(id) on delete cascade,
    task_id            uuid references tasks(id) on delete cascade,
    agent_slug         text not null,
    purpose            text not null,
    provider           text not null,
    model              text not null,
    status             text not null default 'queued' check (status in ('queued','running','succeeded','failed','cancelled','stuck')),
    container_id       text,
    token_hash         bytea,
    workdir            text not null default '',
    result             text,
    output             jsonb,
    error              text,
    input_tokens       bigint not null default 0,
    output_tokens      bigint not null default 0,
    cache_read_tokens  bigint not null default 0,
    cache_write_tokens bigint not null default 0,
    cost_usd           numeric(14,6) not null default 0,
    turns              integer not null default 0,
    messages_sent      integer not null default 0,
    detect_seconds     double precision,
    heartbeat_at       timestamptz,
    created_at         timestamptz not null default now(),
    started_at         timestamptz,
    finished_at        timestamptz
);
create index agent_runs_ticket on agent_runs (ticket_id, created_at);
create index agent_runs_live on agent_runs (status) where status in ('queued','running');
create unique index agent_runs_token on agent_runs (token_hash) where token_hash is not null;

-- Transcripts are sensitive: the payload is encrypted by the application.
create table run_events (
    id          bigserial primary key,
    run_id      uuid not null references agent_runs(id) on delete cascade,
    seq         integer not null,
    ts          timestamptz not null,
    type        text not null,
    payload_enc bytea not null,
    unique (run_id, seq)
);

create table messages (
    id             uuid primary key default gen_random_uuid(),
    ticket_id      uuid not null references tickets(id) on delete cascade,
    author_kind    text not null check (author_kind in ('user','agent','system')),
    author         text not null,
    recipient      text,
    body_enc       bytea not null,
    reconstruction boolean not null default false,
    run_id         uuid references agent_runs(id) on delete set null,
    read_at        timestamptz,
    created_at     timestamptz not null default now()
);
create index messages_ticket on messages (ticket_id, created_at);

create table decisions (
    id           uuid primary key default gen_random_uuid(),
    ticket_id    uuid not null references tickets(id) on delete cascade,
    task_id      uuid references tasks(id) on delete set null,
    run_id       uuid references agent_runs(id) on delete set null,
    agent_slug   text not null,
    title        text not null,
    decision     text not null,
    rationale    text not null,
    alternatives text,
    created_at   timestamptz not null default now()
);

create table artifacts (
    id         uuid primary key default gen_random_uuid(),
    ticket_id  uuid not null references tickets(id) on delete cascade,
    task_id    uuid references tasks(id) on delete set null,
    run_id     uuid references agent_runs(id) on delete set null,
    kind       text not null,
    name       text not null,
    content    text not null,
    created_at timestamptz not null default now()
);

create table notifications (
    id         uuid primary key default gen_random_uuid(),
    user_id    uuid references users(id) on delete cascade,
    ticket_id  uuid references tickets(id) on delete cascade,
    kind       text not null,
    title      text not null,
    body       text not null,
    read_at    timestamptz,
    created_at timestamptz not null default now()
);

create table push_subscriptions (
    id         uuid primary key default gen_random_uuid(),
    user_id    uuid not null references users(id) on delete cascade,
    channel    text not null default 'webpush',
    endpoint   text not null unique,
    data       jsonb not null,
    created_at timestamptz not null default now()
);

-- Things the fleet manager did or noticed (orphan reaped, stuck run, alert).
create table fleet_events (
    id         bigserial primary key,
    kind       text not null,
    detail     text not null default '',
    created_at timestamptz not null default now()
);
