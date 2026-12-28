---
paths:
  - "orchestrator/api/openapi.yaml"
  - "orchestrator/internal/server/{auth,authapi,signin,signin_test,accounts,shares,code,limit,server}.go"
  - "orchestrator/internal/store/{logins,pii,access,admin,shares}.go"
  - "orchestrator/internal/store/piimigrations/**"
  - "orchestrator/internal/{secure,mail}/**"
  - "orchestrator/internal/engine/{accounts,shares,code,git,egress}.go"
  - "orchestrator/cmd/orchestrator/account.go"
  - "orchestrator/web/src/pages/SignInPage.tsx"
---

# Sign-in, invitations and what leaves a project

## Sign-in

How it works is in [docs/sign-in.md](../../docs/sign-in.md). There is no identity service.

- Password hashes, Google links, authenticator secrets and email links live in `app_pii`.
- An account exists only with an address its owner proved (an email link, Google, or the `account` command), and an address belongs to one account.
- An account made on the web is never the admin; the admin's is made with `orchestrator account add`.
- The `/auth/*` endpoints run before a session: they are in `openapi.yaml` with `security: []` and served without the guard. `TestPublicOperationsAreTheAuthOnes` keeps the two together.
- The password rule lives only in `secure.PasswordNeeds`; clients read it from `GET /auth/options`.
- Test email flows on the test stack (`scripts/test-stack.sh mail ADDRESS`), never with a real mail service.

## Never tell one person whether another has an account

Any endpoint that takes an email address, `/auth/*` included, answers the same for an address with an account and one without (`CreateInvite`, sharing with a person). People join a project only by accepting an invitation (`project_invites`, matched by a keyed hash of the address).

## Sharing outside a project

- An artifact is shared only by its project's owner (`engine/shares.go`, `server/shares.go`).
- A share never points at the live artifact: it keeps the commit (file) or a copy of the text (document).
- Apart from `/auth/*`, `GET /s/{token}` is the only route that serves content without signing in. It reads no session, answers every failure the same way, and is rate limited.
- `/git/…` (`server/code.go`) reads no session either: a git client signs in with an access token made for one person and one project (`code_tokens`). Its handlers check the token, the person's standing and their role on every request; only an owner pushes, and `engine/pre-receive.sh` decides what a push may change.
- Anything served to someone outside the project goes through `sendFile` as a download.

## Fetching for a person

What the orchestrator fetches for a person is held to what a worker's web traffic is: a public address, checked before connecting and pinned (`publicIP`, `importRepo` in `engine/git.go`, the egress proxy). The orchestrator sits on the database's network.
