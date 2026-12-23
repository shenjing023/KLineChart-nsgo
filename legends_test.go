package klinechart

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestLegendTracksValueNotOnlyIndex(t *testing.T) {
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

func TestLegendShowsWarmupAndRespectsHiddenMA(t *testing.T) {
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

func TestNumericWidthReserveAcrossPrecisionDigits(t *testing.T) {
	bars := historyBars(120)
	for i := range bars {
		bars[i].Volume = 9.87e12
	}
	app, c := withChart(t, bars)
	var x float64
	app.Post(func() {
		c.SetPriceDecimals(6)
		c.SetPaneLegendsVisible(true)
		x = c.geometry(c.bounds).Time.Center(len(bars) - 1)
	})
	app.Settle()
	app.HoverAt("id:klinechart", core.Point{X: core.Points(x), Y: 140})
	legend := app.Find("id:klinechart-legends-price")
	if legend == nil || legend.Drawing == nil {
		t.Fatal("missing price legend")
	}
	legendWidth := float64(legend.Frame.Size.Width)
	closeX := func(d *core.Drawing, prefix string) float64 {
		for _, op := range d.Ops {
			if strings.HasPrefix(op.Text, prefix) {
				return float64(op.X)
			}
		}
		return -1
	}
	beforeX := closeX(legend.Drawing, "C 120.000000")
	if beforeX < 0 {
		t.Fatal("price legend does not show the six-decimal close")
	}

	last := bars[len(bars)-1]
	last.Open, last.High, last.Low, last.Close, last.Volume = -12345.678901, -12000, -13000, -12345.678901, 1.23e15
	app.Post(func() {
		if err := c.UpdateBar(last); err != nil {
			t.Error(err)
		}
		x = c.geometry(c.bounds).Time.Center(len(bars) - 1)
	})
	app.Settle()
	app.HoverAt("id:klinechart", core.Point{X: core.Points(x), Y: 140})
	legend2 := app.Find("id:klinechart-legends-price")
	if legend2 == nil || legend2.Drawing == nil {
		t.Fatal("missing price legend after update")
	}
	if got := float64(legend2.Frame.Size.Width); got != legendWidth {
		t.Fatalf("legend canvas width changed across digit boundaries: %g -> %g", legendWidth, got)
	}
	afterX := closeX(legend2.Drawing, "C -12345.678901")
	if afterX < 0 {
		var texts []string
		for _, op := range legend2.Drawing.Ops {
			if op.Text != "" {
				texts = append(texts, op.Text)
			}
		}
		t.Fatalf("legend did not render the negative six-decimal price: %v", texts)
	}
	if afterX != beforeX {
		t.Fatalf("closing price column moved across digit boundaries: %g -> %g", beforeX, afterX)
	}

	app.Post(func() {
		if err := c.SetTooltipMode(TooltipFixed); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	app.HoverAt("id:klinechart", core.Point{X: core.Points(x), Y: 140})
	fixed := app.Find("id:klinechart-tooltip-fixed")
	if fixed == nil || fixed.Drawing == nil {
		t.Fatal("missing fixed tooltip")
	}
	if !hasDrawText(fixed.Drawing, func(s string) bool { return strings.Contains(s, "VOL 1.23e+15") }) {
		t.Fatal("fixed top bar did not render the long volume")
	}
	if !hasDrawText(fixed.Drawing, func(s string) bool { return strings.Contains(s, "C -12345.678901") }) {
		t.Fatal("fixed top bar did not render the negative price")
	}
	if !hasDrawText(fixed.Drawing, func(s string) bool { return strings.Contains(s, "%") }) {
		t.Fatal("fixed top bar did not render the percentage change")
	}
}
