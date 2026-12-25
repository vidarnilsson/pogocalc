package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// cpOf is the CP a species has at a level, for building examples.
func cpOf(t *testing.T, name string, iv IVs, level float64) int {
	t.Helper()
	s := testDex(t).byKey[normalize(name)]
	if s == nil || !s.known {
		t.Fatalf("no stats for %s", name)
	}
	cp, _, _, _ := cpAt(s.stats, iv, cpmAt(level))
	return cp
}

func entryOf(t *testing.T, res *MaxOutResult, league int, name string) MaxOutEntry {
	t.Helper()
	for _, e := range res.Leagues[league] {
		if e.Name == name {
			return e
		}
	}
	t.Fatalf("%s is not listed in %s: %+v", name, leagues[league].name, res.Leagues[league])
	return MaxOutEntry{}
}

func TestLevelsForCP(t *testing.T) {
	charmeleon := testDex(t).byKey["charmeleon"].stats
	iv := IVs{2, 15, 14}
	if got := levelsForCP(charmeleon, iv, 1132); !slices.Equal(got, []float64{26}) {
		t.Errorf("CP 1132: %v", got)
	}
	if got := levelsForCP(charmeleon, iv, 1133); got != nil { // one off: no level gives it
		t.Errorf("CP 1133: %v", got)
	}
	if got := levelsForCP(charmeleon, iv, 1491); !slices.Equal(got, []float64{38.5}) {
		t.Errorf("CP 1491: %v", got)
	}
	// Level 51, the Best Buddy boost, can be typed too.
	cp51 := cpOf(t, "Charizard", iv, 51)
	if got := levelsForCP(testDex(t).byKey["charizard"].stats, iv, cp51); !slices.Equal(got, []float64{51}) {
		t.Errorf("level 51: %v", got)
	}
	// At the lowest levels several levels can share a CP.
	if got := levelsForCP(Stats{Atk: 10, Def: 10, Sta: 10}, IVs{}, 10); len(got) < 2 || got[0] != 1 {
		t.Errorf("collision at the bottom: %v", got)
	}
}

func TestClientCP(t *testing.T) {
	for header, want := range map[string]error{"1491": nil, "10": nil, "9999": nil, "": errNoCP,
		"9": errBadCP, "10000": errBadCP, "abc": errBadCP, "14.5": errBadCP, "-100": errBadCP, "+1491": errBadCP, "0": errBadCP} {
		if _, err := clientCP(header); !errors.Is(err, want) && err != want {
			t.Errorf("%q: %v, want %v", header, err, want)
		}
	}
	if cp, err := clientCP("1491"); err != nil || cp != 1491 {
		t.Errorf("1491: %d %v", cp, err)
	}
}

// The example the mock is built on: a Charmeleon at level 26 with 2/15/14.
func TestMaxOutCharmeleon(t *testing.T) {
	res, err := testDex(t).MaxOut("Charmeleon", IVs{2, 15, 14}, 1132)
	if err != nil {
		t.Fatal(err)
	}
	if res.Name != "Charmeleon" || res.Level != 26 || len(res.OtherLevels) != 0 {
		t.Errorf("level: %+v", res)
	}
	// Great League: Charmeleon can be powered up to 38.5; Charizard would be over the cap.
	if e := entryOf(t, res, greatLeague, "Charmeleon"); e.Kind != kindCosts || e.Evolves || e.Cost != (PowerUp{157000, 172, 0}) ||
		e.CPNow != 1132 || e.CPGoal != 1491 || e.Target != 38.5 || e.Evolve != 0 {
		t.Errorf("Charmeleon, Great: %+v", e)
	}
	if e := entryOf(t, res, greatLeague, "Charizard"); e.Kind != kindOver || e.Evolve != 0 ||
		e.Line != "Evolving takes it to CP 2024 at Lv 26, over the Great League cap of 1500." {
		t.Errorf("Charizard, Great: %+v", e)
	}
	// Ultra and Master: Charizard costs 100 candy to evolve, plus the power-ups.
	if e := entryOf(t, res, ultraLeague, "Charizard"); e.Kind != kindCosts || e.Evolve != 100 || e.Cost != (PowerUp{84000, 80, 0}) ||
		e.CPNow != 2024 || e.CPGoal != 2491 || e.Target != 34 {
		t.Errorf("Charizard, Ultra: %+v", e)
	}
	if e := entryOf(t, res, masterLeague, "Charizard"); e.Kind != kindCosts || e.Evolve != 100 || e.Cost != (PowerUp{436000, 214, 296}) ||
		e.CPGoal != 3117 || e.Target != 51 {
		t.Errorf("Charizard, Master: %+v", e)
	}
	// Charmeleon is not listed in Ultra or Master.
	if len(res.Leagues[ultraLeague]) != 1 || len(res.Leagues[masterLeague]) != 1 {
		t.Errorf("Ultra %+v, Master %+v", res.Leagues[ultraLeague], res.Leagues[masterLeague])
	}
}

func TestMaxOutStates(t *testing.T) {
	dex := testDex(t)
	iv := IVs{2, 15, 14}
	// Already at its best level for the league.
	res, err := dex.MaxOut("Charmeleon", iv, 1491)
	if err != nil {
		t.Fatal(err)
	}
	if e := entryOf(t, res, greatLeague, "Charmeleon"); e.Kind != kindThere || e.Evolves {
		t.Errorf("there: %+v", e)
	}
	// Level 19 is Charizard's best level for Great League, so it only has to evolve.
	res, err = dex.MaxOut("Charmeleon", iv, cpOf(t, "Charmeleon", iv, 19))
	if err != nil {
		t.Fatal(err)
	}
	if e := entryOf(t, res, greatLeague, "Charizard"); e.Kind != kindThere || !e.Evolves || e.Evolve != 100 {
		t.Errorf("there, evolving: %+v", e)
	}
	// The Pokemon the player has is already over the cap.
	res, err = dex.MaxOut("Charizard", iv, cpOf(t, "Charizard", iv, 26))
	if err != nil {
		t.Fatal(err)
	}
	if e := entryOf(t, res, greatLeague, "Charizard"); e.Kind != kindOver || e.Evolves || e.Line != "Already CP 2024, over the Great League cap of 1500." {
		t.Errorf("over: %+v", e)
	}
	// Master League has no cap, so nothing is over it.
	for _, e := range res.Leagues[masterLeague] {
		if e.Kind == kindOver {
			t.Errorf("over the Master League cap: %+v", e)
		}
	}
	// Level 50 to 51 is free.
	res, err = dex.MaxOut("Charizard", iv, cpOf(t, "Charizard", iv, 50))
	if err != nil {
		t.Fatal(err)
	}
	if e := entryOf(t, res, masterLeague, "Charizard"); e.Kind != kindCosts || e.Cost != (PowerUp{}) || e.Target != 51 {
		t.Errorf("50 to 51: %+v", e)
	}
}

func TestMaxOutErrors(t *testing.T) {
	dex := testDex(t)
	var mismatch cpMismatchError
	if _, err := dex.MaxOut("Charmeleon", IVs{2, 15, 14}, 1133); !errors.As(err, &mismatch) || mismatch.name != "Charmeleon" {
		t.Errorf("mismatch: %v", err)
	}
	if _, err := dex.MaxOut("is", IVs{}, 100); !errors.Is(err, errUnknownSpecies) {
		t.Errorf("unknown: %v", err)
	}
	if _, err := dex.MaxOut("Basculegion", IVs{}, 100); !errors.As(err, new(noStatsError)) {
		t.Errorf("no stats: %v", err)
	}
	// Nidoran: the name cannot tell the sexes apart, so the CP decides.
	iv := IVs{5, 5, 5}
	for _, name := range []string{"Nidoran♀", "Nidoran♂"} {
		res, err := dex.MaxOut("Nidoran", iv, cpOf(t, name, iv, 20))
		if err != nil || res.Name != "Nidoran" || res.Level != 20 {
			t.Errorf("%s: %+v %v", name, res, err)
		}
	}
}

// Evolutions that cannot be done with candy say so instead of showing costs.
func TestMaxOutBlockedEvolutions(t *testing.T) {
	dex := testDex(t)
	iv := IVs{15, 15, 15}
	cases := map[string][2]string{ // root: evolution and the line on its card
		"Gimmighoul": {"Gholdengo", "Evolves with Gimmighoul Coins, not candy."},
		"Stantler":   {"Wyrdeer", cantEvolveYet},
	}
	for root, want := range cases {
		level := 20.0
		res, err := dex.MaxOut(root, iv, cpOf(t, root, iv, level))
		if err != nil {
			t.Fatalf("%s: %v", root, err)
		}
		found := false
		for _, entries := range res.Leagues {
			for _, e := range entries {
				if e.Name == want[0] {
					found = true
					if e.Kind != kindBlocked || e.Line != want[1] || e.Evolve != 0 || len(e.Notes) != 0 {
						t.Errorf("%s: %+v", want[0], e)
					}
				}
			}
		}
		if !found {
			t.Logf("%s is not listed in any league, so there is no card to check", want[0])
		}
	}
}

// Evolution costs are summed along the way.
func TestEvolutionPaths(t *testing.T) {
	dex := testDex(t)
	iv := IVs{15, 15, 15}
	for _, c := range []struct {
		root, to string
		candy    int
	}{
		{"Charmander", "Charizard", 125}, // 25 + 100
		{"Eevee", "Vaporeon", 25},
		{"Magikarp", "Gyarados", 400},
		{"Caterpie", "Butterfree", 62}, // 12 + 50
	} {
		res, err := dex.MaxOut(c.root, iv, cpOf(t, c.root, iv, 10))
		if err != nil {
			t.Fatalf("%s: %v", c.root, err)
		}
		found := false
		for _, entries := range res.Leagues {
			for _, e := range entries {
				if e.Name == c.to && e.Kind != kindBlocked {
					found = true
					if e.Evolve != c.candy && e.Kind == kindCosts {
						t.Errorf("%s to %s: %d candy, want %d", c.root, c.to, e.Evolve, c.candy)
					}
				}
			}
		}
		if !found {
			t.Logf("%s is not listed in any league from %s at level 10", c.to, c.root)
		}
	}
}

// Every evolution that has stats either has a candy cost or is listed as
// blocked, and never both.
func TestEveryEvolutionHasACost(t *testing.T) {
	for _, s := range testDex(t).byKey {
		for _, child := range s.evolutions {
			if !child.known {
				continue
			}
			hasCost, blocked := s.evolve.Candy > 0, s.blocked != ""
			if hasCost == blocked {
				t.Errorf("%s to %s: cost %d, blocked %q", s.name, child.name, s.evolve.Candy, s.blocked)
			}
		}
	}
	for id := range evolveBlocked {
		found := false
		for _, s := range testDex(t).byKey {
			if s.id == id {
				found = true
			}
		}
		if !found {
			t.Errorf("evolveBlocked has id %d, which is not a species", id)
		}
	}
}

// A screenshot does not show the form, so species with different costs per form
// get the plain form's cost and a note about the others.
func TestFormDependentEvolutionCosts(t *testing.T) {
	dex := testDex(t)
	for name, want := range map[string]evolveCost{
		"zigzagoon":    {50, "Galarian Zigzagoon: 25 candy."},
		"sinistea":     {50, "Antique Sinistea: 400 candy."},
		"poltchageist": {50, "Artisan Poltchageist: 400 candy."},
		"charmander":   {25, ""},
	} {
		if got := dex.byKey[name].evolve; got != want {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
	// Only those three species have a note.
	for _, s := range dex.byKey {
		if s.evolve.Note != "" && !strings.Contains("zigzagoon sinistea poltchageist", normalize(s.name)) {
			t.Errorf("%s has an unexpected note: %q", s.name, s.evolve.Note)
		}
	}
}
