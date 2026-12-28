-- Whose models the default models are for a person: the id of a provider.
-- Null until they save a first key under this version; then the provider they
-- have a key for.
alter table users add column model_provider text;

-- What one agent run may cost, for the engines that cannot stop themselves:
-- the model proxy counts their spending and stops them here.
alter table agent_runs add column budget_usd numeric(12,6);

-- The default models now follow each provider's newest by themselves. A
-- choice made before was the only way to get a newer model, so it is dropped;
-- the admin can choose again on the Admin page.
delete from settings where key in ('model_opus','model_sonnet','model_haiku');
