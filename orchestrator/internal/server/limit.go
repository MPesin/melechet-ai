package server

import (
	"sync"
	"time"
)

// The server's limits on how often: sign-in attempts per address and per
// account, API calls per person, wrong share links per address.

const (
	callsPerMinute = 1200 // generous: the web app with several tabs stays far below it
	linksPerMinute = 60
)

// limiter allows max events per key in a sliding window. It is in memory:
// a restart forgets it, which only ever lets someone try again sooner.
type limiter struct {
	max int
	per time.Duration

	mu   sync.Mutex
	hits map[string][]time.Time
}

// limiterKeys is how many keys a limiter keeps before it prunes.
const limiterKeys = 100_000

func (l *limiter) recent(key string, now time.Time) []time.Time {
	if l.hits == nil {
		l.hits = map[string][]time.Time{}
	}
	if len(l.hits) > limiterKeys {
		l.prune(now)
	}
	h := l.hits[key]
	i := 0
	for i < len(h) && now.Sub(h[i]) >= l.per {
		i++
	}
	h = h[i:]
	if len(h) == 0 {
		delete(l.hits, key)
	} else {
		l.hits[key] = h
	}
	return h
}

// prune makes room. Keys whose events all expired go first, then keys below
// the limit; a key at its limit goes only when nothing else is left to drop,
// so filling the map with new keys does not lift a lockout. Afterwards at
// most half the room is used, so pruning stays rare.
func (l *limiter) prune(now time.Time) {
	for k, h := range l.hits {
		if len(h) == 0 || now.Sub(h[len(h)-1]) >= l.per {
			delete(l.hits, k)
		}
	}
	if len(l.hits) > limiterKeys/2 {
		for k, h := range l.hits {
			if len(h) < l.max {
				delete(l.hits, k)
			}
		}
	}
	if len(l.hits) > limiterKeys/2 {
		l.hits = map[string][]time.Time{}
	}
}

// allow counts an event and reports whether it is within the limit.
func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	h := l.recent(key, now)
	if len(h) >= l.max {
		return false
	}
	l.hits[key] = append(h, now)
	return true
}

// full reports whether the limit is reached, without counting.
func (l *limiter) full(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.recent(key, time.Now())) >= l.max
}

func (l *limiter) hit(key string) { l.allow(key) }

func (l *limiter) clear(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.hits, key)
}
