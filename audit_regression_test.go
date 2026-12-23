package klinechart

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

func TestReplacementPublishesOneCoherentChart(t *testing.T) {
	for _, route := range []string{"SetData", "same-series", "new-series", "button"} {
		t.Run(route, func(t *testing.T) {
			old, next := Series{"OLD", "1m"}, Series{"NEW", "5m"}
			bars := historyBars(350)
			var chart *Chart
			var changes []string
			run := func() {
				var err error
				switch route {
				case "SetData":
					err = chart.SetData(bars[:250])
				case "same-series":
					_, err = chart.SetSeries(old, bars[:250])
				default:
					_, err = chart.SetSeries(next, bars[:250])
				}
				if err != nil {
					t.Error(err)
				}
			}
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				chart = New(cx, Options{})
				if _, err := chart.SetSeries(old, bars); err != nil {
					t.Error(err)
				}
				if err := chart.AddDrawing(Drawing{ID: "kept", Kind: VerticalLine, Start: DataPoint{PricePane, bars[249].Timestamp, 240}}); err != nil {
					t.Error(err)
				}
				return core.Stack{Children: []core.Node{ui.Button{TestID: "replace-series", Text: "Replace", OnPress: run}, chart.View(), core.Dynamic(func(_ *core.Scope) core.Node {
					doc := chart.SnapshotDrawings()
					_, gen := chart.CurrentSeries()
					snapshot := fmt.Sprintf("%s@%d / %d / %d", doc.Series.Symbol, gen, len(doc.Drawings), chart.VisibleRange().To)
					changes = append(changes, snapshot)
					return core.Text{Content: snapshot}
				})}}
			}, nsgotest.Size(900, 480))
			app.Settle()
			app.HoverAt("id:klinechart", core.Point{X: 400, Y: 100})
			app.Post(func() {
				if _, err := chart.SetSeries(next, []Bar{{Open: 10}}); !errors.Is(err, ErrInvalidBar) {
					t.Errorf("invalid input accepted: %v", err)
				}
				if _, gen := chart.CurrentSeries(); gen != 1 || len(chart.SnapshotDrawings().Drawings) != 1 {
					t.Error("rejected input changed state")
				}
				changes = nil
			})
			if route == "button" {
				app.Press("id:replace-series")
			} else {
				app.Post(run)
			}
			app.Settle()
			want := "OLD@2 / 1 / 250"
			if route == "new-series" || route == "button" {
				want = "NEW@2 / 0 / 250"
			}
			if len(changes) != 1 || changes[0] != want {
				t.Fatalf("expected one coherent snapshot %q, got %v", want, changes)
			}
			app.Post(func() {
				if _, ok := chart.Crosshair(); ok {
					t.Error("stale hover after replacement")
				}
				if err := chart.UpdateSeries(1, bars[250]); !errors.Is(err, ErrSeries) {
					t.Errorf("old generation accepted: %v", err)
				}
			})
		})
	}
}

func TestDrawToolCanPanWithoutCompletingOrLosingItsAnchor(t *testing.T) {
	for _, tool := range []DrawingKind{TrendLine, Rectangle, RayLine, HorizontalLine} {
		t.Run(string(tool), func(t *testing.T) {
			app, c := withChart(t, historyBars(400))
			var before Range
			var anchor *DataPoint
			app.Post(func() {
				before = c.VisibleRange()
				if err := c.BeginDrawing(tool); err != nil {
					t.Error(err)
				}
			})
			if tool.twoPoints() {
				app.PressAt("id:klinechart", core.Point{X: 260, Y: 140})
				app.HoverAt("id:klinechart", core.Point{X: 420, Y: 167})
				app.Post(func() {
					if c.drawing.start == nil || c.drawing.draft == nil {
						t.Error("missing first point or preview")
						return
					}
					anchorCopy := *c.drawing.start
					anchor = &anchorCopy
				})
			}
			app.DragAt("id:klinechart", core.Point{X: 380, Y: 155}, core.Point{X: 82}, core.Point{X: 230})
			app.Post(func() {
				if after := c.VisibleRange(); after.To >= before.To {
					t.Errorf("drag did not pan: %v -> %v", before, after)
				}
				if c.drawing.tool != tool || c.drawing.draft != nil || len(c.SnapshotDrawings().Drawings) != 0 {
					t.Error("drag completed or left stale preview of the drawing")
				}
				if anchor != nil && (c.drawing.start == nil || *anchor != *c.drawing.start) {
					t.Error("drag stole the first anchor")
				}
			})
			app.PressAt("id:klinechart", core.Point{X: 520, Y: 211})
			app.Post(func() {
				got := c.SnapshotDrawings().Drawings
				if len(got) != 1 || got[0].Kind != tool {
					t.Error("next deliberate press did not finish the drawing")
					return
				}
				if anchor != nil && got[0].Start != *anchor {
					t.Error("saved drawing moved first anchor")
				}
				if err := c.BeginDrawing(tool); err != nil || !c.CancelDrawing() || c.drawing.tool != "" {
					t.Error("cancel no longer clears the tool")
				}
			})
		})
	}
}

func TestHorizontalDrawingSurvivesMissingHistoryButOtherKindsWait(t *testing.T) {
	bars := historyBars(360)
	app, c := withChart(t, bars)
	anchor := DataPoint{PricePane, bars[50].Timestamp, 305}
	check := func(wantH, wantV bool) {
		t.Helper()
		f := c.coordinateFrameFor(c.bounds)
		h, ok := c.drawingSegment(f, c.drawing.items[0])
		if ok != wantH || (ok && (h.a.X != 0 || h.b.X != f.geometry.Width || h.a.Y != h.b.Y)) {
			t.Errorf("horizontal segment %v, present=%v, wanted %v", h, ok, wantH)
		}
		_, ok = c.drawingSegment(f, c.drawing.items[1])
		if ok != wantV {
			t.Errorf("vertical time anchor present=%v, wanted %v", ok, wantV)
		}
		if c.SnapshotDrawings().Drawings[0].Start != anchor {
			t.Error("stored compatibility timestamp changed")
		}
		if wantH && f.price.Low < anchor.Value && f.price.High > anchor.Value {
			if i, _ := c.hitDrawing(PlotPoint{f.geometry.Width / 2, h.a.Y}); i != 0 {
				t.Error("rendered horizontal line cannot be selected")
			}
		}
	}
	app.Post(func() {
		for _, d := range []Drawing{
			{ID: "horizontal", Kind: HorizontalLine, Start: anchor},
			{ID: "vertical", Kind: VerticalLine, Start: anchor},
		} {
			if err := c.AddDrawing(d); err != nil {
				t.Error(err)
			}
		}
		check(true, true)
		if err := c.SetData(bars[150:]); err != nil {
			t.Error(err)
		}
		check(true, false)
		if err := c.PrependHistory(bars[:150]); err != nil {
			t.Error(err)
		}
		check(true, true)
		if err := c.SetData(nil); err != nil {
			t.Error(err)
		}
		check(false, false)
	})
}

func TestRetainedReadoutKeepsMACDValuesAndUsesPreviousLoadedClose(t *testing.T) {
	bars := historyBars(42)
	app, c := withChart(t, bars)
	var x, y core.Points
	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "signal", Label: "Signal"}); err != nil {
			t.Error(err)
		}
		if err := c.AddIndicator("signals", "MACD", "signal"); err != nil {
			t.Error(err)
		}
		g := c.geometry(c.bounds)
		a, _ := g.Bounds("signal")
		x, y = core.Points(g.Time.Center(39)), core.Points((a.Top+a.Bottom)/2)
	})
	app.Settle()
	base := app.Find("id:klinechart-plot").Drawing
	app.HoverAt("id:klinechart", core.Point{X: x, Y: y})
	for _, want := range []string{"DIF", "DEA", "MACD"} {
		readout := app.Find("id:klinechart-cursor-indicators").Drawing
		if readout == nil || !slices.ContainsFunc(readout.Ops, func(op core.DrawOp) bool { return op.Text == want }) {
			t.Errorf("missing readout row %s", want)
		}
	}
	tooltip := app.Find("id:klinechart-cursor").Drawing
	if tooltip == nil || !slices.ContainsFunc(tooltip.Ops, func(op core.DrawOp) bool { return op.Text == "Prev +2.56%" }) {
		t.Error("tooltip did not use previous loaded close")
	}
	app.HoverAt("id:klinechart", core.Point{X: x, Y: 100})
	if app.Find("id:klinechart-cursor").Drawing != tooltip || app.Find("id:klinechart-plot").Drawing != base {
		t.Error("crossing panes re-recorded unrelated layers")
	}
	readouts := app.QueryMounted("id:klinechart-cursor-indicators")
	if len(readouts) != 0 && readouts[0].Drawing != nil && slices.ContainsFunc(readouts[0].Drawing.Ops, func(op core.DrawOp) bool { return strings.HasPrefix(op.Text, "MACD") }) {
		t.Error("stale values from previous pane")
	}
	app.Post(func() { x = core.Points(c.geometry(c.bounds).Time.Center(0)) })
	app.Settle()
	app.HoverAt("id:klinechart", core.Point{X: x, Y: 100})
	tooltip = app.Find("id:klinechart-cursor").Drawing
	if tooltip == nil || !slices.ContainsFunc(tooltip.Ops, func(op core.DrawOp) bool { return op.Text == "Prev —" }) {
		t.Error("chart guessed a previous close for first row")
	}
}

func TestHideDefaultAveragesChangesOnlyPriceLayerAndScale(t *testing.T) {
	bars := historyBars(175)
	for i := range bars {
		value := 40.0
		if i < len(bars)-4 {
			value = 100
		}
		bars[i].Close, bars[i].Open, bars[i].High, bars[i].Low = value, value, value+1, value-1
	}
	app, c := withChart(t, bars)
	var before, after float64
	app.Post(func() {
		c.ZoomAt(2, 1)
		if !c.DefaultAveragesVisible() {
			t.Error("default moving averages should be visible")
		}
		g := c.geometry(c.bounds)
		// Inspect the final two candles directly; their moving averages
		// still contain older values far outside the last bars' prices.
		p, _, _ := c.paneScales(g, Range{From: 173, To: 175})
		before = p.High
		c.SetDefaultAveragesVisible(false)
		p, _, _ = c.paneScales(g, Range{From: 173, To: 175})
		after = p.High
		if c.DefaultAveragesVisible() || before <= 60 || after >= 50 || c.data.Len() != len(bars) {
			t.Errorf("not confined to display and built-in scaling: %g -> %g", before, after)
		}
	})
	app.Settle()
	hasMA := func() bool {
		return slices.ContainsFunc(app.Find("id:klinechart-plot").Drawing.Ops, func(op core.DrawOp) bool { return op.Text == "MA20" })
	}
	if hasMA() {
		t.Fatal("hidden average still has a legend")
	}
	app.Post(func() { c.SetDefaultAveragesVisible(true) })
	app.Settle()
	if !hasMA() {
		t.Fatal("show did not restore the legend")
	}
}

func TestNativeReleaseAfterRecognizedPanIsNotAPress(t *testing.T) {
	var c *Chart
	var view core.View
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{})
		if err := c.SetData(historyBars(400)); err != nil {
			t.Error(err)
		}
		view = c.View().(core.View)
		return view
	}, nsgotest.Size(960, 410))
	app.Settle()
	app.Post(func() {
		if err := c.BeginDrawing(TrendLine); err != nil {
			t.Error(err)
		}
		first := core.PressEvent{Position: core.Point{X: 480, Y: 125}}
		view.OnPressDown(first)
		view.OnPress(first)
		if c.drawing.start == nil {
			t.Error("failed to place first anchor")
			return
		}
		anchor := *c.drawing.start
		before := c.VisibleRange()
		view.OnPressDown(core.PressEvent{Position: core.Point{X: 350, Y: 135}})
		for _, phase := range []core.GesturePhase{core.GestureBegan, core.GestureChanged, core.GestureEnded} {
			view.OnPan(core.PanEvent{Phase: phase, Position: core.Point{X: 550, Y: 135}, Translation: core.Point{X: 200}})
		}
		// Unlike nsgotest.Drag, GTK can emit a press if dragEnd
		// clears its panning state before pointerUp checks it.
		view.OnPress(core.PressEvent{Position: core.Point{X: 550, Y: 135}})
		if c.VisibleRange().To >= before.To || len(c.SnapshotDrawings().Drawings) != 0 || c.drawing.start == nil || *c.drawing.start != anchor {
			t.Error("a late backend release was treated as a click or pan did not move")
		}
		second := core.PressEvent{Position: core.Point{X: 620, Y: 142}}
		view.OnPressDown(second)
		view.OnPress(second)
		drawings := c.SnapshotDrawings().Drawings
		if len(drawings) != 1 || drawings[0].Start != anchor || drawings[0].End == nil {
			t.Error("next physical click failed to finish the original drawing")
		}
	})
	app.Settle()
}

func TestReadoutsStayInsideTheirPaneAndRuler(t *testing.T) {
	for _, height := range []core.Points{280, 140} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			var c *Chart
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				c = New(cx, Options{Height: height})
				if err := c.SetData(historyBars(150)); err != nil {
					t.Error(err)
				}
				if height == 280 {
					for _, name := range []string{"upper", "middle", "bottom"} {
						if err := c.AddPane(PaneOptions{ID: PaneID(name), Label: name}); err != nil {
							t.Error(err)
						}
					}
					def := IndicatorDefinition{Name: "One value", Lookback: 1, Plots: linePlots("MID7"), Calculate: func(in IndicatorInput, v, _ []float64) { v[0] = in.Current().Close }}
					if err := c.RegisterIndicator("MID-TEST", def); err != nil {
						t.Error(err)
					}
					if err := c.AddIndicator("mid", "MID-TEST", "bottom"); err != nil {
						t.Error(err)
					}
				}
				return c.View()
			}, nsgotest.Size(950, height+20))
			app.Settle()
			var target core.Point
			app.Post(func() {
				g := c.geometry(c.bounds)
				target = core.Point{X: 400, Y: 65}
				if height == 280 {
					pane, ok := g.Bounds("bottom")
					if !ok {
						t.Error("bottom pane missing")
					}
					target.Y = core.Points((pane.Top + pane.Bottom) / 2)
				}
			})
			app.Settle()
			app.HoverAt("id:klinechart", target)
			box := app.Find("id:klinechart-cursor")
			rows := 0
			for _, op := range box.Drawing.Ops {
				if op.Text != "" {
					rows++
				}
			}
			if rows != 5 {
				t.Fatalf("OHLC tooltip drew %d rows, want 5", rows)
			}
			app.Post(func() {
				f := c.cursorFrame.Get()
				g := c.geometry(c.bounds)
				if !f.shown {
					t.Error("no hovered row")
					return
				}
				if f.tipY+f.content.height > g.Bottom() {
					t.Errorf("tooltip covers ruler: bottom %.3f > %.3f", f.tipY+f.content.height, g.Bottom())
				}
				if height == 280 {
					a, _ := g.Bounds("bottom")
					if f.readoutY < a.Top || f.readoutY+f.readout.height > a.Bottom {
						t.Errorf("readout [%g,%g] outside selected pane [%g,%g]", f.readoutY, f.readoutY+f.readout.height, a.Top, a.Bottom)
					}
					if f.readout.count != 1 || f.readout.height >= a.Bottom-a.Top {
						t.Error("fixture should fit one row within the active pane")
					}
				}
			})
			app.Settle()
		})
	}
}
