package klinechart

import (
	"errors"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestV06TooltipModesAndSentinels(t *testing.T) {
	bars := historyBars(120)
	bars[len(bars)-2].Open, bars[len(bars)-2].High, bars[len(bars)-2].Low, bars[len(bars)-2].Close = 100, 102, 98, 100
	bars[len(bars)-1].Open, bars[len(bars)-1].High, bars[len(bars)-1].Low, bars[len(bars)-1].Close = 100, 108, 99, 105

	app, c := withChart(t, bars)

	var errInvalidMode, errInvalidStyle error
	app.Post(func() {
		if c.TooltipMode() != TooltipFloating {
			t.Errorf("default TooltipMode = %q, want %q", c.TooltipMode(), TooltipFloating)
		}
		errInvalidMode = c.SetTooltipMode(TooltipMode("bogus"))
		errInvalidStyle = c.SetPriceStyle(PriceStyle("bogus"))
	})
	app.Settle()
	if !errors.Is(errInvalidMode, ErrTooltipMode) {
		t.Fatalf("SetTooltipMode invalid = %v, want ErrTooltipMode", errInvalidMode)
	}
	if !errors.Is(errInvalidStyle, ErrPriceStyle) {
		t.Fatalf("SetPriceStyle invalid = %v, want ErrPriceStyle", errInvalidStyle)
	}

	// Default floating mode: fixed tooltip canvas is not mounted.
	if len(app.Query("id:klinechart-tooltip-fixed")) != 0 {
		t.Fatal("fixed tooltip canvas should not be mounted in floating mode")
	}

	// Add an indicator on PricePane so cursorIndicatorReadout has rows when legends are off.
	var barX core.Points
	app.Post(func() {
		if err := c.AddIndicator("ema-tip", "EMA", PricePane); err != nil {
			t.Error(err)
		}
		barX = core.Points(c.geometry(c.bounds).Time.Center(len(bars) - 10))
	})
	app.Settle()

	// Floating mode shows tooltip box and places readout below boxH (tipY + 84 + 4).
	app.HoverAt("id:klinechart", core.Point{X: barX, Y: 100})
	floatTip := app.Find("id:klinechart-cursor")
	if floatTip.Bounds().Size.Width <= 0 || floatTip.Bounds().Size.Height <= 0 {
		t.Fatalf("floating tooltip expected non-zero size, got %+v", floatTip.Bounds().Size)
	}
	floatReadoutY := app.Find("id:klinechart-cursor-indicators").Style.Transform.TranslateY

	// Hidden mode collapses floating tooltip and moves readout up to tipY (eliminating 84pt gap).
	app.Post(func() {
		if err := c.SetTooltipMode(TooltipHidden); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if len(app.Query("id:klinechart-tooltip-fixed")) != 0 {
		t.Fatal("fixed tooltip canvas should not be mounted in hidden mode")
	}
	if len(app.Query("id:klinechart-cursor")) != 0 {
		t.Fatal("floating tooltip should be hidden (0x0 / opacity 0) in TooltipHidden mode")
	}
	hiddenReadoutY := app.Find("id:klinechart-cursor-indicators").Style.Transform.TranslateY
	if hiddenReadoutY >= floatReadoutY-40 {
		t.Fatalf("hidden mode did not shift readout up: hidden=%v floating=%v", hiddenReadoutY, floatReadoutY)
	}

	// Fixed mode mounts klinechart-tooltip-fixed, hides static "OHLC  /  VOL" title, and keeps floating box hidden.
	app.Post(func() {
		if err := c.SetTooltipMode(TooltipFixed); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	fixedNode := app.Find("id:klinechart-tooltip-fixed")
	if fixedNode.Bounds().Size.Width <= 0 || fixedNode.Bounds().Size.Height != fixedTooltipHeight {
		t.Fatalf("fixed tooltip bounds unexpected: %+v", fixedNode.Bounds().Size)
	}
	if hasDrawText(app.Find("id:klinechart-plot").Drawing, func(s string) bool { return strings.Contains(s, "OHLC") }) {
		t.Fatal("static OHLC / VOL title should be hidden in TooltipFixed mode")
	}
	if len(app.Query("id:klinechart-cursor")) != 0 {
		t.Fatal("floating tooltip should stay hidden in TooltipFixed mode")
	}

	// Vertical cursor movement on the same bar must NOT re-record fixed tooltip or base plot.
	fixedDrawing := fixedNode.Drawing
	baseDrawing := app.Find("id:klinechart-plot").Drawing
	app.HoverAt("id:klinechart", core.Point{X: barX, Y: 165})
	if app.Find("id:klinechart-tooltip-fixed").Drawing != fixedDrawing {
		t.Fatal("vertical cursor movement on same bar re-recorded fixed tooltip")
	}
	if app.Find("id:klinechart-plot").Drawing != baseDrawing {
		t.Fatal("vertical cursor movement on same bar re-recorded base plot")
	}

	// Moving cursor out of chart falls back to latest bar (Close 105.00, +5.00%).
	app.HoverAt("id:klinechart", core.Point{X: barX, Y: 2})
	latestDrawing := app.Find("id:klinechart-tooltip-fixed").Drawing
	if !hasDrawText(latestDrawing, func(s string) bool { return s == "C 105.00" }) {
		t.Fatal("fixed tooltip did not fall back to latest bar close on leave")
	}
	if !hasDrawText(latestDrawing, func(s string) bool { return s == "+5.00%" }) {
		t.Fatal("fixed tooltip missing prior close percent on latest bar")
	}
}

func TestV06TooltipFixedCoexistsWithLegendsAndMinHeight(t *testing.T) {
	bars := historyBars(60)
	app, c := withChart(t, bars)

	app.Post(func() {
		c.SetPaneLegendsVisible(true)
		if err := c.SetTooltipMode(TooltipFixed); err != nil {
			t.Error(err)
		}
	})
	app.Settle()

	fixedNode := app.Find("id:klinechart-tooltip-fixed")
	legendNode := app.Find("id:klinechart-legends-price")

	fixedBottom := float64(fixedNode.Style.Transform.TranslateY) + float64(fixedNode.Bounds().Size.Height)
	legendTop := float64(legendNode.Style.Transform.TranslateY)
	if fixedBottom > legendTop {
		t.Fatalf("fixed tooltip overlaps price legend: fixedBottom=%.1f legendTop=%.1f", fixedBottom, legendTop)
	}
	if hasDrawText(legendNode.Drawing, func(s string) bool { return strings.HasPrefix(s, "O ") || strings.HasPrefix(s, "C ") }) {
		t.Fatal("price legend should skip row-0 OHLCV when TooltipFixed is active")
	}
	if !hasDrawText(legendNode.Drawing, func(s string) bool { return strings.HasPrefix(s, "MA5 ") }) {
		t.Fatal("price legend should retain MA row when TooltipFixed is active")
	}

	// Minimum height (140pt) and narrow width (200pt) must render without panic or overlap.
	var narrowChart *Chart
	narrowApp := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		narrowChart = New(cx, Options{Height: 140})
		_ = narrowChart.SetData(bars)
		narrowChart.SetPaneLegendsVisible(true)
		_ = narrowChart.SetTooltipMode(TooltipFixed)
		return narrowChart.View()
	}, nsgotest.Size(200, 140))
	narrowApp.Settle()

	nFixed := narrowApp.Find("id:klinechart-tooltip-fixed")
	nLegend := narrowApp.Find("id:klinechart-legends-price")
	nPlotW := narrowChart.geometry(narrowChart.bounds).Width
	if float64(nFixed.Bounds().Size.Width) > nPlotW+0.5 {
		t.Fatalf("narrow fixed tooltip exceeded plot width: %.1f > %.1f", float64(nFixed.Bounds().Size.Width), nPlotW)
	}
	if float64(nFixed.Style.Transform.TranslateY)+float64(nFixed.Bounds().Size.Height) > float64(nLegend.Style.Transform.TranslateY) {
		t.Fatal("narrow/min-height fixed tooltip overlaps price legend")
	}
}
