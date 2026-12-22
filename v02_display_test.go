package klinechart

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func hasDrawText(d *core.Drawing, accept func(string) bool) bool {
	return d != nil && slices.ContainsFunc(d.Ops, func(op core.DrawOp) bool { return accept(op.Text) })
}

func TestV02DualAxisBadgesRetainPlotAndUseSignedVolumeScale(t *testing.T) {
	bars := historyBars(150)
	app, c := withChart(t, bars)
	var x, priceY, volumeY, macdY, blank core.Points
	app.Post(func() {
		c.SetCursorAxisBadgesVisible(true)
		c.SetRightOffsetBars(8)
		if err := c.RegisterIndicator("SIGNED", IndicatorDefinition{Name: "Signed", Lookback: 1, Plots: []IndicatorPlot{{Name: "Signed", Kind: PlotLine, Color: core.RGBA(0xaa7733, 1)}},
			Calculate: func(_ IndicatorInput, out, _ []float64) { out[0] = -10000 }}); err != nil {
			t.Error(err)
		}
		if err := c.AddIndicator("negative", "SIGNED", VolumePane); err != nil {
			t.Error(err)
		}
		if err := c.AddPane(PaneOptions{ID: "macd2", Label: "MACD"}); err != nil {
			t.Error(err)
		}
		if err := c.AddIndicator("fm", "MACD", "macd2"); err != nil {
			t.Error(err)
		}
		g := c.geometry(c.bounds)
		x, priceY = core.Points(g.Time.Center(len(bars)-3)), core.Points((g.PriceTop+g.PriceBottom)/2)
		volumeY, macdY = core.Points(g.VolumeBottom-2), core.Points(g.Extra[0].Top+10)
		blank = core.Points(g.Width - 10)
	})
	app.Settle()
	base := app.Find("id:klinechart-plot").Drawing
	app.HoverAt("id:klinechart", core.Point{X: x, Y: priceY})
	timeSticker := app.Find("id:klinechart-cursor-time").Drawing
	priceSticker := app.Find("id:klinechart-cursor-price").Drawing
	if timeSticker == nil || priceSticker == nil {
		t.Fatal("missing enabled badges")
	}
	app.HoverAt("id:klinechart", core.Point{X: x, Y: volumeY})
	if app.Find("id:klinechart-plot").Drawing != base || app.Find("id:klinechart-cursor-time").Drawing != timeSticker {
		t.Fatal("same-column motion re-recorded base or time badge")
	}
	value := app.Find("id:klinechart-cursor-price").Drawing
	if !hasDrawText(value, func(s string) bool { return strings.HasPrefix(s, "-") }) {
		t.Fatal("signed volume scale did not retain a negative value")
	}
	app.HoverAt("id:klinechart", core.Point{X: x, Y: macdY})
	if app.Find("id:klinechart-cursor-price").Drawing == value {
		t.Fatal("custom pane did not change value badge")
	}
	app.Post(func() { c.SetTimezone(time.FixedZone("UTC+8", 8*3600)) })
	app.Settle()
	if revised := app.Find("id:klinechart-cursor-time").Drawing; revised == timeSticker {
		t.Fatal("time badge did not reflect a new timezone")
	}
	app.HoverAt("id:klinechart", core.Point{X: blank, Y: priceY})
	if len(app.Query("id:klinechart-cursor-time")) != 0 || len(app.Query("id:klinechart-cursor-price")) != 0 {
		t.Fatal("future whitespace displayed a badge")
	}
}
