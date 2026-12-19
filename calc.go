package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"
)

const (
	// usefulCPLevel is the level at which a species must reach a league's
	// minCP, with perfect IVs, to be listed for that league.
	usefulCPLevel  = 50
	maxSearchLevel = 51
)

// league is one set of CP rules.
type league struct {
	name  string
	cpCap int // math.MaxInt where there is no limit
	minCP int // species that stay below this at usefulCPLevel are not listed
}

// The leagues, as indexes into Result.Leagues and species.tables.
const (
	greatLeague = iota
	ultraLeague
	masterLeague
	numLeagues
)

var leagues = [numLeagues]league{
	greatLeague:  {"Great League", 1500, 1400},
	ultraLeague:  {"Ultra League", 2500, 2400},
	masterLeague: {"Master League", math.MaxInt, 3000},
}

// capText describes the CP limit in a page.
func (l league) capText() string {
	if l.cpCap == math.MaxInt {
		return "no CP limit"
	}
	return fmt.Sprintf("%d CP", l.cpCap)
}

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
// The operations are in the same order as on pvpivs.com, and the float64
// conversions stop the compiler from fusing them, so the floors land on the
// same side for every IV combination.
func cpAt(base Stats, iv IVs, cpm float64) (cp int, atk, def float64, hp int) {
	a, d, s := float64(base.Atk+iv.Atk), float64(base.Def+iv.Def), float64(base.Sta+iv.Sta)
	atk = float64(a * cpm)
	def = float64(d * cpm)
	hp = max(10, int(math.Floor(float64(s*cpm))))
	product := float64(float64(float64(float64(a*math.Sqrt(d))*math.Sqrt(s))*cpm) * cpm)
	return max(10, int(math.Floor(product/10))), atk, def, hp
}

// Ranking is the result for one IV combination.
type Ranking struct {
	Rank    uint16  // 0 if the combination never fits
	CP      int     // at Level
	Level   float64 // highest level that stays under the cap
	Percent float64 // stat product compared to rank 1
}

// rankTable ranks all 4096 IV combinations by stat product under cpCap, in the
// order pvpivs.com uses: the stat product rounded to a whole number, then
// attack stat (to 5 decimals), HP, CP and stamina IV, each higher first.
// The result is indexed by IVs.index(); 0 means the combination never fits.
func rankTable(base Stats, cpCap int) []Ranking {
	type row struct {
		index   int
		product float64 // exact, for the percentage
		key     float64 // rounded product and attack stat, as pvpivs builds its sort key
		hp, cp  int
		sta     int
		level   float64
	}
	rows := make([]row, 0, 4096)

	for i := range 4096 {
		iv := IVs{i >> 8, i >> 4 & 15, i & 15}
		// CP rises with level, so search downwards for the highest level that fits.
		for level := float64(maxSearchLevel); level >= 1; level -= 0.5 {
			cp, atk, def, hp := cpAt(base, iv, cpmAt(level))
			if cp <= cpCap {
				product := float64(float64(atk*def) * float64(hp))
				// pvpivs sorts by the text "<product>.<attack stat x 100000, 8 digits>".
				key, _ := strconv.ParseFloat(fmt.Sprintf("%d.%08d", int64(math.Floor(product+0.5)), int64(math.Floor(100000*atk+0.5))), 64)
				rows = append(rows, row{i, product, key, hp, cp, iv.Sta, level})
				break
			}
		}
	}

	// Stable, so that rows equal in every key keep the order they were added in.
	sort.SliceStable(rows, func(a, b int) bool {
		x, y := rows[a], rows[b]
		switch {
		case x.key != y.key:
			return x.key > y.key
		case x.hp != y.hp:
			return x.hp > y.hp
		case x.cp != y.cp:
			return x.cp > y.cp
		}
		return x.sta > y.sta
	})

	table := make([]Ranking, 4096)
	for position, r := range rows {
		table[r.index] = Ranking{uint16(position + 1), r.cp, r.level, 100 * (r.product / rows[0].product)}
	}
	return table
}
