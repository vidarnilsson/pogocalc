package main

import (
	"fmt"
	"strconv"
	"strings"
)

// The max-out page, like pageData, is ready to print: the template only loops.
type maxoutData struct {
	Message     string // set instead of the rest for errors and empty results
	Summary     string // what was read: "Charmeleon · 2/15/14 · CP 1132 · Lv 26"
	SummaryNote string // set when the CP fits more than one level
	Leagues     []maxoutLeague
	HasLinks    bool
}

type maxoutLeague struct {
	Heading string
	Empty   string // shown instead of Cards when no species is listed
	Cards   []costCard
}

type costCard struct {
	Name, Link string
	XL         bool   // the goal needs XL candy
	Goal       string // "CP 1491 · Lv 38.5", empty when there is none
	Change     string // "Lv 26 → 38.5 · CP 1132 → 1491"
	Rows       []costRow
	Lines      []costLine
}

type costRow struct {
	Label, Value string
	Total        bool
}

// costLine is a sentence at the bottom of a card. The yellow ones are the
// reason the Pokémon cannot be used in the league.
type costLine struct {
	Text  string
	Plain bool
}

// thousands prints 157000 as "157,000".
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// levelList prints 1 and 1.5 as "1 or 1.5", and three as "1, 1.5 or 2".
func levelList(levels []float64) string {
	words := make([]string, len(levels))
	for i, l := range levels {
		words[i] = fmtLevel(l)
	}
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1]
}

func cardFor(e MaxOutEntry) costCard {
	level := e.Level
	card := costCard{Name: e.Name, Link: pvpokeLink(e.Entry, e.League)}
	switch e.Kind {
	case kindBlocked:
		card.Lines = []costLine{{Text: e.Line, Plain: true}}
		return card
	case kindOver:
		card.Lines = []costLine{{Text: e.Line}}
		return card
	}
	regular, _ := xlCandy(e.Target)
	card.XL = regular > 0
	card.Goal = fmt.Sprintf("CP %d · Lv %s", e.CPGoal, fmtLevel(e.Target))
	if e.Evolve > 0 {
		card.Rows = append(card.Rows, costRow{Label: "Evolve", Value: fmt.Sprintf("%d candy", e.Evolve)})
	}
	switch {
	case e.Kind == kindThere && !e.Evolves:
		card.Lines = append(card.Lines, costLine{Text: "Already at its best level for " + leagues[e.League].name + ".", Plain: true})
	case e.Kind == kindThere:
		card.Change = fmt.Sprintf("Lv %s · CP %d", fmtLevel(level), e.CPNow)
		card.Lines = append(card.Lines, costLine{Text: "No power-ups needed.", Plain: true})
	default:
		card.Change = fmt.Sprintf("Lv %s → %s · CP %d → %d", fmtLevel(level), fmtLevel(e.Target), e.CPNow, e.CPGoal)
		c := e.Cost
		if c.Stardust == 0 && c.Candy == 0 && c.XL == 0 {
			card.Lines = append(card.Lines, costLine{Text: fmt.Sprintf("Lv %s to %s is free.", fmtLevel(level), fmtLevel(e.Target)), Plain: true})
			break
		}
		card.Rows = append(card.Rows, costRow{Label: "Stardust", Value: thousands(c.Stardust)})
		if c.Candy > 0 {
			card.Rows = append(card.Rows, costRow{Label: "Candy", Value: thousands(c.Candy)})
		}
		if c.XL > 0 {
			card.Rows = append(card.Rows, costRow{Label: "XL candy", Value: thousands(c.XL)})
		}
		if e.Evolve > 0 && c.Candy > 0 {
			card.Rows = append(card.Rows, costRow{Label: "Candy in total", Value: thousands(e.Evolve + c.Candy), Total: true})
		}
	}
	for _, note := range e.Notes {
		card.Lines = append(card.Lines, costLine{Text: note, Plain: true})
	}
	return card
}

// buildMaxOutPage has a section for every league, with a note for those without
// a Pokémon. If no league has any, it is one message instead.
func buildMaxOutPage(res *MaxOutResult, iv IVs, cp int) maxoutData {
	page := maxoutData{
		Summary: fmt.Sprintf("%s · %d/%d/%d · CP %d", res.Name, iv.Atk, iv.Def, iv.Sta, cp),
	}
	if res.Level > 0 { // otherwise each card has its own
		page.Summary += " · Lv " + fmtLevel(res.Level)
	}
	if len(res.OtherLevels) > 0 {
		page.SummaryNote = "Level could be " + levelList(append([]float64{res.Level}, res.OtherLevels...)) + "."
	}
	listed := false
	for l, rules := range leagues {
		view := maxoutLeague{Heading: heading(rules), Empty: noRelevantRow}
		for _, e := range res.Leagues[l] {
			card := cardFor(e)
			if card.Link != "" {
				page.HasLinks = true
			}
			view.Cards = append(view.Cards, card)
			listed = true
		}
		page.Leagues = append(page.Leagues, view)
	}
	if !listed {
		return maxoutData{Message: nothingReply}
	}
	return page
}

// maxOutReply is the HTML page for a successful /maxout.
func maxOutReply(res *MaxOutResult, iv IVs, cp int) string {
	return render("maxout", buildMaxOutPage(res, iv, cp))
}
