# Contributing

Issues and pull requests are welcome. For anything large, open an issue first,
so that the work fits where the project is going.

## Your first hour

1. **See it work.** You need Docker and nothing else; no API key either.

   ```
   scripts/test-stack.sh up                 # builds your checkout, starts it on https://localhost:8769
   scripts/test-stack.sh password admin     # sign in as admin@example.test with this
   ```

   Save the made-up key `sk-ant-api03-test-me` in Settings, create a project
   and a ticket, and follow it to the end. Scripted agents play the team.
2. **Read [docs/architecture.md](docs/architecture.md)** as far as "One ticket,
   through the code", with the code open beside it.
3. **Change something small**, such as a prompt in
   `orchestrator/internal/engine/prompts.go` or a text in
   `orchestrator/web/src/i18n/locales/en/`. Run `scripts/test-stack.sh up`
   again and look at it.
4. **Run the tests**: `scripts/test-db.sh`.
5. `scripts/test-stack.sh down` removes everything it made.

Looking for something to do? "Known limits" at the end of the architecture page
lists real ones. Small fixes to texts and tutorials are welcome too.

## Rules that protect people

[CLAUDE.md](CLAUDE.md) has the project's rules; they apply to people as much
as to AI tools. The ones that matter most: a person reaches only their own
projects, every model call is paid with one person's own key, and a key never
leaves the orchestrator.

## Building and testing

Go and Node are not needed on the host:

```
scripts/go.sh build ./...                  # Go toolchain in a container
scripts/go.sh generate ./api/              # after editing api/openapi.yaml
scripts/test-db.sh                         # go test with a throwaway PostgreSQL and Redis
scripts/dev/login.py > /tmp/session        # a session cookie for calling the API with curl
```

To try a change with several people before the real stack gets it, start a
second, throwaway stack from the checkout. It has its own databases, data
directory, ports (`https://localhost:8769`), images and worker network, and
its agents use the scripted engine:

```
scripts/test-stack.sh up                   # build this checkout and start it
scripts/test-stack.sh person alice         # a person who can sign in
scripts/test-stack.sh api alice GET /projects
scripts/test-stack-check.sh                # two people use it; fails if one sees the other's things
scripts/test-stack.sh down                 # stop it and delete what it stored
```

Two stacks can share a host only because each marks its worker containers
with its own label (`INSTANCE`): an orchestrator removes worker containers
it has no run for.

Setting `ALLOW_FAKE_PROVIDER=1` for the orchestrator and an agent definition's
provider to `fake` runs the whole pipeline with a scripted engine and no model
calls.

The web app is type checked and built in its own container:

```
docker run --rm -u "$(id -u):$(id -g)" -e HOME=/tmp -v "$PWD/orchestrator:/o" -w /o/web node:24-slim \
  sh -c 'npm ci && npm run gen:api && npm run build'
```

The README's GIFs are recorded from the app by `scripts/dev/record-demo.sh`.
Run it after changing a page they show.

## Before you open a pull request

- `scripts/test-db.sh` passes. After a change to what people may see or do,
  `scripts/test-stack-check.sh` passes too.
- An API change starts in `orchestrator/api/openapi.yaml`, with both sides
  regenerated.
- A change people can see updates the tutorials
  (`orchestrator/internal/tutorials/content/`) and the agents' guide
  (`orchestrator/internal/engine/guide/`).
- No API keys, `.env` values or personal data, in code, tests or screenshots.

What you contribute is under the project's [Apache License 2.0](LICENSE), as
section 5 of the licence says.
