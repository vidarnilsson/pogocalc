package main

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

func TestParseOldLine(t *testing.T) {
	u, ok := testDex(t).parseOldLine("[2026-02-07 00:36:52] | IP: 1.2.3.4 | Size: 88607 bytes | Content-Type: image/jpeg | Pokemon: Rattata | IVs: 1/15/15 | Error: boom | User-Agent: x")
	if !ok || u.Pokemon != "Rattata" || *u.IV != (IVs{1, 15, 15}) || u.ErrorKind != "unknown_pokemon" || u.Size != 88607 || u.IP != "" {
		t.Errorf("got %+v, %t", u, ok)
	}
	if _, ok := testDex(t).parseOldLine("garbage"); ok {
		t.Error("garbage was accepted")
	}
}

func TestClientCountry(t *testing.T) {
	t.Setenv("TRUSTED_COUNTRY_HEADER", "CF-IPCountry")
	for header, want := range map[string]string{"SE": "SE", "XX": "", "T1": "", "se": "", "Sweden": "", "": ""} {
		r := httptest.NewRequest("POST", "/upload", nil)
		r.Header.Set("CF-IPCountry", header)
		if got := clientCountry(r); got != want {
			t.Errorf("%q: got %q", header, got)
		}
	}
}

// Needs an empty database: set TEST_DATABASE_URL to run it.
func TestStore(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL")
	}
	ctx := context.Background()
	store, err := openStore(url, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-31 * 24 * time.Hour)
	store.Record(Upload{At: old, Source: "live", IP: "192.0.2.1", UserAgent: "bad\x00\xffagent"})
	store.Record(Upload{At: time.Now(), Source: "live", IP: "192.0.2.2", Country: "SE", IV: &IVs{0, 0, 0},
		Results: []StoredResult{{Name: "Raichu", Rank: 7, Ultra: 12}}, Duration: time.Second,
		UserID: "3f2b9c1e-8a47-4d6f-b1c2-9e5a7d04f6a8", Version: "v1"})
	store.Close() // must save both

	// A new store purges old addresses when it starts.
	again, err := openStore(url, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()

	store2, err := openStore(url, 30*24*time.Hour) // creates the users table and backfills it
	if err != nil {
		t.Fatal(err)
	}
	defer store2.Close()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var rows, ips, zeroIVs int
	err = conn.QueryRow(ctx, "SELECT count(*), count(ip), count(*) FILTER (WHERE atk_iv = 0) FROM uploads").Scan(&rows, &ips, &zeroIVs)
	if err != nil || rows != 2 || ips != 1 || zeroIVs != 1 {
		t.Errorf("rows %d, ips %d, zero IVs %d, %v", rows, ips, zeroIVs, err)
	}

	var id, version string
	err = conn.QueryRow(ctx, "SELECT user_id::text, client_version FROM uploads WHERE user_id IS NOT NULL").Scan(&id, &version)
	if err != nil || id != "3f2b9c1e-8a47-4d6f-b1c2-9e5a7d04f6a8" || version != "v1" {
		t.Errorf("user %q, version %q, %v", id, version, err)
	}
	// The ID is not a user until it has been issued; the backfill and AddUser fix that.
	known := uuid.MustParse("3f2b9c1e-8a47-4d6f-b1c2-9e5a7d04f6a8")
	if ok, err := store2.HasUser(ctx, known); err != nil || !ok {
		t.Errorf("an ID from an earlier upload is not a user: %v, %v", ok, err)
	}
	fresh := uuid.New()
	if ok, err := store2.HasUser(ctx, fresh); err != nil || ok {
		t.Errorf("unissued ID found: %v, %v", ok, err)
	}
	if err := store2.AddUser(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	if ok, err := store2.HasUser(ctx, fresh); err != nil || !ok {
		t.Errorf("issued ID not found: %v, %v", ok, err)
	}
	if err := store2.AddUser(ctx, fresh); err == nil {
		t.Error("the same ID was added twice")
	}
	var withoutID int // uploads without a UUID are stored with NULL
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM uploads WHERE user_id IS NULL AND client_version IS NULL").Scan(&withoutID); err != nil || withoutID != 1 {
		t.Errorf("without ID: %d, %v", withoutID, err)
	}

	for range 2 { // importing twice must not duplicate
		line := "[2026-02-07 00:36:52] | Size: 1 bytes | Pokemon: Unknown | Error: x\nnot a log line\n"
		imported, skipped, err := importLog(ctx, url, testDex(t), strings.NewReader(line))
		if err != nil || imported != 1 || skipped != 1 {
			t.Fatalf("imported %d, skipped %d, %v", imported, skipped, err)
		}
	}
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM uploads").Scan(&rows); err != nil || rows != 3 {
		t.Errorf("after import: %d rows, %v", rows, err)
	}
}
