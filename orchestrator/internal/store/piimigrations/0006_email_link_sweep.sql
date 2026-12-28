-- Expired email links are swept regularly (DeleteExpiredEmailLinks), and an
-- account's links are found by person when it is deleted or its password set.
create index email_links_expires on email_links (expires_at);
create index email_links_user on email_links (user_id) where user_id is not null;
