package main

// The full page, GET /pokemon, which the Shortcut opens in a web view. Its
// address holds the name and the IVs, so nothing is stored and every change in
// the form is a new page.

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

//go:embed data/lookup.html
var lookupHTML string

// lookupJS reloads the page when a field of the form changes.
//
//go:embed data/lookup.js
var lookupJS string

// pagePolicy lets a page style itself but load or run nothing. The full page
// may also run its one script, named by its hash.
const pagePolicy = "default-src 'none'; style-src 'unsafe-inline'"

var lookupPolicy = func() string {
	sum := sha256.Sum256([]byte(lookupJS))
	return pagePolicy + "; script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}()

// linkVersion is the Shortcut version that can open the full page. Its uploads
// are answered with JSON holding the card and the link.
const linkVersion = "v2"

// discordURL is the invite to the Discord server, the same one the site uses.
const discordURL = "https://discord.gg/j4hGCyx2r6"

const (
	noSuchNameReply  = "No Pokémon by that name. Check the spelling."
	tooManyPagesText = "Too many requests. Wait a moment and try again."
)

// cardHint tells what the two buttons under the card do.
const cardHint = `<p style="font-size:29px;color:#8e8e93;text-align:center;">Done: more options · Cancel: close</p>
`

// cardWithLink is the reply to an upload from a Shortcut of linkVersion.
type cardWithLink struct {
	Card string `json:"card"`
	Link string `json:"link"`
}

// writeCard sends the card and the address of the full page. There is always an
// address, so the Shortcut never has to check: without a name or IVs the page
// has a form to fill in.
func writeCard(w http.ResponseWriter, r *http.Request, card, name string, iv *IVs) {
	query := url.Values{}
	if name != "" {
		query.Set("name", name)
	}
	if iv != nil {
		query.Set("atk", strconv.Itoa(iv.Atk))
		query.Set("def", strconv.Itoa(iv.Def))
		query.Set("sta", strconv.Itoa(iv.Sta))
	}
	// The host is the one the Shortcut used. TLS ends before the request gets
	// here, so the scheme cannot be read from it.
	link := url.URL{Scheme: "https", Host: r.Host, Path: "/pokemon", RawQuery: query.Encode()}
	if end := strings.LastIndex(card, "</body>"); end >= 0 {
		card = card[:end] + cardHint + card[end:]
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	json.NewEncoder(w).Encode(cardWithLink{Card: card, Link: link.String()})
}

type lookupData struct {
	Name    string
	Names   []string // suggestions for the name field
	IVs     []ivField
	Values  []int     // the choices of each IV field
	Ranks   *pageData // nil until a name is given
	Discord string
	Script  template.HTML // added whole, as the template engine would rewrite it
}

type ivField struct {
	Label, Param string
	Value        int
}

// pokemon replies with the ranks of the Pokémon named in the address, and the
// form to change it. It needs no ID and no screenshot.
func (s *server) pokemon(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	// A missing or impossible IV becomes 15.
	read := func(param string) int {
		if v, err := strconv.Atoi(query.Get(param)); err == nil && v >= 0 && v <= 15 {
			return v
		}
		return 15
	}
	iv := IVs{read("atk"), read("def"), read("sta")}
	page := lookupData{
		Name:  strings.TrimSpace(query.Get("name")),
		Names: s.dex.names,
		IVs: []ivField{
			{"Attack", "atk", iv.Atk}, {"Defense", "def", iv.Def}, {"HP", "sta", iv.Sta},
		},
		Values:  []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15},
		Discord: discordURL,
		Script:  template.HTML("<script>" + lookupJS + "</script>\n"),
	}

	if ok, _ := s.pageIPLimit.allow(clientIP(r)); !ok {
		page.Ranks = &pageData{Message: tooManyPagesText}
	} else if page.Name != "" {
		var results []Result
		err := errUnknownSpecies
		if len(page.Name) <= maxNameBytes {
			results, err = s.dex.Results(page.Name, iv)
		}
		switch {
		case errors.Is(err, errUnknownSpecies):
			page.Ranks = &pageData{Message: noSuchNameReply}
		case err != nil:
			page.Ranks = &pageData{Message: failureReply(err)}
		default:
			page.Name = s.dex.displayName(page.Name)
			ranks := buildPage(results, iv)
			page.Ranks = &ranks
		}
	}
	writePage(w, render("lookup", page), lookupPolicy)
}

// writePage sends an HTML page under a Content-Security-Policy.
func writePage(w http.ResponseWriter, page, policy string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", policy)
	io.WriteString(w, page)
}
