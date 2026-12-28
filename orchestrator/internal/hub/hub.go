// Package hub fans live events out to connected clients through Redis.
// Redis carries live traffic only; nothing here is a source of truth.
//
// Every event is addressed: to the members of one project, to one person, or
// to everyone. A client receives only what is addressed to its user, so one
// person's transcripts and messages never reach another person's browser.
package hub

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"melechetai/api"
)

const channel = "melechet-ai:stream"

// Audience says who may receive an event. Exactly one field is set; an event
// with none set reaches nobody.
type Audience struct {
	ProjectID string `json:"p,omitempty"` // the members of this project
	UserID    string `json:"u,omitempty"` // this person
	Everyone  bool   `json:"all,omitempty"`
}

func Project(id string) Audience { return Audience{ProjectID: id} }
func User(id string) Audience    { return Audience{UserID: id} }

// Everyone is for events that carry nothing private: a hint to refetch
// something every signed-in person can see anyway.
func Everyone() Audience { return Audience{Everyone: true} }

type envelope struct {
	To Audience        `json:"to"`
	Ev api.StreamEvent `json:"ev"`
}

// Access reports whether a person is a member of a project.
type Access func(ctx context.Context, userID, projectID string) bool

// How long a membership answer is trusted. A removed member stops receiving
// a project's events within this time.
const (
	allowFor = 30 * time.Second
	denyFor  = 5 * time.Second
)

type Hub struct {
	rdb    *redis.Client
	access Access
	mu     sync.Mutex
	subs   map[chan envelope]struct{}
}

func New(ctx context.Context, url string, access Access) (*Hub, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, err
	}
	h := &Hub{rdb: redis.NewClient(opts), access: access, subs: map[chan envelope]struct{}{}}
	if err := h.rdb.Ping(ctx).Err(); err != nil {
		return nil, err
	}
	go h.pump(ctx)
	return h, nil
}

func (h *Hub) pump(ctx context.Context) {
	sub := h.rdb.Subscribe(ctx, channel)
	defer sub.Close()
	for msg := range sub.Channel() {
		var env envelope
		if err := json.Unmarshal([]byte(msg.Payload), &env); err != nil {
			continue
		}
		h.deliver(env)
	}
}

func (h *Hub) deliver(env envelope) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- env:
		default: // a slow client misses an event and refetches on the next one
		}
	}
}

// Publish sends an event to the connected clients of its audience.
func (h *Hub) Publish(ctx context.Context, to Audience, ev api.StreamEvent) {
	b, err := json.Marshal(envelope{To: to, Ev: ev})
	if err != nil {
		return
	}
	if err := h.rdb.Publish(context.WithoutCancel(ctx), channel, b).Err(); err != nil {
		slog.Warn("publish stream event", "err", err)
	}
}

// Activity tells a project's members that something of theirs changed and
// should be refetched.
func (h *Hub) Activity(ctx context.Context, what, projectID, ticketID string) {
	ev := api.StreamEvent{Kind: api.StreamEventKindActivity, Activity: &what}
	if id, err := uuid.Parse(projectID); err == nil {
		ev.ProjectId = &id
	}
	if id, err := uuid.Parse(ticketID); err == nil {
		ev.TicketId = &id
	}
	h.Publish(ctx, Project(projectID), ev)
}

// ActivityAll tells everyone that something all can see changed.
func (h *Hub) ActivityAll(ctx context.Context, what string) {
	h.Publish(ctx, Everyone(), api.StreamEvent{Kind: api.StreamEventKindActivity, Activity: &what})
}

// filter decides which events one person may receive, remembering recent
// membership answers.
type filter struct {
	userID string
	access Access
	seen   map[string]verdict
}

type verdict struct {
	ok    bool
	until time.Time
}

func (f *filter) allows(ctx context.Context, to Audience, now time.Time) bool {
	switch {
	case to.Everyone:
		return true
	case to.UserID != "":
		return to.UserID == f.userID
	case to.ProjectID != "":
		if v, ok := f.seen[to.ProjectID]; ok && now.Before(v.until) {
			return v.ok
		}
		ok := f.access(ctx, f.userID, to.ProjectID)
		ttl := denyFor
		if ok {
			ttl = allowFor
		}
		f.seen[to.ProjectID] = verdict{ok, now.Add(ttl)}
		return ok
	}
	return false
}

// Subscribe returns the events addressed to userID and a function to stop
// receiving.
func (h *Hub) Subscribe(ctx context.Context, userID string) (<-chan api.StreamEvent, func()) {
	raw := make(chan envelope, 256)
	out := make(chan api.StreamEvent, 256)
	done := make(chan struct{})
	h.mu.Lock()
	h.subs[raw] = struct{}{}
	h.mu.Unlock()
	go func() {
		f := &filter{userID: userID, access: h.access, seen: map[string]verdict{}}
		for {
			select {
			case <-done:
				return
			case env := <-raw:
				if !f.allows(ctx, env.To, time.Now()) {
					continue
				}
				select {
				case out <- env.Ev:
				default:
				}
			}
		}
	}()
	var once sync.Once
	return out, func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subs, raw)
			h.mu.Unlock()
			close(done)
		})
	}
}
