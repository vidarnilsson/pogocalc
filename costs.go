package main

// The costs inside the cards of the full page: /maxout's calculation, for the
// forms and the variant chosen there.

import (
	"errors"
	"fmt"
	"strings"
)

const (
	enterCPReply    = "Type your CP above to see the cost."
	checkCPReply    = "Check the CP above to see the cost."
	otherLevelReply = "No cost: this form can’t have that CP with these IVs."
)

// addCosts fills in the cost of every card from the CP typed on the page, which
// is the CP the Pokemon has now. It returns the level that CP means, if there is
// just one, or else a line about it, and whether that line is a warning.
func addCosts(page *pageData, results []Result, line []*species, name, typed string, now, then IVs, rate costRate) (level, note string, warning bool) {
	var costs *MaxOutResult
	noCost := enterCPReply
	if typed != "" {
		cp, err := clientCP(typed)
		if err == nil {
			costs, err = maxOut(line, name, now, then, cp, rate, true)
		}
		var mismatch cpMismatchError
		switch {
		case errors.As(err, &mismatch):
			note, warning = fmt.Sprintf("No level gives CP %d for %s with these IVs. Check both.", cp, name), true
		case errors.Is(err, errBadCP):
			note, warning = "Type the CP as a number from 10 to 9999.", true
		case err != nil:
			note, warning = failureReply(err), true
		case len(costs.OtherLevels) > 0:
			note = "Level could be " + levelList(append([]float64{costs.Level}, costs.OtherLevels...)) + ". Costs use the lowest."
		case costs.Level > 0:
			level = fmtLevel(costs.Level)
		}
		if warning {
			noCost = checkCPReply // the line under the field says what is wrong
		}
	}

	// The cards of each league, in the order buildPage made them.
	for l := range page.Leagues {
		row := 0
		for _, r := range results {
			if r.Leagues[l].Rank == 0 {
				continue
			}
			card := &page.Leagues[l].Rows[row]
			row++
			switch {
			case costs == nil:
				card.NoCost = noCost
			default:
				card.NoCost = otherLevelReply
				for _, e := range costs.Leagues[l] {
					if e.Entry == r.Entry && e.Name == r.Name {
						card.Cost, card.NoCost = costFor(e), ""
						break
					}
				}
			}
		}
	}
	return level, note, warning
}

// openCard is the cost inside a card of the full page.
type openCard struct {
	Levels, CPs string // "Lv 12.5 → 19" and "CP 964 → 1466", empty if there is nothing to do
	Tiles       []costTile
	Lines       []costLine
}

type costTile struct{ Value, Label, Note string }

// costFor says the same as cardFor, with the costs as tiles and the candy to
// evolve counted in the candy tile.
func costFor(e MaxOutEntry) *openCard {
	card := cardFor(e)
	open := &openCard{Lines: card.Lines}
	open.Levels, open.CPs, _ = strings.Cut(card.Change, " · ")
	if e.Cost.Stardust > 0 {
		open.Tiles = append(open.Tiles, costTile{Value: thousands(e.Cost.Stardust), Label: "Stardust"})
	}
	if candy := e.Evolve + e.Cost.Candy; candy > 0 {
		tile := costTile{Value: thousands(candy), Label: "Candy"}
		if e.Evolve > 0 {
			tile.Note = thousands(e.Evolve) + " to evolve"
		}
		open.Tiles = append(open.Tiles, tile)
	}
	if e.Cost.XL > 0 {
		open.Tiles = append(open.Tiles, costTile{Value: thousands(e.Cost.XL), Label: "XL candy"})
	}
	return open
}
