-- Who was charged for each model call, kept with the call itself so "what my
-- key paid" stays true after a ticket changes payer or a person leaves a
-- project. Null means the project's owner. Earlier calls get the payer their
-- ticket or schedule has today. Earlier chat answers and brief breakdowns
-- did not record who asked, so they count as the owner's: for the short time
-- between per-person keys and this change, a member's "charged to your key"
-- is a little low and the owner's a little high.
alter table agent_runs add column payer_user_id uuid references users(id) on delete set null;
alter table chat_calls add column payer_user_id uuid references users(id) on delete set null;

update agent_runs r set payer_user_id = t.payer_user_id from tickets t where t.id = r.ticket_id and t.payer_user_id is not null;
update agent_runs r set payer_user_id = s.payer_user_id from schedule_runs sr join schedules s on s.id = sr.schedule_id
    where sr.id = r.schedule_run_id and s.payer_user_id is not null;
update chat_calls c set payer_user_id = s.payer_user_id from schedules s where s.id = c.schedule_id and s.payer_user_id is not null;

create index agent_runs_payer on agent_runs (payer_user_id, created_at);
