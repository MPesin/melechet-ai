-- Several tickets of a project are worked on at once. A task may wait for a
-- task of another ticket ("#3/T2": ticket number, task key), and a plan records
-- where it overlaps other open tickets.
alter table tasks add column waits_for text[] not null default '{}';
alter table tickets add column overlap_notes jsonb;
