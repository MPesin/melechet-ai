-- Chat belongs to the project. A message may be about one ticket (ticket_id),
-- and is in the general chat (channel '') or a direct chat with one agent
-- (channel = the agent's slug).
alter table messages add column project_id uuid references projects(id) on delete cascade;
update messages m set project_id = t.project_id from tickets t where t.id = m.ticket_id;
alter table messages alter column project_id set not null;
alter table messages alter column ticket_id drop not null;
alter table messages add column channel text not null default '';
create index messages_project on messages (project_id, created_at);

-- Model calls made to answer chat messages that name no ticket.
create table chat_calls (
    id            uuid primary key default gen_random_uuid(),
    project_id    uuid not null references projects(id) on delete cascade,
    agent_slug    text not null,
    model         text not null,
    input_tokens  bigint not null default 0,
    output_tokens bigint not null default 0,
    cost_usd      numeric(14,6) not null default 0,
    created_at    timestamptz not null default now()
);
create index chat_calls_project on chat_calls (project_id);
