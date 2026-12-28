package view

import (
	"testing"

	"melechetai/api"
	"melechetai/internal/store"
)

const (
	ticketA = "00000000-0000-0000-0000-00000000000a"
	ticketB = "00000000-0000-0000-0000-00000000000b"
)

func ptr[T any](v T) *T { return &v }

func TestPhaseFollowsQueue(t *testing.T) {
	cases := []struct {
		status string
		paused bool
		want   api.TicketPhase
	}{
		{"in_progress", false, api.TicketPhaseWorking},
		{"in_progress", true, api.TicketPhasePaused},
		{"plan_review", false, api.TicketPhaseReview},
		{"acceptance", true, api.TicketPhaseReview}, // a leftover pause does not hide the gate
		{"failed", true, api.TicketPhaseFailed},
		{"done", true, api.TicketPhaseDone},
		{"cancelled", false, api.TicketPhaseCancelled},
	}
	for _, c := range cases {
		tk := store.Ticket{Status: c.status}
		if c.paused {
			tk.PausedReason = ptr("budget reached")
		}
		if got := Phase(tk); got != c.want {
			t.Errorf("Phase(%s, paused=%v) = %s, want %s", c.status, c.paused, got, c.want)
		}
	}
}

func TestReviewStepsWaitForTheCustomer(t *testing.T) {
	for _, status := range []string{"story_review", "plan_review", "agent_review", "acceptance"} {
		tk := store.Ticket{Status: status}
		if got := Phase(tk); got != api.TicketPhaseReview {
			t.Errorf("Phase(%s) = %s, want review", status, got)
		}
		if Queue(tk) != api.TicketQueueNeedsYou || !Actions(tk).Review {
			t.Errorf("%s: Queue %s / Actions.Review %v disagree with the review phase", status, Queue(tk), Actions(tk).Review)
		}
	}
}

// A project's counts sort each ticket as Queue does, and the projects that
// need the customer come first without otherwise changing the order.
func TestProjectsCountByQueue(t *testing.T) {
	id := func(n int) string { return "00000000-0000-0000-0000-00000000000" + string(rune('0'+n)) }
	ps := []store.Project{{ID: id(1)}, {ID: id(2)}, {ID: id(3)}, {ID: id(4)}}
	got := Projects(ps, map[string][]store.TicketState{
		id(1): {{Status: "in_progress", Count: 2}, {Status: "done", Count: 5}, {Status: "cancelled", Paused: true, Count: 1}},
		id(2): {{Status: "in_progress", Paused: true, Count: 2}, {Status: "acceptance", Count: 1}, {Status: "failed", Count: 1}, {Status: "planning", Count: 3}},
		id(4): {{Status: "story_review", Count: 1}},
	})
	want := []struct {
		id                string
		needsYou, working int
	}{{id(2), 4, 3}, {id(4), 1, 0}, {id(1), 0, 2}, {id(3), 0, 0}}
	if len(got) != len(want) {
		t.Fatalf("%d projects, want %d", len(got), len(want))
	}
	for i, w := range want {
		if g := got[i]; g.Id.String() != w.id || g.TicketsNeedingYou != w.needsYou || g.TicketsWorking != w.working {
			t.Errorf("place %d: project %s with %d and %d, want %s with %d and %d", i, g.Id, g.TicketsNeedingYou, g.TicketsWorking, w.id, w.needsYou, w.working)
		}
	}
}

func TestStepsMarkWhereAFailedTicketStopped(t *testing.T) {
	steps := Steps(store.Ticket{Status: "failed", FailedFrom: ptr("in_progress")})
	want := []api.TicketStepState{"past", "past", "past", "past", "past", "failed", "todo", "todo"}
	for i, s := range steps {
		if s.State != want[i] {
			t.Errorf("step %s: state %s, want %s", s.Status, s.State, want[i])
		}
	}
	for _, s := range Steps(store.Ticket{Status: "cancelled"}) {
		if s.State != api.TicketStepState("todo") {
			t.Errorf("cancelled ticket: step %s is %s, want todo", s.Status, s.State)
		}
	}
	for _, s := range Steps(store.Ticket{Status: "done"}) {
		if s.State != api.TicketStepState("past") {
			t.Errorf("done ticket: step %s is %s, want past", s.Status, s.State)
		}
	}
}

func TestBlockedByFollowsThePromotionRule(t *testing.T) {
	pt := func(ticket string, number int, ticketStatus, key, status string) store.ProjectTask {
		return store.ProjectTask{Task: store.Task{TicketID: ticket, Key: key, Title: key + " title", Status: status},
			TicketNumber: number, TicketStatus: ticketStatus}
	}
	project := []store.ProjectTask{
		pt(ticketA, 1, "in_progress", "T1", "done"),
		pt(ticketA, 1, "in_progress", "T2", "implementing"),
		pt(ticketA, 1, "in_progress", "T3", "pending"),
		pt(ticketB, 2, "in_progress", "T1", "reviewing"),
		pt(ticketB, 2, "in_progress", "T2", "done"),
	}
	k := store.Task{TicketID: ticketA, Key: "T3", Status: "pending",
		DependsOn: []string{"T1", "T2", "T9"}, WaitsFor: []string{"#2/T1", "#2/T2", "#7/T1"}}
	got := BlockedBy(k, project)
	var refs []string
	for _, b := range got {
		refs = append(refs, b.Ref+":"+b.Status)
	}
	want := []string{"#1/T2:implementing", "#1/T9:missing", "#2/T1:reviewing"}
	if len(refs) != len(want) {
		t.Fatalf("BlockedBy = %v, want %v", refs, want)
	}
	for i := range want {
		if refs[i] != want[i] {
			t.Errorf("BlockedBy[%d] = %s, want %s", i, refs[i], want[i])
		}
	}

	k.Status = "implementing"
	if got := BlockedBy(k, project); len(got) != 0 {
		t.Errorf("a started task is not blocked, got %v", got)
	}

	project[3].TicketStatus = "cancelled"
	k.Status = "pending"
	for _, b := range BlockedBy(k, project) {
		if b.Ref == "#2/T1" {
			t.Errorf("a task of a cancelled ticket must not block")
		}
	}
}

func TestFailureNamesTheFailedTaskAndItsLastRun(t *testing.T) {
	const task1, run1, run2 = "00000000-0000-0000-0000-000000000011", "00000000-0000-0000-0000-000000000021", "00000000-0000-0000-0000-000000000022"
	tk := store.Ticket{Status: "failed", FailedFrom: ptr("in_progress"), Error: ptr("Task T1 failed: tests fail")}
	tasks := []store.Task{{ID: task1, Key: "T1", Title: "Render", Status: "failed", Feedback: ptr("tests fail")}, {ID: "x", Key: "T2", Status: "done"}}
	runs := []store.Run{{ID: run1, TaskID: ptr(task1)}, {ID: run2, TaskID: ptr(task1)}, {ID: "00000000-0000-0000-0000-000000000023"}}
	f := Failure(tk, tasks, runs)
	if f == nil || len(f.Tasks) != 1 {
		t.Fatalf("Failure = %+v, want one failed task", f)
	}
	if f.Tasks[0].Key != "T1" || f.Tasks[0].Message != "tests fail" || f.Tasks[0].RunId == nil || f.Tasks[0].RunId.String() != run2 {
		t.Errorf("failed task = %+v", f.Tasks[0])
	}
	if Failure(store.Ticket{Status: "in_progress"}, tasks, runs) != nil {
		t.Errorf("a ticket that has not failed has no failure")
	}
}

func TestFilesThatAreNotTextCarryAMediaType(t *testing.T) {
	for name, want := range map[string]string{"docs/cv.pdf": "application/pdf", "docs/CV.PDF": "application/pdf", "logo.PNG": "image/png", "a/photo.jpeg": "image/jpeg", "Rubik.ttf": "font/ttf", "x.woff2": "font/woff2", "logo.svg": "", "png": "", "index.html": "", "pdf": "", "notes.pdf.txt": ""} {
		if got := MediaType("file", name); got != want {
			t.Errorf("MediaType(file, %s) = %q, want %q", name, got, want)
		}
	}
	if got := MediaType("review", "T1 review of report.pdf"); got != "" {
		t.Errorf("a working document got media type %q", got)
	}
}

func TestNotesInPlaceOfAFileAreReadBack(t *testing.T) {
	for _, c := range []struct {
		kind, content string
		reason        api.ArtifactNotShown
		size          int64
	}{
		{"file", BinaryNote(1234), api.Binary, 1234},
		{"file", TooLargeNote(3 << 20), api.TooLarge, 3 << 20},
		{"file", TooLargeNote(MaxFileBytes + 2048), api.TooLargeToSend, MaxFileBytes + 2048},
		{"file", "(Binary file, or so it says)", "", 0},
		{"file", BinaryNote(5) + "\nand more text", "", 0},
		{"story", BinaryNote(5), "", 0},
	} {
		if reason, size := NotShown(c.kind, c.content); reason != c.reason || size != c.size {
			t.Errorf("NotShown(%s, %q) = %q, %d, want %q, %d", c.kind, c.content, reason, size, c.reason, c.size)
		}
	}
}

func TestAcceptanceChecksShowOnlyForTheWorkTheyWereMadeOn(t *testing.T) {
	story := &store.Story{Title: "S", AcceptanceTests: []string{"a exists", "b looks right"}}
	checks := []store.AcceptanceCheck{{Test: "a exists", Result: "pass", Evidence: "ls a"}, {Test: "b looks right", Result: "cannot_check", Evidence: "needs eyes"}}
	detail := func(status string, s *store.Story, c []store.AcceptanceCheck) api.TicketDetail {
		return TicketDetail(store.Ticket{ID: ticketA, ProjectID: ticketB, Status: status, Story: s, AcceptanceChecks: c}, nil, nil, "", nil, nil, nil)
	}
	got := detail("acceptance", story, checks).AcceptanceChecks
	if got == nil || len(*got) != 2 || (*got)[0].Result != api.Pass || (*got)[1].Result != api.CannotCheck || (*got)[1].Test != "b looks right" {
		t.Fatalf("at acceptance: got %+v", got)
	}
	if detail("in_progress", story, checks).AcceptanceChecks != nil {
		t.Error("checks of earlier work are shown while new work is in progress")
	}
	if detail("acceptance", story, checks[:1]).AcceptanceChecks != nil {
		t.Error("checks that do not cover every test are shown")
	}
	if detail("acceptance", story, nil).AcceptanceChecks != nil {
		t.Error("no check: the field should be absent")
	}
}

// Done and cancelled tickets have lists of their own, and stay in them even
// with a pause left over from before they ended.
func TestDoneAndCancelledTicketsHaveTheirOwnQueues(t *testing.T) {
	for _, tc := range []struct {
		status string
		want   api.TicketQueue
	}{
		{"done", api.TicketQueueFinished},
		{"cancelled", api.TicketQueueCancelled},
	} {
		for _, paused := range []*string{nil, ptr("budget")} {
			tk := store.Ticket{Status: tc.status, PausedReason: paused}
			if got := Queue(tk); got != tc.want {
				t.Errorf("%s (paused %v): Queue = %s, want %s", tc.status, paused != nil, got, tc.want)
			}
		}
	}
}
