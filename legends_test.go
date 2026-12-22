package klinechart

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestV02LegendTracksValueNotOnlyIndex(t *testing.T) {
	bars := historyBars(180)
	fixture := len(bars) - 1
	for i := range bars {
		bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close = 100, 105, 95, 100
	}
	app, c := withChart(t, bars)
	var last core.Points
	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "legend-macd", Label: "MACD"}); err != nil {
			t.Error(err)
		}
		if err := c.AddIndicator("legend-macd", "MACD", "legend-macd"); err != nil {
			t.Error(err)
		}
		c.SetPaneLegendsVisible(true)
		last = core.Points(c.geometry(c.bounds).Time.Center(fixture))
	})
	app.Settle()
	base := app.Find("id:klinechart-plot").Drawing
	app.HoverAt("id:klinechart", core.Point{X: last, Y: 100})
	legend := app.Find("id:klinechart-legends-price").Drawing
	if !hasDrawText(legend, func(s string) bool { return s == "C 100.00" }) {
		t.Fatal("legend does not reflect selected bar")
	}
	app.HoverAt("id:klinechart", core.Point{X: last, Y: 155})
	if app.Find("id:klinechart-legends-price").Drawing != legend ||
		app.Find("id:klinechart-plot").Drawing != base || len(app.Query("id:klinechart-cursor-indicators")) != 0 {
		t.Fatal("vertical cursor movement rerecorded the legend/base or left duplicate readout")
	}
	b := bars[fixture]
	b.Close = 101
	app.Post(func() {
		if err := c.UpdateBar(b); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if now := app.Find("id:klinechart-legends-price").Drawing; now == legend ||
		!hasDrawText(now, func(s string) bool { return s == "C 101.00" }) {
		t.Fatal("same-index update failed to change actual legend data")
	}
	app.HoverAt("id:klinechart", core.Point{X: last, Y: 3})
	app.Post(func() { c.PanBars(-40) })
	app.Settle()
	base = app.Find("id:klinechart-plot").Drawing
	b.Timestamp += 60000
	b.Close = 102
	app.Post(func() {
		if err := c.UpdateBar(b); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if now := app.Find("id:klinechart-legends-price").Drawing; !hasDrawText(now, func(s string) bool { return s == "C 102.00" }) ||
		app.Find("id:klinechart-plot").Drawing != base {
		t.Fatal("historical view failed to update the latest fallback without repainting")
	}
	if !hasDrawText(app.Find("id:klinechart-legends-0").Drawing, func(s string) bool { return strings.HasPrefix(s, "DIF ") }) {
		t.Fatal("custom-pane legend missing actual MACD data")
	}
}

func TestV02LegendShowsWarmupAndRespectsHiddenMA(t *testing.T) {
	app, c := withChart(t, historyBars(4))
	app.Post(func() { c.SetPaneLegendsVisible(true) })
	app.Settle()
	id := "id:klinechart-legends-price"
	if !hasDrawText(app.Find(id).Drawing, func(s string) bool { return s == "MA20 —" }) {
		t.Fatal("MA warm-up not distinguished from zero")
	}
	app.Post(func() { c.SetDefaultAveragesVisible(false) })
	app.Settle()
	if hasDrawText(app.Find(id).Drawing, func(s string) bool { return strings.HasPrefix(s, "MA20 ") }) {
		t.Fatal("hidden MA remains in legend")
	}
}
