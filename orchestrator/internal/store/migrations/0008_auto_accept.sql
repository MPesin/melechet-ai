-- A work schedule may let an agent check the acceptance tests of each run
-- and close the ticket when all pass ("auto"). The ticket carries the flag.
alter table schedules drop constraint schedules_approval_check;
alter table schedules add constraint schedules_approval_check check (approval in ('every_step','accept_only','auto'));
alter table tickets add column auto_accept boolean not null default false;
