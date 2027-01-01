package main

import (
	"context"
	"net/http/httptest"
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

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
	store.Record(Upload{At: time.Now(), Source: "live", Endpoint: "maxout", CP: 1132, IV: &IVs{2, 15, 14}, Pokemon: "Charmeleon"})
	store.RecordView(PageView{At: time.Now(), Pokemon: "Drapion", Found: true, Duration: 2 * time.Millisecond})
	store.RecordView(PageView{At: time.Now(), Change: "name", Pokemon: "bad\x00\xff", Shadow: true})
	store.Close() // must save them all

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
	if err != nil || rows != 3 || ips != 1 || zeroIVs != 1 {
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
	// Rows without an endpoint are uploads; a max-out keeps the CP typed.
	var uploads, maxouts, cps int
	err = conn.QueryRow(ctx, "SELECT count(*) FILTER (WHERE endpoint = 'upload'), count(*) FILTER (WHERE endpoint = 'maxout'), count(cp) FROM uploads").Scan(&uploads, &maxouts, &cps)
	if err != nil || uploads != 2 || maxouts != 1 || cps != 1 {
		t.Errorf("uploads %d, max-outs %d, CPs %d, %v", uploads, maxouts, cps, err)
	}
	var opened, found, shadows int
	err = conn.QueryRow(ctx, "SELECT count(*) FILTER (WHERE change IS NULL), count(*) FILTER (WHERE found), count(*) FILTER (WHERE shadow) FROM page_views").Scan(&opened, &found, &shadows)
	if err != nil || opened != 1 || found != 1 || shadows != 1 {
		t.Errorf("page views: opened %d, found %d, shadow %d, %v", opened, found, shadows, err)
	}
	var withoutID int // uploads without a UUID are stored with NULL
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM uploads WHERE user_id IS NULL AND client_version IS NULL").Scan(&withoutID); err != nil || withoutID != 2 {
		t.Errorf("without ID: %d, %v", withoutID, err)
	}
}
