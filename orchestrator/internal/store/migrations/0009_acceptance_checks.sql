-- An agent checks every finished ticket's acceptance tests before the
-- customer is asked. The results are kept so the customer confirms only the
-- tests the agent could not pass. One entry per acceptance test, in order.
alter table tickets add column acceptance_checks jsonb;
