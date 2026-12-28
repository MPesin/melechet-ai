Every project is worked on by the same built-in team: the **manager** (writes stories and answers in the General chat), the **planner**, the **builders**, the **reviewer**, the **release manager**, and any agents you add later. An agent you add is yours: it works only in your projects, and nobody outside them sees it. Each agent has a short name written with @, such as @planner, and its own coloured dot before that name, the same on every page.

## The Fleet page
Open **Fleet** in the menu to see:
- **Tiles**: on top, spend today and this month (counted from midnight and the 1st in the timezone in **Settings**) and how many agents are running now. Below them, a smaller row: the agents you own, the error rate and stuck runs of the last 24 hours, and the time it takes to notice a silent run. When nothing ran in the last 24 hours, one **Last 24 hours · No runs** tile stands in for the error rate and stuck runs. Alerts appear above the tiles.
- **Active runs**: each agent working right now. Open one to watch it work live.
- **Agent registry**: the built-in team, your own agents, and the agents of the owner of any project you were added to, each with its role, model, stage, whether it is approved, its runs, failures and cost. Each agent is due a review every 90 days; **Review due** appears beside its stage when it is. The cost and runs count the agent's runs in the projects you are in, and only its runs; the **Usage** page also counts its chat answers, so it can show more. On a phone the registry shows each agent's stage and cost; open an agent for the rest. The pencil at the end of a row edits that agent.

Click an agent to open its page: its purpose, tools, skills and instructions. Under **Lifecycle stage** you move an agent of your own between stages, or retire it (with a reason). A retired agent gets no more work.

The built-in team is shared by everyone, so only the platform's admin edits it and changes its stages; an agent that belongs to the owner of a project you were added to is changed only by that owner. In both cases you see the agent and a note saying who can change it.

## Edit an agent
On the **Fleet** page, press the pencil at the end of the agent's row; after **Save** you are back in the list. **Edit agent** on the agent's own page opens the same form. Each agent is set separately. You can change:
- **Name** and **Purpose**. The planner reads the purpose to decide what to give the agent. The short name with @ stays.
- **Model**: choose any model for this agent, for example Opus 5.6 for one and GPT-6.2 Sol for another. The list comes from Anthropic and OpenAI through your own API keys, so a new model appears in it once it is released. An agent with an OpenAI model runs on Codex, one with a Claude model on Claude's own engine. Under **Follow a default** you can instead pick **Strongest**, **Balanced** or **Fastest**, and the agent always uses the newest such model of the company whose key pays.
- **Let the planner pick the model of each task by its difficulty**, for an agent that does tasks. While this is on, the agent's own model is used only for scheduled work. Choosing a model turns it off, so the agent always runs on your choice.
- **Skills** and **Tools**, for an agent you added. With no tool chosen, the agent can use all of them. Those of the built-in team are fixed, because its checks depend on them.
- **Instructions**: describe the agent's situation, what good work looks like and why, and what it must never do. That works better than a long list of steps.

Press **Save**. The change applies to the runs that start from then on; a run under way finishes as it began. A built-in agent whose name, purpose or instructions the admin changed is marked **Edited** and keeps that text when the platform is updated; **Restore the original**, in the same form, puts the shipped text back.

## Move to a new model
An agent that follows a default moves by itself: a default is always the newest model of its kind, unless the admin holds it at one under **Default models** on the **Admin** page. To move any other agent, edit it and choose the model.

An agent set to one model needs a key for that model's company. When the person who pays for the work has none, the agent runs on their **Balanced** default instead.

Two things always use a default, whatever the agent is set to: answers in chat use **Balanced**, and the check of a finished ticket's acceptance tests uses **Fastest**.

## Agents on OpenAI's models
They do the same work with the same team, with these differences:
- An agent's list of **Tools** is not enforced, except web search. The agent still works only in its own copy of the project, in its container.
- With OpenAI's current models the agent has no web search of its own. It can still open pages and download files.
- A message you send to an agent at work reaches it the next time it uses one of the team's tools, not after every step.

## New agents
A new agent never works before it is approved. It joins the team of the project's owner, so only the owner approves it: in a project you were added to, the owner does. New agents come about in three ways:
- **A plan needs one**: when a plan needs a skill no agent has, the ticket stops at **Agent review** and you approve the new agent's definition there.
- **You ask for one**: when creating a ticket, choose **+ New agent** under **Handled by** and say what it should be good at. A work schedule only uses agents you have already approved.
- **From chat**: the project's owner can ask the manager to define a new agent. It then waits until the owner approves it, by saying so to the manager in the General chat. In a project you were added to, ask for a new agent on a ticket instead; the owner approves it there.

Until it is approved, a new agent cannot be chatted with or given work.

A name written with @ belongs to one agent on the whole platform. If the name you ask for is taken, the new agent gets the name with a number added.

## Choosing who handles a ticket
By default the planner picks an agent for each task. To have one agent do the whole ticket, choose it under **Handled by** when you create the ticket. The reviewer still checks its work.
