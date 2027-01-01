package klinechart

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/interact"
)

func TestOverlayDocumentVersion2AtomicAndRemovePanePrunesUndo(t *testing.T) {
	bars := makeTestBars(150)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 600, TestID: "ov"})
		if _, err := c.SetSeries(Series{Symbol: "600519.SH", Interval: "1d"}, bars); err != nil {
			t.Fatal(err)
		}
		if err := c.AddPane(PaneOptions{ID: "macd", Label: "MACD"}); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1000, 600))
	app.Settle()

	app.Post(func() {
		if err := c.AddOverlay(Overlay{
			ID:   "h1",
			Kind: OverlayHorizontalLine,
			Pane: PricePane,
			Points: []Anchor{
				{Timestamp: bars[100].Timestamp, Value: bars[100].Close},
			},
		}); err != nil {
			t.Fatalf("AddOverlay failed: %v", err)
		}

		// Version 1 rejected atomically without touching existing overlays.
		v1 := OverlayDocument{Version: 1, Symbol: "600519.SH"}
		if err := c.RestoreOverlays(v1); !errors.Is(err, ErrInvalidDocument) {
			t.Fatalf("RestoreOverlays v1 err = %v, want ErrInvalidDocument", err)
		}
		if got := len(c.SnapshotOverlays().Overlays); got != 1 {
			t.Fatalf("overlays mutated after rejected v1 restore: %d", got)
		}

		// Version 2 JSON round-trip succeeds.
		doc := c.SnapshotOverlays()
		if doc.Version != OverlayDocumentVersion {
			t.Fatalf("SnapshotOverlays version = %d, want %d", doc.Version, OverlayDocumentVersion)
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var decoded OverlayDocument
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		if err := c.RestoreOverlays(decoded); err != nil {
			t.Fatalf("RestoreOverlays v2 failed: %v", err)
		}

		// Add overlay on custom pane: RemovePane must cascade-prune the overlay, selection,
		// and undo history so Undo/Redo cannot resurrect it.
		if err := c.AddOverlay(Overlay{
			ID:     "macd-h1",
			Kind:   OverlayHorizontalLine,
			Pane:   "macd",
			Points: []Anchor{{Timestamp: bars[100].Timestamp, Value: 1}},
		}); err != nil {
			t.Fatal(err)
		}
		c.SelectOverlay("macd-h1")
		if err := c.RemovePane("macd"); err != nil {
			t.Fatal(err)
		}
		if c.SelectedOverlay() != "" {
			t.Fatalf("RemovePane left stale selection %q", c.SelectedOverlay())
		}
		c.Undo()
		c.Redo()
		for _, ov := range c.SnapshotOverlays().Overlays {
			if ov.ID == "macd-h1" {
				t.Fatal("RemovePane failed to prune undo history for macd overlay")
			}
		}
	})
	app.Settle()
}

func TestFutureWhitespaceDataScreenRoundTrip(t *testing.T) {
	bars := makeTestBars(150)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 600, TestID: "fut"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		c.SetRightOffsetBars(15)
		return c.View()
	}, nsgotest.Size(1000, 600))
	app.Settle()

	app.Post(func() {
		last := bars[len(bars)-1]
		dp := DataPoint{Pane: PricePane, Timestamp: last.Timestamp, OffsetBars: 6, Value: last.Close}
		pt, ok := c.DataToScreen(dp)
		if !ok {
			t.Fatal("DataToScreen failed for future whitespace point")
		}
		back, ok := c.ScreenToData(pt)
		if !ok || back.Timestamp != last.Timestamp || back.OffsetBars != 6 {
			t.Fatalf("ScreenToData round-trip = (%+v, %v), want OffsetBars=6", back, ok)
		}
	})
	app.Settle()
}

func TestChartPairedPointerAndBlurScaleRollback(t *testing.T) {
	bars := makeTestBars(300)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 400, TestID: "paired"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		return core.View{Children: []core.Node{c.View(), core.View{TestID: "outside", Style: core.Style{Height: core.Pt(70), Width: core.Pct(100)}, OnMouseDown: func(core.MouseButtonEvent) {}}}}
	}, nsgotest.Size(1000, 480))
	app.Settle()
	app.Post(func() { c.PanBars(-30) })
	app.Settle()
	p := core.Point{X: 300, Y: 160}
	app.MouseDownAt("id:paired", p, core.MouseButtonLeft)
	app.MouseUpAt("id:paired", p, core.MouseButtonLeft)
	vr := c.VisibleRange()
	app.MouseDownAt("id:outside", core.Point{X: 100, Y: 20}, core.MouseButtonLeft)
	app.HoverAt("id:paired", core.Point{X: 400, Y: 160})
	app.MouseUpAt("id:outside", core.Point{X: 100, Y: 20}, core.MouseButtonLeft)
	if c.VisibleRange() != vr {
		t.Fatal("press in other view moved chart")
	}
	// The driver synthesizes mouse-up on relayout; execute the same
	// event-result path on the mounted chart in one engine turn.
	app.Post(func() {
		ctx := c.interactContext(true)
		pt := gfx.Point{X: ctx.Layout.PlotRight() + 12, Y: 160}
		c.applyInteractResult(c.interact.OnMouseDown(ctx, pt, interact.Modifiers{}))
		pt.Y += 40
		c.applyInteractResult(c.interact.OnMouseMove(ctx, pt, true, interact.Modifiers{}))
		pane, _ := c.frame.Snapshot().Layout.PaneByID(PricePane)
		if pane.Axes[0].Spec.ManualScale == nil || c.interact.Gesture() != interact.GestureAxisDrag {
			t.Fatal("fixture did not pin scale")
		}
		c.handleBlur()
		pane, _ = c.frame.Snapshot().Layout.PaneByID(PricePane)
		if pane.Axes[0].Spec.ManualScale != nil {
			t.Fatal("blur failed to restore auto scale")
		}
	})
	app.Settle()
	app.MouseDownAt("id:paired", p, core.MouseButtonLeft)
	app.HoverAt("id:paired", core.Point{X: 400, Y: 160})
	app.MouseUpAt("id:paired", core.Point{X: 400, Y: 160}, core.MouseButtonLeft)
	if c.VisibleRange() == vr {
		t.Fatal("next normal paired drag was dropped")
	}
}

func TestDraftPanOverExistingRectangle(t *testing.T) {
	bars := makeTestBars(300)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 400, TestID: "draft-pan"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(900, 400))
	app.Settle()
	app.Post(func() {
		c.PanBars(-30)
		idx := c.VisibleRange().From + 20
		ov := Overlay{ID: "rectangle", Kind: OverlayRectangle, Pane: PricePane, Points: []Anchor{{Timestamp: bars[idx].Timestamp, Value: bars[idx].Close}, {Timestamp: bars[idx+10].Timestamp, Value: bars[idx+10].Close + 1}}}
		if err := c.AddOverlay(ov); err != nil {
			t.Fatal(err)
		}
		c.SetTool(ToolDrawing, OverlayTrendLine)
		ctx := c.interactContext(true)
		p := gfx.Point{X: ctx.Layout.PlotLeft + 100, Y: 180}
		c.applyInteractResult(c.interact.OnMouseDown(ctx, p, interact.Modifiers{}))
		c.applyInteractResult(c.interact.OnMouseUp(ctx, p, interact.Modifiers{}))
		draft, ok := c.interact.Draft()
		if !ok {
			t.Fatal("no draft")
		}
		p2, ok := c.DataToScreen(DataPoint{Pane: PricePane, Timestamp: ov.Points[0].Timestamp, Value: ov.Points[0].Value})
		if !ok {
			t.Fatal("no rectangle projection")
		}
		hit := gfx.Point{X: p2.X, Y: p2.Y}
		ctx = c.interactContext(true)
		if c.interact.HitTest(ctx, hit).Kind != interact.HitOverlayHandle {
			t.Fatal("fixture missed handle")
		}
		vr := c.VisibleRange()
		c.applyInteractResult(c.interact.OnMouseDown(ctx, hit, interact.Modifiers{}))
		end := gfx.Point{X: hit.X + 45, Y: hit.Y}
		c.applyInteractResult(c.interact.OnMouseMove(ctx, end, true, interact.Modifiers{}))
		if c.panSlab == nil || c.VisibleRange() == vr {
			t.Fatal("draft drag did not start retained viewport pan")
		}
		c.applyInteractResult(c.interact.OnMouseUp(c.interactContext(true), end, interact.Modifiers{}))
		got, ok := c.interact.Draft()
		if !ok || got.Points[0] != draft.Points[0] || len(c.SnapshotOverlays().Overlays) != 1 {
			t.Fatal("draft anchor changed or committed")
		}
		ctx = c.interactContext(true)
		p = gfx.Point{X: ctx.Layout.PlotLeft + 500, Y: 180}
		c.applyInteractResult(c.interact.OnMouseDown(ctx, p, interact.Modifiers{}))
		c.applyInteractResult(c.interact.OnMouseUp(ctx, p, interact.Modifiers{}))
		if len(c.SnapshotOverlays().Overlays) != 2 {
			t.Fatal("next click did not complete draft")
		}
	})
	app.Settle()
}

func TestChartBoxZoomAcrossRightWhitespace(t *testing.T) {
	bars := makeTestBars(200)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 400, TestID: "box-whitespace"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		c.SetRightOffsetBars(20)
		return c.View()
	}, nsgotest.Size(1280, 400))
	app.Settle()
	original := c.VisibleRange()
	run := func(reverse bool) Range {
		t.Helper()
		var start, end gfx.Point
		app.Post(func() {
			c.SetTool(ToolBoxZoom, "")
			ctx := c.interactContext(true)
			start = gfx.Point{X: ctx.Layout.PlotLeft + ctx.Layout.Time.Center(170), Y: 180}
			end = gfx.Point{X: ctx.Layout.PlotLeft + ctx.Layout.Time.Center(204), Y: 180}
			if reverse {
				start, end = end, start
			}
			c.applyInteractResult(c.interact.OnMouseDown(ctx, start, interact.Modifiers{}))
		})
		app.Settle()
		before := app.Find("id:box-whitespace-plot").Drawing
		app.Post(func() {
			c.applyInteractResult(c.interact.OnMouseMove(c.interactContext(true), end, true, interact.Modifiers{}))
		})
		app.Settle()
		if app.Find("id:box-whitespace-plot").Drawing != before {
			t.Fatal("box preview re-recorded plot")
		}
		app.Post(func() {
			c.applyInteractResult(c.interact.OnMouseUp(c.interactContext(true), end, interact.Modifiers{}))
		})
		app.Settle()
		return c.VisibleRange()
	}
	a := run(false)
	if a == original || a.From > 170 || a.To != 200 {
		t.Fatalf("range %v did not retain selected historical tail", a)
	}
	app.Post(func() { _ = c.SetData(bars) })
	app.Settle()
	if b := run(true); b != a {
		t.Fatalf("reverse range %v differs from forward %v", b, a)
	}
}

func TestHoverInvalidatedByToolAndProjectionChanges(t *testing.T) {
	tests := []struct {
		name   string
		pane   PaneID
		action func(*Chart)
	}{
		{"N2-drawing", PricePane, func(c *Chart) { c.SetTool(ToolDrawing, OverlayTrendLine) }},
		{"N2-measure", PricePane, func(c *Chart) { c.SetTool(ToolMeasure, "") }},
		{"N2-box", PricePane, func(c *Chart) { c.SetTool(ToolBoxZoom, "") }},
		{"B2-viewport-pan", PricePane, func(c *Chart) { c.PanBars(-160) }},
		{"B2-scale", PricePane, func(c *Chart) {
			if e := c.SetAxisManualScale(PricePane, DefaultAxis, &Bounds{Low: 50, High: 80}); e != nil {
				t.Fatal(e)
			}
		}},
		{"B2-collapse", VolumePane, func(c *Chart) {
			if e := c.SetPaneCollapsed(VolumePane, true); e != nil {
				t.Fatal(e)
			}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bars := makeTestBars(500)
			var c *Chart
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				c = New(cx, Options{Height: 600, TestID: "closure"})
				if err := c.SetData(bars); err != nil {
					t.Fatal(err)
				}
				return c.View()
			}, nsgotest.Size(1280, 600), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
			app.Settle()
			var pt core.Point
			app.Post(func() {
				v0, v1 := 98., 104.
				if tc.pane == VolumePane {
					v0, v1 = 20000, 42000
				}
				ov := Overlay{ID: "review-rect", Kind: OverlayRectangle, Pane: tc.pane, Points: []Anchor{{Timestamp: bars[465].Timestamp, Value: v0}, {Timestamp: bars[480].Timestamp, Value: v1}}}
				if err := c.AddOverlay(ov); err != nil {
					t.Fatal(err)
				}
				p0, ok0 := c.DataToScreen(DataPoint{Pane: tc.pane, Timestamp: ov.Points[0].Timestamp, Value: v0})
				p1, ok1 := c.DataToScreen(DataPoint{Pane: tc.pane, Timestamp: ov.Points[1].Timestamp, Value: v1})
				if !ok0 || !ok1 {
					t.Fatal("fixture coordinates")
				}
				pt = core.Point{X: core.Points((p0.X + p1.X) / 2), Y: core.Points((p0.Y + p1.Y) / 2)}
			})
			app.Settle()
			app.HoverAt("id:closure", pt)
			app.Settle()
			app.Post(func() {
				if h := c.interact.Hover(); h.OverlayID != "review-rect" {
					t.Fatalf("fixture hover: %+v", h)
				}
			})
			app.Settle()
			if app.Query("id:closure-interact") == nil {
				t.Fatal("no hover mount")
			}
			baseBefore := app.Find("id:closure-plot").Drawing
			app.Post(func() { c.commit(gfx.DirtyTail | gfx.DirtyCursor) })
			app.Settle()
			if app.Query("id:closure-interact") == nil || app.Find("id:closure-plot").Drawing != baseBefore {
				t.Fatal("steady tail/cursor invalidated hover or base")
			}
			drawsBefore := app.Find("id:closure-drawings").Drawing
			app.Post(func() { tc.action(c) })
			app.Settle()
			var h, actual interact.HitResult
			app.Post(func() {
				h = c.interact.Hover()
				actual = c.interact.HitTest(c.interactContext(true), gfx.Point{X: float64(pt.X), Y: float64(pt.Y)})
			})
			app.Settle()
			mounted := app.Query("id:closure-interact") != nil
			t.Logf("hover=%+v actual=%+v transientMounted=%v baseSame=%v drawingSame=%v", h, actual, mounted, app.Find("id:closure-plot").Drawing == baseBefore, app.Find("id:closure-drawings").Drawing == drawsBefore)
			if h.Kind != interact.HitNone || mounted {
				t.Errorf("stale hover or transient layer")
			}
			if tc.name[:2] == "N2" {
				if app.Find("id:closure-plot").Drawing != baseBefore || app.Find("id:closure-drawings").Drawing != drawsBefore {
					t.Fatal("tool activation re-recorded persistent canvases")
				}
				app.HoverAt("id:closure", core.Point{X: 30, Y: 30})
				app.Settle()
				app.Post(func() {
					if c.interact.Hover().Kind != interact.HitNone {
						t.Fatal("hover reappeared in non-idle tool")
					}
				})
				app.Settle()
			}
		})
	}
}

func TestToolHoverDoesNotFreezeDuringRetainedPan(t *testing.T) {
	bars := makeTestBars(500)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 600, TestID: "pan-review"})
		if e := c.SetData(bars); e != nil {
			t.Fatal(e)
		}
		return c.View()
	}, nsgotest.Size(1280, 600))
	app.Settle()
	var pt core.Point
	app.Post(func() {
		c.PanBars(-20)
		ov := Overlay{ID: "review-rect", Kind: OverlayRectangle, Pane: PricePane, Points: []Anchor{{Timestamp: bars[435].Timestamp, Value: 98}, {Timestamp: bars[450].Timestamp, Value: 104}}}
		if e := c.AddOverlay(ov); e != nil {
			t.Fatal(e)
		}
		p0, ok0 := c.DataToScreen(DataPoint{Timestamp: ov.Points[0].Timestamp, Value: ov.Points[0].Value})
		p1, ok1 := c.DataToScreen(DataPoint{Timestamp: ov.Points[1].Timestamp, Value: ov.Points[1].Value})
		if !ok0 || !ok1 {
			t.Fatal("fixture coordinate")
		}
		pt = core.Point{X: core.Points((p0.X + p1.X) / 2), Y: core.Points((p0.Y + p1.Y) / 2)}
	})
	app.Settle()
	app.HoverAt("id:pan-review", pt)
	app.Settle()
	if app.Query("id:pan-review-interact") == nil {
		t.Fatal("missing fixture hover")
	}
	var panActive bool
	var state interact.HitResult
	app.Post(func() {
		c.SetTool(ToolDrawing, OverlayTrendLine)
		ctx := c.interactContext(true)
		p := gfx.Point{X: float64(pt.X), Y: float64(pt.Y)}
		c.applyInteractResult(c.interact.OnMouseDown(ctx, p, interact.Modifiers{}))
		q := gfx.Point{X: p.X + 45, Y: p.Y}
		c.applyInteractResult(c.interact.OnMouseMove(ctx, q, true, interact.Modifiers{}))
		panActive = c.panSlab != nil
		state = c.interact.Hover()
	})
	app.Settle()
	if !panActive {
		t.Fatal("fixture pan not retained")
	}
	after := app.Query("id:pan-review-interact")
	same := len(after) > 0
	t.Logf("PanSlab active=%v hover=%+v transient mounted=%v", panActive, state, same)
	if same || state.Kind != interact.HitNone {
		t.Error("retained pan left idle hover mounted")
	}
}

func TestRepeatedMouseMoveRetainsDrawings(t *testing.T) {
	bars := makeTestBars(500)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 500, TestID: "repeat"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		c.SetPaneLegendsVisible(true)
		c.SetCursorAxisBadgesVisible(true)
		return c.View()
	}, nsgotest.Size(1000, 500))
	app.Post(func() { c.PanBars(-80) })
	app.Settle()
	const selector = "id:repeat"
	pt := core.Point{X: 400, Y: 160}
	for _, drag := range []bool{false, true} {
		if drag {
			app.MouseDownAt(selector, pt, core.MouseButtonLeft)
			pt.X += 36
		}
		app.HoverAt(selector, pt)
		var slab *core.Drawing
		if drag {
			slab = app.Find(selector + "-pan").Drawing
		}
		cursor := app.Find(selector + "-cursor").Drawing
		if cursor == nil || len(cursor.Ops) == 0 {
			t.Fatal("expected a visible cursor")
		}
		base := app.Find(selector + "-plot").Drawing
		for range 6 {
			app.HoverAt(selector, pt)
		}
		if app.Find(selector+"-cursor").Drawing != cursor || app.Find(selector+"-plot").Drawing != base || (drag && app.Find(selector+"-pan").Drawing != slab) {
			t.Errorf("unchanged pointer re-recorded a drawing, dragging=%v", drag)
		}
		pt.Y++
		app.HoverAt(selector, pt)
		if app.Find(selector+"-cursor").Drawing == cursor {
			t.Fatal("vertical move did not update cursor")
		}
	}
	app.MouseUpAt(selector, pt, core.MouseButtonLeft)
}

func TestWheelIsConsumedOnlyWhenChartHandlesIt(t *testing.T) {
	bars := makeTestBars(300)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 500, TestID: "wheel-consume"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1000, 500))
	app.Settle()

	app.Post(func() {
		v := c.View().(core.View)
		pos := core.Point{X: 400, Y: 200}
		if v.OnWheel(core.WheelEvent{Position: pos}) {
			t.Fatal("wheel without movement must be declined")
		}
		if !v.OnWheel(core.WheelEvent{Position: pos, Touchpad: true, Phase: core.GestureBegan}) {
			t.Fatal("touchpad gesture start must be claimed")
		}
		if v.OnWheel(core.WheelEvent{Position: pos, Delta: core.Point{X: 60}}) {
			t.Fatal("pan past the right edge must be declined")
		}
		if !v.OnWheel(core.WheelEvent{Position: pos, Delta: core.Point{Y: 120}}) {
			t.Fatal("vertical wheel zoom must be consumed")
		}
		if !v.OnWheel(core.WheelEvent{Position: pos, Delta: core.Point{X: -60}}) {
			t.Fatal("horizontal wheel pan must be consumed")
		}
		if !v.OnWheel(core.WheelEvent{Position: pos, Delta: core.Point{Y: 10000}}) {
			t.Fatal("zoom up to the limit must be consumed")
		}
		if v.OnWheel(core.WheelEvent{Position: pos, Delta: core.Point{Y: 10000}}) {
			t.Fatal("zoom at the limit must be declined")
		}
	})
	app.Settle()
}

func TestTouchpadGestureOverChartIsClaimed(t *testing.T) {
	bars := makeTestBars(300)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 500, TestID: "touch-consume"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		return core.Scroll{
			TestID:   "touch-page",
			Style:    core.Style{Width: core.Pct(100), Height: core.Pct(100)},
			Children: []core.Node{c.View()},
		}
	}, nsgotest.Size(1000, 400))
	app.Settle()
	var before Range
	app.Post(func() { before = c.VisibleRange() })
	app.Settle()
	app.TouchpadScroll("id:touch-consume", core.Point{}, core.Point{Y: -30}, core.Point{Y: -40})
	app.Settle()
	app.Post(func() {
		if got := c.VisibleRange(); got == before {
			t.Fatal("touchpad gesture did not zoom the chart")
		}
	})
	if y := app.Find("id:touch-page").Offset.Y; y != 0 {
		t.Fatalf("outer scroll view moved to %v during a claimed touchpad gesture", y)
	}
}

func TestUndoRedoShortcutsUsePhysicalKeyOnNonLatinLayout(t *testing.T) {
	bars := makeTestBars(300)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 500, TestID: "layout-shortcut"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		for i, id := range []string{"a", "b"} {
			bar := bars[10+i*10]
			if err := c.AddOverlay(Overlay{
				ID:     id,
				Kind:   OverlayHorizontalLine,
				Pane:   PricePane,
				Points: []Anchor{{Timestamp: bar.Timestamp, Value: bar.Close}},
			}); err != nil {
				t.Fatal(err)
			}
		}
		return c.View()
	}, nsgotest.Size(1000, 500), nsgotest.Environment(core.Environment{
		OS:           core.OSWindows,
		Idiom:        core.IdiomDesktop,
		KeyCodeNames: map[string]string{"KeyZ": "я", "KeyY": "н"},
	}))
	app.Settle()
	app.Focus("id:layout-shortcut")
	overlays := func() int {
		var n int
		app.Post(func() { n = len(c.SnapshotOverlays().Overlays) })
		app.Settle()
		return n
	}
	if got := overlays(); got != 2 {
		t.Fatalf("fixture overlays = %d, want 2", got)
	}
	app.KeyDown("ctrl")
	app.KeyCode("KeyZ")
	app.KeyUp("ctrl")
	if got := overlays(); got != 1 {
		t.Fatalf("Ctrl+physical Z undo left %d overlays, want 1", got)
	}
	app.KeyDown("ctrl")
	app.KeyCode("KeyY")
	app.KeyUp("ctrl")
	if got := overlays(); got != 2 {
		t.Fatalf("Ctrl+physical Y redo left %d overlays, want 2", got)
	}
}
