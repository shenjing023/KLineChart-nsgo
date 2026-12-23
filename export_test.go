package klinechart

import (
	"bytes"
	"errors"
	"image/png"
	"sync"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"golang.org/x/image/font/gofont/gomono"
)

func TestExportPNGMultiScaleDeterministicAndNoSideEffects(t *testing.T) {
	bars := makeTestBars(300)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 600, TestID: "exp"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		c.SetLastPriceLineVisible(true)
		c.SetPaneLegendsVisible(true)
		return c.View()
	}, nsgotest.Size(1000, 600))
	app.Settle()

	vrBefore := c.VisibleRange()
	for _, scale := range []float64{1.0, 1.5, 2.0} {
		opts := ExportOptions{
			Width:      800,
			Height:     480,
			PixelRatio: scale,
			FontData:   gomono.TTF,
		}
		var b1, b2 bytes.Buffer
		app.Post(func() {
			if err := c.ExportPNG(&b1, opts); err != nil {
				t.Fatalf("scale %v ExportPNG #1 failed: %v", scale, err)
			}
			if err := c.ExportPNG(&b2, opts); err != nil {
				t.Fatalf("scale %v ExportPNG #2 failed: %v", scale, err)
			}
		})
		app.Settle()
		if !bytes.Equal(b1.Bytes(), b2.Bytes()) {
			t.Fatalf("scale %v ExportPNG is non-deterministic with fixed gomono.TTF", scale)
		}
		img, err := png.Decode(bytes.NewReader(b1.Bytes()))
		if err != nil {
			t.Fatalf("scale %v png.Decode failed: %v", scale, err)
		}
		wantW := int(800 * scale)
		wantH := int(480 * scale)
		if img.Bounds().Dx() != wantW || img.Bounds().Dy() != wantH {
			t.Fatalf("scale %v PNG size = %dx%d, want %dx%d", scale, img.Bounds().Dx(), img.Bounds().Dy(), wantW, wantH)
		}
	}
	if vrAfter := c.VisibleRange(); vrAfter != vrBefore {
		t.Fatalf("ExportPNG mutated VisibleRange: %+v -> %+v", vrBefore, vrAfter)
	}

	// Invalid option guards.
	if err := c.ExportPNG(nil, ExportOptions{}); !errors.Is(err, ErrExport) {
		t.Fatalf("nil writer err = %v, want ErrExport", err)
	}
	if _, err := c.ExportImage(ExportOptions{Width: 5000, Height: 720}); !errors.Is(err, ErrExport) {
		t.Fatalf("oversize width err = %v, want ErrExport", err)
	}
	if _, err := c.ExportImage(ExportOptions{Width: 1280, Height: 720, PixelRatio: 4.0}); !errors.Is(err, ErrExport) {
		t.Fatalf("pixelRatio>3 err = %v, want ErrExport", err)
	}
}

func TestPreparePNGConcurrentAndPostMutationSafe(t *testing.T) {
	bars := makeTestBars(250)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 600, TestID: "prep"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(900, 600))
	app.Settle()

	var runEnc func(w *bytes.Buffer) ([]byte, error)
	app.Post(func() {
		f, err := c.PreparePNG(ExportOptions{Width: 640, Height: 400, PixelRatio: 1.0, FontData: gomono.TTF})
		if err != nil {
			t.Fatalf("PreparePNG failed: %v", err)
		}
		// Immediately mutate live chart data to confirm prepared snapshot is fully immutable.
		_ = c.SetData(bars[:10])
		runEnc = func(buf *bytes.Buffer) ([]byte, error) {
			if err := f(buf); err != nil {
				return nil, err
			}
			return buf.Bytes(), nil
		}
	})
	app.Settle()

	var wg sync.WaitGroup
	results := make([][]byte, 4)
	for i := range 4 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			var buf bytes.Buffer
			raw, err := runEnc(&buf)
			if err != nil {
				t.Errorf("goroutine %d encode failed: %v", idx, err)
				return
			}
			results[idx] = raw
		}(i)
	}
	wg.Wait()
	for i := 1; i < len(results); i++ {
		if len(results[i]) == 0 || !bytes.Equal(results[0], results[i]) {
			t.Fatalf("concurrent PreparePNG output %d differed from 0", i)
		}
	}
}
