package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

const (
	maxReplyLines = 18 // what an iPhone notification shows before cutting off
	detailLines   = 4  // a blank line and three lines of details
)

// detailed picks which results get details: the best ranked ones that fit
// below the summary lines. It returns them in their original order.
func detailed(results []Result) []Result {
	fit := max(0, (maxReplyLines-len(results))/detailLines)
	if fit >= len(results) {
		return results
	}
	order := make([]int, len(results))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(results[a].Rank, results[b].Rank) })
	best := order[:fit]
	slices.Sort(best)
	picked := make([]Result, fit)
	for i, at := range best {
		picked[i] = results[at]
	}
	return picked
}

func rankEmoji(rank uint16) string {
	switch {
	case rank <= 100:
		return "🟢"
	case rank <= 500:
		return "🟡"
	}
	return "🔴"
}

// formatReply lists every result on one line, followed by details.
func formatReply(results []Result, iv IVs) string {
	if len(results) == 0 {
		return fmt.Sprintf("Nothing here reaches %d CP", minUsefulCP)
	}
	var summary, details strings.Builder
	for _, r := range results {
		fmt.Fprintf(&summary, "%s %s  #%d\n", rankEmoji(r.Rank), r.Name, r.Rank)
	}
	for _, r := range detailed(results) {
		fmt.Fprintf(&details, "\n%s (%d/%d/%d)\n#%d · %.3f%%\nCP %d · Level %g\n",
			r.Name, iv.Atk, iv.Def, iv.Sta, r.Rank, r.Percent, r.CP, r.Level)
	}
	return strings.TrimSuffix(summary.String()+details.String(), "\n")
}

// logSummary is the short form of a reply, so the log keeps one line each.
func logSummary(results []Result) string {
	if len(results) == 0 {
		return "none"
	}
	parts := make([]string, len(results))
	for i, r := range results {
		parts[i] = fmt.Sprintf("%s: %d", r.Name, r.Rank)
	}
	return strings.Join(parts, " - ")
}
