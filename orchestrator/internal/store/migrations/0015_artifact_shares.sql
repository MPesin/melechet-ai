-- An artifact is private to its project. Its owner may share one, with a
-- named person or through a public link. A share is a copy of the choice made
-- at that moment, not a pointer. Text is kept as the owner saw it; a file
-- that is not text (a PDF, an image) is served from the commit that was
-- current. What a link shows does not change when an agent later changes
-- the file.
create table artifact_shares (
    id              uuid primary key default gen_random_uuid(),
    project_id      uuid not null references projects(id) on delete cascade,
    created_by      uuid not null references users(id) on delete cascade,
    ticket_id       uuid references tickets(id) on delete set null,  -- the ticket the artifact came from, if any:
                                             -- every ticket has a "Plan", so the name alone does not say which
    kind            text not null,           -- the artifact's kind: file, story, plan, ...
    name            text not null,           -- a file's path, or a document's name
    commit_sha      text not null default '',  -- a file that is not text: the commit it is served from
    content_enc     bytea,                   -- text: a copy of it, encrypted like transcripts; dropped when sharing stops
    mode            text not null check (mode in ('user','link')),
    grantee_user_id uuid references users(id) on delete cascade,  -- mode user: who may open it
    token_hash      bytea unique,            -- mode link: the hash of the link's token
    created_at      timestamptz not null default now(),
    expires_at      timestamptz,
    revoked_at      timestamptz,
    check ((mode = 'user') = (grantee_user_id is not null)),
    check ((mode = 'link') = (token_hash is not null))
);
create index artifact_shares_project on artifact_shares (project_id, name);
create index artifact_shares_grantee on artifact_shares (grantee_user_id) where grantee_user_id is not null;
