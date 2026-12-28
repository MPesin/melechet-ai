-- The story and tasks the customer approved on a work schedule's first
-- ticket. Later runs start straight from these tasks, with no story or plan
-- step. Null until a first ticket has passed plan review.
alter table schedules add column template jsonb;
