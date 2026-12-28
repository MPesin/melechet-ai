package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"melechetai/internal/schedule"
	"melechetai/internal/store"
)

// ScheduleInput is what the customer (through the API or a chat agent) may
// set on a schedule. Nil fields are left as they are on an update and take
// their defaults on a create.
type ScheduleInput struct {
	Name, Instruction, Kind *string
	Days, Times             *[]string
	OnceDate, Timezone      *string
	Agent                   *string
	AllProjects, WebSearch  *bool
	MaxRunUSD, MonthlyUSD   *float64
	AllowedHosts            *[]string // work: the sites its runs may reach
}

// ErrInvalid marks a problem with what the customer asked for.
type ErrInvalid struct{ msg string }

func (e ErrInvalid) Error() string { return e.msg }

func invalid(format string, a ...any) error { return ErrInvalid{fmt.Sprintf(format, a...)} }

// Invalid makes an ErrInvalid with a message for the person.
func Invalid(msg string) error { return ErrInvalid{msg} }

// PreviewSchedule checks days and times and says them in words, with the
// next three starts. Forms and chat agents use it instead of working out
// dates themselves.
// loc is the timezone to use when the request names none.
func (e *Engine) PreviewSchedule(ctx context.Context, loc *time.Location, days, times []string, onceDate, timezone string) (sentence, tz string, upcoming []time.Time, err error) {
	if timezone != "" {
		if loc, err = time.LoadLocation(timezone); err != nil || timezone == "Local" {
			return "", "", nil, invalid("%q is not a timezone name like Europe/Berlin", timezone)
		}
	}
	spec, err := schedule.Normalize(schedule.Spec{Days: days, Times: times, OnceDate: onceDate})
	if err != nil {
		return "", "", nil, ErrInvalid{err.Error()}
	}
	upcoming = schedule.Upcoming(spec, loc, time.Now(), 3)
	if len(upcoming) == 0 {
		return "", "", nil, invalid("that date and time have already passed")
	}
	return schedule.Sentence(spec), loc.String(), upcoming, nil
}

// apply writes in onto s and checks the result as a whole.
func (e *Engine) applyScheduleInput(ctx context.Context, s *store.Schedule, in ScheduleInput, creating bool) error {
	q := e.st.Q()
	set := func(dst *string, src *string) {
		if src != nil {
			*dst = strings.TrimSpace(*src)
		}
	}
	set(&s.Name, in.Name)
	set(&s.Instruction, in.Instruction)
	if creating {
		set(&s.Kind, in.Kind)
	}
	set(&s.AgentSlug, in.Agent)
	if in.Timezone != nil && strings.TrimSpace(*in.Timezone) != "" {
		s.Timezone = strings.TrimSpace(*in.Timezone)
	}
	if in.Days != nil {
		s.Days = *in.Days
	}
	if in.Times != nil {
		s.Times = *in.Times
	}
	if in.OnceDate != nil {
		if d := strings.TrimSpace(*in.OnceDate); d == "" {
			s.OnceDate = nil
		} else {
			s.OnceDate = &d
		}
	}
	if in.AllProjects != nil {
		s.AllProjects = *in.AllProjects
	}
	if in.WebSearch != nil {
		s.WebSearch = *in.WebSearch
	}
	if in.MaxRunUSD != nil {
		s.MaxRunUSD = *in.MaxRunUSD
	}
	if in.AllowedHosts != nil {
		hosts, err := normalizeHosts(*in.AllowedHosts)
		if err != nil {
			return err
		}
		s.AllowedHosts = hosts
	}
	if in.MonthlyUSD != nil {
		if *in.MonthlyUSD <= 0 {
			s.MonthlyUSD = nil
		} else {
			s.MonthlyUSD = in.MonthlyUSD
		}
	}

	if s.Kind != "reminder" && s.Kind != "briefing" && s.Kind != "work" {
		return invalid("a schedule is a reminder, a briefing or work")
	}
	if s.Instruction == "" {
		return invalid("say what should happen each time")
	}
	if s.Name == "" {
		words := strings.Fields(s.Instruction)
		if len(words) > 6 {
			words = words[:6]
		}
		s.Name = strings.TrimRight(strings.Join(words, " "), ".,;:")
	}
	if len(s.Name) > 80 {
		s.Name = s.Name[:80]
	}
	if s.Timezone == "" {
		s.Timezone = q.ProjectTimezone(ctx, s.ProjectID).String()
	}
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil || s.Timezone == "Local" {
		return invalid("%q is not a timezone name like Europe/Berlin", s.Timezone)
	}
	once := ""
	if s.OnceDate != nil {
		once = *s.OnceDate
	}
	spec, err := schedule.Normalize(schedule.Spec{Days: s.Days, Times: s.Times, OnceDate: once})
	if err != nil {
		return ErrInvalid{err.Error()}
	}
	s.Days, s.Times = spec.Days, spec.Times

	// What each kind may carry.
	switch s.Kind {
	case "reminder":
		s.AgentSlug, s.AllProjects, s.WebSearch, s.MonthlyUSD, s.AllowedHosts = "", false, false, nil, nil
	case "briefing":
		s.AllowedHosts = nil
		if s.AgentSlug == "" {
			s.AgentSlug = "manager"
		}
	case "work":
		s.AllProjects, s.WebSearch = false, false
		if s.AgentSlug == "" {
			s.AgentSlug = defaultWorkAgent
		}
		if s.MaxRunUSD <= 0 {
			s.MaxRunUSD = 3
		}
		if s.MonthlyUSD == nil {
			return invalid("a work schedule needs a spending limit per month")
		}
	}
	if s.AgentSlug != "" {
		a, err := q.ProjectAgent(ctx, s.ProjectID, s.AgentSlug)
		if err != nil || a.Stage == "retired" {
			return invalid("there is no agent named @%s", s.AgentSlug)
		}
		if s.Kind == "work" && a.Role != "implementer" {
			return invalid("@%s does not do tasks; choose an agent that does", s.AgentSlug)
		}
		if s.Kind == "work" && !a.Usable() {
			return invalid("@%s is not approved yet. A work schedule runs with nobody watching, so it needs an approved agent", s.AgentSlug)
		}
	}

	// The timetable. An active schedule always knows its next start.
	if s.State == "active" {
		next, ok := schedule.Next(spec, loc, time.Now())
		if !ok {
			if creating {
				return invalid("that date and time have already passed")
			}
			s.State, s.NextFireAt = "ended", nil
		} else {
			s.NextFireAt = &next
		}
	}
	return nil
}

// CreateSchedule makes a schedule. by is "user" or the slug of the agent
// acting for them. A work schedule runs unattended, so its instruction is
// checked by the security agent before it is saved.
func (e *Engine) CreateSchedule(ctx context.Context, projectID string, in ScheduleInput, by string) (store.Schedule, error) {
	q := e.st.Q()
	if _, err := q.Project(ctx, projectID); err != nil {
		return store.Schedule{}, err
	}
	if err := e.roomForSchedule(ctx, projectID); err != nil {
		return store.Schedule{}, err
	}
	s := store.Schedule{ProjectID: projectID, State: "active", CreatedBy: by, MaxRunUSD: 3}
	if err := e.applyScheduleInput(ctx, &s, in, true); err != nil {
		return store.Schedule{}, err
	}
	if s.Kind == "work" {
		if err := e.checkInstruction(ctx, projectID, nil, s.Name, s.Instruction, s.AllowedHosts); err != nil {
			return store.Schedule{}, err
		}
	}
	// A reminder costs nothing; a briefing or work needs someone's key.
	payer, perr := e.PayerFor(ctx, projectID)
	if perr != nil && s.Kind != "reminder" {
		return store.Schedule{}, perr
	}
	out, err := q.CreateSchedule(ctx, s)
	if err == nil && payer != "" {
		err = q.SetPayer(ctx, "schedule", out.ID, payer)
	}
	if err == nil {
		e.hub.Activity(ctx, "schedule", projectID, "")
	}
	return out, err
}

// roomForSchedule is ErrInvalid when a project already has as many live
// schedules as it may.
func (e *Engine) roomForSchedule(ctx context.Context, projectID string) error {
	n, err := e.st.Q().LiveSchedules(ctx, projectID)
	if err != nil {
		return err
	}
	if n >= maxSchedulesPerProject {
		return invalid("this project already has %d schedules, the most a project may have. Delete one that is no longer needed", n)
	}
	return nil
}

// UpdateSchedule changes a schedule from its next start on. A changed work
// instruction is checked by the security agent first; a run already under
// way finishes with the instruction it started with.
func (e *Engine) UpdateSchedule(ctx context.Context, id string, in ScheduleInput, by string) (store.Schedule, error) {
	q := e.st.Q()
	// The check is a model call: make it before taking the engine lock.
	if cur, err := q.Schedule(ctx, id); err != nil {
		return cur, err
	} else if cur.Kind == "work" {
		instruction, hosts := cur.Instruction, cur.AllowedHosts
		if in.Instruction != nil && strings.TrimSpace(*in.Instruction) != "" {
			instruction = strings.TrimSpace(*in.Instruction)
		}
		if in.AllowedHosts != nil {
			if hosts, err = normalizeHosts(*in.AllowedHosts); err != nil {
				return cur, err
			}
		}
		if instruction != cur.Instruction || !slices.Equal(hosts, cur.AllowedHosts) {
			if err := e.checkInstruction(ctx, cur.ProjectID, &cur.ID, cur.Name, instruction, hosts); err != nil {
				return cur, err
			}
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	s, err := q.Schedule(ctx, id)
	if err != nil {
		return s, err
	}
	in.Kind = nil
	// What the schedule does from now on is what this person wrote, so it is
	// paid like anything else they start. An agent changing it from a run
	// acts as that run's payer.
	if s.Kind != "reminder" && actorOf(ctx) != "" {
		if err := e.assignPayer(ctx, "schedule", s.ID, s.ProjectID); err != nil {
			return s, err
		}
	}
	// A one-time schedule that is edited to a later time runs again.
	if s.State == "ended" && (in.OnceDate != nil || in.Days != nil || in.Times != nil) {
		if err := e.roomForSchedule(ctx, s.ProjectID); err != nil {
			return s, err
		}
		s.State = "active"
	}
	if err := e.applyScheduleInput(ctx, &s, in, false); err != nil {
		return s, err
	}
	if err := q.SaveSchedule(ctx, s); err != nil {
		return s, err
	}
	e.hub.Activity(ctx, "schedule", s.ProjectID, "")
	return q.Schedule(ctx, id)
}

// PauseSchedule stops a schedule until it is resumed. A run under way carries on.
func (e *Engine) PauseSchedule(ctx context.Context, id string) (store.Schedule, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	q := e.st.Q()
	s, err := q.Schedule(ctx, id)
	if err != nil || s.State != "active" {
		return s, err
	}
	reason := "Paused by you on " + time.Now().In(scheduleLoc(s)).Format("Mon 2 Jan") + ". Nothing starts until you resume it."
	s.State, s.PauseReason, s.NextFireAt = "paused", &reason, nil
	if err := q.SaveSchedule(ctx, s); err != nil {
		return s, err
	}
	e.hub.Activity(ctx, "schedule", s.ProjectID, "")
	return q.Schedule(ctx, id)
}

// ResumeSchedule restarts a paused schedule from now. Starts missed while it
// was paused are not made up.
func (e *Engine) ResumeSchedule(ctx context.Context, id string) (store.Schedule, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	q := e.st.Q()
	s, err := q.Schedule(ctx, id)
	if err != nil {
		return s, err
	}
	if s.State != "paused" {
		return s, ErrWrongState
	}
	next, ok := schedule.Next(specOf(s), scheduleLoc(s), time.Now())
	if !ok {
		return s, invalid("its date has passed; edit the schedule to give it a new time")
	}
	s.State, s.PauseReason, s.NextFireAt, s.ConsecutiveFailures = "active", nil, &next, 0
	if err := q.SaveSchedule(ctx, s); err != nil {
		return s, err
	}
	e.hub.Activity(ctx, "schedule", s.ProjectID, "")
	return q.Schedule(ctx, id)
}

// DeleteSchedule removes a schedule and its history. Files its runs made, and
// tickets older schedules created, stay.
func (e *Engine) DeleteSchedule(ctx context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	q := e.st.Q()
	s, err := q.Schedule(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}
	if err := q.DeleteSchedule(ctx, id); err != nil {
		return err
	}
	e.hub.Activity(ctx, "schedule", s.ProjectID, "")
	return nil
}

// maxAllowedHosts is how many sites a work schedule may list.
const maxAllowedHosts = 20

// normalizeHosts turns what the customer typed ("https://www.example.com/jobs",
// "*.example.org") into site names, each allowing its subdomains.
func normalizeHosts(in []string) ([]string, error) {
	var out []string
	for _, h := range in {
		h = strings.ToLower(strings.TrimSpace(h))
		h = strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://")
		h, _, _ = strings.Cut(h, "/")
		if host, _, err := net.SplitHostPort(h); err == nil {
			h = host
		}
		h = strings.TrimSuffix(strings.TrimPrefix(h, "*."), ".")
		if h == "" {
			continue
		}
		if !strings.Contains(h, ".") || net.ParseIP(h) != nil || strings.Trim(h, "abcdefghijklmnopqrstuvwxyz0123456789.-") != "" ||
			strings.HasPrefix(h, ".") || strings.HasPrefix(h, "-") || strings.Contains(h, "..") {
			return nil, invalid("%q is not a site name like example.com", h)
		}
		if !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	if len(out) > maxAllowedHosts {
		return nil, invalid("a schedule may list at most %d sites", maxAllowedHosts)
	}
	slices.Sort(out)
	return out, nil
}
