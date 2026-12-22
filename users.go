package main

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"
	"uuid"
)

const (
	idLookupTimeout = 200 * time.Millisecond // an upload never waits longer for the check
	unknownIDTTL    = 10 * time.Minute       // how long "not issued by us" is remembered
	maxRememberedID = 100_000                // 16 bytes each, so a few MB at most
)

// userDB is where issued UUIDs are kept.
type userDB interface {
	AddUser(ctx context.Context, id uuid.UUID) error
	HasUser(ctx context.Context, id uuid.UUID) (bool, error)
}

// idRegistry hands out UUIDs and recognises the ones it handed out. It keeps
// answers in memory, so the database is asked about an ID once, not on every
// upload. A nil registry (no database) accepts every ID.
type idRegistry struct {
	db  userDB
	now func() time.Time

	mu      sync.Mutex
	known   map[uuid.UUID]struct{}
	unknown map[uuid.UUID]time.Time // until when
}

func newIDRegistry(db userDB) *idRegistry {
	return &idRegistry{
		db: db, now: time.Now,
		known: map[uuid.UUID]struct{}{}, unknown: map[uuid.UUID]time.Time{},
	}
}

// issue creates an ID and saves it before returning it.
func (r *idRegistry) issue(ctx context.Context) (uuid.UUID, error) {
	id := uuid.New()
	if r == nil {
		return id, nil
	}
	if err := r.db.AddUser(ctx, id); err != nil {
		return uuid.Nil(), err
	}
	r.remember(id, true)
	return id, nil
}

// valid reports whether the ID was issued by this server. If the database
// cannot answer it says yes, so an outage does not turn users away.
func (r *idRegistry) valid(ctx context.Context, id uuid.UUID) bool {
	if r == nil {
		return true
	}
	r.mu.Lock()
	if _, ok := r.known[id]; ok {
		r.mu.Unlock()
		return true
	}
	if until, ok := r.unknown[id]; ok && r.now().Before(until) {
		r.mu.Unlock()
		return false
	}
	r.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, idLookupTimeout)
	defer cancel()
	found, err := r.db.HasUser(ctx, id)
	if err != nil {
		return true // not remembered, the next upload asks again
	}
	r.remember(id, found)
	return found
}

func (r *idRegistry) remember(id uuid.UUID, issued bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.known)+len(r.unknown) >= maxRememberedID {
		clear(r.known) // simple and bounded; the database has the truth
		clear(r.unknown)
	}
	if issued {
		r.known[id] = struct{}{}
		delete(r.unknown, id)
	} else {
		r.unknown[id] = r.now().Add(unknownIDTTL)
	}
}

// rateLimiter allows a number of events per key (an IP address or an ID) within
// a window.
// A nil limiter allows everything.
type rateLimiter struct {
	max    int
	window time.Duration
	now    func() time.Time

	mu   sync.Mutex
	seen map[string][]time.Time
}

func newRateLimiter(max int, window time.Duration) *rateLimiter {
	return &rateLimiter{max: max, window: window, now: time.Now, seen: map[string][]time.Time{}}
}

// allow records an event for key, or refuses it. When refusing it also returns
// how long until the oldest event leaves the window.
func (l *rateLimiter) allow(key string) (ok bool, retryAfter time.Duration) {
	if l == nil {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.seen) > 10_000 { // forget addresses that have gone quiet
		for k, times := range l.seen {
			if now.Sub(times[len(times)-1]) >= l.window {
				delete(l.seen, k)
			}
		}
	}
	times := l.seen[key]
	for len(times) > 0 && now.Sub(times[0]) >= l.window {
		times = times[1:]
	}
	if len(times) >= l.max {
		l.seen[key] = times
		return false, l.window - now.Sub(times[0])
	}
	l.seen[key] = append(times, now)
	return true, 0
}

const (
	idLimitedReply = "Too many IDs were requested from this network. Try again later."
	idFailedReply  = "Couldn't create an ID right now. Try again in a moment."
)

// newUUID creates an ID for a Shortcut to keep. Every ID is saved first, so
// IDs nobody asked for are not accepted later.
func (s *server) newUUID(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store") // a cached reply would repeat the UUID
	if ok, wait := s.idLimit.allow(clientIP(r)); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(idLimitedReply))
		return
	}
	id, err := s.ids.issue(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(idFailedReply))
		return
	}
	w.Write([]byte(id.String()))
}
