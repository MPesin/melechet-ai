-- Whose API key pays. Each ticket, brief and schedule is paid by exactly one
-- person: whoever started it when they have a key of their own, otherwise
-- the project's owner. Null means the project's owner, which is also what
-- everything that existed before becomes.
alter table tickets   add column payer_user_id uuid references users(id) on delete set null;
alter table briefs    add column payer_user_id uuid references users(id) on delete set null;
alter table schedules add column payer_user_id uuid references users(id) on delete set null;
