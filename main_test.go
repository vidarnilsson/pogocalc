package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"uuid"
)

var cachedDex = sync.OnceValues(loadDex)

func testDex(t *testing.T) *Dex {
	t.Helper()
	dex, err := cachedDex()
	if err != nil {
		t.Fatal(err)
	}
	return dex
}

// Equal stat products are ordered by CP. Values are from pvpivs.com.
func TestTieBreakByCP(t *testing.T) {
	dex := testDex(t)
	ranks := rankTable(dex.byKey["drapion"].stats, greatLeagueCap)
	for iv, want := range map[IVs]uint16{{0, 12, 5}: 93, {0, 12, 4}: 94} {
		if got := ranks[iv.index()].Rank; got != want {
			t.Errorf("drapion %v: got %d, want %d", iv, got, want)
		}
	}
}

// Every rank of every Pokedex entry must match the Python calculation, with
// ties broken by CP.
func TestRanksMatchPython(t *testing.T) {
	raw, err := os.ReadFile("testdata/golden_ranks.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden map[string]string
	var pokedex map[string]Stats
	if err := errors.Join(json.Unmarshal(raw, &golden), json.Unmarshal(pokedexJSON, &pokedex)); err != nil {
		t.Fatal(err)
	}
	if len(golden) != len(pokedex) {
		t.Fatalf("golden has %d entries, pokedex %d", len(golden), len(pokedex))
	}
	for name, stats := range pokedex {
		buf := make([]byte, 0, 8192)
		for _, r := range rankTable(stats, greatLeagueCap) {
			buf = binary.LittleEndian.AppendUint16(buf, r.Rank)
		}
		sum := sha256.Sum256(buf)
		if hex.EncodeToString(sum[:]) != golden[name] {
			t.Errorf("%s: ranks differ from Python", name)
		}
	}
}

// names returns the Pokemon listed in the results.
func names(results []Result) string {
	var out []string
	for _, r := range results {
		out = append(out, r.Name)
	}
	return strings.Join(out, ",")
}

func TestReplyRules(t *testing.T) {
	dex := testDex(t)
	perfect := IVs{15, 15, 15}
	for in, want := range map[string]string{
		"Charmander": "Charmeleon,Charizard",
		"Charizard":  "Charizard",
		"Pikachu":    "Raichu",
		"Pichu":      "Raichu",
		"Vaporeon":   "Vaporeon",
		"Ditto":      "",
	} {
		results, err := dex.Results(in, perfect)
		if err != nil || names(results) != want {
			t.Errorf("%s: got %q, %v; want %q", in, names(results), err, want)
		}
	}
	if _, err := dex.Results("is", perfect); !errors.Is(err, errUnknownSpecies) {
		t.Errorf("unknown name: got %v", err)
	}
}

// Which species are listed must not depend on the IVs sent.
func TestCutoffIgnoresIVs(t *testing.T) {
	dex := testDex(t)
	for _, name := range []string{"Chansey", "Charmander", "Pikachu", "Eevee"} {
		low, err1 := dex.Results(name, IVs{0, 0, 0})
		high, err2 := dex.Results(name, IVs{15, 15, 15})
		if err1 != nil || err2 != nil || names(low) != names(high) {
			t.Errorf("%s: %q at 0/0/0, %q at 15/15/15", name, names(low), names(high))
		}
	}
	results, _ := dex.Results("Chansey", IVs{0, 0, 0})
	t.Log(formatReply(results, IVs{0, 0, 0}))
}

// Rank, level, CP and percentage as shown on pvpivs.com.
func TestReplyText(t *testing.T) {
	iv := IVs{0, 12, 5}
	results, err := testDex(t).Results("Drapion", iv)
	if err != nil {
		t.Fatal(err)
	}
	want := "🟢 Drapion  #93\n\nDrapion (0/12/5)\n#93 · 98.355%\nCP 1500 · Level 24"
	if got := formatReply(results, iv); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Long replies keep every summary line but only the best details that fit.
func TestLongReplyFitsNotification(t *testing.T) {
	dex := testDex(t)
	iv := IVs{11, 11, 14}
	results, err := dex.Results("Eevee", iv)
	if err != nil {
		t.Fatal(err)
	}
	reply := formatReply(results, iv)
	if lines := strings.Count(reply, "\n") + 1; lines > maxReplyLines {
		t.Errorf("%d lines:\n%s", lines, reply)
	}
	picked := detailed(results)
	if len(results) != 8 || len(picked) != 2 {
		t.Fatalf("got %d results, %d detailed", len(results), len(picked))
	}
	better := 0
	for _, r := range results {
		if r.Rank < max(picked[0].Rank, picked[1].Rank) {
			better++
		}
	}
	if better != 1 {
		t.Errorf("details are not for the two best: %v", picked)
	}
	t.Log("\n" + reply)
}

// No species may make a reply fail, including those without stats.
func TestEverySpeciesReplies(t *testing.T) {
	dex := testDex(t)
	for key, s := range dex.byKey {
		_, err := dex.Results(key, IVs{0, 0, 0})
		if err != nil && !(errors.As(err, new(noStatsError)) && !s.known) {
			t.Errorf("%s: %v", key, err)
		}
		if !s.known {
			t.Logf("no stats for %s", s.name)
		}
	}
}

// screenshot draws three flat, evenly spaced IV bars.
func screenshot(iv IVs) *image.RGBA {
	w, h := 1170, 2532
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill := func(r image.Rectangle, c color.RGBA) {
		draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src)
	}
	fill(img.Bounds(), color.RGBA{120, 120, 120, 255})
	left, right := 138, 545
	for i, v := range []int{iv.Atk, iv.Def, iv.Sta} {
		y := 1950 + 105*i
		fill(image.Rect(left, y-12, right, y+12), color.RGBA{226, 226, 226, 255})
		fill(image.Rect(left, y-12, left+(right-left)*v/15, y+12), color.RGBA{238, 150, 40, 255})
	}
	return img
}

func TestReadIVs(t *testing.T) {
	for v := range 16 {
		want := IVs{v, 15 - v, (v + 7) % 16}
		if got, err := readIVs(screenshot(want)); err != nil || got != want {
			t.Errorf("got %v, %v; want %v", got, err, want)
		}
	}
}

// The name comes from the header and the IVs from the image.
func TestUpload(t *testing.T) {
	var body bytes.Buffer
	if err := png.Encode(&body, screenshot(IVs{0, 12, 5})); err != nil {
		t.Fatal(err)
	}
	s := &server{dex: testDex(t), limit: newLimiter(1, 0)}
	for name, want := range map[string]string{
		"Drapion":                "🟢 Drapion  #93\n",
		"":                       noNameReply,
		strings.Repeat("a", 100): noNameReply,
		"is":                     unknownReply,
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/upload", bytes.NewReader(body.Bytes()))
		req.Header.Set("Pokemon", name)
		req.Header.Set("UUID", testUUID)
		s.routes().ServeHTTP(rec, req)
		if got := rec.Body.String(); !strings.HasPrefix(got, want) {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
	}
}

// Uploads need an ID the server issued and a Pokemon header; the old Name
// header is not read.
func TestUploadRequiresHeaders(t *testing.T) {
	var body bytes.Buffer
	if err := png.Encode(&body, screenshot(IVs{0, 12, 5})); err != nil {
		t.Fatal(err)
	}
	db := &fakeDB{users: map[uuid.UUID]bool{uuid.MustParse(testUUID): true}}
	s := &server{dex: testDex(t), limit: newLimiter(1, 0), ids: newIDRegistry(db)}
	for _, c := range []struct{ uuid, pokemon, name, want string }{
		{testUUID, "Drapion", "", "🟢 Drapion  #93"},
		{"", "Drapion", "", noIDReply},
		{"not-a-uuid", "Drapion", "", badIDReply},
		{"00000000-0000-0000-0000-000000000000", "Drapion", "", badIDReply},
		{"3f2b9c1e-8a47-4d6f-b1c2-aaaaaaaaaaaa", "Drapion", "", badIDReply}, // well formed, never issued
		{testUUID, "", "Drapion", noNameReply},
	} {
		req := httptest.NewRequest("POST", "/upload", bytes.NewReader(body.Bytes()))
		if c.uuid != "" {
			req.Header.Set("UUID", c.uuid)
		}
		if c.pokemon != "" {
			req.Header.Set("Pokemon", c.pokemon)
		}
		if c.name != "" {
			req.Header.Set("Name", c.name)
		}
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), c.want) {
			t.Errorf("%+v: got %d %q", c, rec.Code, rec.Body.String())
		}
	}
}

const testUUID = "3f2b9c1e-8a47-4d6f-b1c2-9e5a7d04f6a8"

func TestClientHeaders(t *testing.T) {
	const id = testUUID
	for _, c := range []struct{ uuid, version, wantID, wantVersion string }{
		{id, "v1", id, "v1"},
		{"  " + strings.ToUpper(id) + " ", " v1 ", id, "v1"}, // stored in one spelling
		{"", "", "", ""}, // old Shortcut
		{"not-a-uuid", "v 1", "", ""},
		{"00000000-0000-0000-0000-000000000000", strings.Repeat("v", 17), "", ""},
		{"{" + id + "}", "v1\u00e5", id, ""}, // braces are tolerated; a non-ASCII version is not
	} {
		req := httptest.NewRequest("POST", "/upload", nil)
		req.Header.Set("UUID", c.uuid)
		req.Header.Set("Version", c.version)
		if got := clientID(req); got != c.wantID {
			t.Errorf("uuid %q: got %q, want %q", c.uuid, got, c.wantID)
		}
		if got := clientVersion(req); got != c.wantVersion {
			t.Errorf("version %q: got %q, want %q", c.version, got, c.wantVersion)
		}
	}
}

func TestUploadRejectsGarbage(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/upload", bytes.NewBufferString("not an image"))
	req.Header.Set("Pokemon", "Pikachu")
	req.Header.Set("UUID", testUUID)
	(&server{dex: testDex(t), limit: newLimiter(1, 0)}).routes().ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.String() != imageReply {
		t.Errorf("got %d %q", rec.Code, rec.Body.String())
	}
}

func TestFailureReplies(t *testing.T) {
	dex := testDex(t)
	_, barsErr := readIVs(image.NewRGBA(image.Rect(0, 0, 1170, 2532)))
	_, unknownErr := dex.Results("is", IVs{})
	_, noStatsErr := dex.Results("Basculegion", IVs{})
	for want, err := range map[string]error{
		unknownReply: unknownErr,
		noNameReply:  errNoName,
		noIDReply:    errNoID,
		badIDReply:   errBadID,
		serverReply:  errors.New("boom"),
		"I don't have stats for Basculegion yet.": noStatsErr,
	} {
		if got := failureReply(err); got != want {
			t.Errorf("%v: got %q, want %q", err, got, want)
		}
	}
	if got := failureReply(barsErr); got != noBarsReply {
		t.Errorf("%v: got %q", barsErr, got)
	}
}

func TestTablesMatchRanking(t *testing.T) {
	for _, name := range []string{"drapion", "chansey", "medicham", "rayquaza"} {
		base := testDex(t).byKey[name].stats
		table := newIVTable(base)
		for i, want := range rankTable(base, greatLeagueCap) {
			if got := table.lookup(IVs{i >> 8, i >> 4 & 15, i & 15}); got != want {
				t.Fatalf("%s %d: got %+v, want %+v", name, i, got, want)
			}
		}
	}
}

func TestBusyWhenFull(t *testing.T) {
	limit := newLimiter(1, 0)
	leave, err := limit.admit()
	if err != nil {
		t.Fatal(err)
	}
	upload := func() string {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/upload", bytes.NewBufferString("x"))
		req.Header.Set("Pokemon", "Pikachu")
		req.Header.Set("UUID", testUUID)
		(&server{dex: testDex(t), limit: limit}).routes().ServeHTTP(rec, req)
		return rec.Body.String()
	}
	if got := upload(); got != busyReply {
		t.Errorf("full: got %q", got)
	}
	leave()
	for range 3 { // places must be handed back after each request
		if got := upload(); got != imageReply {
			t.Errorf("free: got %q", got)
		}
	}
}

// Writes a synthetic screenshot for manual end-to-end testing when asked.
func TestWriteSample(t *testing.T) {
	path := os.Getenv("WRITE_SAMPLE")
	if path == "" {
		t.Skip("set WRITE_SAMPLE to a file name")
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, screenshot(IVs{11, 11, 14})); err != nil {
		t.Fatal(err)
	}
}

func TestUploadRejectsLargeBody(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/upload", bytes.NewReader(make([]byte, maxUploadBytes+1)))
	req.Header.Set("Pokemon", "Pikachu")
	req.Header.Set("UUID", testUUID)
	(&server{dex: testDex(t), limit: newLimiter(1, 0)}).routes().ServeHTTP(rec, req)
	if rec.Body.String() != imageReply {
		t.Errorf("got %q", rec.Body.String())
	}
}

func TestUUID(t *testing.T) {
	get := func() uuid.UUID {
		rec := httptest.NewRecorder()
		(&server{}).routes().ServeHTTP(rec, httptest.NewRequest("GET", "/uuid", nil))
		id, err := uuid.Parse(rec.Body.String())
		if err != nil {
			t.Fatalf("got %q: %v", rec.Body.String(), err)
		}
		return id
	}
	if get() == get() {
		t.Error("the same UUID twice")
	}
}

// An image full of bar shapes is rejected instead of searched.
func TestTooManyBarCandidates(t *testing.T) {
	stripes := func(n int) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 400, 4*n))
		for i := range n {
			bar := image.Rect(0, 4*i, 400, 4*i+2)
			draw.Draw(img, bar, image.NewUniform(color.RGBA{226, 226, 226, 255}), image.Point{}, draw.Src)
		}
		return img
	}
	if _, err := readIVs(stripes(maxBarCandidates)); err != nil {
		t.Errorf("at the limit: %v", err)
	}
	if _, err := readIVs(stripes(maxBarCandidates + 1)); !errors.Is(err, errNoBars) {
		t.Errorf("over the limit: got %v", err)
	}
}
