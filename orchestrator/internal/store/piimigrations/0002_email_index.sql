-- A keyed hash of the normalised email address, so a person can be found by
-- their address (to add them to a project) without storing it in the clear.
alter table user_profiles add column email_hash bytea;
create index user_profiles_email_hash on user_profiles (email_hash);
