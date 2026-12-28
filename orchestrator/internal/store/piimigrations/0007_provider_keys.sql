-- One API key per provider and person, instead of an Anthropic key only.
alter table user_api_keys add column provider text not null default 'anthropic';
alter table user_api_keys alter column provider drop default;
alter table user_api_keys drop constraint user_api_keys_pkey;
alter table user_api_keys add primary key (user_id, provider);
