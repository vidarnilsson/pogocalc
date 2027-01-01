package main

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
)

var (
	errNoCP  = errors.New("no CP header")
	errBadCP = errors.New("CP header is not a number from 10 to 9999")
)

// cpMismatchError means no level gives the typed CP for these IVs, so the CP or
// the IVs were misread.
type cpMismatchError struct{ name string }

func (e cpMismatchError) Error() string { return "no level gives that CP for " + e.name }

const (
	lowestCP  = 10 // CP never goes below this
	highestCP = 9999
)

// levelsForCP returns every level, from 1 to 51, at which a Pokemon with these
// IVs has exactly this CP. It is usually one. Level 51 is included because a
// Best Buddy shows its boosted CP.
func levelsForCP(base Stats, iv IVs, cp int) []float64 {
	var levels []float64
	for l := 1.0; l <= maxSearchLevel; l += 0.5 {
		if got, _, _, _ := cpAt(base, iv, cpmAt(l)); got == cp {
			levels = append(levels, l)
		}
	}
	return levels
}

// What a card says about one Pokemon in one league.
const (
	kindCosts   = iota // what it costs to get there
	kindThere          // already at the best level, nothing to power up
	kindOver           // over the CP cap, so it cannot be used in this league
	kindBlocked        // its evolution cannot be done with candy, or at all yet
)

// MaxOutEntry is one Pokemon in one league.
type MaxOutEntry struct {
	Name, Entry string // as in Result
	League      int
	Kind        int
	Level       float64 // the player's level, read from the CP for this form
	Evolves     bool    // it is an evolution of the Pokemon the player has
	CPNow       int     // at the player's level, after evolving
	CPGoal      int     // at Target
	Target      float64 // the highest level that stays under the league's cap
	Evolve      int     // candy to evolve, along the whole path
	Cost        PowerUp // to power up from the player's level to Target
	Line        string  // what is said instead of costs (kindOver, kindBlocked)
	Notes       []string
}

// MaxOutResult is everything the reply needs. Entries are in the order of
// Results: the Pokemon itself, then what it evolves into.
type MaxOutResult struct {
	Name        string
	Level       float64   // 0 if the forms give different levels for the CP
	OtherLevels []float64 // other levels that give the same CP, which is rare
	Leagues     [numLeagues][]MaxOutEntry
}

// path is one species on the way from the Pokemon the player has, with what it
// costs to get there.
type path struct {
	s       *species
	level   float64 // the player's level
	evolved bool    // s is not what the player has
	candy   int
	notes   []string
	blocked string
	raised  bool // purifying raises its level
	mega    bool // s is a Mega form of the Pokemon before it
}

// MaxOut works out what it costs to evolve the Pokemon and power it up to the
// best level for each league, given its IVs and its CP. The level is found from
// the CP, for every form the name can be. Forms that cannot have that CP are
// left out.
func (d *Dex) MaxOut(name string, iv IVs, cp int) (*MaxOutResult, error) {
	roots := d.findForms(name)
	if roots == nil {
		return nil, fmt.Errorf("%w: %q", errUnknownSpecies, name)
	}
	return maxOut(roots, d.displayName(name), iv, iv, cp, regularRate, false)
}

// maxOut is MaxOut for the given forms. The level is found from the CP with the
// IVs the Pokemon has now; the costs are for the IVs it will have, which differ
// if it is going to be purified. With megas, Mega forms are costed too: they are
// powered up like the Pokemon itself, to the level where the Mega fits the cap.
// Mega Energy is not counted.
func maxOut(roots []*species, name string, now, then IVs, cp int, rate costRate, megas bool) (*MaxOutResult, error) {
	res := &MaxOutResult{Name: name}
	var queue []path
	var levels []float64 // of the first form that matches
	agree := true
	for _, root := range roots {
		if !root.known {
			if len(roots) == 1 {
				return nil, noStatsError{root.name} // its level cannot be found
			}
			continue
		}
		found := levelsForCP(root.stats, now, cp)
		if len(found) == 0 {
			continue
		}
		if levels == nil {
			levels = found
		} else if !slices.Equal(levels, found) {
			agree = false
		}
		// The lowest level, so the player never plans for less than it costs.
		queue = append(queue, path{s: root, level: max(found[0], rate.minLevel), raised: found[0] < rate.minLevel})
	}
	if queue == nil {
		return nil, cpMismatchError{res.Name}
	}
	if agree {
		res.Level, res.OtherLevels = levels[0], levels[1:]
	}
	res.add(queue, then, rate, megas)
	return res, nil
}

// add walks from the forms the player may have through everything they evolve
// into, in the same order as Results.
func (res *MaxOutResult) add(queue []path, iv IVs, rate costRate, megas bool) {
	for i := 0; i < len(queue); i++ {
		p := queue[i]
		for _, child := range p.s.evolutions {
			next := path{s: child, level: p.level, raised: p.raised, evolved: true, candy: p.candy, notes: slices.Clone(p.notes), blocked: p.blocked}
			switch {
			case p.blocked != "": // already blocked further up
			case p.s.blocked != "":
				next.blocked = p.s.blocked
			case p.s.evolve.Candy == 0: // no cost known: do not guess one
				next.blocked = cantEvolveYet
			default:
				next.candy += p.s.evolve.Candy * rate.evolveNum / rate.evolveDen
				if note := p.s.evolve.Note; note != "" && !slices.Contains(next.notes, note) {
					next.notes = append(next.notes, note)
				}
			}
			queue = append(queue, next)
		}
		if megas {
			for _, m := range p.s.megas {
				form := p // same level, candy and notes
				form.s, form.mega = m, true
				queue = append(queue, form)
			}
		}
		for l, table := range p.s.tables {
			if table == nil {
				continue
			}
			best := table.lookup(iv)
			if best.Rank == 0 {
				continue
			}
			res.Leagues[l] = append(res.Leagues[l], entryFor(p, l, iv, best, rate))
		}
	}
}

func entryFor(p path, l int, iv IVs, best Ranking, rate costRate) MaxOutEntry {
	level, evolves := p.level, p.evolved
	cpNow, _, _, _ := cpAt(p.s.stats, iv, cpmAt(level))
	e := MaxOutEntry{
		Name: p.s.name, Entry: p.s.entry, League: l, Level: level, Evolves: evolves,
		CPNow: cpNow, CPGoal: best.CP, Target: best.Level, Evolve: p.candy,
	}
	switch {
	case p.blocked != "":
		e.Kind, e.Line, e.Evolve = kindBlocked, p.blocked, 0
	case level > best.Level:
		e.Kind, e.Evolve = kindOver, 0
		if p.mega {
			e.Line = fmt.Sprintf("Mega Evolved it has CP %d at Lv %s, over the %s cap of %d.", cpNow, fmtLevel(level), leagues[l].name, leagues[l].cpCap)
		} else if evolves {
			e.Line = fmt.Sprintf("Evolving takes it to CP %d at Lv %s, over the %s cap of %d.", cpNow, fmtLevel(level), leagues[l].name, leagues[l].cpCap)
		} else if p.raised {
			e.Line = fmt.Sprintf("Purifying takes it to CP %d at Lv %s, over the %s cap of %d.", cpNow, fmtLevel(level), leagues[l].name, leagues[l].cpCap)
		} else {
			e.Line = fmt.Sprintf("Already CP %d, over the %s cap of %d.", cpNow, leagues[l].name, leagues[l].cpCap)
		}
	case level == best.Level:
		e.Kind, e.Notes = kindThere, p.notes
	default:
		e.Kind, e.Cost, e.Notes = kindCosts, rate.powerUp(level, best.Level), p.notes
	}
	if p.raised && e.Kind != kindOver {
		e.Notes = append(slices.Clone(e.Notes), "Purifying raises it to Lv "+fmtLevel(rate.minLevel)+".")
	}
	return e
}

// levelSummary is the max-out line of the log.
func levelSummary(level float64) string {
	if level == 0 {
		return "level differs by form"
	}
	return "Lv " + fmtLevel(level)
}

// fmtLevel prints 26 as "26" and 38.5 as "38.5".
func fmtLevel(level float64) string { return strconv.FormatFloat(level, 'g', -1, 64) }

// clientCP reads the CP the player typed into the Shortcut.
func clientCP(header string) (int, error) {
	if header == "" {
		return 0, errNoCP
	}
	cp, err := strconv.Atoi(header)
	if err != nil || len(header) > 4 || cp < lowestCP || cp > highestCP {
		return 0, errBadCP
	}
	return cp, nil
}
