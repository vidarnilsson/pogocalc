package main

import (
	"fmt"
	"image"
)

// Pixel classes.
const (
	other = iota
	empty // light gray, the unfilled part of a bar
	fill  // orange, or pink when the bar is full
)

// classify uses OpenCV's HSV scale: hue 0-180, saturation and value 0-255.
// It avoids divisions until a pixel could be orange or pink.
func classify(r, g, b uint8) uint8 {
	hi, lo := max(r, g, b), min(r, g, b)
	v, d := int(hi), int(hi)-int(lo)
	if v >= 200 && v <= 245 && d*255 <= 25*v { // saturation <= 25
		return empty
	}
	// Orange and pink both have red as the largest channel.
	if v < 180 || hi != r || d*255 < 60*v {
		return other
	}
	h := 30 * (int(g) - int(b)) / d // hue in OpenCV units, -30..30 here
	if h < 0 {
		h += 180
	}
	orange := h >= 10 && h <= 25 && d*255 >= 120*v
	pink := (h <= 8 || h >= 170) && d*255 <= 200*v // hue wraps at 180
	if orange || pink {
		return fill
	}
	return other
}

// A screenshot has only a few bar-shaped blobs. Comparing every three gets slow
// with thousands, so images with more than this are given up on.
const maxBarCandidates = 50

type box struct{ x0, y0, x1, y1 int } // half-open

func (b box) w() int { return b.x1 - b.x0 }
func (b box) h() int { return b.y1 - b.y0 }

// findBars returns every bar-shaped blob and the three IV bars among them.
func findBars(img *image.RGBA) (cands, bars []box) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	bridge := max(3, w/40) // widest gap (divider) to bridge
	minRun := w / 4        // a bar is at least this long

	// Each row: long runs of bar pixels, bridging short gaps. Runs that overlap
	// a run in the row above join that blob, which gives the same blobs as a
	// horizontal closing followed by connected-component labelling.
	var blobs []box
	var open []int // indices of blobs that had a run in the previous row
	for y := range h {
		var next []int
		start, last := -1, -1
		flush := func() {
			if start < 0 || last-start+1 < minRun {
				return
			}
			run := box{start, y, last + 1, y + 1}
			for _, i := range open {
				if b := &blobs[i]; run.x0 < b.x1 && b.x0 < run.x1 {
					b.x0, b.x1, b.y1 = min(b.x0, run.x0), max(b.x1, run.x1), y+1
					next = append(next, i)
					return
				}
			}
			blobs = append(blobs, run)
			next = append(next, len(blobs)-1)
		}
		row := img.Pix[y*img.Stride:]
		for x := range w {
			if classify(row[4*x], row[4*x+1], row[4*x+2]) == other {
				continue
			}
			if start >= 0 && x-last > bridge {
				flush()
				start = -1
			}
			if start < 0 {
				start = x
			}
			last = x
		}
		flush()
		open = next
	}

	for _, b := range blobs {
		if b.h() >= 2 && b.w() >= 8*b.h() {
			cands = append(cands, b) // already in top-to-bottom order
		}
	}

	if len(cands) > maxBarCandidates {
		return cands, nil
	}

	// The three IV bars share left edge and width and are evenly spaced.
	tol := max(2, w/50)
	near := func(a, b, t int) bool { return a-b <= t && b-a <= t }
	for i := range cands {
		for j := i + 1; j < len(cands); j++ {
			for k := j + 1; k < len(cands); k++ {
				a, b, c := cands[i], cands[j], cands[k]
				d1, d2 := b.y0-a.y0, c.y0-b.y0
				if near(a.x0, b.x0, tol) && near(a.x0, c.x0, tol) &&
					near(a.w(), b.w(), tol) && near(a.w(), c.w(), tol) &&
					near(d1, d2, max(2, d1/5)) {
					return cands, []box{a, b, c}
				}
			}
		}
	}
	return cands, nil
}

// fillEnd is the x just past the last filled pixel on the bar's middle row.
func fillEnd(img *image.RGBA, b box) int {
	y := (b.y0 + b.y1) / 2
	row := img.Pix[y*img.Stride:]
	for x := b.x1 - 1; x >= b.x0; x-- {
		if classify(row[4*x], row[4*x+1], row[4*x+2]) == fill {
			return x + 1
		}
	}
	return b.x0
}

func readIVs(img *image.RGBA) (IVs, error) {
	cands, bars := findBars(img)
	if bars == nil {
		return IVs{}, fmt.Errorf("%w: %d candidates, no consistent triple", errNoBars, len(cands))
	}
	var ivs [3]int
	for i, b := range bars {
		ivs[i] = toIV(fillEnd(img, b)-b.x0, b.w())
	}
	return IVs{ivs[0], ivs[1], ivs[2]}, nil
}
