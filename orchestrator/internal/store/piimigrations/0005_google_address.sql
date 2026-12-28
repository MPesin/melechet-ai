-- The address of the Google account a person connected, encrypted, so
-- Settings can say which one it is. It may differ from the address they
-- sign in with.
alter table user_logins add column google_wrapped_key bytea;
alter table user_logins add column google_email_enc bytea;
