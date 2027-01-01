package main

// The full page, GET /pokemon, which the Shortcut opens in a web view. Its
// address holds the name and the IVs, so nothing is stored. Every change in the
// form fetches the page for its new address.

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
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed data/lookup.html
var lookupHTML string

// lookupJS updates the page when a field of the form changes, and copies the
// nicknames.
//
//go:embed data/lookup.js
var lookupJS string

// pagePolicy lets a page style itself but load or run nothing. The full page
// may also run its one script, named by its hash, which fetches from this server.
const pagePolicy = "default-src 'none'; style-src 'unsafe-inline'"

var lookupPolicy = func() string {
	sum := sha256.Sum256([]byte(lookupJS))
	return pagePolicy + "; script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'; connect-src 'self'"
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
	Title   string // of the browser tab
	Name    string
	Names   []string // suggestions for the name field
	IVs     []ivField
	CP      string    // as typed
	CPLevel string    // the level it means, if there is just one
	CPNote  string    // what is wrong with it, or the levels it could mean
	Warning bool      // CPNote says something is wrong
	Values  []int     // the choices of each IV field
	Ranks   *pageData // nil until a name is given
	Discord string

	Forms            []formChoice  // empty for a species with one form
	HasShadow        bool          // offer the choice of Regular or Shadow
	Shadow, Purified bool          // Purified is only chosen from Shadow
	Script           template.HTML // added whole, as the template engine would rewrite it
}

type formChoice struct {
	Value, Label string
	Chosen       bool
}

// allForms is the choice that lists every form, which is where the page starts.
const allForms = "all"

type ivField struct {
	Label, Param string
	Value        int
}

// changeHeader names the field that was changed, when the request comes from the
// script of the page. Without it the page was opened.
const changeHeader = "Changed"

// changedField is what page_views calls the field of the form, or "" for a page
// that was opened.
func changedField(r *http.Request) string {
	switch field := r.Header.Get(changeHeader); field {
	case "", "name", "form", "cp", "purified":
		return field
	case "atk", "def", "sta":
		return "iv"
	case "mode":
		return "shadow"
	}
	return "other"
}

// pokemon replies with the ranks of the Pokémon named in the address, and the
// form to change it. It needs no ID and no screenshot.
func (s *server) pokemon(w http.ResponseWriter, r *http.Request) {
	view := PageView{At: time.Now(), Change: changedField(r), Country: clientCountry(r)}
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
		CP:    strings.TrimSpace(query.Get("cp")),
		Names: s.dex.names,
		IVs: []ivField{
			{"Atk", "atk", iv.Atk}, {"Def", "def", iv.Def}, {"HP", "sta", iv.Sta},
		},
		Values:  []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15},
		Discord: discordURL,
		Script:  template.HTML("<script>" + lookupJS + "</script>\n"),
	}

	allowed, _ := s.pageIPLimit.allow(clientIP(r))
	if !allowed {
		page.Ranks = &pageData{Message: tooManyPagesText}
	} else if page.Name != "" {
		var line []*species // the forms to rank
		if len(page.Name) <= maxNameBytes {
			line = s.dex.findForms(page.Name)
		}
		if forms := s.dex.formsToChoose(page.Name); forms != nil {
			page.Forms = []formChoice{{Value: allForms, Label: "All forms", Chosen: true}}
			for _, f := range forms {
				label := formLabel(f)
				choice := formChoice{Value: label, Label: label, Chosen: label == query.Get("form")}
				if choice.Chosen {
					line, page.Forms[0].Chosen = []*species{f}, false
					view.Form = true
				}
				page.Forms = append(page.Forms, choice)
			}
		}
		page.HasShadow = hasShadow(line)
		page.Shadow = page.HasShadow && query.Get("mode") == "shadow"
		page.Purified = page.Shadow && query.Get("purified") == "1"
		now, rate := iv, regularRate
		if page.Shadow {
			rate = shadowRate
		}
		// The fields keep the IVs from before purifying, so that going back
		// and forth does not raise them again.
		if page.Purified {
			rate = purifiedRate
			iv = IVs{min(iv.Atk+purifiedBonus, 15), min(iv.Def+purifiedBonus, 15), min(iv.Sta+purifiedBonus, 15)}
		}
		view.Found = line != nil
		var results []Result
		err := errUnknownSpecies
		if line != nil {
			results, err = rank(line, iv)
		}
		switch {
		case errors.Is(err, errUnknownSpecies):
			page.Ranks = &pageData{Message: noSuchNameReply}
		case err != nil:
			page.Ranks = &pageData{Message: failureReply(err)}
		default:
			page.Name = s.dex.displayName(page.Name)
			ranks := variantPage(results, iv, page.Shadow, page.Purified)
			// variantPage has dropped the Megas of a shadow from its cards.
			if page.Shadow && !page.Purified {
				results = slices.DeleteFunc(results, func(r Result) bool { return r.MegaID != "" })
			}
			page.CPLevel, page.CPNote, page.Warning = addCosts(&ranks, results, line, page.Name, page.CP, now, iv, rate)
			page.Ranks = &ranks
		}
	}
	page.Title = "Pogocalc"
	if page.Name != "" {
		page.Title = page.Name + " · Pogocalc"
	}
	html := render("lookup", page)
	// Like uploads, a flood must not become a flood of writes.
	if allowed && page.Name != "" {
		view.Pokemon = page.Name[:min(len(page.Name), maxNameBytes)]
		view.Shadow, view.Purified, view.CP = page.Shadow, page.Purified, page.CP != ""
		view.Duration = time.Since(view.At)
		s.store.RecordView(view)
	}
	writePage(w, html, lookupPolicy)
}

// variantPage is buildPage for one variant of the Pokemon: regular, shadow or
// purified. It shows the XL candy and the PvPoke page of that variant.
func variantPage(results []Result, iv IVs, shadow, purified bool) pageData {
	// Once purified it is no longer a shadow.
	shadow = shadow && !purified
	if shadow {
		// A shadow Pokemon cannot Mega Evolve.
		results = slices.DeleteFunc(slices.Clone(results), func(r Result) bool { return r.MegaID != "" })
	}
	page := buildPage(results, iv)
	page.NoShadow, page.ShadowOnly = !shadow, shadow
	for _, league := range page.Leagues {
		for i := range league.Rows {
			row := &league.Rows[i]
			switch {
			case purified:
				row.Candy = row.Purified
			case shadow && row.ShadowLink != "":
				row.Link = row.ShadowLink
			}
		}
	}
	return page
}

// hasShadow tells whether any of the forms, or anything they evolve into, has a
// shadow that PvPoke lists.
func hasShadow(forms []*species) bool {
	queue := slices.Clone(forms)
	for i := 0; i < len(queue); i++ {
		s := queue[i]
		queue = append(queue, s.evolutions...)
		if s.entry != "" && pvpokeIDs[pvpokeID(s.entry)+"_shadow"] {
			return true
		}
	}
	return false
}

// writePage sends an HTML page under a Content-Security-Policy.
func writePage(w http.ResponseWriter, page, policy string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", policy)
	io.WriteString(w, page)
}
