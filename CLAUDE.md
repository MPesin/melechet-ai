# CLAUDE.md

Melechet AI: a self-hosted platform where a team of Claude agents works on a user's projects. The user writes a request in the web app; agents turn it into a story, plan it, do tasks concurrently in isolated worker containers, review and merge them.

[README.md](README.md) explains the ticket flow, security model and local install; [docs/architecture.md](docs/architecture.md) how the code fits together; servers are in [docs/server.md](docs/server.md). Details for one area are in `.claude/rules/` and load when you open its files; read the matching one yourself when you plan or review without opening them.

## Commands

Go and Node are not installed on the host; use containers.

```
scripts/go.sh build ./...            # Go toolchain, runs in orchestrator/
scripts/go.sh test ./internal/engine -run TestName   # single test
scripts/test-db.sh                   # all Go tests with a throwaway PostgreSQL and Redis; go.sh test skips the access tests
scripts/go.sh generate ./api/        # api/api.gen.go, after editing api/openapi.yaml
npm run gen:api                      # web client types from the same file (in orchestrator/web, Node container)
npm run build                        # type check and build the web app (same place)

docker compose build orchestrator worker && docker compose up -d   # deploy; the web app ships inside the orchestrator image
./install.sh                         # what a new user runs: checks Docker, sets up, builds, starts, makes the account
scripts/verify.sh                    # check the running stack (--server: hardening too)
scripts/test-stack.sh up|person|api|mail|down   # throwaway stack on https://localhost:8769: fake engine, open sign-up
scripts/dev/codex-check.sh           # the worker image's real Codex CLI against a stand-in, no cost
scripts/test-stack-check.sh          # two people use the test stack; fails if one sees anything of the other
LOGIN_EMAIL=you@example.com scripts/dev/login.py > /tmp/session  # session for calling the API with curl
docker compose exec orchestrator orchestrator account ...        # accounts on the server (docs/sign-in.md)
scripts/dev/record-demo.sh           # the README's GIFs, from the running test stack
scripts/backup.sh /path              # databases and data directory, never the master key
```

## Rules that protect people

Breaking one of these leaks data or spends someone else's money, and the code may not make it obvious.

- **Access:** a person reaches a project only as its member. `server/access.go` checks path parameters before the handler; everything else (lists, live events, background work) must limit itself to the right people. Run `scripts/test-db.sh` after any API or query change.
- **Money:** every model call is paid with one person's own API key, as Anthropic's terms require. No platform or fallback key, no subscription sign-ins (`sk-ant-oat…`, ChatGPT), no silent move to a person's other provider, and a key never leaves the orchestrator, by API, log or event.
- **Privacy:** never reveal whether an email address has an account. Admin routes return no project content.
- **Fetching:** the orchestrator sits on the database's network. Never fetch a person-supplied URL from it without the public-address check (`publicIP`).
- **Testing:** try multi-user and email changes on the test stack, never on the real one.
- Not for regulated data such as patient records.

## Conventions

- **API first**, for a future mobile app: edit `api/openapi.yaml`, then regenerate both sides. Rules, grouping, dates, computed times and read state live on the server; only purely visual preferences stay in the browser.
- **A user-visible change updates the tutorials and the agent guide in the same commit** (`orchestrator/internal/tutorials/content/`, `orchestrator/internal/engine/guide/`).
- **The ticket state machine lives in Go code and PostgreSQL rows**, never in model memory.
- **Releases:** work on a branch and open a pull request, with `scripts/test-db.sh` passing. At a milestone, the maintainer adds a [CHANGELOG.md](CHANGELOG.md) entry and an annotated semver tag. While major is 0, minor versions may change the API.
