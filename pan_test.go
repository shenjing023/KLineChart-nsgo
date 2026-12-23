package klinechart

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

func TestViewportPanRetainsGlyphsAndTimeRuler(t *testing.T) {
	bars := historyBars(2000)
	// A volume extreme at the edge must not shrink and inflate the visible
	// range as the pointer crosses it during one gesture.
	bars[len(bars)-1].Volume = 1e7
	for i := range bars {
		if i < len(bars)-1 {
			bars[i].Volume = 10000
		}
		bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close = 20, 24, 16, 21
	}
	app, c := withChart(t, bars)
	var slab *panSlab
	app.Post(func() {
		c.ZoomAt(250, 1)
		c.pointerPan(-12)
		slab = c.slide.Get()
		if slab == nil || slab.volume != 1e7 {
			t.Errorf("first slab didn't retain volume extrema: %v", slab)
		}
	})
	app.Settle()
	glyphs, axes := app.Find("id:klinechart-pan").Drawing, app.Find("id:klinechart-plot").Drawing
	if glyphs == nil || len(glyphs.Ops) < 100 || axes == nil {
		t.Fatal("missing retained UI canvas recording")
	}
	if len(app.Query("id:klinechart-tail")) != 0 {
		t.Error("live tail still visible underneath slide")
	}
	app.Post(func() {
		c.pointerPan(-15)
		if c.slide.Get() != slab {
			t.Error("nearby pan rebuilt slab")
		}
		g := c.geometry(c.bounds)
		if slab == nil {
			return
		}
		i := g.Time.Visible().To - 4
		global := g.Time.Center(i)
		local := slab.geometry.Time.Center(i) + g.Time.X(slab.first)
		if math.Abs(global-local) > 1e-7 {
			t.Errorf("glyph detached from true bar: %g vs %g", local, global)
		}
		p, ok := c.DataToScreen(DataPoint{PricePane, bars[i].Timestamp, bars[i].Close})
		if !ok || math.Abs(p.X-global) > 1e-7 {
			t.Error("persistent drawing and bar have different centers")
		}
	})
	app.Settle()
	if got := app.Find("id:klinechart-pan").Drawing; got != glyphs {
		t.Error("nearby pan re-recorded NSGo price slab")
	}
	if got := app.Find("id:klinechart-plot").Drawing; got != axes {
		t.Error("nearby pan re-recorded price axis")
	}
	labels := 0
	for _, o := range glyphs.Ops {
		if o.Text != "" {
			labels++
		}
	}
	if labels < 9 {
		t.Error("translated slab is missing data-anchored tick labels")
	}
	app.Post(func() {
		c.pointerPan(-200)
		if v := c.slide.Get(); v == nil || v == slab {
			t.Error("large pan failed to refill display")
		}
		c.finishPan()
		if c.slide.Get() != nil || c.coordinateFrameFor(c.bounds).volume != 10000 {
			t.Error("pan release didn't restore tight current scale")
		}
	})
	app.Settle()
	if got := app.Find("id:klinechart-plot").Drawing; got == axes {
		t.Error("finished pan failed to repaint price and volume")
	}
}

func TestPanSlabInvalidationOnRevisionAndScaleChanges(t *testing.T) {
	bars := historyBars(1000)
	app, c := withChart(t, bars)
	app.Post(func() {
		prep := func() {
			c.ScrollToLatest()
			c.pointerPan(-4)
			if c.slide.Get() == nil {
				t.Error("failed to prepare gesture")
			}
		}
		cleared := func(step string) {
			if c.slide.Get() != nil {
				t.Error("stale cached price data after", step)
			}
		}
		prep()
		c.SetTheme(LightTheme())
		cleared("theme")
		prep()
		c.ZoomAt(160, .5)
		cleared("zoom")
		prep()
		if err := c.AddPane(PaneOptions{ID: "custom", Label: "Test"}); err != nil {
			t.Error(err)
		}
		cleared("pane")
		prep()
		b := bars[len(bars)-1]
		b.High += 1000
		if err := c.UpdateBar(b); err != nil {
			t.Error(err)
		}
		cleared("live bar in slab")
		prep()
		c.SetPriceDecimals(3)
		cleared("precision")
	})
	app.Settle()
}

func TestCursorVerticalMotionRetainsTooltipRecordingOnSameBar(t *testing.T) {
	bars := historyBars(160)
	app, c := withChart(t, bars)
	var x float64
	app.Post(func() { x = c.geometry(c.bounds).Time.Center(len(bars) - 7) })
	app.Settle()
	app.HoverAt("id:klinechart", core.Point{X: core.Points(x), Y: 118})
	base := app.Find("id:klinechart-plot").Drawing
	tooltip := app.Find("id:klinechart-cursor").Drawing
	lineX := app.Find("id:klinechart-crosshair-x").Drawing
	lineY := app.Find("id:klinechart-crosshair-y").Drawing
	if tooltip == nil || lineX == nil || lineY == nil {
		t.Fatal("missing crosshair strip")
	}
	app.HoverAt("id:klinechart", core.Point{X: core.Points(x), Y: 183})
	if app.Find("id:klinechart-plot").Drawing != base ||
		app.Find("id:klinechart-cursor").Drawing != tooltip ||
		app.Find("id:klinechart-crosshair-x").Drawing != lineX ||
		app.Find("id:klinechart-crosshair-y").Drawing != lineY {
		t.Error("vertical motion re-recorded a retained canvas")
	}
	app.HoverAt("id:klinechart", core.Point{X: core.Points(x - 25), Y: 183})
	if app.Find("id:klinechart-cursor").Drawing == tooltip {
		t.Error("moving between bars didn't repaint text")
	}
	app.Post(func() {
		c.cursor.Set(cursor{})
		if f := c.cursorFrame.Get(); f.shown {
			t.Error("cursor failed to hide")
		}
	})
	app.Settle()
}

func TestScaleReuseStillContainsVisibleData(t *testing.T) {
	old := chartcore.PriceScale{Low: 100, High: 200}
	for _, x := range []struct {
		s    chartcore.PriceScale
		want bool
	}{
		{chartcore.PriceScale{Low: 104, High: 196}, true},
		{chartcore.PriceScale{Low: 96, High: 200}, false},
		{chartcore.PriceScale{Low: 80, High: 200}, false},
		{chartcore.PriceScale{Low: 100, High: 215}, false},
	} {
		if containsScale(old, x.s) != x.want {
			t.Errorf("old %+v current %+v want %v", old, x.s, x.want)
		}
	}
}

func TestPanSlabReusesEffectivePriceRange(t *testing.T) {
	build := func(closeAt func(i int) float64) []Bar {
		bars := make([]Bar, 1000)
		for i := range bars {
			bars[i] = Bar{Timestamp: int64(i) * 60_000, Open: 150, High: 200, Low: 100, Close: closeAt(i), Volume: 1000}
		}
		return bars
	}

	t.Run("raw extreme within strip range", func(t *testing.T) {
		bars := build(func(i int) float64 {
			if i == 730 {
				return 190
			}
			return 150
		})
		app, c := withChart(t, bars)
		var first *panSlab
		app.Post(func() {
			if err := c.RegisterIndicator("MA1", mustDef(NewMA(1))); err != nil {
				t.Error(err)
			}
			if err := c.AddIndicator("MA1", "MA1", PricePane); err != nil {
				t.Error(err)
			}
			c.ZoomAt(250, 1)
			c.pointerPan(-10)
			first = c.slide.Get()
			if first == nil {
				t.Fatal("first pan did not build a retained strip")
			}
			c.pointerPan(-10)
			if c.slide.Get() != first {
				t.Error("raw indicator extrema inside the effective price range rebuilt the strip")
			}
			c.finishPan()
			if c.slide.Get() != nil {
				t.Error("finishPan did not release the retained strip")
			}
			g := c.geometry(c.bounds)
			fresh, _, _ := c.paneScales(g, g.Time.Visible())
			if f := c.displayFrame(); f.price != fresh {
				t.Errorf("released frame did not recompute from the visible range: %+v vs %+v", f.price, fresh)
			}
			if first != nil && (first.price.Low > 92.001 || first.price.High < 207.999) {
				t.Errorf("strip range drifted from the effective price axis: %+v", first.price)
			}
		})
		app.Settle()
	})

	t.Run("indicator breaks price axis", func(t *testing.T) {
		bars := build(func(i int) float64 {
			if i == 730 {
				return 190
			}
			return 150
		})
		app, c := withChart(t, bars)
		app.Post(func() {
			def := IndicatorDefinition{
				Name:     "Breakout",
				Lookback: 1,
				Plots:    []IndicatorPlot{{Name: "B", Kind: PlotLine, Color: core.RGBA(0xffffff, 1)}},
				Calculate: func(in IndicatorInput, values, _ []float64) {
					v := in.Current().Close
					if v > 180 {
						v = 400
					}
					values[0] = v
				},
			}
			if err := c.RegisterIndicator("BREAK", def); err != nil {
				t.Error(err)
			}
			if err := c.AddIndicator("BREAK", "BREAK", PricePane); err != nil {
				t.Error(err)
			}
			c.ZoomAt(250, 1)
			c.pointerPan(-10)
			base := c.slide.Get()
			if base == nil {
				t.Fatal("first pan did not build a retained strip")
			}
			if base.price.High > 208.001 || base.price.Low < 91.999 {
				t.Fatalf("unexpected base strip range: %+v", base.price)
			}
			c.pointerPan(-10)
			expanded := c.slide.Get()
			if expanded == nil || expanded == base {
				t.Fatal("indicator crossing the price axis did not expand the strip")
			}
			if expanded.price.High < 400 || expanded.price.Low > 100 {
				t.Fatalf("strip did not expand to the indicator range: %+v", expanded.price)
			}
			c.pointerPan(1)
			if c.slide.Get() != expanded {
				t.Error("strip was not reused after the indicator left the viewport")
			}
			c.finishPan()
			if c.slide.Get() != nil {
				t.Error("finishPan did not release the retained strip")
			}
			g := c.geometry(c.bounds)
			fresh, _, _ := c.paneScales(g, g.Time.Visible())
			if f := c.displayFrame(); f.price != fresh {
				t.Errorf("released frame did not recompute from the visible range: %+v vs %+v", f.price, fresh)
			}
			if f := c.displayFrame(); f.price.High > 208.001 {
				t.Errorf("released price axis retained the expanded range: %+v", f.price)
			}
		})
		app.Settle()
	})
}

func TestTimeAxisFormatMatchesAt54HourSpan(t *testing.T) {
	bars := make([]Bar, 80)
	start := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	for i := range bars {
		p := 100 + float64(i)
		bars[i] = Bar{
			Timestamp: start.Add(time.Duration(i) * time.Hour).UnixMilli(),
			Open:      p - 1, High: p + 1, Low: p - 2, Close: p, Volume: 1000,
		}
	}
	app, c := withChart(t, bars)
	var g chartcore.Geometry
	var r Range
	app.Post(func() {
		c.ZoomAt(55, 1)
		g = c.geometry(c.bounds)
		r = g.Time.Visible()
	})
	app.Settle()
	if r.To-r.From != 55 {
		t.Fatalf("visible range = %+v, want 55 bars", r)
	}
	if span := time.Duration(c.data.Bar(r.To-1).Timestamp-c.data.Bar(r.From).Timestamp) * time.Millisecond; span != 54*time.Hour {
		t.Fatalf("visible span = %v, want 54h", span)
	}
	var mainLabels, slabLabels []string
	app.Post(func() {
		mainDrawing := core.NewDrawing(nil)
		c.drawTimeAxis(mainDrawing, g, g.Bottom(), r, newPixelAlign(1, 0))
		slabDrawing := core.NewDrawing(nil)
		c.slabTimeAxis(slabDrawing, g, r, newPixelAlign(1, 0))
		for _, op := range mainDrawing.Ops {
			if op.Text != "" {
				mainLabels = append(mainLabels, op.Text)
			}
		}
		for _, op := range slabDrawing.Ops {
			if op.Text != "" {
				slabLabels = append(slabLabels, op.Text)
			}
		}
	})
	app.Settle()
	if len(mainLabels) == 0 || len(slabLabels) == 0 {
		t.Fatalf("missing time labels: main=%v slab=%v", mainLabels, slabLabels)
	}
	for _, label := range append(append([]string(nil), mainLabels...), slabLabels...) {
		if strings.Contains(label, ":") {
			t.Fatalf("54h span produced a time-of-day label: %q (main=%v slab=%v)", label, mainLabels, slabLabels)
		}
	}
}
