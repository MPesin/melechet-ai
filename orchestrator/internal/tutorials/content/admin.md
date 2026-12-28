The person whose account was made on the server first runs the platform: they are its admin. This page is for them. If the menu under your initial has no **Admin** entry, you are not the admin and none of this applies to you.

Open the menu under your initial (top right) and choose **Admin**.

## New accounts
**Sign-up is closed** means only people who already have an account can sign in. Press **Open sign-up** to let a person without an account create one: with their email address (they finish through a link emailed to them, so every account has an address its owner reads) or with Google. An account made this way is never the admin.

## Email and Google
This section shows whether **Email** and **Sign in with Google** are **Set up**.
- **Email** is needed to create an account with an email address and for **Forgot password?**. Set `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD` and `SMTP_FROM` in `.env` on the server and restart the orchestrator. Then press **Send a test email**: it goes to your own address, and if it fails the page shows what the mail server answered.
- **Sign in with Google** needs `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` from a Google Cloud OAuth client.
- While sign-up is open but email is not set up, people can create an account only with Google, or not at all; the page says which.

## Accounts made on the server
Accounts can also be made, and helped, on the server:
- `docker compose exec orchestrator orchestrator account add EMAIL "NAME"` makes an account and asks for its password. The first one made is the admin.
- `orchestrator account password EMAIL` sets a new password, for someone who cannot use **Forgot password?**.
- `orchestrator account two-factor-off EMAIL` turns off two-factor sign-in for someone who lost their phone and their recovery codes. Make sure it is really them first.

Each person works with their own API key from Anthropic or OpenAI and pays that company themselves; see [Your API keys](/tutorials/api-key). What they cost you is the server: worker time and disk.

Before you open sign-up to people you do not know, read "Before you open sign-up" in `docs/server.md`, in the folder where Melechet AI is installed. In short: run workers under gVisor, have backups, and have terms of use and a privacy notice.

## Accounts
The list shows everyone with an account and what they use: projects, agents running now, worker hours this month, what their own key was charged this month, and how many things they share. You do not see anyone's projects, tickets, files or chats.

- **Suspend** closes an account without deleting anything. The person is signed out and cannot sign in, their agents stop, work their key pays for and all work in their own projects pauses, their shared links stop working, and they get no more notifications.
- **Restore** opens it again. Paused work continues; a paused schedule needs **Resume**.

Your own account cannot be suspended or deleted.

When a person deletes their account, their password and sign-in settings go with it.

## Shared outside projects
Everything people share from their projects right now, with who shared it and from which project. When someone complains about a link, find it here and press **Stop sharing**; it stops working at once. You cannot open what is shared from here.

## Agents
Only you edit the built-in agents and change their stage, on the **Fleet** page.

**Default models**, on the **Admin** page, shows which model the defaults **Strongest**, **Balanced** and **Fastest** stand for, for each company you have an API key with. Each one follows that company's newest model by itself (marked **newest**), so nothing needs doing when a new model comes out. To hold a default at one model, choose that model marked **fixed** and press **Save models**; choose the one marked **newest** to let it follow again. The choice counts for everyone on the platform, and each person pays for their own runs, so look at the price shown under the model. Agents set to a default follow it, and so do the model the planner picks for a task, chat answers and the last check of a ticket; an agent with a model of its own does not. For a model newer than this version of the platform the price is not known, and its cost is counted at the highest price of its line: look it up at the company. See [Your team of agents](/tutorials/agents).
