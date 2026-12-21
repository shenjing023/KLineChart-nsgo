package klinechart

import (
	"math"
	"testing"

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
		c.AddPane(PaneOptions{ID: "custom", Label: "Test"})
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
