package klinechart

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"golang.org/x/image/font/gofont/gomono"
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

func TestHoverTextAnnotationKeepsTextReadable(t *testing.T) {
	bars := historyBars(120)
	transparent := Theme{
		Background: core.RGBA(0x000000, 0),
		Grid:       core.RGBA(0x000000, 0),
		Text:       core.RGBA(0xffffff, 1),
		Muted:      core.RGBA(0x808080, 1),
		Rising:     core.RGBA(0xf47578, 1),
		Falling:    core.RGBA(0x38bc95, 1),
		Unchanged:  core.RGBA(0x9aaac0, 1),
		Cursor:     core.RGBA(0x000000, 0),
		Tooltip:    core.RGBA(0x000000, 0),
		Average:    [3]core.Color{core.RGBA(0xf4bb67, 1), core.RGBA(0x73b7fa, 1), core.RGBA(0xc9a4f7, 1)},
	}
	for _, tc := range []struct {
		name  string
		theme Theme
	}{
		{"dark", DarkTheme()},
		{"light", LightTheme()},
		{"transparent", transparent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			theme := tc.theme
			var c *Chart
			var view core.View
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				c = New(cx, Options{Height: 420, TestID: "chart", Theme: &theme})
				if err := c.SetData(bars); err != nil {
					t.Error(err)
				}
				view = c.View().(core.View)
				return view
			}, nsgotest.Size(900, 420))
			app.Settle()
			var anchor PlotPoint
			app.Post(func() {
				if err := c.AddDrawing(Drawing{ID: "note", Kind: TextAnnotation, Start: DataPoint{Pane: PricePane, Timestamp: bars[80].Timestamp, Value: bars[80].Close}, Text: "ABCDEFG"}); err != nil {
					t.Error(err)
					return
				}
				anchor, _ = c.DataToScreen(DataPoint{Pane: PricePane, Timestamp: bars[80].Timestamp, Value: bars[80].Close})
			})
			app.Settle()
			plotBefore := app.Find("id:chart-plot").Drawing
			drawingsBefore := app.Find("id:chart-drawings").Drawing
			if !hasDrawText(drawingsBefore, func(s string) bool { return s == "ABCDEFG" }) {
				t.Fatal("drawings layer does not render the annotation text")
			}
			app.HoverAt("id:chart", core.Point{X: core.Points(anchor.X), Y: core.Points(anchor.Y)})
			hover := app.Find("id:chart-hover")
			if hover == nil || hover.Drawing == nil {
				t.Fatal("hover outline did not mount for the text annotation")
			}
			img := rasterizeDrawing(hover.Drawing, int(c.bounds.Width), int(c.bounds.Height), 1, newExportFontEngine(nil))
			if px := img.RGBAAt(int(anchor.X), int(anchor.Y)); px.A != 0 {
				t.Fatalf("hover covered the annotation text center with pixel %+v", px)
			}
			textOps := 0
			for _, op := range hover.Drawing.Ops {
				if op.Text != "" {
					textOps++
				}
			}
			if textOps != 0 {
				t.Fatalf("hover layer drew %d text commands", textOps)
			}
			var box textBoxRect
			app.Post(func() { box = c.drawing.textBoxes["note"] })
			app.Settle()
			if box.w <= 0 || box.h <= 0 {
				t.Fatal("missing cached annotation box")
			}
			if px := img.RGBAAt(int(anchor.X-box.w/2)+2, int(anchor.Y-box.h/2)+2); px.A == 0 {
				t.Fatal("hover outline corner handle was not rasterized")
			}
			if app.Find("id:chart-plot").Drawing != plotBefore || app.Find("id:chart-drawings").Drawing != drawingsBefore {
				t.Fatal("hover re-recorded the base plot or drawings layer")
			}
			// A custom-font export keeps the annotation text and leaves hit bounds alone.
			var exportedText bool
			app.Post(func() {
				d := core.NewDrawing(newExportFontEngine(gomono.TTF))
				c.recordExport(d, 600, 300, ExportOptions{Width: 600, Height: 300, FontData: gomono.TTF})
				for _, op := range d.Ops {
					if op.Text == "ABCDEFG" {
						exportedText = true
					}
				}
				if after := c.drawing.textBoxes["note"]; after != box {
					t.Errorf("custom-font export changed live text bounds: %+v -> %+v", box, after)
				}
			})
			app.Settle()
			if !exportedText {
				t.Fatal("custom-font export lost the annotation text")
			}
			// Press clears hover until the click completes, then hover returns.
			app.Post(func() {
				view.OnPressDown(core.PressEvent{Position: core.Point{X: core.Points(anchor.X), Y: core.Points(anchor.Y)}})
			})
			app.Settle()
			if len(app.Query("id:chart-hover")) != 0 {
				t.Fatal("hover stayed mounted while the pointer was pressed")
			}
			app.Post(func() {
				at := core.Point{X: core.Points(anchor.X), Y: core.Points(anchor.Y)}
				view.OnPressUp(core.PressEvent{Position: at})
				view.OnPress(core.PressEvent{Position: at})
			})
			app.Settle()
			if len(app.Query("id:chart-hover")) == 0 {
				t.Fatal("hover did not return after the press completed")
			}
			app.Post(func() { view.OnMouseLeave(core.MouseEvent{}) })
			app.Settle()
			if len(app.Query("id:chart-hover")) != 0 {
				t.Fatal("hover stayed mounted after the pointer left")
			}
		})
	}
}
