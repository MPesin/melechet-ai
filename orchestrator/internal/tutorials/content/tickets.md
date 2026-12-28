A ticket is one piece of work. You describe the problem you have or the outcome you want; the team turns it into a story, plans it, does it and asks you to accept the result.

## Create a ticket
1. Open the project. In **What do you want done?**, describe the problem in your own words (see **What to write** below).
2. Leave the switch on **Now**.
3. Optionally, choose who handles it under **Handled by**: **The team decides** (the default), one particular agent, or **+ New agent**, where you say what the new agent should be good at.
4. Press **Create ticket**.
"New ticket" in the project sidebar takes you to the same box.

### What to write
Under the box, **What helps the team** opens when you click or type in the box (press the line to fold it away or open it again). It reminds you of:
- What is bothering you, or not working? What do you see, and what did you expect?
- Who does it affect, and when does it happen?
- How will you know it is solved?
- What has to stay as it is?

You don't need to say how to build it. The agents can read the whole project and often find a better way than the first one that comes to mind. What they cannot see is what you want and why, so be specific about that. "Customers email me every day to ask whether their order has shipped" says more than "add a status column to the orders table". If something really must be done one particular way, say so, and say why.

You can also ask for a schedule in words in a ticket, for example "every Monday at 9, summarise last week's changes". The team then sets that schedule up as the ticket's work, and you approve it as part of the story and the plan.

## The steps of a ticket
The ticket page shows the steps as a row at the top:
1. **Intake**: the manager writes your request up as a story, with acceptance tests that say how to check it is done.
2. **Story review**: you read the story. Press **Approve story**, or write in **Your comment** and press **Send comment**; the manager revises it and brings it back.
3. **Planning**: the planner splits the story into tasks.
4. **Agent review** (only when the plan needs an agent that does not exist yet): you read the new agent's definition and approve it.
5. **Plan review**: you read the tasks. Press **Approve plan**, or comment.
6. **In progress**: each task is done by an agent, checked by the reviewer and merged.
7. **Acceptance**: an agent first checks each acceptance test. Under **For you to confirm** you tick the tests it could not check itself, then press **Accept**. While a test is still unticked, **Accept** does not go through: it says how many are left and goes to the first one. If something is wrong or missing, comment instead: the planner adds the work and the ticket comes back to you.

Whenever a ticket waits for you, it moves to **Needs you** and shows a card marked **Your decision**. Nothing moves until you decide, and the bell tells you when a decision is waiting.

## The ticket page
- **Overview**: what is happening now, the decision card when one is waiting, the tasks (open one to watch its agent work live), the artifacts the ticket produced, and the brief: what you asked for, the story and the plan. For a ticket a schedule opened, the brief folds the schedule's instructions under **The instructions from the schedule …**, since the story says the same in plain words. On a phone the progress row names only the step the ticket is at. A cancelled ticket shows no progress row, only the note that it was cancelled.
- **History**: every agent run, the decisions agents recorded along the way, and their working documents.
- **More actions** has **Cancel ticket**. It asks first: **Cancel ticket** or **Keep it going**. Cancelling stops the agents that are running; work already merged stays.

## When something goes wrong
- A failed ticket shows what failed and a **Retry** button, which continues from the step that failed.
- **Work is paused** means the project's budget is used up, or the API key that pays for the ticket is missing, refused or out of credit. The reason is shown. Raise the budget in the project's **Settings**, or fix the key (see [Your API keys](/tutorials/api-key)), and work continues.
- Under the title, **Paid with your API key** or **Paid with the API key of** a person says whose key pays for this ticket.

## Results
The files the team produced are listed under **Artifacts**, on the ticket and in the project sidebar. They are private to the project; its owner can share one with a person or through a link (see [Share a file or document](/tutorials/sharing)). Click one to open it beside the page. A report or document made for you to read opens as a page.

What you see depends on the kind of file:
- **Pictures** (PNG, JPG, GIF, WebP, AVIF, BMP, ICO, SVG) are shown with their size in pixels.
- **Fonts** (TTF, OTF, WOFF, WOFF2) show a sample in each script they have letters for, and in several sizes.
- **PDF and HTML files** open as a document or a page, and **Markdown** as formatted text.
- **CSV and TSV files** open as a table, and **JSON** with one value on each line.
- **Code** has line numbers and colours for its language.

**Source** shows the text exactly as it is in the file. **Copy** and **Download** always give the original.

A message tells you when a file's size changes what you see: a long text is shown without colours, a long table shows its first 1,000 rows, a text over 1 MB has to be downloaded, and a file over 50 MB comes only with the project's code (see [Your code](/tutorials/code)).

In chats and on tickets, #4 means ticket 4 and #4/T2 means task 2 of that ticket. Both are links.
