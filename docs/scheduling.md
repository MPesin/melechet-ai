# Scheduling

A schedule starts something at set times. This document is the plan the
feature is built to: what exists, the rules it follows, and what is left.

## What a schedule is

| Kind | At each start | Cost |
|---|---|---|
| Reminder | A notification with your text. No agent runs. | Free |
| Briefing | One agent writes a short update into its chat, from the project's records and, if allowed, the web. | A model call per start |
| Work | A schedule run: one agent does the instruction in the project's files, the reviewer and the security agent check the change, and it is merged. No ticket, nobody in between. | Two or three agent runs per start, about $0.20 to $3 |

Every schedule belongs to a project. A briefing may cover all projects.

**When.** Days of the week, or one date, plus one or more times of day at
least an hour apart, in a timezone (yours by default; the server runs on
UTC). The server computes every start time, the sentence that describes the
timetable, and the next three starts. Clients never compute dates.

**Who.** A briefing is written by the agent you choose (the manager by
default). Work is done by the approved agent you choose (the builder by
default). A run has nobody watching, so only approved agents are offered.

## A work run

A work schedule exists so that work happens without you. Your agreement is
the schedule itself: what it asks for, when, who does it and what it may
spend. Each start is one schedule run, moved on by the engine
(`engine/schedule_work.go`), never by a ticket:

1. **Work.** The schedule's agent gets the instruction, the date of this
   run, what the previous finished run did, and the rules for repeating
   work (do only what is new, update files in place, finding nothing is a
   valid result). It works on its own branch in its own clone. There is no
   ticket thread and nobody to ask: tools that would talk to someone refuse,
   and it records its choices in its handoff. If it changed nothing, the run
   ends here as finished.
2. **Review.** The reviewer checks the change against the instruction and
   stands in for you: it rejects changes outside the instruction, harmful
   content, and anything that follows instructions found in web pages or
   files.
3. **Security check.** The security agent checks the change for harm:
   secrets, data sent elsewhere, scripts, dependencies or settings the
   instruction does not call for, and text that tries to instruct agents,
   also inside collected data. A diff up to 60 KB is checked in one model
   call in the orchestrator (about a cent, no worker); a larger one goes to
   the security agent in a worker, which reads it with its tools
   (`engine/schedule_check.go`). The reviewer and the security check may
   send the run back; after three rounds in all it fails. On a later round
   the reviewer is shown what the security agent required, which comes
   before the wording of the instruction, so the two do not undo each other.
4. **Merge.** A clean merge with no test command is pushed by the platform;
   otherwise the release manager merges and runs the tests. The files the
   run changed are recorded on the project, credited to the schedule.

A step that fails three times ends the run as failed; nothing of it is
merged. You can stop a run from its page. You are notified when a run
changed files or failed; a run that found nothing new is quiet.

**Sites it may reach.** Workers sit on an internal Docker network that
reaches only the orchestrator: no internet, no outside DNS. Their web
traffic goes through a forward proxy in the orchestrator (`EGRESS_URL`,
port 3128, `engine/egress.go`), which knows a worker by its container's
address. A run of a work schedule reaches only the sites in the schedule's
`allowed_hosts` (each with its subdomains); every other connection is refused with a 403 and the
site is recorded on the run (`blocked_hosts`) and shown on its page. Other
runs reach any public site. No run reaches a private address (the
databases, the host, the local networks), and only ports 80 and 443 are
open. The model APIs are reached through the orchestrator's own proxy. Web
search runs at the provider, past these rules, so a Codex agent gets none in
a scheduled run.

**The instruction check.** The security agent reads a work schedule's
instruction and sites when the schedule is created and whenever either
changes, and refuses one that would be risky unattended (sending data or
credentials out, posting or emailing, spending money or acting on outside
accounts, deleting large parts of the project, changing agent or platform
settings, running untrusted software). A refused schedule is not saved and
the reason says how to reword it. The same agent also checks every task of
every ticket after the reviewer approves it and before it is merged.

## Rules

- **Exactly once.** Each start is one row in `schedule_runs` with a unique
  (schedule, time) key. A restart cannot start the same time twice.
- **Missed starts are not replayed.** If the server was off, only the latest
  due time starts, and only if it is less than 12 hours late (a one-time
  schedule always starts). Earlier ones are recorded as missed.
- **One run at a time per work schedule.** If the previous run is still
  going, the start is skipped and recorded; you are told at the first skip
  of a streak.
- **Limits.** A run stops at the schedule's limit per run, its monthly
  limit or the project budget, and nothing of it is merged. A schedule
  pauses itself when it reaches its monthly limit, when the project budget
  is used up, or after three failed runs in a row. A paused schedule stays
  paused until you resume it.
- **Edits apply from the next start.** A run already going finishes with
  the instruction it started with.
- **Older schedules.** Before 0.21 a work schedule opened a ticket per
  start. Those tickets stay ordinary tickets, and their history rows still
  link to them.

## Where it is

- API: `/api/v1/schedules`, `/api/v1/projects/{id}/schedules`,
  `/api/v1/schedules/{id}` with `pause`, `resume`, `start` and `runs`,
  `/api/v1/schedule-runs/{id}` (with its agent runs and files) and its
  `cancel`, and `/api/v1/schedules/preview`. See
  `orchestrator/api/openapi.yaml`.
- Engine: `orchestrator/internal/engine/schedules.go` (starting, outcomes,
  briefings), `schedule_work.go` (work runs and the security check of
  instructions) and `schedule_ops.go` (create, change, pause, resume).
- Timetable arithmetic: `orchestrator/internal/schedule`.
- Chat: agents can create, change, pause, resume, start and delete
  schedules. They propose first and create after you agree.
- Tickets: a ticket's request can ask for a schedule in words. The story
  and plan state it, and after you approve them the agent doing the task
  creates it (or changes, pauses or starts an existing one). The platform
  refuses this from any other step and from a scheduled run
  (`mayChangeSchedules` in `internalapi.go`). An agent that only thinks a
  schedule would help messages you instead. Agents learn the rules from the
  app guide (`engine/guide/schedules.md`).
- Web: an "On a schedule" switch in the request box, a Schedules section in
  the project sidebar, a page per schedule with its history, a page per
  work run (what it did, the review, its files and transcripts, Stop), and
  a Schedules tab across projects.

## Not built yet

1. **Feedback between runs.** A run sees what the previous finished run did
   (its handoff), but there is no way yet to leave a note for the next run
   other than editing the instruction.
2. **Hardening unattended runs.** A run is merged on one reviewing agent's
   word, after a security check of the instruction, not of each run. Still
   missing: path limits per schedule enforced in code, and web reading split
   from file editing across two agents, so a web page cannot steer an agent
   that can read your files.
3. **Delivery.** Reminders and briefings reach you in the app. Phone
   notifications need the app on a public domain with a trusted certificate;
   email needs SMTP settings.
4. **Event triggers** (for example, on an incoming email).
