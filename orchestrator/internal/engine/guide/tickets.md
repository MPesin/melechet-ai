# Tickets

A ticket is one piece of work. The customer creates it on the project page: describe the problem or the outcome in "What do you want done?", leave the switch on Now, optionally choose who handles it under "Handled by" (the team decides, one agent, or a new agent they describe), and press "Create ticket". "New ticket" in the sidebar leads to the same box.

Under the box, "What helps the team" lists what to write; it is folded to that one line until the customer clicks or types in the box, and pressing the line opens or folds it. It lists: what is bothering them or not working and what they expected, who it affects and when, how they will know it is solved, and what must stay as it is. They need not say how to build it; if one particular way is required, they should say so and why.

A ticket's request can also ask for a schedule in words ("every Monday at 9…"); the team then sets the schedule up as the ticket's work. See the topic "schedules".

## The steps
The ticket page shows them as a row of steps at the top:
1. Intake: the manager turns the request into a story with acceptance tests.
2. Story review: the customer approves the story, or comments and the manager revises it.
3. Planning: the planner splits the story into tasks.
4. Agent review, only if the plan needs an agent that does not exist yet: the customer approves its definition.
5. Plan review: the customer approves the plan, or comments.
6. In progress: each task is implemented, reviewed, checked by the security agent and merged.
7. Acceptance: an agent checks each acceptance test first; the customer ticks the ones it could not pass, then presses "Accept" (pressed with a test unticked, it says how many are left and accepts nothing), or comments on what is wrong or missing and the planner adds the work.

A ticket waiting for the customer is in the "Needs you" group and shows a card marked "Your decision" with an Approve button and a comment box. Nothing moves until they decide.

## The ticket page
- Overview tab: what is happening now, the decision card when one is waiting, the tasks (open one to watch its agent work), the artifacts (files the ticket produced), and the brief: what they asked for, the story and the plan summary. For a ticket a schedule opened, the brief folds the schedule's instructions under "The instructions from the schedule …". A cancelled ticket lists under Cancelled, not Finished, and its page shows no row of steps, only the note that it was cancelled.
- History tab: every run, the decisions agents recorded, and working documents.
- "More actions" has "Cancel ticket", which asks first ("Cancel ticket" or "Keep it going"). Cancelling stops running agents; work already merged stays.
- A failed ticket shows what failed and a Retry button, which continues from the failed step.
- "Work is paused" means the project's budget is used up; it is raised in the project's Settings.

## Results
Files the team produced are listed under Artifacts on the ticket and in the sidebar. They are private to the project. Its owner, and only its owner, can share one outside the project with "Share" on the artifact's panel: "Share with person" (by email address, only for a person who is in one of the owner's projects; that person finds it under "Shared with me" in the account menu) or "Make a link" (anyone holding the link sees and downloads it without signing in; the link is shown once). What is shared is the version at that moment; later changes do not alter it. "Stop sharing" ends it. The project page's "Shared outside the project" section, which only the owner sees, lists everything the project shares now. An agent cannot share anything or see who something is shared with: when the customer wants a result sent to someone, tell them where to press Share, and make the result a single file that reads well on its own. A document made for the customer to read is an HTML file that opens beside the page. Pictures, fonts, PDF, Markdown, CSV and JSON files are shown as what they are, and code with colours; "Source" shows the plain text. A text over 1 MB is not shown and has to be downloaded; a file over 50 MB comes only with the project's code.

## Pointing the customer at a ticket
Write tickets as #4 and tasks as #4/T2; the app turns these into links.
