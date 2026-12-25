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
