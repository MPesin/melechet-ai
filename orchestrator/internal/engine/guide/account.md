# Budgets, usage, notifications and settings

## API keys: who pays
Every agent works with a person's own API key, from Anthropic (Claude models) or OpenAI (GPT models, which run on Codex), saved under Settings (account menu) > "API keys". One is enough. The platform has no key of its own and that company bills the key's owner. Only an ordinary API key is accepted; signing in with a Claude or ChatGPT subscription is not possible. Settings shows each key's last four characters and "Working", "Refused" or "Out of credit", with "Replace", "Remove" and, when it is not working, "Check again". With both keys saved, "Default models from" there chooses whose models are used by agents that follow a default, and so who is billed; it never changes by itself, not even when that key stops working.

Each ticket is paid with exactly one key: the key of whoever started it when they have a working one, otherwise the project owner's. The ticket page says "Paid with your API key" or "Paid with the API key of <name>". The same rule holds for a brief (and the tickets opened from it) and a briefing or work schedule (and its runs); a schedule is paid by whoever created it or changed it last. A chat answer is paid by whoever asked, also when the message is about a ticket someone else pays for. Reviewing or retrying a ticket does not change who pays for it. With no working key between the person and the owner, nothing starts and the customer is told to add a key under Settings.

When the company refuses a key or its account is out of credit, the key's owner is notified, tickets paid with it show "Work is paused" with the reason, and schedules paid with it pause. No attempt is counted as failed. Work continues when the owner replaces the key, or adds credit and presses "Check again"; a paused schedule also needs "Resume". An agent cannot see, set or change anyone's key: tell the customer where to do it.

## Budgets
- Project budget: set when creating the project or in its Settings section. It is a hard limit: work pauses when spend reaches it, and tickets show "Work is paused" until the customer raises it. The budget limits spend; the charge itself goes to the API key that pays (see above).
- A work schedule has a limit per run and a limit per month; a briefing may have a monthly limit.

## Limits
One person's key pays for at most a few agent runs at a time (three unless the platform's admin set another number); more work waits its turn and starts by itself. A person may own a limited number of projects, and a project may hold a limited number of schedules and people. When a limit is reached the app says so; there is nothing for an agent to do about it.

## Usage (menu)
The line under the tiles says what the customer's own API key was charged, in any project, today, this month and in all. The tiles and breakdowns show what the customer's projects spent, whoever's key paid.
Spend today, this month and all time; spend per day for the last 30 days (the highest day and today are labelled with their amount); and breakdowns by project, by agent and by model (on a phone these tables show spend and calls, and scroll sideways for the tokens).

## Notifications
The bell in the top bar lists them: a ticket needs the customer, finished or failed, work paused on budget, a message from an agent, a reminder, a schedule that paused itself. "Enable notifications" in the same panel turns on push notifications for that device, when the server supports them.

## Settings (account menu)
The customer's timezone. Each person has their own. The dates agents are given, and a new schedule's times, are in the timezone of the project's owner.

## People in a project
A project belongs to its owner, the person who created it. Nobody else sees the project or anything in it unless the owner adds them. The "People" section of the project page lists who can open it. The owner invites a person by the email address they sign in with ("Invite"); the invitation shows under "People" as "Invited, not yet answered" until the person accepts or declines it on their Projects page ("Invitations": "Accept", "Decline"), and "Withdraw" takes it back. The person sees nothing of the project until they accept. The project must have no briefing that covers all projects (its earlier briefings stay in the chat, where a new person can read them). A member can do everything in the project (tickets, briefs, schedules, reviews, files, chat) except change its settings or its people. The owner removes a member with "Remove"; a member leaves with "Leave project". Notifications about a project go to every person in it. Agents cannot invite or remove people; tell the customer where to do it.

## Signing in
The customer signs in on the platform's own first page ("Sign in", with "New here? Create an account" below) with their email address and password, or with "Continue with Google" when the platform offers it. Google signs in the Google account the customer connected under Settings > "Sign-in and security" > "Google account" ("Connect Google account", their password, "Continue to Google"); any Google account can be connected, and their own address does not change. Only a Gmail or Google Workspace address equal to the account's address connects by itself at sign-in. "Create an account" emails a link; the customer finishes on "Finish creating your account" with their name and a password of at least 10 characters, with a capital letter, a small letter, a number and a symbol, and no spaces. "Forgot password?" emails a link to "Choose a new password"; email links work once (a day for sign-up, an hour for a reset). Whether new people may create accounts is the admin's choice, and creating an account by email or resetting a password works only once the admin has set up email; the first page says when they are not available.

Under Settings > "Sign-in and security" the customer changes their password ("Change password", which signs them out everywhere else), turns on "Two-factor sign-in" with an authenticator app ("Set up two-factor", scan the code, "Turn on"), keeps the ten recovery codes shown once, makes "New recovery codes" or uses "Turn off two-factor". When two-factor is on, sign-in asks for a code after the password or Google; "Use a recovery code instead" is the way in without the phone. Someone who lost both the phone and the codes asks the platform's admin. An agent cannot see or change anyone's password, two-factor settings or sign-in, and never asks for a password or code: tell the customer where to do it.

## Deleting an account, and the admin
"Delete your account" at the bottom of Settings removes the customer's account with all their projects, files and chats, their API key and their profile; it cannot be undone. The platform's admin (whose account was made on the server first) has an "Admin" entry in the account menu: opening and closing sign-up, whether email and Google sign-in are set up ("Send a test email"), suspending and restoring accounts, and stopping anything shared. A suspended account cannot sign in, its agents stop and its links stop working. An agent can do none of this.

Usage, the Fleet page's figures, the schedules list and notifications show only the customer's own projects.

## Project settings and memory
On the project page: Settings holds the description, the test command run before merging, and the budget; only the project's owner can change them. Project memory holds standing facts and preferences; the customer adds and deletes entries there, and an agent in chat can add one. A long entry shows two lines until "Show more" is pressed, so keep entries short and put the key point first.
