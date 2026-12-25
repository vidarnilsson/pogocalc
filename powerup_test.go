package main

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"
)

// Every step of the band table equals the table the owner supplied.
func TestPowerUpBandsMatchSource(t *testing.T) {
	data, err := os.ReadFile("testdata/powerup_costs.json")
	if err != nil {
		t.Fatal(err)
	}
	var source map[string]struct {
		Candy    int     `json:"candy_to_upgrade"`
		Level    float64 `json:"current_level"`
		After    float64 `json:"level_after_powering"`
		Stardust int     `json:"stardust_to_upgrade"`
		XL       int     `json:"xl_candy_to_upgrade"`
	}
	if err := json.Unmarshal(data, &source); err != nil {
		t.Fatal(err)
	}
	if len(source) != 98 { // levels 1 to 49.5
		t.Fatalf("%d steps in the source, want 98", len(source))
	}
	for key, want := range source {
		level, err := strconv.ParseFloat(key, 64)
		if err != nil || level != want.Level || want.After != level+0.5 {
			t.Fatalf("source entry %q is inconsistent: %+v", key, want)
		}
		if got := stepCost(level); got != (PowerUp{want.Stardust, want.Candy, want.XL}) {
			t.Errorf("level %g: got %+v, want %d stardust, %d candy, %d XL", level, got, want.Stardust, want.Candy, want.XL)
		}
	}
	if got := stepCost(50); got != (PowerUp{}) {
		t.Errorf("level 50 to 51 must be free, got %+v", got)
	}
}

func TestPowerUpCost(t *testing.T) {
	for _, c := range []struct {
		from, to float64
		want     PowerUp
	}{
		{1, 40, PowerUp{270000, 304, 0}},
		{40, 50, PowerUp{250000, 0, 296}},
		{1, 50, PowerUp{520000, 304, 296}},
		{1, 51, PowerUp{520000, 304, 296}}, // 50 to 51 is free
		{26, 38.5, PowerUp{157000, 172, 0}},
		{26, 34, PowerUp{84000, 80, 0}},
		{26, 51, PowerUp{436000, 214, 296}},
		{38.5, 38.5, PowerUp{}},
		{40, 30, PowerUp{}}, // going down costs nothing
	} {
		if got := powerUpCost(c.from, c.to); got != c.want {
			t.Errorf("%g to %g: got %+v, want %+v", c.from, c.to, got, c.want)
		}
	}
}
