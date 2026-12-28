package store

import "testing"

func strp(s string) *string { return &s }

func TestBriefStates(t *testing.T) {
	b := Brief{Status: "approved", MaxOpen: 2, Proposals: []Proposal{
		{Key: "P1", Status: "opened", TicketStatus: strp("in_progress")},
		{Key: "P2", Status: "proposed", After: []string{"P1"}},
		{Key: "P3", Status: "proposed"},
		{Key: "P4", Status: "dropped"},
		{Key: "P5", Status: "proposed", After: []string{"P4", "P6"}},
		{Key: "P6", Status: "opened", TicketStatus: strp("cancelled")},
		{Key: "P7", Status: "opened", TicketStatus: strp("done")},
		{Key: "P8", Status: "proposed", After: []string{"P7", "P2"}},
	}}
	got := b.States()
	want := map[string]string{"P1": "open", "P2": "waiting", "P3": "next", "P4": "dropped", "P5": "next",
		"P6": "cancelled", "P7": "done", "P8": "waiting"}
	for k, w := range want {
		if got[k].State != w {
			t.Errorf("%s: state %q, want %q", k, got[k].State, w)
		}
	}
	if w := got["P8"].WaitsFor; len(w) != 1 || w[0] != "P2" {
		t.Errorf("P8 waits for %v, want [P2]", w)
	}
	b.Status = "review"
	if s := b.States()["P3"].State; s != "proposed" {
		t.Errorf("in review P3 is %q, want proposed", s)
	}
}
