package main

import (
	"math"
	"sort"
)

const (
	greatLeagueCap = 1500
	// minUsefulCP hides species that cannot get this high at level 50,
	// even with perfect IVs.
	minUsefulCP    = 1400
	usefulCPLevel  = 50
	maxSearchLevel = 51
)

// Stats are a species' base stats.
type Stats struct {
	Atk int `json:"atk"`
	Def int `json:"def"`
	Sta int `json:"sta"`
}

// IVs are ordered attack, defense, HP.
type IVs struct{ Atk, Def, Sta int }

func (iv IVs) index() int { return iv.Atk<<8 | iv.Def<<4 | iv.Sta }

func cpmAt(level float64) float64 { return cpmTable[int((level-1)*2)] }

// cpAt returns CP and the battle stats at a given CP multiplier.
// The float64 conversions stop the compiler from fusing operations, which
// keeps results identical to the Python version.
func cpAt(base Stats, iv IVs, cpm float64) (cp int, atk, def float64, hp int) {
	atk = float64(float64(base.Atk+iv.Atk) * cpm)
	def = float64(float64(base.Def+iv.Def) * cpm)
	sta := float64(float64(base.Sta+iv.Sta) * cpm)
	hp = max(10, int(math.Floor(sta)))
	cp = int(math.Floor(float64(float64(atk*math.Sqrt(def))*math.Sqrt(sta)) / 10))
	return max(10, cp), atk, def, hp
}

// Ranking is the result for one IV combination.
type Ranking struct {
	Rank    uint16  // 0 if the combination never fits
	CP      int     // at Level
	Level   float64 // highest level that stays under the cap
	Percent float64 // stat product compared to rank 1
}

// rankTable ranks all 4096 IV combinations by stat product under cpCap.
// The result is indexed by IVs.index(); 0 means the combination never fits.
func rankTable(base Stats, cpCap int) []Ranking {
	type row struct {
		index   int
		product float64
		cp      int
		level   float64
	}
	rows := make([]row, 0, 4096)

	for i := range 4096 {
		iv := IVs{i >> 8, i >> 4 & 15, i & 15}
		// CP rises with level, so search downwards for the highest level that fits.
		for level := float64(maxSearchLevel); level >= 1; level -= 0.5 {
			cp, atk, def, hp := cpAt(base, iv, cpmAt(level))
			if cp <= cpCap {
				rows = append(rows, row{i, float64(float64(atk*def) * float64(hp)), cp, level})
				break
			}
		}
	}

	// Equal stat products are ordered by CP, higher first, as on pvpivs.com.
	// Stable, so that rows equal in both keep the order they were added in.
	sort.SliceStable(rows, func(a, b int) bool {
		if rows[a].product != rows[b].product {
			return rows[a].product > rows[b].product
		}
		return rows[a].cp > rows[b].cp
	})

	table := make([]Ranking, 4096)
	for position, r := range rows {
		table[r.index] = Ranking{uint16(position + 1), r.cp, r.level, 100 * r.product / rows[0].product}
	}
	return table
}
