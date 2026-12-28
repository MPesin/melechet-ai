-- Projects belong to a user, and people reach a project only through
-- project_members. Until now the first account owned everything, so every
-- existing row goes to that account.

alter table users
    add column is_admin boolean not null default false,
    add column status   text not null default 'active' check (status in ('active','suspended')),
    add column timezone text not null default '';

update users set is_admin = true,
    timezone = coalesce((select value from settings where key = 'timezone'), '')
    where id = (select id from users order by created_at limit 1);
delete from settings where key = 'timezone';

-- The owner is who a project belongs to; a project has exactly one.
alter table projects add column owner_user_id uuid references users(id);
update projects set owner_user_id = (select id from users order by created_at limit 1);
alter table projects alter column owner_user_id set not null;

-- Two people may each have a project called "website".
alter table projects drop constraint projects_slug_key;
create unique index projects_owner_slug on projects (owner_user_id, slug);

-- Who may open a project. The owner has a row here too, so access is one
-- lookup. Members are the foundation for teams.
create table project_members (
    project_id uuid not null references projects(id) on delete cascade,
    user_id    uuid not null references users(id) on delete cascade,
    role       text not null check (role in ('owner','member')),
    added_by   uuid references users(id) on delete set null,
    created_at timestamptz not null default now(),
    primary key (project_id, user_id)
);
create index project_members_user on project_members (user_id);
create unique index project_members_one_owner on project_members (project_id) where role = 'owner';
insert into project_members(project_id, user_id, role) select id, owner_user_id, 'owner' from projects;

-- A notification is for one person.
update notifications set user_id = (select id from users order by created_at limit 1) where user_id is null;
delete from notifications where user_id is null;
alter table notifications alter column user_id set not null;
create index notifications_user on notifications (user_id, created_at desc);
