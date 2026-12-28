package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// The candy it takes to evolve each species, from a table the owner supplied and
// checked on 2026-12-25. An entry is the species that evolves, not the one it
// becomes: Ivysaur 100 means Ivysaur to Venusaur costs 100 candy.
//
//go:embed data/evolution_candy.json
var evolutionJSON []byte

// evolveCost is what evolving one species costs. Forms can differ, but a
// screenshot does not show the form, so the plain form's cost is used and Note
// names the others.
type evolveCost struct {
	Candy int
	Note  string
}

const cantEvolveYet = "Can’t be evolved yet."

// evolveBlocked lists species whose evolution has stats in pokedex.json but
// cannot be done with candy, with the line a card shows instead of costs. It is
// keyed by the species that evolves (pokemon_species.csv ids). When the cost
// table gets one of these, it has to be removed here; a test checks.
var evolveBlocked = map[int]string{
	203: cantEvolveYet,                               // Girafarig to Farigiraf
	234: cantEvolveYet,                               // Stantler to Wyrdeer
	884: cantEvolveYet,                               // Duraludon to Archaludon
	999: "Evolves with Gimmighoul Coins, not candy.", // Gimmighoul to Gholdengo
}

// loadEvolutionCosts reads the cost table, keyed by the id of the species that
// evolves. The second map has the cost of each of its forms, by form name.
func loadEvolutionCosts() (map[int]evolveCost, map[int]map[string]int, error) {
	var groups map[string][]struct {
		Candy int    `json:"candy_required"`
		Form  string `json:"form"`
		ID    int    `json:"pokemon_id"`
		Name  string `json:"pokemon_name"`
	}
	if err := json.Unmarshal(evolutionJSON, &groups); err != nil {
		return nil, nil, fmt.Errorf("evolution_candy.json: %w", err)
	}
	type form struct {
		name  string
		candy int
	}
	byID := map[int][]form{}
	names := map[int]string{}
	for _, group := range groups {
		for _, e := range group {
			byID[e.ID] = append(byID[e.ID], form{e.Form, e.Candy})
			names[e.ID] = e.Name
		}
	}
	costs := make(map[int]evolveCost, len(byID))
	candyByForm := make(map[int]map[string]int, len(byID))
	for id, forms := range byID {
		candyByForm[id] = map[string]int{}
		for _, f := range forms {
			candyByForm[id][f.name] = f.candy
		}
		// The plain form, or if the species has none, the cheapest (the common one).
		slices.SortFunc(forms, func(a, b form) int {
			switch {
			case a.name == "Normal" && b.name != "Normal":
				return -1
			case b.name == "Normal" && a.name != "Normal":
				return 1
			case a.candy != b.candy:
				return a.candy - b.candy
			}
			return strings.Compare(a.name, b.name)
		})
		cost := evolveCost{Candy: forms[0].candy}
		var others []string
		for _, f := range forms[1:] {
			if f.candy != cost.Candy {
				others = append(others, fmt.Sprintf("%s %s: %d candy.", strings.ReplaceAll(f.name, "_", " "), names[id], f.candy))
			}
		}
		slices.Sort(others)
		cost.Note = strings.Join(others, " ")
		costs[id] = cost
	}
	return costs, candyByForm, nil
}
