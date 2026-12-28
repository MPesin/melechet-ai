package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"melechetai/internal/llm"
	"melechetai/internal/schedule"
	"melechetai/internal/store"
)

// The actions an agent can take for the customer from the project chat.
// They are the customer's own actions (what the web app's buttons do), never
// direct changes to a project's files: those happen only through tickets.

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
func num(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }

func tool(name, desc string, props map[string]any, required []string) llm.Tool {
	return llm.Tool{Name: name, Description: desc, Properties: props, Required: required}
}

var chatTools = []llm.Tool{
	tool("read_guide", "Read one topic of the app guide: how the web app is laid out, what the customer can do in it, and the rules behind it. Changes nothing. Read the topic before explaining the app or proposing something it offers.",
		map[string]any{"topic": str("A topic from the list in your instructions under \"The app guide\"")}, []string{"topic"}),
	tool("create_ticket", "Open a new ticket in this project. The team turns it into a story, plans it and does the work, with the customer reviewing each step. Use it whenever the customer wants something built, written or changed.",
		map[string]any{"request": str("What the customer wants, in their terms, with every detail and constraint they gave. Mention related tickets as #N.")}, []string{"request"}),
	tool("propose_tickets", "Turn an idea or specification too large for one ticket into a brief. The manager splits it into proposed tickets; the customer reviews them on the project page before any starts, and approved tickets open one after another. Use it instead of create_ticket when what the customer describes is several pieces of work.",
		map[string]any{
			"title": str("A short name for the brief"),
			"text":  str("The idea or specification in full, in the customer's own words, with every detail they gave. Do not summarise."),
		}, []string{"text"}),
	tool("comment_on_ticket", "Send the customer's comment to a ticket that is waiting at a review step (story_review, agent_review, plan_review or acceptance). The responsible agent revises the story or plan, or plans the extra work, and the ticket comes back for review.",
		map[string]any{"ticket": num("Ticket number"), "comment": str("What should change or be added, in full")}, []string{"ticket", "comment"}),
	tool("approve_ticket", "Approve the review step a ticket is waiting at, so work continues. Only when the customer's latest message explicitly says to approve this ticket.",
		map[string]any{"ticket": num("Ticket number")}, []string{"ticket"}),
	tool("retry_ticket", "Retry a failed ticket from the step that failed.",
		map[string]any{"ticket": num("Ticket number")}, []string{"ticket"}),
	tool("remember", "Add a standing fact or preference to the project's memory. Every agent reads it before working on this project.",
		map[string]any{"text": str("One self-contained fact or preference")}, []string{"text"}),
	tool("define_agent", "Add a new agent definition to the registry, for a skill no existing agent has. It starts unapproved: the customer must approve it before planners can give it tasks. Check the registry for overlap first.",
		map[string]any{
			"slug":         str("Short lowercase name with hyphens; this is how the agent is addressed"),
			"name":         str("Display name"),
			"purpose":      str("One or two sentences: what it is for and what it must not do"),
			"instructions": str("The agent's system prompt: how it works, its standards, its limits"),
			"skill":        str("The skill it adds, as one lowercase word or hyphenated phrase"),
			"tools":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Built-in tools it may use, from Read, Write, Edit, Glob, Grep, Bash, WebSearch, WebFetch. Give it the fewest that do the job."},
			"model_tier":   map[string]any{"type": "string", "enum": llm.Tiers()},
		}, []string{"slug", "name", "purpose", "instructions", "skill", "tools", "model_tier"}),
	tool("create_schedule", "Set something up to happen at set times, once or repeatedly. Use only after the customer has agreed to the days, times and kind you proposed. The result gives the next start times as the server worked them out: repeat those to the customer, never your own.",
		map[string]any{
			"kind":          map[string]any{"type": "string", "enum": []string{"reminder", "briefing", "work"}, "description": "reminder: a notification with fixed text, no agent runs, free. briefing: an agent writes a short update from the project's records (and the web if allowed) into its chat. work: each start is a run with nobody in between: one agent does the instruction in the project's files, the reviewer checks the change, and it is merged. No ticket, no review by the customer."},
			"name":          str("Short name, a few words"),
			"instruction":   str("The reminder's text; or what the briefing should cover; or, for work, everything the agent must do on each run, complete and written so it makes sense every time (\"postings new since the last run\", not \"today's postings\"). Nobody can answer the agent's questions during a run. The security agent checks a work instruction before the schedule is saved."),
			"days":          map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}}, "description": "Days it repeats on. Leave out when once_date is given."},
			"times":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Times of day as HH:MM, 24-hour, in the customer's timezone. Several are allowed, at least an hour apart."},
			"once_date":     str("YYYY-MM-DD, for something that happens on one date only"),
			"agent":         str("Optional agent slug: who writes the briefing (default manager), or the approved agent that does the work (default builder)"),
			"all_projects":  map[string]any{"type": "boolean", "description": "Briefing only: cover every project, not just this one"},
			"web_search":    map[string]any{"type": "boolean", "description": "Briefing only: let the agent search the web (needed for news)"},
			"monthly_usd":   map[string]any{"type": "number", "description": "Spending limit per month. Required for work; optional for a briefing. A work run also stops at $3 by default."},
			"allowed_hosts": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Work only: the sites each run may reach on the internet, such as example.com (each also allows its subdomains). Every other connection is refused, and with none the run has no internet. List only sites the instruction reads from; the security agent refuses sites that take data in (file sharing, webhooks, email, chat)."},
		}, []string{"kind", "name", "instruction", "times"}),
	tool("update_schedule", "Change a schedule's name, instruction, days, times, agent, monthly limit or the sites its runs may reach. Changes apply from the next start.",
		map[string]any{
			"schedule":      str("The schedule's name, as listed"),
			"name":          str("New name"),
			"instruction":   str("New instruction. It replaces the whole text: start from the full current instruction in the schedule list and change only what the customer asked for"),
			"days":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"times":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"once_date":     str("YYYY-MM-DD"),
			"agent":         str("Agent slug"),
			"monthly_usd":   map[string]any{"type": "number"},
			"allowed_hosts": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Work only. Replaces the whole list of sites its runs may reach; an empty list means no internet."},
		}, []string{"schedule"}),
	tool("pause_schedule", "Pause a schedule until the customer resumes it. A run already under way carries on.",
		map[string]any{"schedule": str("The schedule's name, as listed")}, []string{"schedule"}),
	tool("resume_schedule", "Resume a paused schedule. Only when the customer's latest message says to resume it.",
		map[string]any{"schedule": str("The schedule's name, as listed")}, []string{"schedule"}),
	tool("start_schedule_now", "Start a schedule once now, outside its timetable. It counts against its limits and does not move its next start.",
		map[string]any{"schedule": str("The schedule's name, as listed")}, []string{"schedule"}),
	tool("delete_schedule", "Delete a schedule for good. Files its runs made stay. Only when the customer's latest message explicitly says to delete it.",
		map[string]any{"schedule": str("The schedule's name, as listed")}, []string{"schedule"}),
	tool("approve_agent", "Approve an agent definition that is waiting for approval. Only when the customer's latest message explicitly says to approve this agent.",
		map[string]any{"slug": str("The agent's slug")}, []string{"slug"}),
}

// runChatTool performs one action. The returned text goes back to the model;
// failed reports that the action did not happen.
func (e *Engine) runChatTool(ctx context.Context, projectID, actor, name string, input json.RawMessage) (result string, failed bool) {
	q := e.st.Q()
	var in struct {
		Request, Comment, Text, Slug, Name, Purpose, Instructions, Skill string
		Kind, Instruction, Schedule, Agent                               string
		OnceDate                                                         string `json:"once_date"`
		Days, Times                                                      []string
		AllProjects                                                      *bool     `json:"all_projects"`
		WebSearch                                                        *bool     `json:"web_search"`
		MonthlyUSD                                                       *float64  `json:"monthly_usd"`
		AllowedHosts                                                     *[]string `json:"allowed_hosts"`
		Ticket                                                           int
		Title, Topic                                                     string
		Tools                                                            []string
		ModelTier                                                        string `json:"model_tier"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return "The tool input was not valid JSON.", true
	}
	ticket := func() (store.Ticket, error) {
		all, err := q.ProjectTickets(ctx, projectID)
		if err != nil {
			return store.Ticket{}, err
		}
		for _, t := range all {
			if t.Number == in.Ticket {
				return t, nil
			}
		}
		return store.Ticket{}, fmt.Errorf("this project has no ticket #%d", in.Ticket)
	}
	fail := func(err error) (string, bool) { return "Not done: " + err.Error(), true }

	switch name {
	case "read_guide":
		return guideText(in.Topic), false
	case "create_ticket":
		if strings.TrimSpace(in.Request) == "" {
			return fail(errors.New("the request is empty"))
		}
		t, err := e.CreateTicket(ctx, store.NewTicket{ProjectID: projectID, Request: strings.TrimSpace(in.Request)})
		if err != nil {
			return fail(err)
		}
		e.hub.Activity(ctx, "ticket", projectID, t.ID)
		e.Kick()
		return fmt.Sprintf("Created ticket #%d. The manager is writing its story; the customer reviews it next.", t.Number), false
	case "propose_tickets":
		b, err := e.CreateBrief(ctx, projectID, in.Title, in.Text, nil)
		if err != nil {
			return fail(err)
		}
		return fmt.Sprintf("Created the brief \"%s\". The manager is proposing tickets from it; the customer reviews them in the Brief section of the project page, and nothing starts until they approve.", b.Title), false
	case "comment_on_ticket", "approve_ticket":
		t, err := ticket()
		if err != nil {
			return fail(err)
		}
		approve := name == "approve_ticket"
		if err := e.review(ctx, t.ID, approve, in.Comment, false); err != nil {
			if errors.Is(err, ErrWrongState) {
				return fmt.Sprintf("Not done: ticket #%d is not waiting at a review step (its status is %s).", t.Number, t.Status), true
			}
			return fail(err)
		}
		if approve {
			return fmt.Sprintf("Approved ticket #%d at its %s step.", t.Number, t.Status), false
		}
		return fmt.Sprintf("The comment was sent to ticket #%d (it was at %s). It will come back for review after the revision.", t.Number, t.Status), false
	case "retry_ticket":
		t, err := ticket()
		if err != nil {
			return fail(err)
		}
		if err := e.Retry(ctx, t.ID); err != nil {
			if errors.Is(err, ErrWrongState) {
				return fmt.Sprintf("Not done: ticket #%d has not failed (its status is %s).", t.Number, t.Status), true
			}
			return fail(err)
		}
		return fmt.Sprintf("Ticket #%d is being retried.", t.Number), false
	case "remember":
		if strings.TrimSpace(in.Text) == "" {
			return fail(errors.New("nothing to remember"))
		}
		if _, err := q.AddMemory(ctx, projectID, strings.TrimSpace(in.Text), "agent"); err != nil {
			return fail(err)
		}
		e.hub.Activity(ctx, "ticket", projectID, "")
		return "Added to the project's memory.", false
	case "define_agent":
		slug := slugify(in.Slug)
		if slug == "" || slug == "user" || in.Name == "" || in.Instructions == "" {
			return fail(errors.New("an agent needs a slug, a name and instructions"))
		}
		// The agent would join the team of the project's owner and be
		// offered in all their projects, so only they define one here. A
		// member asks for one on a ticket, where the owner approves it.
		if err := e.ownerActs(ctx, projectID); err != nil {
			return fail(errors.New("only the project's owner can define an agent from chat"))
		}
		// A name is one agent on the whole platform; a taken one gets a number.
		for base, i := slug, 2; ; i++ {
			if _, err := q.Agent(ctx, slug); errors.Is(err, store.ErrNotFound) {
				break
			} else if err != nil {
				return fail(err)
			}
			slug = fmt.Sprintf("%s-%d", base, i)
		}
		def := store.Agent{Slug: slug, Name: in.Name, Purpose: in.Purpose, Role: "implementer", Skills: []string{slugify(in.Skill)}, Provider: "claude",
			Model: tierOr(in.ModelTier, workTier), Instructions: in.Instructions, Tools: in.Tools, CreatedBy: "agent_creator"}
		if p, err := q.Project(ctx, projectID); err == nil {
			def.OwnerUserID = &p.OwnerUserID
		}
		if err := q.CreateAgent(ctx, def); err != nil {
			return fail(err)
		}
		_ = actor
		e.hub.Activity(ctx, "agent", projectID, "")
		return fmt.Sprintf("Defined agent @%s. It is waiting for the customer's approval (they can say so here, or open Fleet > %s) before it can be given tasks.", slug, in.Name), false
	case "create_schedule":
		input := ScheduleInput{Kind: &in.Kind, Name: &in.Name, Instruction: &in.Instruction, Times: &in.Times,
			AllProjects: in.AllProjects, WebSearch: in.WebSearch, MonthlyUSD: in.MonthlyUSD, AllowedHosts: in.AllowedHosts}
		if len(in.Days) > 0 {
			input.Days = &in.Days
		}
		if in.OnceDate != "" {
			input.OnceDate = &in.OnceDate
		}
		if in.Agent != "" {
			a := slugify(in.Agent)
			input.Agent = &a
		}
		s, err := e.CreateSchedule(ctx, projectID, input, actor)
		if err != nil {
			return fail(err)
		}
		extra := ""
		if s.Kind == "work" {
			extra = fmt.Sprintf(" The security agent checked the instruction. Each run is done by @%s, checked by the reviewer and the security agent and merged, with nobody in between; it stops at $%.2f a run. %s", s.AgentSlug, s.MaxRunUSD, sitesSentence(s))
		}
		return fmt.Sprintf("Created the schedule \"%s\": %s (%s). %s%s", s.Name, strings.ToLower(schedule.Sentence(specOf(s))), s.Timezone, upcomingText(s), extra), false
	case "update_schedule", "pause_schedule", "resume_schedule", "start_schedule_now", "delete_schedule":
		s, err := e.findSchedule(ctx, projectID, in.Schedule)
		if err != nil {
			return fail(err)
		}
		switch name {
		case "update_schedule":
			input := ScheduleInput{MonthlyUSD: in.MonthlyUSD, AllowedHosts: in.AllowedHosts}
			if in.Name != "" {
				input.Name = &in.Name
			}
			if in.Instruction != "" {
				input.Instruction = &in.Instruction
			}
			if len(in.Days) > 0 {
				input.Days = &in.Days
				none := ""
				input.OnceDate = &none
			}
			if len(in.Times) > 0 {
				input.Times = &in.Times
			}
			if in.OnceDate != "" {
				input.OnceDate = &in.OnceDate
			}
			if in.Agent != "" {
				a := slugify(in.Agent)
				input.Agent = &a
			}
			if s, err = e.UpdateSchedule(ctx, s.ID, input, actor); err != nil {
				return fail(err)
			}
			return fmt.Sprintf("Changed \"%s\": %s (%s). %s", s.Name, strings.ToLower(schedule.Sentence(specOf(s))), s.Timezone, upcomingText(s)), false
		case "pause_schedule":
			if _, err := e.PauseSchedule(ctx, s.ID); err != nil {
				return fail(err)
			}
			return fmt.Sprintf("Paused \"%s\". Nothing starts until it is resumed.", s.Name), false
		case "resume_schedule":
			if s, err = e.ResumeSchedule(ctx, s.ID); err != nil {
				if errors.Is(err, ErrWrongState) {
					return fmt.Sprintf("Not done: \"%s\" is not paused (it is %s).", s.Name, s.State), true
				}
				return fail(err)
			}
			return fmt.Sprintf("Resumed \"%s\". %s", s.Name, upcomingText(s)), false
		case "start_schedule_now":
			run, err := e.StartNow(ctx, s.ID)
			if err != nil {
				return fail(err)
			}
			return fmt.Sprintf("Started \"%s\" now. %s", s.Name, run.Detail), false
		default:
			if err := e.DeleteSchedule(ctx, s.ID); err != nil {
				return fail(err)
			}
			return fmt.Sprintf("Deleted the schedule \"%s\". Files its runs made are kept.", s.Name), false
		}
	case "approve_agent":
		// A new agent joins the team of the project's owner, so only they
		// approve it, and only an agent that is theirs.
		if err := e.ownerActs(ctx, projectID); err != nil {
			return fail(err)
		}
		// Only the built-in team may carry out an approval: an added agent
		// answering in chat must not be able to approve itself or another.
		if by, err := q.Agent(ctx, actor); err != nil || by.CreatedBy != "system" {
			return fail(errors.New("ask the manager in the General chat to approve an agent"))
		}
		a, err := q.ProjectAgent(ctx, projectID, slugify(in.Slug))
		if err != nil || a.CreatedBy == "system" {
			return fail(fmt.Errorf("no agent named @%s is waiting for approval in this project", in.Slug))
		}
		if a.ApprovedAt != nil {
			return fmt.Sprintf("@%s is already approved.", a.Slug), false
		}
		if err := q.ApproveAgent(ctx, a.Slug); err != nil {
			return fail(err)
		}
		e.hub.Activity(ctx, "agent", projectID, "")
		return fmt.Sprintf("Approved @%s. Planners can now give it tasks.", a.Slug), false
	}
	return "Unknown tool.", true
}

// chatCall answers a chat message as an agent that can act through chatTools.
// Its cost is booked like any other direct call.
func (e *Engine) chatCall(ctx context.Context, projectID, ticketID string, agent store.Agent, system, user string) (string, error) {
	if agent.Provider == "fake" {
		return "[recorded] (test engine) " + clip(user, 80), nil
	}
	ctx, err := e.payingFor(ctx, projectID, ticketID)
	if err != nil {
		return "", err
	}
	// Acting for the customer needs a capable model whatever the agent's own tier.
	res, err := e.ask(ctx, agent, workTier, llm.Request{System: system, Content: llm.Text(user), MaxTokens: 4000, Tools: chatTools,
		Act: func(name string, input json.RawMessage) (string, bool) {
			return e.runChatTool(ctx, projectID, agent.Slug, name, input)
		}})
	e.bookCall(ctx, projectID, ticketID, "answer", res)
	return res.Text, err
}

// findSchedule finds one of the project's schedules by the name an agent gave.
func (e *Engine) findSchedule(ctx context.Context, projectID, name string) (store.Schedule, error) {
	all, err := e.st.Q().ProjectSchedules(ctx, projectID)
	if err != nil {
		return store.Schedule{}, err
	}
	want := strings.ToLower(strings.TrimSpace(name))
	var partial []store.Schedule
	for _, s := range all {
		if strings.ToLower(s.Name) == want {
			return s, nil
		}
		if want != "" && strings.Contains(strings.ToLower(s.Name), want) {
			partial = append(partial, s)
		}
	}
	if len(partial) == 1 {
		return partial[0], nil
	}
	return store.Schedule{}, fmt.Errorf("this project has no schedule named %q", name)
}

// upcomingText gives a schedule's next starts in its own timezone.
func upcomingText(s store.Schedule) string {
	if s.State != "active" || s.NextFireAt == nil {
		return "It has no further starts."
	}
	loc := scheduleLoc(s)
	times := append([]time.Time{*s.NextFireAt}, schedule.Upcoming(specOf(s), loc, *s.NextFireAt, 2)...)
	parts := make([]string, len(times))
	for i, t := range times {
		parts[i] = t.In(loc).Format("Mon 2 Jan 15:04")
	}
	return "Next: " + strings.Join(parts, ", ") + "."
}
