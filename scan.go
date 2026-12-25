package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"math"
)

// maxPixels is above any real screenshot (an iPhone Pro Max is about 3.8 million,
// a 13-inch iPad Pro about 5.7 million). Decoding costs about 5 bytes a pixel, so
// this keeps one request near 40 MB.
const maxPixels = 8_000_000

var (
	errImage  = errors.New("could not load image")
	errNoName = errors.New("no usable Pokemon header")
	errNoID   = errors.New("no UUID header")
	errBadID  = errors.New("UUID was not issued by this server")
	errNoBars = errors.New("IV bars not found")
)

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

func toIV(filled, total int) int {
	return max(0, min(15, int(math.RoundToEven(float64(filled)/float64(total)*15))))
}
