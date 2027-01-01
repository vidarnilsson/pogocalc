package main

// The nicknames the full page offers to copy, to type a rank into the game.

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

const (
	maxNickname = 12 // characters Pokemon GO allows
	shortLength = 4  // letters of the name in the short nickname
)

var leagueMarks = [numLeagues]string{greatLeague: "Ⓖ", ultraLeague: "Ⓤ", masterLeague: "Ⓜ"}

// nameTags returns the two nicknames for a rank: the league and the start of the
// name, "ⒼSwam#2", and the name itself, "Swampert#2", cut short if it would not
// fit. The form is left out of both.
func nameTags(name string, league int, rank uint16) []string {
	name, _, _ = strings.Cut(name, " (")
	number := fmt.Sprintf("#%d", rank)

	// Spaces and punctuation would waste the short one's few letters.
	letters := slices.DeleteFunc([]rune(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	short := leagueMarks[league] + string(letters[:min(shortLength, len(letters))]) + number

	long := []rune(name)
	long = long[:min(maxNickname-len(number), len(long))]
	return []string{short, strings.TrimSpace(string(long)) + number}
}
