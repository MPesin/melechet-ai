package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"melechetai/api"
	"melechetai/internal/engine"
	"melechetai/internal/llm"
	"melechetai/internal/store"
	"melechetai/internal/tutorials"
	"melechetai/internal/view"
)

var _ api.ServerInterface = (*Server)(nil)

func list[T, V any](rows []T, conv func(T) V) []V {
	out := make([]V, 0, len(rows))
	for _, r := range rows {
		out = append(out, conv(r))
	}
	return out
}

// nameOf is how a person is named as the owner of something. Reading it is an
// audited PII read.
func (s *Server) nameOf(r *http.Request, userID string) string {
	p, err := s.pii.Profile(r.Context(), "api:registry", userID)
	if err != nil {
		return "owner"
	}
	if p.Name != "" {
		return p.Name
	}
	return p.Email
}

// agentView names an agent's owner only to that owner: the registry is
// shared, and one person's name is not for everyone else to read.
func (s *Server) agentView(r *http.Request, a store.Agent, mine string) api.Agent {
	own := a.OwnerUserID != nil && *a.OwnerUserID == userOf(r)
	if !own {
		mine = ""
	}
	out := view.Agent(a, mine)
	engine, model := s.eng.ModelFor(r.Context(), userOf(r), a, a.Model)
	out.Provider, out.Model = api.AgentProvider(engine), model
	// A built-in agent is the admin's to change; any other, its owner's.
	if a.CreatedBy != "system" {
		out.CanChange = own
	} else if u, err := s.st.Q().User(r.Context(), userOf(r)); err == nil {
		out.CanChange = u.IsAdmin
	}
	return out
}

func (s *Server) GetMe(w http.ResponseWriter, r *http.Request) {
	p, err := s.pii.Profile(r.Context(), "api:me", userOf(r))
	if err != nil {
		fail(w, err)
		return
	}
	u, err := s.st.Q().User(r.Context(), userOf(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.User{Id: view.ID(u.ID), Email: p.Email, Name: p.Name, Timezone: u.Timezone, IsAdmin: u.IsAdmin})
}

func (s *Server) UpdateMe(w http.ResponseWriter, r *http.Request) {
	in, ok := decode[api.UserUpdate](w, r)
	if !ok {
		return
	}
	if in.Timezone != nil {
		tz := strings.TrimSpace(*in.Timezone)
		if _, err := time.LoadLocation(tz); err != nil || tz == "" || tz == "Local" {
			writeError(w, http.StatusBadRequest, "that is not a timezone name like Europe/Berlin")
			return
		}
		if err := s.st.Q().SetUserTimezone(r.Context(), userOf(r), tz); err != nil {
			fail(w, err)
			return
		}
	}
	s.GetMe(w, r)
}

// --- the caller's API keys ---

func ptr[T any](v T) *T { return &v }

func (s *Server) GetApiKeys(w http.ResponseWriter, r *http.Request) {
	keys, mine, err := s.eng.Keys(r.Context(), userOf(r))
	if err != nil {
		fail(w, err)
		return
	}
	out := api.ApiKeys{Keys: []api.ApiKey{}}
	for _, p := range s.eng.Providers() {
		help := p.Key()
		v := api.ApiKey{Provider: p.ID(), Name: p.Name(), Prefix: help.Prefix, ConsoleUrl: help.ConsoleURL, Default: p.ID() == mine}
		if k, ok := keys[p.ID()]; ok {
			v.Set, v.Last4, v.Status, v.CheckedAt = true, &k.Last4, ptr(api.ApiKeyStatus(k.Status)), &k.CheckedAt
			if k.LastError != "" {
				v.Problem = &k.LastError
			}
			if v.Default && k.Status == string(llm.Valid) {
				out.Ready = true
			}
		}
		out.Keys = append(out.Keys, v)
	}
	writeJSON(w, http.StatusOK, out)
}

// keysAfter answers a change to the caller's keys with how they stand now.
func (s *Server) keysAfter(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		fail(w, err)
		return
	}
	s.GetApiKeys(w, r)
}

func (s *Server) SetApiKey(w http.ResponseWriter, r *http.Request, provider api.Provider) {
	if in, ok := decode[api.ApiKeyInput](w, r); ok {
		s.keysAfter(w, r, s.eng.SaveKey(r.Context(), userOf(r), provider, in.Key))
	}
}

func (s *Server) CheckApiKey(w http.ResponseWriter, r *http.Request, provider api.Provider) {
	s.keysAfter(w, r, s.eng.RecheckKey(r.Context(), userOf(r), provider))
}

func (s *Server) DeleteApiKey(w http.ResponseWriter, r *http.Request, provider api.Provider) {
	s.keysAfter(w, r, s.eng.DeleteKey(r.Context(), userOf(r), provider))
}

func (s *Server) SetDefaultProvider(w http.ResponseWriter, r *http.Request) {
	if in, ok := decode[api.DefaultProviderInput](w, r); ok {
		s.keysAfter(w, r, s.eng.UseProvider(r.Context(), userOf(r), in.Provider))
	}
}

// --- projects ---

func (s *Server) ListProjects(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Q().ProjectsFor(r.Context(), userOf(r))
	if err != nil {
		fail(w, err)
		return
	}
	ids := make([]string, len(rows))
	for i, p := range rows {
		ids[i] = p.ID
	}
	tickets, err := s.st.Q().TicketStates(r.Context(), ids)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view.Projects(rows, tickets))
}

// writeProject answers with one project the caller may see.
func (s *Server) writeProject(w http.ResponseWriter, r *http.Request, status int, p store.Project) {
	tickets, err := s.st.Q().TicketStates(r.Context(), []string{p.ID})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, status, view.Project(p, tickets[p.ID]))
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func (s *Server) CreateProject(w http.ResponseWriter, r *http.Request) {
	in, ok := decode[api.ProjectCreate](w, r)
	if !ok {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "a project needs a name")
		return
	}
	if err := s.eng.MayOwnAnotherProject(r.Context(), userOf(r)); err != nil {
		fail(w, err)
		return
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return strings.TrimSpace(*p)
	}
	budget := 20.0
	if in.BudgetUsd != nil {
		budget = *in.BudgetUsd
	}
	if budget < 0 {
		writeError(w, http.StatusBadRequest, "the budget cannot be negative")
		return
	}
	ctx, q := r.Context(), s.st.Q()
	base := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if base == "" {
		base = "project"
	}
	slug := base
	for i := 2; ; i++ {
		taken, err := q.SlugTaken(ctx, userOf(r), slug)
		if err != nil {
			fail(w, err)
			return
		}
		if !taken {
			break
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	p, err := q.CreateProject(ctx, userOf(r), name, slug, str(in.Description), str(in.TestCommand), budget)
	if err != nil {
		fail(w, err)
		return
	}
	if err := s.eng.InitRepo(ctx, p.ID, p.Name, str(in.GitUrl)); err != nil {
		_ = q.DeleteProject(ctx, p.ID)
		writeError(w, http.StatusBadRequest, "could not set up the repository: "+err.Error())
		return
	}
	s.writeProject(w, r, http.StatusCreated, p)
}

func (s *Server) GetProject(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	p, err := s.st.Q().ProjectFor(r.Context(), userOf(r), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	s.writeProject(w, r, http.StatusOK, p)
}

func (s *Server) UpdateProject(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	if !ownerOnly(w, r) {
		return
	}
	in, ok := decode[api.ProjectUpdate](w, r)
	if !ok {
		return
	}
	if in.BudgetUsd != nil && *in.BudgetUsd < 0 {
		writeError(w, http.StatusBadRequest, "the budget cannot be negative")
		return
	}
	if err := s.st.Q().UpdateProject(r.Context(), id.String(), in.Name, in.Description, in.TestCommand, in.BudgetUsd); err != nil {
		fail(w, err)
		return
	}
	s.eng.Kick() // a raised budget lets paused work continue
	s.GetProject(w, r, id)
}

func (s *Server) ListMemory(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	rows, err := s.st.Q().Memory(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, view.Memory))
}

func (s *Server) AddMemory(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	in, ok := decode[api.BodyInput](w, r)
	if !ok {
		return
	}
	if strings.TrimSpace(in.Body) == "" {
		writeError(w, http.StatusBadRequest, "the entry is empty")
		return
	}
	m, err := s.st.Q().AddMemory(r.Context(), id.String(), strings.TrimSpace(in.Body), "user")
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view.Memory(m))
}

func (s *Server) DeleteMemory(w http.ResponseWriter, r *http.Request, id api.ProjectId, memoryID uuid.UUID) {
	if err := s.st.Q().DeleteMemory(r.Context(), id.String(), memoryID.String()); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- tickets ---

func (s *Server) ListTickets(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	rows, err := s.st.Q().ProjectTickets(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, view.Ticket))
}

func (s *Server) CreateTicket(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	in, ok := decode[api.TicketCreate](w, r)
	if !ok {
		return
	}
	request := strings.TrimSpace(in.Request)
	if request == "" {
		writeError(w, http.StatusBadRequest, "say what you want done")
		return
	}
	ctx, q := r.Context(), s.st.Q()
	if _, err := q.Project(ctx, id.String()); err != nil {
		fail(w, err)
		return
	}
	n := store.NewTicket{ProjectID: id.String(), Request: request}
	if in.Agent != nil && strings.TrimSpace(*in.Agent) != "" {
		a, err := q.ProjectAgent(ctx, id.String(), strings.TrimSpace(*in.Agent))
		if err != nil || a.Role != "implementer" || !a.Usable() {
			writeError(w, http.StatusBadRequest, "that agent cannot be given tasks; choose another, or let the team decide")
			return
		}
		n.PreferredAgent = a.Slug
	} else if in.NewAgent != nil {
		n.NewAgentBrief = strings.TrimSpace(*in.NewAgent)
	}
	// Someone's key must pay for the work: the caller's, or the owner's.
	t, err := s.eng.CreateTicket(ctx, n)
	if err != nil {
		fail(w, err)
		return
	}
	title := request
	if i := strings.IndexAny(title, "\n."); i > 0 {
		title = title[:i]
	}
	if len(title) > 80 {
		title = title[:80]
	}
	_ = q.UpdateTicket(ctx, t.ID, store.TicketPatch{Title: &title})
	t.Title = title
	s.hub.Activity(ctx, "ticket", t.ProjectID, t.ID)
	s.eng.Kick()
	writeJSON(w, http.StatusCreated, view.Ticket(t))
}

func (s *Server) ticketDetail(w http.ResponseWriter, r *http.Request, id string) {
	ctx, q := r.Context(), s.st.Q()
	t, err := q.Ticket(ctx, id)
	if err != nil {
		fail(w, err)
		return
	}
	tasks, err := q.Tasks(ctx, id)
	if err != nil {
		fail(w, err)
		return
	}
	var pending []store.Agent
	owner := ""
	if t.Status == "agent_review" {
		pending, _ = q.PendingAgents(ctx, id)
		// A new agent belongs to the project's owner, whom its people know.
		if p, err := q.Project(ctx, t.ProjectID); err == nil {
			owner = s.nameOf(r, p.OwnerUserID)
		}
	}
	siblings, _ := q.ProjectTickets(ctx, t.ProjectID)
	project, _ := q.ProjectTasks(ctx, t.ProjectID)
	runs, _ := q.TicketRuns(ctx, id)
	d := view.TicketDetail(t, tasks, pending, owner, siblings, project, runs)
	payer, payerErr := q.Payer(ctx, "ticket", id)
	for i, a := range pending {
		engine, model := s.eng.ModelFor(ctx, payer, a, a.Model)
		d.PendingAgents[i].Provider, d.PendingAgents[i].Model = api.AgentProvider(engine), model
	}
	if agents, err := q.ProjectAgents(ctx, t.ProjectID); err == nil {
		for i, k := range tasks {
			for _, a := range agents {
				if a.Slug == k.AgentSlug {
					_, model := s.eng.ModelFor(ctx, payer, a, engine.TaskModel(k, a))
					d.Tasks[i].Model = &model
				}
			}
		}
	}
	if payerErr == nil {
		d.Payer = api.Payer{UserId: view.ID(payer), Name: s.nameOf(r, payer), You: payer == userOf(r)}
	}
	if p, err := q.TicketProposal(ctx, id); err == nil {
		if b, err := q.Brief(ctx, p.BriefID); err == nil {
			d.Brief = view.TicketBrief(b, p)
		}
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) GetTicket(w http.ResponseWriter, r *http.Request, id api.TicketId) {
	s.ticketDetail(w, r, id.String())
}

func (s *Server) ReviewTicket(w http.ResponseWriter, r *http.Request, id api.TicketId) {
	in, ok := decode[api.ReviewInput](w, r)
	if !ok {
		return
	}
	feedback := ""
	if in.Feedback != nil {
		feedback = *in.Feedback
	}
	if !in.Approve && strings.TrimSpace(feedback) == "" {
		writeError(w, http.StatusBadRequest, "write a comment, or approve")
		return
	}
	if err := s.eng.Review(r.Context(), id.String(), in.Approve, feedback); err != nil {
		fail(w, err)
		return
	}
	s.ticketDetail(w, r, id.String())
}

func (s *Server) CancelTicket(w http.ResponseWriter, r *http.Request, id api.TicketId) {
	if err := s.eng.Cancel(r.Context(), id.String()); err != nil {
		fail(w, err)
		return
	}
	s.ticketDetail(w, r, id.String())
}

func (s *Server) RetryTicket(w http.ResponseWriter, r *http.Request, id api.TicketId) {
	if err := s.eng.Retry(r.Context(), id.String()); err != nil {
		fail(w, err)
		return
	}
	s.ticketDetail(w, r, id.String())
}

func (s *Server) ListMessages(w http.ResponseWriter, r *http.Request, id api.TicketId) {
	rows, err := s.st.Q().Messages(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, view.Message))
}

func (s *Server) PostMessage(w http.ResponseWriter, r *http.Request, id api.TicketId) {
	in, ok := decode[api.BodyInput](w, r)
	if !ok {
		return
	}
	if strings.TrimSpace(in.Body) == "" {
		writeError(w, http.StatusBadRequest, "the message is empty")
		return
	}
	m, err := s.eng.UserMessage(r.Context(), id.String(), strings.TrimSpace(in.Body))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view.Message(m))
}

func (s *Server) ListProjectMessages(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	rows, err := s.st.Q().ProjectMessages(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, view.Message))
}

func (s *Server) PostProjectMessage(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	in, ok := decode[api.ChatInput](w, r)
	if !ok {
		return
	}
	if strings.TrimSpace(in.Body) == "" {
		writeError(w, http.StatusBadRequest, "the message is empty")
		return
	}
	to := ""
	if in.To != nil {
		to = *in.To
	}
	m, err := s.eng.ProjectMessage(r.Context(), id.String(), strings.TrimSpace(in.Body), to, nil)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view.Message(m))
}

// --- schedules ---

func (s *Server) scheduleViews(ctx context.Context, rows []store.Schedule) []api.Schedule {
	out := make([]api.Schedule, 0, len(rows))
	for _, sc := range rows {
		out = append(out, s.scheduleView(ctx, sc))
	}
	return out
}

func (s *Server) scheduleView(ctx context.Context, sc store.Schedule) api.Schedule {
	var last *store.ScheduleRun
	if runs, err := s.st.Q().ScheduleRuns(ctx, sc.ID, 1); err == nil && len(runs) == 1 {
		last = &runs[0]
	}
	return view.Schedule(sc, last)
}

func (s *Server) ListSchedules(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Q().SchedulesFor(r.Context(), userOf(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.scheduleViews(r.Context(), rows))
}

func (s *Server) ListProjectSchedules(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	rows, err := s.st.Q().ProjectSchedules(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.scheduleViews(r.Context(), rows))
}

func (s *Server) PreviewSchedule(w http.ResponseWriter, r *http.Request) {
	in, ok := decode[api.ScheduleWhen](w, r)
	if !ok {
		return
	}
	var days []string
	if in.Days != nil {
		days = *in.Days
	}
	sentence, tz, upcoming, err := s.eng.PreviewSchedule(r.Context(), s.st.Q().UserTimezone(r.Context(), userOf(r)), days, in.Times, deref(in.OnceDate), deref(in.Timezone))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.SchedulePreview{Sentence: sentence, Timezone: tz, Upcoming: upcoming})
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (s *Server) CreateSchedule(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	in, ok := decode[api.ScheduleCreate](w, r)
	if !ok {
		return
	}
	kind := string(in.Kind)
	input := engine.ScheduleInput{Name: in.Name, Instruction: &in.Instruction, Kind: &kind, Days: in.Days, Times: &in.Times,
		OnceDate: in.OnceDate, Timezone: in.Timezone, Agent: in.Agent, AllProjects: in.AllProjects,
		WebSearch: in.WebSearch, MaxRunUSD: in.MaxRunUsd, MonthlyUSD: in.MonthlyUsd, AllowedHosts: in.AllowedHosts}
	sc, err := s.eng.CreateSchedule(r.Context(), id.String(), input, "user")
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.scheduleView(r.Context(), sc))
}

func (s *Server) GetSchedule(w http.ResponseWriter, r *http.Request, id api.ScheduleId) {
	sc, err := s.st.Q().Schedule(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.scheduleView(r.Context(), sc))
}

func (s *Server) UpdateSchedule(w http.ResponseWriter, r *http.Request, id api.ScheduleId) {
	in, ok := decode[api.ScheduleUpdate](w, r)
	if !ok {
		return
	}
	input := engine.ScheduleInput{Name: in.Name, Instruction: in.Instruction, Days: in.Days, Times: in.Times, OnceDate: in.OnceDate,
		Timezone: in.Timezone, Agent: in.Agent, AllProjects: in.AllProjects, WebSearch: in.WebSearch,
		MaxRunUSD: in.MaxRunUsd, MonthlyUSD: in.MonthlyUsd, AllowedHosts: in.AllowedHosts}
	sc, err := s.eng.UpdateSchedule(r.Context(), id.String(), input, "user")
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.scheduleView(r.Context(), sc))
}

func (s *Server) DeleteSchedule(w http.ResponseWriter, r *http.Request, id api.ScheduleId) {
	if err := s.eng.DeleteSchedule(r.Context(), id.String()); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) PauseSchedule(w http.ResponseWriter, r *http.Request, id api.ScheduleId) {
	sc, err := s.eng.PauseSchedule(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.scheduleView(r.Context(), sc))
}

func (s *Server) ResumeSchedule(w http.ResponseWriter, r *http.Request, id api.ScheduleId) {
	sc, err := s.eng.ResumeSchedule(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.scheduleView(r.Context(), sc))
}

func (s *Server) StartScheduleNow(w http.ResponseWriter, r *http.Request, id api.ScheduleId) {
	run, err := s.eng.StartNow(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view.ScheduleRun(run))
}

func (s *Server) ListScheduleRuns(w http.ResponseWriter, r *http.Request, id api.ScheduleId) {
	rows, err := s.st.Q().ScheduleRuns(r.Context(), id.String(), 200)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, view.ScheduleRun))
}

func (s *Server) GetScheduleRun(w http.ResponseWriter, r *http.Request, id api.ScheduleRunId) {
	ctx := r.Context()
	q := s.st.Q()
	run, err := q.ScheduleRun(ctx, id.String())
	if err != nil {
		fail(w, err)
		return
	}
	sc, err := q.Schedule(ctx, run.ScheduleID)
	if err != nil {
		fail(w, err)
		return
	}
	runs, err := q.ScheduleRunRuns(ctx, run.ID)
	if err != nil {
		fail(w, err)
		return
	}
	files, err := q.ScheduleRunFiles(ctx, run.ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view.ScheduleRunDetail(sc, run, runs, files))
}

func (s *Server) CancelScheduleRun(w http.ResponseWriter, r *http.Request, id api.ScheduleRunId) {
	run, err := s.eng.CancelScheduleRun(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view.ScheduleRun(run))
}

func (s *Server) ListChatReads(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	rows, err := s.st.Q().ChatReads(r.Context(), userOf(r), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, func(c store.ChatRead) api.ChatRead { return api.ChatRead{Channel: c.Channel, SeenAt: c.SeenAt} }))
}

func (s *Server) MarkChatRead(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	in, ok := decode[api.ChatReadInput](w, r)
	if !ok {
		return
	}
	at := time.Now()
	if in.SeenAt != nil && in.SeenAt.Before(at) {
		at = *in.SeenAt
	}
	c, err := s.st.Q().MarkChatRead(r.Context(), userOf(r), id.String(), in.Channel, at)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.ChatRead{Channel: c.Channel, SeenAt: c.SeenAt})
}

func (s *Server) ListProjectTasks(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	rows, err := s.st.Q().ProjectTasks(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, view.TaskRef))
}

func (s *Server) ListRuns(w http.ResponseWriter, r *http.Request, id api.TicketId) {
	rows, err := s.st.Q().TicketRuns(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, view.Run))
}

func (s *Server) ListDecisions(w http.ResponseWriter, r *http.Request, id api.TicketId) {
	rows, err := s.st.Q().Decisions(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, view.Decision))
}

func (s *Server) ListArtifacts(w http.ResponseWriter, r *http.Request, id api.TicketId) {
	rows, err := s.st.Q().Artifacts(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, view.Artifact))
}

func (s *Server) ListProjectArtifacts(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	rows, err := s.st.Q().ProjectFiles(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, view.Artifact))
}

// GetArtifactFile sends a file artifact's bytes from the repository. Only a
// PDF is shown in place, and only inside this site's own pages; anything else
// is a download, so nothing an agent wrote runs as a page of this site.
func (s *Server) GetArtifactFile(w http.ResponseWriter, r *http.Request, id api.ArtifactId) {
	projectID, name, err := s.st.Q().ArtifactFile(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	raw, err := s.eng.File(r.Context(), projectID, name)
	if errors.Is(err, engine.ErrTooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "this file is too large to send; it is in the project repository")
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	sendFile(w, name, raw, true)
}

// --- runs ---

func (s *Server) GetRun(w http.ResponseWriter, r *http.Request, id api.RunId) {
	run, err := s.st.Q().Run(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view.Run(run))
}

func (s *Server) ListRunEvents(w http.ResponseWriter, r *http.Request, id api.RunId, params api.ListRunEventsParams) {
	var after int64
	if params.After != nil {
		after = *params.After
	}
	rows, err := s.st.Q().RunEvents(r.Context(), id.String(), after)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, view.RunEvent))
}

func (s *Server) StopRun(w http.ResponseWriter, r *http.Request, id api.RunId) {
	if err := s.eng.StopRun(r.Context(), id.String()); err != nil {
		fail(w, err)
		return
	}
	s.GetRun(w, r, id)
}

// --- agents and fleet ---

func (s *Server) ListAgents(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Q().AgentsFor(r.Context(), userOf(r))
	if err != nil {
		fail(w, err)
		return
	}
	mine := s.nameOf(r, userOf(r))
	writeJSON(w, http.StatusOK, list(rows, func(a store.Agent) api.Agent { return s.agentView(r, a, mine) }))
}

func (s *Server) GetAgent(w http.ResponseWriter, r *http.Request, slug string) {
	a, err := s.st.Q().AgentFor(r.Context(), userOf(r), slug)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.agentView(r, a, s.nameOf(r, userOf(r))))
}

// agentToChange finds an agent the caller may change, or answers the request.
// An agent is changed by whoever it belongs to: the built-in team by the
// platform's admin, any other agent by its owner. Someone who can see it
// through a shared project, but does not own it, cannot.
func (s *Server) agentToChange(w http.ResponseWriter, r *http.Request, slug string) (store.Agent, bool) {
	a, err := s.st.Q().AgentFor(r.Context(), userOf(r), slug)
	if err != nil {
		fail(w, err)
		return a, false
	}
	if a.CreatedBy == "system" {
		return a, s.adminOnly(w, r)
	}
	if a.OwnerUserID == nil || *a.OwnerUserID != userOf(r) {
		writeError(w, http.StatusForbidden, "only the person this agent belongs to can change it")
		return a, false
	}
	return a, true
}

func (s *Server) UpdateAgent(w http.ResponseWriter, r *http.Request, slug string) {
	in, ok := decode[api.AgentUpdate](w, r)
	if !ok {
		return
	}
	a, ok := s.agentToChange(w, r, slug)
	if !ok {
		return
	}
	p := store.AgentPatch{Name: in.Name, Purpose: in.Purpose, Instructions: in.Instructions, Model: in.Model, PlannerPicksModel: in.PlannerPicksModel}
	if in.Skills != nil {
		p.Skills = append([]string{}, *in.Skills...)
	}
	if in.Tools != nil {
		p.Tools = append([]string{}, *in.Tools...)
	}
	if err := s.eng.UpdateAgent(r.Context(), userOf(r), a, p); err != nil {
		fail(w, err)
		return
	}
	s.GetAgent(w, r, slug)
}

func (s *Server) ResetAgent(w http.ResponseWriter, r *http.Request, slug string) {
	a, ok := s.agentToChange(w, r, slug)
	if !ok {
		return
	}
	if err := s.eng.ResetAgent(r.Context(), a); err != nil {
		fail(w, err)
		return
	}
	s.GetAgent(w, r, slug)
}

func (s *Server) GetModels(w http.ResponseWriter, r *http.Request) {
	out := s.eng.ModelCatalog(r.Context(), userOf(r))
	if u, err := s.st.Q().User(r.Context(), userOf(r)); err == nil {
		out.CanChange = u.IsAdmin
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) SetModelTiers(w http.ResponseWriter, r *http.Request) {
	if !s.adminOnly(w, r) {
		return
	}
	in, ok := decode[api.ModelTiersInput](w, r)
	if !ok {
		return
	}
	var changes []engine.TierChange
	for _, c := range in.Changes {
		change := engine.TierChange{Tier: string(c.Tier), Provider: c.Provider}
		if c.Model != nil {
			change.Model = *c.Model
		}
		changes = append(changes, change)
	}
	if err := s.eng.SetTiers(r.Context(), userOf(r), changes); err != nil {
		fail(w, err)
		return
	}
	s.GetModels(w, r)
}

func (s *Server) SetAgentStage(w http.ResponseWriter, r *http.Request, slug string) {
	in, ok := decode[api.StageInput](w, r)
	if !ok {
		return
	}
	reason := ""
	if in.Reason != nil {
		reason = strings.TrimSpace(*in.Reason)
	}
	if _, ok := s.agentToChange(w, r, slug); !ok {
		return
	}
	if err := s.eng.SetAgentStage(r.Context(), slug, string(in.Stage), reason); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.GetAgent(w, r, slug)
}

func (s *Server) GetFleetSummary(w http.ResponseWriter, r *http.Request) {
	sum, err := s.eng.FleetSummary(r.Context(), userOf(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (s *Server) ListTutorials(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, list(tutorials.All(), func(t tutorials.Tutorial) api.Tutorial {
		return api.Tutorial{Id: t.ID, Title: t.Title, Summary: t.Summary, Body: t.Body}
	}))
}

func (s *Server) GetUsage(w http.ResponseWriter, r *http.Request) {
	ctx, q := r.Context(), s.st.Q()
	slice := func(u store.UsageRow) api.UsageSlice {
		out := api.UsageSlice{Key: u.Key, Label: u.Label, Calls: u.Calls, InputTokens: u.InTokens, OutputTokens: u.OutTokens, CostUsd: u.CostUSD}
		if u.BudgetUSD > 0 {
			out.BudgetUsd = &u.BudgetUSD
		}
		return out
	}
	me := userOf(r)
	tz := q.UserTimezone(ctx, me).String()
	var out api.Usage
	paid, err := q.UsagePaidBy(ctx, me, tz)
	if err != nil {
		fail(w, err)
		return
	}
	for _, part := range []struct {
		dst  *[]api.UsageSlice
		load func() ([]store.UsageRow, error)
	}{
		{&out.Totals, func() ([]store.UsageRow, error) { return q.UsageTotals(ctx, me, tz) }},
		{&out.ByDay, func() ([]store.UsageRow, error) { return q.UsageByDay(ctx, me, 30, tz) }},
		{&out.ByProject, func() ([]store.UsageRow, error) { return q.UsageByProject(ctx, me) }},
		{&out.ByAgent, func() ([]store.UsageRow, error) { return q.UsageByAgent(ctx, me) }},
		{&out.ByModel, func() ([]store.UsageRow, error) { return q.UsageByModel(ctx, me) }},
	} {
		rows, err := part.load()
		if err != nil {
			fail(w, err)
			return
		}
		*part.dst = list(rows, slice)
	}
	out.PaidByYou = list(paid, slice)
	writeJSON(w, http.StatusOK, out)
}

// --- notifications and push ---

func (s *Server) ListNotifications(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Q().Notifications(r.Context(), userOf(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, view.Notification))
}

func (s *Server) MarkNotificationRead(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	if err := s.st.Q().MarkNotificationRead(r.Context(), userOf(r), id.String()); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) GetPushConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, api.PushConfig{VapidPublicKey: s.push.PublicKey})
}

func (s *Server) AddPushSubscription(w http.ResponseWriter, r *http.Request) {
	in, ok := decode[api.PushSubscriptionInput](w, r)
	if !ok {
		return
	}
	if !strings.HasPrefix(in.Endpoint, "https://") || in.Keys.P256dh == "" || in.Keys.Auth == "" {
		writeError(w, http.StatusBadRequest, "not a valid push subscription")
		return
	}
	data, _ := json.Marshal(in)
	if err := s.st.Q().AddPushSubscription(r.Context(), userOf(r), in.Endpoint, data); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- live updates ---

// Stream sends Server-Sent Events: only those of projects the caller is a
// member of, and the caller's own notifications (the hub decides). Filters
// narrow run events and messages further, to one ticket or project;
// notifications always pass.
func (s *Server) Stream(w http.ResponseWriter, r *http.Request, params api.StreamParams) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming is not supported")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	events, stop := s.hub.Subscribe(r.Context(), userOf(r))
	defer stop()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			// A suspended or deleted account stops receiving here.
			if u, err := s.st.Q().User(r.Context(), userOf(r)); err != nil || u.Status != "active" {
				return
			}
			fmt.Fprint(w, ": ping\n\n")
		case ev := <-events:
			if ev.Kind != api.StreamEventKindNotification {
				if params.TicketId != nil && (ev.TicketId == nil || *ev.TicketId != *params.TicketId) {
					continue
				}
				if params.ProjectId != nil && (ev.ProjectId == nil || *ev.ProjectId != *params.ProjectId) {
					continue
				}
			}
			data, _ := json.Marshal(ev)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Kind, data)
		}
		flusher.Flush()
	}
}
