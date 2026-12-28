package engine

import (
	"reflect"
	"testing"

	"melechetai/internal/store"
)

func TestCheckBreakdownRenumbersAndDropsForwardDeps(t *testing.T) {
	var out breakdownOut
	out.Title = "T"
	add := func(key, title string, after ...string) {
		out.Tickets = append(out.Tickets, struct {
			Key     string   `json:"key"`
			Title   string   `json:"title"`
			Request string   `json:"request"`
			Source  string   `json:"source"`
			After   []string `json:"after"`
		}{key, title, "do " + title, "", after})
	}
	add("A", "one")
	add("B", "two", "A", "A", "C") // duplicate and forward reference
	add("C", "three", "B", "missing")
	bd, err := checkBreakdown(out)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, p := range bd.Proposals {
		keys = append(keys, p.Key)
	}
	if !reflect.DeepEqual(keys, []string{"P1", "P2", "P3"}) {
		t.Fatalf("keys %v", keys)
	}
	if !reflect.DeepEqual(bd.Proposals[1].After, []string{"P1"}) {
		t.Errorf("P2 after %v, want [P1]", bd.Proposals[1].After)
	}
	if !reflect.DeepEqual(bd.Proposals[2].After, []string{"P2"}) {
		t.Errorf("P3 after %v, want [P2]", bd.Proposals[2].After)
	}
}

func TestCheckBreakdownNeedsTickets(t *testing.T) {
	if _, err := checkBreakdown(breakdownOut{}); err == nil {
		t.Fatal("an empty breakdown was accepted")
	}
}

func TestEditRejectsCycles(t *testing.T) {
	b := store.Brief{Proposals: []store.Proposal{
		{Key: "P1"}, {Key: "P2", After: []string{"P1"}}, {Key: "P3", After: []string{"P2"}},
	}}
	p := b.Proposals[0]
	after := []string{"P3"}
	if err := applyEdit(b, &p, ProposalEdit{After: &after}, false); err == nil {
		t.Fatal("P1 after P3 makes a loop and was accepted")
	}
	q := b.Proposals[2]
	after = []string{"P1", "P2", "P3"}
	if err := applyEdit(b, &q, ProposalEdit{After: &after}, false); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(q.After, []string{"P1", "P2"}) {
		t.Errorf("after %v, want [P1 P2] (itself left out)", q.After)
	}
	bad := []string{"P9"}
	if err := applyEdit(b, &q, ProposalEdit{After: &bad}, false); err == nil {
		t.Error("an unknown key was accepted")
	}
}

func TestBriefMediaType(t *testing.T) {
	cases := map[string]string{"spec.PDF": "application/pdf", "notes.md": "text/markdown", "a.txt": "text/plain", "x.docx": "application/x"}
	for name, want := range cases {
		if got := briefMediaType(name, "application/x"); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}
