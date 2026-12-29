package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
)

// The Mega and Primal forms. A Pokemon takes one for a while and then returns,
// so they are ranked, but nothing evolves from them.
//
//go:embed data/megas.json
var megasJSON []byte

// addMegas reads the Mega forms, by species name, and gives them to the plain
// form of their species. It returns them, without tables.
func addMegas(data []byte, all []*species, forms map[int][]*species) ([]*species, error) {
	var list map[string][]struct {
		Name          string
		Atk, Def, Sta int
		PvPoke        string
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&list); err != nil {
		return nil, fmt.Errorf("megas.json: %w", err)
	}

	var added []*species
	seen := map[string]bool{}
	used := 0
	for _, s := range all {
		entries, ok := list[s.name]
		if !ok {
			continue
		}
		used++
		plain := forms[s.id][0]
		for _, m := range entries {
			if m.Name == "" || m.PvPoke == "" || m.Atk <= 0 || m.Def <= 0 || m.Sta <= 0 || seen[m.Name] {
				return nil, fmt.Errorf("megas.json: %s has a form without a name of its own, stats or a PvPoke id", s.name)
			}
			seen[m.Name] = true
			mega := &species{
				id: s.id, name: m.Name, megaID: m.PvPoke, known: true,
				stats: Stats{Atk: m.Atk, Def: m.Def, Sta: m.Sta},
			}
			plain.megas = append(plain.megas, mega)
			added = append(added, mega)
		}
	}
	if used != len(list) {
		return nil, fmt.Errorf("megas.json: a name is not a species")
	}
	return added, nil
}
