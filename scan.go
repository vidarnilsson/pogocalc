package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// Screen regions as fractions of the screenshot, taken from img_processor.py.
const (
	textBoxTop  = 0.87
	panelTop    = 0.743
	panelBottom = 0.867
	panelLeft   = 0.114
	panelRight  = 0.470
	badgeOffset = 0.029
	badgeCheckX = 0.053
	badgeCheckY = 0.886

	maxPixels = 20_000_000 // far above any phone screen
)

var fallbackBarY = [3]float64{0.22, 0.56, 0.89} // attack, defense, HP

func decodeScreenshot(data []byte) (*image.RGBA, error) {
	// Check the size before decoding, so a tiny file cannot claim huge memory.
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errImage, err)
	}
	if config.Width*config.Height > maxPixels {
		return nil, fmt.Errorf("%w: too large, %dx%d", errImage, config.Width, config.Height)
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errImage, err)
	}
	img := image.NewRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	draw.Draw(img, img.Bounds(), src, src.Bounds().Min, draw.Src)
	return img, nil
}

// grayAt uses the same fixed-point weights as OpenCV.
func grayAt(img *image.RGBA, x, y int) uint8 {
	c := img.RGBAAt(x, y)
	return uint8((int(c.R)*4899 + int(c.G)*9617 + int(c.B)*1868 + 8192) >> 14)
}

// readText runs Tesseract on the text box at the bottom of the screen.
func readText(ctx context.Context, img *image.RGBA) (string, error) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	top := int(float64(h) * textBoxTop)
	region := image.NewGray(image.Rect(0, 0, w, h-top))
	for y := top; y < h; y++ {
		for x := range w {
			region.Pix[(y-top)*region.Stride+x] = grayAt(img, x, y)
		}
	}

	var input, output, stderr bytes.Buffer
	if err := png.Encode(&input, region); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "tesseract", "stdin", "stdout")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = &input, &output, &stderr
	// One thread each: parallel requests otherwise fight over the same cores.
	cmd.Env = append(os.Environ(), "OMP_THREAD_LIMIT=1")
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("tesseract: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return output.String(), nil
}

var thisWas = regexp.MustCompile(`(?i)This\s+(.+?)\s+was`)

var (
	errImage  = errors.New("could not load image")
	errNoName = errors.New("name not found in screenshot text")
	errNoBars = errors.New("IV bars not found")
)

// parseName finds the species in "This <name> was caught on ...". Names can be
// several words ("Mr. Mime"), so it takes the longest known one.
func (d *Dex) parseName(text string) (string, error) {
	words := strings.Fields(text)
	for i, word := range words {
		if word != "This" || i+1 >= len(words) {
			continue
		}
		for n := min(3, len(words)-i-1); n >= 1; n-- {
			if name := strings.Join(words[i+1:i+1+n], " "); d.find(name) != nil {
				return name, nil
			}
		}
		return words[i+1], nil // unknown, but worth logging
	}
	if m := thisWas.FindStringSubmatch(text); m != nil {
		return m[1], nil
	}
	return "", errNoName
}

// countBar counts filled and empty IV bar pixels on one row of the panel.
func countBar(img *image.RGBA, panel image.Rectangle, y int) (filled, empty int) {
	for x := panel.Min.X; x < panel.Max.X; x++ {
		c := img.RGBAAt(x, panel.Min.Y+y)
		r, g, b := c.R, c.G, c.B
		switch {
		case r > 200 && g < 180 && b > 100, r > 200 && g > 130 && g < 200 && b < 150:
			filled++ // pink or orange
		case r > 200 && r < 240 && g > 200 && g < 240 && b > 200 && b < 240:
			empty++ // light gray
		}
	}
	return filled, empty
}

func toIV(filled, total int) int {
	return max(0, min(15, int(math.RoundToEven(float64(filled)/float64(total)*15))))
}

func readIVs(img *image.RGBA) (IVs, error) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	fw, fh := float64(w), float64(h)

	// The appraisal badge shifts the panel upwards.
	offset := 0
	if grayAt(img, min(int(fw*badgeCheckX), w-1), min(int(fh*badgeCheckY), h-1)) > 200 {
		offset = int(fh * badgeOffset)
	}
	panel := image.Rect(
		int(fw*panelLeft), int(fh*panelTop)-offset,
		int(fw*panelRight), int(fh*panelBottom)-offset,
	).Intersect(img.Bounds())
	width, height := panel.Dx(), panel.Dy()
	enough := float64(width) * 0.4 // a bar row has at least this many bar pixels

	type row struct{ y, filled, empty int }
	var bars [][]row
	var current []row
	flush := func() {
		if len(current) >= 5 { // minimum bar thickness
			bars = append(bars, current)
		}
		current = nil
	}
	for y := range height {
		filled, empty := countBar(img, panel, y)
		if float64(filled+empty) <= enough {
			continue
		}
		if len(current) > 0 && y-current[len(current)-1].y > 5 {
			flush()
		}
		current = append(current, row{y, filled, empty})
	}
	flush()

	ivs := make([]int, 0, 3)
	for _, bar := range bars[:min(3, len(bars))] {
		filled, total := 0, 0
		for _, r := range bar[len(bar)/4 : len(bar)*3/4] { // middle rows
			filled += r.filled
			total += r.filled + r.empty
		}
		ivs = append(ivs, toIV(filled, total))
	}

	// Fewer than three bars found: look around the expected positions.
	for len(ivs) < 3 {
		expected := int(float64(height) * fallbackBarY[len(ivs)])
		iv := -1
		for d := -20; d <= 20; d += 2 {
			y := expected + d
			if y < 0 || y >= height {
				continue
			}
			if filled, empty := countBar(img, panel, y); float64(filled+empty) > enough {
				iv = toIV(filled, filled+empty)
				break
			}
		}
		if iv < 0 {
			return IVs{}, errNoBars
		}
		ivs = append(ivs, iv)
	}
	return IVs{ivs[0], ivs[1], ivs[2]}, nil
}
