package engine

import (
	"embed"
	"fmt"
	"strings"
)

// The app guide is the agents' skill for the product itself: how the web app
// is laid out, what the customer can do in it, and how to set things up for
// them. It is read on demand, one topic at a time, through the read_guide
// tool, so no prompt carries text the agent does not need.
//
// The topics are the Markdown files in guide/. They describe the web app in
// its own words: when a page, a label or a rule changes, change them too.

//go:embed guide/*.md
var guideFiles embed.FS

// guideTopics lists the topics in the order they are offered, each with the
// moment an agent should read it.
var guideTopics = []struct{ name, when string }{
	{"overview", "the pages of the app and where things are; start here"},
	{"tickets", "creating a ticket, its steps, what the customer reviews, the ticket page"},
	{"briefs", "an idea bigger than one ticket, and how its tickets are proposed and opened"},
	{"schedules", "something that should happen later or repeatedly: kinds, cost, creating, pausing, starting"},
	{"agents", "the Fleet page, new agents and their approval, who handles a ticket"},
	{"chat", "the project chats, and what an agent can do for the customer from them"},
	{"account", "API keys and who pays, budgets, usage, notifications, timezone, who can see a project, project settings and memory"},
}

func guideIndex() string {
	var b strings.Builder
	for _, t := range guideTopics {
		fmt.Fprintf(&b, "- %s: %s\n", t.name, t.when)
	}
	return b.String()
}

// guideText returns one topic of the guide. An unknown topic gets the list,
// so a wrong guess costs the agent one call, not the answer.
func guideText(topic string) string {
	topic = strings.ToLower(strings.TrimSpace(topic))
	for _, t := range guideTopics {
		if t.name == topic {
			if body, err := guideFiles.ReadFile("guide/" + t.name + ".md"); err == nil {
				return string(body)
			}
		}
	}
	return "The guide has no topic \"" + topic + "\". Its topics are:\n" + guideIndex()
}

const guideIntro = `## The app guide
The customer works in the Melechet AI web app. The guide describes it: its pages, what the customer can do on each, and the rules behind tickets, briefs, schedules and agents. Read a topic with read_guide(topic) before you tell the customer where something is or how to do it, and before you propose or set up something the app offers. Do not describe the app from memory or guess at its labels.

Topics:
`

// chatGuideRules is added to an agent's instructions when it answers in chat.
var chatGuideRules = guideIntro + guideIndex() + `
When the customer asks how to do something, do it for them if you have a tool for it; otherwise tell them where to click, in the app's own words. Reading the guide is not an action: say nothing about having read it.`

// workerGuideRules is added to an agent's instructions when it works on a ticket.
var workerGuideRules = guideIntro + guideIndex() + `
The tool is mcp__platform__read_guide.

Schedules from a ticket: the customer may ask for a schedule in words, in a ticket's request ("every weekday at 8 send me…", "remind me on Friday"). Whenever the request, story or task you are working on asks for something to happen later or repeatedly, read the topic "schedules" before you write or do anything: it says how such a ticket is written, planned, carried out and checked. The agent doing the task sets the schedule up with mcp__platform__create_schedule (also update_schedule, pause_schedule, start_schedule_now); any agent can check with mcp__platform__list_schedules. The platform refuses these outside a task of a plan the customer approved.

Nothing else in the app can be changed from a ticket: not tickets, briefs, budgets or settings. When one of those, or a schedule nobody asked for, would serve the customer, read the topic, then tell them with send_message to "user": what you suggest, why, and where in the app they do it, or that they can ask the manager in the project's chat. Then carry on with your assignment; do not wait for an answer. Most tasks need no such message.`
