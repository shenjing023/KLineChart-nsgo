package klinechart

import (
	"fmt"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestV05UndoRedoMutationsDragCoalescingAndNoOpGuards(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars[40:])

	app.Post(func() {
		if c.CanUndoDrawing() || c.CanRedoDrawing() {
			t.Fatal("fresh chart should have empty undo/redo stacks")
		}

		// 1. Add a TextAnnotation.
		p1 := DataPoint{Pane: PricePane, Timestamp: bars[70].Timestamp, Value: bars[70].Close}
		if err := c.AddDrawing(Drawing{ID: "txt1", Kind: TextAnnotation, Start: p1, Text: "起点"}); err != nil {
			t.Fatal(err)
		}
		if !c.CanUndoDrawing() || c.CanRedoDrawing() {
			t.Fatal("expected CanUndo=true, CanRedo=false after AddDrawing")
		}

		// 2. Multi-frame drag coalesces into 1 single undo step.
		f := c.coordinateFrameFor(c.bounds)
		pt, _ := c.screenAt(f, p1)
		origTS := p1.Timestamp
		c.prepareDrawingDrag(pt)
		c.dragDrawing(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(pt.X), Y: core.Points(pt.Y)}})
		c.dragDrawing(core.PanEvent{Phase: core.GestureChanged, Position: core.Point{X: core.Points(pt.X + 20), Y: core.Points(pt.Y - 10)}})
		c.dragDrawing(core.PanEvent{Phase: core.GestureChanged, Position: core.Point{X: core.Points(pt.X + 40), Y: core.Points(pt.Y - 20)}})
		c.dragDrawing(core.PanEvent{Phase: core.GestureEnded, Position: core.Point{X: core.Points(pt.X + 40), Y: core.Points(pt.Y - 20)}})
		if len(c.drawing.undoStack) != 2 {
			t.Fatalf("expected 2 undo entries (add + coalesced drag), got %d", len(c.drawing.undoStack))
		}
		draggedTS := c.drawing.items[0].Start.Timestamp
		if draggedTS == origTS {
			t.Fatal("expected drag to move TextAnnotation timestamp")
		}

		// 3. Cancelled drag rolls back and pushes 0 steps.
		f = c.coordinateFrameFor(c.bounds)
		pt2, _ := c.screenAt(f, c.drawing.items[0].Start)
		c.prepareDrawingDrag(pt2)
		c.dragDrawing(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(pt2.X), Y: core.Points(pt2.Y)}})
		c.dragDrawing(core.PanEvent{Phase: core.GestureChanged, Position: core.Point{X: core.Points(pt2.X + 25), Y: core.Points(pt2.Y - 15)}})
		c.dragDrawing(core.PanEvent{Phase: core.GestureCancelled, Position: core.Point{X: core.Points(pt2.X + 25), Y: core.Points(pt2.Y - 15)}})
		if len(c.drawing.undoStack) != 2 {
			t.Fatalf("cancelled drag must not push undo entry, got %d", len(c.drawing.undoStack))
		}
		if c.drawing.items[0].Start.Timestamp != draggedTS {
			t.Fatal("cancelled drag did not roll back position")
		}

		// 4. Style, text, lock, hide + no-op guards.
		if err := c.UpdateDrawingStyle("txt1", &DrawingStyle{Color: core.RGB(0xF59E0B), LineWidth: 2}); err != nil {
			t.Fatal(err)
		}
		// Identical style is a no-op.
		if err := c.UpdateDrawingStyle("txt1", &DrawingStyle{Color: core.RGB(0xF59E0B), LineWidth: 2}); err != nil {
			t.Fatal(err)
		}
		if len(c.drawing.undoStack) != 3 {
			t.Fatalf("no-op style update should not push history, got %d", len(c.drawing.undoStack))
		}

		if err := c.UpdateDrawingText("txt1", "新标注"); err != nil {
			t.Fatal(err)
		}
		if err := c.UpdateDrawingText("txt1", "新标注"); err != nil {
			t.Fatal(err)
		}
		if len(c.drawing.undoStack) != 4 {
			t.Fatalf("no-op text update should not push history, got %d", len(c.drawing.undoStack))
		}

		if !c.SetDrawingLocked("txt1", true) || !c.SetDrawingLocked("txt1", true) {
			t.Fatal("SetDrawingLocked failed")
		}
		if len(c.drawing.undoStack) != 5 {
			t.Fatalf("no-op lock should not push history, got %d", len(c.drawing.undoStack))
		}

		// UndoDrawing must NOT be blocked by Locked (accidental lock can be undone immediately).
		if !c.UndoDrawing() {
			t.Fatal("UndoDrawing should succeed even when drawing is Locked")
		}
		if c.drawing.items[0].isLocked() {
			t.Fatal("UndoDrawing did not revert Locked state")
		}
		if !c.CanRedoDrawing() {
			t.Fatal("CanRedoDrawing should be true after UndoDrawing")
		}

		// Redo re-locks it, then unlock + remove + undo restores it.
		if !c.RedoDrawing() || !c.drawing.items[0].isLocked() {
			t.Fatal("RedoDrawing did not re-apply Locked state")
		}
		c.SetDrawingLocked("txt1", false)
		if !c.RemoveDrawing("txt1") {
			t.Fatal("RemoveDrawing should succeed after unlock")
		}
		if len(c.SnapshotDrawings().Drawings) != 0 {
			t.Fatal("expected 0 drawings after RemoveDrawing")
		}
		// Arm a tool draft before UndoDrawing; UndoDrawing should cancel the draft first.
		_ = c.BeginDrawing(TrendLine)
		if !c.UndoDrawing() {
			t.Fatal("UndoDrawing after RemoveDrawing failed")
		}
		if c.drawing.tool != "" {
			t.Fatal("UndoDrawing must cancel any armed tool draft")
		}
		if len(c.SnapshotDrawings().Drawings) != 1 {
			t.Fatal("UndoDrawing did not restore removed drawing")
		}

		// RestoreDrawings clear is undoable.
		if err := c.RestoreDrawings(DrawingDocument{Version: 1, Series: c.series}); err != nil {
			t.Fatal(err)
		}
		if len(c.SnapshotDrawings().Drawings) != 0 {
			t.Fatal("RestoreDrawings did not clear drawings")
		}
		if !c.UndoDrawing() || len(c.SnapshotDrawings().Drawings) != 1 {
			t.Fatal("UndoDrawing did not revert RestoreDrawings clear")
		}
	})
}

func TestV05UndoRedoCapPanePruneAndSeriesLifecycle(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars[40:])

	app.Post(func() {
		// 1. Bounded 100-step cap: 110 mutations keep only 100 steps.
		for i := 0; i < 110; i++ {
			id := fmt.Sprintf("h-%d", i)
			if err := c.AddDrawing(Drawing{
				ID:    id,
				Kind:  HorizontalLine,
				Start: DataPoint{Pane: PricePane, Value: 100 + float64(i)*0.1},
			}); err != nil {
				t.Fatal(err)
			}
		}
		if len(c.drawing.undoStack) != maxDrawingHistory {
			t.Fatalf("expected undoStack capped at %d, got %d", maxDrawingHistory, len(c.drawing.undoStack))
		}
		steps := 0
		for c.UndoDrawing() {
			steps++
		}
		if steps != maxDrawingHistory {
			t.Fatalf("expected exactly %d undo steps, got %d", maxDrawingHistory, steps)
		}
		if len(c.SnapshotDrawings().Drawings) != 10 {
			t.Fatalf("expected 10 oldest drawings remaining after 100 undos, got %d", len(c.SnapshotDrawings().Drawings))
		}

		// 2. RemovePane prunes history referencing the removed pane.
		if err := c.RestoreDrawings(DrawingDocument{Version: 1, Series: c.series}); err != nil {
			t.Fatal(err)
		}
		c.clearDrawingHistory()
		const customPane PaneID = "rsi-pane"
		if err := c.AddPane(PaneOptions{ID: customPane, Label: "RSI"}); err != nil {
			t.Fatal(err)
		}
		if err := c.AddDrawing(Drawing{
			ID:    "pane-line",
			Kind:  HorizontalLine,
			Start: DataPoint{Pane: customPane, Value: 50},
		}); err != nil {
			t.Fatal(err)
		}
		if !c.RemoveDrawing("pane-line") {
			t.Fatal("RemoveDrawing on custom pane failed")
		}
		if err := c.RemovePane(customPane); err != nil {
			t.Fatalf("RemovePane failed: %v", err)
		}
		// Undoing after RemovePane must NEVER resurrect "pane-line" on the deleted pane.
		for c.UndoDrawing() {
			for _, d := range c.drawing.items {
				if d.Start.Pane == customPane {
					t.Fatalf("UndoDrawing resurrected drawing on removed pane %q", customPane)
				}
			}
		}

		// 3. Same-series SetData / PrependHistory / UpdateBar preserve history; Series change clears it.
		if err := c.AddDrawing(Drawing{
			ID:    "keep-me",
			Kind:  HorizontalLine,
			Start: DataPoint{Pane: PricePane, Value: bars[80].Close},
		}); err != nil {
			t.Fatal(err)
		}
		if !c.CanUndoDrawing() {
			t.Fatal("expected CanUndoDrawing=true")
		}
		if err := c.PrependHistory(bars[20:40]); err != nil {
			t.Fatal(err)
		}
		if err := c.SetData(bars[20:]); err != nil {
			t.Fatal(err)
		}
		last := bars[len(bars)-1]
		last.Close += 0.5
		if err := c.UpdateBar(last); err != nil {
			t.Fatal(err)
		}
		if !c.CanUndoDrawing() {
			t.Fatal("same-series data updates must preserve drawing undo history")
		}
		if _, err := c.SetSeries(Series{Symbol: "OTHER", Interval: "1D"}, bars[20:]); err != nil {
			t.Fatal(err)
		}
		if c.CanUndoDrawing() || c.CanRedoDrawing() {
			t.Fatal("switching Series must clear drawing undo/redo history")
		}
	})
}

func TestV05UndoRedoKeyboardShortcuts(t *testing.T) {
	bars := historyBars(120)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 575})
		return core.View{Children: []core.Node{c.View()}}
	}, nsgotest.Size(1180, 620), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))

	app.Post(func() {
		if err := c.SetData(bars[40:]); err != nil {
			t.Fatal(err)
		}
		if err := c.AddDrawing(Drawing{
			ID:    "kb1",
			Kind:  HorizontalLine,
			Start: DataPoint{Pane: PricePane, Value: bars[80].Close},
		}); err != nil {
			t.Fatal(err)
		}
	})

	// Focus chart surface before sending keyboard chords.
	app.Focus("id:klinechart")

	// Ctrl+Z -> undo
	app.Key("ctrl+z")
	app.Post(func() {
		if len(c.SnapshotDrawings().Drawings) != 0 {
			t.Fatalf("Ctrl+Z did not undo drawing (len=%d)", len(c.SnapshotDrawings().Drawings))
		}
	})
	app.Settle()

	// Ctrl+Y -> redo
	app.Key("ctrl+y")
	app.Post(func() {
		if len(c.SnapshotDrawings().Drawings) != 1 {
			t.Fatalf("Ctrl+Y did not redo drawing (len=%d)", len(c.SnapshotDrawings().Drawings))
		}
	})
	app.Settle()

	// Mod+Z -> undo, Ctrl+Shift+Z -> redo
	app.Key("mod+z")
	app.Post(func() {
		if len(c.SnapshotDrawings().Drawings) != 0 {
			t.Fatalf("Mod+Z did not undo drawing (len=%d)", len(c.SnapshotDrawings().Drawings))
		}
	})
	app.Settle()

	app.Key("ctrl+shift+z")
	app.Post(func() {
		if len(c.SnapshotDrawings().Drawings) != 1 {
			t.Fatalf("Ctrl+Shift+Z did not redo drawing (len=%d)", len(c.SnapshotDrawings().Drawings))
		}
	})
	app.Settle()
}

func TestUndoRollsBackActiveDragBeforeSnapshot(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars)
	app.Post(func() {
		orig := bars[80].Close
		if err := c.AddDrawing(Drawing{ID: "drag-one", Kind: HorizontalLine, Start: DataPoint{Pane: PricePane, Timestamp: bars[80].Timestamp, Value: orig}}); err != nil {
			t.Error(err)
			return
		}
		f := c.coordinateFrameFor(c.bounds)
		pt, ok := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[80].Timestamp, Value: orig})
		if !ok {
			t.Fatal("drawing point is not convertible")
		}
		c.prepareDrawingDrag(pt)
		c.dragDrawing(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(pt.X), Y: core.Points(pt.Y)}})
		c.dragDrawing(core.PanEvent{Phase: core.GestureChanged, Position: core.Point{X: core.Points(pt.X), Y: core.Points(pt.Y - 25)}})
		moved := c.drawing.items[0].Start.Value
		if moved <= orig {
			t.Fatalf("active drag did not move the drawing: %v → %v", orig, moved)
		}
		if !c.UndoDrawing() {
			t.Fatal("UndoDrawing failed")
		}
		if len(c.drawing.items) != 0 {
			t.Fatalf("undo did not revert the add: %+v", c.drawing.items)
		}
		if !c.RedoDrawing() {
			t.Fatal("RedoDrawing failed")
		}
		if got := c.drawing.items[0].Start.Value; got != orig {
			t.Fatalf("redo restored the active drag geometry %v instead of the rolled back value %v", got, orig)
		}
	})
	app.Settle()
}

func TestDrawingDragIsNotRestoredAcrossDataReplacement(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars)
	app.Post(func() {
		orig := bars[80].Close
		if err := c.AddDrawing(Drawing{ID: "drag-two", Kind: HorizontalLine, Start: DataPoint{Pane: PricePane, Timestamp: bars[80].Timestamp, Value: orig}}); err != nil {
			t.Error(err)
			return
		}
		f := c.coordinateFrameFor(c.bounds)
		pt, ok := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[80].Timestamp, Value: orig})
		if !ok {
			t.Fatal("drawing point is not convertible")
		}
		c.prepareDrawingDrag(pt)
		c.dragDrawing(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(pt.X), Y: core.Points(pt.Y)}})
		c.dragDrawing(core.PanEvent{Phase: core.GestureChanged, Position: core.Point{X: core.Points(pt.X), Y: core.Points(pt.Y - 25)}})
		moved := c.drawing.items[0].Start.Value
		if moved <= orig {
			t.Fatalf("active drag did not move the drawing: %v → %v", orig, moved)
		}
		if err := c.SetData(historyBars(120)); err != nil {
			t.Error(err)
			return
		}
		if c.drawing.drag != nil {
			t.Error("data replacement left an active drag")
		}
		if len(c.drawing.items) != 1 || c.drawing.items[0].Start.Value != moved {
			t.Fatalf("data replacement rewrote the drawing: %+v (moved %v)", c.drawing.items, moved)
		}
		if c.CancelDrawing() {
			t.Error("draft state survived data replacement")
		}
		if !c.UndoDrawing() || len(c.drawing.items) != 0 {
			t.Fatalf("undo did not revert the add after replacement: %+v", c.drawing.items)
		}
		if !c.RedoDrawing() || len(c.drawing.items) != 1 || c.drawing.items[0].Start.Value != moved {
			t.Fatalf("redo did not restore the pre-replacement drawing state: %+v", c.drawing.items)
		}
	})
	app.Settle()
}
