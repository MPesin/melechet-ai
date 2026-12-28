# Melechet AI

**A self-hosted AI software factory with human approval at every key step.**

Melechet AI is an open-source platform that turns a plain-language request into
reviewed, merged code. Specialised AI agents write the requirements, plan the
work, build in parallel, and check quality and security, while people approve
the story, the plan and the result. It runs on your own computer, with budget
limits and support for both Anthropic and OpenAI models.

You write what you want in the web app, and can watch and talk to the agents
while they work. Work you put on a schedule is the one exception to the
approvals: you approve it once, by creating the schedule, and from then on
agents do it, check it and merge it by themselves.

![Asking for something, approving the story and the plan, and agents starting on the tasks](docs/images/ticket.gif)

Your projects, conversations and API key stay on your computer. What an agent
reads or writes while it works goes to the company whose model it uses,
Anthropic or OpenAI, and you pay that company directly for it.

## Install

You need [Docker](https://docs.docker.com/get-started/get-docker/) on Linux,
macOS or Windows, about 4 GB of free memory and 10 GB of free disk space, and an
API key from
[Anthropic](https://platform.claude.com/settings/keys) or
[OpenAI](https://platform.openai.com/api-keys). A Claude or ChatGPT
subscription is not an API key and cannot be used.

```
curl -fsSL https://raw.githubusercontent.com/MPesin/melechet-ai/main/install.sh | bash
```

| On | First |
|---|---|
| **Linux** | Nothing on Ubuntu and Debian, where the script installs Docker if it is missing. Elsewhere, install [Docker Engine](https://docs.docker.com/engine/install/) |
| **macOS** | Install and start [Docker Desktop](https://docs.docker.com/desktop/setup/install/mac-install/) |
| **Windows** | Run `wsl --install` in PowerShell, open Ubuntu from the Start menu, and paste the command there. The script installs Docker inside it |

The script downloads the project to `~/melechet-ai`, then builds and starts the
app. It asks which port the app should use, and for the email address and
password you want to sign in with. It says what it needs `sudo` for before it
uses it. The first build takes several minutes.

The installation is tested on Ubuntu and Debian. macOS and Windows are new and
not yet tried on real machines:
[tell us](https://github.com/MPesin/melechet-ai/issues) how it went.

Then:

1. On the same computer, open the address the script shows at the end. It is
   `https://localhost:` followed by the port you chose, 8767 if you pressed
   Enter. The browser warns about the certificate the first time, because your
   own computer made it. Accept it.
2. Open **Settings** and save your API key.
3. Create a project and write what you want done. **Tutorials**, in the menu,
   explains every page.

**Know what you are installing.** The app can start and stop containers
through Docker, which amounts to full control of the computer it runs on.
Agents themselves run in separate containers without that access. The
[security model](#security-model) has the details. The app listens on your
computer only; nothing is reachable from another one.

| To | Run, in the `~/melechet-ai` folder |
|---|---|
| Stop it | `docker compose down` |
| Start it | `docker compose up -d` |
| Update it | The install command again, or `git pull && ./install.sh` |
| Check it | `scripts/verify.sh` |
| Back it up | `sudo scripts/backup.sh /path/to/backups` (macOS: without `sudo`), and keep a copy of `.env` and of the key it names in `MASTER_KEY_FILE` elsewhere |
| Choose a new password | `docker compose exec orchestrator orchestrator account password you@example.com` |
| Use a project with Git | `scripts/trust-certificate.sh` once, then the project's **Code** section |
| Remove it and **everything it stored** | `docker compose down -v`, then delete the folder, and the two that `.env` names in `DATA_DIR` and `MASTER_KEY_FILE` |

Settings are in `.env`, each explained there. After a change, run
`docker compose up -d`. To move the app to another port, for example, change
`HTTPS_PORT`.

<details>
<summary>Reading the script first, or installing by hand</summary>

```
git clone https://github.com/MPesin/melechet-ai.git
cd melechet-ai
less install.sh
./install.sh
```

By hand, instead of the script, on Linux, with Docker Engine, its Compose plugin and your user in the `docker` group:

```
scripts/init-env.sh                        # .env, with fresh passwords
sudo scripts/setup-host.sh                 # the data folder and the encryption key
docker compose build orchestrator worker
docker compose up -d
docker compose exec orchestrator orchestrator account add you@example.com "Your Name"
```

</details>

To run it for other people, on a server, see [docs/server.md](docs/server.md).

## What it looks like

**Watch any agent while it works.** Every message and tool call appears as it
happens, and other agents review the result.

![An agent's messages appearing live, then the review and security check](docs/images/watch.gif)

**Accept the result and take it with you.** An agent tries each acceptance
test before you are asked. The files are an ordinary Git repository.

![Accepting a finished ticket, opening a file, and the project's Git address](docs/images/result.gif)

**Have work done at set times.** Reminders, briefings, or work that runs by
itself and is reviewed before it is merged.

![Setting up a briefing for chosen days](docs/images/schedule.gif)

<sub>Recorded in the app with scripted agents, and with the waiting shortened.
Real agents take minutes, not seconds, and cost what their model costs.</sub>

## How a ticket moves

| Step | Who | What happens |
|---|---|---|
| Intake | Manager (strongest model) | Your request becomes a story with acceptance tests |
| Story review | **You** | Approve, or send back with feedback |
| Planning | Planner (strongest model) | Small tasks with dependencies, agent and model tier |
| Agent review | **You** | Only when the plan needs a new agent: approve its definition |
| Plan review | **You** | Approve, or send back |
| In progress | Builders, Reviewer, Security, Release Manager | Each task: implement in its own clone, review, security check, merge into `main` with tests |
| Acceptance | Reviewer (fastest model), then **you** | An agent checks every acceptance test first. You confirm only the ones it could not pass, then accept or send back |

Agents run on Claude models with an Anthropic API key, or on GPT models
(through Codex) with an OpenAI one. Each agent can be edited and given its own
model on the **Fleet** page. The defaults, strongest, balanced and fastest,
follow each company's newest models by themselves; the admin can hold one at a
chosen model (**Admin > Default models**).

### Bigger than one ticket: briefs

Give a project a brief (an idea or specification, typed or as text,
Markdown or PDF files) and the Manager proposes the tickets it splits into,
with the order they depend on. You review the breakdown like a plan: edit,
drop, add, reorder, or send it back with a comment. After approval each
ticket opens when the tickets it comes after are done, a few at a time, and
then goes through the steps above.

The state machine is Go code and PostgreSQL rows, never a model's memory. A
failed step is retried twice; a task sent back three times fails the ticket,
which you can retry from the web app.

## How it works

A Go server holds the state of every ticket in PostgreSQL and decides which
agent runs next. Each agent run is a container of its own that works in its
own copy of the project, reports what it does as it goes, and answers in a
fixed format that the server checks. The web app talks to the same server.

[docs/architecture.md](docs/architecture.md) explains the parts, follows one
ticket through the code, and says where to find things.

## Security model

- **A project is private to its people.** It belongs to the person who
  created it; others see it only if the owner adds them (the People section
  of the project page). Every API request that names a project, or anything
  inside one, is checked against the caller's memberships before its handler
  runs, and answers 404 otherwise. Live updates and notifications reach only
  a project's people. `scripts/test-db.sh` calls every route of the API as a
  stranger and fails on any leak.

- **A person joins a project by accepting an invitation.** The owner invites
  an email address; whoever signs in with it accepts or declines. Inviting
  answers the same whether or not an account exists, and sharing with a
  person works only for someone already in one of the owner's projects, so
  neither can be used to find out who has an account.
- **The admin sees accounts, not content.** The Admin page lists who has an
  account and what they use, suspends and restores accounts, stops anything
  shared, and opens or closes sign-up. Suspending signs the person out, stops
  their runs and disables their links. A person can delete their own
  account, with all their projects, files, key and profile.
- **One person cannot load the API for all**: 1200 requests a minute each.
- **Nothing leaves a project unless its owner shares it.** The owner can
  share one artifact with a named person, who opens it signed in, or through
  a link that needs no sign-in (`/s/<token>`). A share is fixed when made: a
  file at its commit, a document as a copy of its text. Only the hash of a
  link's token is stored; the link is shown once. A shared file is always a
  download, link requests are limited per address, and stopping a share
  ends access at once.
- **An agent a person adds is theirs alone.** The built-in team is shared.
  Any other agent belongs to the owner of the project it was made in, works
  only in that person's projects, and is not listed, offered or shown to
  anyone outside them. Only the owner approves a new agent or changes one.
  An added agent always runs in the platform's worker image.
- **Nobody takes the whole platform.** One person's key pays for a few runs
  at a time (`MAX_RUNS_PER_PERSON`); a person may own a limited number of
  projects, and a project holds a limited number of schedules and people.
- **Each person uses their own API key, from Anthropic or OpenAI, and pays
  that company themselves.** The platform has no key and does not pay for or
  resell usage. Only an ordinary API key is accepted; a subscription sign-in
  token is refused, as Anthropic's terms require. A ticket, a brief and a
  schedule are each paid with one person's key: whoever started it when they
  have a working key, otherwise the project's owner. The ticket shows whose.
- **A key never leaves the orchestrator and is never shown again.** It is
  encrypted with its own data key, wrapped by the master key, in the `app_pii`
  database; every decryption is audited. The API returns only its last four
  characters and its standing. A worker gets a random token valid for its run
  only. The orchestrator's proxy swaps it for the key of the person who pays
  for that run, forwards only the paths an agent needs, and only to that run's
  company, and the token stops working the moment the run
  ends.
- **A key that stops working pauses work, it does not fail it.** When
  the company refuses a key or its account is out of credit, the owner is
  told, tickets paid with it pause with the reason, and nothing more is sent
  with that key until its owner replaces it or checks it again.
- **Workers are isolated, from the host and from each other.** One container
  per run, non-root, no capabilities, no new privileges, 2 GB and 2 CPUs.
  Each run has a Docker network of its own with only its worker and the
  orchestrator on it: a worker reaches the orchestrator and nothing else, not
  PostgreSQL, Redis, the internet or another person's worker. Inside its
  container an agent runs without permission prompts.
- **Before strangers use it, run workers under gVisor.** With Docker's
  default runtime a worker shares the host's kernel, and the orchestrator
  that starts workers holds the Docker socket. `scripts/install-gvisor.sh`
  installs gVisor; then set `WORKER_RUNTIME=runsc`. The script has not been
  run on the development machine, so read it first.
- **Outgoing traffic is filtered.** Workers reach the web only through a
  proxy in the orchestrator. A scheduled run reaches only the sites its
  schedule lists; other runs reach any public site; no run reaches a private
  address, only ports 80 and 443 are open, and one run moves at most
  `EGRESS_MAX_MB_PER_RUN` through the proxy. A repository is imported only
  from a public https address, checked the same way, within five minutes and
  `MAX_REPO_MB`.
- **Codex enforces less by itself.** Codex, which runs OpenAI's models, cannot
  be held to an agent's list of tools (except web search) or to a spending
  limit. The container is the boundary for the first; for the second, the
  proxy counts what each call cost and refuses more once the run's limit is
  reached, so a run can pass its limit by one call.
- **The orchestrator holds the Docker socket**, which is root-equivalent on the
  host. That is what lets it start workers.
- **Encryption at rest:** transcripts and messages are encrypted in the
  application (AES-256-GCM). Profile fields live in a separate database with a
  per-user key wrapped by the master key, and every read is audited. The master
  key is a file outside the database: back it up separately, because losing it
  loses that data.
- **Budgets are hard.** Each run has a spending cap, and when a project reaches
  its budget no new run starts until you raise it.

This stack is not suitable for regulated data such as patient records.

## Versions

Releases are git tags; see [CHANGELOG.md](CHANGELOG.md).

## Contributing and licence

[CONTRIBUTING.md](CONTRIBUTING.md) says how to build and test a change, and
[docs/architecture.md](docs/architecture.md) how the code fits together.
Report a security problem privately, as [SECURITY.md](SECURITY.md) explains.

Melechet AI is under the [Apache License 2.0](LICENSE). The worker image it
builds on your computer includes Anthropic's Claude Agent SDK and OpenAI's
Codex CLI, which come from those companies under their own terms.
