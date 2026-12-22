package klinechart

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func countNonBackgroundPixels(img *image.RGBA, bg core.Color) int {
	br, bgc, bb := uint8(bg>>24&0xff), uint8(bg>>16&0xff), uint8(bg>>8&0xff)
	b := img.Bounds()
	count := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c != (color.RGBA{R: br, G: bgc, B: bb, A: 255}) {
				count++
			}
		}
	}
	return count
}

func TestV06ExportPNGAndZeroSideEffects(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars)

	var beforeRange Range
	var beforeBounds core.Size
	var beforeRev uint64
	app.Post(func() {
		c.SetPaneLegendsVisible(true)
		c.SetLastPriceLineVisible(true)
		_ = c.SetTooltipMode(TooltipFixed)
		_ = c.SetPriceScaleMode(ScaleLog)
		_ = c.SetPriceStyle(PriceArea)
		c.SetMarkers([]BarMarker{
			{Timestamp: bars[len(bars)-5].Timestamp, Position: MarkerAboveBar, Shape: MarkerArrowDown, Text: "SELL"},
			{Timestamp: bars[len(bars)-15].Timestamp, Position: MarkerBelowBar, Shape: MarkerCircle, Text: "B"},
		})
		_ = c.RestoreDrawings(DrawingDocument{
			Version: 1,
			Drawings: []Drawing{
				{
					ID:    "ch-1",
					Kind:  ParallelChannel,
					Start: DataPoint{Pane: PricePane, Timestamp: bars[len(bars)-30].Timestamp, Value: bars[len(bars)-30].Low},
					End:   &DataPoint{Pane: PricePane, Timestamp: bars[len(bars)-10].Timestamp, Value: bars[len(bars)-10].High},
					Third: &DataPoint{Pane: PricePane, Timestamp: bars[len(bars)-20].Timestamp, Value: bars[len(bars)-20].High + 4},
				},
			},
		})
	})
	app.Settle()

	app.Post(func() {
		beforeRange = c.VisibleRange()
		beforeBounds = c.bounds
		beforeRev = c.revision.Get()
	})
	app.Settle()

	// Export at a completely different size & 1.5x PixelRatio.
	var buf bytes.Buffer
	var err error
	app.Post(func() {
		err = c.ExportPNG(&buf, ExportOptions{Width: 640, Height: 360, PixelRatio: 1.5})
	})
	app.Settle()
	if err != nil {
		t.Fatalf("ExportPNG failed: %v", err)
	}
	decoded, err := png.Decode(&buf)
	if err != nil {
		t.Fatalf("png.Decode failed: %v", err)
	}
	if decoded.Bounds().Dx() != 960 || decoded.Bounds().Dy() != 540 {
		t.Fatalf("decoded size = %dx%d, want 960x540", decoded.Bounds().Dx(), decoded.Bounds().Dy())
	}
	rgba, ok := decoded.(*image.RGBA)
	if !ok {
		b := decoded.Bounds()
		rgba = image.NewRGBA(b)
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				rgba.Set(x, y, decoded.At(x, y))
			}
		}
	}
	if nonBG := countNonBackgroundPixels(rgba, c.theme.Background); nonBG < 1000 {
		t.Fatalf("exported image appears blank: non-bg pixels = %d", nonBG)
	}

	// Verify zero side effects on live chart state.
	app.Post(func() {
		if got := c.VisibleRange(); got != beforeRange {
			t.Errorf("VisibleRange mutated by export: %+v != %+v", got, beforeRange)
		}
		if c.bounds != beforeBounds {
			t.Errorf("bounds mutated by export: %+v != %+v", c.bounds, beforeBounds)
		}
		if got := c.revision.Get(); got != beforeRev {
			t.Errorf("revision mutated by export: %d != %d", got, beforeRev)
		}
	})
	app.Settle()
}

func TestV06ExportValidationAndUnmountedEmptyChart(t *testing.T) {
	// Unmounted chart (never attached to View / OnLayout) + empty data must export cleanly.
	var emptyImg *image.RGBA
	var errNilW, errHuge, errRatio error
	app, mounted := withChart(t, nil)
	app.Post(func() {
		unmounted := New(mounted.scope, Options{Height: 300})
		var err error
		emptyImg, err = unmounted.ExportImage(ExportOptions{})
		if err != nil {
			t.Errorf("unmounted empty export failed: %v", err)
		}
		errNilW = unmounted.ExportPNG(nil, ExportOptions{})
		_, errHuge = unmounted.ExportImage(ExportOptions{Width: 4096, Height: 4096, PixelRatio: 2.0})
		_, errRatio = unmounted.ExportImage(ExportOptions{Width: 400, Height: 300, PixelRatio: 4.0})
	})
	app.Settle()

	if emptyImg == nil || emptyImg.Bounds().Dx() != defaultExportW || emptyImg.Bounds().Dy() != defaultExportH {
		t.Fatalf("unmounted default export size unexpected: %+v", emptyImg)
	}
	if !errors.Is(errNilW, ErrExport) {
		t.Fatalf("nil writer = %v, want ErrExport", errNilW)
	}
	if !errors.Is(errHuge, ErrExport) {
		t.Fatalf("over 16M pixel budget = %v, want ErrExport", errHuge)
	}
	if !errors.Is(errRatio, ErrExport) {
		t.Fatalf("PixelRatio > 3.0 = %v, want ErrExport", errRatio)
	}
}
