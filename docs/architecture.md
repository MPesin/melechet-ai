# How the code works

For people who want to understand Melechet AI or change it. Read "The parts"
and "One ticket, through the code" first; the rest is for looking things up.

## The parts

```mermaid
flowchart LR
    browser["Web app<br/>React"] -->|"JSON and live events"| caddy["Caddy<br/>HTTPS"]
    git["Your git"] --> caddy
    caddy --> server
    subgraph orchestrator["Orchestrator, one Go program"]
        server["server<br/>public API"] --> engine["engine<br/>scheduler and workflow"]
        engine --> store["store<br/>SQL"]
        engine --> hub["hub<br/>live events"]
        engine --> llm["llm<br/>Anthropic, OpenAI"]
    end
    store --> pg[("PostgreSQL")]
    hub --> redis[("Redis")]
    engine -->|"Docker socket"| worker["Worker<br/>one container per run"]
    worker -->|"events, tools, model calls"| engine
    llm --> api["Model providers"]
```

- **The orchestrator** (`orchestrator/`) is the only long-running program of
  ours. It serves the API and the web app, decides what happens next, starts
  workers, and is the only part that touches the databases and API keys.
- **A worker** (`worker/`) is a short-lived container that carries out one
  agent run and exits. It can reach the orchestrator and nothing else.
- **The web app** (`orchestrator/web/`) only shows what the API says. It is
  built into the Go program, so there is nothing else to deploy.

## Five words to know

| Word | Meaning |
|---|---|
| **Ticket** | One piece of work a person asked for. Its `status` says which step it is at |
| **Task** | One part of a ticket's plan, done by one agent on a branch of its own |
| **Run** | One agent, started once, for one purpose: `intake`, `plan`, `implement`, `review`, `security`, `integrate`, `accept`… |
| **Gate** | A step that waits for a person: the story, a new agent, the plan, acceptance |
| **Payer** | The person whose API key a ticket, brief or schedule is paid with |

A ticket and its tasks move like this:

```mermaid
stateDiagram-v2
    [*] --> intake
    intake --> story_review
    story_review --> planning: approved
    story_review --> intake: sent back
    planning --> agent_review: needs a new agent
    agent_review --> plan_review: approved
    agent_review --> planning: sent back
    planning --> plan_review
    plan_review --> planning: sent back
    plan_review --> in_progress: approved
    state in_progress {
        [*] --> ready
        ready --> implementing
        implementing --> reviewing
        reviewing --> implementing: changes needed
        reviewing --> security_review
        security_review --> implementing: changes needed
        security_review --> integrating
        integrating --> [*]: merged into main
    }
    in_progress --> acceptance: every task merged
    acceptance --> planning: sent back
    acceptance --> done: accepted
    done --> [*]
```

A ticket can also be `failed` (and retried from the step that failed) or
`cancelled`.

## One ticket, through the code

Paths are under `orchestrator/internal/` unless they say otherwise.

1. **A person presses Create ticket.** `web/src/pages/ProjectPage.tsx` calls
   `api.createTicket`. The request passes the sign-in check and
   `server/access.go`, which checks that the project is theirs, before
   `CreateTicket` in `server/handlers.go` runs. A row is written with the
   status `intake`, and `engine.Kick()` wakes the scheduler.
2. **The scheduler looks at what exists.** `Run` in `engine/engine.go` calls
   `tick` in `engine/workflow.go` every five seconds and after every kick.
   `advanceStep` is the heart of it: one `switch` on the status that says which
   run should exist now. If it does not, it is started.
3. **A run starts.** `startRun` picks the model and provider for whoever pays
   (`engine/models.go`), writes the run's row, creates a private network and
   starts the container (`engine/docker.go`, `engine/runnet.go`). What the
   agent is told is built in `engine/prompts.go`, beside the JSON schema its
   answer must fit.
4. **The worker works.** `worker/src/main.ts` reads the task and hands it to
   the runner for the engine: `worker/src/runners/claude.ts`, `codex.ts` or
   `fake.ts`. Whatever the engine, the worker reports the same events
   (`worker/src/events.ts`).
5. **Events come back.** `engine/internalapi.go` receives them, stores them
   encrypted and publishes them through `hub`. The web app listens in
   `web/src/hooks/useStream.ts`, which is why the transcript is live. The
   worker's model calls go through `modelProxy` in the same file, where its
   run token is exchanged for the real API key.
6. **The answer moves the ticket.** `Finish` records the result once and calls
   `afterRun`, which has one function per purpose: `afterIntake` saves the
   story and stops at `story_review`, `afterPlan` creates the tasks, and so on.
7. **The person decides.** Approving calls `Review` in `engine/workflow.go`,
   which sets the next status and kicks the scheduler. Back to step 2.

To see it happen, start the test stack and read
`docker compose -p ap-test logs -f orchestrator` while a ticket runs.

## Where to change what

| To change | Look in |
|---|---|
| What an agent is told, or must answer | `orchestrator/internal/engine/prompts.go`; the built-in team is in `seed.go` |
| The order of steps | `orchestrator/internal/engine/workflow.go` |
| Briefs, schedules | `engine/briefs.go`, `engine/schedule*.go` and [scheduling.md](scheduling.md) |
| What the project chat can do | `engine/chat.go` |
| An API endpoint | `orchestrator/api/openapi.yaml`, then `internal/server/` |
| Who may see what | `internal/server/access.go`, `internal/store/access.go` |
| Sign-in | `internal/server/signin.go`, `authapi.go` and [sign-in.md](sign-in.md) |
| The databases | `internal/store/`, with a new file in `migrations/` or `piimigrations/` |
| Models, prices, providers | `internal/llm/`; prices are in `catalog.json` |
| A page | `orchestrator/web/src/pages/`, `components/`; its words in `src/i18n/locales/en/` |
| Colours and sizes | `orchestrator/web/theme/theme.json`, the only place |
| The in-app tutorials | `internal/tutorials/content/` |
| What agents know about the app | `internal/engine/guide/` |

The files in `.claude/rules/` are short lists of rules per area. They are
written for AI tools and just as useful to people.

## Recipes

**Add an API endpoint.** Describe it in `orchestrator/api/openapi.yaml`. Run
`scripts/go.sh generate ./api/`; the build now fails until `internal/server`
has the handler. A new path parameter also goes in `pathKinds` in
`server/access.go`, or a test fails. Regenerate the web client's types with
`npm run gen:api`, and add the call to `web/src/api/client.ts`.

**Change the database.** Add the next numbered file in `store/migrations/`. It
runs at the next start. Never edit one that was released.

**Add a model provider.** Implement `llm.Provider` in `internal/llm`, add it to
`catalog.json` and to the list in `cmd/orchestrator/main.go`, and give the
worker a runner for its engine. No other package names a provider.

**Try a workflow change without paying.** The test stack's agents use the
scripted engine. A project with a `.scripted.json` in it decides what they say
and write; `scripts/dev/demo/` is an example.

## Design in more detail

**The scheduler decides which run should exist.** Every 5 seconds, or at once
when something changes, the engine (`orchestrator/internal/engine/`) looks at
each active ticket and starts the agent run its status calls for, unless one is
already live. A model never chooses the next step: it answers with JSON against
a schema, the engine validates it, and unusable output counts as a failed try.
One mutex serialises every transition; at most `MAX_CONCURRENT_RUNS` runs (4 by
default) are live at once.

**Inside a ticket, every task goes through the same steps:** ready (its
dependencies are done), implementing, reviewing, security review, integrating,
done. Each task works in its own clone of the project's repository, on its own
branch, so tasks without dependencies run at the same time. Reviewers cannot
change the work: the engine resets the branch to the builder's commit after
each verdict. One integration runs per project at a time, so `main` moves in a
line; a clean merge with no test command needs no model.

**One run is one container.** The orchestrator starts it with the task, a run
token and the task's clone mounted at `/workspace`. The worker streams every
event back, calls platform tools (messages, decisions, the app guide) and reads
its inbox, which is how you steer a running agent. Its last event carries the
structured result, and the engine moves the ticket on. The orchestrator listens
on three ports: `8080` for the web app and API, `8081` for workers (events,
tools and the model proxy) and `3128` for the egress proxy.

**Repeats are safe.** Worker events carry a sequence number and duplicates are
dropped. A run's result is recorded once, whether it comes from the worker or
from the container exiting. After a restart the orchestrator re-attaches to
running workers and fails the runs whose worker is gone; a run that stops
sending heartbeats is stopped. A failed run is never restarted: the next try is
a new run with a new token.

**PostgreSQL is the source of truth.** Two databases: `app_public` for projects,
tickets, tasks, runs and everything else, and `app_pii` for encrypted profile
fields. Redis carries live events only. Each project's git repository and the
working clones live under `DATA_DIR`.

**The API is the only way in.** `orchestrator/api/openapi.yaml` is the contract:
the Go server types and the web app's TypeScript types are generated from it.
Rules, computed times and read state live behind the API, so a future mobile
app gets the same behaviour. The web app is a single-page app rendered in the
browser; the Go binary serves its built files, and pages fetch JSON and follow
live changes over Server-Sent Events (`/api/v1/stream`). Its look comes only
from `orchestrator/web/theme/theme.json` (colours, type scale, borders) and its
icons from one set (`orchestrator/web/src/components/icons.tsx`).

## Known limits

Good places to start if you want to improve something:

- Run one orchestrator only. Nothing coordinates two copies, so both could
  start the same run.
- Workers run on the orchestrator's own host through its Docker socket; the
  host's CPU and memory set how many can run.
- Git clones and merges happen while the engine's lock is held, so one large
  repository slows every other project.
- Platform tool calls carry no idempotency key: a retried run, or a tool call
  the model repeats after a timeout, can post a message or create a schedule
  twice.
- A retried implementation starts from what the failed attempt left in the
  task's clone, not from a clean branch.
