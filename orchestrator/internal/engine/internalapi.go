package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"strings"
	"time"

	"melechetai/api"
	"melechetai/internal/hub"
	"melechetai/internal/llm"
	"melechetai/internal/schedule"
	"melechetai/internal/secure"
	"melechetai/internal/store"
	"melechetai/internal/view"
)

// messageBudget caps how many messages one run may send, so two agents cannot
// talk each other into an endless exchange.
const messageBudget = 20

type runKey struct{}

// proxyKey carries the key a proxied request is sent with, and whose it is.
type proxyKey struct{ key, payer string }

// InternalHandler serves the API that workers use. It listens on its own port,
// reachable only from the worker network, never through Caddy.
func (e *Engine) InternalHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /internal/v1/events", e.handleEvent)
	mux.HandleFunc("POST /internal/v1/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		_ = e.st.Q().Heartbeat(r.Context(), runOf(r).ID)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /internal/v1/inbox", e.handleInbox)
	mux.HandleFunc("POST /internal/v1/tools/{tool}", e.handleTool)

	for _, p := range e.cfg.Providers {
		mux.Handle(proxyPrefix(p)+"/", e.modelProxy(p))
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" {
			token = r.Header.Get("x-api-key")
		}
		run, err := e.st.Q().RunByToken(r.Context(), secure.HashToken(token))
		if token == "" || err != nil || !run.Live() {
			http.Error(w, `{"error":"invalid or expired run token"}`, http.StatusUnauthorized)
			return
		}
		ctx := context.WithValue(r.Context(), runKey{}, run)
		if payer, err := e.st.Q().Payer(ctx, "run", run.ID); err == nil {
			ctx = WithActor(ctx, payer)
		}
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
}

func proxyPrefix(p llm.Provider) string { return "/internal/" + p.ID() }

// modelProxy passes a worker's model calls on to a provider. The requests
// carry only a run token; here they get the key of the person who pays for
// the run, and reach only the few paths an agent needs.
func (e *Engine) modelProxy(p llm.Provider) http.Handler {
	meter, metered := p.(llm.Meter)
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(p.BaseURL())
			pr.Out.URL.Path = p.BaseURL().Path + strings.TrimPrefix(pr.In.URL.Path, proxyPrefix(p))
			pr.Out.URL.RawPath = ""
			// Without this, answers come plain and can be read below.
			pr.Out.Header.Del("Accept-Encoding")
			p.Authorize(pr.Out.Header, pr.In.Context().Value(proxyKey{}).(proxyKey).key)
		},
		ModifyResponse: func(resp *http.Response) error {
			ctx := resp.Request.Context()
			used := ctx.Value(proxyKey{}).(proxyKey)
			e.noteAnswer(ctx, p, used.payer, used.key, resp)
			if metered {
				run := ctx.Value(runKey{}).(store.Run)
				meter.Watch(resp, func(model string, u llm.Usage) {
					if model == "" {
						model = run.Model
					}
					if err := e.st.Q().AddRunCost(context.WithoutCancel(ctx), run.ID, llm.Cost(p.ID(), model, u)); err != nil {
						slog.Error("could not book a model call", "run", run.ID, "err", err)
					}
				})
			}
			return nil
		},
		FlushInterval: -1, // model responses are streamed
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		run := runOf(r)
		refuse := func(status int, kind, msg string) {
			writeJSON(w, status, map[string]any{"type": "error", "error": map[string]string{"type": kind, "message": msg}})
		}
		path, ok := llm.CleanPath(r.URL, proxyPrefix(p))
		if !ok || !p.Allowed(r.Method, path) || e.providerOfRun(run) != p {
			slog.Warn("a worker asked for an API path that is not allowed", "run", run.ID, "method", r.Method, "path", r.URL.EscapedPath())
			refuse(http.StatusNotFound, "not_found_error", "this path is not available to agents")
			return
		}
		// An engine with a meter does not stop at a limit by itself.
		if metered && run.BudgetUSD != nil && run.CostUSD >= *run.BudgetUSD {
			refuse(http.StatusBadRequest, "invalid_request_error", fmt.Sprintf("this run reached its spending limit of $%.2f", *run.BudgetUSD))
			return
		}
		payer, err := e.st.Q().Payer(r.Context(), "run", run.ID)
		if err != nil {
			refuse(http.StatusUnauthorized, "authentication_error", "nobody pays for this run")
			return
		}
		key, err := e.usableKey(r.Context(), payer, p.ID())
		if err != nil {
			// Nothing about a person goes into a worker, and so into a transcript.
			refuse(http.StatusUnauthorized, "authentication_error", "the API key that pays for this run cannot be used right now")
			return
		}
		proxy.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), proxyKey{}, proxyKey{key, payer})))
	})
}

func runOf(r *http.Request) store.Run { return r.Context().Value(runKey{}).(store.Run) }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// completion is the run.completed event a worker sends last.
type completion struct {
	Status  string          `json:"status"`
	Result  string          `json:"result"`
	CostUSD *float64        `json:"costUsd"`
	Turns   int             `json:"turns"`
	Output  json.RawMessage `json:"output"`
	Usage   struct {
		InputTokens      int64 `json:"inputTokens"`
		OutputTokens     int64 `json:"outputTokens"`
		CacheReadTokens  int64 `json:"cacheReadTokens"`
		CacheWriteTokens int64 `json:"cacheWriteTokens"`
	} `json:"usage"`
}

func (e *Engine) handleEvent(w http.ResponseWriter, r *http.Request) {
	run := runOf(r)
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&raw); err != nil {
		http.Error(w, `{"error":"bad event"}`, http.StatusBadRequest)
		return
	}
	var seq int
	var typ string
	ts := time.Now()
	_ = json.Unmarshal(raw["seq"], &seq)
	_ = json.Unmarshal(raw["type"], &typ)
	_ = json.Unmarshal(raw["ts"], &ts)
	for _, k := range []string{"v", "runId", "seq", "ts", "type"} {
		delete(raw, k)
	}
	payload, _ := json.Marshal(raw)
	ctx := r.Context()
	id, err := e.st.Q().AddRunEvent(ctx, run.ID, seq, ts, typ, payload)
	if err != nil {
		http.Error(w, `{"error":"store event"}`, http.StatusInternalServerError)
		return
	}
	_ = e.st.Q().Heartbeat(ctx, run.ID)
	if id != 0 {
		ev := view.RunEvent(store.RunEvent{ID: id, RunID: run.ID, Seq: seq, TS: ts, Type: typ, Payload: payload})
		rid := view.ID(run.ID)
		out := api.StreamEvent{Kind: api.StreamEventKindRunEvent, RunEvent: &ev, RunId: &rid}
		if run.TicketID != "" {
			tid := view.ID(run.TicketID)
			out.TicketId = &tid
		}
		e.hub.Publish(ctx, hub.Project(run.ProjectID), out)
	}
	if typ == "run.completed" {
		var c completion
		_ = json.Unmarshal(payload, &c)
		res := store.RunResult{Status: "failed", Result: c.Result, Output: c.Output, Turns: c.Turns,
			InputTokens: c.Usage.InputTokens, OutputTokens: c.Usage.OutputTokens,
			CacheReadTokens: c.Usage.CacheReadTokens, CacheWriteTokens: c.Usage.CacheWriteTokens}
		if c.CostUSD != nil {
			res.CostUSD = *c.CostUSD
		} // else the proxy counted it, call by call
		switch c.Status {
		case "succeeded", "cancelled":
			res.Status = c.Status
		default:
			res.Error = c.Status + ": " + c.Result
		}
		e.Finish(ctx, run.ID, res)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (e *Engine) handleInbox(w http.ResponseWriter, r *http.Request) {
	run := runOf(r)
	if run.TicketID == "" { // a scheduled run has no thread, so nothing can arrive
		writeJSON(w, http.StatusOK, []struct{}{})
		return
	}
	msgs, err := e.st.Q().TakeInbox(r.Context(), run.TicketID, run.AgentSlug)
	if err != nil {
		http.Error(w, `{"error":"inbox"}`, http.StatusInternalServerError)
		return
	}
	type item struct {
		From string `json:"from"`
		Kind string `json:"kind"`
		Body string `json:"body"`
	}
	out := []item{}
	for _, m := range msgs {
		out = append(out, item{From: m.Author, Kind: m.AuthorKind, Body: m.Body})
	}
	writeJSON(w, http.StatusOK, out)
}

func (e *Engine) handleTool(w http.ResponseWriter, r *http.Request) {
	run := runOf(r)
	ctx := r.Context()
	var in struct {
		To, Body, Question, Title, Decision, Rationale, Alternatives, Topic string
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err == nil {
		err = json.Unmarshal(raw, &in)
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad input"})
		return
	}
	reply := func(text string) { writeJSON(w, http.StatusOK, map[string]string{"result": text}) }
	spend := func() bool {
		n, err := e.st.Q().IncrementMessagesSent(ctx, run.ID)
		if err != nil || n > messageBudget {
			reply(fmt.Sprintf("Message budget for this run is used up (%d). Finish the task with what you know.", messageBudget))
			return false
		}
		return true
	}
	name := r.PathValue("tool")
	switch {
	case name == "read_guide":
		// Reading costs no message: it tells nobody anything.
		reply(guideText(in.Topic))
		return
	case name == "list_schedules":
		if text := e.schedulesText(ctx, run.ProjectID); text != "" {
			reply(text)
		} else {
			reply("This project has no schedules.")
		}
		return
	case workerScheduleTools[name]:
		if why := e.mayChangeSchedules(ctx, run); why != "" {
			reply("Not done: " + why)
			return
		}
		if !spend() {
			return
		}
		text, failed := e.runChatTool(ctx, run.ProjectID, run.AgentSlug, name, raw)
		if !failed {
			// The customer is not watching a run: put the change where they will see it.
			e.postMessage(ctx, store.NewMessage{TicketID: run.TicketID, AuthorKind: "agent", Author: run.AgentSlug, Body: text, RunID: &run.ID})
			e.notify.Notify(ctx, run.TicketID, "message", "Schedule changed by "+run.AgentSlug, clip(text, 160))
			e.hub.Activity(ctx, "ticket", run.ProjectID, run.TicketID)
		}
		reply(text)
		return
	}
	if run.TicketID == "" {
		reply("Not available in a scheduled run: it has no ticket thread and nobody is watching it. Decide for yourself, and put what you decided and why in your handoff.")
		return
	}
	switch name {
	case "post_to_thread":
		if !spend() {
			return
		}
		e.postMessage(ctx, store.NewMessage{TicketID: run.TicketID, AuthorKind: "agent", Author: run.AgentSlug, Body: in.Body, RunID: &run.ID})
		reply("Posted to the ticket thread.")
	case "send_message":
		if !spend() {
			return
		}
		to := strings.TrimPrefix(strings.TrimSpace(in.To), "@")
		if to != "user" {
			if _, err := e.st.Q().ProjectAgent(ctx, run.ProjectID, to); err != nil {
				reply("No agent named " + to + ". Use an agent slug from the team list, or \"user\" for the customer.")
				return
			}
		}
		e.postMessage(ctx, store.NewMessage{TicketID: run.TicketID, AuthorKind: "agent", Author: run.AgentSlug, Recipient: to, Body: in.Body, RunID: &run.ID})
		if to == "user" {
			e.notify.Notify(ctx, run.TicketID, "message", "Message from "+run.AgentSlug, clip(in.Body, 160))
		}
		reply("Delivered to " + to + ". A running agent sees it during its work; otherwise it waits in the inbox.")
	case "ask_agent":
		if !spend() {
			return
		}
		to := strings.TrimPrefix(strings.TrimSpace(in.To), "@")
		answer, err := e.answerAs(ctx, run.TicketID, to, run.AgentSlug, in.Question, true)
		if err != nil {
			reply("Could not get an answer: " + err.Error())
			return
		}
		reply(answer)
	case "record_decision":
		if err := e.st.Q().AddDecision(ctx, run.TicketID, run.TaskID, run.ID, run.AgentSlug, in.Title, in.Decision, in.Rationale, in.Alternatives); err != nil {
			reply("Could not record the decision.")
			return
		}
		e.hub.Activity(ctx, "ticket", run.ProjectID, run.TicketID)
		reply("Decision recorded.")
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown tool"})
	}
}

// workerScheduleTools are the schedule actions an agent may take while doing a
// task, with the same inputs and rules as the chat tools of the same names.
// Resuming and deleting stay with the customer.
var workerScheduleTools = map[string]bool{
	"create_schedule": true, "update_schedule": true, "pause_schedule": true, "start_schedule_now": true,
}

// mayChangeSchedules says why a run may not change schedules, or "" when it
// may. In chat the customer agrees before an agent acts. In a ticket their
// agreement is the story and plan they approved, so only a run doing a task
// of such a plan may act: never intake or planning, which run before any
// approval, and never a ticket a schedule opened, whose plan may be reused
// without review and which would let schedules create schedules.
func (e *Engine) mayChangeSchedules(ctx context.Context, run store.Run) string {
	if run.TicketID == "" {
		return "this is itself a run of a schedule, and a scheduled run cannot create or change schedules. Say what you suggest in your handoff instead."
	}
	if run.Purpose != "implement" {
		return "schedules are changed only by the agent doing a task, after the customer has approved the plan. Put it in the story or the plan instead."
	}
	t, err := e.st.Q().Ticket(ctx, run.TicketID)
	if err != nil {
		return "the ticket could not be read."
	}
	if t.ScheduleID != nil {
		return "this ticket is itself one run of a schedule, and a scheduled run cannot create or change schedules. Tell the customer what you suggest with send_message instead."
	}
	return ""
}

// schedulesText lists a project's schedules, one per line, for a prompt and
// for list_schedules. The instruction is given in full, never clipped:
// update_schedule replaces the whole instruction, so an agent changing it must
// start from the exact text.
func (e *Engine) schedulesText(ctx context.Context, projectID string) string {
	scheds, _ := e.st.Q().ProjectSchedules(ctx, projectID)
	var b strings.Builder
	for _, s := range scheds {
		state := s.State
		if s.PauseReason != nil {
			state += ": " + clip(*s.PauseReason, 160)
		}
		sites := ""
		if s.Kind == "work" {
			sites = " " + sitesSentence(s)
		}
		fmt.Fprintf(&b, "- \"%s\" (%s): %s, %s [%s]. %s%s Instruction: %s\n", s.Name, s.Kind, strings.ToLower(schedule.Sentence(specOf(s))), s.Timezone, state, upcomingText(s), sites, s.Instruction)
	}
	return b.String()
}

// postMessage stores a message and shows it to connected clients.
func (e *Engine) postMessage(ctx context.Context, n store.NewMessage) store.Message {
	m, err := e.st.Q().AddMessage(ctx, n)
	if err != nil {
		return m
	}
	v := view.Message(m)
	e.hub.Publish(ctx, hub.Project(m.ProjectID), api.StreamEvent{Kind: api.StreamEventKindMessage, Message: &v, ProjectId: &v.ProjectId, TicketId: v.TicketId})
	return m
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
