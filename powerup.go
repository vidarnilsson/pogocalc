package main

// PowerUp is what it costs to power up: stardust, candy, and XL candy (from level 40).
type PowerUp struct{ Stardust, Candy, XL int }

// powerUpBands holds the cost of one power-up (half a level) for regular Pokemon.
// A band applies to the levels from the previous band's limit up to its own.
// The numbers come from a table the owner supplied and checked against the game
// on 2026-12-25; testdata/powerup_costs.json is that table, and a test compares
// every step with it. Going from level 50 to 51 is the Best Buddy boost and is free.
var powerUpBands = []struct {
	below               float64
	stardust, candy, xl int
}{
	{3, 200, 1, 0}, {5, 400, 1, 0}, {7, 600, 1, 0}, {9, 800, 1, 0}, {11, 1000, 1, 0},
	{13, 1300, 2, 0}, {15, 1600, 2, 0}, {17, 1900, 2, 0}, {19, 2200, 2, 0}, {21, 2500, 2, 0},
	{23, 3000, 3, 0}, {25, 3500, 3, 0}, {26, 4000, 3, 0}, {27, 4000, 4, 0}, {29, 4500, 4, 0},
	{31, 5000, 4, 0}, {33, 6000, 6, 0}, {35, 7000, 8, 0}, {37, 8000, 10, 0}, {39, 9000, 12, 0},
	{40, 10000, 15, 0},
	{41, 10000, 0, 10}, {42, 11000, 0, 10}, {43, 11000, 0, 12}, {44, 12000, 0, 12},
	{45, 12000, 0, 15}, {46, 13000, 0, 15}, {47, 13000, 0, 17}, {48, 14000, 0, 17},
	{49, 14000, 0, 20}, {50, 15000, 0, 20},
	{51, 0, 0, 0},
}

// stepCost is the cost of the power-up from level to level+0.5.
func stepCost(level float64) PowerUp {
	for _, band := range powerUpBands {
		if level < band.below {
			return PowerUp{band.stardust, band.candy, band.xl}
		}
	}
	return PowerUp{}
}

// powerUpCost is the cost of powering up from one level to another. It is zero
// if to is not above from.
func powerUpCost(from, to float64) (total PowerUp) {
	for l := from; l < to; l += 0.5 {
		step := stepCost(l)
		total.Stardust += step.Stardust
		total.Candy += step.Candy
		total.XL += step.XL
	}
	return total
}

const xlStartLevel = 40

// xlCandy returns the XL candy needed to power up from level 40 to level, for a
// regular and a shadow Pokemon. It is zero up to level 40. A shadow Pokemon pays
// ceil(1.2 x regular) per power-up, so the two are summed separately instead of
// scaling a total.
func xlCandy(level float64) (regular, shadow int) {
	for l := float64(xlStartLevel); l < level; l += 0.5 {
		x := stepCost(l).XL
		regular += x
		shadow += (6*x + 4) / 5 // ceil(1.2 x)
	}
	return regular, shadow
}
