package klinechart

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// Inspect the actual mounted Canvas recording, specifically the 5,3 dash
// path used for VWAP. Merely checking the numerical scale misses clipping.
func checkVWAPPath(t *testing.T, d *core.Drawing, top, bottom float64) {
	t.Helper()
	if d == nil {
		t.Error("missing drawing")
		return
	}
	dash := false
	count := 0
	for _, op := range d.Ops {
		if op.Kind == core.DrawLineDash {
			dash = op.Dash != nil && len(*op.Dash) == 2 && (*op.Dash)[0] == 5 && (*op.Dash)[1] == 3
		}
		if dash && (op.Kind == core.DrawMoveTo || op.Kind == core.DrawLineTo) {
			count++
			if float64(op.Y) < top || float64(op.Y) > bottom || math.IsNaN(float64(op.Y)) {
				t.Errorf("VWAP path point y=%v outside %g..%g", op.Y, top, bottom)
			}
		}
	}
	if count < 2 {
		t.Errorf("only %d VWAP path points", count)
	}
}

func TestVWAPAutoscalePaintAndManualRange(t *testing.T) {
	bars := make([]Bar, 160)
	start := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	for i := range bars {
		p, v := 100.0, 10000.0
		if i >= 80 {
			p, v = 105, 1000
		}
		bars[i] = Bar{Timestamp: start.Add(time.Minute * time.Duration(i)).UnixMilli(), Open: p, Close: p, High: p + .25, Low: p - .25, Volume: v}
	}
	app, c := withChart(t, bars)
	var candleOnly chartcore.PriceScale
	var top, bottom float64
	app.Post(func() {
		c.SetDefaultAveragesVisible(false)
		c.ZoomAt(40, 1)
		c.ScrollToLatest()
		f := c.displayFrame()
		candleOnly = f.price
		if candleOnly.Low < 104 {
			t.Errorf("fixture visible range %v, scale %+v", c.VisibleRange(), candleOnly)
		}
		c.SetAveragePriceLineVisible(true)
	})
	app.Settle()
	for _, mode := range []PriceScaleMode{ScaleLinear, ScaleLog, ScalePercent} {
		app.Post(func() {
			if err := c.SetPriceScaleMode(mode); err != nil {
				t.Error(err)
			}
		})
		app.Settle()
		app.Post(func() {
			f := c.displayFrame()
			top, bottom = f.geometry.PriceTop, f.geometry.PriceBottom
			r := f.geometry.Time.Visible()
			for i := r.From; i < r.To; i++ {
				v, ok := c.vwap.value(i)
				if !ok || v < f.price.Low || v > f.price.High {
					t.Errorf("mode=%s clipped VWAP %g with scale %+v", mode, v, f.price)
				}
			}
		})
		app.Settle()
		base := app.Find("id:klinechart-plot").Drawing
		checkVWAPPath(t, base, top, bottom)
		app.HoverAt("id:klinechart", core.Point{X: 200, Y: 100})
		app.HoverAt("id:klinechart", core.Point{X: 220, Y: 101})
		if app.Find("id:klinechart-plot").Drawing != base {
			t.Error("VWAP changed plot on idle hover")
		}
	}
	app.Post(func() {
		if err := c.SetPriceScaleMode(ScaleLinear); err != nil {
			t.Error(err)
		}
		c.manualScales = map[PaneID]chartcore.PriceScale{PricePane: candleOnly}
		c.invalidate()
		f := c.displayFrame()
		if f.price != candleOnly {
			t.Errorf("manual range changed %+v", f.price)
		}
		c.ResetPaneScale(PricePane)
		c.pointerPan(-4)
		if slab := c.slide.Get(); slab != nil {
			r := c.geometry(c.bounds).Time.Visible()
			for i := r.From; i < r.To; i++ {
				v, _ := c.vwap.value(i)
				if v < slab.price.Low || v > slab.price.High {
					t.Errorf("retained range clipped visible VWAP %g", v)
				}
			}
		} else {
			t.Error("expected retained pan")
		}
	})
	app.Settle()
	app.Post(func() { c.finishPan(); c.SetAveragePriceLineVisible(false) })
	app.Settle()
	app.Post(func() {
		if c.vwap.values != nil || c.vwap.extentValid {
			t.Error("VWAP cache retained after disable")
		}
	})
	app.Settle()
}

func TestVWAPVisibleExtentsCacheUpdates(t *testing.T) {
	v := vwapState{values: []float64{2, 3, math.NaN(), 5}}
	r := Range{From: 1, To: 3}
	low, high := v.visibleExtents(r)
	if low != 3 || high != 3 {
		t.Errorf("nonfinite or offscreen included: %v %v", low, high)
	}
	if !v.extentValid {
		t.Error("not cached")
	}
	low, high = v.visibleExtents(Range{From: 0, To: 0})
	if !math.IsInf(low, 1) || !math.IsInf(high, -1) {
		t.Error("empty range not neutral")
	}
	v.reset()
	if v.extentValid {
		t.Error("reset retained cached extent")
	}
}

func TestVWAPExtentCacheLiveAndTimezone(t *testing.T) {
	base := time.Date(2026, 6, 1, 23, 58, 0, 0, time.UTC)
	bars := []Bar{
		{Timestamp: base.UnixMilli(), Open: -2, High: -2, Low: -2, Close: -2, Volume: 1000},
		{Timestamp: base.Add(time.Minute).UnixMilli(), Open: 3, High: 3, Low: 3, Close: 3, Volume: 1},
		{Timestamp: base.Add(2 * time.Minute).UnixMilli(), Open: 4, High: 4, Low: 4, Close: 4, Volume: 1},
	}
	app, c := withChart(t, bars)
	app.Post(func() {
		c.SetDefaultAveragesVisible(false)
		c.SetAveragePriceLineVisible(true)
		if err := c.SetPriceScaleMode(ScaleLog); err != nil {
			t.Error(err)
		}
		g := c.geometry(c.bounds)
		r := Range{From: 1, To: 2}
		p, _, _ := c.paneScales(g, r)
		if p.Mode != chartcore.ScaleModeLinear || p.Low >= 0 {
			t.Errorf("negative VWAP excluded from safe log fallback %+v", p)
		}
		c.paneScales(g, Range{From: 2, To: 3})
		before, after := c.vwap.extentLow, 5.0
		last := bars[2]
		last.Open, last.High, last.Low, last.Close = after, after, after, after
		if err := c.UpdateBar(last); err != nil {
			t.Error(err)
		}
		low, high := c.vwap.visibleExtents(Range{From: 2, To: 3})
		if before != 4 || low != after || high != after {
			t.Errorf("same range cached stale volume change: before=%g low/high=%g/%g", before, low, high)
		}
		c.SetTimezone(time.FixedZone("UTC+08", 8*3600))
		p, _, _ = c.paneScales(g, Range{From: 2, To: 3})
		if p.Mode != chartcore.ScaleModeLinear || p.Low >= 0 {
			t.Errorf("timezone changed VWAP not reflected in scale %+v", p)
		}
	})
	app.Settle()
}
