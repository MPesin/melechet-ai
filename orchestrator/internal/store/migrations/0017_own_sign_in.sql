-- The platform keeps its own accounts (docs/sign-in.md). How a person signs
-- in lives in app_pii (user_logins); the identity provider's subject that
-- used to find them is gone with the provider.
alter table users drop column oidc_subject;
