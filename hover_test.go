package klinechart

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestHoverHighlightsAndKeepsLayersStable(t *testing.T) {
	bars := historyBars(120)
	app, c, view := inputChart(t, bars, nil)
	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "sub", Label: "Sub"}); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	var line, miss PlotPoint
	var dividerY float64
	app.Post(func() {
		f := c.coordinateFrameFor(c.bounds)
		line, _ = c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[90].Timestamp, Value: bars[85].Close})
		vis := f.geometry.VisiblePanes()
		dividerY = (vis[1].Bottom + vis[2].Top) / 2
		miss = PlotPoint{X: line.X, Y: f.geometry.PriceTop + 6}
		if err := c.AddDrawing(Drawing{ID: "hline", Kind: HorizontalLine, Start: DataPoint{Pane: PricePane, Timestamp: bars[90].Timestamp, Value: bars[85].Close}}); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	plotBefore := app.Find("id:chart-plot").Drawing
	drawingsBefore := app.Find("id:chart-drawings").Drawing
	undoBefore := len(c.drawing.undoStack)
	boxesBefore := len(c.drawing.textBoxes)

	app.HoverAt("id:chart", core.Point{X: core.Points(line.X), Y: core.Points(line.Y)})
	hover := app.Find("id:chart-hover")
	if hover == nil || hover.Drawing == nil {
		t.Fatal("hover highlight did not mount for a hovered drawing")
	}
	hoverRec := hover.Drawing
	app.HoverAt("id:chart", core.Point{X: core.Points(line.X + 14), Y: core.Points(line.Y)})
	hover2 := app.Find("id:chart-hover")
	if hover2 == nil || hover2.Drawing != hoverRec {
		t.Fatal("moving inside one hover target re-recorded the hover canvas")
	}
	if app.Find("id:chart-plot").Drawing != plotBefore || app.Find("id:chart-drawings").Drawing != drawingsBefore {
		t.Fatal("hover re-recorded the base plot or drawings layer")
	}
	app.Post(func() {
		if c.SelectedDrawing() != "" || len(c.drawing.undoStack) != undoBefore || c.magnetSnap != nil || len(c.drawing.textBoxes) != boxesBefore {
			t.Error("hover mutated selection, undo history, magnet state or the text hit cache")
		}
	})
	app.Settle()

	app.HoverAt("id:chart", core.Point{X: core.Points(line.X), Y: core.Points(dividerY)})
	hoverDivider := app.Find("id:chart-hover")
	if hoverDivider == nil || hoverDivider.Drawing == nil || hoverDivider.Drawing == hoverRec {
		t.Fatal("hovering a pane divider did not update the hover canvas")
	}
	if app.Find("id:chart-plot").Drawing != plotBefore || app.Find("id:chart-drawings").Drawing != drawingsBefore {
		t.Fatal("divider hover re-recorded the base plot or drawings layer")
	}

	app.HoverAt("id:chart", core.Point{X: core.Points(miss.X), Y: core.Points(miss.Y)})
	if len(app.Query("id:chart-hover")) != 0 {
		t.Fatal("hover highlight stayed mounted over empty space")
	}

	app.Post(func() { _ = c.SetMagnetMode(MagnetStrong) })
	app.Settle()
	app.HoverAt("id:chart", core.Point{X: core.Points(miss.X), Y: core.Points(miss.Y)})
	app.Post(func() {
		if c.magnetSnap != nil {
			t.Error("idle hover probed the OHLC magnet")
		}
	})
	app.Settle()

	app.HoverAt("id:chart", core.Point{X: core.Points(line.X), Y: core.Points(line.Y)})
	if len(app.Query("id:chart-hover")) == 0 {
		t.Fatal("hover highlight did not return to the drawing")
	}
	app.Post(func() { view.OnMouseLeave(core.MouseEvent{}) })
	app.Settle()
	if len(app.Query("id:chart-hover")) != 0 {
		t.Fatal("mouse leave kept the hover highlight mounted")
	}

	app.HoverAt("id:chart", core.Point{X: core.Points(line.X), Y: core.Points(line.Y)})
	app.Post(func() {
		if err := c.BeginDrawing(TrendLine); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if len(app.Query("id:chart-hover")) != 0 {
		t.Fatal("arming a tool kept the hover highlight mounted")
	}
	app.Post(func() { c.CancelDrawing() })
	app.Settle()
	if len(app.Query("id:chart-hover")) == 0 {
		t.Fatal("hover highlight did not recompute after cancelling the tool")
	}
}

func TestHoverLockedBlocksFallthroughAndHiddenIsSkipped(t *testing.T) {
	bars := historyBars(120)
	app, c, _ := inputChart(t, bars, nil)
	var p PlotPoint
	app.Post(func() {
		f := c.coordinateFrameFor(c.bounds)
		p, _ = c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[60].Timestamp, Value: bars[50].Close})
		start := DataPoint{Pane: PricePane, Timestamp: bars[60].Timestamp, Value: bars[50].Close}
		if err := c.AddDrawing(Drawing{ID: "under", Kind: HorizontalLine, Start: start}); err != nil {
			t.Error(err)
		}
		if err := c.AddDrawing(Drawing{ID: "over", Kind: HorizontalLine, Start: start}); err != nil {
			t.Error(err)
		}
		if !c.SetDrawingLocked("over", true) {
			t.Error("locking the top drawing failed")
		}
	})
	app.Settle()
	app.HoverAt("id:chart", core.Point{X: core.Points(p.X), Y: core.Points(p.Y)})
	if len(app.Query("id:chart-hover")) != 0 {
		t.Fatal("a locked drawing was highlighted or fell through to the lower drawing")
	}
	app.Post(func() {
		if !c.SetDrawingHidden("over", true) {
			t.Error("hiding the locked drawing failed")
		}
	})
	app.Settle()
	app.HoverAt("id:chart", core.Point{X: core.Points(p.X + 5), Y: core.Points(p.Y)})
	if len(app.Query("id:chart-hover")) == 0 {
		t.Fatal("a hidden drawing blocked the visible lower drawing")
	}
}

func TestRemoteCursorDoesNotTriggerLocalHover(t *testing.T) {
	bars := historyBars(200)
	group := NewSyncGroup(SyncOptions{Crosshair: true})
	var a, b *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = New(cx, Options{Height: 260, TestID: "ha"})
		b = New(cx, Options{Height: 260, TestID: "hb"})
		if err := a.SetData(bars); err != nil {
			t.Error(err)
		}
		if err := b.SetData(bars); err != nil {
			t.Error(err)
		}
		if err := group.Add(a); err != nil {
			t.Error(err)
		}
		if err := group.Add(b); err != nil {
			t.Error(err)
		}
		return core.View{
			Style:    core.Style{Width: core.Pt(1000), Height: core.Pt(520)},
			Children: []core.Node{a.View(), b.View()},
		}
	}, nsgotest.Size(1000, 520))
	app.Settle()
	plotBefore := app.Find("id:hb-plot").Drawing
	app.HoverAt("id:ha", core.Point{X: 300, Y: 120})
	if len(app.Query("id:hb-hover")) != 0 {
		t.Fatal("remote cursor mounted a local hover highlight on the peer")
	}
	app.Post(func() {
		if _, ok := b.Crosshair(); ok {
			t.Error("remote cursor set the peer's local crosshair")
		}
	})
	app.Settle()
	if app.Find("id:hb-plot").Drawing != plotBefore {
		t.Fatal("remote cursor re-recorded the peer's base plot")
	}
}
