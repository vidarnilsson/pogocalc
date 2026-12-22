package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"uuid"
)

type fakeDB struct {
	users   map[uuid.UUID]bool
	lookups int
	err     error
}

func (f *fakeDB) AddUser(_ context.Context, id uuid.UUID) error {
	if f.err != nil {
		return f.err
	}
	f.users[id] = true
	return nil
}

func (f *fakeDB) HasUser(_ context.Context, id uuid.UUID) (bool, error) {
	f.lookups++
	return f.users[id], f.err
}

func TestIDRegistry(t *testing.T) {
	ctx := context.Background()
	db := &fakeDB{users: map[uuid.UUID]bool{}}
	r := newIDRegistry(db)
	now := time.Now()
	r.now = func() time.Time { return now }

	// An issued ID is saved and accepted without asking the database again.
	id, err := r.issue(ctx)
	if err != nil || !db.users[id] {
		t.Fatalf("issue: %v, saved %t", err, db.users[id])
	}
	if !r.valid(ctx, id) || db.lookups != 0 {
		t.Errorf("issued ID: lookups %d", db.lookups)
	}

	// An ID from the database (for example issued by another copy) is found once.
	other := uuid.New()
	db.users[other] = true
	for range 3 {
		if !r.valid(ctx, other) {
			t.Error("ID in the database was refused")
		}
	}
	if db.lookups != 1 {
		t.Errorf("lookups %d, want 1", db.lookups)
	}

	// An invented ID is refused, and the refusal is remembered for a while.
	fake := uuid.New()
	for range 3 {
		if r.valid(ctx, fake) {
			t.Error("invented ID accepted")
		}
	}
	if db.lookups != 2 {
		t.Errorf("lookups %d, want 2", db.lookups)
	}
	now = now.Add(unknownIDTTL + time.Second)
	db.users[fake] = true // issued meanwhile by another copy
	if !r.valid(ctx, fake) {
		t.Error("ID not accepted after the refusal expired")
	}
}

func TestIDRegistryDatabaseDown(t *testing.T) {
	ctx := context.Background()
	db := &fakeDB{users: map[uuid.UUID]bool{}, err: errors.New("down")}
	r := newIDRegistry(db)
	id := uuid.New()
	if !r.valid(ctx, id) { // an outage must not turn users away
		t.Error("ID refused while the database is down")
	}
	if _, err := r.issue(ctx); err == nil {
		t.Error("issue succeeded without saving")
	}
	db.err = nil // the database is back, and the ID was never issued
	if r.valid(ctx, id) {
		t.Error("the earlier answer was remembered")
	}
}

func TestIDRegistryBounded(t *testing.T) {
	r := newIDRegistry(&fakeDB{users: map[uuid.UUID]bool{}})
	for range maxRememberedID + 10 {
		r.remember(uuid.New(), true)
	}
	if n := len(r.known); n > maxRememberedID {
		t.Errorf("%d remembered", n)
	}
}

func TestNilRegistry(t *testing.T) {
	var r *idRegistry
	if !r.valid(context.Background(), uuid.New()) {
		t.Error("without a database every ID is accepted")
	}
	if _, err := r.issue(context.Background()); err != nil {
		t.Error(err)
	}
}

func TestIPLimiter(t *testing.T) {
	l := newRateLimiter(3, time.Hour)
	now := time.Now()
	l.now = func() time.Time { return now }
	for i := range 3 {
		if ok, _ := l.allow("192.0.2.1"); !ok {
			t.Fatalf("event %d refused", i)
		}
		now = now.Add(time.Minute)
	}
	ok, wait := l.allow("192.0.2.1")
	if ok || wait != 57*time.Minute {
		t.Errorf("fourth: ok %t, wait %v", ok, wait)
	}
	if ok, _ := l.allow("192.0.2.2"); !ok {
		t.Error("another address was limited")
	}
	now = now.Add(58 * time.Minute) // the first event has left the window
	if ok, _ := l.allow("192.0.2.1"); !ok {
		t.Error("still limited after the window")
	}
	var none *rateLimiter
	if ok, _ := none.allow("x"); !ok {
		t.Error("nil limiter refused")
	}
}

func TestUUIDEndpoint(t *testing.T) {
	db := &fakeDB{users: map[uuid.UUID]bool{}}
	s := &server{ids: newIDRegistry(db), idLimit: newRateLimiter(2, time.Hour)}
	get := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, httptest.NewRequest("GET", "/uuid", nil))
		return rec
	}
	for range 2 {
		rec := get()
		id, err := uuid.Parse(rec.Body.String())
		if err != nil || !db.users[id] || rec.Code != 200 {
			t.Fatalf("%d %q: %v", rec.Code, rec.Body.String(), err)
		}
	}
	if rec := get(); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" ||
		rec.Body.String() != idLimitedReply {
		t.Errorf("third: %d %q", rec.Code, rec.Body.String())
	}
	if len(db.users) != 2 {
		t.Errorf("%d IDs saved, want 2", len(db.users))
	}

	db.err = errors.New("down")
	s.idLimit = nil
	if rec := get(); rec.Code != http.StatusServiceUnavailable || rec.Body.String() != idFailedReply {
		t.Errorf("database down: %d %q", rec.Code, rec.Body.String())
	}
}
