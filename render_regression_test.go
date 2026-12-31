package klinechart

import (
	"bytes"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func makeTestBars(n int) []Bar {
	bars := make([]Bar, n)
	start := time.Date(2026, time.January, 5, 9, 30, 0, 0, time.UTC)
	for i := range bars {
		p := 100.0 + math.Sin(float64(i)/12.0)*6.0
		cl := p + float64(i%3-1)*0.5
		bars[i] = Bar{
			Timestamp: start.Add(time.Duration(i) * time.Minute).UnixMilli(),
			Open:      p,
			High:      max(p, cl) + 1.2,
			Low:       min(p, cl) - 1.2,
			Close:     cl,
			Volume:    50_000 + float64(i%11)*1000,
		}
	}
	return bars
}

func TestZeroRerecordInvariants(t *testing.T) {
	bars := makeTestBars(300)
	var c *Chart
	var toolReads, metaReads int
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 600, TestID: "zrr"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		c.SetLastPriceLineVisible(true)
		c.SetPaneLegendsVisible(true)
		cx.Effect(func() {
			_ = c.ActiveTool()
			toolReads++
		})
		cx.Effect(func() {
			_ = c.SelectedOverlay()
			_ = c.CanUndo()
			metaReads++
		})
		return c.View()
	}, nsgotest.Size(1280, 600))
	app.Settle()

	plotBefore := app.Find("id:zrr-plot").Drawing
	if app.Query("id:zrr-drawings") != nil {
		t.Fatal("idle -drawings should not be mounted until an overlay, draft, or marker exists")
	}
	if app.Query("id:zrr-measure") != nil {
		t.Fatal("idle -measure should not be mounted until measure ruler is active")
	}
	app.Post(func() {
		c.SetMarkers([]BarMarker{{
			Pane: PricePane, Timestamp: bars[len(bars)-5].Timestamp, Position: MarkerAboveBar, Shape: MarkerArrowDown, Text: "M",
		}})
	})
	app.Settle()
	plotBefore = app.Find("id:zrr-plot").Drawing
	drawingsBefore := app.Find("id:zrr-drawings").Drawing
	toolReadsBefore := toolReads
	metaReadsBefore := metaReads

	// 1. Moving crosshair must NOT re-record -plot, -drawings, mount -measure, or fire toolRev/overlayMetaRev.
	app.HoverAt("id:zrr", core.Point{X: 400, Y: 200})
	app.HoverAt("id:zrr", core.Point{X: 460, Y: 220})
	if app.Find("id:zrr-plot").Drawing != plotBefore {
		t.Fatal("crosshair hover re-recorded -plot")
	}
	if app.Find("id:zrr-drawings").Drawing != drawingsBefore {
		t.Fatal("crosshair hover re-recorded -drawings")
	}
	if app.Query("id:zrr-measure") != nil {
		t.Fatal("crosshair hover mounted -measure")
	}
	if toolReads != toolReadsBefore || metaReads != metaReadsBefore {
		t.Fatalf("high-frequency hover triggered low-frequency metadata signals: tool=%d->%d meta=%d->%d",
			toolReadsBefore, toolReads, metaReadsBefore, metaReads)
	}

	// 2. Measure ruler preview must NOT re-record -plot or -drawings.
	app.Post(func() { c.SetTool(ToolMeasure, "") })
	app.Settle()
	plotBefore = app.Find("id:zrr-plot").Drawing
	drawingsBefore = app.Find("id:zrr-drawings").Drawing
	click := func(sel string, pt core.Point) {
		app.MouseDownAt(sel, pt, core.MouseButtonLeft)
		app.MouseUpAt(sel, pt, core.MouseButtonLeft)
	}
	click("id:zrr", core.Point{X: 350, Y: 200})
	app.HoverAt("id:zrr", core.Point{X: 500, Y: 180})
	if app.Find("id:zrr-plot").Drawing != plotBefore {
		t.Fatal("measure preview re-recorded -plot")
	}
	if app.Find("id:zrr-drawings").Drawing != drawingsBefore {
		t.Fatal("measure preview re-recorded -drawings")
	}
	// Settle measure ruler, then hover idly -> settled -measure must NOT re-record!
	click("id:zrr", core.Point{X: 500, Y: 180})
	settledMeasure := app.Find("id:zrr-measure").Drawing
	app.HoverAt("id:zrr", core.Point{X: 600, Y: 240})
	if app.Find("id:zrr-measure").Drawing != settledMeasure {
		t.Fatal("idle hover re-recorded settled -measure")
	}
}

func TestDirtyTailFiveSynchronizedReadouts(t *testing.T) {
	bars := makeTestBars(300)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 600, TestID: "tail5"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		c.SetLastPriceLineVisible(true)
		c.SetPaneLegendsVisible(true)
		_ = c.SetTooltipMode(TooltipFixed)
		return c.View()
	}, nsgotest.Size(1280, 600))
	app.Settle()

	last := bars[len(bars)-1]
	plotBefore := app.Find("id:tail5-plot").Drawing
	tailBefore := app.Find("id:tail5-tail").Drawing
	lastPriceBefore := app.Find("id:tail5-last-price").Drawing
	chromeBefore := app.Find("id:tail5-chrome").Drawing
	fixedTipBefore := app.Find("id:tail5-tooltip-fixed").Drawing
	if app.Query("id:tail5-drawings") != nil {
		t.Fatal("idle -drawings should not be mounted without overlays or markers")
	}
	// Place a marker on an older bar so -drawings is mounted, then verify DirtyTail ignores it.
	app.Post(func() {
		c.SetMarkers([]BarMarker{{
			Pane: PricePane, Timestamp: bars[len(bars)-5].Timestamp, Position: MarkerAboveBar, Shape: MarkerArrowDown, Text: "O",
		}})
	})
	app.Settle()
	drawingsBefore := app.Find("id:tail5-drawings").Drawing

	// Same-range update (within existing High/Low envelope) with NO marker on last bar.
	sameBar := last
	sameBar.Close = last.Open + 0.1
	app.Post(func() {
		if err := c.UpdateBar(sameBar); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()

	// Contract 1: -plot untouched, -tail and -last-price refreshed.
	if app.Find("id:tail5-plot").Drawing != plotBefore {
		t.Fatal("same-range DirtyTail re-recorded -plot")
	}
	if app.Find("id:tail5-tail").Drawing == tailBefore {
		t.Fatal("DirtyTail did not refresh -tail")
	}
	if app.Find("id:tail5-last-price").Drawing == lastPriceBefore {
		t.Fatal("DirtyTail did not refresh -last-price")
	}
	// Contract 2: legends (-chrome) and fixed tooltip refreshed even without moving cursor.
	if app.Find("id:tail5-chrome").Drawing == chromeBefore {
		t.Fatal("DirtyTail did not refresh -chrome legends reading latest bar")
	}
	if app.Find("id:tail5-tooltip-fixed").Drawing == fixedTipBefore {
		t.Fatal("DirtyTail did not refresh -tooltip-fixed reading latest bar")
	}
	// Contract 4 (negative): without a marker on latest bar, -drawings stays untouched.
	if app.Find("id:tail5-drawings").Drawing != drawingsBefore {
		t.Fatal("DirtyTail unnecessarily re-recorded -drawings when no marker sits on latest bar")
	}

	// Contract 4 (positive): attach marker on latest bar -> DirtyTail refreshes -drawings!
	app.Post(func() {
		c.SetMarkers([]BarMarker{{
			Pane: PricePane, Timestamp: last.Timestamp, Position: MarkerAboveBar, Shape: MarkerArrowDown, Text: "S",
		}})
	})
	app.Settle()
	drawingsWithMarker := app.Find("id:tail5-drawings").Drawing
	sameBar2 := sameBar
	sameBar2.Close = last.Open - 0.1
	app.Post(func() { _ = c.UpdateBar(sameBar2) })
	app.Settle()
	if app.Find("id:tail5-drawings").Drawing == drawingsWithMarker {
		t.Fatal("DirtyTail did not refresh -drawings when a marker is attached to the latest bar")
	}

	// Contract 3: settled measure covering latest bar refreshes -measure on DirtyTail!
	app.Post(func() {
		c.SetTool(ToolMeasure, "")
	})
	app.Settle()
	var pStart, pEnd PlotPoint
	app.Post(func() {
		pStart, _ = c.DataToScreen(DataPoint{Pane: PricePane, Timestamp: bars[len(bars)-10].Timestamp, Value: bars[len(bars)-10].Close})
		pEnd, _ = c.DataToScreen(DataPoint{Pane: PricePane, Timestamp: last.Timestamp, Value: sameBar2.Close})
	})
	app.Settle()
	app.MouseDownAt("id:tail5", core.Point{X: core.Points(pStart.X), Y: core.Points(pStart.Y)}, core.MouseButtonLeft)
	app.MouseUpAt("id:tail5", core.Point{X: core.Points(pStart.X), Y: core.Points(pStart.Y)}, core.MouseButtonLeft)
	app.MouseDownAt("id:tail5", core.Point{X: core.Points(pEnd.X), Y: core.Points(pEnd.Y)}, core.MouseButtonLeft)
	app.MouseUpAt("id:tail5", core.Point{X: core.Points(pEnd.X), Y: core.Points(pEnd.Y)}, core.MouseButtonLeft)
	measureBefore := app.Find("id:tail5-measure").Drawing
	plotBefore = app.Find("id:tail5-plot").Drawing
	sameBar3 := sameBar2
	sameBar3.Close = last.Open + 0.15
	app.Post(func() { _ = c.UpdateBar(sameBar3) })
	app.Settle()
	if app.Find("id:tail5-measure").Drawing == measureBefore {
		t.Fatal("DirtyTail did not refresh -measure covering latest bar")
	}
	if app.Find("id:tail5-plot").Drawing != plotBefore {
		t.Fatal("DirtyTail with measure unexpectedly re-recorded -plot")
	}

	// Contract 5: FitAll mode refreshes -plot on latest bar update!
	app.Post(func() { c.SetFitAll(true) })
	app.Settle()
	fitPlotBefore := app.Find("id:tail5-plot").Drawing
	sameBar4 := sameBar3
	sameBar4.Close = last.Open - 0.2
	app.Post(func() { _ = c.UpdateBar(sameBar4) })
	app.Settle()
	if app.Find("id:tail5-plot").Drawing == fitPlotBefore {
		t.Fatal("FitAll latest bar update did not refresh -plot")
	}
}

func TestCollapsedPaneAndDualAxisLayout(t *testing.T) {
	bars := makeTestBars(200)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 600, TestID: "dual"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		if err := c.AddAxis(PricePane, AxisOptions{ID: "left", Side: AxisLeft, Mode: ScaleLinear, Precision: 2}); err != nil {
			t.Fatal(err)
		}
		if err := c.AddCompareSeries("cmp", PricePane, "left", AlignExact, core.RGBA(0x38bdf8, 1), "CMP", bars); err != nil {
			t.Fatal(err)
		}
		if err := c.SetPaneCollapsed(VolumePane, true); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1280, 600))
	app.Settle()

	if c.SetPaneCollapsed(PricePane, true) != ErrPane {
		t.Fatal("collapsing PricePane should fail with ErrPane")
	}
	// Verify left axis gutter shifted plotLeft > 0 so DataToScreen maps inside plot area.
	var pt PlotPoint
	var ok bool
	app.Post(func() {
		pt, ok = c.DataToScreen(DataPoint{Pane: PricePane, Axis: "left", Timestamp: bars[len(bars)-1].Timestamp, Value: bars[len(bars)-1].Close})
	})
	app.Settle()
	if !ok || pt.X < 70 {
		t.Fatalf("dual-axis DataToScreen = (%+v, %v), expected X >= 70 (left axis gutter)", pt, ok)
	}
}

func TestHoverRefreshesAndClearsAfterOverlayMutations(t *testing.T) {
	bars := makeTestBars(300)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 500, TestID: "hover-life"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1000, 500), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
	app.Settle()
	ov := Overlay{ID: "rect", Kind: OverlayRectangle, Pane: PricePane, Points: []Anchor{{Timestamp: bars[265].Timestamp, Value: 98}, {Timestamp: bars[280].Timestamp, Value: 104}}}
	var pt core.Point
	add := func() {
		app.Post(func() {
			ov.Hidden = false
			if err := c.AddOverlay(ov); err != nil {
				t.Fatal(err)
			}
			p0, _ := c.DataToScreen(DataPoint{Timestamp: ov.Points[0].Timestamp, Value: ov.Points[0].Value})
			p1, _ := c.DataToScreen(DataPoint{Timestamp: ov.Points[1].Timestamp, Value: ov.Points[1].Value})
			pt = core.Point{X: core.Points((p0.X + p1.X) / 2), Y: core.Points((p0.Y + p1.Y) / 2)}
		})
		app.Settle()
	}
	hover := func() {
		app.HoverAt("id:hover-life", core.Point{X: 30, Y: 30})
		base := app.Find("id:hover-life-plot").Drawing
		draw := app.Find("id:hover-life-drawings").Drawing
		app.HoverAt("id:hover-life", pt)
		if app.Query("id:hover-life-interact") == nil {
			t.Fatal("missing highlight")
		}
		if app.Find("id:hover-life-plot").Drawing != base || app.Find("id:hover-life-drawings").Drawing != draw {
			t.Fatal("hover re-recorded persistent layers")
		}
	}
	gone := func() {
		t.Helper()
		app.Settle()
		if app.Query("id:hover-life-interact") != nil {
			t.Fatal("stale hover layer after overlay mutation")
		}
	}
	add()
	var exportBefore []byte
	app.Post(func() {
		img, err := c.ExportImage(ExportOptions{Width: 1000, Height: 500})
		if err != nil {
			t.Fatal(err)
		}
		exportBefore = append([]byte(nil), img.Pix...)
	})
	hover()
	app.Post(func() {
		img, err := c.ExportImage(ExportOptions{Width: 1000, Height: 500})
		if err != nil || !bytes.Equal(img.Pix, exportBefore) {
			t.Fatal("hover leaked into export pixels", err)
		}
	})
	markers := []BarMarker{{Timestamp: bars[len(bars)-1].Timestamp, Pane: PricePane, Shape: MarkerArrowUp, Position: MarkerAboveBar, Text: "live"}}
	app.Post(func() { c.SetMarkers(markers) })
	app.Settle()
	whileHovered := app.Find("id:hover-life-drawings").Drawing.Ops
	app.HoverAt("id:hover-life", core.Point{X: 30, Y: 30})
	app.Post(func() { c.SetMarkers(markers) })
	app.Settle()
	if !reflect.DeepEqual(whileHovered, app.Find("id:hover-life-drawings").Drawing.Ops) {
		t.Fatal("marker refresh persisted hover style")
	}
	hover()
	first := app.Find("id:hover-life-interact").Drawing
	app.Post(func() {
		ov.Style = &OverlayStyle{Color: core.RGBA(0xf09b75, 1), FillAlpha: .4}
		if err := c.UpdateOverlay(ov); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	if app.Find("id:hover-life-interact").Drawing == first {
		t.Fatal("same-ID updated style left stale highlight")
	}
	app.Post(func() {
		ov.Hidden = true
		if err := c.UpdateOverlay(ov); err != nil {
			t.Fatal(err)
		}
	})
	gone()
	app.Post(func() { c.ClearOverlays() })
	gone()
	add()
	hover()
	app.Post(func() { c.RemoveOverlay(ov.ID) })
	gone()
	add()
	hover()
	app.Post(func() { c.ClearOverlays() })
	gone()
	add()
	hover()
	app.Post(func() { c.Undo() })
	gone()
	app.Post(func() { c.Redo() })
	app.Settle()
	hover()
	// Same ID with new geometry must not keep an old hover reference.
	app.Post(func() {
		moved := ov
		moved.Points = []Anchor{{Timestamp: bars[230].Timestamp, Value: 98}, {Timestamp: bars[240].Timestamp, Value: 104}}
		if err := c.UpdateOverlay(moved); err != nil {
			t.Fatal(err)
		}
	})
	gone()
	app.Post(func() {
		if !c.Undo() {
			t.Fatal("undo geometry")
		}
	})
	hover()
	app.Post(func() {
		if !c.Redo() {
			t.Fatal("redo geometry")
		}
	})
	gone()
	app.Post(func() {
		if !c.Undo() {
			t.Fatal("undo geometry again")
		}
	})
	hover()
	app.MouseDownAt("id:hover-life", pt, core.MouseButtonLeft)
	app.MouseUpAt("id:hover-life", pt, core.MouseButtonLeft)
	app.Settle()
	app.Post(func() {
		if c.SelectedOverlay() != ov.ID {
			t.Fatalf("keyboard fixture selection=%q", c.SelectedOverlay())
		}
	})
	app.HoverAt("id:hover-life", pt)
	app.Key("Delete")
	gone()
	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "hover-pane", Label: "test"}); err != nil {
			t.Fatal(err)
		}
		if err := c.SetAxisManualScale("hover-pane", DefaultAxis, &Bounds{Low: -1, High: 1}); err != nil {
			t.Fatal(err)
		}
		if err := c.AddOverlay(Overlay{ID: "pane-line", Kind: OverlayHorizontalLine, Pane: "hover-pane", Points: []Anchor{{Timestamp: bars[275].Timestamp, Value: 0}}}); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	var panePt core.Point
	app.Post(func() {
		p, ok := c.DataToScreen(DataPoint{Pane: "hover-pane", Timestamp: bars[275].Timestamp, Value: 0})
		if !ok {
			t.Fatal("custom pane projection")
		}
		panePt = core.Point{X: core.Points(p.X), Y: core.Points(p.Y)}
	})
	app.Settle()
	app.HoverAt("id:hover-life", panePt)
	if app.Query("id:hover-life-interact") == nil {
		t.Fatal("custom pane hover missing")
	}
	app.Post(func() {
		if err := c.RemovePane("hover-pane"); err != nil {
			t.Fatal(err)
		}
	})
	gone()
	app.Post(func() {
		if err := c.RestoreOverlays(OverlayDocument{Version: OverlayDocumentVersion, Overlays: []Overlay{}}); err != nil {
			t.Fatal(err)
		}
	})
	gone()
}

func TestHistoricalCursorReadoutsIgnoreSameRangeTail(t *testing.T) {
	bars := makeTestBars(300)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 600, TestID: "historic-tail"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		c.SetPaneLegendsVisible(true)
		if err := c.SetTooltipMode(TooltipFixed); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1280, 600))
	app.Settle()
	app.HoverAt("id:historic-tail", core.Point{X: 500, Y: 200})
	app.Post(func() {
		if !c.cursor.Shown || c.cursor.Index >= c.store.Len()-1 {
			t.Fatalf("fixture did not select a historical bar: %+v", c.cursor)
		}
	})
	app.Settle()
	plot := app.Find("id:historic-tail-plot").Drawing
	tail := app.Find("id:historic-tail-tail").Drawing
	chrome := app.Find("id:historic-tail-chrome").Drawing
	tooltip := app.Find("id:historic-tail-tooltip-fixed").Drawing
	last := bars[len(bars)-1]
	last.Close = last.Open + .1
	app.Post(func() {
		if err := c.UpdateBar(last); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	if app.Find("id:historic-tail-plot").Drawing != plot ||
		app.Find("id:historic-tail-tail").Drawing == tail {
		t.Fatal("same-range tail update did not use the narrow tail path")
	}
	if app.Find("id:historic-tail-chrome").Drawing != chrome ||
		app.Find("id:historic-tail-tooltip-fixed").Drawing != tooltip {
		t.Fatal("tail update needlessly re-recorded historical readouts")
	}
}
