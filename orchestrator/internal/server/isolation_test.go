package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"melechetai/api"
	"melechetai/internal/engine"
	"melechetai/internal/hub"
	"melechetai/internal/llm"
	"melechetai/internal/notify"
	"melechetai/internal/secure"
	"melechetai/internal/store"
)

// These tests need PostgreSQL and Redis: run scripts/test-db.sh, which starts
// throwaway ones. Without them the tests are skipped.

type world struct {
	t    *testing.T
	st   *store.Store
	pii  *store.PII
	srv  http.Handler
	auth *Auth
	mail *mailbox
}

func newWorld(t *testing.T) *world {
	t.Helper()
	dbURL, piiURL, redisURL := os.Getenv("TEST_DATABASE_URL"), os.Getenv("TEST_PII_DATABASE_URL"), os.Getenv("TEST_REDIS_URL")
	if dbURL == "" || piiURL == "" || redisURL == "" {
		t.Skip("needs TEST_DATABASE_URL, TEST_PII_DATABASE_URL and TEST_REDIS_URL; run scripts/test-db.sh")
	}
	ctx := context.Background()
	keyFile := filepath.Join(t.TempDir(), "master.key")
	if err := os.WriteFile(keyFile, []byte(base64.StdEncoding.EncodeToString(make([]byte, 32))), 0o600); err != nil {
		t.Fatal(err)
	}
	keys, err := secure.LoadKeys(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dbURL, keys)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	pii, err := store.OpenPII(ctx, piiURL, keys)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pii.Close)
	h, err := hub.New(ctx, redisURL, func(ctx context.Context, userID, projectID string) bool {
		_, err := st.Q().ProjectRole(ctx, userID, projectID)
		return err == nil
	})
	if err != nil {
		t.Fatal(err)
	}
	push, err := notify.NewWebPush(ctx, st, "https://app.test")
	if err != nil {
		t.Fatal(err)
	}
	eng := engine.New(engine.Config{DataDir: t.TempDir(), Providers: []llm.Provider{llm.NewAnthropic("http://127.0.0.1:1"), llm.NewOpenAI("http://127.0.0.1:1")}}, st, pii, h, notify.New(st, h, push))
	mailbox := &mailbox{}
	auth, err := NewAuth(AuthConfig{PublicURL: "https://app.test", Mail: mailbox}, st, pii)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(st, pii, eng, h, push, auth, "https://app.test")
	if err != nil {
		t.Fatal(err)
	}
	return &world{t: t, st: st, pii: pii, srv: srv.Handler(), auth: auth, mail: mailbox}
}

// person is an account with a session.
type person struct{ id, session, email string }

var personSeq int

func (w *world) person(name string) person {
	w.t.Helper()
	ctx, q := context.Background(), w.st.Q()
	personSeq++
	email := fmt.Sprintf("%s-%d-%d@example.test", name, time.Now().UnixNano(), personSeq)
	// The first account in a fresh database is the admin, as on a new server.
	id, err := CreateAccount(ctx, w.st, w.pii, store.Profile{Email: email, Name: name, EmailConfirmed: true}, true)
	if err != nil {
		w.t.Fatal(err)
	}
	p := person{id: id, session: secure.NewToken(), email: email}
	if err := q.CreateSession(ctx, secure.HashToken(p.session), id, time.Hour); err != nil {
		w.t.Fatal(err)
	}
	return p
}

func (w *world) call(as person, method, path, body string) (int, string) {
	w.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, "/api/v1"+path, rd)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: as.session})
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	w.srv.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// estate is one of everything a person can own, each marked with a word that
// must never appear in what somebody else is sent.
type estate struct {
	owner  person
	marker string
	ids    map[string]string // path parameter name -> id
}

func (w *world) estate(owner person, marker string) estate {
	w.t.Helper()
	ctx, q := context.Background(), w.st.Q()
	must := func(err error) {
		w.t.Helper()
		if err != nil {
			w.t.Fatal(err)
		}
	}
	p, err := q.CreateProject(ctx, owner.id, marker+" project", marker, marker+" description", "", 20)
	must(err)
	tk, err := q.CreateTicket(ctx, p.ID, marker+" request")
	must(err)
	briefID, err := q.CreateBrief(ctx, p.ID, marker+" brief", marker+" body", nil)
	must(err)
	proposalID, err := q.AddProposal(ctx, store.Proposal{BriefID: briefID, Key: "a", Title: marker + " proposal", Request: marker})
	must(err)
	sc, err := q.CreateSchedule(ctx, store.Schedule{ProjectID: p.ID, Name: marker + " schedule", Kind: "reminder", Instruction: marker,
		Times: []string{"09:00"}, Timezone: "UTC", MaxRunUSD: 3, CreatedBy: "user"})
	must(err)
	scheduleRunID, _, err := q.AddScheduleRun(ctx, sc.ID, time.Now().Truncate(time.Minute), "manual", "sent", marker)
	must(err)
	runID, err := q.CreateRun(ctx, store.NewRun{ProjectID: p.ID, TicketID: tk.ID, AgentSlug: "builder", Purpose: "implement",
		Provider: "fake", Model: "m", Workdir: "/nowhere", TokenHash: secure.HashToken(secure.NewToken())})
	must(err)
	_, err = q.AddRunEvent(ctx, runID, 1, time.Now(), "text", []byte(`{"text":"`+marker+` transcript"}`))
	must(err)
	// An agent of the owner's own, which nobody else may see or use.
	agentSlug := fmt.Sprintf("%s-agent-%d", marker, time.Now().UnixNano())
	must(q.CreateAgent(ctx, store.Agent{Slug: agentSlug, Name: marker + " agent", Purpose: marker + " purpose", Role: "implementer",
		Provider: "fake", Model: "m", Instructions: marker + " instructions", CreatedBy: "agent_creator", OwnerUserID: &owner.id}))
	must(q.SetFileArtifact(ctx, tk.ID, nil, marker+".md", marker+" file"))
	arts, err := q.Artifacts(ctx, tk.ID)
	must(err)
	mem, err := q.AddMemory(ctx, p.ID, marker+" memory", "user")
	must(err)
	_, err = q.AddMessage(ctx, store.NewMessage{TicketID: tk.ID, AuthorKind: "user", Author: "user", Body: marker + " message"})
	must(err)
	n, err := q.AddNotification(ctx, owner.id, &tk.ID, "done", marker+" notification", marker, nil)
	must(err)
	// Something the owner shares through a link: still nobody else's to list, open or stop.
	text := marker + " shared text"
	share, err := q.AddShare(ctx, store.NewShare{ProjectID: p.ID, CreatedBy: owner.id, Kind: "story", Name: marker + " story",
		Content: &text, Mode: "link", TokenHash: secure.HashToken(secure.NewToken())})
	must(err)
	// An invitation to the project, for an address that is nobody's here.
	_, err = q.AddInvite(ctx, p.ID, marker+"-guest@example.test", owner.id)
	must(err)
	invites, err := q.Invites(ctx, p.ID)
	must(err)
	return estate{owner: owner, marker: marker, ids: map[string]string{
		"projectId": p.ID, "ticketId": tk.ID, "briefId": briefID, "proposalId": proposalID, "scheduleId": sc.ID,
		"scheduleRunId": scheduleRunID, "artifactId": arts[0].ID, "runId": runID, "memoryId": mem.ID,
		"userId": owner.id, "notificationId": n.ID, "slug": agentSlug, "shareId": share.ID, "inviteId": invites[0].ID,
	}}
}

func (e estate) path(op api.Operation) string {
	path := op.Path
	for _, p := range op.Params {
		id := e.ids[p]
		if p == "provider" {
			id = "anthropic" // everyone's; it belongs to nobody, so finding it is no leak
		}
		path = strings.Replace(path, "{"+p+"}", id, 1)
	}
	return path
}

func (e estate) leaksIn(body string) string {
	if strings.Contains(body, e.marker) {
		return "the marker " + e.marker
	}
	for name, id := range e.ids {
		if strings.Contains(body, id) {
			return name + " " + id
		}
	}
	return ""
}

// Every path parameter is either checked against the caller's projects or
// listed with the reason it need not be.
func TestEveryPathParameterIsAccountedFor(t *testing.T) {
	ops := api.Operations()
	if len(ops) < 50 {
		t.Fatalf("read only %d operations from the contract; the parser is broken", len(ops))
	}
	for _, op := range ops {
		for _, p := range op.Params {
			if pathKinds[p] == "" && uncheckedParams[p] == "" {
				t.Errorf("%s %s: path parameter %q is in neither pathKinds nor uncheckedParams (access.go)", op.Method, op.Path, p)
			}
		}
	}
}

// A person who is not a member of a project gets nothing of it from any
// operation of the API: not by ID, and not in any list.
func TestNothingCrossesBetweenPeople(t *testing.T) {
	w := newWorld(t)
	alice, bob := w.person("alice"), w.person("bob")
	hers := w.estate(alice, "alicesecret")
	his := w.estate(bob, "bobsecret")

	for _, op := range api.Operations() {
		if op.Path == "/stream" {
			continue // never ends; the hub's own test covers who receives what
		}
		if op.Public {
			continue // signing in, before there is a session: signin_test.go
		}
		checked := false
		for _, p := range op.Params {
			checked = checked || pathKinds[p] != ""
		}
		name := op.Method + " " + op.Path
		path := hers.path(op)

		status, body := w.call(bob, op.Method, path, "{}")
		if leak := hers.leaksIn(body); leak != "" {
			t.Errorf("%s as a stranger: the response contains %s", name, leak)
		}
		switch {
		case checked:
			if status != http.StatusNotFound {
				t.Errorf("%s as a stranger: status %d, want 404", name, status)
			}
		case op.Path == "/notifications/{notificationId}/read":
			if status != http.StatusNotFound {
				t.Errorf("%s on someone else's notification: status %d, want 404", name, status)
			}
		case strings.HasPrefix(op.Path, "/admin/"):
			if status != http.StatusForbidden {
				t.Errorf("%s as someone who is not the admin: status %d, want 403", name, status)
			}
		case strings.HasPrefix(op.Path, "/invitations/{inviteId}"):
			if status != http.StatusNotFound {
				t.Errorf("%s on an invitation for someone else: status %d, want 404", name, status)
			}
		case strings.HasPrefix(op.Path, "/shares/{shareId}"):
			if status != http.StatusNotFound {
				t.Errorf("%s on someone else's share: status %d, want 404", name, status)
			}
		case strings.HasPrefix(op.Path, "/agents/{slug}"):
			if status != http.StatusNotFound {
				t.Errorf("%s on someone else's agent: status %d, want 404", name, status)
			}
		case status >= 500:
			t.Errorf("%s: status %d: %s", name, status, body)
		}

		// The same request by the owner must reach the handler; otherwise a
		// 404 above proves nothing. Only reads are tried, so the estate stays
		// as it is for the rest of the walk.
		if (checked || op.Path == "/agents/{slug}" || op.Path == "/shares/{shareId}/file") && op.Method == http.MethodGet && op.Path != "/artifacts/{artifactId}/file" && op.Path != "/projects/{projectId}/code/archive" {
			if status, body := w.call(alice, op.Method, path, ""); status != http.StatusOK {
				t.Errorf("%s as the owner: status %d, want 200: %s", name, status, body)
			} else if leak := his.leaksIn(body); leak != "" {
				t.Errorf("%s as the owner: the response contains %s", name, leak)
			}
		}
	}

	// The owner does see their own things in the lists, so the lists above
	// were empty for the stranger because of who asked.
	for _, path := range []string{"/projects", "/schedules", "/notifications", "/usage"} {
		if _, body := w.call(alice, http.MethodGet, path, ""); !strings.Contains(body, hers.ids["projectId"]) && !strings.Contains(body, hers.marker) {
			t.Errorf("GET %s as the owner shows nothing of theirs: %s", path, body)
		}
	}
}

// A person joins a project by accepting an invitation. A member sees the
// project; only the owner changes its settings and its people.
func TestInvitationsAndMembers(t *testing.T) {
	w := newWorld(t)
	alice, bob, carol := w.person("alice"), w.person("bob"), w.person("carol")
	hers := w.estate(alice, "teamsecret")
	project := "/projects/" + hers.ids["projectId"]
	want := func(what string, got, wanted int, body string) {
		t.Helper()
		if got != wanted {
			t.Errorf("%s: status %d, want %d: %s", what, got, wanted, body)
		}
	}
	firstID := func(body string) string {
		i := strings.Index(body, `"id":"`)
		if i < 0 {
			t.Fatalf("no id in %s", body)
		}
		return body[i+6 : i+42]
	}

	s, b := w.call(bob, "POST", project+"/invites", `{"email":"`+carol.email+`"}`)
	want("a stranger invites", s, 404, b)
	// Inviting says nothing about whether an account exists: both get the same answer.
	s, b = w.call(alice, "POST", project+"/invites", `{"email":"  `+strings.ToUpper(bob.email)+` "}`)
	want("the owner invites bob", s, 201, b)
	s2, b2 := w.call(alice, "POST", project+"/invites", `{"email":"nobody-at-all@example.test"}`)
	want("the owner invites an address nobody uses", s2, 201, b2)
	if !strings.Contains(b2, "nobody-at-all@example.test") || !strings.Contains(b2, strings.ToLower(bob.email)) {
		t.Errorf("the owner's list of invitations lacks what they typed: %s", b2)
	}
	if strings.Contains(b2, bob.id) {
		t.Errorf("the invitation list tells the owner whose account an address is: %s", b2)
	}

	// Until he accepts, bob is not in the project.
	s, b = w.call(bob, "GET", project, "")
	want("an invited person opens the project before accepting", s, 404, b)
	s, b = w.call(bob, "GET", "/invitations", "")
	if s != 200 || !strings.Contains(b, "teamsecret project") {
		t.Fatalf("bob does not see his invitation: %d %s", s, b)
	}
	invite := firstID(b)
	s, b = w.call(carol, "GET", "/invitations", "")
	if strings.Contains(b, invite) {
		t.Errorf("carol sees bob's invitation: %s", b)
	}
	s, b = w.call(carol, "POST", "/invitations/"+invite+"/accept", "")
	want("carol accepts bob's invitation", s, 404, b)
	s, b = w.call(carol, "POST", "/invitations/"+invite+"/decline", "")
	want("carol declines bob's invitation", s, 404, b)

	s, b = w.call(bob, "POST", "/invitations/"+invite+"/accept", "")
	want("bob accepts", s, 200, b)
	if !strings.Contains(b, `"role":"member"`) {
		t.Errorf("accepting does not make bob a member: %s", b)
	}
	s, b = w.call(bob, "POST", "/invitations/"+invite+"/accept", "")
	want("bob accepts a second time", s, 404, b)

	s, b = w.call(bob, "GET", "/tickets/"+hers.ids["ticketId"], "")
	want("a member opens a ticket", s, 200, b)
	s, b = w.call(bob, "PATCH", project, `{"budget_usd":999}`)
	want("a member changes the budget", s, 403, b)
	s, b = w.call(bob, "POST", project+"/invites", `{"email":"`+carol.email+`"}`)
	want("a member invites", s, 403, b)
	s, b = w.call(bob, "GET", project+"/invites", "")
	want("a member lists the invitations", s, 403, b)
	s, b = w.call(bob, "DELETE", project+"/members/"+alice.id, "")
	want("a member removes the owner", s, 403, b)
	s, b = w.call(alice, "DELETE", project+"/members/"+alice.id, "")
	want("the owner leaves", s, 403, b)

	// Declining, and withdrawing.
	s, b = w.call(alice, "POST", project+"/invites", `{"email":"`+carol.email+`"}`)
	want("the owner invites carol", s, 201, b)
	_, b = w.call(carol, "GET", "/invitations", "")
	carolInvite := firstID(b)
	s, b = w.call(carol, "POST", "/invitations/"+carolInvite+"/decline", "")
	want("carol declines", s, 204, b)
	s, b = w.call(carol, "GET", project, "")
	want("carol, who declined, opens the project", s, 404, b)
	// The owner cannot tell that she declined: for them it is still unanswered.
	_, b = w.call(alice, "GET", project+"/invites", "")
	if !strings.Contains(b, carol.email) {
		t.Errorf("declining changed what the owner sees, which tells them an account exists: %s", b)
	}
	_, b2 = w.call(carol, "GET", "/invitations", "")
	if strings.Contains(b2, carolInvite) {
		t.Errorf("a declined invitation is still offered to her: %s", b2)
	}
	s, b2 = w.call(carol, "POST", "/invitations/"+carolInvite+"/accept", "")
	want("carol accepts an invitation she declined", s, 404, b2)
	// Inviting an address again tells its owner nothing new.
	time.Sleep(200 * time.Millisecond)
	before, _ := w.st.Q().Notifications(context.Background(), carol.id)
	for n := 0; n < 3; n++ {
		w.call(alice, "POST", project+"/invites", `{"email":"`+carol.email+`"}`)
	}
	time.Sleep(200 * time.Millisecond)
	after, _ := w.st.Q().Notifications(context.Background(), carol.id)
	if len(before) != 1 || len(after) != 1 {
		t.Errorf("carol was told %d times about one invitation, then %d after it was repeated; want 1 and 1", len(before), len(after))
	}
	pending := firstID(b) // the one for the address nobody uses
	s, b = w.call(alice, "DELETE", project+"/invites/"+pending, "")
	want("the owner withdraws an invitation", s, 204, b)

	s, b = w.call(bob, "DELETE", project+"/members/"+bob.id, "")
	want("a member leaves", s, 204, b)
	s, b = w.call(bob, "GET", project, "")
	want("a former member opens the project", s, 404, b)
}

// The admin sees who is here and can close an account; nobody else can.
func TestAdminSuspendsAndAccountsAreDeleted(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	admin := w.person("admin")
	// A database other tests filled may have no admin yet.
	if _, err := w.st.Q().AdminUserID(ctx); err != nil {
		if err := w.st.Q().SetAdmin(ctx, admin.id, true); err != nil {
			t.Fatal(err)
		}
	}
	// Whoever signed in first in this database is the admin; find a session for them.
	adminID, _ := w.st.Q().AdminUserID(ctx)
	if adminID != admin.id {
		admin = person{id: adminID, session: secure.NewToken()}
		if err := w.st.Q().CreateSession(ctx, secure.HashToken(admin.session), adminID, time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	mallory := w.person("mallory")
	hers := w.estate(mallory, "mallorysecret")
	want := func(what string, got, wanted int, body string) {
		t.Helper()
		if got != wanted {
			t.Errorf("%s: status %d, want %d: %s", what, got, wanted, body)
		}
	}

	s, b := w.call(mallory, "POST", "/admin/accounts/"+admin.id+"/suspend", "")
	want("someone who is not the admin suspends an account", s, 403, b)
	s, b = w.call(admin, "GET", "/admin/accounts", "")
	if s != 200 || !strings.Contains(b, mallory.id) || !strings.Contains(b, mallory.email) {
		t.Fatalf("the admin's list of accounts lacks mallory: %d %s", s, b)
	}
	if strings.Contains(b, "mallorysecret project") {
		t.Errorf("the admin's list shows content of a project: %s", b)
	}
	s, b = w.call(admin, "POST", "/admin/accounts/"+admin.id+"/suspend", "")
	want("the admin suspends the admin", s, 400, b)

	// A link mallory shares, to see it stop.
	text := "shared by mallory"
	token := secure.NewToken()
	if _, err := w.st.Q().AddShare(ctx, store.NewShare{ProjectID: hers.ids["projectId"], CreatedBy: mallory.id, Kind: "story", Name: "s",
		Content: &text, Mode: "link", TokenHash: secure.HashToken(token)}); err != nil {
		t.Fatal(err)
	}
	if s, _ := w.link("/s/"+token, "203.0.113.5"); s != 200 {
		t.Fatalf("mallory's link does not work to begin with: %d", s)
	}
	s, b = w.call(admin, "GET", "/admin/shares", "")
	if s != 200 || !strings.Contains(b, `"shared_by":"mallory"`) {
		t.Errorf("the admin's list of shares lacks mallory's: %d %s", s, b)
	}

	s, b = w.call(admin, "POST", "/admin/accounts/"+mallory.id+"/suspend", "")
	want("the admin suspends mallory", s, 204, b)
	s, b = w.call(mallory, "GET", "/projects", "")
	want("a suspended account calls the API", s, 401, b) // her sessions are gone
	if s, _ := w.link("/s/"+token, "203.0.113.5"); s != 404 {
		t.Errorf("a suspended account's link still works: %d", s)
	}
	s, b = w.call(admin, "POST", "/admin/accounts/"+mallory.id+"/restore", "")
	want("the admin restores mallory", s, 204, b)
	if s, _ := w.link("/s/"+token, "203.0.113.5"); s != 200 {
		t.Errorf("a restored account's link does not work again: %d", s)
	}

	// Deleting one's own account takes everything with it.
	mallory.session = secure.NewToken()
	if err := w.st.Q().CreateSession(ctx, secure.HashToken(mallory.session), mallory.id, time.Hour); err != nil {
		t.Fatal(err)
	}
	s, b = w.call(mallory, "DELETE", "/me", `{"email":"someone-else@example.test"}`)
	want("deleting an account with the wrong address", s, 400, b)
	s, b = w.call(admin, "DELETE", "/me", `{"email":"`+admin.email+`"}`)
	if s == 204 {
		t.Fatal("the admin's account was deleted")
	}
	s, b = w.call(mallory, "DELETE", "/me", `{"email":"`+strings.ToUpper(mallory.email)+`"}`)
	want("mallory deletes her account", s, 204, b)
	if _, err := w.st.Q().User(ctx, mallory.id); err == nil {
		t.Error("the account still exists")
	}
	if _, err := w.st.Q().Project(ctx, hers.ids["projectId"]); err == nil {
		t.Error("her project still exists")
	}
	if _, err := w.st.Q().Ticket(ctx, hers.ids["ticketId"]); err == nil {
		t.Error("her ticket still exists")
	}
	if _, err := w.pii.Profile(ctx, "test", mallory.id); err == nil {
		t.Error("her profile still exists")
	}
	if s, _ := w.link("/s/"+token, "203.0.113.5"); s != 404 {
		t.Errorf("a deleted account's link still works: %d", s)
	}
	s, b = w.call(admin, "GET", "/admin/accounts", "")
	if strings.Contains(b, mallory.id) {
		t.Errorf("the deleted account is still listed: %s", b)
	}
}

func TestCallLimit(t *testing.T) {
	l := limiter{max: callsPerMinute, per: time.Minute}
	for n := 0; n < callsPerMinute; n++ {
		if !l.allow("a") {
			t.Fatalf("refused at call %d of %d", n+1, callsPerMinute)
		}
	}
	if l.allow("a") {
		t.Error("one more call than the limit was allowed")
	}
	if !l.allow("b") {
		t.Error("another person is held to the first one's limit")
	}
}

// link asks for a shared link the way a browser with no session would.
func (w *world) link(url, from string) (int, string) {
	req := httptest.NewRequest("GET", url[strings.Index(url, "/s/"):], nil)
	req.Header.Set("X-Forwarded-For", from)
	rec := httptest.NewRecorder()
	w.srv.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// An artifact leaves its project only when the owner shares it: with one
// named person, or through a link, and only until they stop sharing.
func TestSharing(t *testing.T) {
	w := newWorld(t)
	alice, bob, carol, dave := w.person("alice"), w.person("bob"), w.person("carol"), w.person("dave")
	hers := w.estate(alice, "sharesecret")
	ctx := context.Background()
	if err := w.st.Q().AddMember(ctx, hers.ids["projectId"], bob.id, alice.id); err != nil {
		t.Fatal(err)
	}
	if err := w.st.Q().AddArtifact(ctx, hers.ids["ticketId"], nil, nil, "plan", "The plan", "the plan's private text"); err != nil {
		t.Fatal(err)
	}
	arts, err := w.st.Q().Artifacts(ctx, hers.ids["ticketId"])
	if err != nil {
		t.Fatal(err)
	}
	var plan string
	for _, a := range arts {
		if a.Kind == "plan" {
			plan = a.ID
		}
	}
	shares := "/artifacts/" + plan + "/shares"
	want := func(what string, got, wanted int, body string) {
		t.Helper()
		if got != wanted {
			t.Errorf("%s: status %d, want %d: %s", what, got, wanted, body)
		}
	}
	id := func(body string) string {
		i := strings.Index(body, `"id":"`)
		if i < 0 {
			t.Fatalf("no id in %s", body)
		}
		return body[i+6 : i+42]
	}

	// Only the owner shares, and only the owner sees who it is shared with.
	s, b := w.call(bob, "POST", shares, `{"mode":"link"}`)
	want("a member makes a link", s, 403, b)
	s, b = w.call(bob, "GET", shares, "")
	want("a member lists the shares", s, 403, b)
	s, b = w.call(carol, "POST", shares, `{"mode":"link"}`)
	want("a stranger makes a link", s, 404, b)
	// Only with someone already in one of her projects; every other address reads the same.
	s, b = w.call(alice, "POST", shares, `{"mode":"user","email":"nobody@example.test"}`)
	want("sharing with an address nobody uses", s, 400, b)
	s3, b3 := w.call(alice, "POST", shares, `{"mode":"user","email":"`+dave.email+`"}`)
	want("sharing with someone who is in none of her projects", s3, 400, b3)
	if b != b3 {
		t.Errorf("the two refusals differ, which tells whether an account exists:\n%s\n%s", b, b3)
	}
	other2, err := w.st.Q().CreateProject(ctx, alice.id, "second", "second-"+alice.id[:8], "", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.st.Q().AddMember(ctx, other2.ID, carol.id, alice.id); err != nil {
		t.Fatal(err)
	}
	s, b = w.call(alice, "POST", shares, `{"mode":"user","email":"`+alice.email+`"}`)
	want("sharing with oneself", s, 400, b)

	// With a named person.
	s, b = w.call(alice, "POST", shares, `{"mode":"user","email":"`+carol.email+`"}`)
	want("the owner shares with carol", s, 201, b)
	toCarol := id(b)
	if strings.Contains(b, `"url"`) {
		t.Errorf("a share with a person has a link: %s", b)
	}
	s, b = w.call(carol, "GET", "/shared-with-me", "")
	if !strings.Contains(b, toCarol) || !strings.Contains(b, "The plan") {
		t.Errorf("carol's shared-with-me does not show it: %s", b)
	}
	if strings.Contains(b, hers.ids["projectId"]) || strings.Contains(b, hers.ids["ticketId"]) {
		t.Errorf("the share tells carol ids inside the project: %s", b)
	}
	s, b = w.call(carol, "GET", "/shares/"+toCarol+"/file", "")
	want("carol opens what was shared with her", s, 200, b)
	if b != "the plan's private text" {
		t.Errorf("carol received %q", b)
	}
	s, b = w.call(carol, "GET", "/artifacts/"+plan+"/file", "")
	want("carol opens the artifact itself", s, 404, b)
	s, b = w.call(carol, "GET", "/tickets/"+hers.ids["ticketId"], "")
	want("carol opens the ticket it came from", s, 404, b)
	s, b = w.call(dave, "GET", "/shares/"+toCarol+"/file", "")
	want("dave opens what was shared with carol", s, 404, b)
	s, b = w.call(dave, "GET", "/shared-with-me", "")
	if strings.Contains(b, toCarol) {
		t.Errorf("dave's shared-with-me shows carol's share: %s", b)
	}
	s, b = w.call(carol, "DELETE", "/shares/"+toCarol, "")
	want("carol stops a share that is not hers to stop", s, 404, b)
	if _, body := w.call(carol, "GET", "/notifications", ""); !strings.Contains(body, "Shared with you") {
		t.Errorf("carol was not told: %s", body)
	}
	// Sharing it with her again makes no second share and no second notification.
	s, b = w.call(alice, "POST", shares, `{"mode":"user","email":"`+carol.email+`"}`)
	want("the owner shares with carol again", s, 201, b)
	if id(b) != toCarol {
		t.Errorf("sharing again made another share: %s", b)
	}
	if _, body := w.call(carol, "GET", "/notifications", ""); strings.Count(body, "Shared with you") != 1 {
		t.Errorf("carol was told %d times", strings.Count(body, "Shared with you"))
	}
	// A request that is wrong in itself says nothing about whether an account exists.
	for _, email := range []string{dave.email, "nobody@example.test"} {
		s, b = w.call(alice, "POST", shares, `{"mode":"user","email":"`+email+`","expires_in_days":99999}`)
		want("a share for an impossible time, to "+email, s, 400, b)
	}
	// The same document of another ticket is another artifact.
	other, err := w.st.Q().CreateTicket(ctx, hers.ids["projectId"], "another ticket")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.st.Q().AddArtifact(ctx, other.ID, nil, nil, "plan", "The plan", "another plan"); err != nil {
		t.Fatal(err)
	}
	otherArts, _ := w.st.Q().Artifacts(ctx, other.ID)
	s, b = w.call(alice, "GET", "/artifacts/"+otherArts[0].ID+"/shares", "")
	if s != 200 || strings.Contains(b, toCarol) {
		t.Errorf("another ticket's plan shows this one's share: %d %s", s, b)
	}
	// The owner's list for the whole project has it; a member may not ask.
	s, b = w.call(alice, "GET", "/projects/"+hers.ids["projectId"]+"/shares", "")
	if s != 200 || !strings.Contains(b, toCarol) {
		t.Errorf("the project's list of shares lacks it: %d %s", s, b)
	}
	s, b = w.call(bob, "GET", "/projects/"+hers.ids["projectId"]+"/shares", "")
	want("a member lists everything the project shares", s, 403, b)

	// Through a link, without signing in.
	s, b = w.call(alice, "POST", shares, `{"mode":"link"}`)
	want("the owner makes a link", s, 201, b)
	linkID := id(b)
	i := strings.Index(b, `"url":"`)
	if i < 0 {
		t.Fatalf("the new link has no address: %s", b)
	}
	url := b[i+7:]
	url = url[:strings.Index(url, `"`)]
	s, b = w.link(url, "198.51.100.1")
	want("anyone opens the link", s, 200, b)
	if b != "the plan's private text" {
		t.Errorf("the link gave %q", b)
	}
	s, b = w.link(url+"x", "198.51.100.1")
	want("a link with a wrong token", s, 404, b)
	s, b = w.call(alice, "GET", shares, "")
	if !strings.Contains(b, linkID) || !strings.Contains(b, carol.email) || strings.Contains(b, url) {
		t.Errorf("the owner's list of shares is wrong (it must name carol and never repeat the link): %s", b)
	}

	// Stopping it.
	s, b = w.call(alice, "DELETE", "/shares/"+linkID, "")
	want("the owner stops the link", s, 204, b)
	s, b = w.link(url, "198.51.100.1")
	want("the link after it was stopped", s, 404, b)
	s, b = w.call(alice, "DELETE", "/shares/"+toCarol, "")
	want("the owner stops sharing with carol", s, 204, b)
	s, b = w.call(carol, "GET", "/shares/"+toCarol+"/file", "")
	want("carol opens it after sharing stopped", s, 404, b)

	// One address cannot try links without end.
	last := 0
	for n := 0; n < linksPerMinute+5; n++ {
		last, _ = w.link("/s/"+strings.Repeat("a", 43), "198.51.100.77")
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("after %d tries from one address: status %d, want 429", linksPerMinute+5, last)
	}
	if s, _ := w.link("/s/"+strings.Repeat("a", 43), "198.51.100.78"); s != 404 {
		t.Errorf("another address is held back too: status %d", s)
	}
}

// A notification about a project goes to its members and to nobody else.
func TestNotificationsGoToMembers(t *testing.T) {
	w := newWorld(t)
	alice, bob, carol := w.person("alice"), w.person("bob"), w.person("carol")
	hers := w.estate(alice, "notifysecret")
	ctx := context.Background()
	if err := w.st.Q().AddMember(ctx, hers.ids["projectId"], bob.id, alice.id); err != nil {
		t.Fatal(err)
	}
	h, err := hub.New(ctx, os.Getenv("TEST_REDIS_URL"), func(context.Context, string, string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	notify.New(w.st, h).Notify(ctx, hers.ids["ticketId"], "done", "notifysecret finished", "body")
	for who, wantIt := range map[person]bool{alice: true, bob: true, carol: false} {
		_, body := w.call(who, "GET", "/notifications", "")
		if got := strings.Contains(body, "notifysecret finished"); got != wantIt {
			t.Errorf("%s: sees the notification = %v, want %v", who.email, got, wantIt)
		}
	}
}

// The counts on a project agree with the queue of each of its tickets, cover
// only that project, and put the projects that need the caller first.
func TestProjectsCountTheirTickets(t *testing.T) {
	w := newWorld(t)
	alice, bob := w.person("alice"), w.person("bob")
	ctx, q := context.Background(), w.st.Q()
	project := func(owner person, name string) string {
		t.Helper()
		p, err := q.CreateProject(ctx, owner.id, name, name, "", "", 20)
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	ticket := func(projectID, status string, paused bool) {
		t.Helper()
		tk, err := q.CreateTicket(ctx, projectID, status)
		if err != nil {
			t.Fatal(err)
		}
		patch := store.TicketPatch{Status: &status}
		if paused {
			why := "budget"
			patch.SetPausedReason, patch.PausedReason = true, &why
		}
		if err := q.UpdateTicket(ctx, tk.ID, patch); err != nil {
			t.Fatal(err)
		}
	}
	get := func(as person, path string, into any) {
		t.Helper()
		status, body := w.call(as, "GET", path, "")
		if status != http.StatusOK {
			t.Fatalf("GET %s: status %d: %s", path, status, body)
		}
		if err := json.Unmarshal([]byte(body), into); err != nil {
			t.Fatal(err)
		}
	}

	busy := project(alice, "busy") // the oldest, yet listed first: it needs her
	for _, status := range []string{"intake", "story_review", "planning", "agent_review", "plan_review", "in_progress", "acceptance", "done", "failed", "cancelled"} {
		ticket(busy, status, false)
		ticket(busy, status, true)
	}
	calm := project(alice, "calm")
	ticket(calm, "in_progress", false)
	empty := project(alice, "empty")
	his := project(bob, "his")
	ticket(his, "failed", false)

	var tickets []api.Ticket
	get(alice, "/projects/"+busy+"/tickets", &tickets)
	var needsYou, working int
	for _, tk := range tickets {
		switch tk.Queue {
		case api.TicketQueueNeedsYou:
			needsYou++
		case api.TicketQueueWorking:
			working++
		}
	}
	if needsYou != 13 || working != 3 {
		t.Fatalf("the tickets themselves: %d need her and %d are worked on, want 13 and 3", needsYou, working)
	}

	type row struct {
		id                string
		needsYou, working int
	}
	want := []row{{busy, needsYou, working}, {empty, 0, 0}, {calm, 0, 1}}
	var projects []api.Project
	get(alice, "/projects", &projects)
	var got []row
	for _, p := range projects {
		got = append(got, row{p.Id.String(), p.TicketsNeedingYou, p.TicketsWorking})
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("alice's projects:\n got %v\nwant %v", got, want)
	}
	var one api.Project
	get(alice, "/projects/"+busy, &one)
	if one.TicketsNeedingYou != needsYou || one.TicketsWorking != working {
		t.Errorf("the project alone: %d and %d, want %d and %d", one.TicketsNeedingYou, one.TicketsWorking, needsYou, working)
	}
	projects = nil
	get(bob, "/projects", &projects)
	if len(projects) != 1 || projects[0].TicketsNeedingYou != 1 || projects[0].TicketsWorking != 0 {
		t.Errorf("bob's projects: %+v, want his one with one ticket that needs him", projects)
	}
}
