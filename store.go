package main

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"uuid"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	storeQueue = 1000 // rows held while the database is slow or down
	storeRetry = 2 * time.Second
)

const schema = `
CREATE TABLE IF NOT EXISTS uploads (
	id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	at          timestamptz NOT NULL,
	source      text NOT NULL,       -- 'live'; rows from the retired log import say 'import'
	ip          text,                -- cleared after the retention period
	country     text,                -- two-letter code
	pokemon     text,
	atk_iv      smallint,
	def_iv      smallint,
	sta_iv      smallint,
	results     jsonb,
	error_kind  text,                -- NULL if the upload succeeded
	error       text,
	duration_ms integer,
	size_bytes  bigint,
	user_agent  text
);
CREATE INDEX IF NOT EXISTS uploads_at ON uploads (at);
ALTER TABLE uploads ADD COLUMN IF NOT EXISTS user_id uuid;          -- sent by the Shortcut, may be missing
ALTER TABLE uploads ADD COLUMN IF NOT EXISTS client_version text;   -- for example 'v1'
ALTER TABLE uploads ADD COLUMN IF NOT EXISTS endpoint text NOT NULL DEFAULT 'upload';  -- 'upload' or 'maxout'
ALTER TABLE uploads ADD COLUMN IF NOT EXISTS cp integer;            -- typed by the player, for 'maxout'
CREATE INDEX IF NOT EXISTS uploads_user_id ON uploads (user_id) WHERE user_id IS NOT NULL;

-- Requests for GET /pokemon that name a Pokémon. They cannot be traced to a user:
-- no ID and no IP address.
CREATE TABLE IF NOT EXISTS page_views (
	id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	at          timestamptz NOT NULL,
	change      text,                -- the field that was changed, NULL when the page was opened
	country     text,
	pokemon     text,                -- as typed if there is none by that name
	found       boolean NOT NULL,
	shadow      boolean NOT NULL,    -- what the page showed, also if something else was changed
	purified    boolean NOT NULL,
	form        boolean NOT NULL,    -- one form was chosen
	cp          boolean NOT NULL,    -- a CP was typed
	duration_ms integer
);
CREATE INDEX IF NOT EXISTS page_views_at ON page_views (at);

-- Every ID handed out by GET /uuid. Uploads with another ID are not counted as users.
CREATE TABLE IF NOT EXISTS users (
	id         uuid PRIMARY KEY,
	created_at timestamptz NOT NULL DEFAULT now()
);
-- IDs that were in use before this table existed
INSERT INTO users (id, created_at)
	SELECT user_id, min(at) FROM uploads WHERE user_id IS NOT NULL GROUP BY user_id
	ON CONFLICT DO NOTHING;`

const insertUpload = `INSERT INTO uploads (at, source, ip, country, pokemon, atk_iv, def_iv,
	sta_iv, results, error_kind, error, duration_ms, size_bytes, user_agent, user_id, client_version, endpoint, cp)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`

const insertPageView = `INSERT INTO page_views (at, change, country, pokemon, found, shadow, purified,
	form, cp, duration_ms) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`

// StoredResult is one Pokemon of a reply, as saved in the results column.
// Rank is the Great League rank, as it always was. Ultra and Master are 0 where
// the species is not listed in that league, and then left out.
type StoredResult struct {
	Name   string `json:"name"`
	Rank   uint16 `json:"rank"`
	Ultra  uint16 `json:"ultra,omitempty"`
	Master uint16 `json:"master,omitempty"`
}

// Upload is one row. Zero values are stored as NULL.
type Upload struct {
	At        time.Time
	Source    string
	Endpoint  string // "upload" or "maxout"; empty means "upload"
	IP        string
	Country   string
	Pokemon   string
	IV        *IVs
	CP        int // typed by the player, 0 if none
	Results   []StoredResult
	ErrorKind string
	Error     string
	Duration  time.Duration
	Size      int64
	UserAgent string
	UserID    string // a UUID, or empty
	Version   string // the Shortcut version, or empty
}

// text makes a string safe for Postgres, which rejects NUL and invalid UTF-8.
func text(s string) any {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "?"), "\x00", "")
	if s == "" {
		return nil
	}
	return s
}

func (u Upload) values() []any {
	var atk, def, sta, results, duration, cp any
	endpoint := u.Endpoint
	if endpoint == "" {
		endpoint = "upload"
	}
	if u.CP > 0 {
		cp = u.CP
	}
	if u.IV != nil {
		atk, def, sta = u.IV.Atk, u.IV.Def, u.IV.Sta
	}
	if u.Results != nil {
		results = u.Results
	}
	if u.Duration > 0 {
		duration = u.Duration.Milliseconds()
	}
	return []any{u.At, u.Source, text(u.IP), text(u.Country), text(u.Pokemon), atk, def, sta,
		results, text(u.ErrorKind), text(u.Error), duration, u.Size, text(u.UserAgent),
		text(u.UserID), text(u.Version), endpoint, cp}
}

// PageView is one row about the full page.
type PageView struct {
	At                                time.Time
	Change                            string // the field that was changed, empty when opened
	Country, Pokemon                  string
	Found, Shadow, Purified, Form, CP bool
	Duration                          time.Duration
}

func (v PageView) values() []any {
	return []any{v.At, text(v.Change), text(v.Country), text(v.Pokemon), v.Found, v.Shadow, v.Purified,
		v.Form, v.CP, v.Duration.Milliseconds()}
}

// row is an insert waiting to be saved.
type row struct {
	insert string
	values []any
}

// Store writes rows in the background, so requests never wait for it.
// A nil Store discards everything.
type Store struct {
	pool      *pgxpool.Pool
	retention time.Duration
	queue     chan row
	quit      chan struct{}
	done      chan struct{}
	mu        sync.Mutex
	ready     bool // schema created; guarded by mu
}

// openStore does not require the database to be up yet.
func openStore(url string, retention time.Duration) (*Store, error) {
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	s := &Store{
		pool: pool, retention: retention,
		queue: make(chan row, storeQueue),
		quit:  make(chan struct{}), done: make(chan struct{}),
	}
	go s.run()
	return s, nil
}

// Record queues an upload, dropping it if the queue is full.
func (s *Store) Record(u Upload) { s.add(insertUpload, u.values()) }

// RecordView is Record for a request for the full page.
func (s *Store) RecordView(v PageView) { s.add(insertPageView, v.values()) }

func (s *Store) add(insert string, values []any) {
	if s == nil {
		return
	}
	select {
	case s.queue <- row{insert, values}:
	default:
		log.Print("database: queue full, row not saved")
	}
}

// Close saves what is queued, giving up after the first failure.
func (s *Store) Close() {
	if s == nil {
		return
	}
	close(s.quit)
	select {
	case <-s.done:
	case <-time.After(3 * time.Second):
		log.Print("database: gave up saving queued rows")
	}
}

func (s *Store) run() {
	defer close(s.done)
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	s.maintain()
	for {
		select {
		case r := <-s.queue:
			s.save(r)
		case <-ticker.C:
			s.maintain()
		case <-s.quit:
			for len(s.queue) > 0 {
				s.save(<-s.queue)
			}
			return
		}
	}
}

func (s *Store) exec(sql string, args ...any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.prepare(ctx); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, sql, args...)
	return err
}

// prepare creates the tables once. Handlers and the writer both need it.
func (s *Store) prepare(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ready {
		return nil
	}
	if _, err := s.pool.Exec(ctx, schema); err != nil {
		return err
	}
	s.ready = true
	return nil
}

// AddUser saves an ID that is about to be handed out.
func (s *Store) AddUser(ctx context.Context, id uuid.UUID) error {
	if err := s.prepare(ctx); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, "INSERT INTO users (id) VALUES ($1)", id.String())
	return err
}

// HasUser reports whether an ID was handed out.
func (s *Store) HasUser(ctx context.Context, id uuid.UUID) (bool, error) {
	if err := s.prepare(ctx); err != nil {
		return false, err
	}
	var found bool
	err := s.pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)", id.String()).Scan(&found)
	return found, err
}

// maintain creates the schema and removes IP addresses past retention.
func (s *Store) maintain() {
	err := s.exec("UPDATE uploads SET ip = NULL WHERE ip IS NOT NULL AND at < $1", time.Now().Add(-s.retention))
	if err != nil {
		log.Printf("database: %v", err)
	}
}

// save retries until the database takes the row, unless the row itself is bad
// or the program is stopping.
func (s *Store) save(r row) {
	for {
		err := s.exec(r.insert, r.values...)
		if err == nil {
			return
		}
		log.Printf("database: %v", err)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "23")) {
			return // retrying would fail the same way
		}
		select {
		case <-s.quit:
			return
		case <-time.After(storeRetry):
		}
	}
}
