-- Built-in agents get names that say who they are to the customer.
-- Slugs are stored as plain text wherever an agent is named, so each rename
-- is applied everywhere. Roles (intake, reporter, ...) are internal and stay.
do $$
declare
  r record;
begin
  for r in select * from (values
      ('intake', 'manager'),
      ('agent-creator', 'team-builder'),
      ('implementer', 'builder'),
      ('integrator', 'release-manager'),
      ('reporter', 'assistant')) as m(old, new)
  loop
    update agent_definitions set slug = r.new where slug = r.old;
    update tasks set agent_slug = r.new where agent_slug = r.old;
    update agent_runs set agent_slug = r.new where agent_slug = r.old;
    update decisions set agent_slug = r.new where agent_slug = r.old;
    update chat_calls set agent_slug = r.new where agent_slug = r.old;
    update messages set author = r.new where author_kind = 'agent' and author = r.old;
    update messages set recipient = r.new where recipient = r.old;
    update messages set channel = r.new where channel = r.old;
  end loop;
end $$;
