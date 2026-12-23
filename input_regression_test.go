package klinechart

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func inputChart(t *testing.T, bars []Bar, setup func(*Chart)) (*nsgotest.App, *Chart, core.View) {
	t.Helper()
	var c *Chart
	var view core.View
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 560, TestID: "chart"})
		if err := c.SetData(bars); err != nil {
			t.Error(err)
		}
		if setup != nil {
			setup(c)
		}
		view = c.View().(core.View)
		return view
	}, nsgotest.Size(960, 560))
	app.Settle()
	return app, c, view
}

func pressAt(view *core.View, p PlotPoint) {
	ev := core.PressEvent{Position: core.Point{X: core.Points(p.X), Y: core.Points(p.Y)}}
	view.OnPressDown(ev)
	view.OnPress(ev)
}

func dragPan(view *core.View, at core.Point, translations ...float64) {
	view.OnPan(core.PanEvent{Phase: core.GestureBegan, Position: at})
	for i, x := range translations {
		phase := core.GestureChanged
		if i == len(translations)-1 {
			phase = core.GestureEnded
		}
		view.OnPan(core.PanEvent{Phase: phase, Position: at, Translation: core.Point{X: core.Points(x)}})
	}
}

func TestDrawAnchorSurvivesPanAndLateClick(t *testing.T) {
	bars := historyBars(400)
	app, c, view := inputChart(t, bars, nil)
	app.Post(func() {
		if err := c.BeginDrawing(TrendLine); err != nil {
			t.Fatal(err)
		}
		f := c.coordinateFrameFor(c.bounds)
		first, ok := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[320].Timestamp, Value: bars[320].Close})
		if !ok {
			t.Fatal("first anchor is not convertible")
		}
		pressAt(&view, first)
		if c.drawing.start == nil {
			t.Fatal("first anchor was not placed")
		}
		anchor := *c.drawing.start
		before := c.VisibleRange()
		at := core.Point{X: core.Points(first.X - 60), Y: core.Points(first.Y + 20)}
		view.OnPressDown(core.PressEvent{Position: at})
		dragPan(&view, at, 45, 90, 120)
		if after := c.VisibleRange(); after.To >= before.To {
			t.Fatalf("drag did not pan: %v → %v", before, after)
		}
		// The backend release that arrives after a recognized pan is not a click.
		view.OnPress(core.PressEvent{Position: at})
		if len(c.SnapshotDrawings().Drawings) != 0 || c.drawing.start == nil || *c.drawing.start != anchor {
			t.Fatal("late click completed the drawing or lost the first anchor")
		}
		f = c.coordinateFrameFor(c.bounds)
		second, ok := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[350].Timestamp, Value: bars[350].Close})
		if !ok {
			t.Fatal("second anchor is not convertible after pan")
		}
		pressAt(&view, second)
		drawings := c.SnapshotDrawings().Drawings
		if len(drawings) != 1 || drawings[0].Kind != TrendLine || drawings[0].Start != anchor || drawings[0].End == nil {
			t.Fatalf("next deliberate press did not finish the original drawing: %+v", drawings)
		}
		if c.activeTool() != toolIdle {
			t.Fatal("drawing tool stayed active after completion")
		}
	})
	app.Settle()
}

func TestMeasureAnchorSurvivesPanAndLateClick(t *testing.T) {
	bars := historyBars(400)
	app, c, view := inputChart(t, bars, nil)
	app.Post(func() {
		c.BeginMeasure()
		f := c.coordinateFrameFor(c.bounds)
		first, ok := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[320].Timestamp, Value: bars[320].Low})
		if !ok {
			t.Fatal("first anchor is not convertible")
		}
		pressAt(&view, first)
		if c.measure.start == nil {
			t.Fatal("first measure anchor was not placed")
		}
		anchor := *c.measure.start
		before := c.VisibleRange()
		at := core.Point{X: core.Points(first.X - 60), Y: core.Points(first.Y + 20)}
		view.OnPressDown(core.PressEvent{Position: at})
		dragPan(&view, at, 45, 90, 120)
		if after := c.VisibleRange(); after.To >= before.To {
			t.Fatalf("drag did not pan after the first measure anchor: %v → %v", before, after)
		}
		view.OnPress(core.PressEvent{Position: at})
		if c.measure.end != nil {
			t.Fatal("late click placed the second measure anchor")
		}
		if c.measure.start == nil || *c.measure.start != anchor {
			t.Fatal("first measure anchor was lost")
		}
		f = c.coordinateFrameFor(c.bounds)
		second, ok := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[350].Timestamp, Value: bars[350].High})
		if !ok {
			t.Fatal("second anchor is not convertible after pan")
		}
		pressAt(&view, second)
		stats, ok := c.MeasureResult()
		if !ok || stats.BarCount != 31 || stats.Start != anchor {
			t.Fatalf("measure did not finish with the preserved first anchor: ok=%v stats=%+v", ok, stats)
		}
		if c.MeasureActive() || c.activeTool() != toolIdle {
			t.Fatal("measure tool stayed active after completion")
		}
	})
	app.Settle()
}

func TestInputToolModesAndValidation(t *testing.T) {
	bars := historyBars(200)
	app, c, _ := inputChart(t, bars, nil)
	app.Post(func() {
		if c.activeTool() != toolIdle {
			t.Fatal("fresh chart is not idle")
		}
		if err := c.BeginDrawing(TrendLine); err != nil {
			t.Fatal(err)
		}
		if c.activeTool() != toolDrawing {
			t.Fatal("drawing mode was not derived")
		}
		if err := c.BeginDrawing("bogus"); !errors.Is(err, ErrDrawing) || c.activeTool() != toolDrawing || c.drawing.tool != TrendLine {
			t.Fatal("invalid BeginDrawing replaced the armed tool")
		}
		if err := c.BeginTextDrawing(strings.Repeat("x", 121)); !errors.Is(err, ErrDrawing) || c.activeTool() != toolDrawing || c.drawing.tool != TrendLine {
			t.Fatal("invalid BeginTextDrawing replaced the armed tool")
		}
		c.BeginMeasure()
		if c.activeTool() != toolMeasure || c.drawing.tool != "" {
			t.Fatal("BeginMeasure did not take over the mode")
		}
		if err := c.BeginDrawing("bogus"); !errors.Is(err, ErrDrawing) || c.activeTool() != toolMeasure || !c.MeasureActive() {
			t.Fatal("invalid BeginDrawing disturbed the armed measure")
		}
		c.BeginBoxZoom()
		if c.activeTool() != toolBoxZoom || c.measure.armed || c.MeasureActive() {
			t.Fatal("BeginBoxZoom did not take over the mode")
		}
		if !c.CancelBoxZoom() || c.activeTool() != toolIdle {
			t.Fatal("CancelBoxZoom did not return to idle")
		}

		c.BeginMeasure()
		f := c.coordinateFrameFor(c.bounds)
		p1, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[150].Timestamp, Value: bars[150].Low})
		p2, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[170].Timestamp, Value: bars[170].High})
		if !c.pressMeasure(p1) || !c.pressMeasure(p2) {
			t.Fatal("measure did not finalize")
		}
		if c.activeTool() != toolIdle || c.MeasureActive() {
			t.Fatal("a finalized ruler must not stay a modal tool")
		}
		if _, ok := c.MeasureResult(); !ok {
			t.Fatal("finalized ruler result is not readable")
		}
		if !c.CancelMeasure() {
			t.Fatal("finalized ruler was not cancelled")
		}
	})
	app.Settle()
}

func TestInputDispatchOrderAndEscapeSequence(t *testing.T) {
	bars := historyBars(400)
	app, c, view := inputChart(t, bars, func(c *Chart) {
		if err := c.AddPane(PaneOptions{ID: "sub", Label: "Sub"}); err != nil {
			t.Error(err)
		}
	})
	app.Post(func() {
		// 1. Right-axis drag belongs to the axis and double click restores auto scale.
		g := c.displayFrame().geometry
		axisX := g.Width + 12
		axisY := (g.PriceTop + g.PriceBottom) / 2
		axisPoint := core.Point{X: core.Points(axisX), Y: core.Points(axisY)}
		if err := c.BeginDrawing(TrendLine); err != nil {
			t.Fatal(err)
		}
		view.OnPressDown(core.PressEvent{Position: axisPoint})
		if c.axisDrag == nil || c.drawing.drag != nil {
			t.Fatal("right-axis press was not claimed by the axis")
		}
		view.OnPan(core.PanEvent{Phase: core.GestureBegan, Position: axisPoint})
		moved := core.Point{X: core.Points(axisX), Y: core.Points(axisY + 40)}
		view.OnPan(core.PanEvent{Phase: core.GestureChanged, Position: moved, Translation: core.Point{Y: core.Points(40)}})
		view.OnPan(core.PanEvent{Phase: core.GestureEnded, Position: moved, Translation: core.Point{Y: core.Points(40)}})
		if c.axisDrag != nil || c.PaneAutoScale(PricePane) {
			t.Fatal("right-axis drag did not lock the price scale")
		}
		if c.BoxZoomActive() {
			t.Fatal("right-axis drag activated box zoom")
		}
		view.OnPressDown(core.PressEvent{Position: axisPoint})
		view.OnPress(core.PressEvent{Position: axisPoint})
		view.OnPress(core.PressEvent{Position: axisPoint})
		if !c.PaneAutoScale(PricePane) {
			t.Fatal("double click on the right axis did not restore auto scale")
		}

		// 2. Pane divider drag belongs to the divider.
		vis := c.displayFrame().geometry.VisiblePanes()
		if len(vis) != 3 {
			t.Fatalf("expected price, volume and sub panes, got %d", len(vis))
		}
		dividerY := (vis[1].Bottom + vis[2].Top) / 2
		divider := core.Point{X: core.Points(200), Y: core.Points(dividerY)}
		beforeUpper, _ := c.PaneWeight(VolumePane)
		beforeLower, _ := c.PaneWeight("sub")
		beforeRange := c.VisibleRange()
		view.OnPressDown(core.PressEvent{Position: divider})
		if c.dividerDrag == nil || c.measure.pendingStart != nil || c.drawing.drag != nil {
			t.Fatal("divider press was not claimed only by the divider")
		}
		view.OnPan(core.PanEvent{Phase: core.GestureBegan, Position: divider})
		lowered := core.Point{X: core.Points(200), Y: core.Points(dividerY + 15)}
		view.OnPan(core.PanEvent{Phase: core.GestureChanged, Position: lowered, Translation: core.Point{Y: core.Points(15)}})
		view.OnPan(core.PanEvent{Phase: core.GestureEnded, Position: lowered, Translation: core.Point{Y: core.Points(15)}})
		afterUpper, _ := c.PaneWeight(VolumePane)
		afterLower, _ := c.PaneWeight("sub")
		if c.dividerDrag != nil || afterUpper == beforeUpper || afterLower == beforeLower {
			t.Fatal("divider drag did not resize the adjacent panes")
		}
		if c.VisibleRange() != beforeRange {
			t.Fatal("divider drag moved the time viewport")
		}
		if c.drawing.tool != TrendLine {
			t.Fatal("divider drag disturbed the armed drawing tool")
		}
		// A divider press while measuring must not place a measure anchor.
		vis = c.displayFrame().geometry.VisiblePanes()
		divider = core.Point{X: core.Points(200), Y: core.Points((vis[1].Bottom + vis[2].Top) / 2)}
		c.CancelDrawing()
		c.BeginMeasure()
		view.OnPressDown(core.PressEvent{Position: divider})
		view.OnPress(core.PressEvent{Position: divider})
		if c.measure.start != nil {
			t.Fatal("divider press leaked into the armed measure tool")
		}
		c.CancelMeasure()

		// 3. Shift starts a temporary box zoom; mouse leave clears modifiers.
		view.OnKeyDown(core.KeyEvent{Key: "shift"})
		first := core.Point{X: core.Points(200), Y: core.Points(150)}
		view.OnPressDown(core.PressEvent{Position: first})
		if c.boxZoomDrag == nil || c.boxZoomArmed {
			t.Fatal("Shift press did not prepare a temporary box zoom")
		}
		view.OnPan(core.PanEvent{Phase: core.GestureBegan, Position: first})
		end := core.Point{X: core.Points(420), Y: core.Points(150)}
		view.OnPan(core.PanEvent{Phase: core.GestureChanged, Position: end, Translation: core.Point{X: core.Points(220)}})
		if !c.BoxZoomActive() {
			t.Fatal("temporary box zoom was not active during the drag")
		}
		view.OnPan(core.PanEvent{Phase: core.GestureEnded, Position: end, Translation: core.Point{X: core.Points(220)}})
		if c.BoxZoomActive() || c.FollowingLatest() {
			t.Fatal("temporary box zoom did not focus its selected range")
		}
		view.OnKeyDown(core.KeyEvent{Key: "control"})
		view.OnMouseLeave(core.MouseEvent{})
		if c.shiftHeld || c.ctrlHeld || c.magnetSnap != nil {
			t.Fatal("mouse leave did not clear modifiers and magnet state")
		}
		view.OnKeyUp(core.KeyEvent{Key: "shift"})
		view.OnKeyUp(core.KeyEvent{Key: "control"})

		// 4. Escape order: box zoom, finalized ruler, drawing tool, then selection.
		c.BeginBoxZoom()
		if !view.OnKeyDown(core.KeyEvent{Key: "Escape"}) || c.BoxZoomActive() || c.activeTool() != toolIdle {
			t.Fatal("Escape did not cancel box zoom")
		}
		c.BeginMeasure()
		vr := c.VisibleRange()
		if vr.To-vr.From < 4 {
			t.Fatalf("focused range too narrow for the escape sequence: %v", vr)
		}
		i1, i2 := vr.From+1, vr.From+2
		f := c.coordinateFrameFor(c.bounds)
		p1, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[i1].Timestamp, Value: bars[i1].Low})
		p2, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[i2].Timestamp, Value: bars[i2].High})
		pressAt(&view, p1)
		pressAt(&view, p2)
		if _, ok := c.MeasureResult(); !ok {
			t.Fatal("measure did not finalize before the Escape sequence")
		}
		if err := c.AddDrawing(Drawing{ID: "pick", Kind: HorizontalLine, Start: DataPoint{Pane: PricePane, Timestamp: bars[i1].Timestamp, Value: bars[i1].Close}}); err != nil {
			t.Fatal(err)
		}
		f = c.coordinateFrameFor(c.bounds)
		pick, ok := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[i2].Timestamp, Value: bars[i1].Close})
		if !ok {
			t.Fatal("drawing pick point is not convertible")
		}
		pressAt(&view, pick)
		if c.SelectedDrawing() != "pick" {
			t.Fatalf("pick press did not select the drawing: %q", c.SelectedDrawing())
		}
		if !view.OnKeyDown(core.KeyEvent{Key: "Escape"}) {
			t.Fatal("first Escape reported no change")
		}
		if _, ok := c.MeasureResult(); ok {
			t.Fatal("first Escape did not clear the finalized ruler before the selection")
		}
		if c.SelectedDrawing() != "pick" {
			t.Fatal("first Escape cleared the selection while the ruler was still present")
		}
		if !view.OnKeyDown(core.KeyEvent{Key: "Escape"}) || c.SelectedDrawing() != "" {
			t.Fatal("second Escape did not clear the selection")
		}
		if err := c.BeginDrawing(TrendLine); err != nil {
			t.Fatal(err)
		}
		if !view.OnKeyDown(core.KeyEvent{Key: "Escape"}) || c.activeTool() != toolIdle {
			t.Fatal("Escape did not cancel the armed drawing tool")
		}
	})
	app.Settle()
}

func TestGestureBeganDispatchesEachOwnerOnce(t *testing.T) {
	bars := historyBars(400)

	t.Run("axis", func(t *testing.T) {
		app, c, view := inputChart(t, bars, nil)
		app.Post(func() {
			g := c.displayFrame().geometry
			at := core.Point{X: core.Points(g.Width + 12), Y: core.Points((g.PriceTop + g.PriceBottom) / 2)}
			view.OnPressDown(core.PressEvent{Position: at})
			if c.axisDrag == nil {
				t.Fatal("right-axis press did not prepare a drag")
			}
			before := c.plotRevision.Get()
			view.OnPan(core.PanEvent{Phase: core.GestureBegan, Position: at})
			if !c.axisDrag.active {
				t.Fatal("right-axis GestureBegan did not activate the drag")
			}
			if got := c.plotRevision.Get() - before; got != 1 {
				t.Fatalf("right-axis GestureBegan mutated plot revision %d times, want 1", got)
			}
		})
		app.Settle()
	})

	t.Run("divider", func(t *testing.T) {
		app, c, view := inputChart(t, bars, func(c *Chart) {
			if err := c.AddPane(PaneOptions{ID: "sub", Label: "Sub"}); err != nil {
				t.Error(err)
			}
		})
		app.Post(func() {
			vis := c.displayFrame().geometry.VisiblePanes()
			if len(vis) != 3 {
				t.Fatalf("expected price, volume and sub panes, got %d", len(vis))
			}
			at := core.Point{X: core.Points(200), Y: core.Points((vis[1].Bottom + vis[2].Top) / 2)}
			view.OnPressDown(core.PressEvent{Position: at})
			if c.dividerDrag == nil {
				t.Fatal("divider press did not prepare a drag")
			}
			before := c.plotRevision.Get()
			view.OnPan(core.PanEvent{Phase: core.GestureBegan, Position: at})
			if !c.dividerDrag.active {
				t.Fatal("divider GestureBegan did not activate the drag")
			}
			if got := c.plotRevision.Get() - before; got != 1 {
				t.Fatalf("divider GestureBegan mutated plot revision %d times, want 1", got)
			}
		})
		app.Settle()
	})

	t.Run("box-zoom", func(t *testing.T) {
		app, c, view := inputChart(t, bars, nil)
		app.Post(func() {
			c.BeginBoxZoom()
			g := c.displayFrame().geometry
			at := core.Point{X: core.Points(g.Width * 0.3), Y: core.Points((g.PriceTop + g.PriceBottom) / 2)}
			view.OnPressDown(core.PressEvent{Position: at})
			if c.boxZoomDrag == nil {
				t.Fatal("box zoom press did not prepare a drag")
			}
			view.OnPan(core.PanEvent{Phase: core.GestureBegan, Position: at})
			if !c.boxZoomDrag.active || !c.BoxZoomActive() {
				t.Fatal("box zoom GestureBegan did not activate the drag")
			}
			if frame := c.boxZoomOverlay.Get(); !frame.shown || frame.left != c.boxZoomDrag.startX {
				t.Fatalf("box zoom GestureBegan overlay = %+v, startX=%g", frame, c.boxZoomDrag.startX)
			}
			moved := core.Point{X: core.Points(g.Width * 0.6), Y: at.Y}
			view.OnPan(core.PanEvent{Phase: core.GestureChanged, Position: moved, Translation: core.Point{X: moved.X - at.X}})
			if frame := c.boxZoomOverlay.Get(); !frame.shown || frame.w <= 1 {
				t.Fatalf("box zoom did not track the drag: %+v", frame)
			}
			view.OnPan(core.PanEvent{Phase: core.GestureEnded, Position: moved, Translation: core.Point{X: moved.X - at.X}})
			if c.BoxZoomActive() || c.boxZoomDrag != nil {
				t.Fatal("box zoom did not finish after one drag")
			}
		})
		app.Settle()
	})

	t.Run("measure", func(t *testing.T) {
		app, c, view := inputChart(t, bars, nil)
		app.Post(func() {
			c.BeginMeasure()
			vr := c.VisibleRange()
			idx := (vr.From + vr.To) / 2
			f := c.coordinateFrameFor(c.bounds)
			start, ok := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[idx].Timestamp, Value: bars[idx].Low})
			if !ok {
				t.Fatal("measure start point is not convertible")
			}
			at := core.Point{X: core.Points(start.X), Y: core.Points(start.Y)}
			view.OnPressDown(core.PressEvent{Position: at})
			if c.measure.pendingStart == nil {
				t.Fatal("measure press did not prepare anchor")
			}
			before := c.drawing.revision.Get()
			view.OnPan(core.PanEvent{Phase: core.GestureBegan, Position: at})
			if !c.measure.dragging || c.measure.start == nil || c.measure.pendingStart != nil {
				t.Fatal("measure GestureBegan did not start the drag once")
			}
			if got := c.drawing.revision.Get() - before; got != 1 {
				t.Fatalf("measure GestureBegan updated revision %d times, want 1", got)
			}
			next := bars[min(len(bars)-1, idx+10)]
			end, ok := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: next.Timestamp, Value: next.High})
			if !ok {
				t.Fatal("measure end point is not convertible")
			}
			moved := core.Point{X: core.Points(end.X), Y: core.Points(end.Y)}
			view.OnPan(core.PanEvent{Phase: core.GestureChanged, Position: moved, Translation: core.Point{X: moved.X - at.X}})
			if c.measure.end == nil {
				t.Fatal("measure drag did not track the second anchor")
			}
			view.OnPan(core.PanEvent{Phase: core.GestureEnded, Position: moved, Translation: core.Point{X: moved.X - at.X}})
			if _, ok := c.MeasureResult(); !ok || c.measure.dragging || c.measure.armed || c.MeasureActive() {
				t.Fatal("measure drag did not finish cleanly")
			}
		})
		app.Settle()
	})

	t.Run("drawing", func(t *testing.T) {
		app, c, view := inputChart(t, bars, nil)
		app.Post(func() {
			vr := c.VisibleRange()
			idx := (vr.From + vr.To) / 2
			anchor := DataPoint{Pane: PricePane, Timestamp: bars[idx].Timestamp, Value: bars[idx].Close}
			if err := c.AddDrawing(Drawing{ID: "drag-me", Kind: HorizontalLine, Start: anchor}); err != nil {
				t.Fatal(err)
			}
			f := c.coordinateFrameFor(c.bounds)
			p, ok := c.screenAt(f, anchor)
			if !ok {
				t.Fatal("drawing point is not convertible")
			}
			at := core.Point{X: core.Points(p.X), Y: core.Points(p.Y)}
			view.OnPressDown(core.PressEvent{Position: at})
			if c.drawing.drag == nil {
				t.Fatal("drawing press did not prepare a drag")
			}
			before := c.drawing.revision.Get()
			view.OnPan(core.PanEvent{Phase: core.GestureBegan, Position: at})
			if c.drawing.drag == nil || !c.drawing.drag.active || c.SelectedDrawing() != "drag-me" {
				t.Fatal("drawing GestureBegan did not activate the drag")
			}
			if got := c.drawing.revision.Get() - before; got != 2 {
				t.Fatalf("drawing GestureBegan updated revision %d times, want 2", got)
			}
		})
		app.Settle()
	})
}

func TestInputPaginationDedupAndStalePage(t *testing.T) {
	bars := historyBars(100)
	var requests []HistoryRequest
	var c *Chart
	var view core.View
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 400, TestID: "chart"})
		if err := c.SetData(bars); err != nil {
			t.Error(err)
		}
		c.SetHistoryHandler(20, func(req HistoryRequest) {
			requests = append(requests, req)
		})
		view = c.View().(core.View)
		return view
	}, nsgotest.Size(960, 400))
	app.Settle()
	if r := c.VisibleRange(); r.From > 20 {
		t.Fatalf("fixture must start near the left edge: %v", r)
	}

	// One drag across the left edge issues at most one request.
	app.Post(func() {
		view.OnPressDown(core.PressEvent{Position: core.Point{X: 500, Y: 150}})
		dragPan(&view, core.Point{X: 500, Y: 150}, 20, 60, 100)
	})
	app.Settle()
	if len(requests) != 1 {
		t.Fatalf("single drag issued %d requests, want 1", len(requests))
	}
	// A second drag while the page is still in flight stays single-flight.
	app.Post(func() {
		view.OnPressDown(core.PressEvent{Position: core.Point{X: 500, Y: 150}})
		dragPan(&view, core.Point{X: 500, Y: 150}, 20, 60, 100)
		if c.RequestHistory() {
			t.Error("RequestHistory succeeded while a page was in flight")
		}
	})
	app.Settle()
	if len(requests) != 1 {
		t.Fatalf("second drag issued %d total requests, want 1", len(requests))
	}
	// A late page from the previous period is rejected after switching periods.
	stale := requests[0]
	app.Post(func() {
		if _, err := c.SetSeries(Series{Symbol: "OTHER", Interval: "1H"}, bars); err != nil {
			t.Error(err)
		}
		if err := c.ApplyHistoryPage(stale.RequestID, historyBars(10), false); !errors.Is(err, ErrHistoryRequest) {
			t.Errorf("stale page error = %v, want ErrHistoryRequest", err)
		}
	})
	app.Settle()

	// Continuous trackpad scrolling is grouped in 200 ms windows.
	requests = nil
	var scrollChart *Chart
	var scrollView core.View
	scrollApp := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scrollChart = New(cx, Options{Height: 400, TestID: "scroll"})
		if err := scrollChart.SetData(historyBars(100)); err != nil {
			t.Error(err)
		}
		scrollChart.SetHistoryHandler(20, func(req HistoryRequest) {
			requests = append(requests, req)
		})
		scrollView = scrollChart.View().(core.View)
		return scrollView
	}, nsgotest.Size(960, 400))
	scrollApp.Settle()
	wheel := core.WheelEvent{Position: core.Point{X: 400, Y: 150}, Delta: core.Point{X: core.Points(-30)}, Touchpad: true}
	scrollApp.Post(func() {
		scrollView.OnWheel(wheel)
	})
	scrollApp.Settle()
	if len(requests) != 1 {
		t.Fatalf("trackpad scroll issued %d requests, want 1", len(requests))
	}
	scrollApp.Post(func() {
		if !scrollChart.FailHistory(requests[0].RequestID) {
			t.Error("FailHistory rejected the active request")
		}
		scrollView.OnWheel(wheel)
	})
	scrollApp.Settle()
	if len(requests) != 1 {
		t.Fatalf("continuous trackpad scroll issued %d requests inside one 200 ms group", len(requests))
	}
	time.Sleep(210 * time.Millisecond)
	scrollApp.Post(func() {
		scrollView.OnWheel(wheel)
	})
	scrollApp.Settle()
	if len(requests) != 2 {
		t.Fatalf("new 200 ms scroll group issued %d total requests, want 2", len(requests))
	}
}

func TestInputSyncHoverPanAndUnload(t *testing.T) {
	bars := historyBars(400)
	group := NewSyncGroup(SyncOptions{Crosshair: true, TimeRange: true})
	var main, child *Chart
	show := true
	var showSig *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		main = New(cx, Options{Height: 260, TestID: "main"})
		if err := main.SetData(bars); err != nil {
			t.Error(err)
		}
		if err := group.Add(main); err != nil {
			t.Error(err)
		}
		showSig = core.NewSignal(cx, show)
		return core.View{
			Style: core.Style{Width: core.Pt(1000), Height: core.Pt(520)},
			Children: []core.Node{
				main.View(),
				core.Dynamic(func(sc *core.Scope) core.Node {
					if !showSig.Get() {
						return nil
					}
					return core.Untracked(sc, func() core.Node {
						child = New(sc, Options{Height: 260, TestID: "child"})
						if err := child.SetData(bars); err != nil {
							t.Error(err)
						}
						if err := group.Add(child); err != nil {
							t.Error(err)
						}
						return child.View()
					})
				}),
			},
		}
	}, nsgotest.Size(1000, 520))
	app.Settle()
	plotBefore := app.Find("id:main-plot").Drawing

	app.HoverAt("id:child", core.Point{X: 300, Y: 120})
	app.Settle()
	if _, ok := child.Crosshair(); !ok {
		t.Fatal("source hover did not move the local crosshair")
	}
	if ts, ok := main.SyncedTimestamp(); !ok || ts == 0 {
		t.Fatal("peer did not receive the remote cursor")
	}
	if _, ok := main.Crosshair(); ok {
		t.Fatal("remote cursor polluted the peer's local crosshair readout")
	}
	if got := app.Find("id:main-plot").Drawing; got != plotBefore {
		t.Fatal("remote cursor re-recorded the peer's base plot")
	}

	app.Drag("id:child", core.Point{X: 400, Y: 120}, core.Point{X: 440, Y: 120})
	app.Settle()
	if main.VisibleRange() != child.VisibleRange() {
		t.Fatalf("pan release did not sync the final range: %v vs %v", main.VisibleRange(), child.VisibleRange())
	}
	plotBeforeUnmount := app.Find("id:main-plot").Drawing

	app.Post(func() { showSig.Set(false) })
	app.Settle()
	if len(group.Charts()) != 1 || group.Charts()[0] != main {
		t.Fatalf("unmounted source stayed in the group: %d charts", len(group.Charts()))
	}
	if _, ok := main.SyncedTimestamp(); ok {
		t.Fatal("unmount did not clear the peer remote cursor")
	}
	if got := app.Find("id:main-plot").Drawing; got != plotBeforeUnmount {
		t.Fatal("unmount disturbed the peer's base plot")
	}
}

func TestGestureOwnershipSurvivesMidDragToolSwitch(t *testing.T) {
	bars := historyBars(400)
	for _, mode := range []string{"measure", "box zoom", "escape"} {
		t.Run(mode, func(t *testing.T) {
			app, c, view := inputChart(t, bars, nil)
			var p PlotPoint
			var rangeBefore Range
			var origValue float64
			var undoBefore int
			app.Post(func() {
				if err := c.AddDrawing(Drawing{ID: "drag-line", Kind: HorizontalLine, Start: DataPoint{Pane: PricePane, Timestamp: bars[350].Timestamp, Value: 350}}); err != nil {
					t.Error(err)
					return
				}
				f := c.coordinateFrameFor(c.bounds)
				p, _ = c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[350].Timestamp, Value: 350})
				rangeBefore = c.VisibleRange()
				origValue = c.drawing.items[0].Start.Value
				undoBefore = len(c.drawing.undoStack)
			})
			app.Settle()
			var afterRange Range
			var itemValue float64
			var undoAfter int
			var toolState bool
			app.Post(func() {
				at := core.Point{X: core.Points(p.X), Y: core.Points(p.Y)}
				moved := core.Point{X: core.Points(p.X + 90), Y: core.Points(p.Y + 30)}
				view.OnPressDown(core.PressEvent{Position: at})
				view.OnPan(core.PanEvent{Phase: core.GestureBegan, Position: at})
				view.OnPan(core.PanEvent{Phase: core.GestureChanged, Position: moved, Translation: core.Point{X: 90, Y: 30}})
				switch mode {
				case "measure":
					c.BeginMeasure()
				case "box zoom":
					c.BeginBoxZoom()
				case "escape":
					view.OnKeyDown(core.KeyEvent{Key: "Escape"})
				}
				view.OnPan(core.PanEvent{Phase: core.GestureEnded, Position: moved, Translation: core.Point{X: 90, Y: 30}})
				afterRange = c.VisibleRange()
				itemValue = c.drawing.items[0].Start.Value
				undoAfter = len(c.drawing.undoStack)
				switch mode {
				case "measure":
					toolState = c.MeasureActive()
				case "box zoom":
					toolState = c.BoxZoomActive()
				default:
					toolState = c.activeTool() == toolIdle
				}
			})
			app.Settle()
			if afterRange != rangeBefore {
				t.Fatalf("%s: mid-drag switch panned viewport %v -> %v", mode, rangeBefore, afterRange)
			}
			if itemValue != origValue {
				t.Fatalf("%s: drawing not rolled back: %v -> %v", mode, origValue, itemValue)
			}
			if undoAfter != undoBefore {
				t.Fatalf("%s: interrupted drag pushed history: %d -> %d", mode, undoBefore, undoAfter)
			}
			if !toolState {
				t.Fatalf("%s: switched tool state lost", mode)
			}
		})
	}

	app, c, view := inputChart(t, bars, nil)
	var before, after Range
	var empty core.Point
	app.Post(func() {
		f := c.coordinateFrameFor(c.bounds)
		empty = core.Point{X: core.Points(f.geometry.Width / 2), Y: core.Points(f.geometry.PriceTop + 20)}
		before = c.VisibleRange()
	})
	app.Settle()
	app.Post(func() {
		view.OnPressDown(core.PressEvent{Position: empty})
		view.OnPan(core.PanEvent{Phase: core.GestureBegan, Position: empty})
		view.OnPan(core.PanEvent{Phase: core.GestureChanged, Position: empty, Translation: core.Point{X: 60}})
		view.OnPan(core.PanEvent{Phase: core.GestureEnded, Position: empty, Translation: core.Point{X: 120}})
		after = c.VisibleRange()
	})
	app.Settle()
	if after.To >= before.To {
		t.Fatalf("plain pan ownership lost: %v -> %v", before, after)
	}
}

func TestInterruptedDrawingDragDoesNotRequestHistoryOrSyncRange(t *testing.T) {
	bars := historyBars(100)
	var requests []HistoryRequest
	var a, b *Chart
	var viewA core.View
	group := NewSyncGroup(SyncOptions{Crosshair: true, TimeRange: true})
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = New(cx, Options{Height: 300, TestID: "ga"})
		b = New(cx, Options{Height: 300, TestID: "gb"})
		if err := a.SetData(bars); err != nil {
			t.Error(err)
		}
		if err := b.SetData(bars); err != nil {
			t.Error(err)
		}
		a.SetHistoryHandler(20, func(req HistoryRequest) {
			requests = append(requests, req)
		})
		if err := group.Add(a); err != nil {
			t.Error(err)
		}
		if err := group.Add(b); err != nil {
			t.Error(err)
		}
		viewA = a.View().(core.View)
		return core.View{
			Style:    core.Style{Width: core.Pt(1000), Height: core.Pt(620)},
			Children: []core.Node{viewA, b.View()},
		}
	}, nsgotest.Size(1000, 620))
	app.Settle()
	app.Post(func() {
		if err := a.AddDrawing(Drawing{ID: "line", Kind: HorizontalLine, Start: DataPoint{Pane: PricePane, Timestamp: bars[50].Timestamp, Value: 50}}); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	var p PlotPoint
	var aBefore, bBefore Range
	app.Post(func() {
		f := a.coordinateFrameFor(a.bounds)
		p, _ = a.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[60].Timestamp, Value: 50})
		aBefore = a.VisibleRange()
		bBefore = b.VisibleRange()
	})
	app.Settle()
	app.Post(func() {
		at := core.Point{X: core.Points(p.X), Y: core.Points(p.Y)}
		moved := core.Point{X: core.Points(p.X + 100), Y: core.Points(p.Y + 20)}
		viewA.OnPressDown(core.PressEvent{Position: at})
		viewA.OnPan(core.PanEvent{Phase: core.GestureBegan, Position: at})
		viewA.OnPan(core.PanEvent{Phase: core.GestureChanged, Position: moved, Translation: core.Point{X: 100, Y: 20}})
		a.BeginMeasure()
		viewA.OnPan(core.PanEvent{Phase: core.GestureEnded, Position: moved, Translation: core.Point{X: 100, Y: 20}})
	})
	app.Settle()
	var aAfter, bAfter Range
	app.Post(func() {
		aAfter = a.VisibleRange()
		bAfter = b.VisibleRange()
		a.CancelMeasure()
	})
	app.Settle()
	if aAfter != aBefore || bAfter != bBefore {
		t.Fatalf("interrupted drawing drag moved ranges: %v/%v -> %v/%v", aBefore, bBefore, aAfter, bAfter)
	}
	if len(requests) != 0 {
		t.Fatalf("interrupted drawing drag requested %d history pages", len(requests))
	}

	app.Post(func() {
		f := a.coordinateFrameFor(a.bounds)
		start := core.Point{X: core.Points(f.geometry.Width / 2), Y: core.Points(f.geometry.PriceTop + 10)}
		viewA.OnPressDown(core.PressEvent{Position: start})
		viewA.OnPan(core.PanEvent{Phase: core.GestureBegan, Position: start})
		viewA.OnPan(core.PanEvent{Phase: core.GestureChanged, Position: start, Translation: core.Point{X: 50}})
		viewA.OnPan(core.PanEvent{Phase: core.GestureChanged, Position: start, Translation: core.Point{X: 100}})
		viewA.OnPan(core.PanEvent{Phase: core.GestureEnded, Position: start, Translation: core.Point{X: 150}})
	})
	app.Settle()
	var aPan, bPan Range
	app.Post(func() {
		aPan = a.VisibleRange()
		bPan = b.VisibleRange()
	})
	app.Settle()
	if len(requests) != 1 {
		t.Fatalf("plain pan issued %d history requests, want 1", len(requests))
	}
	if aPan.To >= aBefore.To {
		t.Fatalf("plain pan did not move: %v -> %v", aBefore, aPan)
	}
	if bPan != aPan {
		t.Fatalf("pan release did not sync range: %v vs %v", aPan, bPan)
	}
}
