package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// The forms listed besides a species' plain one, and which form evolves into
// which. A screenshot shows only the name, so the player picks their own form.
//
//go:embed data/forms.json
var formsJSON []byte

type formList struct {
	// By species name as shown in replies. The first is the plain form.
	Forms map[string][]struct{ Entry, Label string }
	// By pokedex.json key. A row replaces the species links of pokemon_species.csv.
	Evolutions map[string]struct{ To []string }
}

// buildForms returns every form of every species, by species id, the plain form
// first. The forms are separate from the species they are made from, with
// evolutions that lead from form to form. Tables are not set.
//
// all has every species in id order, linked to what it evolves into.
// candyByForm has the evolve costs by species id and form.
func buildForms(data []byte, all []*species, pokedex map[string]Stats, candyByForm map[int]map[string]int) (map[int][]*species, error) {
	var list formList
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&list); err != nil {
		return nil, fmt.Errorf("forms.json: %w", err)
	}

	forms := make(map[int][]*species, len(all))
	byEntry := map[string]*species{}
	used := 0
	for _, s := range all {
		plain := *s
		plain.evolutions = nil
		nodes := []*species{&plain}

		if entries, ok := list.Forms[s.name]; ok {
			used++
			if len(entries) < 2 || entries[0].Entry != s.entry || entries[0].Label != "" {
				return nil, fmt.Errorf("forms.json: %s must list %q without a label, then its other forms", s.name, s.entry)
			}
			// Every form has its own cost, so there is nothing to note.
			plain.evolve = evolveCost{Candy: formCandy(s, s.entry, candyByForm)}
			for _, f := range entries[1:] {
				stats, ok := pokedex[f.Entry]
				if !ok || f.Label == "" {
					return nil, fmt.Errorf("forms.json: %q needs a label and stats in pokedex.json", f.Entry)
				}
				nodes = append(nodes, &species{
					id: s.id, name: s.name + " (" + f.Label + ")", entry: f.Entry, stats: stats, known: true,
					evolve: evolveCost{Candy: formCandy(s, f.Entry, candyByForm)}, blocked: s.blocked,
				})
			}
		}

		for _, node := range nodes {
			if node.entry == "" { // no stats
				continue
			}
			if byEntry[node.entry] != nil {
				return nil, fmt.Errorf("forms.json: %q is listed twice", node.entry)
			}
			byEntry[node.entry] = node
		}
		forms[s.id] = nodes
	}
	if used != len(list.Forms) {
		return nil, fmt.Errorf("forms.json: forms has a name that is not a species")
	}

	used = 0
	for _, s := range all {
		for _, node := range forms[s.id] {
			row, ok := list.Evolutions[node.entry]
			if !ok {
				// Which form a form evolves into must not be guessed.
				if len(forms[s.id]) > 1 && len(s.evolutions) > 0 {
					return nil, fmt.Errorf("forms.json: no evolutions row for %q", node.entry)
				}
				for _, child := range s.evolutions {
					node.evolutions = append(node.evolutions, forms[child.id][0])
				}
				continue
			}
			used++
			for _, entry := range row.To {
				to := byEntry[entry]
				if to == nil || !slices.ContainsFunc(s.evolutions, func(c *species) bool { return c.id == to.id }) {
					return nil, fmt.Errorf("forms.json: %q does not evolve into %q", node.entry, entry)
				}
				node.evolutions = append(node.evolutions, to)
			}
		}
	}
	if used != len(list.Evolutions) {
		return nil, fmt.Errorf("forms.json: evolutions has a row for an unlisted form")
	}
	return forms, nil
}

// formCandy is what evolving a form costs: the cost table's figure for that
// form, or else the species' usual cost.
func formCandy(s *species, entry string, byForm map[int]map[string]int) int {
	_, form, _ := strings.Cut(entry, " (")
	form = strings.ReplaceAll(strings.TrimSuffix(form, ")"), " ", "_")
	if candy, ok := byForm[s.id][form]; ok {
		return candy
	}
	return s.evolve.Candy
}

// formLabel is what the button for a form says: its label, or for a plain form
// whatever pokedex.json has in brackets, or else "Normal".
func formLabel(s *species) string {
	for _, name := range []string{s.name, s.entry} {
		if _, form, ok := strings.Cut(name, " ("); ok {
			return strings.TrimSuffix(form, ")")
		}
	}
	return "Normal"
}

// formsToChoose returns the forms a player can pick between for a name, or nil.
// The two Nidoran are species of their own, not forms.
func (d *Dex) formsToChoose(name string) []*species {
	found := d.find(name)
	if len(found) != 1 || len(d.forms[found[0].id]) < 2 {
		return nil
	}
	return d.forms[found[0].id]
}

// findForms is find with every form of each match, the plain form first.
func (d *Dex) findForms(name string) []*species {
	var found []*species
	for _, s := range d.find(name) {
		found = append(found, d.forms[s.id]...)
	}
	return found
}
