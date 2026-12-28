-- A work schedule no longer opens tickets. Each start is a schedule run:
-- one agent does the instruction in its own clone, the reviewer checks the
-- change, and the platform merges it, with nobody in between. The customer's
-- agreement is the schedule itself, whose instruction the security agent
-- checks when it is created or changed.
alter table agent_runs alter column ticket_id drop not null;
-- Set null, not cascade: a deleted schedule's spend still counts for the project.
alter table agent_runs add column schedule_run_id uuid references schedule_runs(id) on delete set null;
create index agent_runs_schedule_run on agent_runs (schedule_run_id) where schedule_run_id is not null;

-- Where an open work run stands. step is '' for every other run.
alter table schedule_runs add column step text not null default '' check (step in ('','work','review','merge'));
alter table schedule_runs add column attempt integer not null default 0;        -- failed tries of the current step
alter table schedule_runs add column review_rounds integer not null default 0;  -- send-backs by the reviewer
alter table schedule_runs add column branch text not null default '';
alter table schedule_runs add column base_sha text not null default '';         -- main when the run started
alter table schedule_runs add column head_sha text not null default '';         -- the agent's last commit
alter table schedule_runs add column feedback text;                             -- what the reviewer asked to change
alter table schedule_runs add column handoff text not null default '';          -- what the agent says it did
alter table schedule_runs add column review text not null default '';           -- what the reviewer found

-- Files belong to the project; a ticket or a schedule run produced them.
alter table artifacts add column project_id uuid references projects(id) on delete cascade;
update artifacts a set project_id = t.project_id from tickets t where t.id = a.ticket_id;
alter table artifacts alter column project_id set not null;
alter table artifacts alter column ticket_id drop not null;
alter table artifacts add column schedule_run_id uuid references schedule_runs(id) on delete set null;
create index artifacts_project_files on artifacts (project_id, name) where kind = 'file';

-- Review levels, saved plans and agents still to be defined belonged to
-- ticket-based schedules.
alter table schedules drop column approval;
alter table schedules drop column approved_first;
alter table schedules drop column template;
alter table schedules drop column new_agent_brief;
alter table tickets drop column auto_approve;
alter table tickets drop column auto_accept;
-- A work schedule always names who does the work; the builder by default.
update schedules set agent_slug = 'builder' where kind = 'work' and agent_slug = '';

-- The security agent checks every task after the reviewer approves it.
alter table tasks drop constraint tasks_status_check;
alter table tasks add constraint tasks_status_check
    check (status in ('pending','ready','implementing','reviewing','security_review','integrating','done','failed','cancelled'));
alter table agent_definitions drop constraint agent_definitions_role_check;
alter table agent_definitions add constraint agent_definitions_role_check
    check (role in ('intake','planner','agent_creator','implementer','reviewer','security','integrator','reporter'));
