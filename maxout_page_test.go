package main

import (
	"bytes"
	"errors"
	"image/png"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"
)

func TestThousands(t *testing.T) {
	for n, want := range map[int]string{0: "0", 80: "80", 999: "999", 1000: "1,000", 157000: "157,000", 1234567: "1,234,567"} {
		if got := thousands(n); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}

func TestLevelList(t *testing.T) {
	for want, levels := range map[string][]float64{"1": {1}, "1 or 1.5": {1, 1.5}, "1, 1.5 or 2": {1, 1.5, 2}} {
		if got := levelList(levels); got != want {
			t.Errorf("%v: %q, want %q", levels, got, want)
		}
	}
}

// The page for the example the mock was made from.
func TestMaxOutPage(t *testing.T) {
	iv := IVs{2, 15, 14}
	res, err := testDex(t).MaxOut("Charmeleon", iv, 1132)
	if err != nil {
		t.Fatal(err)
	}
	page := maxOutReply(res, iv, 1132)
	for _, want := range []string{
		"Charmeleon · 2/15/14 · CP 1132 · Lv 26",
		"GREAT LEAGUE · 1500", "ULTRA LEAGUE · 2500", "MASTER LEAGUE · NO LIMIT",
		"CP 1491 · Lv 38.5", "Lv 26 → 38.5 · CP 1132 → 1491",
		">157,000<", ">172<",
		"Evolving takes it to CP 2024 at Lv 26, over the Great League cap of 1500.",
		"100 candy", ">84,000<", ">180<", // Ultra Charizard: 100 + 80
		">436,000<", `<span class="v">296</span>`, ">314<", `<span class="xlbadge">XL</span>`,
		"CP 3117 · Lv 51", "Tap a name to open it on PvPoke.",
		`<a href="https://pvpoke.com/rankings/all/1500/overall/charmeleon/">Charmeleon</a>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(page, "Level could be") {
		t.Error("a level note without a second level")
	}
	// Only the Master card needs XL candy.
	if n := strings.Count(page, "xlbadge\">"); n != 1 {
		t.Errorf("%d XL badges", n)
	}
}

func TestMaxOutPageStates(t *testing.T) {
	iv := IVs{2, 15, 14}
	dex := testDex(t)

	// At the best level already: no costs, only a line.
	res, err := dex.MaxOut("Charmeleon", iv, 1491)
	if err != nil {
		t.Fatal(err)
	}
	card := cardFor(entryOf(t, res, greatLeague, "Charmeleon"))
	if len(card.Rows) != 0 || len(card.Lines) != 1 || card.Lines[0].Text != "Already at its best level for Great League." || !card.Lines[0].Plain {
		t.Errorf("there: %+v", card)
	}
	// An evolution that is at its best level still has to be evolved.
	level := 19.0
	cp := cpOf(t, "Charmeleon", iv, level)
	if res, err = dex.MaxOut("Charmeleon", iv, cp); err != nil {
		t.Fatal(err)
	}
	for _, e := range res.Leagues[ultraLeague] {
		if e.Name == "Charizard" && e.Kind == kindThere {
			t.Errorf("Charizard at Lv 19 is not at its best Ultra level: %+v", e)
		}
	}

	// A line in yellow when over the cap, grey when blocked.
	over := cardFor(MaxOutEntry{Name: "X", Kind: kindOver, Line: "over", Level: 26})
	blocked := cardFor(MaxOutEntry{Name: "X", Kind: kindBlocked, Line: "no", Level: 26})
	if len(over.Lines) != 1 || over.Lines[0].Plain || len(blocked.Lines) != 1 || !blocked.Lines[0].Plain {
		t.Errorf("over %+v, blocked %+v", over, blocked)
	}
	if over.Goal != "" || blocked.Goal != "" || over.XL || blocked.XL {
		t.Error("a card without a goal has one")
	}

	// An evolution at its best level: the evolve row and a plain note.
	evolved := cardFor(MaxOutEntry{Name: "Charizard", Kind: kindThere, Evolves: true, Evolve: 100, CPNow: 1479, CPGoal: 1479, Target: 19, Level: 19})
	if evolved.Change != "Lv 19 · CP 1479" || len(evolved.Rows) != 1 || evolved.Rows[0].Value != "100 candy" ||
		len(evolved.Lines) != 1 || evolved.Lines[0].Text != "No power-ups needed." {
		t.Errorf("evolved: %+v", evolved)
	}
	// Level 50 to 51 costs nothing.
	free := cardFor(MaxOutEntry{Name: "Charizard", Kind: kindCosts, CPNow: 3000, CPGoal: 3050, Target: 51, Level: 50})
	if len(free.Rows) != 0 || len(free.Lines) != 1 || free.Lines[0].Text != "Lv 50 to 51 is free." {
		t.Errorf("free: %+v", free)
	}
	// No XL row or candy row where they would be 0: Lv 40 to 51 is only XL.
	xl := cardFor(MaxOutEntry{Name: "Charizard", Kind: kindCosts, Cost: PowerUp{Stardust: 100, XL: 5}, Target: 51, Level: 40})
	if len(xl.Rows) != 2 || xl.Rows[1].Label != "XL candy" {
		t.Errorf("xl: %+v", xl.Rows)
	}
}

func TestMaxOutPageAmbiguousLevel(t *testing.T) {
	res := &MaxOutResult{Name: "Shedinja", Level: 1, OtherLevels: []float64{1.5, 2}}
	res.Leagues[greatLeague] = []MaxOutEntry{{Name: "Shedinja", Kind: kindBlocked, Line: "x"}}
	page := maxOutReply(res, IVs{}, 10)
	if !strings.Contains(page, "Level could be 1, 1.5 or 2.") {
		t.Errorf("no level note: %s", page)
	}
}

func TestMaxOutPageIsSafe(t *testing.T) {
	res := &MaxOutResult{Name: "<script>alert(1)</script>", Level: 20}
	res.Leagues[greatLeague] = []MaxOutEntry{{Name: "<img src=x>", Kind: kindOver, Line: `<b onclick="x">`}}
	page := maxOutReply(res, IVs{}, 100)
	for _, bad := range []string{"<script>", "<img", "<b onclick"} {
		if strings.Contains(page, bad) {
			t.Errorf("unescaped %q", bad)
		}
	}
	// A page with no Pokémon in any league is one message.
	empty := maxOutReply(&MaxOutResult{Name: "Magikarp", Level: 20}, IVs{}, 100)
	if !strings.Contains(empty, nothingReply) || strings.Contains(empty, "LEAGUE") {
		t.Errorf("empty page: %s", empty)
	}
}

func maxoutRequest(t *testing.T, iv IVs, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	return maxoutRequestTo(t, &server{dex: testDex(t), limit: newLimiter(1, 0)}, iv, headers)
}

func maxoutRequestTo(t *testing.T, s *server, iv IVs, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	if err := png.Encode(&body, screenshot(iv)); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/maxout", &body)
	req.Header.Set("UUID", testUUID)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	return rec
}

func TestMaxOutEndpoint(t *testing.T) {
	iv := IVs{2, 15, 14}
	res, err := testDex(t).MaxOut("Charmeleon", iv, 1132)
	if err != nil {
		t.Fatal(err)
	}
	mismatch := errorPage(failureReply(cpMismatchError{"Charmeleon"}))
	for name, c := range map[string]struct {
		headers map[string]string
		want    string
	}{
		"ok":            {map[string]string{"Pokemon": "Charmeleon", "CP": "1132"}, maxOutReply(res, iv, 1132)},
		"spaces":        {map[string]string{"Pokemon": "Charmeleon", "CP": " 1132 "}, maxOutReply(res, iv, 1132)},
		"no CP":         {map[string]string{"Pokemon": "Charmeleon"}, errorPage(noCPReply)},
		"letters":       {map[string]string{"Pokemon": "Charmeleon", "CP": "abc"}, errorPage(badCPReply)},
		"too big":       {map[string]string{"Pokemon": "Charmeleon", "CP": "10000"}, errorPage(badCPReply)},
		"wrong CP":      {map[string]string{"Pokemon": "Charmeleon", "CP": "1133"}, mismatch},
		"no name":       {map[string]string{"CP": "1132"}, errorPage(noNameReply)},
		"unknown":       {map[string]string{"Pokemon": "is", "CP": "1132"}, errorPage(unknownReply)},
		"CP not needed": {map[string]string{"Pokemon": "Charmeleon", "CP": "1132", "Name": "x"}, maxOutReply(res, iv, 1132)},
	} {
		rec := maxoutRequest(t, iv, c.headers)
		if rec.Code != 200 || rec.Body.String() != c.want {
			t.Errorf("%s: got %d %q", name, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
			t.Errorf("%s: Content-Type %q", name, got)
		}
	}
	if !strings.Contains(mismatch, "That CP doesn’t match these IVs for Charmeleon. Check the CP you typed.") {
		t.Errorf("mismatch page: %s", mismatch)
	}
}

// /upload does not need a CP, and a CP header does not change it.
func TestUploadIgnoresCP(t *testing.T) {
	var body bytes.Buffer
	if err := png.Encode(&body, screenshot(IVs{0, 12, 5})); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/upload", &body)
	req.Header.Set("UUID", testUUID)
	req.Header.Set("Pokemon", "Drapion")
	req.Header.Set("CP", "nonsense")
	rec := httptest.NewRecorder()
	(&server{dex: testDex(t), limit: newLimiter(1, 0)}).routes().ServeHTTP(rec, req)
	if want := formatReply([]Result{drapion(t)}, IVs{0, 12, 5}); rec.Body.String() != want {
		t.Errorf("got %q", rec.Body.String())
	}
}

// /maxout has limits of its own: uploads do not use them up, nor the reverse.
func TestMaxOutRateLimits(t *testing.T) {
	iv := IVs{2, 15, 14}
	db := &fakeDB{users: map[uuid.UUID]bool{uuid.MustParse(testUUID): true}}
	now := time.Now()
	limiter := func(n int) *rateLimiter {
		l := newRateLimiter(n, time.Minute)
		l.now = func() time.Time { return now }
		return l
	}
	s := &server{
		dex: testDex(t), limit: newLimiter(1, 0), ids: newIDRegistry(db),
		uploadIPLimit: limiter(100), uploadIDLimit: limiter(1),
		maxoutIPLimit: limiter(100), maxoutIDLimit: limiter(2),
	}
	headers := map[string]string{"Pokemon": "Charmeleon", "CP": "1132"}
	res, err := s.dex.MaxOut("Charmeleon", iv, 1132)
	if err != nil {
		t.Fatal(err)
	}
	ok, limited := maxOutReply(res, iv, 1132), errorPage(tooFastReply)
	for i, want := range []string{ok, ok, limited} {
		if got := maxoutRequestTo(t, s, iv, headers).Body.String(); got != want {
			t.Errorf("request %d: got a different page:\n%s", i+1, got)
		}
	}
	// The upload bucket for the same ID is untouched.
	var body bytes.Buffer
	if err := png.Encode(&body, screenshot(iv)); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/upload", &body)
	req.Header.Set("UUID", testUUID)
	req.Header.Set("Pokemon", "Charmeleon")
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "too fast") {
		t.Error("the upload was limited by /maxout requests")
	}
}

func TestMaxOutFailureKinds(t *testing.T) {
	for want, err := range map[string]error{
		"no_cp": errNoCP, "bad_cp": errBadCP, "cp_mismatch": cpMismatchError{"Charmeleon"},
	} {
		if got := errorKind(err); got != want {
			t.Errorf("%v: kind %q, want %q", err, got, want)
		}
		if got := errorKind(errors.Join(err)); got != want {
			t.Errorf("wrapped %v: kind %q", err, got)
		}
	}
}
