package main

import (
	_ "embed"
	"fmt"
	"html/template"
	"strconv"
	"strings"
)

//go:embed data/page.html
var pageHTML string

var pageTemplate = template.Must(template.New("page").Parse(pageHTML))

// pageData is everything the template prints. All decisions are made here, so
// the template only loops and prints.
type pageData struct {
	IV      string
	Message string // set instead of Leagues for errors and empty results
	Leagues []leagueView
}

type leagueView struct {
	Name, Cap string
	Rows      []rowView
}

type rowView struct {
	Name          string
	Rank          uint16
	Class         string // rank color: good, fair or poor
	Percent       string
	CP            int
	Level         string
	Candy, Shadow string // XL candy from level 40, regular and shadow
}

const nothingReply = "Nothing here is strong enough for Great, Ultra or Master League."

func rankClass(rank uint16) string {
	switch {
	case rank <= 100:
		return "good"
	case rank <= 500:
		return "fair"
	}
	return "poor"
}

func candyText(n int) string {
	if n == 0 {
		return "none"
	}
	return strconv.Itoa(n)
}

// buildPage groups the results by league, leaving out leagues without any.
func buildPage(results []Result, iv IVs) pageData {
	page := pageData{IV: fmt.Sprintf("%d/%d/%d", iv.Atk, iv.Def, iv.Sta)}
	for l, rules := range leagues {
		view := leagueView{Name: rules.name, Cap: rules.capText()}
		for _, r := range results {
			ranking := r.Leagues[l]
			if ranking.Rank == 0 {
				continue
			}
			regular, shadow := xlCandy(ranking.Level)
			view.Rows = append(view.Rows, rowView{
				Name: r.Name, Rank: ranking.Rank, Class: rankClass(ranking.Rank),
				Percent: fmt.Sprintf("%.3f%%", ranking.Percent), CP: ranking.CP,
				Level: strconv.FormatFloat(ranking.Level, 'g', -1, 64),
				Candy: candyText(regular), Shadow: candyText(shadow),
			})
		}
		if len(view.Rows) > 0 {
			page.Leagues = append(page.Leagues, view)
		}
	}
	if len(page.Leagues) == 0 {
		page.Message = nothingReply
	}
	return page
}

func render(page pageData) string {
	var out strings.Builder
	if err := pageTemplate.Execute(&out, page); err != nil {
		// Only a template bug gets here, and tests render every kind of page.
		return "<!doctype html><title>Pogocalc</title><p>" + template.HTMLEscapeString(serverReply)
	}
	return out.String()
}

// formatReply is the HTML page for a successful upload.
func formatReply(results []Result, iv IVs) string {
	return render(buildPage(results, iv))
}

// errorPage is the HTML page for a failed upload.
func errorPage(message string) string {
	return render(pageData{Message: message})
}
