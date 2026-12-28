---
paths:
  - "orchestrator/internal/engine/**/*.go"
  - "orchestrator/internal/store/{agents,apikeys,payer,runs,work,briefs,schedules}.go"
  - "orchestrator/internal/server/{handlers,briefs}.go"
  - "orchestrator/cmd/orchestrator/main.go"
  - "worker/**"
  - "scripts/dev/**"
---

# API keys, agents and models

## Who pays

There is no platform API key: every model call uses one person's own key for that provider (`engine/keys.go`), as Anthropic's terms require. Never add a fallback key, never accept a subscription token (`sk-ant-oat…`, a ChatGPT sign-in), and never move a person's work to their other provider by itself: that moves the bill.

- A ticket, a brief and a schedule each have one payer (`store.Payer`, `payer_user_id`; null means the project's owner). It is set at creation from the acting person (`engine.WithActor`, set by the HTTP guard and the worker API): theirs if they have a usable key, else the owner's (`PayerFor`).
- The orchestrator's own model calls take their key from the context. Wrap it with `e.paying(ctx, kind, id)` or `e.payingFor(ctx, projectID, ticketID)` before calling `e.ask`; a call with no payer fails.
- New work that costs money checks `keyTrouble` where it checks the budget, and pauses instead of failing.
- A key is never returned by the API, logged, or put in an event. A worker gets a per-run token, which the orchestrator's proxy swaps for the payer's key.
- The test stack uses a stand-in for both providers (`scripts/dev/model_stub.py`); keys there start with `sk-ant-api03-test-` or `sk-proj-test-`.
- `ALLOW_FAKE_PROVIDER=1` on the orchestrator plus an agent definition with provider `fake` runs the whole pipeline with a scripted engine and no model calls.

## Agents

An agent belongs to a person. Built-in agents (`created_by = 'system'`) are shared; every other agent has an `owner_user_id` and exists only in that person's projects (`store/agents.go`).

- Look an agent up as the project may use it: `q.ProjectAgent(ctx, projectID, slug)` and `q.ProjectAgents`. Plain `q.Agent(ctx, slug)` is only for the built-in team by its fixed name (`"reviewer"`, `"security"`, …).
- What a person may see is `q.AgentsFor(userID)` / `q.AgentFor`; its figures count only that person's projects.
- The built-in team ships in `seed.go`, but the admin can edit it: a row with `edited_at` keeps its text over an update.
- Only a project's owner approves a new agent (`e.ownerActs`). Only an agent's owner, or the admin for a built-in one, changes its stage.
- Before starting a run, ask `e.roomFor(ctx, kind, id)`, not `hasCapacity`: it also holds one person to their share of the workers.
- Workers cannot reach PostgreSQL or Redis. Each run gets a Docker network of its own (`engine/runnet.go`), cut from `WORKER_SUBNETS`, with only its worker and the orchestrator on it.

## Providers and models

Everything that differs between Anthropic and OpenAI is behind `llm.Provider` (`internal/llm`): calls, key format, error meanings, the paths a worker may reach, the worker's environment. Outside that package no code names a provider; `main.go` lists them. To add one, implement the interface, add it to `catalog.json` and `main.go`, and give the worker a runner for its engine.

- An agent's `model` is a tier (`opus`, `sonnet`, `haiku`; shown as Strongest, Balanced, Fastest) or an exact model id. `e.pick(ctx, payer, agent, choice)` (`engine/models.go`) turns it into a provider and a model id for whoever pays; `startRun` and `e.ask` do that themselves.
- A tier follows the newest model of its line in the provider's own list. Never write a model id in code. `internal/llm/catalog.json` holds what the providers' lists do not say: prices, which line a tier is, and a fallback for when the list cannot be read. A new model works without a change there, but is priced by guess until it has a price.
- The proxy (`modelProxy`) counts and stops a run's spending for an engine that cannot (`llm.Meter`).
- After changing the Codex version or `worker/src/runners/codex.ts`, run `scripts/dev/codex-check.sh`.
