# Changelog

Versions follow semantic versioning. While the major version is 0, minor
versions may change the API.

## 0.40.0

- Files open as what they are: pictures, fonts (a sample in every script the
  font has), Markdown, CSV and TSV as a table, JSON indented, and code with
  line numbers and colours. **Source** shows the plain text.
- A message says when a file is too large to show, to colour or to send, or
  when only the first rows of a table are shown. **Download** now gives the
  real file for one that is not text, instead of a note about it.
- A shared link opens a page that shows the file, with **Download**. Anything
  but a browser, such as `curl`, still gets the file itself. **Shared with
  me** has **Open**.
- API: artifacts have `not_shown` and `size`, and `media_type` also names
  pictures and fonts.

## 0.39.6

- Pages no longer show "Could not load" for a moment when an agent starts. The
  browser drops its requests when Docker adds the agent's network; the app now
  repeats a read that was cut off.

## 0.39.5

- `install.sh` works with Docker Desktop, for macOS, and inside WSL2 on
  Windows. With Docker Desktop everything is kept in `~/.melechet-ai` and no
  `sudo` is needed. Not yet tried on a real Mac or Windows computer.
- `scripts/verify.sh` and `scripts/backup.sh` no longer need Linux-only tools.

## 0.39.4

- `install.sh` asks which port the app should use, and offers one that is
  free. `curl … | HTTPS_PORT=9443 bash` answers it in advance.
- The README tells you to open the address the script shows, not a fixed one.

## 0.39.3

- `.env` holds only what a home installation uses. The settings for a public
  address, email, Google sign-in and sign-up are explained in
  `docs/server.md`, to be added when they are needed. A `.env` that exists
  keeps working as it is.

## 0.39.2

- One command installs Melechet AI, and updates it: `curl -fsSL
  https://raw.githubusercontent.com/MPesin/melechet-ai/main/install.sh | bash`.
- `install.sh` stops when Melechet AI is already installed in another folder,
  or when databases of an earlier installation have lost their `.env`, instead
  of starting a second copy over them.

## 0.39.1

- The README shows the app in use, in GIFs recorded from the app itself by
  `scripts/dev/record-demo.sh`.
- For people who want to work on the code: `docs/architecture.md` explains the
  parts and follows one ticket through the code; `CONTRIBUTING.md` starts with
  a first hour that needs no API key; issue and pull request templates.
- The scripted test engine follows a project's `.scripted.json`, when it has
  one.

## 0.39.0

Ready to be installed by anyone on their own computer, as open source.

- `./install.sh` does the whole installation on a Linux computer: it checks
  Docker (and installs it on Ubuntu and Debian), creates the settings, builds,
  starts, and makes the first account. Run it again after `git pull` to
  update.
- Melechet AI is under the Apache License 2.0, and the footer says so.
- The README starts with installing on your own computer. Running it on a
  server moved to `docs/server.md`. New: `CONTRIBUTING.md`, `SECURITY.md`.
- `scripts/install-docker.sh` works on Debian too.
- `scripts/verify.sh` checks a server's hardening only with `--server`, or
  when the app is served beyond the computer itself. It no longer fails a
  personal computer for running SSH or another web server.

## 0.38.0

Code goes in and out of projects.

- **Code**, on the project's page: download the files as a zip, or use the
  project with Git. Each person makes an access token for a project, which Git
  asks for as the password and which opens nothing else.
- A project's owner can push a folder from their computer or a private
  repository into a new project, and go on pushing to it while the team works.
  The platform never needs a password for GitHub or another site.
- When someone pushes while a task is being merged, the merge is done again on
  top of the new code instead of failing.
- `scripts/trust-certificate.sh` makes Git trust the certificate of a
  Melechet AI on your own computer.
- Links inside notices, such as "add an API key in Settings", work again.
- API: `/projects/{projectId}/code`, `/code/token` and `/code/archive`.

## 0.37.0

Agents can work with OpenAI's models as well as Anthropic's, and new models
are used without an update.

- **Settings > API keys** takes a key from Anthropic, from OpenAI, or both; one
  is enough. With both, **Default models from** chooses whose models agents
  use and who bills you. Work never moves to the other company by itself.
- Agents on an OpenAI model run on Codex, with the team's tools (messages,
  decisions, schedules). The platform counts what each call costs and stops a
  run at its limit, which Codex cannot do itself.
- The default models are now called Strongest, Balanced and Fastest and follow
  each company's newest model by themselves. The admin can hold one at a fixed
  model. **A model chosen as a default before this version is reset to the
  newest.**
- A ticket or schedule whose agent needs a key that cannot be used pauses with
  the reason instead of failing.
- API: `/me/api-key` is replaced by `/me/api-keys` and
  `/me/api-keys/{provider}`; `/me/default-provider` is new; `GET /models` and
  `PUT /admin/models` describe each default per provider.
- `MODEL_OPUS`, `MODEL_SONNET`, `MODEL_HAIKU` and an `ANTHROPIC_API_KEY` left
  in `.env` are no longer read.
- For developers: everything that differs between providers is behind one
  interface, `internal/llm`; `scripts/dev/codex-check.sh` checks the real Codex
  CLI without a key; the test stack also runs without root.

## 0.36.1

- Dragging the line beside the sidebar to the left moves the sidebar into the
  empty space of a wide screen and gives the page that room. The sidebar gets
  narrower only once it is at the window's edge.

## 0.36.0

- The line between the sidebar and the page can be dragged to make the sidebar
  wider or narrower. The width is remembered; a double click resets it, and
  the arrow keys and Home work too.

## 0.35.1

- On a wide screen the sidebar no longer sits alone at the window's edge: it
  is centred together with the page, and the top bar lines up with both.

## 0.35.0

The page frame is rebuilt, and the points of the UI review of 2026-12-24 are
fixed.

**Layout**

- One sidebar on every page, always the same width: the menu (Projects, Fleet,
  Usage, Schedules, Tutorials) at the top, then the project's navigation or
  the list of tutorials. On a phone it is a menu opened from the top bar.
- Every page and the footer share one centred column, 1200px at most, so pages
  no longer jump sideways. Opening a chat or a file does not move it.
- The button beside the logo folds the sidebar to a strip of icons.
- A new page opens at its top; Back, Forward and reload return to where you
  were. Focus goes to the new page's heading, and back to what opened a side
  panel when it closes. New: "Skip to content".

**Projects**

- Each project's card says how many tickets need you and how many are being
  worked on. Projects that need you come first, and the list updates live.
- On a project's page Tickets come before Briefs, and the writing tips fold to
  one line until the request box is used.
- API: `Project.tickets_needing_you` and `Project.tickets_working`.

**Forms**

- A field that stops a form is marked and read out with its message. Accept,
  Add, Invite, Share, Send and others are no longer greyed out: they say what
  is missing. Accept still refuses while a test is unticked.
- Deleting, removing, stopping and leaving unsaved input ask in the app's own
  dialog, with buttons that say what they do.

**Look**

- Fleet, Usage and the schedule history work on a phone; wide tables show a
  shaded edge when there is more to the side.
- Dark mode: the notification count and Stop are readable. Retired agents are
  muted instead of faded, and failed work has a solid red mark.
- Larger targets for "?" buttons, small links and, on touch, the top bar.

**Development**

- Four Claude Code agents in `.claude/agents/`: `layout-architect`,
  `fullstack-engineer`, `accessibility-engineer`, `visual-designer`.

## 0.34.0

- A footer on every page and on the sign-in page: email, GitHub, LinkedIn,
  website and the copyright line. Its details are in `web/src/lib/owner.ts`.

## 0.33.0

Each agent is edited from the list on the Fleet page.

- A pencil at the end of each row opens that agent's form; saving returns to
  the list.
- Choosing a model for an agent that does tasks now makes it run on that
  model in tickets. Before, the planner's pick still won until a separate box
  was unticked.
- The **Models** section moved from the Fleet page to the Admin page, as
  **Default models**: it is not needed to edit an agent.

## 0.32.0

Agents can be edited, and moved to a new model, in the web app.

- **Edit agent** on an agent's page: name, purpose, instructions, model, and
  for an added agent its skills and tools (`PATCH /agents/{slug}`). The owner
  edits their own agents, the admin the built-in team. An edited built-in
  agent keeps its text over updates; **Restore the original** undoes it.
- Agents follow a model tier (Opus, Sonnet, Haiku) unless set to one exact
  model. The **Models** section of the Fleet page shows what each tier stands
  for, says when a newer model is out, and lets the admin switch
  (`GET /models`, `PUT /admin/models`). The list comes from Anthropic.
- An agent that does tasks can always run on its own model instead of the
  one the planner picks per task.
- The defaults are Claude Opus 5.6 and Claude Sonnet 5.6, and existing agents
  move to them. Opus 5.6 needs 30-day data retention at Anthropic: an
  organisation with zero data retention sets the Opus tier back to 5.5.
- The request box says what helps the team: describe the problem, not how to
  build the solution.
- Every Claude model has its own price for calls booked by tokens; one the
  platform does not know yet is booked at an estimate instead of zero.

## 0.31.0

Sign-in cleanup; nothing changes for the people using it.

- The sign-in endpoints are in `openapi.yaml` (tag `auth`, `security: []`),
  so other clients get them typed. `GET /auth/options` publishes the
  password rule (`password`), and a refused password names what it lacks
  (`password_needs`). The web forms take the rule from there.
- The email-link pages are routes in the web app's one router.
- One rate limiter for sign-in, API calls and share links; fewer database
  round trips when signing in, on every API call and in Settings.

## 0.30.0

The platform keeps its own accounts. Authentik is gone: a person signs in on
the web app's own first page ([docs/sign-in.md](docs/sign-in.md)).

- Wrong two-factor codes count per account across sign-in attempts (10 in
  15 minutes, then 429); a reset email is sent after answering, so the time
  taken says nothing about the address; lockouts survive a flood of other
  keys; return paths refuse control characters.
- `GET /me/sign-in` has `google_available`. Expired email links are swept
  with expired sessions.

- A new password needs at least 10 characters, with a capital letter, a
  small letter, a number and a symbol, and no spaces; the forms say what is
  missing.
- Sign in with an email address and password (argon2id), or with Google
  (`GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`). A wrong address and a wrong
  password get the same answer.
- Connect a Google account, any Google account, under **Settings** after
  the current password (`POST /me/google/connect`, `/disconnect`;
  `SignInMethods.google_email`). Google sign-in joins an existing account by
  itself only for an address Google is authoritative for (Gmail, or Google
  Workspace), as Google's documentation says.
- The first page puts the email and password first, then "or" and
  **Continue with Google** with Google's mark and button colours, and
  "New here? Create an account" below.
- Two-factor sign-in with an authenticator app, with ten one-time recovery
  codes; turned on and off under **Settings** → **Sign-in and security**,
  where a person also changes their password.
- Create an account with an email address: a link is sent, and the account
  exists only once it is followed. "Forgot password?" sends a link too. Both
  need an email service (`SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`,
  `SMTP_PASSWORD`, `SMTP_FROM`, `SMTP_TLS`); without one they are off and the
  page says so. **Admin** shows whether email and Google are set up and can
  send a test email (`POST /admin/test-email`).
- New API: `GET /me/sign-in`, `PUT /me/password`, `POST
  /me/two-factor/setup`, `/enable`, `/disable`, `/recovery-codes`;
  `PlatformSettings` gains `email_ready` and `google_ready`. The sign-in
  endpoints before a session (`/api/v1/auth/*`) are in docs/sign-in.md.
  `GET /api/v1/auth/login` and `/callback` are removed.
- Other clients send `Authorization: Bearer <session token>`, a token the
  sign-in endpoints return when asked; OIDC access tokens are no longer
  accepted (`OIDC_EXTRA_AUDIENCES` is gone).
- An address belongs to one account at most. An account made on the web is
  never the admin: the admin's is made on the server with `orchestrator
  account add`, which with `password`, `admin` and `two-factor-off` manages
  accounts there.
- Limits: 30 sign-in requests a minute per network address, 10 wrong
  passwords per address signed in with in 15 minutes, 5 codes per two-factor
  step, 3 emails an hour per address.
- The test stack catches its email in Mailpit (`scripts/test-stack.sh mail
  ADDRESS`); `scripts/dev/login.py` signs in with `LOGIN_EMAIL`.

Upgrading: the `authentik-server` and `authentik-worker` containers, the
`authentik_data` volume and the `authentik` database are no longer used.
Remove `AUTH_DOMAIN`, `AUTH_URL`, `AUTHENTIK_*`, `OIDC_*` and
`ALLOW_UNVERIFIED_EMAIL` from `.env`, and set `SMTP_HOST` empty unless a mail
service is set up. Existing accounts keep their projects; give the admin's a
sign-in address and password with `docker compose exec orchestrator
orchestrator account admin you@example.com`. Other accounts whose address
was confirmed sign in after `account password EMAIL`, a password reset, or
Google with the same address.

## 0.29.0

Ready for people you do not know, with the admin's tools to run it. The API changes.

- A person joins a project by accepting an invitation. The owner invites an
  email address (`GET`, `POST /projects/{projectId}/invites`, `DELETE
  /projects/{projectId}/invites/{inviteId}`); the invited person sees it on
  their Projects page and accepts or declines (`GET /invitations`, `POST
  /invitations/{inviteId}/accept`, `/decline`). `POST
  /projects/{projectId}/members` is removed. Inviting answers the same
  whether or not an account uses the address.
- Sharing with a person works only for someone in one of the owner's
  projects; every other address gets the same refusal.
- An Admin page for the platform's admin: every account with what it uses
  (`GET /admin/accounts`), suspend and restore (`POST
  /admin/accounts/{userId}/suspend`, `/restore`), everything shared (`GET
  /admin/shares`), and whether sign-up is open (`GET`, `PUT
  /admin/settings`). The admin sees no project content.
- Suspending an account ends its sessions, stops its runs, pauses work its
  key pays for, disables its shared links and cuts its live stream.
- A person can delete their own account (`DELETE /me`, confirmed with their
  email address): their projects, repositories and work directories, their
  API key and profile. The admin's account cannot be deleted.
- An email address is matched (for invitations and sharing) only when the
  sign-in service confirmed it, at every sign-in and not only the first.
- When an account is deleted, what its key was charged is not counted as
  anyone else's spending, and owners whose key takes over are told.
- Sign-up is a setting the admin changes; `SIGNUP` in `.env` is only the
  default until they do. A new account is admitted only when the sign-in
  service says its email address was confirmed (`ALLOW_UNVERIFIED_EMAIL=1`
  turns that off, for a test stack).
- Each person may make 1200 API requests a minute; more get 429.
- `scripts/backup.sh` writes both databases and the data directory, never
  the master key.
- The README has a list of what to do before opening sign-up.
- New tutorial "Running the platform"; "People in a project" now describes
  invitations.

## 0.28.0

Sharing an artifact outside its project.

- A project's owner can share one artifact: with a person who has an
  account ("Share with person"), or through a link that anyone holding it
  can open without signing in ("Make a link"). New endpoints `GET` and
  `POST /artifacts/{artifactId}/shares`, `DELETE /shares/{shareId}`,
  `GET /shares/{shareId}/file`, `GET /shared-with-me`, and the public
  `GET /s/{token}`.
- What is shared is fixed when it is shared, and is what the owner saw:
  text as a copy, a file that is not text (a PDF) at its commit. Later
  changes in the project do not change it. The copy is dropped when sharing
  stops.
- `GET /projects/{projectId}/shares` and the project page's "Shared outside
  the project" section list everything a project shares, for its owner.
- Sharing the same artifact with the same person again returns the share
  there is, and a person is notified about a project's shares at most once
  a day.
- A link's address is returned once, when it is made; only the hash of its
  token is stored. Requests for links are limited to 60 a minute per
  address, and a missing, stopped or expired link all answer the same.
- The person something is shared with is notified and finds it under
  "Shared with me" in the account menu. They see that one artifact and
  nothing else of the project.
- "Stop sharing" ends a share at once. Whoever shared it, the project's
  owner and the platform's admin may.
- A project shares at most 200 things at a time.
- New tutorial "Share a file or document".

## 0.27.0

Workers are kept apart from each other, and what the platform fetches is
bounded.

- Each agent run gets a Docker network of its own, with only its worker and
  the orchestrator on it (`WORKER_NETWORK_PER_RUN`, on by default; blocks
  are cut from `WORKER_SUBNETS`, 10.213.0.0/16 by default). Before, every
  worker sat on one network and could reach anything another worker
  listened on. A network is removed when its run ends, and a leftover one by
  the health check. After a restart the orchestrator rejoins the networks of
  runs still under way.
- `WORKER_RUNTIME` runs workers under another OCI runtime;
  `scripts/install-gvisor.sh` installs gVisor (`runsc`). Not yet run on the
  development machine.
- One run moves at most `EGRESS_MAX_MB_PER_RUN` (2000 MB by default)
  through the web proxy.
- A repository is imported only from a public https address on the standard
  port, with no user name or password in it. The address is checked and git
  connects to exactly the address that was checked, follows no redirect and
  speaks only https. The copy must finish within five minutes and be no
  larger than `MAX_REPO_MB` (500 by default). Before, the orchestrator, which
  sits on the database's network, would clone any https address.

## 0.26.0

Agents, limits and usage per person. The API changes.

- An agent a person adds belongs to them: to the owner of the project it
  was made in. It works only in that person's projects and is not listed,
  offered to a planner, named in a prompt or shown to anyone outside them.
  The built-in team stays shared. Before, every agent, with its
  instructions, was visible to and usable by everyone.
- `GET /agents` and `GET /agents/{slug}` return only what the caller may
  see, and count runs, failures and cost only in the caller's projects.
  `Agent.can_change` says whether the caller may change its stage: the
  admin for a built-in agent, the owner for any other.
- Only a project's owner approves a new agent, at the ticket's Agent review
  step or in chat (403 for a member). Before, anyone could approve an agent
  from their own project's chat, after which every project could use it.
- From chat, only the project's owner defines an agent, and only the
  built-in team carries out an approval. An agent that is not approved yet
  cannot be chatted with, asked or messaged, and its name and purpose are
  not put into any prompt. A name that is taken gets a number.
- An agent answers a question (`ask_agent`), receives a message, or is
  named in a plan only in a project that may use it. Before, a worker could
  ask any agent by name and read its instructions in the answer.
- An added agent always runs in the platform's worker image. Before, its
  definition could name any container image.
- One person's key pays for at most `MAX_RUNS_PER_PERSON` agent runs at a
  time (3 by default); more work waits its turn.
- A person may own at most `MAX_PROJECTS_PER_PERSON` projects (20 by
  default); a project holds at most 30 live schedules and 25 people.
- `Usage.paid_by_you`: what the caller's own key was charged, in any
  project, today, this month and in all. Each model call now records who
  was charged (`agent_runs.payer_user_id`, `chat_calls.payer_user_id`).

## 0.25.0

Each person works with their own Anthropic API key. The API changes.

- The platform no longer has an API key. `ANTHROPIC_API_KEY` in `.env` is
  not used; one found at the first start after the upgrade is moved to the
  admin's account, and can then be removed from `.env`.
- Settings has an "Anthropic API key" section: save, replace, remove, and
  "Check again". New endpoints `GET`, `PUT` and `DELETE /me/api-key` and
  `POST /me/api-key/check`. The key is checked with Anthropic before it is
  saved, stored encrypted with its own data key, and never returned: only
  its last four characters and its standing (`ApiKey`).
- Only a Claude Console API key is accepted. A Claude subscription sign-in
  token (`sk-ant-oat…`) and an admin key are refused, and neither is sent to
  Anthropic.
- Each ticket is paid with exactly one key: that of whoever started it when
  they have a working key, otherwise the project owner's. `TicketDetail.payer`
  says whose, and the ticket page shows it. The same rule holds for a brief
  and its tickets, a schedule and its runs, and a chat message. With no
  working key, creating one answers 409. New columns `payer_user_id` on
  tickets, briefs and schedules.
- A person with no key can work in a project they were added to, on the
  owner's key. When they leave, what they paid for there goes to the owner.
- A chat answer is paid by whoever asked, also about a ticket someone else
  pays for. A schedule is paid by whoever created it or changed it last.
- The worker proxy sends a run's requests with its payer's key, and forwards
  only `POST /v1/messages`, `POST /v1/messages/count_tokens` and `GET
  /v1/models` (and one model by its id), matched exactly on the path as
  sent. Before, a worker could reach any path of Anthropic's API.
- When Anthropic refuses a key (401) or its account is out of credit (402,
  or the "credit balance" message), the key is marked, its owner notified
  once, and nothing more is sent with it. Tickets paid with it pause with
  the reason and no attempt is counted; schedules paid with it pause. Work
  continues when the key works again.
- Codex agents run only in the admin's projects, because their key is
  placed inside the worker.
- The test stack has a stand-in for Anthropic's API, so keys can be tried
  without a real key or cost.
- New tutorial "Your Anthropic API key".

## 0.24.0

The web app after a UX and a design review. The API changes: `Ticket.queue` has a new
value. The UX fixes and the first three design steps (type scale and control
borders, page width, labels and headings) were already inside the 0.23.0 tag
but are not described there; they are listed here.

Fixes from the UX review:

- Cancelled tickets have their own list, **Cancelled**, instead of sitting
  under **Finished** (`Ticket.queue` gains `cancelled`).
- On a phone the top bar's links sit on a second row; Schedules and
  Tutorials were hidden off the edge.
- Fleet's spend today and this month count from midnight and the 1st in
  your timezone, as Usage does, instead of UTC. Its cost and runs say they
  leave out chat answers, which is why Usage can show more.
- Dates are written one way everywhere, day first on a 24-hour clock
  ("27 Nov, 08:00"), as the server writes them.
- `/projects` opens the projects list instead of "Page not found"; New
  project no longer scrolls sideways.
- A schedule's sites are listed under its instruction instead of in an
  unreadable tile; its history says "Ticket #n" and shows "What happened"
  as formatted text; paused notes no longer repeat themselves.
- A scheduled run's ticket shows its date first in the sidebar and folds
  the schedule's instructions; a cancelled ticket shows no progress row (the
  server does not record where it stopped); on a phone the progress row names
  the current step.
- Long project memory entries show two lines with **Show more**; file paths
  wrap after a "/"; every browser tab is named after its page.

Design:

- One type scale (seven `--fs-*` tokens in `theme.json`) and one label
  style; a page's own sections read as sections; headings inside written
  text are in sentence case.
- Inputs, buttons and switches have a border at 3:1 contrast
  (`field-border`).
- Data pages use the width of a wide screen, left-aligned; long text keeps
  a readable line and single forms stay narrow.
- Section explanations moved behind a **?** beside the heading.
- Send buttons stay pressable and say what is missing beside them, instead
  of the browser's popups; buttons that are busy or have nothing to save look
  switched off. Negative spending limits on a schedule are caught with the
  rest. A paused schedule's main button is **Resume**.
- One icon set (`components/icons.tsx`) replaces text glyphs; every fold
  opens with the same chevron on the left.
- Each agent has a coloured dot before its name; the name keeps the colour
  of its context. The dots follow the Light/Dark choice made in the app.
- Fleet leads with spend and what is running, with a compact health row
  and one "No runs" tile when nothing ran in a day; the Usage chart labels
  the highest day and today. The sidebar's Cancelled list shows its latest
  five, like Finished.

## 0.23.0

First step towards several people using one platform. The API changes.

- A project belongs to the person who created it (`projects.owner_user_id`)
  and is reached only by its people (`project_members`). Everything that
  existed goes to the first account, which is now the platform's admin
  (`User.is_admin`).
- Every API request that names a project, a ticket, a brief, a proposal, a
  schedule, a schedule run, a run or an artifact is checked against the
  caller's memberships before its handler runs, and answers 404 otherwise.
  The lists (`/projects`, `/schedules`, `/usage`, `/fleet/summary`,
  `/notifications`) hold only the caller's own.
- Live updates (`/stream`) are addressed to a project's people or to one
  person; before, every event went to every connected client.
- Notifications are per person: each person in a project gets their own,
  and push goes only to their devices.
- People in a project: the owner adds a person by email address and removes
  them; a member can leave. New endpoints `GET` and `POST
  /projects/{projectId}/members` and `DELETE
  /projects/{projectId}/members/{userId}`; `Project.role` says whether the
  caller is the owner or a member. Only the owner changes a project's
  settings (`PATCH /projects/{projectId}` answers 403 for a member).
- The timezone is per person. Agents and new schedules use the timezone of
  the project's owner.
- A briefing that covers "all projects" covers the projects every reader of
  it may see.
- Agents are still one registry for everyone, so changing an agent's stage
  is for the admin only (403 for others). Agents per person come in a later
  release.
- `SIGNUP=open` admits new accounts; the default stays closed, as before.
  An email address is found through a keyed hash, so adding a person does
  not need addresses stored in the clear.
- Two projects of different people may have the same slug.
- `scripts/test-db.sh` runs the Go tests with a throwaway PostgreSQL and
  Redis. A new test calls every operation of the API as a stranger and fails
  on any response that is not 404, or that contains the owner's data.
- `scripts/test-stack.sh` starts a second, throwaway stack on the same host
  (own databases, ports, images, worker network; scripted engine) and
  creates people in it. `INSTANCE` gives a stack its own worker-container
  label: before, two orchestrators on one host would each have removed the
  other's workers.
- New tutorial "People in a project".

## 0.22.0

- Workers no longer reach the internet directly. Their network is internal
  and reaches only the orchestrator; web traffic goes through a proxy there.
  A scheduled run reaches only the sites its schedule lists ("Sites it may
  reach", `allowed_hosts`), so it cannot send the project's data elsewhere.
  Ticket runs reach any public site. No run reaches a private address, and
  only ports 80 and 443 are open. A site a scheduled run was refused is
  shown on its page (`ScheduleRun.blocked_hosts`).
- A scheduled run's change is checked by the security agent after the
  reviewer and before the merge (new step `security`; its finding is
  `ScheduleRun.security`). A small change is checked in one model call in
  the orchestrator, about a cent; a large one by the agent in a worker.
- The instruction check also judges the schedule's sites, and runs again
  when they change.
- The Tutorials page explains schedule runs; it still described the
  ticket-based schedules of 0.20.
- The reviewer of a scheduled run is shown what the security agent required
  on an earlier round, and that comes before the instruction's wording, so
  the two no longer send a run back and forth until it fails.
- The web app is rebranded in the Mishkan palette with a Rashi mem mark.
- An appearance button in the top bar: Auto, Light or Dark.
- All web app text is in translation files (`src/i18n/locales/en/`), with
  number, money and date formats that follow the language. Only English
  exists today.
- `theme/theme.json` and `theme/mark.json` are the only source of the look;
  the colours, favicon, PWA icons and manifest are generated from them on
  every build. The ornament colour changes from gold to bronze.
- Tutorials link to each other inside the app.


- A work schedule no longer opens tickets. Each start is a schedule run with
  nobody in between: the schedule's agent (the builder by default) does the
  instruction in the project's files, the reviewer checks the change, and it
  is merged. A run that finds nothing new ends quietly; you are notified when
  a run changed files or failed.
- Each run has its own page: what happened, the files it changed, what the
  agent did, what the reviewer found, and the transcripts. A run still going
  can be stopped there, and nothing of it is merged.
- New Security agent. It checks a work schedule's instruction when the
  schedule is created or its instruction changes, and refuses one that is
  risky to run unattended; the schedule is then not saved. It also checks
  every task of every ticket after the reviewer approves it, before merge.
- Removed: the review levels of work schedules, the saved plan, and asking
  for a new agent on a schedule (a work schedule only takes approved
  agents). The limit per ticket is now a limit per run (`max_run_usd`).
  API: `Schedule.approval`, `plan_ticket`, `new_agent` and `max_ticket_usd`
  are gone; `ScheduleRun` gains `step`, `handoff` and `review`; new
  `/schedule-runs/{id}` and `/schedule-runs/{id}/cancel`; `Run.ticket_id`
  and `Artifact.ticket_id` are optional; task status `security_review`.
- Agents now see a schedule's full instruction. It used to be cut to 200
  characters, which kept them from changing one safely.

## 0.20.0

- A ticket can ask for a schedule in words ("every weekday at 8, collect
  the new postings", "remind me on Friday at 9"), without the schedule form.
  The story spells the schedule out (what, days, times, who, monthly limit),
  the plan has a task for it, and after you approve both the builder sets it
  up; the reviewer checks it is listed. A ticket can change, pause or start
  an existing schedule the same way.
- Your approval of the story and plan is the agreement. The platform refuses
  a schedule change from any other step, and from a ticket that a schedule
  opened. Every change is posted on the ticket and you are notified.
  Resuming and deleting remain yours, as does the review level: a schedule
  made this way asks you at every step until you relax it on its page.

## 0.19.0

- Agents now know the app. A built-in guide describes its pages, what you
  can do on each, and the rules behind tickets, briefs, schedules, agents
  and budgets. An agent reads the topic it needs (`read_guide`) before it
  tells you where something is or proposes something the app offers.
- In chat, an agent that can do what you ask does it, and otherwise tells
  you where to click, in the app's own words.
- An agent working on a ticket still cannot create a schedule or change a
  setting. When the work would be better on a schedule, or needs something
  else from the app, it sends you a message saying what it suggests and
  where to set it up.
- The guide is `orchestrator/internal/engine/guide/*.md`. Change it when a
  page, a label or a rule changes.

## 0.18.0

- The web app now shows formatted text: headings, bold, lists, links, code
  and tables written by agents (stories, plans, tasks, decisions, results,
  chat) appear formatted instead of as raw `**` and `-` marks. HTML in the
  text is still never interpreted.
- The Manager writes stories, acceptance tests and brief breakdowns in plain
  language for a non-developer: it addresses you as "you", avoids terms like
  "repo" or "commit", and describes what you get rather than how it is
  built.

## 0.17.2

- New project now has its own page (`/projects/new`). Clicking the Projects
  tab while creating a project goes back to the list, instead of staying on
  the form.
- Leaving the new project form after typing in it (a tab, a link, Back,
  Cancel, or closing or reloading the browser tab) asks first, since what
  you entered would be lost.

## 0.17.1

- The platform is now called Melechet AI: in the web app, the installed
  app's name, notifications, the sign-in page's application name and the
  author of merge commits in your projects. Nothing else changes. Your data,
  sign-in and installed app keep working as before.

## 0.17.0

- Briefs: give a project an idea or specification bigger than one ticket,
  as text and files (text, Markdown or PDF), when creating the project or
  later from its page. The manager proposes tickets from it, each with its
  request, where in the brief it comes from and which tickets it comes
  after, plus questions and the parts it left out. You edit, drop, add,
  reorder or send the breakdown back, then approve. Approved tickets open
  one after another: each when the tickets it comes after are done, at most
  2 at a time by default; "Start now" opens one early. Their intake and
  planner see the brief's summary and the whole list of tickets.
- The chat manager can turn a pasted specification into a brief
  (`propose_tickets`).
- API: `/projects/{id}/briefs`, `/briefs/{id}` (with `review`, `retry`,
  `proposals`), `/proposals/{id}` (with `start`). Each proposal carries its
  `state` and `waits_for`, worked out by the same rule the engine opens
  tickets by. A ticket's detail names the `brief` it came from.

## 0.16.0

- An agent checks the acceptance tests of every finished ticket before you
  are asked. The acceptance step lists only the tests it could not pass,
  with why each one needs you or what failed; the tests it verified are
  folded away with what it saw. When every test passed, accepting is one
  click. The check runs on the cheapest model, as the reviewer, and never
  closes a ticket itself (only a schedule set to accept automatically does).
  Tickets already waiting for acceptance get the check too. If the check
  does not finish, you confirm every test as before.
- The API reports the result as `acceptance_checks` on a ticket's detail:
  one `pass`, `fail` or `cannot_check` per acceptance test, with the
  evidence. `accept` is now listed among the run purposes.
- The task progress bar is filled again; the "Now / On a schedule" switch
  had taken over its colours.

## 0.15.1

- The Fleet page explains itself: a line on what the page is for, an
  explanation on each number when it is pointed at, focused or tapped,
  plainer captions, and a note on each column of the agent registry.

## 0.15.0

- PDF artifacts open in the artifact panel, shown by the browser's own
  viewer, with "Open in a new tab" and "Download". The API marks them with
  `media_type` and serves the file itself from
  `GET /api/v1/artifacts/{id}/file`, read from the project's main branch.
- The Artifacts section of a ticket folds away like the brief, and the
  folding sections show an arrow.
- Clicking the open ticket in the sidebar folds and unfolds its task list.

## 0.14.0

- The ticket page is rebuilt around what the ticket needs now. The overview
  shows one panel for the current state (a decision to make, the agents at
  work, a pause, a failure, or the result), then one line per task, the
  artifacts and the brief. Each task has its own page
  (`/tickets/{id}/tasks/{key}`) with its runs, files, decisions and reviews;
  `/tickets/{id}/history` lists every run, decision and working document.
  The sidebar lists the open ticket's tasks. Old `?tab=` and `?run=` links
  redirect.
- The API reports what the page used to work out: each ticket carries its
  `phase`, task `progress` and `failed_from`; a ticket's detail adds
  `steps`, `actions`, `active_runs` and `failure`; each task adds
  `blocked_by`, `active_run` and `error`. Tasks come back in plan order.
- A review step that a schedule approves by itself counts as working, not as
  waiting for you, in both `queue` and `phase`.

## 0.11.1

- Rules a second client would need moved behind the API: each ticket carries
  its `queue` (needs_you, working, finished), each artifact a `supporting`
  flag, and chat read marks are stored per user
  (`GET`/`POST /api/v1/projects/{id}/chat-reads`) instead of in the browser.

## 0.13.0

- A work schedule plans once. The story and tasks approved on its first
  ticket are saved; with "only to accept the result", later runs start
  straight at those tasks with no story or plan step. Builders and reviewers
  are told the task is one run of a schedule and that finding nothing new is
  a valid result.
- New review level "only when something is flagged": after such a run the
  reviewer checks every acceptance test on the merged result. If all pass
  the ticket closes by itself; otherwise it waits for you with the findings.
- A task that changes nothing is completed without a merge step.
- The notifications and account menus open over the chat and artifact
  panel instead of behind it.

## 0.12.0

- Schedules: start something at set times, once or repeatedly, several times
  a day if wanted, in your timezone. Three kinds: a reminder (a
  notification, no agent), a briefing (one agent writes an update into its
  chat, optionally across all projects and with web search), and work (a
  ticket each time). See `docs/scheduling.md` for the rules.
- A Schedules tab across projects, a Schedules section in the project
  sidebar, a page per schedule with its history (including skipped and
  missed starts, who handled each run and what it cost), and an "On a
  schedule" switch in the request box.
- Choose who handles a ticket or a work schedule: let the team decide, pick
  an agent, or describe a new agent, which the team builder defines and you
  approve.
- Work schedules can let story and plan go ahead after the first ticket
  ("only to accept the result"), have a spending limit per ticket and per
  month, and pause themselves on repeated failures or when a limit is hit.
- Chat agents can create, change, pause, resume, start and delete schedules.
  They propose first and cannot grant standing approval.
- API: `/schedules`, `/projects/{id}/schedules`, `/schedules/{id}` with
  `pause`, `resume`, `start`, `runs`, and `/schedules/preview`. Tickets gain
  `schedule_id`, `schedule_name` and `agent`; notifications gain `url`.

## 0.11.0

- Settings page (from the account menu) with the user's timezone. The server
  stays on UTC; the chosen timezone is used for times shown in the app, for
  "today" and the days on the Usage page, and every agent prompt now carries
  the current date and time in it. The browser's timezone is adopted on first
  visit. `PATCH /api/v1/me` sets it.

## 0.10.0

- Agents can act from the chat instead of only answering: open a ticket,
  comment on or approve a ticket's review step, retry a failed ticket, add to
  project memory, define a new agent and approve one. They propose first when
  asked "what about…?" and act once told to.
- The general chat is answered by the manager. Chat answers see the agent
  registry.
- Built-in agents renamed: intake is now manager, agent-creator is
  team-builder, implementer is builder, integrator is release-manager and
  reporter is assistant. Existing records are renamed with them.
- Sidebar artifacts are grouped by folder, in a collapsible tree.

## 0.9.0

- Usage tab next to Fleet: spend today, this month and all time, tokens, a
  30-day spend chart with a table view, and breakdowns by project, agent and
  model. `GET /api/v1/usage` returns the same figures.

## 0.8.0

- Chat belongs to the project and lives in the sidebar: a general chat plus a
  direct chat with each agent, opened in the side panel, with unread counts.
  The Chat tab on tickets is gone; "Chat about this ticket" opens the general
  chat with the ticket referenced.
- Typing `!` in a chat offers the project's tickets and tasks and inserts a
  reference (`#4`, `#4/T2`). References are links, decide which ticket's
  records an agent answers from, and route a message to an agent running on
  that ticket.
- New endpoints: `GET`/`POST /api/v1/projects/{id}/messages` and
  `GET /api/v1/projects/{id}/tasks`. Chat answers that name no ticket are
  costed against the project.
- The layout is left-aligned instead of centred, so the top bar, sidebar and
  page stay where they are when a side panel opens.

## 0.7.0

- The project sidebar lists the project's artifacts. Choosing one, there or
  on a ticket, opens it in a panel beside the page (covering the page on
  phones) with page or source view, copy, download and full screen.
- `GET /api/v1/projects/{id}/artifacts` lists a project's files.
- The artifact panel can be resized by dragging its left edge; the width is
  remembered.
- Each sidebar section can be collapsed from its heading; the choice is
  remembered.

## 0.6.0

- Agents deliver documents for the customer as self-contained, designed HTML
  files instead of Markdown.
- HTML artifacts are shown as pages on the ticket, in a sandboxed frame, with
  full screen, download and source.

## 0.5.0

- Files the agents create or change are kept per ticket as "Artifacts" on the
  ticket's Overview and Records tabs, with view, copy and download. Earlier
  tickets are filled in from the repository on start.
- Records separates those files from the agents' working documents (stories,
  plans, handoffs, reviews).

## 0.4.0

- Project sidebar on project and ticket pages: tickets grouped into Needs you,
  Working and Finished with live status; collapsible; a drawer on phones.
- Creating a ticket no longer leaves the project page, so several can be filed
  in a row. Tickets waiting for intake or planning are served before tickets
  with many tasks.
- The planner sees the project's other tickets and their tasks. A task can
  wait for a task of another ticket (`waits_for`, written `#3/T2`), and each
  plan lists its overlaps with other tickets. Plans in one project are written
  one at a time.
- "Send back" and "Reject" at the review steps became "Comment": the comment
  is posted in the chat and the agent revises its earlier story or plan.
- "Thread" is now "Chat", agent names have their own colours, and the
  interface says "ticket" throughout.

## 0.3.0

- Tested paths beyond the happy one: a frozen agent is detected and its work
  retried, a spent budget pauses new work, a rejected plan is replanned, and a
  new agent proposed by the Agent Creator waits for approval before first use.
- Worker image gains python3, curl and jq.
- `scripts/verify.sh` checks the orchestrator and the worker-facing API.
- README and this changelog.

## 0.2.0

- Orchestrator (Go): OpenAPI contract under `/api/v1`, PostgreSQL data layer,
  workflow engine, live updates over Server-Sent Events through Redis.
- Sign-in through Authentik (OIDC with PKCE), session cookie for the web app
  and bearer tokens for other clients.
- Agent team: Intake, Planner, Agent Creator, Implementer, Reviewer,
  Integrator, Reporter, with a registry and lifecycle stages.
- Agent tools: `send_message`, `ask_agent`, `read_inbox`, `post_to_thread`,
  `record_decision`; messages to a running agent arrive between its tool calls.
- Fleet management: heartbeats, stuck-run detection, orphan cleanup, per-run
  tokens, spend per run, task, ticket and project, hard budgets.
- Web app (React PWA): projects, tickets with approval gates, task board,
  thread, live transcripts, fleet dashboard, notifications with web push.
- Encrypted transcripts and a separate encrypted PII database with read audit.
- Codex adapter in the worker (not yet run against a real OpenAI key).

## 0.1.0

- Server hardening script: SSH keys only, ufw, fail2ban, unattended upgrades.
- Base stack in Docker Compose: Caddy, PostgreSQL, Redis, Authentik.
  Localhost-only by default; every plain-HTTP request redirects to HTTPS.
- Agent worker: one container runs one task with the Claude Agent SDK and
  streams events.
