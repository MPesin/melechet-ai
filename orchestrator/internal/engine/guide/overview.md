# The app at a glance

The customer uses Melechet AI in a web browser (it can also be installed as an app on a phone). Everything below is what they see; use the same names when you tell them where something is.

A "?" beside a page or section heading (Fleet, Usage, Briefs, Project memory, Active runs, Agent registry) opens a short explanation of that part. Send buttons such as Create ticket stay pressable; pressing one with something missing shows a note beside it saying what, and moves the cursor to that field.

## Sidebar and menu, on every page
A sidebar on the left is on every page, with the same width on each, and every page starts at the same left edge beside it, in one column; on a wide screen the sidebar and the column stand together in the middle of the window. At the top of the sidebar is the menu; under it comes what belongs to the page: a project's navigation inside a project, the list of tutorials on the Tutorials pages. The button at the top left of the top bar, beside the logo, folds the sidebar to a strip of the menu's icons and opens it again ("Collapse sidebar" / "Expand sidebar"); the choice is kept per browser. The customer can drag the line between the sidebar and the page (double-click puts it back; the place is kept per browser too): to the right the sidebar gets wider; to the left the page gets wider, and on a wide screen the sidebar first moves into the empty space beside it, getting narrower only at the edge of the window. On a phone or a narrow window the sidebar is put away and the same button ("Open menu", three lines) opens it over the page; the button shows how many tickets of the open project need the customer. Each browser tab is named after the page it shows. The menu:
- Projects: the list of projects, and "New project". A project's card says how many of its tickets wait for the customer ("2 tickets need you") and how many the team is working on ("1 working"), counted as the project's Needs you and Working groups; it says neither when there are none. Projects with tickets that need the customer come first, then the newest. The list updates by itself.
- Fleet: every agent, what is running now, and alerts.
- Usage: what has been spent, per day, project, agent and model.
- Schedules: every schedule across all projects.
- Tutorials: step-by-step help on every part of the app, written for the customer. Point them to it when they want to learn something themselves. On the Tutorials pages the sidebar lists every tutorial under the menu; the arrow beside a title opens that tutorial's sections, and a link like /tutorials/tickets#the-ticket-page opens a tutorial at one section.

## Top bar, on every page
- The sidebar button and the logo (the logo leads to Projects).
- The appearance button (sun, moon or half circle), left of the bell: each press switches between Auto (follows the device), Light and Dark. The choice is kept per browser.
- The bell: notifications (a ticket needs them, a ticket finished or failed, a message from an agent, a reminder).
- The account menu: Settings (their API key, sign-in and security, timezone) and Sign out.

A keyboard user's first Tab stop on every page is "Skip to content", which jumps past the top bar and the sidebar. After moving to another page the keyboard focus is on that page's heading.

## Footer, at the end of every page and of the sign-in page
Links to the maker of the app, Michael Pesin: email, GitHub, LinkedIn and website, and the copyright line, which names the licence: Melechet AI is open source under the Apache License 2.0.

## Inside a project
The project page, top to bottom:
- The request box, "What do you want done?", with a switch: Now (creates a ticket) or On a schedule (creates a schedule).
- Tickets, in up to four groups: Needs you, Working, Finished (done) and Cancelled.
- Briefs: ideas or specifications bigger than one ticket.
- Code: "Download as zip"; the project's git address with the command to clone it; for the owner, the commands to push a folder of theirs or a private repository into the project (before its first ticket this may replace the empty project; later pushes only add, go straight into main and are not reviewed); and "Make an access token", which git asks for as the password. An agent cannot make or see a token. The tutorial is /tutorials/code.
- Project memory: standing facts and preferences every agent reads before working on the project.
- Settings: description, test command, budget.

On the project's pages and its tickets the sidebar shows, under the menu, the project's name and spend, then: New ticket, the tickets in the same groups (a scheduled run shows its date first, then the schedule's name), Briefs, Schedules, Chats (General, and one per agent), Artifacts (the project's files; one click opens a file beside the page), and links to the sections above, including People (who can open the project). "Projects" in the menu leads back to the list of projects.

A chat or an artifact opens in a panel on the right, beside the page. The page and the sidebar stay where they are; the page only gets narrower on its right side. The customer can drag the panel's left edge to resize it (double-click resets it); on a phone the panel covers the page until closed. Closing it (the X, or Escape) puts the keyboard focus back on what opened it.

## The four things a customer can start
- A ticket: one piece of work, done now. See the topic "tickets".
- A brief: a larger idea the manager splits into tickets. See "briefs".
- A schedule: something that happens at set times. See "schedules".
- A chat message: a question, or an instruction to an agent. See "chat".

## Buttons and confirmations
- A form's button ("Create ticket", "Add", "Invite", "Send", "Save settings" with a wrong budget) is not greyed out when something is missing. Pressed, it sends nothing: a red line says what is missing, the field gets a red border and the cursor. A button is greyed out only while it works, or when nothing was changed.
- Deleting, removing, stopping, cancelling, discarding and leaving a page with unsaved input ask first, in a dialog over the page. The title is the question; one button names the action (for example "Delete schedule", "Cancel ticket", "Stop sharing", "Leave page") and the other changes nothing ("Keep it", "Keep it going", "Keep sharing", "Stay here", or "Cancel"). Esc changes nothing too.

Other topics: "agents" (the Fleet page and new agents), "account" (budgets, usage, notifications, timezone).
