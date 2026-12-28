---
paths:
  - "orchestrator/api/openapi.yaml"
  - "orchestrator/internal/{server,store,hub,view,notify,engine}/**/*.{go,sql}"
---

# Who may see what

Everything belongs to a project, and a project to its members. A person reaches a project only through `project_members`; the owner has a row too.

- `server/access.go` checks every path parameter against the caller's memberships before the handler runs, and answers 404 otherwise. A handler checks access itself only for owner-only (`ownerOnly`) and admin-only (`adminOnly`) actions.
- A new path parameter goes in `pathKinds`, with a lookup in `store.projectOf`, or in `uncheckedParams` with the reason. `TestEveryPathParameterIsAccountedFor` fails otherwise.
- A list without a path parameter filters by the caller in its query (`ProjectsFor`, `SchedulesFor`, usage, notifications).
- Live events are addressed: `hub.Project(id)`, `hub.User(id)` or `hub.Everyone()`. Never publish private data to everyone.
- Background code has no caller. It takes the owner or the members from the project (`Project.OwnerUserID`, `MemberIDs`, `ProjectTimezone`), never "the first user".
- `TestNothingCrossesBetweenPeople` calls every operation in `openapi.yaml` as a stranger. It needs a database: `scripts/test-db.sh`.
- Admin routes are under `/admin/` and each handler starts with `s.adminOnly`. They return what running the platform needs and no project content.
- What must stop when an account is suspended checks `users.status` where it runs: the HTTP guard, the live stream, `keyTrouble` (so the scheduler pauses), `SharedContent`.

There are two databases: `app_public` (`store/migrations/`) and `app_pii` (`store/piimigrations/`: per-user encrypted fields, audited reads). Transcripts and messages are encrypted in the app (`secure/`).
