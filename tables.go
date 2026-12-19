package main

import (
	"runtime"
	"sync"
)

// ivTable is the precomputed ranking of one species, 4 bytes per IV combination.
type ivTable struct {
	base  Stats
	rank  [4096]uint16
	level [4096]uint8 // half levels above level 1
	best  float64     // stat product of rank 1
}

func statProduct(base Stats, iv IVs, level float64) (cp int, product float64) {
	cp, atk, def, hp := cpAt(base, iv, cpmAt(level))
	return cp, float64(float64(atk*def) * float64(hp))
}

func newIVTable(base Stats, cpCap int) *ivTable {
	t := &ivTable{base: base}
	for i, r := range rankTable(base, cpCap) {
		if r.Rank == 0 {
			continue
		}
		t.rank[i], t.level[i] = r.Rank, uint8((r.Level-1)*2)
		if r.Rank == 1 {
			_, t.best = statProduct(base, IVs{i >> 8, i >> 4 & 15, i & 15}, r.Level)
		}
	}
	return t
}

// lookup returns the same result as rankTable, without ranking again.
func (t *ivTable) lookup(iv IVs) Ranking {
	i := iv.index()
	if t.rank[i] == 0 {
		return Ranking{}
	}
	level := 1 + float64(t.level[i])/2
	cp, product := statProduct(t.base, iv, level)
	return Ranking{t.rank[i], cp, level, 100 * (product / t.best)}
}

// buildTables computes a table for every species and league it can appear in,
// using all CPU cores.
func buildTables(all map[string]*species) {
	type job struct {
		s      *species
		league int
	}
	work := make(chan job)
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for j := range work {
				// Each job writes its own array element, so no lock is needed.
				j.s.tables[j.league] = newIVTable(j.s.stats, leagues[j.league].cpCap)
			}
		})
	}
	for _, s := range all {
		if !s.known {
			continue
		}
		cp, _, _, _ := cpAt(s.stats, IVs{15, 15, 15}, cpmAt(usefulCPLevel))
		for l, rules := range leagues {
			if cp >= rules.minCP {
				work <- job{s, l}
			}
		}
	}
	close(work)
	wg.Wait()
}
