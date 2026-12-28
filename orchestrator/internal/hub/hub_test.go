package hub

import (
	"context"
	"testing"
	"time"

	"melechetai/api"
)

// A hub without Redis: events are handed to deliver directly.
func testHub(members map[string]string) *Hub {
	return &Hub{subs: map[chan envelope]struct{}{}, access: func(_ context.Context, userID, projectID string) bool {
		return members[projectID] == userID
	}}
}

func received(ch <-chan api.StreamEvent) []string {
	var got []string
	for {
		select {
		case ev := <-ch:
			got = append(got, *ev.Activity)
		case <-time.After(100 * time.Millisecond):
			return got
		}
	}
}

func TestEventsReachOnlyTheirAudience(t *testing.T) {
	h := testHub(map[string]string{"alpha": "alice", "beta": "bob"})
	alice, stopA := h.Subscribe(context.Background(), "alice")
	defer stopA()
	bob, stopB := h.Subscribe(context.Background(), "bob")
	defer stopB()

	send := func(to Audience, what string) {
		h.deliver(envelope{To: to, Ev: api.StreamEvent{Kind: api.StreamEventKindActivity, Activity: &what}})
	}
	send(Project("alpha"), "alpha-ticket")
	send(Project("beta"), "beta-ticket")
	send(User("alice"), "for-alice")
	send(User("bob"), "for-bob")
	send(Everyone(), "for-all")
	send(Audience{}, "for-nobody")
	send(Project("gamma"), "unknown-project")

	want := map[string][]string{
		"alice": {"alpha-ticket", "for-alice", "for-all"},
		"bob":   {"beta-ticket", "for-bob", "for-all"},
	}
	for name, ch := range map[string]<-chan api.StreamEvent{"alice": alice, "bob": bob} {
		got := received(ch)
		if len(got) != len(want[name]) {
			t.Errorf("%s received %v, want %v", name, got, want[name])
			continue
		}
		for i := range got {
			if got[i] != want[name][i] {
				t.Errorf("%s received %v, want %v", name, got, want[name])
				break
			}
		}
	}
}

// A person taken out of a project stops receiving its events once the
// remembered answer runs out.
func TestMembershipIsAskedAgain(t *testing.T) {
	member := true
	f := &filter{userID: "alice", seen: map[string]verdict{}, access: func(context.Context, string, string) bool { return member }}
	now := time.Now()
	if !f.allows(context.Background(), Project("alpha"), now) {
		t.Fatal("a member was refused")
	}
	member = false
	if !f.allows(context.Background(), Project("alpha"), now.Add(allowFor-time.Second)) {
		t.Error("the answer was not remembered")
	}
	if f.allows(context.Background(), Project("alpha"), now.Add(allowFor+time.Second)) {
		t.Error("a removed member still receives the project's events after the answer ran out")
	}
}
