package klinechart

import (
	"bytes"
	"errors"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
	"golang.org/x/image/font/gofont/gomono"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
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

func TestExportPNGAndZeroSideEffects(t *testing.T) {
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
		if err := c.SetMarkers([]BarMarker{
			{Timestamp: bars[len(bars)-5].Timestamp, Position: MarkerAboveBar, Shape: MarkerArrowDown, Text: "SELL"},
			{Timestamp: bars[len(bars)-15].Timestamp, Position: MarkerBelowBar, Shape: MarkerCircle, Text: "B"},
		}); err != nil {
			t.Error(err)
		}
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

func TestExportValidationAndUnmountedEmptyChart(t *testing.T) {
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

func TestExportTextAlignmentAndBaseline(t *testing.T) {
	fonts := newExportFontEngine(nil)
	d := core.NewDrawing(fonts)
	bg := core.RGB(0x0b0f17)
	fg := core.RGB(0xffffff)
	d.SetFillColor(bg).FillRect(0, 0, 240, 120)
	d.SetFillColor(fg).SetTextAlign(core.TextAlignCenter).SetTextBaseline(core.BaselineMiddle).
		FillText("123.45", 120, 40, core.Font{Size: 12})
	d.SetFillColor(fg).SetTextAlign(core.TextAlignEnd).SetTextBaseline(core.BaselineMiddle).
		FillText("99.80", 220, 90, core.Font{Size: 12})

	img := rasterizeDrawing(d, 240, 120, 1.0, fonts)

	// Measure bounding box of centered text in top half (y in [10, 70]).
	br, bgc, bb := uint8(bg>>24&0xff), uint8(bg>>16&0xff), uint8(bg>>8&0xff)
	bgRGBA := color.RGBA{R: br, G: bgc, B: bb, A: 255}
	minX, maxX, minY, maxY := 999, -1, 999, -1
	for y := 10; y < 70; y++ {
		for x := 0; x < 240; x++ {
			if img.RGBAAt(x, y) != bgRGBA {
				minX = min(minX, x)
				maxX = max(maxX, x)
				minY = min(minY, y)
				maxY = max(maxY, y)
			}
		}
	}
	if maxX < 0 {
		t.Fatal("centered text produced no visible pixels")
	}
	cx := float64(minX+maxX) / 2.0
	cy := float64(minY+maxY) / 2.0
	if cx < 114 || cx > 126 {
		t.Fatalf("centered text horizontal center = %.1f (bbox %d..%d), want ~120", cx, minX, maxX)
	}
	if cy < 34 || cy > 46 {
		t.Fatalf("middle-baseline text vertical center = %.1f (bbox %d..%d), want ~40", cy, minY, maxY)
	}

	// Measure right-aligned text in bottom half (y in [70, 115]): must sit to the left of x=220.
	rMinX, rMaxX := 999, -1
	for y := 70; y < 115; y++ {
		for x := 0; x < 240; x++ {
			if img.RGBAAt(x, y) != bgRGBA {
				rMinX = min(rMinX, x)
				rMaxX = max(rMaxX, x)
			}
		}
	}
	if rMaxX < 0 {
		t.Fatal("right-aligned text produced no visible pixels")
	}
	if rMaxX > 224 || rMinX >= 210 {
		t.Fatalf("right-aligned text bbox X = %d..%d, expected ending near x=220", rMinX, rMaxX)
	}
}

func TestExportLastPriceColorMatchesPrevClose(t *testing.T) {
	bars := historyBars(40)
	// Make last bar a "fake bearish, true bullish" bar: prevClose=100, Open=104, Close=102 (Close < Open, Close > prevClose).
	bars[len(bars)-2].Open = 99
	bars[len(bars)-2].High = 101
	bars[len(bars)-2].Low = 98
	bars[len(bars)-2].Close = 100
	bars[len(bars)-1].Open = 104
	bars[len(bars)-1].High = 105
	bars[len(bars)-1].Low = 101
	bars[len(bars)-1].Close = 102

	app, c := withChart(t, bars)
	var img *image.RGBA
	var err error
	var risingCol core.Color
	app.Post(func() {
		c.SetRightOffsetBars(12)
		c.SetLastPriceLineVisible(true)
		risingCol = c.theme.Rising
		img, err = c.ExportImage(ExportOptions{Width: 600, Height: 360, PixelRatio: 1.0})
	})
	app.Settle()
	if err != nil {
		t.Fatalf("ExportImage failed: %v", err)
	}

	rr, rg, rb := uint8(risingCol>>24&0xff), uint8(risingCol>>16&0xff), uint8(risingCol>>8&0xff)
	// Check right-axis badge region (rightmost 48 px of image) for Rising color pixels.
	foundRising := 0
	for y := 0; y < 300; y++ {
		for x := 555; x < 598; x++ {
			px := img.RGBAAt(x, y)
			if px.R == rr && px.G == rg && px.B == rb {
				foundRising++
			}
		}
	}
	if foundRising < 20 {
		t.Fatalf("expected last-price badge to use Rising color (Close > prevClose), found only %d matching pixels", foundRising)
	}
}

func TestExportKeepsLiveTextHitBoundsAndReprojectsCursor(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars)
	var anchor core.Point
	var prior textBoxRect
	app.Post(func() {
		err := c.RestoreDrawings(DrawingDocument{Version: 1, Drawings: []Drawing{{
			ID: "text", Kind: TextAnnotation, Text: "Changing font must leave hit bounds untouched",
			Start: DataPoint{Pane: PricePane, Timestamp: bars[len(bars)-12].Timestamp, Value: bars[len(bars)-12].Close},
		}}})
		if err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	app.Post(func() {
		var ok bool
		prior, ok = c.drawing.textBoxes["text"]
		if !ok {
			t.Fatal("annotation not recorded")
		}
		frame := c.displayFrame()
		axis, _, ok := frame.axis(VolumePane)
		if !ok {
			t.Fatal("volume pane hidden")
		}
		anchor = core.Point{X: core.Points(frame.geometry.Time.Center(len(bars) - 3)), Y: core.Points((axis.Top + axis.Bottom) / 2)}
	})
	app.Settle()
	app.HoverAt("id:klinechart", anchor)
	app.Post(func() {
		opts := ExportOptions{Width: 600, Height: 240, PixelRatio: 1.5, IncludeCrosshair: true, FontData: gomono.TTF}
		d := core.NewDrawing(newExportFontEngine(opts.FontData))
		c.recordExport(d, opts.Width, opts.Height, opts)
		if got := c.drawing.textBoxes["text"]; got != prior {
			t.Errorf("text bounds changed: %+v -> %+v", prior, got)
		}
		f := c.cursorFrame.Get()
		if !f.shown || f.pane != VolumePane {
			t.Fatalf("hover not in volume pane: %+v", f)
		}
		g := c.window
		g.Resize(chartcore.PlotWidth(float64(opts.Width), float64(opts.Height), c.precision))
		geo := c.geometryForViewport(core.Size{Width: core.Points(opts.Width), Height: core.Points(opts.Height)}, g)
		p, v, sc := c.paneScales(geo, geo.Time.Visible())
		dest := coordinateFrame{geo, p, v, sc}
		dstAxis, dstScale, _ := dest.axis(VolumePane)
		srcAxis, srcScale, _ := c.displayFrame().axis(VolumePane)
		want := dstScale.Y(srcScale.ValueAt(f.y, srcAxis.Top, srcAxis.Bottom), dstAxis.Top, dstAxis.Bottom)
		want = newPixelAlign(opts.PixelRatio, 0).strokeY(want)
		var draw bool
		for i := len(d.Ops) - 1; i > 0; i-- {
			op := d.Ops[i]
			prev := d.Ops[i-1]
			if op.Kind == core.DrawLineTo && prev.Kind == core.DrawMoveTo &&
				op.X == float32(geo.Width) && prev.X == 0 &&
				math.Abs(float64(op.Y)-want) < 0.001 && math.Abs(float64(prev.Y)-want) < 0.001 {
				draw = true
				break
			}
		}
		if !draw {
			t.Fatalf("no horizontal cursor at projected volume y=%v (source y=%v)", want, f.y)
		}
	})
	app.Settle()
}

func TestPreparePNGSnapshotSurvivesLiveChartMutation(t *testing.T) {
	app, c := withChart(t, historyBars(100))
	var encode func(io.Writer) error
	var want bytes.Buffer
	app.Post(func() {
		opts := ExportOptions{Width: 280, Height: 180, FontData: gomono.TTF}
		var err error
		encode, err = c.PreparePNG(opts)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.ExportPNG(&want, opts); err != nil {
			t.Fatal(err)
		}
		if err := c.SetData(historyBars(20)); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	var got bytes.Buffer
	if err := encode(&got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want.Bytes()) {
		t.Fatal("background snapshot changed with chart state")
	}
}

func TestExportRatioAndMinimumSizeBoundaries(t *testing.T) {
	app, c := withChart(t, historyBars(60))
	for _, tc := range []struct {
		name    string
		ratio   float64
		wantErr bool
		wantW   int
		wantH   int
	}{
		{"zero defaults to one", 0, false, 240, 160},
		{"fraction falls back to one", 0.5, false, 240, 160},
		{"negative rejected", -1, true, 0, 0},
		{"above max rejected", 3.01, true, 0, 0},
		{"not a number rejected", math.NaN(), true, 0, 0},
		{"infinity rejected", math.Inf(1), true, 0, 0},
		{"three times accepted", 3, false, 720, 480},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var img *image.RGBA
			var err error
			app.Post(func() {
				img, err = c.ExportImage(ExportOptions{Width: 240, Height: 160, PixelRatio: tc.ratio})
			})
			app.Settle()
			if tc.wantErr {
				if !errors.Is(err, ErrExport) {
					t.Fatalf("err = %v, want ErrExport", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ExportImage failed: %v", err)
			}
			if img.Bounds().Dx() != tc.wantW || img.Bounds().Dy() != tc.wantH {
				t.Fatalf("size = %dx%d, want %dx%d", img.Bounds().Dx(), img.Bounds().Dy(), tc.wantW, tc.wantH)
			}
		})
	}
	for _, tc := range []struct {
		name    string
		width   int
		height  int
		wantErr bool
		wantW   int
		wantH   int
	}{
		{"minimum size clamps", 40, 50, false, 136, 140},
		{"below minimum clamps", 135, 139, false, 136, 140},
		{"width above maximum rejected", 4097, 160, true, 0, 0},
		{"height above maximum rejected", 240, 4097, true, 0, 0},
		{"maximum width accepted", 4096, 140, false, 4096, 140},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var img *image.RGBA
			var err error
			app.Post(func() {
				img, err = c.ExportImage(ExportOptions{Width: tc.width, Height: tc.height, PixelRatio: 1})
			})
			app.Settle()
			if tc.wantErr {
				if !errors.Is(err, ErrExport) {
					t.Fatalf("err = %v, want ErrExport", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ExportImage failed: %v", err)
			}
			if img.Bounds().Dx() != tc.wantW || img.Bounds().Dy() != tc.wantH {
				t.Fatalf("size = %dx%d, want %dx%d", img.Bounds().Dx(), img.Bounds().Dy(), tc.wantW, tc.wantH)
			}
		})
	}
}
