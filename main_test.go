package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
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
	ranks := rankTable(dex.byKey["drapion"].stats, leagues[greatLeague].cpCap)
	for iv, want := range map[IVs]uint16{{0, 12, 5}: 93, {0, 12, 4}: 94} {
		if got := ranks[iv.index()].Rank; got != want {
			t.Errorf("drapion %v: got %d, want %d", iv, got, want)
		}
	}
}

// Ranks, levels and CPs must match pvpivs.com, the source of truth. The
// reference comes from running its own script, see testdata/gen_pvpivs.js.
func TestRanksMatchPvpivs(t *testing.T) {
	raw, err := os.ReadFile("testdata/pvpivs_reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var ref struct {
		Species []struct {
			Name          string
			Atk, Def, Sta int
			Leagues       []struct {
				Cap   int
				Hash  string
				Spots [][6]float64 // atk, def, sta, rank, level, CP
			}
		}
	}
	if err := json.Unmarshal(raw, &ref); err != nil {
		t.Fatal(err)
	}
	if len(ref.Species) == 0 {
		t.Fatal("empty reference")
	}
	for _, s := range ref.Species {
		if len(s.Leagues) != numLeagues {
			t.Fatalf("%s: %d leagues", s.Name, len(s.Leagues))
		}
		for l, want := range s.Leagues {
			rules := leagues[l]
			if cap := rules.cpCap; (want.Cap == 0) != (cap == math.MaxInt) || (want.Cap != 0 && want.Cap != cap) {
				t.Fatalf("%s: reference league %d has cap %d, code has %d", s.Name, l, want.Cap, cap)
			}
			table := rankTable(Stats{s.Atk, s.Def, s.Sta}, rules.cpCap)
			for _, spot := range want.Spots {
				iv := IVs{int(spot[0]), int(spot[1]), int(spot[2])}
				got := table[iv.index()]
				if float64(got.Rank) != spot[3] || got.Level != spot[4] || float64(got.CP) != spot[5] {
					t.Errorf("%s %s %v: got rank %d, level %g, CP %d; pvpivs has rank %g, level %g, CP %g",
						s.Name, rules.name, iv, got.Rank, got.Level, got.CP, spot[3], spot[4], spot[5])
				}
			}
			buf := make([]byte, 0, 8192)
			for _, r := range table {
				buf = binary.LittleEndian.AppendUint16(buf, r.Rank)
			}
			if sum := sha256.Sum256(buf); hex.EncodeToString(sum[:]) != want.Hash {
				t.Errorf("%s %s: ranks differ from pvpivs", s.Name, rules.name)
			}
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
		"Charmander": "Charmeleon,Charizard,Mega Charizard X,Mega Charizard Y",
		"Charizard":  "Charizard,Mega Charizard X,Mega Charizard Y",
		"Pikachu":    "Raichu,Mega Raichu X,Mega Raichu Y",
		"Pichu":      "Raichu,Mega Raichu X,Mega Raichu Y",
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
	great := results[0].Leagues[greatLeague]
	if great.Rank != 93 || great.CP != 1500 || great.Level != 24 {
		t.Errorf("got %+v", great)
	}
	page := formatReply(results, iv)
	for _, want := range []string{"GREAT LEAGUE · 1500", "ULTRA LEAGUE · 2500", "MASTER LEAGUE · NO LIMIT",
		"Drapion", "#93", "0/12/5 · 98.355%", "CP 1500", "Lv 24"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q:\n%s", want, page)
		}
	}
	// Only the card that is followed by the full page has no links to PvPoke.
	card := formatCard(results, iv)
	if !strings.Contains(card, "#93") || strings.Contains(card, "pvpoke.com") || strings.Contains(card, "›") {
		t.Errorf("card without its rank, or with links to PvPoke:\n%s", card)
	}
	for _, page := range []string{page, formatPurifiedReply(results, iv)} {
		for _, want := range []string{"Tap › to open PvPoke.",
			"https://pvpoke.com/rankings/all/1500/overall/drapion/", "https://pvpoke.com/rankings/all/2500/overall/drapion/"} {
			if !strings.Contains(page, want) {
				t.Errorf("page lacks %q:\n%s", want, page)
			}
		}
	}
}

// Eevee itself is below every cutoff, its evolutions are listed in full.
func TestEeveeListsEvolutions(t *testing.T) {
	iv := IVs{11, 11, 14}
	results, err := testDex(t).Results("Eevee", iv)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 8 {
		t.Fatalf("got %d results: %s", len(results), names(results))
	}
	page := formatReply(results, iv)
	for _, r := range results {
		if r.Name == "Eevee" || r.Leagues[greatLeague].Rank == 0 || !strings.Contains(page, r.Name) {
			t.Errorf("%s: %+v", r.Name, r.Leagues)
		}
	}
	t.Log(names(results))
}

// Every league has a section, with a note if it has no result, and XL candy is
// shown only for Pokemon above level 40.
func TestPageLeagues(t *testing.T) {
	medicham := Result{Name: "Medicham", Entry: "Medicham"}
	medicham.Leagues[greatLeague] = Ranking{Rank: 7, CP: 1498, Level: 41.5, Percent: 99.1}
	low := Result{Name: "Machamp", Entry: "Machamp"}
	low.Leagues[greatLeague] = Ranking{Rank: 1200, CP: 1490, Level: 27, Percent: 90}
	page := formatReply([]Result{medicham, low}, IVs{1, 2, 3})
	for _, want := range []string{"GREAT LEAGUE · 1500", "ULTRA LEAGUE · 2500", "MASTER LEAGUE · NO LIMIT", noRelevantRow} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q:\n%s", want, page)
		}
	}
	// One divider under the header and one between each pair of leagues.
	if n := strings.Count(page, `class="divider"`); n != 3 {
		t.Errorf("%d dividers, want 3", n)
	}
	if n := strings.Count(page, noRelevantRow); n != 2 {
		t.Errorf("%d leagues without results, want 2", n)
	}
	// Level 41.5 is three power-ups past 40: 30 XL candy, 36 for a shadow. Machamp at 27 needs none.
	if n := strings.Count(page, "&nbsp;XL&nbsp;"); n != 1 || !strings.Contains(page, "XL 30 · ") || !strings.Contains(page, "> 36</span>") {
		t.Errorf("XL candy: %d badges\n%s", n, page)
	}
	// Rank colors: 7 is green, 1200 is red; the rows alternate in shade.
	for _, want := range []string{"color:#30d158", "color:#ff453a", "background-color:#2c2c2e", "background-color:#1c1c1e"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for rank, want := range map[uint16]string{100: "#30d158", 101: "#ffcc00", 1000: "#ffcc00", 1001: "#ff453a"} {
		if got := rankColor(rank); got != want {
			t.Errorf("rankColor(%d) = %s, want %s", rank, got, want)
		}
	}
	if empty := formatReply(nil, IVs{}); !strings.Contains(empty, nothingReply) || strings.Contains(empty, "LEAGUE") {
		t.Errorf("empty: %s", empty)
	}
}

// PvPoke has a page for most species; a form it does not list falls back to the
// base species, and a species it does not have gets no link.
func TestPvpokeLinks(t *testing.T) {
	for _, c := range []struct {
		entry  string
		league int
		want   string
	}{
		{"Dragonite", greatLeague, "https://pvpoke.com/rankings/all/1500/overall/dragonite/"},
		{"Giratina (Altered)", ultraLeague, "https://pvpoke.com/rankings/all/2500/overall/giratina_altered/"},
		{"Mr. Mime", masterLeague, "https://pvpoke.com/rankings/all/10000/overall/mr_mime/"},
		{"Obstagoon (Galarian)", greatLeague, "https://pvpoke.com/rankings/all/1500/overall/obstagoon/"},
		{"Flutter Mane", greatLeague, ""},
		{"", greatLeague, ""},
	} {
		if got := pvpokeLink(c.entry, c.league); got != c.want {
			t.Errorf("%q: got %q, want %q", c.entry, got, c.want)
		}
	}
	// Few listed species may lack a page; a jump means the slug rules broke.
	dex, missing, listed := testDex(t), 0, 0
	for _, s := range dex.byKey {
		for l, table := range s.tables {
			if table != nil {
				listed++
				if pvpokeLink(s.entry, l) == "" {
					missing++
				}
			}
		}
	}
	if listed == 0 || missing*10 > listed {
		t.Errorf("%d of %d listed species have no PvPoke page", missing, listed)
	}
}

// Names and messages are escaped, and every failure is a full HTML page.
func TestPagesAreSafeHTML(t *testing.T) {
	hostile := Result{Name: "<script>alert(1)</script>"}
	hostile.Leagues[masterLeague] = Ranking{Rank: 1, CP: 4000, Level: 51, Percent: 100}
	if page := formatReply([]Result{hostile}, IVs{}); strings.Contains(page, "<script>") {
		t.Errorf("name not escaped:\n%s", page)
	}
	for _, msg := range []string{imageReply, noNameReply, unknownReply, noBarsReply, serverReply, busyReply, "<b>x</b>"} {
		page := errorPage(msg)
		if !strings.HasPrefix(page, "<!DOCTYPE html>") || !strings.Contains(page, template.HTMLEscapeString(msg)) || strings.Contains(page, "<b>x") {
			t.Errorf("%q:\n%s", msg, page)
		}
	}
}

// Errors are shown in a card. The out-of-date message links to the site, and
// only that address becomes a link.
func TestErrorCard(t *testing.T) {
	page := errorPage(noIDReply)
	for _, want := range []string{`<div class="card">`, "Your Shortcut is out of date. Update it to the latest version at ", `<a href="https://pogocalc.app">https://pogocalc.app</a>`} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q:\n%s", want, page)
		}
	}
	if !strings.HasSuffix(noIDReply, "at https://pogocalc.app") {
		t.Errorf("last line: %q", noIDReply)
	}
	if page := errorPage(busyReply); !strings.Contains(page, `<div class="card">`+busyReply+`</div>`) || strings.Contains(page, "<a href") {
		t.Errorf("busy page:\n%s", page)
	}
	// Text from elsewhere is never linked, and is escaped.
	if page := errorPage(`<a href="http://evil.example">x</a> see http://other.example`); strings.Contains(page, "<a href") || strings.Contains(page, "evil.example\">") {
		t.Errorf("foreign link:\n%s", page)
	}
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

func drapion(t *testing.T) Result {
	t.Helper()
	results, err := testDex(t).Results("Drapion", IVs{0, 12, 5})
	if err != nil || len(results) != 1 {
		t.Fatalf("got %v, %v", results, err)
	}
	return results[0]
}

// The name comes from the header and the IVs from the image.
func TestUpload(t *testing.T) {
	var body bytes.Buffer
	if err := png.Encode(&body, screenshot(IVs{0, 12, 5})); err != nil {
		t.Fatal(err)
	}
	s := &server{dex: testDex(t), limit: newLimiter(1, 0)}
	for name, want := range map[string]string{
		"Drapion":                formatReply([]Result{drapion(t)}, IVs{0, 12, 5}),
		"":                       errorPage(noNameReply),
		strings.Repeat("a", 100): errorPage(noNameReply),
		"is":                     errorPage(unknownReply),
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/upload", bytes.NewReader(body.Bytes()))
		req.Header.Set("Pokemon", name)
		req.Header.Set("UUID", testUUID)
		s.routes().ServeHTTP(rec, req)
		if got := rec.Body.String(); got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
		if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
			t.Errorf("%q: Content-Type %q", name, got)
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
		{testUUID, "Drapion", "", ""}, // a ranking page, checked below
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
		want := errorPage(c.want)
		if c.want == "" {
			want = formatReply([]Result{drapion(t)}, IVs{0, 12, 5})
		}
		if rec.Code != 200 || rec.Body.String() != want {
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
	if rec.Code != 200 || rec.Body.String() != errorPage(imageReply) {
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
		tooFastReply: errRateLimited,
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

// Uploads are limited per issued ID and per IP address, and the limits recover.
func TestUploadRateLimits(t *testing.T) {
	var body bytes.Buffer
	if err := png.Encode(&body, screenshot(IVs{0, 12, 5})); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TRUSTED_IP_HEADER", "CF-Connecting-IP")
	const other = "7c1d5e90-2b3a-4f68-9a0d-1e2f3a4b5c6d"
	db := &fakeDB{users: map[uuid.UUID]bool{uuid.MustParse(testUUID): true, uuid.MustParse(other): true}}
	now := time.Now()
	byID, byIP := newRateLimiter(2, time.Minute), newRateLimiter(3, time.Minute)
	byID.now, byIP.now = func() time.Time { return now }, func() time.Time { return now }
	s := &server{dex: testDex(t), limit: newLimiter(1, 0), ids: newIDRegistry(db), uploadIDLimit: byID, uploadIPLimit: byIP}
	send := func(id, ip string) string {
		req := httptest.NewRequest("POST", "/upload", bytes.NewReader(body.Bytes()))
		req.Header.Set("UUID", id)
		req.Header.Set("Pokemon", "Drapion")
		req.Header.Set("CF-Connecting-IP", ip)
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		return rec.Body.String()
	}
	limited, ranked := errorPage(tooFastReply), formatReply([]Result{drapion(t)}, IVs{0, 12, 5})
	check := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: got a different page:\n%s", what, got)
		}
	}
	check("first", send(testUUID, "192.0.2.1"), ranked)
	check("second", send(testUUID, "192.0.2.1"), ranked)
	check("third, over the ID limit", send(testUUID, "192.0.2.1"), limited)
	check("another ID is not limited", send(other, "192.0.2.2"), ranked)
	// The address limit counts every request, refused ones too: that was the 3rd
	// from .1, so a 4th with an ID that is within its own limit is still refused.
	check("over the address limit", send(other, "192.0.2.1"), limited)
	check("another address", send(other, "192.0.2.3"), ranked)
	// Nothing is refused for the wrong reason: a missing ID is still reported as such.
	now = now.Add(time.Minute + time.Second)
	check("after the window", send(testUUID, "192.0.2.1"), ranked)
	if got := errorKind(errRateLimited); got != "rate_limited" {
		t.Errorf("error kind %q", got)
	}
}

// Images above the pixel limit are refused before decoding; real screens pass.
func TestPixelLimit(t *testing.T) {
	encode := func(w, h int) []byte {
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	for name, size := range map[string][2]int{"iPhone Pro Max": {1320, 2868}, "13-inch iPad Pro": {2064, 2752}} {
		if _, err := decodeScreenshot(encode(size[0], size[1])); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := decodeScreenshot(encode(4000, 2001)); !errors.Is(err, errImage) { // 8,004,000 pixels
		t.Errorf("too large: %v", err)
	}
}

func TestTablesMatchRanking(t *testing.T) {
	for _, name := range []string{"drapion", "chansey", "medicham", "rayquaza"} {
		base := testDex(t).byKey[name].stats
		for _, rules := range leagues {
			table := newIVTable(base, rules.cpCap)
			for i, want := range rankTable(base, rules.cpCap) {
				if got := table.lookup(IVs{i >> 8, i >> 4 & 15, i & 15}); got != want {
					t.Fatalf("%s %s %d: got %+v, want %+v", name, rules.name, i, got, want)
				}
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
	if got := upload(); got != errorPage(busyReply) {
		t.Errorf("full: got %q", got)
	}
	leave()
	for range 3 { // places must be handed back after each request
		if got := upload(); got != errorPage(imageReply) {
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
	if rec.Body.String() != errorPage(imageReply) {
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

// Without a CP limit every combination sits at level 51, and 15/15/15 is best.
func TestMasterLeague(t *testing.T) {
	for _, name := range []string{"dragonite", "mewtwo", "chansey", "pikachu"} {
		table := rankTable(testDex(t).byKey[name].stats, leagues[masterLeague].cpCap)
		seen := map[uint16]bool{}
		for i, r := range table {
			if r.Level != maxSearchLevel || r.Rank == 0 || seen[r.Rank] {
				t.Fatalf("%s %d: %+v", name, i, r)
			}
			seen[r.Rank] = true
		}
		if best := table[IVs{15, 15, 15}.index()]; best.Rank != 1 || best.Percent != 100 {
			t.Errorf("%s: 15/15/15 is %+v", name, best)
		}
	}
}

// A species has a table in a league exactly when 15/15/15 at level 50 reaches
// that league's minimum CP.
func TestCutoffsPerLeague(t *testing.T) {
	dex := testDex(t)
	for l, rules := range leagues {
		listed, skipped := 0, 0
		for key, s := range dex.byKey {
			if !s.known {
				continue
			}
			cp, _, _, _ := cpAt(s.stats, IVs{15, 15, 15}, cpmAt(usefulCPLevel))
			if has := s.tables[l] != nil; has != (cp >= rules.minCP) {
				t.Errorf("%s in %s: table %t, CP %d, minimum %d", key, rules.name, has, cp, rules.minCP)
			}
			if s.tables[l] != nil {
				listed++
			} else {
				skipped++
			}
		}
		if listed == 0 || skipped == 0 {
			t.Errorf("%s: %d listed, %d skipped", rules.name, listed, skipped)
		}
		t.Logf("%s: %d species listed (minimum %d CP at level %d)", rules.name, listed, rules.minCP, usefulCPLevel)
	}
}

// Shadow Pokemon pay ceil(1.2 x regular) at every power-up.
func TestXLCandy(t *testing.T) {
	for level, want := range map[float64]int{40: 0, 40.5: 9, 41.5: 27, 50: 272, 51: 272} {
		if got := purifiedXLCandy(level); got != want {
			t.Errorf("purified, level %g: got %d, want %d", level, got, want)
		}
	}
	for level, want := range map[float64][2]int{
		40: {0, 0}, 40.5: {10, 12}, 41.5: {30, 36}, 42: {40, 48}, 44: {88, 108}, 45.5: {133, 162},
		46: {148, 180}, 48: {216, 264}, 50: {296, 360}, 51: {296, 360},
	} {
		if regular, shadow := xlCandy(level); [2]int{regular, shadow} != want {
			t.Errorf("level %g: got %d and %d, want %v", level, regular, shadow, want)
		}
	}
	if regular, shadow := xlCandy(25); regular != 0 || shadow != 0 {
		t.Errorf("below 40: %d and %d", regular, shadow)
	}
}

// /purified ranks the IVs raised by 2 each, up to 15, and says so in the rows.
func TestPurified(t *testing.T) {
	read := IVs{0, 12, 14}
	want := IVs{2, 14, 15}
	var body bytes.Buffer
	if err := png.Encode(&body, screenshot(read)); err != nil {
		t.Fatal(err)
	}
	results, err := testDex(t).Results("Drapion", want)
	if err != nil {
		t.Fatal(err)
	}
	send := func(path string) string {
		req := httptest.NewRequest("POST", path, bytes.NewReader(body.Bytes()))
		req.Header.Set("UUID", testUUID)
		req.Header.Set("Pokemon", "Drapion")
		rec := httptest.NewRecorder()
		(&server{dex: testDex(t), limit: newLimiter(1, 0)}).routes().ServeHTTP(rec, req)
		return rec.Body.String()
	}
	if got := send("/purified"); got != formatPurifiedReply(results, want) || !strings.Contains(got, "2/14/15") {
		t.Errorf("purified: %q", got)
	}
	if got := send("/purified"); strings.Contains(got, "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"26\"") {
		t.Error("the shadow XL candy is shown for a purified Pokémon")
	}
	if got := send("/upload"); !strings.Contains(got, "0/12/14") || strings.Contains(got, "2/14/15") {
		t.Errorf("upload changed: %q", got)
	}
	// An error is the same page as for upload.
	req := httptest.NewRequest("POST", "/purified", bytes.NewReader(body.Bytes()))
	rec := httptest.NewRecorder()
	(&server{dex: testDex(t), limit: newLimiter(1, 0)}).routes().ServeHTTP(rec, req)
	if rec.Body.String() != errorPage(noIDReply) {
		t.Errorf("no ID: %q", rec.Body.String())
	}
}
