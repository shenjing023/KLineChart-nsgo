package klinechart

import (
	"github.com/nsgo-dev/nsgo/core"
	"testing"
)

func TestLatestLineUsesOffscreenCloseWithoutChangingHistoricalPlot(t *testing.T) {
	bars := historyBars(240)
	for i := range bars {
		bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close = 100, 105, 95, 100
	}
	n := len(bars) - 1
	bars[n].Open, bars[n].Close = 104, 102 // falling candle, rising from prior close
	app, c := withChart(t, bars)
	var pos core.Point
	app.Post(func() {
		c.SetCursorAxisBadgesVisible(true)
		c.SetLastPriceLineVisible(true)
		c.PanBars(-45)
		fr := c.lastPrice.Get()
		if fr.value.paint.label != "102.00" || fr.ink.color != c.theme.Rising {
			t.Errorf("wanted global close rising from prior close, got %+v", fr)
		}
		g := c.geometry(c.bounds)
		pos = core.Point{X: core.Points(g.Time.Center(g.Time.Visible().From + 3)), Y: core.Points(fr.y)}
	})
	app.Settle()
	base := app.Find("id:klinechart-plot").Drawing
	app.HoverAt("id:klinechart", pos)
	if len(app.Query("id:klinechart-last-price-value")) != 0 || len(app.Query("id:klinechart-last-price")) != 1 {
		t.Fatal("cursor collision did not hide just the price badge")
	}
	app.HoverAt("id:klinechart", core.Point{X: pos.X, Y: 4})
	b := bars[n]
	b.Close = 99
	app.Post(func() {
		if err := c.UpdateBar(b); err != nil {
			t.Error(err)
		}
		fr := c.lastPrice.Get()
		if fr.value.paint.label != "99.00" || fr.ink.color != c.theme.Falling || c.FollowingLatest() {
			t.Errorf("last price was stale or incorrectly followed: %+v", fr)
		}
	})
	app.Settle()
	if app.Find("id:klinechart-plot").Drawing != base {
		t.Fatal("offscreen last-price update redrew the base")
	}
	b.High, b.Close = 190, 180
	app.Post(func() {
		if err := c.UpdateBar(b); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if len(app.Query("id:klinechart-last-price")) != 0 || app.Find("id:klinechart-plot").Drawing != base {
		t.Fatal("out-of-range latest value expanded the historic chart or left its line visible")
	}
}

func TestLastPriceLayerSurvivesRepeatedToggle(t *testing.T) {
	bars := historyBars(150)
	app, c := withChart(t, bars)
	app.Post(func() {
		for range 100 {
			c.SetLastPriceLineVisible(true)
			c.SetLastPriceLineVisible(false)
		}
		c.SetLastPriceLineVisible(true)
	})
	app.Settle()
	if len(app.Query("id:klinechart-last-price")) != 1 || len(app.Query("id:klinechart-last-price-value")) != 1 {
		t.Fatal("last price layer did not mount exactly once after repeated toggles")
	}
	app.Post(func() { c.SetLastPriceLineVisible(false) })
	app.Settle()
	if len(app.Query("id:klinechart-last-price")) != 0 || len(app.Query("id:klinechart-last-price-value")) != 0 {
		t.Fatal("last price layer did not unmount completely")
	}
	app.Post(func() { c.SetLastPriceLineVisible(true) })
	app.Settle()
	before := app.Find("id:klinechart-last-price-value").Drawing
	last := bars[len(bars)-1]
	last.Close++
	app.Post(func() {
		if err := c.UpdateBar(last); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	if app.Find("id:klinechart-last-price-value").Drawing == before {
		t.Fatal("re-enabled last price layer did not redraw on a tail update")
	}
}
