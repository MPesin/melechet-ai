-- When each user last read each chat of a project, so unread counts agree
-- across devices. channel '' is the general chat.
create table chat_reads (
    user_id    uuid not null,
    project_id uuid not null references projects(id) on delete cascade,
    channel    text not null,
    seen_at    timestamptz not null,
    primary key (user_id, project_id, channel)
);
