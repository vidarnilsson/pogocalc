package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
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
		"": {`name="name"`, `<option value="Drapion">`, discordURL},
		"?name=drapion&atk=0&def=12&sta=5": {
			`value="Drapion"`, "0/12/5", "GREAT LEAGUE",
			`<select name="def"><option>0</option>`, `<option selected>12</option>`,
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
	if body := get(""); strings.Contains(body, "LEAGUE") {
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
	want := "script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	if policy := rec.Header().Get("Content-Security-Policy"); script == "" || !strings.Contains(policy, want) {
		t.Errorf("policy %q does not allow the script, want %q", policy, want)
	}

	s.pageIPLimit = newRateLimiter(1, time.Minute)
	get("?name=Drapion")
	if body := get("?name=Drapion"); !strings.Contains(body, tooManyPagesText) || strings.Contains(body, "LEAGUE") {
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
		{"Drapion", shot.String(), formatReply([]Result{drapion(t)}, IVs{0, 12, 5}), link + "&name=Drapion&sta=5"},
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
