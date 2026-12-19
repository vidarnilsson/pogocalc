package main

import (
	"fmt"
	"strings"
)

// logSummary is the short form of a reply, so the log keeps one line each.
// Ranks are listed Great, Ultra, Master, with - where a league is not listed.
func logSummary(results []Result) string {
	if len(results) == 0 {
		return "none"
	}
	parts := make([]string, len(results))
	for i, r := range results {
		ranks := make([]string, len(r.Leagues))
		for l, ranking := range r.Leagues {
			ranks[l] = "-"
			if ranking.Rank > 0 {
				ranks[l] = fmt.Sprint(ranking.Rank)
			}
		}
		parts[i] = fmt.Sprintf("%s: %s", r.Name, strings.Join(ranks, "/"))
	}
	return strings.Join(parts, " - ")
}
