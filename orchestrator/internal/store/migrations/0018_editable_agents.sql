-- Agents can be edited in the web app.
--
-- model holds a tier ('opus', 'sonnet' or 'haiku'), which means whatever
-- model the platform uses for it now, or the id of one exact model.
-- Until now every agent got the id its tier had when it was made, so none
-- followed when a tier moved on.
update agent_definitions set model = case model
        when 'claude-opus-5-5' then 'opus' when 'claude-sonnet-5-5' then 'sonnet' else 'haiku' end
    where model in ('claude-opus-5-5', 'claude-sonnet-5-5', 'claude-haiku-5-5');

-- Whether the planner chooses the model of each task by its difficulty, or
-- the agent always runs on its own. Only agents that do tasks use it.
alter table agent_definitions add column planner_picks_model boolean not null default true;

-- When someone changed a built-in agent's name, purpose or instructions. An
-- edited one is left as it is when the platform is updated.
alter table agent_definitions add column edited_at timestamptz;
