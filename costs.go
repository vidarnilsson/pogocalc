package main

// The costs inside the cards of the full page: /maxout's calculation, for the
// forms and the variant chosen there.

import (
	"errors"
	"fmt"
	"strconv"
)

const (
	enterCPReply    = "Enter your CP to see the cost."
	otherLevelReply = "No cost: this form can’t have that CP with these IVs."
)

// addCosts fills in the cost of every card from the CP typed on the page, which
// is the CP the Pokemon has now. It returns a line about the level that CP
// means, and whether that line is a warning.
func addCosts(page *pageData, results []Result, line []*species, name, typed string, now, then IVs, rate costRate) (note string, warning bool) {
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
			note = "CP " + strconv.Itoa(cp) + " with these IVs is Lv " + fmtLevel(costs.Level) + "."
		}
		if warning {
			noCost = note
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
						cost := cardFor(e)
						card.Cost, card.NoCost = &cost, ""
						break
					}
				}
			}
		}
	}
	return note, warning
}
