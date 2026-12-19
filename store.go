package main

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	storeQueue = 1000 // uploads held while the database is slow or down
	storeRetry = 2 * time.Second
)

const schema = `
CREATE TABLE IF NOT EXISTS uploads (
	id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	at          timestamptz NOT NULL,
	source      text NOT NULL,       -- 'live' or 'import'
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
CREATE INDEX IF NOT EXISTS uploads_at ON uploads (at);`

var uploadColumns = []string{"at", "source", "ip", "country", "pokemon", "atk_iv", "def_iv",
	"sta_iv", "results", "error_kind", "error", "duration_ms", "size_bytes", "user_agent"}

const insertUpload = `INSERT INTO uploads (at, source, ip, country, pokemon, atk_iv, def_iv,
	sta_iv, results, error_kind, error, duration_ms, size_bytes, user_agent)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`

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
	IP        string
	Country   string
	Pokemon   string
	IV        *IVs
	Results   []StoredResult
	ErrorKind string
	Error     string
	Duration  time.Duration
	Size      int64
	UserAgent string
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
	var atk, def, sta, results, duration any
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
		results, text(u.ErrorKind), text(u.Error), duration, u.Size, text(u.UserAgent)}
}

// Store writes uploads in the background, so requests never wait for it.
// A nil Store discards everything.
type Store struct {
	pool      *pgxpool.Pool
	retention time.Duration
	queue     chan Upload
	quit      chan struct{}
	done      chan struct{}
	ready     bool // schema created; only used by run
}

// openStore does not require the database to be up yet.
func openStore(url string, retention time.Duration) (*Store, error) {
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	s := &Store{
		pool: pool, retention: retention,
		queue: make(chan Upload, storeQueue),
		quit:  make(chan struct{}), done: make(chan struct{}),
	}
	go s.run()
	return s, nil
}

// Record queues an upload, dropping it if the queue is full.
func (s *Store) Record(u Upload) {
	if s == nil {
		return
	}
	select {
	case s.queue <- u:
	default:
		log.Print("database: queue full, upload not saved")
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
		log.Print("database: gave up saving queued uploads")
	}
}

func (s *Store) run() {
	defer close(s.done)
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	s.maintain()
	for {
		select {
		case u := <-s.queue:
			s.save(u)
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
	if !s.ready {
		if _, err := s.pool.Exec(ctx, schema); err != nil {
			return err
		}
		s.ready = true
	}
	_, err := s.pool.Exec(ctx, sql, args...)
	return err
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
func (s *Store) save(u Upload) {
	for {
		err := s.exec(insertUpload, u.values()...)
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
