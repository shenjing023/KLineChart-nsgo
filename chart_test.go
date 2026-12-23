package klinechart

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestChartPreservesHistoricalRangeWhileUpdating(t *testing.T) {
	data := historyBars(152)
	var c *Chart
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{})
		if err := c.SetData(data[:150]); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(600, 400))
	var old, updated, followed Range
	var err1, err2 error
	a.Post(func() {
		c.PanBars(-10)
		old = c.VisibleRange()
		err1 = c.UpdateBar(data[150])
		updated = c.VisibleRange()
		c.ScrollToLatest()
		err2 = c.UpdateBar(data[151])
		followed = c.VisibleRange()
	})
	a.Settle()
	if err1 != nil || err2 != nil {
		t.Fatalf("UpdateBar: %v %v", err1, err2)
	}
	if old.To != 140 || updated != old || followed.To != 152 {
		t.Fatalf("range before=%v after=%v latest=%v", old, updated, followed)
	}
}

func TestChartHistoricalCenterSurvivesNativeLayoutResize(t *testing.T) {
	var c *Chart
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{})
		if err := c.SetData(historyBars(400)); err != nil {
			t.Error(err)
		}
		return c.View()
	}, nsgotest.Size(900, 400))
	a.Post(func() { c.PanBars(-120) })
	a.Settle()
	center := func() float64 {
		var u float64
		a.Post(func() {
			g := c.geometry(c.bounds)
			u = g.Time.U(g.Width / 2)
		})
		a.Settle()
		return u
	}
	before := center()
	a.Resize(720, 400)
	after := center()
	if before <= 0 || math.Abs(before-after) > 1e-9 {
		t.Fatalf("resize moved the historical center: %g → %g", before, after)
	}
}

func TestSetSameThemeKeepsRecordedPlot(t *testing.T) {
	app, c := withChart(t, historyBars(80))
	plot := app.Find("id:klinechart-plot").Drawing
	app.Post(func() {
		c.SetTheme(DarkTheme())
		c.SetTheme(DarkTheme())
	})
	app.Settle()
	if got := app.Find("id:klinechart-plot").Drawing; got != plot {
		t.Fatal("setting an equal theme re-recorded the base plot")
	}
	app.Post(func() { c.SetTheme(LightTheme()) })
	app.Settle()
	if got := app.Find("id:klinechart-plot").Drawing; got == plot {
		t.Fatal("a different theme did not re-record the base plot")
	}
}
