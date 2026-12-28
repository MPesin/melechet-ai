-- A schedule starts something at set times: a reminder (a notification), a
-- briefing (one agent writes a short update) or work (a ticket). Every start
-- time is one row in schedule_runs whether or not anything came of it, so the
-- history also explains what did not run. The unique key on
-- (schedule_id, scheduled_for) is what makes a start happen exactly once.
create table schedules (
    id                   uuid primary key default gen_random_uuid(),
    project_id           uuid not null references projects(id) on delete cascade,  -- where it lives and reports
    all_projects         boolean not null default false,  -- a briefing that covers every project
    name                 text not null,
    kind                 text not null check (kind in ('reminder','briefing','work')),
    instruction          text not null,
    agent_slug           text not null default '',   -- who writes a briefing, or who should do the work
    new_agent_brief      text not null default '',   -- work only: a new agent to define for it, until it exists
    web_search           boolean not null default false,  -- a briefing may search the web
    days                 text[] not null default '{}',  -- mon..sun; ignored when once_date is set
    times                text[] not null,               -- HH:MM, wall clock in timezone
    once_date            date,
    timezone             text not null,
    state                text not null default 'active' check (state in ('active','paused','ended')),
    pause_reason         text,
    next_fire_at         timestamptz,
    last_fired_at        timestamptz,
    approval             text not null default 'every_step' check (approval in ('every_step','accept_only')),
    approved_first       boolean not null default false,  -- the first ticket got through plan review
    max_ticket_usd       numeric(12,2) not null default 3,
    monthly_usd          numeric(12,2),
    consecutive_failures integer not null default 0,
    created_by           text not null default 'user',
    created_at           timestamptz not null default now(),
    updated_at           timestamptz not null default now()
);
create index schedules_due on schedules (next_fire_at) where state = 'active';

create table schedule_runs (
    id            uuid primary key default gen_random_uuid(),
    schedule_id   uuid not null references schedules(id) on delete cascade,
    scheduled_for timestamptz not null,
    origin        text not null default 'schedule' check (origin in ('schedule','manual')),
    status        text not null check (status in ('started','waiting','finished','sent','failed','skipped','missed','cancelled')),
    detail        text not null default '',
    ticket_id     uuid references tickets(id) on delete set null,
    cost_usd      numeric(14,6) not null default 0,
    created_at    timestamptz not null default now(),
    unique (schedule_id, scheduled_for)
);
create index schedule_runs_open on schedule_runs (status) where status in ('started','waiting');

alter table tickets add column schedule_id uuid references schedules(id) on delete set null;
alter table tickets add column auto_approve boolean not null default false;
alter table tickets add column preferred_agent text not null default '';
alter table tickets add column new_agent_brief text not null default '';
alter table tickets add column max_cost_usd numeric(12,2);  -- the schedule's limit per ticket
create index tickets_schedule on tickets (schedule_id) where schedule_id is not null;

alter table chat_calls add column schedule_id uuid references schedules(id) on delete set null;

-- Notifications about schedules have no ticket to open.
alter table notifications add column url text;
