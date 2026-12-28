A schedule starts something at set times, once or again and again. It belongs to a project.

## The three kinds
- **Remind me**: a notification with your text at the time you chose. No agent runs, and it is free.
- **Brief me**: an agent writes you a short update in its chat, from the project's records and, if you allow it, the web. It costs about a cent or two each time.
- **Do the work**: each time, an agent does your instruction in the project's files with nobody in between. The reviewer and the security agent check the change, and it is merged. No ticket opens and you approve nothing. A run costs roughly $0.20 to $3, so it needs a monthly spending limit.

Choose the lightest kind that does the job. If you want something done once, now, create a ticket instead.

## Create a schedule
1. On the project page, in **What do you want done?**, switch from **Now** to **On a schedule**.
2. Write the instruction so it makes sense every time it starts: "the postings new since the last run", not "today's postings". For work, say everything the agent needs, because nobody can answer its questions during a run: what to collect or change, which file it goes in, and what to do when nothing is new.
3. Under **Each time**, choose **Remind me**, **Brief me** or **Do the work**.
4. Under **Handled by**: for work, the approved agent that does each run (the builder by default); for a briefing, the agent that writes it (the manager by default).
5. Choose the **Days** (or one date) and the **Times**: one or more times of day, at least an hour apart, in your timezone.
6. For a briefing, under **It may**: **Cover all my projects** and **Let it search the web**.
7. For work, list the **Sites it may reach** (see below) and set the **Spending limits** per run and per month.
8. Check the next start times the form shows, then press **Create schedule**.

The security agent reads a work schedule's instruction and sites before it is saved. It refuses one that would be risky with nobody watching, such as sending your files somewhere, posting or emailing, or a site that takes data in. The reason says how to reword it.

You can also ask for a schedule in words: in a new ticket ("every weekday at 8, collect the new postings into the report"), or by asking the manager in the project's chat. The manager tells you what it would set up and what it would cost, and only creates it once you agree.

## Sites it may reach (work only)
A work run can reach only the sites you list, such as `jobs.example.com`; each also includes its subdomains. Every other connection is refused, so a run cannot send your project's data anywhere else, even if a web page tries to talk it into that. Leave the list empty when the work needs only the project's files. If a run tried a site that is not listed, its page says which one, and you can add it by editing the schedule.

## A run's page
Each start of a work schedule has its own page, opened with **Open** in the schedule's history. It shows what happened, the files it changed, what the agent did, what the reviewer and the security check found, any sites it was not allowed to reach, and every agent's transcript. While a run is going, **Stop this run** ends it, and nothing of it is merged.

A run goes through four steps: **Working**, **Reviewing**, **Security check** and **Merging**. The reviewer and the security check may send it back to the agent; after three rounds it fails. A run that finds nothing to change ends after the first step. You are notified when a run changed files or failed; a quiet run says nothing.

## Manage a schedule
Schedules are listed in the project sidebar and on the **Schedules** page in the menu. A schedule's own page has:
- **Start now**: one extra start outside the timetable. It counts against the limits and does not move the next start.
- **Pause** and **Resume**. A paused schedule stays paused until you resume it; while it is paused, **Resume** is the main button.
- **Edit**: changes apply from the next start; a run already under way finishes as it started.
- **Delete**: the files its runs made stay.
- **What it asks for**: the instruction, and under it the **Sites it may reach**. The tile at the top counts them.
- **History**: every start, including skipped and missed ones, with its outcome, who handled it and its cost. **Open** leads to a run's page; **Ticket #n** to the ticket a run opened.

## Good to know
- A work schedule does one run at a time. If the previous run is still going, the next start is skipped.
- A run stops at the limit per run, the monthly limit or the project budget, and nothing of it is merged.
- A schedule pauses itself when it reaches its monthly limit, when the project budget is used up, or after three failures in a row. You get a notification when that happens.
- If the server was off at a start time, that start is missed, not replayed later.
