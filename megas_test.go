package main

import (
	"slices"
	"strings"
	"testing"
)

func TestResultsListMegas(t *testing.T) {
	for name, want := range map[string][]string{
		"Charmander": {"Mega Charizard X", "Mega Charizard Y"},
		"Slowpoke":   {"Mega Slowbro"},
		"Mewtwo":     {"Mega Mewtwo X", "Mega Mewtwo Y"},
		"Groudon":    {"Primal Groudon"},
		"Snorunt":    {"Mega Glalie", "Mega Froslass"},
		"Pikachu":    {"Mega Raichu X", "Mega Raichu Y"},
		"Mew":        nil,
	} {
		results, err := testDex(t).Results(name, IVs{15, 15, 15})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var got []string
		for _, r := range results {
			if r.MegaID != "" {
				got = append(got, r.Name)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

// Every Mega is loaded, ranked and has a PvPoke page.
func TestEveryMega(t *testing.T) {
	count := 0
	for _, forms := range testDex(t).forms {
		for i, s := range forms {
			if i > 0 && s.megas != nil {
				t.Errorf("%s has Megas, only plain forms can", s.name)
			}
			for _, mega := range s.megas {
				count++
				for l, rules := range leagues {
					cp, _, _, _ := cpAt(mega.stats, IVs{15, 15, 15}, cpmAt(usefulCPLevel))
					if listed := mega.tables[l] != nil; listed != (cp >= rules.minCP) {
						t.Errorf("%s in %s: ranked %t, CP %d", mega.name, rules.name, listed, cp)
					}
				}
				if pvpokePage(mega.megaID, masterLeague) == "" {
					t.Errorf("%s: PvPoke has no %q", mega.name, mega.megaID)
				}
			}
		}
	}
	if count != 65 {
		t.Errorf("%d Megas, want 65", count)
	}
}

// A Mega row shows no shadow XL candy and links to its own page.
func TestMegaRows(t *testing.T) {
	results, err := testDex(t).Results("Mewtwo", IVs{15, 15, 15})
	if err != nil {
		t.Fatal(err)
	}
	rows := buildPage(results, IVs{15, 15, 15}).Leagues[masterLeague].Rows
	for _, row := range rows {
		mega := strings.HasPrefix(row.Name, "Mega ")
		if row.NoShadow != mega {
			t.Errorf("%s: NoShadow %t", row.Name, row.NoShadow)
		}
		if row.Name == "Mega Mewtwo X" && row.Link != "https://pvpoke.com/rankings/all/10000/overall/mewtwo_mega_x/" {
			t.Errorf("link: %q", row.Link)
		}
	}
	// One flame per row that is not a Mega.
	page, plain := formatReply(results, IVs{15, 15, 15}), 0
	for _, league := range buildPage(results, IVs{15, 15, 15}).Leagues {
		for _, row := range league.Rows {
			if row.XL && !row.NoShadow {
				plain++
			}
		}
	}
	if got := strings.Count(page, "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"26\""); got != plain {
		t.Errorf("%d shadow figures, want %d", got, plain)
	}
}

func TestMaxOutLeavesOutMegas(t *testing.T) {
	iv := IVs{15, 15, 15}
	res, err := testDex(t).MaxOut("Charizard", iv, cpOf(t, "Charizard", iv, 20))
	if err != nil {
		t.Fatal(err)
	}
	for _, entries := range res.Leagues {
		for _, e := range entries {
			if e.Name != "Charizard" {
				t.Errorf("listed %s", e.Name)
			}
		}
	}
}

func TestBadMegaList(t *testing.T) {
	absol := &species{id: 359, name: "Absol"}
	for name, data := range map[string]string{
		"unknown field":   `{"Absol": [{"nmae": "x"}]}`,
		"unknown species": `{"Missingno": []}`,
		"no stats":        `{"Absol": [{"name": "Mega Absol", "pvpoke": "absol_mega"}]}`,
	} {
		forms := map[int][]*species{359: {{id: 359, name: "Absol"}}}
		if _, err := addMegas([]byte(data), []*species{absol}, forms); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
