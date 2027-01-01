package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestLookupPage(t *testing.T) {
	s := &server{dex: testDex(t)}
	get := func(query string) string {
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, httptest.NewRequest("GET", "/pokemon"+query, nil))
		if rec.Code != 200 || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
			t.Fatalf("%s: status %d, type %q", query, rec.Code, rec.Header().Get("Content-Type"))
		}
		return rec.Body.String()
	}
	for query, wants := range map[string][]string{
		"": {"<title>Pogocalc</title>", "to see its ranks", "not affiliated with", `name="name"`, `<option value="Drapion">`, discordURL},
		"?name=drapion&atk=0&def=12&sta=5": {
			"<title>Drapion · Pogocalc</title>", `value="Drapion"`, "0/12/5", "<h2>Great League<span>CP 1500</span></h2>", `<h2 class="none">Master League<span>No relevant Pokémon</span></h2>`,
			`name="def"><option>0</option>`, `<option selected>12</option>`,
		},
		"?name=Drapion&atk=99&def=x": {"15/15/15"},
		"?name=is":                   {noSuchNameReply},
	} {
		body := get(query)
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("%q: no %q", query, want)
			}
		}
	}
	if body := get(""); strings.Contains(body, "<h2>") {
		t.Error("ranks without a name")
	}
	if body := get("?name=" + url.QueryEscape(`"><script>alert(1)</script>`)); strings.Contains(body, "<script>alert") {
		t.Error("the name is not escaped")
	}

	// The policy must name the script exactly as the page holds it.
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, httptest.NewRequest("GET", "/pokemon", nil))
	_, script, _ := strings.Cut(rec.Body.String(), "<script>")
	script, _, _ = strings.Cut(script, "</script>")
	sum := sha256.Sum256([]byte(script))
	want := "script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'; connect-src 'self'"
	if policy := rec.Header().Get("Content-Security-Policy"); script == "" || !strings.Contains(policy, want) {
		t.Errorf("policy %q does not allow the script, want %q", policy, want)
	}

	s.pageIPLimit = newRateLimiter(1, time.Minute)
	get("?name=Drapion")
	if body := get("?name=Drapion"); !strings.Contains(body, tooManyPagesText) || strings.Contains(body, "<h2>") {
		t.Error("not limited")
	}
}

// A new Shortcut gets the card and the link to the full page, and every name it
// cannot use still gets a link with the IVs.
func TestUploadWithLink(t *testing.T) {
	var shot bytes.Buffer
	if err := png.Encode(&shot, screenshot(IVs{0, 12, 5})); err != nil {
		t.Fatal(err)
	}
	s := &server{dex: testDex(t), limit: newLimiter(1, 0)}
	const link = "https://example.com/pokemon?atk=0&def=12"
	for _, c := range []struct{ name, body, page, link string }{
		{"Drapion", shot.String(), formatCard([]Result{drapion(t)}, IVs{0, 12, 5}), link + "&name=Drapion&sta=5"},
		{"is", shot.String(), errorPage(unknownReply), link + "&name=is&sta=5"},
		{"", shot.String(), errorPage(noNameReply), link + "&sta=5"},
		{"Drapion", "not an image", errorPage(imageReply), "https://example.com/pokemon?name=Drapion"},
		{"", "not an image", errorPage(noNameReply), "https://example.com/pokemon"},
	} {
		req := httptest.NewRequest("POST", "/upload", strings.NewReader(c.body))
		req.Header.Set("Pokemon", c.name)
		req.Header.Set("UUID", testUUID)
		req.Header.Set("Version", "v2")
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		var got cardWithLink
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("%q: %v", c.name, err)
		}
		if got.Link != c.link {
			t.Errorf("%q: link %q, want %q", c.name, got.Link, c.link)
		}
		if !strings.Contains(got.Card, cardHint) || strings.Replace(got.Card, cardHint, "", 1) != c.page {
			t.Errorf("%q: card %q", c.name, got.Card)
		}
	}
}

func TestLookupShadow(t *testing.T) {
	s := &server{dex: testDex(t)}
	get := func(query string) string {
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, httptest.NewRequest("GET", "/pokemon"+query, nil))
		return rec.Body.String()
	}
	const (
		// Without a choice they are there, but hidden.
		choice = `<div class="toggles">`
		purify = `<label class="purify">`
		back   = `name="purified" value="1" checked`
		page   = "/overall/charizard/"
		shadow = "/overall/charizard_shadow/"
		mega   = "Mega Charizard"
	)
	for _, c := range []struct {
		query       string
		has, hasNot []string
	}{
		{"", nil, []string{choice}},
		{"?name=Charmander&atk=0&def=13&sta=14", []string{choice, page, mega, "0/13/14"}, []string{shadow, purify}},
		{"?name=Charmander&atk=0&def=13&sta=14&mode=shadow", []string{choice, purify, shadow, "0/13/14"}, []string{page, mega, back}},
		{"?name=Charmander&atk=0&def=13&sta=14&mode=shadow&purified=1", []string{back, page, mega, "2/15/15", `<option selected>13</option>`}, []string{shadow}},
		// Only a shadow can be purified.
		{"?name=Charmander&atk=0&def=13&sta=14&mode=regular&purified=1", []string{"0/13/14"}, []string{back, "2/15/15"}},
		// No shadow to choose.
		{"?name=Smeargle&mode=shadow&purified=1", nil, []string{choice, purify, back}},
	} {
		body := get(c.query)
		for _, want := range c.has {
			if !strings.Contains(body, want) {
				t.Errorf("%s: no %q", c.query, want)
			}
		}
		for _, unwanted := range c.hasNot {
			if strings.Contains(body, unwanted) {
				t.Errorf("%s: has %q", c.query, unwanted)
			}
		}
	}
}

// Each variant shows its own XL candy.
func TestVariantCandy(t *testing.T) {
	results, err := testDex(t).Results("Drapion", IVs{15, 15, 15})
	if err != nil {
		t.Fatal(err)
	}
	row := func(shadow, purified bool) (rowView, pageData) {
		page := variantPage(results, IVs{15, 15, 15}, shadow, purified)
		return page.Leagues[ultraLeague].Rows[0], page
	}
	regular, page := row(false, false)
	if !regular.XL || !page.NoShadow || page.ShadowOnly {
		t.Errorf("regular: %+v", regular)
	}
	if _, page := row(true, false); !page.ShadowOnly {
		t.Error("shadow shows the regular candy")
	}
	if purified, page := row(true, true); page.ShadowOnly || !page.NoShadow || purified.Candy >= regular.Candy {
		t.Errorf("purified: %d XL, regular %d", purified.Candy, regular.Candy)
	}
}

func TestLookupForms(t *testing.T) {
	s := &server{dex: testDex(t)}
	// The names on the cards, and the labels of the form buttons.
	get := func(query string) (cards, buttons []string) {
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, httptest.NewRequest("GET", "/pokemon?"+query, nil))
		for _, m := range regexp.MustCompile(`class="name">([^<]+)</span>`).FindAllStringSubmatch(rec.Body.String(), -1) {
			if !slices.Contains(cards, m[1]) {
				cards = append(cards, m[1])
			}
		}
		for _, m := range regexp.MustCompile(`<option value="[^"]*"(?: selected)?>([^<]+)</option>`).FindAllStringSubmatch(rec.Body.String(), -1) {
			buttons = append(buttons, m[1])
		}
		return
	}
	all := []string{"All forms", "Normal", "Alola"}
	for _, c := range []struct {
		query          string
		cards, buttons []string
	}{
		{"name=Marowak", []string{"Marowak", "Marowak (Alola)"}, all},
		{"name=Marowak&form=all", []string{"Marowak", "Marowak (Alola)"}, all},
		{"name=Marowak&form=Alola", []string{"Marowak (Alola)"}, all},
		{"name=Marowak&form=Normal", []string{"Marowak"}, all},
		{"name=Marowak&form=Galar", []string{"Marowak", "Marowak (Alola)"}, all},
		// The evolutions follow the form.
		{"name=Meowth&form=Galar", []string{"Perrserker"}, []string{"All forms", "Normal", "Alola", "Galar"}},
		{"name=Giratina&form=Altered", []string{"Giratina"}, []string{"All forms", "Altered", "Origin"}},
	} {
		cards, buttons := get(c.query)
		if !slices.Equal(cards, c.cards) || !slices.Equal(buttons, c.buttons) {
			t.Errorf("%s: cards %q and buttons %q, want %q and %q", c.query, cards, buttons, c.cards, c.buttons)
		}
	}
	for _, name := range []string{"Cubone", "Drapion", "Nidoran"} {
		if _, buttons := get("name=" + name); buttons != nil {
			t.Errorf("%s: buttons %q", name, buttons)
		}
	}
}

// Two forms with one label could not be told apart in the address.
func TestFormLabels(t *testing.T) {
	dex := testDex(t)
	for _, name := range dex.names {
		seen := map[string]bool{allForms: true}
		for _, f := range dex.formsToChoose(name) {
			if label := formLabel(f); seen[label] {
				t.Errorf("%s: two forms labeled %q", name, label)
			} else {
				seen[label] = true
			}
		}
	}
}

// Every card opens to its PvPoke link. The quick card has its own layout.
func TestCardsOpen(t *testing.T) {
	s := &server{dex: testDex(t)}
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, httptest.NewRequest("GET", "/pokemon?name=Charmander", nil))
	body := rec.Body.String()
	cards := strings.Count(body, `<details class="mon"`)
	links := strings.Count(body, "Open in PvPoke<")
	if cards == 0 || links != cards || strings.Contains(body, "<table") {
		t.Errorf("%d cards, %d links", cards, links)
	}
}

func TestRates(t *testing.T) {
	for _, c := range []struct {
		rate costRate
		want PowerUp
	}{
		{regularRate, PowerUp{5000, 4, 0}},
		{shadowRate, PowerUp{6000, 6, 0}},
		{purifiedRate, PowerUp{4500, 4, 0}},
	} {
		if got := c.rate.powerUp(20, 21); got != c.want {
			t.Errorf("%+v: got %+v, want %+v", c.rate, got, c.want)
		}
	}
	// The XL candy agrees with what the cards show.
	regular, shadow := xlCandy(50)
	for rate, want := range map[costRate]int{regularRate: regular, shadowRate: shadow, purifiedRate: purifiedXLCandy(50)} {
		if got := rate.powerUp(40, 50).XL; got != want {
			t.Errorf("%+v: %d XL, want %d", rate, got, want)
		}
	}
	// The regular rate is what /maxout has always charged.
	if got, want := regularRate.powerUp(1, 51), powerUpCost(1, 51); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestLookupCosts(t *testing.T) {
	s := &server{dex: testDex(t)}
	get := func(query string) string {
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, httptest.NewRequest("GET", "/pokemon?"+query, nil))
		return rec.Body.String()
	}
	// Charmeleon 2/15/14 at CP 1132 is Lv 26.
	const charmeleon = "name=Charmeleon&atk=2&def=15&sta=14"
	line := func(label, value string) string { return "<b>" + value + "</b><span>" + label + "</span>" }
	res, err := testDex(t).MaxOut("Charmeleon", IVs{2, 15, 14}, 1132)
	if err != nil {
		t.Fatal(err)
	}
	first := res.Leagues[greatLeague][0]
	for query, wants := range map[string][]string{
		charmeleon:                          {enterCPReply},
		charmeleon + "&cp=1132":             {"<small>Lv 26</small>", line("Stardust", thousands(first.Cost.Stardust))},
		charmeleon + "&cp=1132&mode=shadow": {line("Stardust", thousands(shadowRate.powerUp(first.Level, first.Target).Stardust))},
		charmeleon + "&cp=1133":             {"No level gives CP 1133 for Charmeleon", checkCPReply},
		charmeleon + "&cp=abc":              {"Type the CP as a number"},
		"name=Charmander&atk=0&def=0&sta=0&cp=10&mode=shadow&purified=1": {"Purifying raises it to Lv 25.", "<span>22 to evolve</span>"},
	} {
		body := get(query)
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("%s: no %q", query, want)
			}
		}
	}
	// A Mega is powered up to the level where it fits, after the same evolving.
	full, err := maxOut(testDex(t).findForms("Charmeleon"), "Charmeleon", IVs{2, 15, 14}, IVs{2, 15, 14}, 1132, regularRate, true)
	if err != nil {
		t.Fatal(err)
	}
	megas := 0
	for _, e := range full.Leagues[masterLeague] {
		if !strings.HasPrefix(e.Name, "Mega ") {
			continue
		}
		megas++
		if e.Kind != kindCosts || e.Evolve != 100 || e.Cost != powerUpCost(e.Level, e.Target) {
			t.Errorf("%s: %+v", e.Name, e)
		}
	}
	if megas != 2 {
		t.Errorf("%d Mega Charizard", megas)
	}
	// Every card has its cost, the Mega cards too.
	for i, card := range strings.Split(get(charmeleon+"&cp=1132"), `<details class="mon"`)[1:] {
		card, _, _ = strings.Cut(card, "</details>")
		if !strings.Contains(card, "<span>Stardust</span>") && !strings.Contains(card, "over the") && !strings.Contains(card, "Already at its best") {
			t.Errorf("card %d has no cost: %s", i, card)
		}
	}
	// Purifying a low level Pokemon can take it past a league.
	snorlax := testDex(t).findForms("Snorlax")[0]
	cp, _, _, _ := cpAt(snorlax.stats, IVs{13, 13, 13}, cpmAt(10))
	body := get(fmt.Sprintf("name=Snorlax&atk=13&def=13&sta=13&cp=%d&mode=shadow&purified=1", cp))
	if !strings.Contains(body, "Purifying takes it to CP") {
		t.Error("no word of the cap")
	}
}

func TestNameTags(t *testing.T) {
	for _, c := range []struct {
		name        string
		league      int
		rank        uint16
		short, long string
	}{
		{"Swampert", greatLeague, 2, "ⒼSwam#2", "Swampert#2"},
		{"Swampert", masterLeague, 4096, "ⓂSwam#4096", "Swamper#4096"},
		{"Marowak (Alola)", ultraLeague, 27, "ⓊMaro#27", "Marowak#27"},
		{"Mew", greatLeague, 1, "ⒼMew#1", "Mew#1"},
		{"Mr. Mime", greatLeague, 12, "ⒼMrMi#12", "Mr. Mime#12"},
		{"Iron Treads", greatLeague, 4096, "ⒼIron#4096", "Iron Tr#4096"},
		{"Nidoran♀", greatLeague, 5, "ⒼNido#5", "Nidoran♀#5"},
	} {
		if got := nameTags(c.name, c.league, c.rank); !slices.Equal(got, []string{c.short, c.long}) {
			t.Errorf("%s: got %q", c.name, got)
		}
	}
	// Every nickname fits in the game.
	for _, name := range testDex(t).names {
		for _, tag := range nameTags(name, greatLeague, 4096) {
			if utf8.RuneCountInString(tag) > maxNickname {
				t.Errorf("%q is too long", tag)
			}
		}
	}
}

// Cards have copy buttons, except those of Mega forms.
func TestCopyButtons(t *testing.T) {
	s := &server{dex: testDex(t)}
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, httptest.NewRequest("GET", "/pokemon?name=Charmander", nil))
	for _, card := range strings.Split(rec.Body.String(), `<details class="mon"`)[1:] {
		card, _, _ = strings.Cut(card, "</details>")
		want := 2
		if strings.Contains(card, `class="name">Mega `) {
			want = 0
		}
		if got := strings.Count(card, `class="copy"`); got != want {
			t.Errorf("%d buttons, want %d: %s", got, want, card)
		}
	}
}

// Opening the page and changing a field are saved as such, without the address
// or an ID. A page without a name and one over the limit are not saved.
func TestPageViews(t *testing.T) {
	t.Setenv("TRUSTED_COUNTRY_HEADER", "CF-IPCountry")
	s := &server{dex: testDex(t), store: &Store{queue: make(chan row, 10)}}
	get := func(query, changed string) {
		req := httptest.NewRequest("GET", "/pokemon"+query, nil)
		req.Header.Set("CF-IPCountry", "SE")
		if changed != "" {
			req.Header.Set("Changed", changed)
		}
		s.routes().ServeHTTP(httptest.NewRecorder(), req)
	}
	for _, c := range []struct {
		query, changed string
		want           PageView
	}{
		{"?name=drapion&atk=0", "", PageView{Pokemon: "Drapion", Found: true}},
		{"?name=drapion&atk=1", "atk", PageView{Change: "iv", Pokemon: "Drapion", Found: true}},
		{"?name=Charmander&mode=shadow", "mode", PageView{Change: "shadow", Pokemon: "Charmander", Found: true, Shadow: true}},
		{"?name=Charmander&mode=shadow&purified=1&cp=300", "cp", PageView{Change: "cp", Pokemon: "Charmander", Found: true, Shadow: true, Purified: true, CP: true}},
		{"?name=Marowak&form=Alola", "form", PageView{Change: "form", Pokemon: "Marowak", Found: true, Form: true}},
		{"?name=Marowak&form=Galar", "nonsense", PageView{Change: "other", Pokemon: "Marowak", Found: true}},
		{"?name=drapoin", "name", PageView{Change: "name", Pokemon: "drapoin"}},
		{"?name=" + strings.Repeat("x", 5000), "", PageView{Pokemon: strings.Repeat("x", maxNameBytes)}},
	} {
		get(c.query, c.changed)
		if len(s.store.queue) != 1 {
			t.Fatalf("%.40s: %d rows", c.query, len(s.store.queue))
		}
		c.want.Country = "SE"
		got, want := <-s.store.queue, c.want.values()
		// All but the time and the duration.
		if last := len(want) - 1; got.insert != insertPageView || !slices.Equal(got.values[1:last], want[1:last]) {
			t.Errorf("%.40s: got %v, want %v", c.query, got.values, want)
		}
	}
	get("", "")
	s.pageIPLimit = newRateLimiter(1, time.Minute)
	get("?name=Drapion", "")
	get("?name=Drapion", "")
	if n := len(s.store.queue); n != 1 {
		t.Errorf("%d rows, want only the one within the limit", n)
	}
}
