package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func formOf(t *testing.T, name string) *species {
	t.Helper()
	base, _, _ := strings.Cut(name, " (")
	for _, s := range testDex(t).findForms(base) {
		if s.name == name {
			return s
		}
	}
	t.Fatalf("no form %s", name)
	return nil
}

func formNames(all []*species) []string {
	var names []string
	for _, s := range all {
		names = append(names, s.name)
	}
	return names
}

func TestFindForms(t *testing.T) {
	for name, want := range map[string][]string{
		"Marowak":    {"Marowak", "Marowak (Alola)"},
		"Meowth":     {"Meowth", "Meowth (Alola)", "Meowth (Galar)"},
		"Giratina":   {"Giratina", "Giratina (Origin)"},
		"Palafin":    {"Palafin", "Palafin (Hero)"},
		"Wormadam":   {"Wormadam", "Wormadam (Sandy)", "Wormadam (Trash)"},
		"Urshifu":    {"Urshifu"},
		"Oricorio":   {"Oricorio"},
		"Pikachu":    {"Pikachu"}, // costumes are not forms
		"Perrserker": {"Perrserker"},
		"Nidoran":    {"Nidoran♀", "Nidoran♂"},
		"Missingno":  nil,
	} {
		if got := formNames(testDex(t).findForms(name)); !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

// Pokémon GO mostly keeps a form when it evolves, and event-only evolutions
// are left out.
func TestFormEvolutions(t *testing.T) {
	for name, want := range map[string][]string{
		"Meowth":             {"Persian"},
		"Meowth (Alola)":     {"Persian (Alola)"},
		"Meowth (Galar)":     {"Perrserker"},
		"Cubone":             {"Marowak"},
		"Pikachu":            {"Raichu"},
		"Exeggcute":          {"Exeggutor"},
		"Koffing":            {"Weezing"},
		"Quilava":            {"Typhlosion"},
		"Scyther":            {"Scizor"}, // not Kleavor
		"Corsola":            nil,
		"Corsola (Galar)":    {"Cursola"},
		"Sliggoo (Hisui)":    {"Goodra (Hisui)"},
		"Darumaka (Galar)":   {"Darmanitan (Galar)"},
		"Pumpkaboo (Small)":  {"Gourgeist (Small)"},
		"Linoone (Galar)":    {"Obstagoon"},
		"Charmander":         {"Charmeleon"},
		"Kubfu":              {"Urshifu"},
		"Burmy":              {"Wormadam", "Wormadam (Sandy)", "Wormadam (Trash)", "Mothim"},
		"Rattata (Alola)":    {"Raticate (Alola)"},
		"Graveler (Alola)":   {"Golem (Alola)"},
		"Zigzagoon (Galar)":  {"Linoone (Galar)"},
		"Slowpoke (Galar)":   {"Slowbro (Galar)", "Slowking (Galar)"},
		"Farfetch’d (Galar)": {"Sirfetch’d"},
	} {
		if got := formNames(formOf(t, name).evolutions); !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

func TestFormCosts(t *testing.T) {
	for name, want := range map[string]evolveCost{
		"Zigzagoon":         {Candy: 50},
		"Zigzagoon (Galar)": {Candy: 25},
		"Linoone (Galar)":   {Candy: 100},
		"Meowth (Galar)":    {Candy: 50},
		"Sliggoo (Hisui)":   {Candy: 100},
	} {
		if got := formOf(t, name).evolve; got != want {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
}

// Every form can be ranked, and every evolution has a cost or a reason.
func TestEveryForm(t *testing.T) {
	dex := testDex(t)
	for _, forms := range dex.forms {
		for i, s := range forms {
			if i > 0 {
				want := newIVTable(s.stats, leagues[masterLeague].cpCap)
				if cp, _, _, _ := cpAt(s.stats, IVs{15, 15, 15}, cpmAt(usefulCPLevel)); cp >= leagues[masterLeague].minCP &&
					(s.tables[masterLeague] == nil || *s.tables[masterLeague] != *want) {
					t.Errorf("%s has the wrong Master League table", s.name)
				}
			}
			for _, child := range s.evolutions {
				if child.known && s.evolve.Candy == 0 && s.blocked == "" {
					t.Errorf("%s to %s has no cost", s.name, child.name)
				}
			}
		}
	}
}

// A reply lists every form the Pokemon can be, and what each evolves into.
func TestResultsListForms(t *testing.T) {
	for name, want := range map[string][]string{
		"Marowak": {"Marowak", "Marowak (Alola)"},
		"Cubone":  {"Marowak"},
		"Meowth":  {"Persian", "Persian (Alola)", "Perrserker"},
		"Scyther": {"Scyther", "Scizor"},
		"Corsola": {"Cursola"},
	} {
		results, err := testDex(t).Results(name, IVs{0, 15, 15})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var got []string
		for _, r := range results {
			got = append(got, r.Name)
		}
		// Species too weak for every league are left out, so only check these.
		for _, form := range want {
			if !slices.Contains(got, form) {
				t.Errorf("%s: %q does not list %q", name, got, form)
			}
		}
		for _, absent := range []string{"Marowak (Alola)", "Kleavor"} {
			if !slices.Contains(want, absent) && slices.Contains(got, absent) {
				t.Errorf("%s: %q should not list %q", name, got, absent)
			}
		}
	}
}

func TestNothingIsListedTwice(t *testing.T) {
	dex := testDex(t)
	for key := range dex.byKey {
		results, _ := dex.Results(key, IVs{15, 15, 15})
		seen := map[string]bool{}
		for _, r := range results {
			if seen[r.Name] {
				t.Errorf("%s: %s is listed twice", key, r.Name)
			}
			seen[r.Name] = true
		}
	}
}

// A listed form links to its own PvPoke page, not to that of the plain form.
func TestFormPvpokeLinks(t *testing.T) {
	// PvPoke files these under the species, or has no page for the form.
	shared := []string{"Perrserker (Galarian)", "Obstagoon (Galarian)", "Sirfetch’d (Galarian)",
		"Mr. Rime (Galarian)", "Runerigus (Galarian)", "Zygarde (Fifty percent)", "Calyrex (Shadow rider)"}
	for _, forms := range testDex(t).forms {
		for _, s := range forms {
			if strings.Contains(s.entry, "(") && len(forms) > 1 && !slices.Contains(shared, s.entry) && !pvpokeIDs[pvpokeSlug(s.entry)] {
				t.Errorf("%s: PvPoke has no %q", s.entry, pvpokeSlug(s.entry))
			}
		}
	}
}

func TestBadFormList(t *testing.T) {
	marowak := &species{id: 105, name: "Marowak", entry: "Marowak", known: true}
	cubone := &species{id: 104, name: "Cubone", entry: "Cubone", known: true, evolutions: []*species{marowak}}
	pokedex := map[string]Stats{"Marowak (Alola)": {}, "Cubone (Alola)": {}}
	for name, data := range map[string]string{
		"unknown field":     `{"events": {}}`,
		"unknown species":   `{"forms": {"Missingno": []}}`,
		"wrong plain form":  `{"forms": {"Marowak": [{"entry": "Marowak (Alola)"}, {"entry": "Marowak", "label": "x"}]}}`,
		"no stats":          `{"forms": {"Marowak": [{"entry": "Marowak"}, {"entry": "Marowak (Hisuian)", "label": "Hisui"}]}}`,
		"missing row":       `{"forms": {"Cubone": [{"entry": "Cubone"}, {"entry": "Cubone (Alola)", "label": "Alola"}]}}`,
		"unknown target":    `{"evolutions": {"Cubone": {"to": ["Mew"]}}}`,
		"not its evolution": `{"evolutions": {"Marowak": {"to": ["Cubone"]}}}`,
		"unused row":        `{"evolutions": {"Mew": {"to": []}}}`,
	} {
		if _, err := buildForms([]byte(data), []*species{cubone, marowak}, pokedex, nil); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// The CP decides which forms the player can have.
func TestMaxOutForms(t *testing.T) {
	dex := testDex(t)
	iv := IVs{2, 15, 14}
	names := func(res *MaxOutResult) []string {
		var all []string
		for _, entries := range res.Leagues {
			for _, e := range entries {
				if !slices.Contains(all, e.Name) {
					all = append(all, e.Name)
				}
			}
		}
		return all
	}

	// Alolan Raticate has other stats, so its CP used to be read wrongly.
	cp := cpOf(t, "Raticate", iv, 30) // the plain form
	alola := formOf(t, "Raticate (Alola)")
	alolaCP, _, _, _ := cpAt(alola.stats, iv, cpmAt(30))
	if levelsForCP(dex.byKey["raticate"].stats, iv, alolaCP) != nil {
		t.Fatal("pick another example: both forms have this CP")
	}
	for name, typed := range map[string]int{"Raticate": cp, "Raticate (Alola)": alolaCP} {
		res, err := dex.MaxOut("Raticate", iv, typed)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := names(res); !slices.Equal(got, []string{name}) || res.Level != 30 {
			t.Errorf("%s: listed %q at Lv %g", name, got, res.Level)
		}
	}

	// Identical stats cannot be told apart, so both are listed.
	res, err := dex.MaxOut("Marowak", iv, cpOf(t, "Marowak", iv, 20))
	if err != nil {
		t.Fatal(err)
	}
	if got := names(res); !slices.Equal(got, []string{"Marowak", "Marowak (Alola)"}) || res.Level != 20 {
		t.Errorf("Marowak: listed %q at Lv %g", got, res.Level)
	}

	// A form's evolutions and costs follow its own path.
	galar := formOf(t, "Zigzagoon (Galar)")
	cp, _, _, _ = cpAt(galar.stats, iv, cpmAt(20))
	if res, err = dex.MaxOut("Zigzagoon", iv, cp); err != nil {
		t.Fatal(err)
	}
	for _, e := range res.Leagues[greatLeague] {
		if e.Name == "Linoone (Galar)" && e.Evolve != 25 {
			t.Errorf("Galarian Zigzagoon: %+v", e)
		}
	}
	if res, err = dex.MaxOut("Scyther", iv, cpOf(t, "Scyther", iv, 20)); err != nil || slices.Contains(names(res), "Kleavor") {
		t.Errorf("Scyther: %v %q", err, names(res))
	}
}

// When forms give different levels for the CP, the summary leaves it out and
// every card has its own.
func TestMaxOutLevelDiffersByForm(t *testing.T) {
	dex := testDex(t)
	plain, alola := dex.byKey["raichu"], formOf(t, "Raichu (Alola)")
	iv := IVs{15, 15, 15}
	for level := 1.0; level <= maxSearchLevel; level += 0.5 {
		cp, _, _, _ := cpAt(alola.stats, iv, cpmAt(level))
		other := levelsForCP(plain.stats, iv, cp)
		if other == nil || other[0] == level {
			continue
		}
		res, err := dex.MaxOut("Raichu", iv, cp)
		if err != nil {
			t.Fatal(err)
		}
		if res.Level != 0 {
			t.Errorf("level %g", res.Level)
		}
		want := map[string]float64{"Raichu": other[0], "Raichu (Alola)": level}
		for _, entries := range res.Leagues {
			for _, e := range entries {
				if e.Level != want[e.Name] {
					t.Errorf("%s: Lv %g, want %g", e.Name, e.Level, want[e.Name])
				}
			}
		}
		page := maxOutReply(res, iv, cp)
		if summary := fmt.Sprintf("Raichu · 15/15/15 · CP %d</p>", cp); !strings.Contains(page, summary) {
			t.Errorf("summary is not %q:\n%s", summary, page)
		}
		return
	}
	t.Fatal("no CP gives the two forms different levels")
}
