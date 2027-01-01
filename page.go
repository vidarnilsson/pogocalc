package main

import (
	_ "embed"
	"fmt"
	"html/template"
	"math"
	"strconv"
	"strings"
)

//go:embed data/layout.html
var layoutHTML string

//go:embed data/page.html
var pageHTML string

//go:embed data/maxout.html
var maxoutHTML string

// pvpokeSpecies lists the species ids PvPoke has pages for, one per line.
//
//go:embed data/pvpoke_species.txt
var pvpokeSpecies string

var (
	// One set, so the pages share the layout: "rank" for /upload, "maxout" for
	// /maxout and "lookup" for /pokemon. "lookup" uses the "ranks" part of "rank".
	pageTemplates = func() *template.Template {
		t := template.Must(template.New("layout").Funcs(template.FuncMap{"message": messageHTML}).Parse(layoutHTML))
		template.Must(t.New("rank").Parse(pageHTML))
		template.Must(t.New("maxout").Parse(maxoutHTML))
		template.Must(t.New("lookup").Parse(lookupHTML))
		return t
	}()
	pvpokeIDs = func() map[string]bool {
		ids := map[string]bool{}
		for _, id := range strings.Fields(pvpokeSpecies) {
			ids[id] = true
		}
		return ids
	}()
	// PvPoke's URLs name the league by its CP cap, 10000 for Master.
	pvpokeCaps = [numLeagues]int{greatLeague: 1500, ultraLeague: 2500, masterLeague: 10000}
)

// pageData is everything the template prints. All decisions are made here, so
// the template only loops and prints.
type pageData struct {
	Message  string // set instead of Leagues for errors and empty results
	NoShadow bool   // leave out the XL candy of a shadow Pokemon
	// ShadowOnly leaves out the regular XL candy instead.
	ShadowOnly bool
	Leagues    []leagueView
	Links      bool // the quick card links its rows to PvPoke
}

type leagueView struct {
	Heading string // "GREAT LEAGUE · 1500", on the quick card
	Name    string // "Great League" and "CP 1500", on the full page
	Limit   string
	Empty   string // shown instead of Rows when no species is listed
	Rows    []rowView
}

type rowView struct {
	Name          string
	Link          string // PvPoke page, empty if it has none
	Color, Shade  string // rank color, row background
	Rank          uint16
	IV, Percent   string
	CP            int
	Level         string
	XL            bool // needs XL candy, which is shown below
	Candy, Shadow int  // XL candy from level 40, regular and shadow
	NoShadow      bool // a shadow Pokemon cannot Mega Evolve

	// For the full page, which shows one variant at a time.
	Purified   int       // XL candy from level 40 once purified
	ShadowLink string    // PvPoke page of the shadow, empty if it has none
	Tags       []string  // nicknames to copy, none for a Mega form
	Cost       *openCard // what it costs to get there, if that can be told
	NoCost     string    // why not, set instead of Cost
}

// siteURL is where the Shortcut can be downloaded. It is a link wherever a
// message mentions it.
const siteURL = "https://pogocalc.app"

const (
	nothingReply  = "Nothing here is strong enough for Great, Ultra or Master League."
	noRelevantRow = "No relevant Pokémon for this league"
)

// rankColor is green for rank 100 or better, yellow for 1000 or better, else red.
func rankColor(rank uint16) string {
	switch {
	case rank <= 100:
		return "#30d158"
	case rank <= 1000:
		return "#ffcc00"
	}
	return "#ff453a"
}

func heading(l league) string {
	limit := "NO LIMIT"
	if l.cpCap != math.MaxInt {
		limit = strconv.Itoa(l.cpCap)
	}
	return strings.ToUpper(l.name) + " · " + limit
}

var slugWords = strings.NewReplacer("é", "e", "É", "e", "♀", "_female", "♂", "_male",
	"'", "", "’", "", ".", "", ":", "", "-", "_", " ", "_")

// PvPoke's ids where they do not follow from the pokedex.json key.
var (
	pvpokeIrregular = map[string]string{
		"Tauros (Paldea combat)": "tauros_combat",
		"Tauros (Paldea blaze)":  "tauros_blaze",
		"Tauros (Paldea aqua)":   "tauros_aqua",
		"Mewtwo (A)":             "mewtwo_armored",
		"Zygarde (Ten percent)":  "zygarde_10",
	}
	pvpokeRegions = strings.NewReplacer("(Alola)", "(Alolan)", "(Paldea)", "(Paldean)")
)

// pvpokeSlug turns a pokedex.json key such as "Giratina (Altered)" into the
// species id PvPoke uses in its URLs, "giratina_altered".
func pvpokeSlug(entry string) string {
	if id, ok := pvpokeIrregular[entry]; ok {
		return id
	}
	base, form, hasForm := strings.Cut(pvpokeRegions.Replace(entry), " (")
	slug := slugWords.Replace(strings.ToLower(base))
	if hasForm {
		slug += "_" + slugWords.Replace(strings.ToLower(strings.TrimSuffix(form, ")")))
	}
	return slug
}

// pvpokeID is the id PvPoke files a species under. A form it does not list falls
// back to the base species, which is where it files Galarian-only evolutions
// such as Obstagoon.
func pvpokeID(entry string) string {
	slug := pvpokeSlug(entry)
	if !pvpokeIDs[slug] {
		slug = pvpokeSlug(strings.SplitN(entry, " (", 2)[0])
	}
	return slug
}

// pvpokeLink is the PvPoke rankings page of a species in a league, or "" if
// PvPoke has none.
func pvpokeLink(entry string, league int) string {
	return pvpokePage(pvpokeID(entry), league)
}

// pvpokePage is the page of a PvPoke id in a league, or "" if there is none.
func pvpokePage(id string, league int) string {
	if !pvpokeIDs[id] {
		return ""
	}
	return fmt.Sprintf("https://pvpoke.com/rankings/all/%d/overall/%s/", pvpokeCaps[league], id)
}

// messageHTML escapes a message and turns siteURL in it into a link. Nothing
// else is made into a link, so no other text can add one.
func messageHTML(message string) template.HTML {
	escaped := template.HTMLEscapeString(message)
	link := `<a href="` + siteURL + `">` + siteURL + `</a>`
	return template.HTML(strings.Replace(escaped, siteURL, link, 1))
}

// buildPage has a section for every league, with a note for those without a
// result. If no league has any, it is one message instead.
func buildPage(results []Result, iv IVs) pageData {
	var page pageData
	ivText := fmt.Sprintf("%d/%d/%d", iv.Atk, iv.Def, iv.Sta)
	listed := false
	for l, rules := range leagues {
		view := leagueView{Heading: heading(rules), Name: rules.name, Limit: "No limit", Empty: noRelevantRow}
		if rules.cpCap != math.MaxInt {
			view.Limit = "CP " + strconv.Itoa(rules.cpCap)
		}
		for _, r := range results {
			ranking := r.Leagues[l]
			if ranking.Rank == 0 {
				continue
			}
			regular, shadow := xlCandy(ranking.Level)
			row := rowView{
				Name: r.Name, Color: rankColor(ranking.Rank), Rank: ranking.Rank,
				Shade: []string{"#2c2c2e", "#1c1c1e"}[len(view.Rows)%2],
				IV:    ivText, Percent: fmt.Sprintf("%.3f%%", ranking.Percent), CP: ranking.CP,
				Level: strconv.FormatFloat(ranking.Level, 'g', -1, 64),
				XL:    regular > 0, Candy: regular, Shadow: shadow,
				Purified: purifiedXLCandy(ranking.Level),
			}
			if r.MegaID != "" {
				row.Link, row.NoShadow = pvpokePage(r.MegaID, l), true
			} else {
				row.Link = pvpokeLink(r.Entry, l)
				row.Tags = nameTags(r.Name, l, ranking.Rank)
				row.ShadowLink = pvpokePage(pvpokeID(r.Entry)+"_shadow", l)
			}
			view.Rows = append(view.Rows, row)
			listed = true
		}
		page.Leagues = append(page.Leagues, view)
	}
	if !listed {
		page = pageData{Message: nothingReply}
	}
	return page
}

func render(name string, page any) string {
	var out strings.Builder
	if err := pageTemplates.ExecuteTemplate(&out, name, page); err != nil {
		// Only a template bug gets here, and tests render every kind of page.
		return "<!doctype html><title>Pogocalc</title><p>" + template.HTMLEscapeString(serverReply)
	}
	return out.String()
}

// formatReply is the HTML page for a successful upload. Its rows link to PvPoke,
// for the Shortcuts that cannot open the full page.
func formatReply(results []Result, iv IVs) string {
	page := buildPage(results, iv)
	page.Links = true
	return render("rank", page)
}

// formatCard is formatReply for a Shortcut of linkVersion, without the links:
// they are on the full page it opens next.
func formatCard(results []Result, iv IVs) string {
	return render("rank", buildPage(results, iv))
}

// formatPurifiedReply is formatReply for a Pokemon about to be purified, which
// is no longer a shadow, so only the regular XL candy is shown.
func formatPurifiedReply(results []Result, iv IVs) string {
	page := buildPage(results, iv)
	page.NoShadow = true
	page.Links = true
	return render("rank", page)
}

// errorPage is the HTML page for a failed upload.
func errorPage(message string) string {
	return render("rank", pageData{Message: message})
}
