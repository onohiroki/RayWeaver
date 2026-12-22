package render

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"github.com/gogpu/gg"
)

func nonWhiteBounds(img image.Image) (minX, minY, maxX, maxY int, count int) {
	b := img.Bounds()
	minX, minY = b.Max.X, b.Max.Y
	maxX, maxY = -1, -1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			if r > 0xf8f8 && g > 0xf8f8 && bl > 0xf8f8 {
				continue
			}
			count++
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
		}
	}
	return
}

func TestDrawLensPanelsContextSingleMatchesPNGBounds(t *testing.T) {
	cfg := Config{Surfaces: panelSurfaces(20, 10)}
	panels := []Panel{{Config: cfg}}
	w, h := LensPanelsSize(panels)
	if w != int(canvasW) || h != int(canvasH) {
		t.Fatalf("LensPanelsSize = %dx%d, want %.0fx%.0f", w, h, canvasW, canvasH)
	}
	dc := gg.NewContext(w, h)
	if err := DrawLensPanelsContext(dc, panels); err != nil {
		t.Fatalf("DrawLensPanelsContext: %v", err)
	}
	gMinX, gMinY, gMaxX, gMaxY, count := nonWhiteBounds(dc.Image())
	if count < 500 {
		t.Fatalf("gg lens drawing has only %d non-white pixels", count)
	}

	data, err := LensPNG(cfg)
	if err != nil {
		t.Fatalf("LensPNG: %v", err)
	}
	ref, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode PNG: %v", err)
	}
	rMinX, rMinY, rMaxX, rMaxY, _ := nonWhiteBounds(ref)
	tol := 4
	if absInt(gMinX-rMinX) > tol || absInt(gMinY-rMinY) > tol ||
		absInt(gMaxX-rMaxX) > tol || absInt(gMaxY-rMaxY) > tol {
		t.Errorf("gg bounds = (%d,%d)-(%d,%d), PNG bounds = (%d,%d)-(%d,%d)",
			gMinX, gMinY, gMaxX, gMaxY, rMinX, rMinY, rMaxX, rMaxY)
	}
}

func TestDrawLensPanelsContextMultiStacks(t *testing.T) {
	panels := twoPanels()
	w, h := LensPanelsSize(panels)
	if w != int(canvasW) || h < int(canvasH) {
		t.Fatalf("multi size = %dx%d, want width %.0f and height >= %.0f", w, h, canvasW, canvasH)
	}
	dc := gg.NewContext(w, h)
	if err := DrawLensPanelsContext(dc, panels); err != nil {
		t.Fatalf("DrawLensPanelsContext: %v", err)
	}
	img := dc.Image()
	// Both vertically stacked bands must carry ink.
	top := cropInk(img, 0, h/3)
	bottom := cropInk(img, h-h/3, h)
	if top == 0 || bottom == 0 {
		t.Errorf("multi gg drawing empty band: top=%d bottom=%d", top, bottom)
	}
}

func cropInk(img image.Image, y0, y1 int) int {
	b := img.Bounds()
	n := 0
	for y := y0; y < y1 && y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			if r != 0xffff || g != 0xffff || bl != 0xffff {
				n++
			}
		}
	}
	return n
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
