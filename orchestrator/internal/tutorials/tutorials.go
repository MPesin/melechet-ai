// Package tutorials holds the tutorials people read in the app: one Markdown
// file per tutorial in content/, addressed to the user, covering everything
// they can do. They are served through the API so every client shows the same
// text.
//
// The agents have their own description of the app (engine/guide/). When a
// page, a label or a rule changes, change both.
package tutorials

import (
	"embed"
	"fmt"
)

//go:embed content/*.md
var files embed.FS

type Tutorial struct {
	ID      string
	Title   string
	Summary string
	Body    string
}

// order is the reading order: getting started first, then the four ways to
// get work done, then the rest.
var order = []struct{ id, title, summary string }{
	{"getting-started", "Getting started", "Signing in, what Melechet AI does, the pages of the app, and your first project."},
	{"api-key", "Your API keys", "Saving the Anthropic or OpenAI key your agents work with, whose key pays for what, and what happens when it stops working."},
	{"tickets", "Get work done with a ticket", "Ask for a piece of work, review its story and plan, and accept the result."},
	{"briefs", "Turn a big idea into tickets", "Hand over a larger idea or specification and approve the tickets it splits into."},
	{"schedules", "Schedules", "Reminders, briefings and recurring work that start at set times."},
	{"chat", "Talk to your agents", "The project chats, and what an agent can do for you from them."},
	{"agents", "Your team of agents", "The Fleet page, new agents, and choosing who handles a ticket."},
	{"memory-and-settings", "Project memory and settings", "What every agent should know, the test command, and the project's settings."},
	{"code", "Take code out, bring code in", "Downloading a project, using it with Git, and pushing a folder or private repository of yours to it."},
	{"sharing", "Share a file or document", "Sharing one artifact with a person or through a link, what exactly is shared, and stopping it."},
	{"people", "People in a project", "Who can see a project, adding someone, and what a member can do."},
	{"budgets-and-usage", "Budgets and usage", "Project budgets, schedule limits, and what has been spent."},
	{"admin", "Running the platform", "For the admin: opening sign-up, suspending an account, and stopping what is shared."},
	{"notifications-and-account", "Notifications and your account", "The bell, push notifications, your password and two-factor sign-in, your timezone and signing out."},
}

var all = load()

func load() []Tutorial {
	out := make([]Tutorial, 0, len(order))
	for _, t := range order {
		body, err := files.ReadFile("content/" + t.id + ".md")
		if err != nil {
			panic(fmt.Sprintf("tutorial %q has no content file: %v", t.id, err))
		}
		out = append(out, Tutorial{ID: t.id, Title: t.title, Summary: t.summary, Body: string(body)})
	}
	return out
}

// All returns every tutorial, in reading order.
func All() []Tutorial { return all }
