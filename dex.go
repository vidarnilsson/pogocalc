package main

import (
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

//go:embed data/pokedex.json
var pokedexJSON []byte

// From https://github.com/PokeAPI/pokeapi (data/v2/csv/pokemon_species.csv).
//
//go:embed data/pokemon_species.csv
var speciesCSV string

// Forms used for species that have no plain entry in pokedex.json and whose
// forms have different stats. Other such species use any form (same stats).
var defaultForms = map[string]string{
	"wormadam": "Plant", "giratina": "Altered", "shaymin": "Land",
	"darmanitan": "Standard", "tornadus": "Incarnate", "thundurus": "Incarnate",
	"landorus": "Incarnate", "enamorus": "Incarnate", "meloetta": "Aria",
	"aegislash": "Shield", "pumpkaboo": "Average", "gourgeist": "Average",
	"zygarde": "Fifty percent", "hoopa": "Confined", "lycanroc": "Midday",
	"wishiwashi": "Solo", "eiscue": "Ice", "indeedee": "Male",
	"zacian": "Hero", "zamazenta": "Hero", "palafin": "Zero",
}

type species struct {
	id         int    // in pokemon_species.csv
	name       string // as shown in replies
	entry      string // its pokedex.json key, with the form in brackets, for links
	stats      Stats
	known      bool // false if pokedex.json has no stats for it
	evolutions []*species
	megas      []*species           // Mega and Primal forms, on the forms replies walk
	megaID     string               // PvPoke id of a Mega or Primal form, "" for others
	evolve     evolveCost           // what it costs to evolve this species, if it can
	blocked    string               // set instead of evolve if its evolution cannot be done with candy
	tables     [numLeagues]*ivTable // nil where the species is never listed
}

// Dex holds species by normalized name, and their forms by species id.
type Dex struct {
	byKey map[string]*species
	forms map[int][]*species // the plain form first; what replies walk
	names []string           // every species with stats, sorted
}

var accents = strings.NewReplacer("é", "e", "É", "e", "♀", "f", "♂", "m")

// normalize makes "Flabébé", "Jangmo-o" and "Mr. Mime" comparable however
// they were written or read.
func normalize(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, accents.Replace(name))
}

func loadDex() (*Dex, error) {
	var pokedex map[string]Stats
	if err := json.Unmarshal(pokedexJSON, &pokedex); err != nil {
		return nil, fmt.Errorf("pokedex.json: %w", err)
	}

	records, err := csv.NewReader(strings.NewReader(speciesCSV)).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("pokemon_species.csv: %w", err)
	}
	column := map[string]int{}
	for i, title := range records[0] {
		column[title] = i
	}

	// Look up entries by normalized name, plain entries and forms separately.
	plain := map[string]string{}
	forms := map[string]string{}
	for key := range pokedex {
		base, form, isForm := strings.Cut(key, " (")
		k := normalize(base)
		if !isForm {
			plain[k] = key
			continue
		}
		// Pick the alphabetically first form, so the choice is repeatable.
		if old, ok := forms[k]; !ok || key < old {
			forms[k] = key
		}
		if strings.TrimSuffix(form, ")") == defaultForms[k] {
			plain[k] = key
		}
	}

	dex := &Dex{byKey: map[string]*species{}}
	byID := map[int]*species{}
	for _, rec := range records[1:] {
		id, err := strconv.Atoi(rec[column["id"]])
		if err != nil {
			return nil, fmt.Errorf("pokemon_species.csv: bad id: %w", err)
		}
		slug := rec[column["identifier"]]
		k := normalize(slug)
		entry, ok := plain[k]
		if !ok {
			entry, ok = forms[k]
		}
		s := &species{id: id, name: slug}
		if ok {
			base, _, _ := strings.Cut(entry, " (")
			s.name, s.entry, s.stats, s.known = base, entry, pokedex[entry], true
		}
		byID[id] = s
		dex.byKey[k] = s
	}

	costs, candyByForm, err := loadEvolutionCosts()
	if err != nil {
		return nil, err
	}
	for id, s := range byID {
		s.evolve, s.blocked = costs[id], evolveBlocked[id]
	}

	// Link evolutions in id order, which also fixes their order in replies.
	var all []*species
	for _, rec := range records[1:] {
		id, _ := strconv.Atoi(rec[column["id"]])
		all = append(all, byID[id])
		from, err := strconv.Atoi(rec[column["evolves_from_species_id"]])
		if err != nil {
			continue // not evolved from anything
		}
		byID[from].evolutions = append(byID[from].evolutions, byID[id])
	}

	dex.forms, err = buildForms(formsJSON, all, pokedex, candyByForm)
	if err != nil {
		return nil, err
	}
	// The plain forms share the tables of their species, the others need their own.
	ranked := slices.Clone(all)
	for _, s := range all {
		ranked = append(ranked, dex.forms[s.id][1:]...)
	}
	megas, err := addMegas(megasJSON, all, dex.forms)
	if err != nil {
		return nil, err
	}
	buildTables(append(ranked, megas...))
	for _, s := range all {
		dex.forms[s.id][0].tables = s.tables
		if s.known {
			dex.names = append(dex.names, s.name)
		}
	}
	slices.Sort(dex.names)
	return dex, nil
}

// find returns the species matching a name read from a screenshot by the phone.
func (d *Dex) find(name string) []*species {
	k := normalize(name)
	if s, ok := d.byKey[k]; ok {
		return []*species{s}
	}
	// OCR cannot reliably read the gender sign, so offer both Nidoran.
	if strings.HasPrefix(k, "nidoran") {
		return []*species{d.byKey["nidoranf"], d.byKey["nidoranm"]}
	}
	return nil
}

// displayName gives one spelling per Pokemon, so that statistics group them.
func (d *Dex) displayName(read string) string {
	switch found := d.find(read); len(found) {
	case 0:
		return read
	case 1:
		return found[0].name
	}
	return "Nidoran" // gender unknown
}

var errUnknownSpecies = errors.New("unknown species")

// noStatsError means the species is known but pokedex.json has no stats for it.
type noStatsError struct{ name string }

func (e noStatsError) Error() string { return "no stats for " + e.name }

// Result is one Pokemon in a reply. A league where the species is not listed
// has a zero Ranking, whose Rank is 0.
type Result struct {
	Name    string
	Entry   string // its pokedex.json key, for the PvPoke link
	MegaID  string // set instead of Entry for a Mega or Primal form: its PvPoke id
	Leagues [numLeagues]Ranking
}

// Results ranks every form of the given Pokemon, everything those can evolve
// into and their Mega forms, in every league. Those not listed in any league are
// left out.
func (d *Dex) Results(name string, iv IVs) ([]Result, error) {
	queue := d.findForms(name)
	if queue == nil {
		return nil, fmt.Errorf("%w: %q", errUnknownSpecies, name)
	}
	return rank(queue, iv)
}

// rank is Results for the given forms. It takes over the slice.
func rank(queue []*species, iv IVs) ([]Result, error) {
	// Without stats and without evolutions there is nothing to rank.
	if first := queue[0]; len(queue) == 1 && !first.known && len(first.evolutions) == 0 {
		return nil, noStatsError{first.name}
	}

	var results []Result
	for i := 0; i < len(queue); i++ {
		s := queue[i]
		queue = append(queue, s.evolutions...)
		queue = append(queue, s.megas...)
		result := Result{Name: s.name, Entry: s.entry, MegaID: s.megaID}
		listed := false
		for l, table := range s.tables {
			if table == nil {
				continue
			}
			if r := table.lookup(iv); r.Rank > 0 {
				result.Leagues[l], listed = r, true
			}
		}
		if listed {
			results = append(results, result)
		}
	}
	return results, nil
}
