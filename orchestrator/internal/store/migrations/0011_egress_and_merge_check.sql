-- A schedule run is checked by the security agent after the reviewer and
-- before it is merged; its agents reach only the sites its schedule allows.

alter table schedule_runs drop constraint schedule_runs_step_check;
alter table schedule_runs add constraint schedule_runs_step_check check (step in ('','work','review','security','merge'));
alter table schedule_runs add column security text not null default '';           -- what the security check found
alter table schedule_runs add column blocked_hosts text[] not null default '{}';  -- sites its agents tried to reach and were refused

-- Sites a work schedule's runs may reach on the internet, besides the model.
-- An entry allows the host and its subdomains.
alter table schedules add column allowed_hosts text[] not null default '{}';
