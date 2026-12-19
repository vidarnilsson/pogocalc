package main

// XL candy needed per power-up (half a level) for regular and shadow Pokemon.
// Counting starts at level 40. Going from level 50 to 51 costs no XL candy.
// Verified by hand against the game on 2026-12-19. Shadow Pokemon pay
// ceil(1.2 x regular) per power-up, so the two are summed separately instead of
// scaling a total.
var xlBands = []struct {
	below           float64 // applies to levels from the previous band up to here
	regular, shadow int
}{
	{42, 10, 12},
	{44, 12, 15},
	{46, 15, 18},
	{48, 17, 21},
	{50, 20, 24},
	{51, 0, 0},
}

const xlStartLevel = 40

// xlCandy returns the XL candy needed to power up from level 40 to level, for a
// regular and a shadow Pokemon. It is zero up to level 40.
func xlCandy(level float64) (regular, shadow int) {
	for l := float64(xlStartLevel); l < level; l += 0.5 {
		for _, band := range xlBands {
			if l < band.below {
				regular += band.regular
				shadow += band.shadow
				break
			}
		}
	}
	return regular, shadow
}
