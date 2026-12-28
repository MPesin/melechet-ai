-- What a person's git client signs in with to clone a project or push to it
-- (server/code.go): one token per person and project, stored as a hash. It
-- goes when the person leaves the project.
create table code_tokens (
    project_id   uuid not null,
    user_id      uuid not null,
    token_hash   bytea not null unique,
    created_at   timestamptz not null default now(),
    last_used_at timestamptz,
    primary key (project_id, user_id),
    foreign key (project_id, user_id) references project_members(project_id, user_id) on delete cascade
);
