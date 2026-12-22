# Project Structure

- audit_regression_test.go
- box_zoom.go
- builtins.go
- chart_history_test.go
- chart_session_test.go
- chart_test.go
- chart.go
- complete_test.go
- crosshair.go
- display_badges.go
- go.mod
- history.go
- indicator.go
- last_price.go
- legends.go
- overlays.go
- pan_test.go
- pan.go
- panes.go
- prepend_benchmark_test.go
- prepend_followup_test.go
- price_ruler_followup_test.go
- projection_followup_test.go
- README.md
- render_benchmark_test.go
- render_indicators.go
- render_overlays.go
- render_regression_test.go
- render.go
- rsi_wilder_test.go
- scale.go
- series.go
- style.go
- v02_display_test.go
- v02_history_test.go
- v02_legend_test.go
- v02_price_test.go
- v03_area_zoom_test.go
- v03_axis_interaction_test.go
- v03_panes_test.go
- v03_scale_test.go
- vwap.go
- winbench-baseline-run-1.json
- winbench-baseline-run-2.json
- winbench-baseline-run-3.json
- winbench-features-run-1.json
- winbench-features-run-2.json
- winbench-features-run-3.json
- winbench-report.md
- workstation_features_test.go
- .github/workflows/ci.yml
- cmd/winbench/main_other.go
- cmd/winbench/main_windows.go
- cmd/winbench/stats_test.go
- cmd/winbench/stats.go
- docs/AUDIT-FOLLOW-UP.md
- docs/AUDIT-IMPLEMENTATION.md
- docs/COMPATIBILITY.md
- docs/EVOLUTION-PLAN.md
- docs/INTEGRATION.md
- docs/klinechart-nsgo-v0-3-0-实施方案.md
- docs/PERFORMANCE.md
- docs/PROJECT-SPEC.md
- docs/ROADMAP.md
- docs/V0.2-IMPLEMENTATION.md
- examples/basic/main_test.go
- examples/basic/main.go
- examples/basic/nsgo.yaml
- examples/workstation/chrome.go
- examples/workstation/csv.go
- examples/workstation/drawings.go
- examples/workstation/live_test.go
- examples/workstation/live.go
- examples/workstation/main_test.go
- examples/workstation/main.go
- examples/workstation/nsgo.yaml
- examples/workstation/skins_test.go
- examples/workstation/skins.go
- examples/workstation/window_other.go
- examples/workstation/window_windows.go
- internal/chartcore/geometry.go
- internal/chartcore/indicator_followup_test.go
- internal/chartcore/indicator.go
- internal/chartcore/store_test.go
- internal/chartcore/store.go
- internal/chartcore/ticks_test.go
- internal/chartcore/ticks.go
- internal/chartcore/viewport_test.go
- internal/chartcore/viewport.go

# Source Code

## File: audit_regression_test.go
```go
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
					copy := *c.drawing.start
					anchor = &copy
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

```

## File: box_zoom.go
```go
package klinechart

import (
	"math"

	"github.com/nsgo-dev/nsgo/core"
)

type boxZoomFrame struct {
	shown           bool
	left, top, w, h float64
}

type boxZoomDragState struct {
	startX, curX float64
	top, bottom  float64
	active       bool
}

// BeginBoxZoom arms one-shot box zoom selection on the next drag gesture.
func (c *Chart) BeginBoxZoom() {
	if c.drawing.tool != "" || c.drawing.start != nil || c.drawing.draft != nil {
		c.drawing.tool, c.drawing.start, c.drawing.draft = "", nil, nil
		c.drawing.touch()
	}
	c.boxZoomArmed = true
	c.boxZoomActive.Set(true)
}

// CancelBoxZoom disarms box zoom and cancels any in-progress selection box.
func (c *Chart) CancelBoxZoom() bool {
	if !c.boxZoomArmed && c.boxZoomDrag == nil {
		return false
	}
	c.boxZoomArmed = false
	c.boxZoomDrag = nil
	c.boxZoomOverlay.Set(boxZoomFrame{})
	c.boxZoomActive.Set(false)
	return true
}

// BoxZoomActive reports whether box zoom mode is armed or currently dragging.
func (c *Chart) BoxZoomActive() bool {
	return c.boxZoomActive.Get()
}

func (c *Chart) prepareBoxZoom(p PlotPoint) bool {
	c.boxZoomDrag = nil
	if !c.boxZoomArmed && !c.shiftHeld {
		return false
	}
	g := c.geometry(c.bounds)
	if g.Width <= 0 || p.X < 0 || p.X >= g.Width || p.Y < g.Top() || p.Y > g.Bottom() {
		return false
	}
	c.boxZoomDrag = &boxZoomDragState{
		startX: p.X,
		curX:   p.X,
		top:    g.Top(),
		bottom: g.Bottom(),
	}
	return true
}

func (c *Chart) dragBoxZoom(e core.PanEvent) bool {
	p := plotPoint(e.Position)
	if e.Phase == core.GestureBegan && c.boxZoomDrag == nil && (c.boxZoomArmed || c.shiftHeld) {
		c.prepareBoxZoom(PlotPoint{p.X - float64(e.Translation.X), p.Y - float64(e.Translation.Y)})
	}
	d := c.boxZoomDrag
	if d == nil {
		return false
	}
	g := c.geometry(c.bounds)
	switch e.Phase {
	case core.GestureBegan:
		d.active = true
		c.boxZoomActive.Set(true)
	case core.GestureCancelled:
		c.CancelBoxZoom()
		return true
	case core.GestureEnded:
		leftX := min(d.startX, min(g.Width, max(0, p.X)))
		rightX := max(d.startX, min(g.Width, max(0, p.X)))
		c.boxZoomDrag = nil
		c.boxZoomArmed = false
		c.boxZoomOverlay.Set(boxZoomFrame{})
		c.boxZoomActive.Set(false)
		if rightX-leftX >= 12 && g.Width > 0 && c.data.Len() > 1 {
			from := max(0, int(math.Floor(g.Time.U(leftX))))
			to := min(c.data.Len()-1, int(math.Floor(g.Time.U(rightX))))
			if to-from+1 >= 2 && c.window.FocusRange(from, to) {
				c.invalidate()
			}
		}
		return true
	}
	if !d.active {
		return false
	}
	d.curX = min(g.Width, max(0, p.X))
	leftX := min(d.startX, d.curX)
	rightX := max(d.startX, d.curX)
	c.boxZoomOverlay.Set(boxZoomFrame{
		shown: true,
		left:  leftX,
		top:   d.top,
		w:     max(1, rightX-leftX),
		h:     max(0, d.bottom-d.top),
	})
	return true
}

```

## File: builtins.go
```go
package klinechart

import (
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
)

// RegisteredIndicators returns available definition IDs in sorted order.
func (c *Chart) RegisteredIndicators() []string {
	out := make([]string, 0, len(c.registry))
	for id := range c.registry {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// DefaultAveragesVisible reports whether the built-in MA5/10/20 are shown.
// It is reactive and does not affect registered indicator instances.
func (c *Chart) DefaultAveragesVisible() bool {
	c.revision.Get()
	return !c.hideDefaultAverages
}

// SetDefaultAveragesVisible changes the price layer, labels and auto-scale.
// The defaults remain visible unless disabled by the host.
func (c *Chart) SetDefaultAveragesVisible(visible bool) {
	if c.hideDefaultAverages == !visible {
		return
	}
	c.hideDefaultAverages = !visible
	c.invalidate()
}

func (c *Chart) registerBuiltins() {
	for name, def := range map[string]IndicatorDefinition{
		"MACD":       macdDefinition(),
		"EMA":        emaDefinition(),
		"BOLL":       bollDefinition(),
		"RSI":        rsiDefinition(),
		"RSI-WILDER": wilderRSIDefinition(),
		"KDJ":        kdjDefinition(),
	} {
		if err := c.RegisterIndicator(name, def); err != nil {
			panic(err)
		}
	}
}

func linePlots(names ...string) []IndicatorPlot {
	colors := [3]core.Color{core.RGBA(0xf4bb67, 1), core.RGBA(0x73b7fa, 1), core.RGBA(0xc9a4f7, 1)}
	out := make([]IndicatorPlot, len(names))
	for i, name := range names {
		out[i] = IndicatorPlot{Name: name, Kind: PlotLine, Color: colors[i%len(colors)]}
	}
	return out
}

func emaDefinition() IndicatorDefinition {
	periods := [3]int{6, 12, 20}
	return IndicatorDefinition{Name: "EMA (6,12,20)", Lookback: 1, StateSize: 4, Plots: linePlots("EMA6", "EMA12", "EMA20"),
		Calculate: func(in IndicatorInput, v, s []float64) {
			price, n := in.Current().Close, in.PreviousState(3)
			if math.IsNaN(n) {
				n = 0
			}
			for i, p := range periods {
				ema := in.PreviousState(i)
				if n == 0 {
					ema = price
				}
				ema += (price - ema) * 2 / float64(p+1)
				s[i] = ema
				if n+1 >= float64(p) {
					v[i] = ema
				}
			}
			s[3] = min(20, n+1)
		},
	}
}

func bollDefinition() IndicatorDefinition {
	return IndicatorDefinition{Name: "BOLL (20,2)", Lookback: 20, Plots: linePlots("MID", "UP", "DN"),
		Calculate: func(in IndicatorInput, v, _ []float64) {
			n := in.Len()
			if n < 20 {
				return
			}
			avg := 0.0
			for i := range n {
				avg += in.Bar(i).Close
			}
			avg /= float64(n)
			dev := 0.0
			for i := range n {
				x := in.Bar(i).Close - avg
				dev += x * x
			}
			band := 2 * math.Sqrt(dev/float64(n))
			v[0], v[1], v[2] = avg, avg+band, avg-band
		},
	}
}

func rsiDefinition() IndicatorDefinition {
	periods := [3]int{6, 12, 24}
	return IndicatorDefinition{Name: "RSI (6,12,24)", Lookback: 25, Plots: linePlots("RSI6", "RSI12", "RSI24"),
		Calculate: func(in IndicatorInput, v, _ []float64) {
			n := in.Len()
			for k, p := range periods {
				if n <= p {
					continue
				}
				gain, total := 0.0, 0.0
				prev := in.Bar(n - p - 1).Close
				for i := n - p; i < n; i++ {
					cur := in.Bar(i).Close
					m := cur - prev
					gain += max(0, m)
					total += math.Abs(m)
					prev = cur
				}
				v[k] = 50
				if total > 0 {
					v[k] = 100 * (gain / total)
				}
			}
		},
	}
}

// The legacy RSI uses a rolling window. Wilder uses a simple average
// for its seed and a recursive average thereafter, matching upstream's
// zero-loss precedence (100 even on flat input after warm-up).
func wilderRSIDefinition() IndicatorDefinition {
	periods := [3]int{6, 12, 24}
	return IndicatorDefinition{Name: "Wilder RSI (6,12,24)", Lookback: 2, StateSize: 7, Plots: linePlots("RSI6", "RSI12", "RSI24"),
		Calculate: func(in IndicatorInput, v, s []float64) {
			if in.Len() < 2 {
				for i := range s {
					s[i] = 0
				}
				return
			}
			count := in.PreviousState(6) + 1
			s[6] = min(count, 24)
			delta := in.Current().Close - in.Bar(0).Close
			gain, loss := max(0, delta), max(0, -delta)
			for i, period := range periods {
				n := float64(period)
				up, down := in.PreviousState(2*i), in.PreviousState(2*i+1)
				if count <= n {
					up, down = up+gain, down+loss
					if count == n {
						up, down = up/n, down/n
					}
				} else {
					up += (gain - up) / n
					down += (loss - down) / n
				}
				s[2*i], s[2*i+1] = up, down
				if count >= n {
					v[i] = 100
					if down > 0 {
						v[i] = 100 * (up / (up + down))
					}
				}
			}
		},
	}
}

func kdjDefinition() IndicatorDefinition {
	return IndicatorDefinition{Name: "KDJ (9,3,3)", Lookback: 9, StateSize: 2, Plots: linePlots("K", "D", "J"),
		Calculate: func(in IndicatorInput, v, s []float64) {
			if in.Len() < 9 {
				return
			}
			hi, lo := in.Bar(0).High, in.Bar(0).Low
			for i := 1; i < in.Len(); i++ {
				b := in.Bar(i)
				hi = max(hi, b.High)
				lo = min(lo, b.Low)
			}
			k, d := in.PreviousState(0), in.PreviousState(1)
			if math.IsNaN(k) {
				k, d = 50, 50
			}
			rsv := 50.0
			if hi != lo {
				rsv = 100 * ((in.Current().Close - lo) / (hi - lo))
			}
			k += (rsv - k) / 3
			d += (k - d) / 3
			s[0], s[1] = k, d
			v[0], v[1], v[2] = k, d, 3*k-2*d
		},
	}
}

```

## File: chart_history_test.go
```go
package klinechart

import (
	"errors"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// Feed the mounted chart through its public interface, using timestamps to
// check that changing the underlying indices cannot silently move history.
func TestMountedChartKeepsVisibleBarsAfterTwoHistoryPages(t *testing.T) {
	data := historyBars(300)
	var chart *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		chart = New(cx, Options{})
		if err := chart.SetData(data[60:]); err != nil {
			t.Error(err)
		}
		return chart.View()
	}, nsgotest.Size(860, 400))
	app.Settle()
	var before, afterFirst, afterSecond, afterRejected Range
	var errs [3]error
	app.Post(func() {
		chart.PanBars(-22)
		before = chart.VisibleRange()
		errs[0] = chart.PrependHistory(data[30:60])
		afterFirst = chart.VisibleRange()
		errs[1] = chart.PrependHistory(data[:30])
		afterSecond = chart.VisibleRange()
		errs[2] = chart.PrependHistory(data[:1])
		afterRejected = chart.VisibleRange()
	})
	app.Settle()
	if errs[0] != nil || errs[1] != nil || !errors.Is(errs[2], ErrBarOrder) {
		t.Fatalf("prepend errors = %v", errs)
	}
	shift := func(r Range, n int) Range { return Range{From: r.From + n, To: r.To + n} }
	if before.To <= before.From || afterFirst != shift(before, 30) ||
		afterSecond != shift(before, 60) || afterRejected != afterSecond {
		t.Fatalf("visible bars moved across pages: %v → %v → %v (rejected: %v)", before, afterFirst, afterSecond, afterRejected)
	}
}

func TestMountedChartKeepsHistoryButResumesTailOnRequest(t *testing.T) {
	data := historyBars(183)
	var chart *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		chart = New(cx, Options{})
		if err := chart.SetData(data[:180]); err != nil {
			t.Error(err)
		}
		return chart.View()
	}, nsgotest.Size(860, 400))
	app.Settle()
	var history, after, latest Range
	var errs [3]error
	app.Post(func() {
		chart.PanBars(-24)
		history = chart.VisibleRange()
		for i := 180; i < 182; i++ {
			errs[i-180] = chart.UpdateBar(data[i])
		}
		after = chart.VisibleRange()
		chart.ScrollToLatest()
		errs[2] = chart.UpdateBar(data[182])
		latest = chart.VisibleRange()
	})
	app.Settle()
	if errs != [3]error{} || history.To != 156 || after != history || latest.To != len(data) {
		t.Fatalf("live/history regression: %v → %v → %v, errors: %v", history, after, latest, errs)
	}
}

func historyBars(n int) []Bar {
	bars := make([]Bar, n)
	for i := range bars {
		v := float64(i + 1)
		bars[i] = Bar{Timestamp: int64(i) * 60_000, Open: v, High: v + 1, Low: v - 1, Close: v, Volume: 100 * v}
	}
	return bars
}

func TestIgnoredOffscreenTicksDoNotRecordTheNativePriceLayer(t *testing.T) {
	data := historyBars(185)
	var chart *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		chart = New(cx, Options{})
		if err := chart.SetData(data[:180]); err != nil {
			t.Error(err)
		}
		return chart.View()
	}, nsgotest.Size(860, 400))
	app.Post(func() { chart.PanBars(-30) })
	app.Settle()
	initial := app.Find("id:klinechart-plot").Drawing
	var hadErr bool
	app.Post(func() {
		b := data[179]
		b.Close += .4
		hadErr = chart.UpdateBar(b) != nil || chart.UpdateBar(data[180]) != nil
	})
	app.Settle()
	after := app.Find("id:klinechart-plot").Drawing
	if hadErr || after != initial {
		t.Fatal("offscreen tail changes unnecessarily re-recorded the plot")
	}
	app.Post(func() { chart.ScrollToLatest() })
	app.Settle()
	if now := app.Find("id:klinechart-plot").Drawing; now == initial {
		t.Fatal("returning to latest failed to record the plot")
	}
	var count int
	app.Post(func() { count = chart.VisibleRange().To })
	app.Settle()
	if count != 181 {
		t.Fatalf("latest range does not include the offscreen append: %d", count)
	}
}

func TestStableLastBarRepaintsOnlyTailAndSelectedTooltip(t *testing.T) {
	data := historyBars(150)
	var chart *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		chart = New(cx, Options{})
		if err := chart.SetData(data); err != nil {
			t.Error(err)
		}
		return chart.View()
	}, nsgotest.Size(900, 400))
	app.HoverAt("id:klinechart", core.Point{X: 825, Y: 110})

	base := app.Find("id:klinechart-plot").Drawing
	tail := app.Find("id:klinechart-tail").Drawing
	tooltip := app.Find("id:klinechart-cursor").Drawing
	if base == nil || tail == nil || tooltip == nil {
		t.Fatal("expected base, tail, and cursor recordings to start mounted")
	}
	b := data[len(data)-1]
	b.Close += .4 // Same high, low, volume and axis range.
	app.Post(func() {
		if err := chart.UpdateBar(b); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if got := app.Find("id:klinechart-plot").Drawing; got != base {
		t.Fatal("a same-scale tick redrew the static price and volume layers")
	}
	if now := app.Find("id:klinechart-tail").Drawing; now == tail {
		t.Fatal("a visible tick failed to record the tail")
	}
	if now := app.Find("id:klinechart-cursor").Drawing; now == tooltip {
		t.Fatal("selected latest candle failed to refresh its details")
	}
	app.Post(func() {
		b.High += 100 // Price scale must change throughout the chart.
		if err := chart.UpdateBar(b); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if now := app.Find("id:klinechart-plot").Drawing; now == base {
		t.Fatal("a new high failed to refresh the whole chart scale")
	}
}

```

## File: chart_session_test.go
```go
package klinechart

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestTimeZoneChangesTooltipLabelWithoutMovingTheBar(t *testing.T) {
	data := historyBars(120)
	start := time.Date(2026, time.June, 18, 0, 0, 0, 0, time.UTC).UnixMilli()
	for i := range data {
		data[i].Timestamp += start
	}
	labels := func(t *testing.T, z *time.Location) (date string, values []string) {
		t.Helper()
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			c := New(cx, Options{Timezone: z})
			if err := c.SetData(data); err != nil {
				t.Error(err)
			}
			return c.View()
		}, nsgotest.Size(900, 400))
		app.HoverAt("id:klinechart", core.Point{X: 824, Y: 100})
		canvas := app.Find("id:klinechart-cursor")
		if canvas.Drawing == nil {
			t.Fatal("cursor did not draw")
		}
		var parsed []string
		for _, op := range canvas.Drawing.Ops {
			if op.Text != "" {
				parsed = append(parsed, op.Text)
			}
		}
		if len(parsed) != 5 {
			t.Fatalf("expected timestamp and 4 values rows: %q", parsed)
		}
		return parsed[0], parsed[1:]
	}
	utc, first := labels(t, time.UTC)
	china, second := labels(t, time.FixedZone("Asia/Shanghai", 8*60*60))
	if utc != "2026-06-18 01:59" || china != "2026-06-18 09:59" || strings.Join(first, "\n") != strings.Join(second, "\n") {
		t.Fatalf("timezone changed either the source row or the tooltip incorrectly: %q %q; %v %v", utc, china, first, second)
	}
}

func TestHostSessionIgnoresLateBarsAfterChartReplacement(t *testing.T) {
	var active *core.Signal[int]
	var priorScope, nextScope *core.Scope
	var cleanup int
	var incoming func(int, Bar) bool
	var next *Chart
	data := historyBars(121)

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		active = core.NewSignal(cx, 1)
		return core.Dynamic(func(branch *core.Scope) core.Node {
			id := active.Get()
			if id == 0 {
				incoming = nil
				return nil
			}
			testID := "old-series"
			if id == 2 {
				testID = "new-series"
			}
			c := New(branch, Options{TestID: testID})
			if err := c.SetData(data[:120]); err != nil {
				t.Error(err)
			}
			branch.Cleanup(func() { cleanup++ })
			if id == 1 {
				priorScope = branch
			} else {
				nextScope = branch
				next = c
			}
			incoming = func(epoch int, b Bar) bool {
				// The host checks the active generation after it queues a
				// callback on the engine. A newer old-feed bar could
				// otherwise look like a valid append to the new series.
				if epoch != active.Get() || branch.Disposed() {
					return false
				}
				if err := c.UpdateBar(b); err != nil {
					t.Error(err)
					return false
				}
				return true
			}
			return c.View()
		})
	}, nsgotest.Size(900, 400))

	app.Find("id:old-series-plot")
	app.Post(func() { active.Set(2) })
	app.Settle()
	app.Find("id:new-series-plot")
	if got := app.QueryMounted("id:old-series-plot"); len(got) > 0 {
		t.Fatal("old plot remains mounted")
	}

	var staleAccepted, validAccepted bool
	var oldClosed bool
	var afterStale, afterFresh Range
	app.Post(func() {
		oldClosed = priorScope.Disposed()
		staleAccepted = incoming(1, data[120])
		afterStale = next.VisibleRange()
		validAccepted = incoming(2, data[120])
		afterFresh = next.VisibleRange()
		active.Set(0)
	})
	app.Settle()

	var newClosed bool
	var cleaned int
	app.Post(func() { newClosed = nextScope.Disposed(); cleaned = cleanup })
	app.Settle()
	if !oldClosed || !newClosed || cleaned != 2 || len(app.QueryMounted("id:new-series-plot")) != 0 {
		t.Fatalf("chart scopes did not unmount cleanly: old=%v new=%v cleanups=%d", oldClosed, newClosed, cleaned)
	}
	if staleAccepted || !validAccepted || afterStale.To != 120 || afterFresh.To != 121 {
		t.Fatalf("late old-feed row intercepted=%v, current row accepted=%v, %v → %v", !staleAccepted, validAccepted, afterStale, afterFresh)
	}
}

```

## File: chart_test.go
```go
package klinechart

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestChartPreservesHistoricalRangeWhileUpdating(t *testing.T) {
	data := historyBars(152)
	var c *Chart
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{})
		if err := c.SetData(data[:150]); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(600, 400))
	var old, updated, followed Range
	var err1, err2 error
	a.Post(func() {
		c.PanBars(-10)
		old = c.VisibleRange()
		err1 = c.UpdateBar(data[150])
		updated = c.VisibleRange()
		c.ScrollToLatest()
		err2 = c.UpdateBar(data[151])
		followed = c.VisibleRange()
	})
	a.Settle()
	if err1 != nil || err2 != nil {
		t.Fatalf("UpdateBar: %v %v", err1, err2)
	}
	if old.To != 140 || updated != old || followed.To != 152 {
		t.Fatalf("range before=%v after=%v latest=%v", old, updated, followed)
	}
}

func TestChartHistoricalCenterSurvivesNativeLayoutResize(t *testing.T) {
	var c *Chart
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{})
		if err := c.SetData(historyBars(400)); err != nil {
			t.Error(err)
		}
		return c.View()
	}, nsgotest.Size(900, 400))
	a.Post(func() { c.PanBars(-120) })
	a.Settle()
	center := func() float64 {
		var u float64
		a.Post(func() {
			g := c.geometry(c.bounds)
			u = g.Time.U(g.Width / 2)
		})
		a.Settle()
		return u
	}
	before := center()
	a.Resize(720, 400)
	after := center()
	if before <= 0 || math.Abs(before-after) > 1e-9 {
		t.Fatalf("resize moved the historical center: %g → %g", before, after)
	}
}

```

## File: chart.go
```go
// Package klinechart is a native NSGo candlestick chart. It requires no WebView.
package klinechart

import (
	"maps"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// Bar is one OHLCV row. Timestamp is the opening time in Unix milliseconds.
type Bar = chartcore.Bar

// Range uses zero-based indices, with To excluded.
type Range = chartcore.Range

var (
	ErrInvalidBar = chartcore.ErrInvalidBar
	ErrBarOrder   = chartcore.ErrBarOrder
)

// Options customizes a chart. Height defaults to 380 logical points,
// Timezone to UTC, and Theme to a dark palette. A nil PriceDecimals uses two.
type Options struct {
	Height        core.Points
	TestID        string
	Label         string
	Timezone      *time.Location
	PriceDecimals *int
	Theme         *Theme
}

// Theme contains chart colors, including separate rising and falling bars.
type Theme struct {
	Background, Grid, Text, Muted, Rising, Falling, Unchanged, Cursor, Tooltip core.Color
	Average                                                                    [3]core.Color
}

// DarkTheme returns the default dark palette with red up and green down.
func DarkTheme() Theme {
	c := func(hex uint32) core.Color { return core.RGBA(hex, 1) }
	return Theme{c(0x101722), c(0x283345), c(0xe8effc), c(0xa5b3c8),
		c(0xf47578), c(0x38bc95), c(0x9aaac0), c(0xa5b3c8), c(0x27364b),
		[3]core.Color{c(0xf4bb67), c(0x73b7fa), c(0xc9a4f7)}}
}

type cursor struct {
	x, y  float64
	shown bool
}

// Chart owns its data and viewport. Create one Chart per mounted View.
// Call its methods on the NSGo engine thread (Scope.Post for background feeds).
// A host that changes symbol or period must stop or discard the old feed.
type Chart struct {
	history                           historyState
	legendsEnabled                    *core.Signal[bool]
	legendIndex                       *core.Memo[int]
	lastPriceEnabled                  *core.Signal[bool]
	lastPrice                         *core.Memo[lastPriceFrame]
	lastPriceBadge                    *core.Memo[displayBadge]
	baseDisplay                       *core.Memo[coordinateFrame]
	cursorBadges                      *core.Signal[bool]
	cursorValueBadge, cursorTimeBadge *core.Memo[displayBadge]
	scope                             *core.Scope
	options                           Options
	priceStyle                        PriceStyle
	priceScaleMode                    PriceScaleMode
	theme                             Theme
	precision                         int
	hideDefaultAverages               bool
	averagePriceLineVisible           bool
	vwap                              vwapState
	wheelSensitivity                  float64
	data                              chartcore.Store
	window                            chartcore.Viewport
	revision                          *core.Signal[uint64]
	plotRevision                      *core.Signal[uint64]
	tailRevision                      *core.Signal[uint64]
	cursor                            *core.Signal[cursor]
	cursorFrame                       *core.Memo[cursorFrame]
	cursorDetails                     *core.Memo[cursorContent]
	cursorReadout                     *core.Memo[indicatorReadout]
	cursorInk                         *core.Signal[core.Color]
	appearance                        *core.Signal[uint64]
	slide                             *core.Signal[*panSlab]
	env                               *core.Env
	bounds                            core.Size
	layoutRevision                    *core.Signal[uint64]
	dataRevision                      *core.Signal[uint64]
	registry                          map[string]IndicatorDefinition
	indicators                        []indicatorInstance
	panes                             []PaneOptions
	priceWeight, volumeWeight         float64
	collapsed                         map[PaneID]bool
	maximized                         PaneID
	manualScales                      map[PaneID]chartcore.PriceScale
	axisDrag                          *axisDragState
	axisClick                         axisClickState
	dividerDrag                       *dividerDragState
	dividerGuide                      *core.Signal[dividerGuideFrame]
	shiftHeld                         bool
	boxZoomArmed                      bool
	boxZoomDrag                       *boxZoomDragState
	boxZoomActive                     *core.Signal[bool]
	boxZoomOverlay                    *core.Signal[boxZoomFrame]
	drawing                           drawingState
	series                            Series
	generation                        uint64
}

// New creates a chart tied to the supplied NSGo scope.
func New(cx *core.Scope, options Options) *Chart {
	if !chartcore.Finite(float64(options.Height)) || options.Height <= 0 || options.Height > 32768 {
		options.Height = 380
	}
	if options.TestID == "" {
		options.TestID = "klinechart"
	}
	if options.Label == "" {
		options.Label = "Candlestick and volume chart"
	}
	if options.Timezone == nil {
		options.Timezone = time.UTC
	}
	theme := DarkTheme()
	if options.Theme != nil {
		theme = *options.Theme
	}
	precision := 2
	if options.PriceDecimals != nil {
		precision = min(12, max(0, *options.PriceDecimals))
	}
	c := &Chart{scope: cx, options: options, theme: theme, precision: precision,
		priceWeight: chartcore.DefaultPriceWeight, volumeWeight: chartcore.DefaultVolumeWeight,
		revision: core.NewSignal(cx, uint64(0)), tailRevision: core.NewSignal(cx, uint64(0)), cursor: core.NewSignal(cx, cursor{})}
	c.plotRevision = core.NewSignal(cx, uint64(0))
	c.layoutRevision = core.NewSignal(cx, uint64(0))
	c.dataRevision = core.NewSignal(cx, uint64(0))
	c.drawing.revision = core.NewSignal(cx, uint64(0))
	c.dividerGuide = core.NewSignal(cx, dividerGuideFrame{})
	c.boxZoomActive = core.NewSignal(cx, false)
	c.boxZoomOverlay = core.NewSignal(cx, boxZoomFrame{})
	c.slide = core.NewSignal[*panSlab](cx, nil)
	c.env = cx.Env()
	c.cursorInk = core.NewSignal(cx, c.theme.Cursor)
	c.appearance = core.NewSignal(cx, uint64(0))
	c.baseDisplay = core.NewMemoFunc(cx, func() coordinateFrame {
		c.plotRevision.Get()
		return c.normalDisplayFrame(c.bounds)
	}, nil)
	c.cursorFrame = core.NewMemo(cx, c.makeCursorFrame)
	c.cursorBadges = core.NewSignal(cx, false)
	c.cursorValueBadge = core.NewMemo(cx, c.makeCursorValueBadge)
	c.cursorTimeBadge = core.NewMemo(cx, c.makeCursorTimeBadge)
	c.lastPriceEnabled = core.NewSignal(cx, false)
	c.lastPrice = core.NewMemo(cx, c.makeLastPrice)
	c.lastPriceBadge = core.NewMemo(cx, c.makeLastPriceBadge)
	c.legendsEnabled = core.NewSignal(cx, false)
	c.legendIndex = core.NewMemo(cx, func() int {
		f := c.cursorFrame.Get()
		if f.shown {
			return f.index
		}
		c.dataRevision.Get()
		return c.data.Len() - 1
	})
	c.cursorDetails = core.NewMemo(cx, func() cursorContent { return c.cursorFrame.Get().content })
	c.cursorReadout = core.NewMemo(cx, func() indicatorReadout { return c.cursorFrame.Get().readout })
	c.registry = make(map[string]IndicatorDefinition)
	c.registerBuiltins()
	c.window.Reset(0)
	return c
}

func (c *Chart) dataChanged() { c.dataRevision.Update(func(n uint64) uint64 { return n + 1 }) }

func (c *Chart) invalidateFrame() { c.revision.Update(func(n uint64) uint64 { return n + 1 }) }

func (c *Chart) invalidate() {
	c.scope.Batch(func() {
		c.slide.Set(nil)
		c.plotRevision.Update(func(n uint64) uint64 { return n + 1 })
		c.invalidateFrame()
	})
}

// SetData atomically replaces history, clears the cursor and follows the
// latest bar at the default candle spacing. Input must already be ordered.
func (c *Chart) SetData(bars []Bar) error {
	return c.replaceData(c.series, bars)
}

func (c *Chart) replaceData(meta Series, bars []Bar) error {
	if err := c.data.Replace(bars); err != nil {
		return err
	}
	// No subscriber may see the new store with the old viewport, drawings
	// or series identity, even if the host didn't batch its own callback.
	c.scope.Batch(func() {
		for _, in := range c.indicators {
			in.series.Reset(&c.data)
		}
		changedSeries := meta != c.series
		c.series = meta
		c.window.Reset(c.data.Len())
		c.generation++
		c.resetHistory()
		c.vwap.reset()
		c.clearAllManualScales()
		if changedSeries {
			c.drawing.replace(nil)
		} else {
			c.drawing.cancel()
		}
		c.cursor.Set(cursor{})
		c.dataChanged()
		c.invalidate()
	})
	return nil
}

// PrependHistory inserts an older, non-overlapping page while preserving
// the existing view's time anchor. The chart does not fetch history itself.
func (c *Chart) PrependHistory(bars []Bar) error {
	if len(bars) == 0 {
		return nil
	}
	if err := c.data.Prepend(bars); err != nil {
		return err
	}
	c.scope.Batch(func() {
		for _, in := range c.indicators {
			in.series.Prepend(&c.data, len(bars))
		}
		c.vwap.reset()
		c.window.Prepend(len(bars))
		c.resetHistory()
		c.dataChanged()
		c.invalidate()
	})
	return nil
}

// UpdateBar replaces the last timestamp or appends a newer one.
func (c *Chart) UpdateBar(b Bar) error {
	before := c.window.Projection(c.window.Width())
	r := before.Visible()
	n := c.data.Len()
	var patchGeo chartcore.Geometry
	var limits chartcore.PriceScale
	var volume float64
	var scales map[PaneID]chartcore.PriceScale
	var patchTail bool
	if c.slide.Get() == nil && n > 0 && r.To == n && b.Timestamp == c.data.Bar(n-1).Timestamp && b != c.data.Bar(n-1) {
		// Same-period ticks that don't change either axis can repaint only
		// the narrow retained Canvas for the newest bar and its MA edge.
		f := c.baseDisplay.Get()
		if _, ok := tailRegionFor(f.geometry, n); ok {
			patchTail = true
			patchGeo = f.geometry
			limits, volume, scales = f.price, f.volume, f.scales
		}
	}
	changed, appended, err := c.data.Update(b)
	if err != nil || !changed {
		return err
	}
	for _, in := range c.indicators {
		in.series.Update(&c.data)
	}
	if c.averagePriceLineVisible {
		c.vwap.updateLast(&c.data, c.options.Timezone, appended)
	}
	if appended {
		c.window.Append()
	}
	after := c.window.Projection(c.window.Width())
	if tile := c.slide.Get(); tile != nil && (appended && c.window.Following() || tile.geometry.Time.Visible().To >= c.data.Len()-1) {
		c.scope.Batch(func() {
			c.dataChanged()
			c.invalidate()
		})
		return nil
	}
	// A tick outside the displayed interval cannot change candle geometry,
	// visible indicators or the hovered tooltip. Keep recording the same
	// frame if appending also left the viewport unchanged.
	if r.From < r.To && r == after.Visible() && c.data.Len()-1 >= r.To &&
		before.Center(r.From) == after.Center(r.From) {
		c.dataChanged()
		return nil
	}
	if patchTail {
		nextLimits, nextVolume, nextScales := c.paneScales(patchGeo, r)
		if nextLimits == limits && nextVolume == volume && maps.Equal(nextScales, scales) {
			c.scope.Batch(func() {
				c.dataChanged()
				c.tailRevision.Update(func(version uint64) uint64 { return version + 1 })
			})
			return nil
		}
	}
	c.scope.Batch(func() {
		c.dataChanged()
		c.invalidate()
	})
	return nil
}

// VisibleRange returns the indices of all visible bars, including partially
// visible ones. A chart not yet laid out has an empty visible range.
func (c *Chart) VisibleRange() Range {
	c.revision.Get()
	return c.window.Projection(c.window.Width()).Visible()
}

// FollowingLatest reports whether new bars should remain pinned to the right.
func (c *Chart) FollowingLatest() bool { c.revision.Get(); return c.window.Following() }

// PanBars pans toward newer bars with positive deltas, older with negative.
func (c *Chart) PanBars(delta int) { c.pan(float64(delta)) }
func (c *Chart) pan(delta float64) {
	if c.window.Pan(delta) {
		c.invalidate()
	}
}

// ZoomAt requests a visible span in bars, anchored at a fraction of the
// plot width (0 is left; 1 is right). Layout and spacing bounds may clamp it.
func (c *Chart) ZoomAt(bars int, anchor float64) {
	if !chartcore.Finite(anchor) {
		return
	}
	width := c.window.Width()
	c.zoom(width/float64(max(1, bars)), width*min(1, max(0, anchor)))
}
func (c *Chart) zoom(space, x float64) {
	if c.window.Zoom(space, x) {
		c.invalidate()
	}
}

// WheelZoomSensitivity returns the mouse wheel zoom sensitivity multiplier.
func (c *Chart) WheelZoomSensitivity() float64 {
	if c.wheelSensitivity <= 0 {
		return 1.0
	}
	return c.wheelSensitivity
}

// SetWheelZoomSensitivity sets the wheel zoom sensitivity multiplier, clamped to [0.25, 4.0].
func (c *Chart) SetWheelZoomSensitivity(factor float64) {
	if !chartcore.Finite(factor) {
		return
	}
	c.wheelSensitivity = min(4.0, max(0.25, factor))
}

// RightOffsetBars returns the requested trailing space in bar slots.
func (c *Chart) RightOffsetBars() float64 { c.revision.Get(); return c.window.RightOffset() }

// SetRightOffsetBars changes trailing space in bar slots. Finite values are
// clamped to [0,200]; the effective gap is smaller if the viewport is narrow.
// It does not create data or make a historical view start following.
func (c *Chart) SetRightOffsetBars(bars float64) {
	if c.window.SetRightOffset(bars) {
		c.invalidate()
	}
}

// ScrollToLatest returns the viewport to the latest bar and resumes following.
func (c *Chart) ScrollToLatest() {
	if c.window.Latest() {
		c.invalidate()
	}
}

func (c *Chart) geometry(size core.Size) chartcore.Geometry {
	var panes [8]chartcore.Pane
	n := 0
	for _, p := range c.panes {
		if c.collapsed[p.ID] && c.maximized != p.ID {
			continue
		}
		panes[n] = chartcore.Pane{ID: string(p.ID), Weight: p.Weight}
		n++
	}
	return chartcore.LayoutPanesConfig(float64(size.Width), float64(size.Height), c.precision, c.window, chartcore.LayoutConfig{
		PriceWeight:     c.priceWeight,
		VolumeWeight:    c.volumeWeight,
		VolumeCollapsed: c.collapsed[VolumePane],
		Maximized:       string(c.maximized),
		Extra:           panes[:n],
	})
}

// View returns the native chart node. Mount it once per Chart.
func (c *Chart) View() core.Node {
	id := c.options.TestID
	point := func(p core.Point) { c.cursor.Set(cursor{float64(p.X), float64(p.Y), true}) }
	hide := func() { c.cursor.Set(cursor{}) }
	var panLast, pinchSpace float64
	var suppressPanPress, requestedDuringPan, requestedDuringWheel bool
	var lastWheel time.Time
	absolute := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Width: core.Pct(100), Height: core.Pct(100)}
	canvasSize := core.Style{Width: core.Pct(100), Height: core.Pct(100)}
	return core.View{
		TestID: id,
		StyleFunc: func() core.Style {
			c.layoutRevision.Get()
			return core.Style{Width: core.Pct(100), Height: core.Pt(c.options.Height)}
		},
		OnLayout: func(b core.Bounds) {
			sizeChanged := c.bounds != b.Size
			c.bounds = b.Size
			w := chartcore.PlotWidth(float64(b.Size.Width), float64(b.Size.Height), c.precision)
			if c.window.Resize(w) || sizeChanged {
				c.invalidate()
			}
		},
		OnMouseMove: func(e core.MouseEvent) {
			if e.PressedButton == core.MouseButtonNone {
				point(e.Position)
				c.previewOverlay(plotPoint(e.Position))
			}
		},
		OnMouseLeave: func(core.MouseEvent) {
			c.shiftHeld = false
			hide()
		},
		OnPress: func(e core.PressEvent) {
			if !e.Keyboard && !suppressPanPress {
				p := plotPoint(e.Position)
				if c.pressAxis(p, time.Now()) {
					return
				}
				if _, _, _, ok := c.dividerAt(c.geometry(c.bounds), p); ok {
					return
				}
				point(e.Position)
				c.pressOverlay(p)
			}
		},
		OnKeyDown: func(e core.KeyEvent) bool {
			if e.Key == "shift" || e.Key == "Shift" || e.Modifiers.Shift {
				c.shiftHeld = true
			}
			switch e.Key {
			case "Escape", "escape":
				if c.CancelBoxZoom() {
					return true
				}
				return c.CancelDrawing()
			case "Delete", "Backspace":
				return c.DeleteSelectedDrawing()
			case "ArrowLeft":
				c.PanBars(-1)
				return true
			case "ArrowRight":
				c.PanBars(1)
				return true
			case "Home":
				c.ScrollToLatest()
				return true
			}
			return false
		},
		OnKeyUp: func(e core.KeyEvent) {
			if e.Key == "shift" || e.Key == "Shift" || !e.Modifiers.Shift {
				c.shiftHeld = false
			}
		},
		OnPressDown: func(e core.PressEvent) {
			if !e.Keyboard {
				suppressPanPress = false
				p := plotPoint(e.Position)
				if c.prepareAxisDrag(p) {
					return
				}
				if c.prepareDividerDrag(p) {
					return
				}
				if c.prepareBoxZoom(p) {
					return
				}
				c.prepareDrawingDrag(p)
			}
		},
		PanActivation: core.PanActivation{ActiveOffsetX: 6, ActiveOffsetY: 6},
		OnPan: func(e core.PanEvent) {
			c.scope.Batch(func() {
				if e.Phase == core.GestureBegan {
					panLast = 0
					requestedDuringPan = false
					// GTK can report drag-end before the click recognizer
					// sees the same release. Only a new down re-arms press.
					suppressPanPress = true
					hide()
				}
				if c.dragAxis(e) {
					return
				}
				if c.dragDivider(e) {
					return
				}
				if c.dragBoxZoom(e) {
					return
				}
				if c.dragDrawing(e) {
					return
				}
				x := float64(e.Translation.X)
				if e.Phase == core.GestureCancelled {
					c.finishPan()
					return
				}
				delta := (panLast - x) / c.window.Space()
				panLast = x
				if e.Phase == core.GestureEnded {
					if c.window.Pan(delta) {
						c.invalidate()
					} else {
						c.finishPan()
					}
				} else {
					c.pointerPan(delta)
				}
				// Check deliberate older motion even when the range is already
				// clamped at the first bar and its numerical delta is zero.
				if delta < 0 && !requestedDuringPan {
					requestedDuringPan = c.requestHistory(true)
				}
			})
		},
		OnPinch: func(e core.GestureEvent) {
			if e.Phase == core.GestureBegan || pinchSpace == 0 {
				pinchSpace = c.window.Space()
				hide()
			}
			if e.Phase == core.GestureChanged && e.Value > 0 {
				c.zoom(pinchSpace*float64(e.Value), float64(e.Position.X))
			}
		},
		OnWheel: func(e core.WheelEvent) {
			g := c.geometry(c.bounds)
			x := float64(e.Position.X)
			if g.Width <= 0 || x < 0 || x >= g.Width {
				return
			}
			if e.Touchpad {
				delta := float64(e.Delta.X) / g.Time.Space()
				c.pan(delta)
				if delta != 0 {
					now := time.Now()
					if now.Sub(lastWheel) > 200*time.Millisecond {
						requestedDuringWheel = false
					}
					lastWheel = now
					if delta < 0 && !requestedDuringWheel {
						requestedDuringWheel = c.requestHistory(true)
					}
				}
				return
			}
			if e.Delta.Y == 0 {
				return
			}
			sens := c.WheelZoomSensitivity()
			factor := math.Exp(min(2, max(-2, -float64(e.Delta.Y)*sens/240)))
			c.zoom(c.window.Space()*factor, x)
		},
		Children: []core.Node{
			core.View{PointerEvents: core.PointerEventsNone, Style: absolute, Children: []core.Node{
				core.Canvas{Style: canvasSize, TestID: id + "-plot", Label: c.options.Label, Draw: c.drawPlot},
			}},
			core.View{PointerEvents: core.PointerEventsNone, StyleFunc: func() core.Style {
				c.revision.Get()
				style := absolute
				tile := tailRegion{}
				if c.slide.Get() == nil {
					tile, _ = c.tailRegion(c.geometry(c.bounds))
				}
				style.Left, style.Width = core.Pt(core.Points(tile.left)), core.Pt(core.Points(tile.width))
				return style
			}, Children: []core.Node{
				core.Canvas{Style: canvasSize, TestID: id + "-tail", Draw: c.drawTail},
			}},
			c.panLayer(id + "-pan"),
			core.Dynamic(func(_ *core.Scope) core.Node {
				if !c.lastPriceEnabled.Get() {
					return nil
				}
				return core.View{PointerEvents: core.PointerEventsNone, Style: absolute, Children: []core.Node{
					c.lastPriceLayer(id + "-last-price"),
					c.badgeLayer(id+"-last-price-value", c.lastPriceBadge),
				}}
			}),
			c.legendLayer(id + "-legends"),
			core.View{PointerEvents: core.PointerEventsNone, Style: absolute, Children: []core.Node{
				core.Canvas{Style: canvasSize, TestID: id + "-drawings", Draw: c.drawOverlays},
			}},
			c.cursorLayer(id+"-crosshair-x", cursorVertical),
			c.cursorLayer(id+"-crosshair-y", cursorHorizontal),
			c.cursorLayer(id+"-cursor", cursorTooltip),
			core.Dynamic(func(_ *core.Scope) core.Node {
				if c.legendsEnabled.Get() {
					return nil
				}
				return c.cursorLayer(id+"-cursor-indicators", cursorIndicatorReadout)
			}),
			core.Dynamic(func(_ *core.Scope) core.Node {
				if !c.cursorBadges.Get() {
					return nil
				}
				return core.View{PointerEvents: core.PointerEventsNone, Style: absolute, Children: []core.Node{
					c.badgeLayer(id+"-cursor-price", c.cursorValueBadge),
					c.badgeLayer(id+"-cursor-time", c.cursorTimeBadge),
				}}
			}),
			core.Dynamic(func(_ *core.Scope) core.Node {
				g := c.dividerGuide.Get()
				if !g.shown || g.width <= 0 {
					return nil
				}
				return core.Canvas{
					TestID: id + "-divider-guide",
					Style: core.Style{
						PointerEvents: core.PointerEventsNone,
						Position:      core.Absolute,
						Left:          core.Pt(0),
						Top:           core.Pt(core.Points(g.y - 1)),
						Width:         core.Pt(core.Points(g.width)),
						Height:        core.Pt(2),
					},
					Draw: func(d *core.Drawing, size core.Size) {
						d.SetFillColor(c.theme.Average[1])
						fill(d, 0, 0, float64(size.Width), float64(size.Height))
					},
				}
			}),
			core.Dynamic(func(_ *core.Scope) core.Node {
				b := c.boxZoomOverlay.Get()
				if !b.shown || b.w <= 0 || b.h <= 0 {
					return nil
				}
				return core.Canvas{
					TestID: id + "-box-zoom",
					Style: core.Style{
						PointerEvents: core.PointerEventsNone,
						Position:      core.Absolute,
						Left:          core.Pt(core.Points(b.left)),
						Top:           core.Pt(core.Points(b.top)),
						Width:         core.Pt(core.Points(b.w)),
						Height:        core.Pt(core.Points(b.h)),
					},
					Draw: func(d *core.Drawing, size core.Size) {
						w, h := float64(size.Width), float64(size.Height)
						d.Save().SetFillColor(c.theme.Average[1]).SetAlpha(.16)
						fill(d, 0, 0, w, h)
						d.Restore()
						d.SetStrokeColor(c.theme.Average[1]).SetLineWidth(1).BeginPath().Rect(.5, .5, float32(max(0, w-1)), float32(max(0, h-1))).Stroke()
					},
				}
			}),
		},
	}
}

```

## File: complete_test.go
```go
package klinechart

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func withChart(t *testing.T, bars []Bar) (*nsgotest.App, *Chart) {
	t.Helper()
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 575})
		if err := c.SetData(bars); err != nil {
			t.Error(err)
		}
		return c.View()
	}, nsgotest.Size(1180, 620))
	app.Settle()
	return app, c
}

func TestFullRebuildMatchesPrependAndTailForAllIndicators(t *testing.T) {
	bars := historyBars(240)
	for i := range bars {
		x := 15 + 7*math.Sin(float64(i)/7) + float64(i)*.07
		bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close = x, x+.5, x-.8, x+.25
	}
	app, c := withChart(t, bars[48:239])
	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "test", Label: "Test"}); err != nil {
			t.Error(err)
		}
		ids := c.RegisteredIndicators()
		if !slices.Equal(ids, []string{"BOLL", "EMA", "KDJ", "MACD", "RSI", "RSI-WILDER"}) {
			t.Errorf("definitions: %v", ids)
		}
		calls := 0
		def := IndicatorDefinition{Name: "Custom", Lookback: 5, Plots: []IndicatorPlot{{Name: "C", Kind: PlotLine, Color: core.RGBA(0x123456, 1)}}, Calculate: func(in IndicatorInput, value, _ []float64) {
			calls++
			if in.Len() == 5 {
				value[0] = in.Current().Close - in.Bar(0).Close
			}
		}}
		if err := c.RegisterIndicator("CUSTOM", def); err != nil {
			t.Error(err)
		}
		def.Plots[0].Name = "caller mutated"
		ids = append(ids, "CUSTOM")
		for _, id := range ids {
			if err := c.AddIndicator(id, id, "test"); err != nil {
				t.Error(err)
			}
		}
		if c.indicator("CUSTOM").def.Plots[0].Name != "C" {
			t.Error("definition plot aliases caller")
		}
		calls = 0
		if err := c.PrependHistory(bars[:48]); err != nil {
			t.Error(err)
		}
		if calls != 52 {
			t.Errorf("finite lookback did not reuse suffix: %d", calls)
		}
		calls = 0
		if err := c.UpdateBar(bars[239]); err != nil {
			t.Error(err)
		}
		last := bars[239]
		last.Close += .15
		if err := c.UpdateBar(last); err != nil {
			t.Error(err)
		}
		if calls != 2 {
			t.Errorf("tail callbacks called %d times, want 2", calls)
		}
		type result struct {
			V  float64
			OK bool
		}
		capture := func() []result {
			var all []result
			for _, id := range ids {
				for _, b := range bars {
					for o := range c.indicator(id).def.Plots {
						v, ok := c.IndicatorValue(id, b.Timestamp, o)
						all = append(all, result{v, ok})
					}
				}
			}
			return all
		}
		before := capture()
		bars[239] = last
		if err := c.SetData(bars); err != nil {
			t.Error(err)
		}
		if !slices.Equal(before, capture()) {
			t.Error("prepend+update differs from full rebuild")
		}
		if _, ok := c.IndicatorValue("BOLL", bars[18].Timestamp, 0); ok {
			t.Error("BOLL emitted during warmup")
		}
		if _, ok := c.IndicatorValue("MACD", bars[32].Timestamp, 2); ok {
			t.Error("MACD histogram emitted during warmup")
		}
		if v, ok := c.IndicatorValue("BOLL", bars[19].Timestamp, 0); !ok || v <= 0 {
			t.Errorf("missing BOLL: %g %v", v, ok)
		}
		if err := c.RemovePane("test"); !errors.Is(err, ErrPane) {
			t.Errorf("occupied pane removal: %v", err)
		}
		for _, id := range ids {
			if !c.RemoveIndicator(id) {
				t.Errorf("did not remove %s", id)
			}
		}
		if err := c.RemovePane("test"); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
}

func TestPaneScalesAndCursorAreIndependent(t *testing.T) {
	bars := historyBars(140)
	app, c := withChart(t, bars)
	var px, py float64
	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "extra", Label: "Extra"}); err != nil {
			t.Error(err)
		}
		err := c.RegisterIndicator("BIG", IndicatorDefinition{Name: "Big", Lookback: 1, Plots: []IndicatorPlot{{Name: "BIG", Kind: PlotHistogram}}, Calculate: func(in IndicatorInput, value, _ []float64) { value[0] = in.Current().Close * 1e7 }})
		if err != nil {
			t.Error(err)
		}
		if err := c.AddIndicator("big", "BIG", "extra"); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	app.Post(func() {
		last := bars[len(bars)-3]
		a, ok := c.DataToScreen(DataPoint{Pane: PricePane, Timestamp: last.Timestamp, Value: last.Close})
		b, ok2 := c.DataToScreen(DataPoint{Pane: "extra", Timestamp: last.Timestamp, Value: last.Close * 1e7})
		if !ok || !ok2 || a.X != b.X || a.Y >= b.Y {
			t.Errorf("independent axes: %v %v %v %v", a, b, ok, ok2)
		}
		p, ok := c.ScreenToData(b)
		if !ok || p.Pane != "extra" || math.Abs(p.Value-last.Close*1e7) > .01 {
			t.Errorf("inverse pane: %#v %v", p, ok)
		}
		if _, ok := c.DataToScreen(DataPoint{Pane: "extra", Timestamp: last.Timestamp + 1, Value: 42}); ok {
			t.Error("missing timestamp was snapped")
		}
		g := c.geometry(c.bounds)
		pane, _ := g.Bounds("extra")
		px, py = b.X, (pane.Top+pane.Bottom)/2
	})
	app.Settle()
	base := app.Find("id:klinechart-plot").Drawing
	app.HoverAt("id:klinechart", core.Point{X: core.Points(px), Y: core.Points(py)})
	cross := app.Find("id:klinechart-cursor-indicators").Drawing
	if cross == nil || !slices.ContainsFunc(cross.Ops, func(op core.DrawOp) bool { return strings.Contains(op.Text, "BIG") }) {
		t.Fatal("indicator pane tooltip missing")
	}
	if app.Find("id:klinechart-plot").Drawing != base {
		t.Fatal("crosshair invalidated base")
	}
	app.Post(func() {
		if h, ok := c.Crosshair(); !ok || h.Pane != "extra" {
			t.Errorf("crosshair state %#v %v", h, ok)
		}
	})
	app.Settle()
}

func TestDrawingLifecycleAndAnchorsThroughApp(t *testing.T) {
	bars := historyBars(250)
	app, c := withChart(t, bars[24:240])
	app.Post(func() {
		if err := c.BeginDrawing(TrendLine); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	app.PressAt("id:klinechart", core.Point{X: 260, Y: 140})
	app.PressAt("id:klinechart", core.Point{X: 520, Y: 210})
	var doc DrawingDocument
	app.Post(func() {
		doc = c.SnapshotDrawings()
		if len(doc.Drawings) != 1 || doc.Drawings[0].End == nil || c.SelectedDrawing() == "" {
			t.Errorf("created: %#v", doc)
			return
		}
		start := doc.Drawings[0].Start
		a, _ := c.DataToScreen(start)
		if err := c.PrependHistory(bars[12:24]); err != nil {
			t.Error(err)
		}
		if err := c.PrependHistory(bars[:12]); err != nil {
			t.Error(err)
		}
		b, _ := c.DataToScreen(start)
		if a.X != b.X {
			t.Errorf("prepend changed drawing anchor X: %v %v", a, b)
		}
		if err := c.UpdateBar(bars[240]); err != nil {
			t.Error(err)
		}
		c.ZoomAt(80, .5)
		if c.SnapshotDrawings().Drawings[0].Start != start {
			t.Error("zoom changed the anchor")
		}
		doc.Drawings[0].End.Value += .125
		if c.SnapshotDrawings().Drawings[0].End.Value == doc.Drawings[0].End.Value {
			t.Error("snapshot aliases live state")
		}
		jsonBytes, err := json.Marshal(doc)
		if err != nil {
			t.Error(err)
		}
		var saved DrawingDocument
		if err := json.Unmarshal(jsonBytes, &saved); err != nil {
			t.Error(err)
		}
		if err := c.RestoreDrawings(saved); err != nil {
			t.Error(err)
		}
		saved.Drawings = append(saved.Drawings, saved.Drawings[0])
		if err := c.RestoreDrawings(saved); !errors.Is(err, ErrDrawing) || len(c.SnapshotDrawings().Drawings) != 1 {
			t.Errorf("non-atomic restore: %v", err)
		}
	})
	app.Settle()
	app.Resize(1100, 660)
	app.Post(func() {
		if len(c.SnapshotDrawings().Drawings) != 1 {
			t.Error("resize lost drawings")
		}
		if err := c.BeginDrawing(HorizontalLine); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	app.PressAt("id:klinechart", core.Point{X: 420, Y: 166})
	app.Post(func() {
		initial := c.SnapshotDrawings()
		if len(initial.Drawings) != 2 || initial.Drawings[1].Kind != HorizontalLine {
			t.Errorf("missing level: %#v", initial)
		}
	})
	app.Settle()
	app.DragAt("id:klinechart", core.Point{X: 425, Y: 166}, core.Point{Y: -12}, core.Point{Y: -36})
	app.Post(func() {
		after := c.SnapshotDrawings()
		if len(after.Drawings) != 2 || c.SelectedDrawing() == "" {
			t.Errorf("drag lost selection: %#v", after)
			return
		}
		level := after.Drawings[1]
		at, ok := c.DataToScreen(level.Start)
		if !ok || at.Y >= 155 {
			t.Errorf("drag did not move drawing: %v %v", at, ok)
		}
		if !c.DeleteSelectedDrawing() || len(c.SnapshotDrawings().Drawings) != 1 {
			t.Error("delete selected failed")
		}
	})
	app.Settle()
}

func TestSeriesGenerationDrawingResetAndStyle(t *testing.T) {
	bars := historyBars(80)
	app, c := withChart(t, bars[:79])
	app.Post(func() {
		a, err := c.SetSeries(Series{"AAA", "1m"}, bars[:79])
		if err != nil {
			t.Error(err)
		}
		if err := c.AddDrawing(Drawing{ID: "level", Kind: HorizontalLine, Start: DataPoint{Pane: PricePane, Timestamp: bars[12].Timestamp, Value: 13}}); err != nil {
			t.Error(err)
		}
		doc := c.SnapshotDrawings()
		b, err := c.SetSeries(Series{"BBB", "1h"}, bars[:79])
		if err != nil || b == a {
			t.Errorf("epoch: %d %d %v", a, b, err)
		}
		if len(c.SnapshotDrawings().Drawings) != 0 {
			t.Error("series switch kept drawings")
		}
		if err := c.RestoreDrawings(doc); !errors.Is(err, ErrDrawing) {
			t.Errorf("cross-series restore: %v", err)
		}
		if err := c.UpdateSeries(a, bars[79]); !errors.Is(err, ErrSeries) {
			t.Errorf("stale update: %v", err)
		}
		if err := c.UpdateSeries(b, bars[79]); err != nil {
			t.Errorf("valid update: %v", err)
		}
		c.SetHeight(530)
		c.SetPriceDecimals(4)
		c.SetTheme(LightTheme())
	})
	app.Settle()
	if got := app.Find("id:klinechart").Bounds().Size.Height; got != 530 {
		t.Errorf("height: %g", got)
	}
}

func TestPortableIndicatorNumericalFixtures(t *testing.T) {
	bars := make([]Bar, 64)
	for i := range bars {
		x := float64(i + 1)
		bars[i] = Bar{Timestamp: int64(100 + i*60), Open: x, High: x + 1, Low: x - 1, Close: x, Volume: 100}
	}
	app, c := withChart(t, bars)
	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "verification", Label: "Numerical fixture"}); err != nil {
			t.Error(err)
		}
		for _, kind := range []string{"EMA", "BOLL", "MACD", "KDJ", "RSI"} {
			if err := c.AddIndicator(kind, kind, "verification"); err != nil {
				t.Error(err)
			}
		}
		check := func(id string, row, plot int, want float64) {
			got, ok := c.IndicatorValue(id, bars[row].Timestamp, plot)
			if !ok || math.Abs(got-want) > 1e-8 {
				t.Errorf("%s row %d plot %d: %.10f (%t) want %.10f", id, row, plot, got, ok, want)
			}
		}
		check("BOLL", 19, 0, 10.5)
		check("BOLL", 19, 1, 10.5+2*math.Sqrt(33.25))
		check("BOLL", 19, 2, 10.5-2*math.Sqrt(33.25))
		check("RSI", 6, 0, 100)
		check("RSI", 24, 2, 100)
		ema6 := 6 - 2.5 + 2.5*math.Pow(5.0/7, 5)
		check("EMA", 5, 0, ema6)
		k := 50 + (90.0-50)/3
		d := 50 + (k-50)/3
		check("KDJ", 8, 0, k)
		check("KDJ", 8, 1, d)
		check("KDJ", 8, 2, 3*k-2*d)
		// Closed-form EMA of an arithmetic progression seeded with x=1.
		row := 33
		fast := float64(row+1) - 5.5 + 5.5*math.Pow(11.0/13, float64(row))
		slow := float64(row+1) - 12.5 + 12.5*math.Pow(25.0/27, float64(row))
		check("MACD", row, 0, fast-slow)
		for i := range bars {
			bars[i].Open = 10
			bars[i].Close = 10
			bars[i].High = 10
			bars[i].Low = 10
		}
		if err := c.SetData(bars); err != nil {
			t.Error(err)
		}
		check("MACD", 33, 2, 0)
		check("RSI", 24, 2, 50)
		check("KDJ", 8, 2, 50)
	})
	app.Settle()
}

```

## File: crosshair.go
```go
package klinechart

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// CrosshairState provides the current hovered bar independently of tooltip text.
type CrosshairState struct {
	Pane     PaneID
	Index    int
	Bar      Bar
	Position PlotPoint
}

// Crosshair returns the current hovered bar and pane, if any. This is a
// reactive read when used in an NSGo ContentFunc.
func (c *Chart) Crosshair() (CrosshairState, bool) {
	cursor := c.cursor.Get()
	if !cursor.shown {
		return CrosshairState{}, false
	}
	c.revision.Get()
	g := c.geometry(c.bounds)
	pane := g.Pane(cursor.y)
	i, ok := g.Time.Pick(cursor.x)
	if !ok || pane == "" {
		return CrosshairState{}, false
	}
	if i == c.data.Len()-1 {
		c.tailRevision.Get()
	}
	return CrosshairState{Pane: PaneID(pane), Index: i, Bar: c.data.Bar(i), Position: PlotPoint{min(g.Width, max(0, g.Time.Center(i))), cursor.y}}, true
}

type cursorPart uint8

const (
	cursorVertical cursorPart = iota
	cursorHorizontal
	cursorTooltip
	cursorIndicatorReadout
)

type cursorContent struct {
	shown          bool
	bar            Bar
	priorChange    float64
	hasPriorChange bool
	width, height  float64
}

type cursorFrame struct {
	index                                    int
	pane                                     PaneID
	shown                                    bool
	x, y, plotWidth, top, bottom, tipX, tipY float64
	content                                  cursorContent
	readout                                  indicatorReadout
	readoutY                                 float64
}

func (c *Chart) makeCursorFrame() cursorFrame {
	cur := c.cursor.Get()
	if !cur.shown {
		return cursorFrame{}
	}
	c.revision.Get()
	g := c.geometry(c.bounds)
	i, ok := g.Time.Pick(cur.x)
	pane := g.Pane(cur.y)
	if !ok || pane == "" {
		return cursorFrame{}
	}
	if i == c.data.Len()-1 {
		c.tailRevision.Get()
	}
	x := min(g.Width, max(0, g.Time.Center(i)))
	width := float64(c.bounds.Width)
	boxW := min(181, width-8)
	tx := x + 11
	if tx+boxW > width-4 {
		tx = x - 11 - boxW
	}
	tx = max(4, min(width-boxW-4, tx))
	bar := c.data.Bar(i)
	top := g.Top()
	tipY := top + 4
	boxH := min(84.0, g.Bottom()-tipY)
	change, hasChange := 0.0, false
	if i > 0 {
		if prior := c.data.Bar(i - 1).Close; prior > 0 {
			if percent := 100 * ((bar.Close - prior) / prior); chartcore.Finite(percent) {
				change, hasChange = percent, true
			}
		}
	}
	// Prefer the hovered pane. Fit actual reserved rows in that pane
	// and leave the OHLC box and time ruler untouched.
	readoutY := tipY + boxH + 4
	var readout indicatorReadout
	if axis, found := g.Bounds(pane); found && !c.paneLegendsVisible() {
		firstY := max(readoutY, axis.Top)
		room := min(maxReadoutRows, int((axis.Bottom-firstY-readoutMargin)/readoutRowHeight))
		readout = c.cursorIndicators(PaneID(pane), i, room, boxW)
		if readout.count > 0 {
			readoutY = min(max(firstY, axis.Top+4), axis.Bottom-readout.height)
		}
	}
	return cursorFrame{
		shown: true, pane: PaneID(pane), index: i, x: x, y: cur.y, plotWidth: g.Width, top: top, bottom: g.Bottom(),
		tipX: tx, tipY: tipY,
		content: cursorContent{true, bar, change, hasChange, boxW, boxH},
		readout: readout, readoutY: readoutY,
	}
}

// Neither a dashed line nor the tooltip needs a viewport-sized raster.
// Fixed-size line strips move by transform (not a layout change) so the
// native backend can reuse them, including when the mouse stays on one bar.
func (c *Chart) cursorLayer(id string, part cursorPart) core.Node {
	const thickness = 4.0
	return core.Canvas{
		TestID: id,
		StyleFunc: func() core.Style {
			f := c.cursorFrame.Get()
			s := core.Style{PointerEvents: core.PointerEventsNone, Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0)}
			if !f.shown {
				s.Opacity = core.Alpha(0)
				s.Width = core.Pt(0)
				s.Height = core.Pt(0)
				return s
			}
			var x, y, w, h float64
			switch part {
			case cursorVertical:
				x, y, w, h = f.x-thickness/2, f.top, thickness, f.bottom-f.top
			case cursorHorizontal:
				x, y, w, h = 0, f.y-thickness/2, f.plotWidth, thickness
			case cursorTooltip:
				x, y, w, h = f.tipX, f.tipY, f.content.width, f.content.height
			case cursorIndicatorReadout:
				x, y, w, h = f.tipX, f.readoutY, f.readout.width, f.readout.height
			}
			s.Width, s.Height = core.Pt(core.Points(w)), core.Pt(core.Points(h))
			s.Transform = core.Transform{TranslateX: core.Points(x), TranslateY: core.Points(y)}
			return s
		},
		Draw: func(d *core.Drawing, size core.Size) {
			w, h := float64(size.Width), float64(size.Height)
			if w <= 0 || h <= 0 {
				return
			}
			switch part {
			case cursorTooltip:
				c.drawCursorTooltip(d)
				return
			case cursorIndicatorReadout:
				c.drawCursorReadout(d)
				return
			}
			d.SetLineWidth(1).SetStrokeColor(c.cursorInk.Get()).SetLineDash(4, 4)
			if part == cursorVertical {
				line(d, w/2, 0, w/2, h)
			} else {
				line(d, 0, h/2, w, h/2)
			}
		},
	}
}
func (c *Chart) drawCursorTooltip(d *core.Drawing) {
	v := c.cursorDetails.Get()
	if !v.shown {
		return
	}
	c.appearance.Get()
	d.SetFillColor(c.theme.Tooltip)
	fill(d, 0, 0, v.width, v.height)
	d.SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignStart).SetFillColor(c.theme.Text)
	clip(d, 6, 2, v.width-12, v.height-4)
	b := v.bar
	// Keep all five rows as the plot approaches its 140pt minimum.
	// At standard height this is the original 16pt spacing.
	step := (v.height - 4) / 5
	rowY := func(i int) float64 { return 2 + (float64(i)+.5)*step }
	text(d, c.date(b.Timestamp, "2006-01-02 15:04"), 8, rowY(0))
	text(d, "O "+c.price(b.Open)+"   H "+c.price(b.High), 8, rowY(1))
	text(d, "L "+c.price(b.Low)+"   C "+c.price(b.Close), 8, rowY(2))
	text(d, "VOL "+briefVolume(b.Volume), 8, rowY(3))
	change := "—"
	if v.hasPriorChange {
		if math.Abs(v.priorChange) < 10_000 {
			change = fmt.Sprintf("%+.2f%%", v.priorChange)
		} else {
			change = shortNumber(v.priorChange) + "%"
		}
	}
	text(d, "Prev "+change, 8, rowY(4))
	d.Restore()
}

// Keep a separate retained readout so changing panes doesn't repaint the
// OHLC box, price plot, or crosshair strips. Values remain right-aligned.
func (c *Chart) drawCursorReadout(d *core.Drawing) {
	r := c.cursorReadout.Get()
	if r.count == 0 {
		return
	}
	c.appearance.Get()
	d.SetFillColor(c.theme.Tooltip)
	fill(d, 0, 0, r.width, r.height)
	d.SetTextBaseline(core.BaselineMiddle).SetFillColor(c.theme.Text)
	clip(d, 6, 2, r.width-12, r.height-4)
	for i := 0; i < r.count; i++ {
		row := r.labels[i]
		y := 11 + readoutRowHeight*float64(i)
		name := row.name
		available := r.width - 24 - float64(d.MeasureText(row.value, smallFont))
		if r.omitted > 0 && r.height < 24 {
			// At the minimum height give the single visible row priority.
			name += " …"
		}
		if available > 0 && float64(d.MeasureText(name, smallFont)) > available {
			runes := []rune(name)
			for len(runes) > 0 {
				runes = runes[:len(runes)-1]
				name = string(runes) + "…"
				if float64(d.MeasureText(name, smallFont)) <= available {
					break
				}
			}
		}
		d.SetTextAlign(core.TextAlignStart)
		text(d, name, 8, y)
		d.SetTextAlign(core.TextAlignEnd)
		text(d, row.value, r.width-8, y)
	}
	if r.omitted > 0 && r.height >= 24 {
		d.SetTextAlign(core.TextAlignStart)
		text(d, fmt.Sprintf("+%d more", r.omitted), 8, 11+readoutRowHeight*float64(r.count))
	}
	d.Restore()
}

```

## File: display_badges.go
```go
package klinechart

import (
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

const badgeHeight = 18.0

type displayBadge struct {
	x, y  float64
	paint badgePaint
}

type badgeGeom struct {
	x, y, width, height float64
}

type badgePaint struct {
	label         string
	width, height float64
	fg, bg        core.Color
}

func (c *Chart) normalDisplayFrame(size core.Size) coordinateFrame {
	g := c.geometry(size)
	p, v, scales := c.paneScales(g, g.Time.Visible())
	return coordinateFrame{g, p, v, scales}
}

// Axis labels must agree with the retained price drawing. A translated
// drag strip can retain a wider scale than the columns currently visible.
func (c *Chart) displayFrame() coordinateFrame {
	if tile := c.slide.Get(); tile != nil {
		return coordinateFrame{tile.geometry, tile.price, tile.volume, tile.panes}
	}
	return c.baseDisplay.Get()
}

// SetCursorAxisBadgesVisible toggles cursor value and time labels. The
// marker is independent from the existing crosshair and OHLCV tooltip.
func (c *Chart) SetCursorAxisBadgesVisible(visible bool) { c.cursorBadges.Set(visible) }

// CursorAxisBadgesVisible reports whether cursor axis labels are enabled.
func (c *Chart) CursorAxisBadgesVisible() bool { return c.cursorBadges.Get() }

func (c *Chart) makeCursorValueBadge() displayBadge {
	if !c.cursorBadges.Get() {
		return displayBadge{}
	}
	f := c.cursorFrame.Get()
	if !f.shown {
		return displayBadge{}
	}
	axis, scale, ok := c.displayFrame().axis(f.pane)
	if !ok {
		return displayBadge{}
	}
	value := scale.ValueAt(f.y, axis.Top, axis.Bottom)
	if !chartcore.Finite(value) {
		return displayBadge{}
	}
	c.appearance.Get()
	var label string
	switch f.pane {
	case PricePane:
		label = c.axisPriceLabel(scale, value)
	case VolumePane:
		label = briefVolume(value)
	default:
		label = shortNumber(value)
	}
	return c.rightBadge(f.plotWidth, axis, f.y, label, c.theme.Tooltip, c.theme.Text)
}

func (c *Chart) rightBadge(width float64, axis chartcore.PaneBounds, y float64, label string, bg, fg core.Color) displayBadge {
	w := float64(c.bounds.Width) - width - 2
	h := min(badgeHeight, axis.Bottom-axis.Top)
	if w < 12 || h < 10 || !chartcore.Finite(y) {
		return displayBadge{}
	}
	return displayBadge{width + 1, min(axis.Bottom-h, max(axis.Top, y-h/2)), badgePaint{label, w, h, fg, bg}}
}

func (c *Chart) makeCursorTimeBadge() displayBadge {
	if !c.cursorBadges.Get() {
		return displayBadge{}
	}
	f := c.cursorFrame.Get()
	if !f.shown {
		return displayBadge{}
	}
	c.appearance.Get()
	format, clock := "2006-01-02 15:04", true
	switch strings.ToLower(c.series.Interval) {
	case "1d", "d", "1w", "w", "1mo":
		format, clock = "2006-01-02", false
	}
	if f.plotWidth < 115 && clock {
		format = "01-02 15:04"
	}
	if f.plotWidth < 75 {
		if clock {
			format = "15:04"
		} else {
			format = "01-02"
		}
	}
	w, y := min(f.plotWidth, 108), f.bottom+5
	h := min(badgeHeight, float64(c.bounds.Height)-y)
	if w < 24 || h < 10 {
		return displayBadge{}
	}
	return displayBadge{min(f.plotWidth-w, max(0, f.x-w/2)), y,
		badgePaint{c.date(f.content.bar.Timestamp, format), w, h, c.theme.Text, c.theme.Tooltip}}
}

// Each badge separates geometry from paint: a position-only change is a native
// transform without re-recording Draw, and a text-only change skips StyleFunc.
func (c *Chart) badgeLayer(id string, b *core.Memo[displayBadge]) core.Node {
	geom := core.NewMemo(c.scope, func() badgeGeom {
		v := b.Get()
		return badgeGeom{v.x, v.y, v.paint.width, v.paint.height}
	})
	paint := core.NewMemo(c.scope, func() badgePaint { return b.Get().paint })
	return core.Canvas{
		TestID: id,
		StyleFunc: func() core.Style {
			v := geom.Get()
			return core.Style{PointerEvents: core.PointerEventsNone, Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0),
				Width: core.Pt(core.Points(v.width)), Height: core.Pt(core.Points(v.height)),
				Transform: core.Transform{TranslateX: core.Points(v.x), TranslateY: core.Points(v.y)}}
		},
		Draw: func(d *core.Drawing, _ core.Size) {
			v := paint.Get()
			if v.label == "" || v.width <= 0 || v.height <= 0 {
				return
			}
			d.SetFillColor(v.bg)
			fill(d, 0, 0, v.width, v.height)
			clip(d, 1, 0, v.width-2, v.height)
			d.SetFillColor(v.fg).SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignCenter)
			text(d, v.label, v.width/2, v.height/2)
			d.Restore()
		},
	}
}

```

## File: go.mod
```mod
module github.com/shenjing023/KLineChart-nsgo

go 1.27.5

require github.com/nsgo-dev/nsgo v0.7.0

require (
	github.com/clipperhouse/displaywidth v0.11.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/gdamore/encoding v1.0.1 // indirect
	github.com/gdamore/tcell/v3 v3.6.0 // indirect
	github.com/lucasb-eyer/go-colorful v1.4.1 // indirect
	github.com/makiuchi-d/gozxing v0.1.1 // indirect
	golang.org/x/image v0.49.0 // indirect
	golang.org/x/net v0.64.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/term v0.49.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	golang.org/x/xerrors v0.0.0-20240903120638-7835f813f4da // indirect
)

```

## File: history.go
```go
package klinechart

import "errors"

// ErrHistoryRequest indicates a finished, cancelled, or stale request.
var ErrHistoryRequest = errors.New("historical page request is no longer current")

// ErrHistoryPage indicates a non-terminal response that made no progress.
var ErrHistoryPage = errors.New("an empty historical page must be final")

// HistoryRequest is a token for one page older than EarliestTime (Unix ms).
// The host may do blocking work in another goroutine, then use Scope.Post
// to apply the response. IDs are scoped to a single Chart.
type HistoryRequest struct {
	RequestID     uint64
	Series        Series
	Generation    uint64
	EarliestTime  int64
	RemainingLeft int
}
type historyState struct {
	handler   func(HistoryRequest)
	threshold int
	serial    uint64
	inFlight  HistoryRequest
	exhausted bool
}

func (c *Chart) resetHistory() {
	c.history.inFlight = HistoryRequest{}
	c.history.exhausted = false
}

// SetHistoryHandler opts into single-flight history pagination. Positive
// triggerBars enables automatic requests from gestures within that many real
// bars of the left edge. Nonpositive triggerBars permits only RequestHistory.
// Replacing or disabling the handler cancels outstanding request tokens.
func (c *Chart) SetHistoryHandler(triggerBars int, fn func(HistoryRequest)) {
	c.resetHistory()
	c.history.handler, c.history.threshold = fn, max(triggerBars, 0)
}

// RequestHistory requests a page explicitly (e.g. a host toolbar button).
// It returns false if there is no provider, no loaded series, a page already
// in progress, or the provider has reported the beginning of history.
func (c *Chart) RequestHistory() bool { return c.requestHistory(false) }

func (c *Chart) requestHistory(auto bool) bool {
	h := &c.history
	if h.handler == nil || h.inFlight.RequestID != 0 || h.exhausted ||
		c.generation == 0 || c.data.Len() == 0 {
		return false
	}
	r := c.VisibleRange()
	if auto && (h.threshold == 0 || r.From == r.To || r.From > h.threshold) {
		return false
	}
	h.serial++
	if h.serial == 0 {
		h.serial++
	}
	req := HistoryRequest{h.serial, c.series, c.generation, c.data.Bar(0).Timestamp, r.From}
	h.inFlight = req
	c.scope.Post(func() {
		if c.currentHistory(req.RequestID) {
			c.history.handler(req)
		}
	})
	return true
}

func (c *Chart) currentHistory(id uint64) bool {
	h := &c.history
	return id != 0 && h.inFlight.RequestID == id && h.inFlight.Generation == c.generation &&
		h.handler != nil && c.data.Len() > 0 && c.data.Bar(0).Timestamp == h.inFlight.EarliestTime
}

// ApplyHistoryPage validates the request before any store change, preserving
// the accepted page and lifecycle in one graph batch. An empty page ending
// pagination is valid; a non-empty terminal page is also supported.
func (c *Chart) ApplyHistoryPage(requestID uint64, bars []Bar, hasMore bool) error {
	if !c.currentHistory(requestID) {
		return ErrHistoryRequest
	}
	req := c.history.inFlight
	var err error
	c.scope.Batch(func() {
		if len(bars) == 0 && hasMore {
			err = ErrHistoryPage
		} else {
			err = c.PrependSeries(req.Generation, bars)
		}
		c.history.inFlight = HistoryRequest{}
		if err == nil {
			c.history.exhausted = !hasMore
		}
	})
	return err
}

// FailHistory cancels this request without scheduling a new request. A
// subsequent deliberate user gesture or RequestHistory may retry.
func (c *Chart) FailHistory(requestID uint64) bool {
	if !c.currentHistory(requestID) {
		return false
	}
	c.history.inFlight = HistoryRequest{}
	return true
}

```

## File: indicator.go
```go
package klinechart

import (
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

var ErrIndicator = errors.New("invalid, duplicate, or unknown indicator")

// IndicatorInput exposes the current bar, a bounded lookback, and the
// previous row's optional calculation state. It is valid only during Calculate.
type IndicatorInput = chartcore.IndicatorInput

// PlotKind defines how to render an output series.
type PlotKind string

const (
	PlotLine      PlotKind = "line"
	PlotHistogram PlotKind = "histogram"
)

// IndicatorPlot describes one value emitted by a definition, in order.
// NegativeColor is optional and applies only to histograms below zero.
type IndicatorPlot struct {
	Name                 string
	Kind                 PlotKind
	Color, NegativeColor core.Color
}

// IndicatorDefinition describes a deterministic, reusable indicator. Calculate
// runs synchronously on the chart thread and must not reenter the chart, retain
// arguments, or rely on external mutable state. NaN is an absent value.
// With StateSize=0 the result must depend only on the provided lookback.
type IndicatorDefinition struct {
	Name      string
	Plots     []IndicatorPlot
	Lookback  int
	StateSize int
	Calculate func(input IndicatorInput, values, nextState []float64)
}

type indicatorInstance struct {
	id     string
	pane   PaneID
	def    IndicatorDefinition
	series *chartcore.IndicatorSeries
}

func validID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

func validLabel(s string) bool {
	return len(s) <= 80 && strings.TrimSpace(s) != "" && !strings.ContainsAny(s, "\r\n\x00")
}

// RegisterIndicator adds a definition to this chart's isolated registry.
func (c *Chart) RegisterIndicator(id string, def IndicatorDefinition) error {
	if !validID(id) || !validLabel(def.Name) || def.Calculate == nil || len(def.Plots) == 0 || len(def.Plots) > 8 ||
		def.Lookback < 1 || def.Lookback > 10_000 || def.StateSize < 0 || def.StateSize > 16 {
		return ErrIndicator
	}
	if _, exists := c.registry[id]; exists {
		return ErrIndicator
	}
	for _, p := range def.Plots {
		if !validLabel(p.Name) || (p.Kind != PlotLine && p.Kind != PlotHistogram) {
			return ErrIndicator
		}
	}
	def.Plots = slices.Clone(def.Plots)
	c.registry[id] = def
	return nil
}

// AddIndicator begins rendering a registered definition in an existing pane.
// instanceID identifies this installation independently of definitionID.
func (c *Chart) AddIndicator(instanceID, definitionID string, pane PaneID) error {
	def, ok := c.registry[definitionID]
	if !ok || !validID(instanceID) || c.indicator(instanceID) != nil || len(c.indicators) >= 16 || !c.hasPane(pane) {
		return ErrIndicator
	}
	series := chartcore.NewIndicatorSeries(len(def.Plots), def.StateSize, def.Lookback, def.Calculate)
	series.Reset(&c.data)
	c.indicators = append(c.indicators, indicatorInstance{instanceID, pane, def, series})
	c.invalidate()
	return nil
}

// RemoveIndicator removes an instance without removing its definition or pane.
func (c *Chart) RemoveIndicator(id string) bool {
	for i, instance := range c.indicators {
		if instance.id == id {
			c.indicators = slices.Delete(c.indicators, i, i+1)
			c.invalidate()
			return true
		}
	}
	return false
}

func (c *Chart) indicator(id string) *indicatorInstance {
	for i := range c.indicators {
		if c.indicators[i].id == id {
			return &c.indicators[i]
		}
	}
	return nil
}

// IndicatorValue reads a cached value for an exact bar timestamp.
// Unknown rows, instances, outputs or warm-up values return false.
func (c *Chart) IndicatorValue(instanceID string, timestamp int64, output int) (float64, bool) {
	c.revision.Get()
	c.dataRevision.Get()
	i, exists := c.data.Index(timestamp)
	instance := c.indicator(instanceID)
	if !exists || instance == nil || output < 0 || output >= len(instance.def.Plots) {
		return 0, false
	}
	v := instance.series.Value(i, output)
	if !chartcore.Finite(v) {
		return 0, false
	}
	return v, true
}

func macdDefinition() IndicatorDefinition {
	return IndicatorDefinition{
		Name: "MACD (12,26,9)", Lookback: 1, StateSize: 4,
		Plots: []IndicatorPlot{
			{Name: "DIF", Kind: PlotLine, Color: core.RGBA(0xf4bb67, 1)},
			{Name: "DEA", Kind: PlotLine, Color: core.RGBA(0x73b7fa, 1)},
			{Name: "MACD", Kind: PlotHistogram, Color: core.RGBA(0xf47578, .8), NegativeColor: core.RGBA(0x38bc95, .8)},
		},
		Calculate: func(in IndicatorInput, values, state []float64) {
			close := in.Current().Close
			fast, slow, signal, count := in.PreviousState(0), in.PreviousState(1), in.PreviousState(2), in.PreviousState(3)
			if math.IsNaN(count) {
				fast, slow, signal, count = close, close, 0, 0
			}
			fast += (close - fast) * (2.0 / 13)
			slow += (close - slow) * (2.0 / 27)
			diff := fast - slow
			signal += (diff - signal) * (2.0 / 10)
			state[0], state[1], state[2], state[3] = fast, slow, signal, min(34, count+1)
			if count >= 25 {
				values[0] = diff
			}
			if count >= 33 {
				values[1], values[2] = signal, 2*(diff-signal)
			}
		},
	}
}

```

## File: last_price.go
```go
package klinechart

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

type lastPriceInk struct {
	width float64
	color core.Color
}

type lastPriceFrame struct {
	y     float64
	ink   lastPriceInk
	value displayBadge
}

// SetLastPriceLineVisible enables a trailing quote line and right-axis badge.
// It is off by default for embedded charts and never expands the price range.
func (c *Chart) SetLastPriceLineVisible(visible bool) { c.lastPriceEnabled.Set(visible) }

// LastPriceLineVisible reports whether the latest quote display is enabled.
func (c *Chart) LastPriceLineVisible() bool { return c.lastPriceEnabled.Get() }

func (c *Chart) makeLastPrice() lastPriceFrame {
	if !c.lastPriceEnabled.Get() {
		return lastPriceFrame{}
	}
	// An offscreen tick deliberately does not invalidate the retained plot.
	c.dataRevision.Get()
	c.appearance.Get()
	f := c.displayFrame()
	n := c.data.Len()
	if n == 0 || f.geometry.Width <= 0 {
		return lastPriceFrame{}
	}
	w := c.window.Width()
	axis, scale, ok := f.axis(PricePane)
	last := c.data.Bar(n - 1).Close
	if !ok || w <= 0 || last < scale.Low || last > scale.High {
		return lastPriceFrame{}
	}
	y := scale.Y(last, axis.Top, axis.Bottom)
	if !chartcore.Finite(y) {
		return lastPriceFrame{}
	}
	ink := c.theme.Unchanged
	if n > 1 {
		prior := c.data.Bar(n - 2).Close
		if last > prior {
			ink = c.theme.Rising
		} else if last < prior {
			ink = c.theme.Falling
		}
	}
	return lastPriceFrame{y, lastPriceInk{w, ink}, c.rightBadge(w, axis, y, c.axisPriceLabel(scale, last), ink, c.theme.Background)}
}

func (c *Chart) makeLastPriceBadge() displayBadge {
	p := c.lastPrice.Get().value
	if p.paint.label == "" {
		return p
	}
	h := c.cursorValueBadge.Get()
	if h.paint.label != "" && h.y < p.y+p.paint.height && p.y < h.y+h.paint.height {
		return displayBadge{}
	}
	return p
}

type lastPriceGeom struct {
	y, width float64
}

func (c *Chart) lastPriceLayer(id string) core.Node {
	const strip = 3.0
	geom := core.NewMemo(c.scope, func() lastPriceGeom {
		f := c.lastPrice.Get()
		return lastPriceGeom{f.y, f.ink.width}
	})
	ink := core.NewMemo(c.scope, func() lastPriceInk { return c.lastPrice.Get().ink })
	return core.Canvas{TestID: id,
		StyleFunc: func() core.Style {
			f := geom.Get()
			height := core.Points(0)
			if f.width > 0 {
				height = strip
			}
			return core.Style{PointerEvents: core.PointerEventsNone, Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0),
				Width: core.Pt(core.Points(f.width)), Height: core.Pt(height),
				Transform: core.Transform{TranslateY: core.Points(f.y - strip/2)}}
		},
		Draw: func(d *core.Drawing, _ core.Size) {
			f := ink.Get()
			if f.width > 0 {
				d.SetLineWidth(1).SetStrokeColor(f.color).SetLineDash(4, 3)
				line(d, 0, strip/2, f.width, strip/2)
			}
		},
	}
}

```

## File: legends.go
```go
package klinechart

import (
	"strconv"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

const legendRowHeight = 15.0

type legendToken struct {
	text string
	ink  core.Color
}
type legendRow struct {
	tokens [12]legendToken
	count  int
}

func (r *legendRow) add(text string, ink core.Color) {
	if r.count < len(r.tokens) {
		r.tokens[r.count] = legendToken{text, ink}
		r.count++
	}
}

type legendPaint struct {
	width, height float64
	bg            core.Color
	rows          [2]legendRow
}
type legendGeom struct {
	y, width, height float64
}
type legendDisplay struct {
	y     float64
	paint legendPaint
}

// SetPaneLegendsVisible replaces static legend labels and the floating
// indicator readout with bounded per-pane values. The OHLC tooltip remains.
func (c *Chart) SetPaneLegendsVisible(visible bool) { c.legendsEnabled.Set(visible) }

// PaneLegendsVisible reports whether dynamic per-pane value legends are shown.
func (c *Chart) PaneLegendsVisible() bool { return c.paneLegendsVisible() }

func (c *Chart) makeLegend(slot int, g chartcore.Geometry) legendDisplay {
	if g.Width < 26 {
		return legendDisplay{}
	}
	pane := PricePane
	if slot == 1 {
		pane = VolumePane
	}
	if slot >= 2 {
		if slot-2 >= len(g.Extra) {
			return legendDisplay{}
		}
		pane = PaneID(g.Extra[slot-2].ID)
	}
	bounds, ok := g.Bounds(string(pane))
	if !ok || bounds.Bottom-bounds.Top < legendRowHeight {
		return legendDisplay{}
	}

	c.appearance.Get()
	c.plotRevision.Get()
	i := c.legendIndex.Get()
	n := c.data.Len()
	if i < 0 || i >= n {
		return legendDisplay{}
	}
	if i == n-1 {
		c.dataRevision.Get()
	}

	t := c.theme
	out := legendDisplay{bounds.Top + 1, legendPaint{height: legendRowHeight, bg: t.Background}}
	first, second := &out.paint.rows[0], &out.paint.rows[1]
	row := first
	bar := c.data.Bar(i)
	switch pane {
	case PricePane:
		out.y = 5
		out.paint.height = legendRowHeight * 2
		if g.Width >= 180 {
			first.add("O "+c.price(bar.Open), t.Text)
			first.add("H "+c.price(bar.High), t.Text)
			first.add("L "+c.price(bar.Low), t.Text)
		}
		ink := t.Unchanged
		if i > 0 {
			prev := c.data.Bar(i - 1).Close
			if bar.Close > prev {
				ink = t.Rising
			} else if bar.Close < prev {
				ink = t.Falling
			}
		}
		first.add("C "+c.price(bar.Close), ink)
		if g.Width >= 180 {
			first.add("VOL "+briefVolume(bar.Volume), t.Text)
		}
		if !c.hideDefaultAverages {
			for k, value := range c.data.Average(i) {
				label := "—"
				if chartcore.Finite(value) {
					label = c.price(value)
				}
				second.add(averageLabels[k]+" "+label, t.Average[k])
			}
		}
		row = second
	case VolumePane:
		first.add("VOL "+briefVolume(bar.Volume), t.Text)
	default:
		for _, p := range c.panes {
			if p.ID == pane {
				first.add(p.Label, t.Text)
				break
			}
		}
	}
	for _, in := range c.indicators {
		if in.pane != pane {
			continue
		}
		for k, plot := range in.def.Plots {
			if row.count >= len(row.tokens) {
				break
			}
			label := "—"
			v := in.series.Value(i, k)
			if chartcore.Finite(v) {
				label = shortNumber(v)
			}
			ink := plot.Color
			if v < 0 && plot.NegativeColor != 0 {
				ink = plot.NegativeColor
			}
			if ink == 0 {
				ink = t.Text
			}
			row.add(plot.Name+" "+label, ink)
		}
	}
	if pane == PricePane && second.count == 0 {
		out.paint.height = legendRowHeight
	}
	// Pick a stable width cap per pane configuration so text updates do not
	// resize the canvas or re-trigger StyleFunc while minimizing raster area.
	maxW := 340.0
	switch pane {
	case PricePane:
		maxW = 380.0
		if first.count > 5 || second.count > 3 {
			maxW = 760.0
		}
	case VolumePane:
		maxW = 120.0
		if first.count > 1 {
			maxW = 440.0
		}
		if first.count > 5 {
			maxW = 760.0
		}
	default:
		if first.count > 4 {
			maxW = 760.0
		}
	}
	out.paint.width = min(g.Width, maxW)
	return out
}

func (c *Chart) legendLayer(id string) core.Node {
	absolute := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Width: core.Pct(100), Height: core.Pct(100)}
	slotCount := core.NewMemo(c.scope, func() int {
		if !c.legendsEnabled.Get() {
			return 0
		}
		c.plotRevision.Get()
		g := c.geometry(c.bounds)
		if g.Width <= 0 {
			return 0
		}
		return len(g.Extra) + 2
	})
	return core.Dynamic(func(sc *core.Scope) core.Node {
		count := slotCount.Get()
		if count == 0 {
			return nil
		}
		children := make([]core.Node, 0, count)
		for slot := range count {
			s := slot
			name := strconv.Itoa(s - 2)
			if s == 0 {
				name = "price"
			} else if s == 1 {
				name = "volume"
			}
			m := core.NewMemo(sc, func() legendDisplay {
				c.plotRevision.Get()
				g := c.geometry(c.bounds)
				return c.makeLegend(s, g)
			})
			geom := core.NewMemo(sc, func() legendGeom {
				d := m.Get()
				return legendGeom{d.y, d.paint.width, d.paint.height}
			})
			paint := core.NewMemo(sc, func() legendPaint { return m.Get().paint })
			children = append(children, core.Canvas{TestID: id + "-" + name,
				StyleFunc: func() core.Style {
					d := geom.Get()
					return core.Style{PointerEvents: core.PointerEventsNone, Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0),
						Width: core.Pt(core.Points(d.width)), Height: core.Pt(core.Points(d.height)),
						Transform: core.Transform{TranslateY: core.Points(d.y)}}
				},
				Draw: func(d *core.Drawing, _ core.Size) { drawLegend(d, paint.Get()) },
			})
		}
		return core.View{PointerEvents: core.PointerEventsNone, Style: absolute, Children: children}
	})
}

func drawLegend(d *core.Drawing, p legendPaint) {
	if p.width <= 0 || p.height <= 0 {
		return
	}
	clip(d, 0, 0, p.width, p.height)
	d.SetTextAlign(core.TextAlignStart).SetTextBaseline(core.BaselineMiddle)
	for y, row := range p.rows {
		if row.count == 0 {
			continue
		}
		var xs [len(row.tokens)]float64
		var drawn int
		ellipsis := false
		x, top := 7.0, float64(y)*legendRowHeight
		endX := x
		for i, seg := range row.tokens[:row.count] {
			w := float64(d.MeasureText(seg.text, smallFont))
			if x+w+6 > p.width {
				if i == 0 && p.width > 28 {
					xs[0] = x
					drawn = 1
					endX = p.width
				} else if x+13 <= p.width {
					ellipsis = true
					endX = x + 12
				}
				break
			}
			xs[i] = x
			drawn = i + 1
			endX = x + w + 5
			x += w + 9
		}
		if drawn == 0 && !ellipsis {
			continue
		}
		d.SetFillColor(p.bg)
		fill(d, 5, top, endX-5, legendRowHeight)
		midY := top + legendRowHeight/2
		for i := range drawn {
			d.SetFillColor(row.tokens[i].ink)
			text(d, row.tokens[i].text, xs[i], midY)
		}
		if ellipsis {
			d.SetFillColor(row.tokens[drawn].ink)
			text(d, "…", x, midY)
		}
	}
	d.Restore()
}

func (c *Chart) paneLegendsVisible() bool {
	// A renderer-only test/benchmark can construct a Chart without signals.
	return c.legendsEnabled != nil && c.legendsEnabled.Get()
}

```

## File: overlays.go
```go
package klinechart

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

var ErrDrawing = errors.New("invalid, duplicate, or unknown drawing")

// PlotPoint is a screen position in logical points relative to the chart.
type PlotPoint struct{ X, Y float64 }

// DataPoint is a persistent chart anchor. Timestamp is an exact bar opening
// in Unix milliseconds, not a nearest-date search or a serialized screen X.
type DataPoint struct {
	Pane      PaneID  `json:"pane"`
	Timestamp int64   `json:"timestamp"`
	Value     float64 `json:"value"`
}

// DrawingKind is the geometry of a chart drawing.
type DrawingKind string

const (
	HorizontalLine       DrawingKind = "horizontal-line"
	TrendLine            DrawingKind = "trend-line"
	VerticalLine         DrawingKind = "vertical-line"
	Rectangle            DrawingKind = "rectangle"
	FibonacciRetracement DrawingKind = "fibonacci-retracement"
	StraightLine         DrawingKind = "straight-line"
	RayLine              DrawingKind = "ray-line"
)

// Drawing describes one annotation. A horizontal line has a Start only;
// a trend line needs Start and End in the same pane.
type Drawing struct {
	ID    string      `json:"id"`
	Kind  DrawingKind `json:"kind"`
	Start DataPoint   `json:"start"`
	End   *DataPoint  `json:"end,omitempty"`
}

// DrawingDocument is a JSON-compatible, versioned document for one series.
// Save it through the host; the chart never writes to disk itself.
type DrawingDocument struct {
	Version  int       `json:"version"`
	Series   Series    `json:"series"`
	Drawings []Drawing `json:"drawings"`
}

func (k DrawingKind) twoPoints() bool {
	switch k {
	case TrendLine, Rectangle, FibonacciRetracement, StraightLine, RayLine:
		return true
	}
	return false
}
func (k DrawingKind) valid() bool { return k == VerticalLine || k == HorizontalLine || k.twoPoints() }

type drawingState struct {
	revision *core.Signal[uint64]
	seq      uint64
	items    []Drawing
	selected string
	tool     DrawingKind
	start    *DataPoint
	draft    *DataPoint
	drag     *drawingDrag
}

type drawingDrag struct {
	orig   Drawing
	start  PlotPoint
	handle int
	active bool
}

func (s *drawingState) touch() { s.revision.Update(func(i uint64) uint64 { return i + 1 }) }

func (s *drawingState) cancel() {
	s.tool, s.start, s.draft, s.drag = "", nil, nil, nil
	s.selected = ""
	s.touch()
}
func (s *drawingState) replace(items []Drawing) {
	s.items = items
	s.cancel()
}

func cloneDrawing(d Drawing) Drawing {
	if d.End != nil {
		e := *d.End
		d.End = &e
	}
	return d
}

func (c *Chart) overlayUsesPane(id PaneID) bool {
	if c.drawing.start != nil && c.drawing.start.Pane == id {
		return true
	}
	return slices.ContainsFunc(c.drawing.items, func(d Drawing) bool { return d.Start.Pane == id })
}

func (c *Chart) validatesDrawing(d Drawing) bool {
	validPoint := func(p DataPoint) bool {
		return c.hasPane(p.Pane) && chartcore.Finite(p.Value) && math.Abs(p.Value) <= 1e200
	}
	if !validID(d.ID) || !validPoint(d.Start) {
		return false
	}
	switch d.Kind {
	case HorizontalLine, VerticalLine:
		return d.End == nil
	case TrendLine, Rectangle, FibonacciRetracement, StraightLine, RayLine:
		return d.End != nil && validPoint(*d.End) && d.Start.Pane == d.End.Pane && d.Start != *d.End
	}
	return false
}

func (c *Chart) drawingIndex(id string) int {
	return slices.IndexFunc(c.drawing.items, func(d Drawing) bool { return d.ID == id })
}

// AddDrawing adds data-coordinate geometry. Missing timestamps are allowed;
// time-based drawings need loaded anchor bars; a horizontal line needs
// only its pane and value when the chart has data.
func (c *Chart) AddDrawing(d Drawing) error {
	if !c.validatesDrawing(d) || c.drawingIndex(d.ID) >= 0 || len(c.drawing.items) >= 512 {
		return ErrDrawing
	}
	c.drawing.items = append(c.drawing.items, cloneDrawing(d))
	c.drawing.touch()
	return nil
}

// RemoveDrawing deletes an annotation by ID.
func (c *Chart) RemoveDrawing(id string) bool {
	i := c.drawingIndex(id)
	if i < 0 {
		return false
	}
	c.drawing.items = slices.Delete(c.drawing.items, i, i+1)
	if c.drawing.selected == id {
		c.drawing.selected = ""
	}
	if c.drawing.drag != nil && c.drawing.drag.orig.ID == id {
		c.drawing.drag = nil
	}
	c.drawing.touch()
	return true
}

// SnapshotDrawings returns a caller-owned copy suitable for JSON encoding.
func (c *Chart) SnapshotDrawings() DrawingDocument {
	c.drawing.revision.Get()
	doc := DrawingDocument{Version: 1, Series: c.series, Drawings: make([]Drawing, 0, len(c.drawing.items))}
	for _, d := range c.drawing.items {
		doc.Drawings = append(doc.Drawings, cloneDrawing(d))
	}
	return doc
}

// RestoreDrawings validates and atomically replaces the drawing list.
// A named series must match exactly; time-based anchors remain dormant
// until their timestamps are loaded.
func (c *Chart) RestoreDrawings(doc DrawingDocument) error {
	if doc.Version != 1 || doc.Series != c.series || len(doc.Drawings) > 512 {
		return ErrDrawing
	}
	result := make([]Drawing, 0, len(doc.Drawings))
	seen := make(map[string]struct{}, len(doc.Drawings))
	for _, d := range doc.Drawings {
		if _, duplicate := seen[d.ID]; duplicate || !c.validatesDrawing(d) {
			return ErrDrawing
		}
		seen[d.ID] = struct{}{}
		result = append(result, cloneDrawing(d))
	}
	c.drawing.replace(result)
	return nil
}

// BeginDrawing arms a tool. Click one bar in a pane for a horizontal line,
// or click two distinct points in the same pane for a trend line.
func (c *Chart) BeginDrawing(kind DrawingKind) error {
	if !kind.valid() {
		return ErrDrawing
	}
	c.drawing.cancel()
	c.drawing.tool = kind
	return nil
}

// CancelDrawing cancels the active tool and clears selection. If a drawing is
// being dragged, it restores the drawing to where the drag began.
func (c *Chart) CancelDrawing() bool {
	s := &c.drawing
	if s.tool == "" && s.selected == "" && s.drag == nil {
		return false
	}
	if s.drag != nil && s.drag.active {
		if i := c.drawingIndex(s.drag.orig.ID); i >= 0 {
			s.items[i] = s.drag.orig
		}
	}
	s.cancel()
	return true
}

// SelectedDrawing returns the currently selected drawing's ID, or "".
func (c *Chart) SelectedDrawing() string { c.drawing.revision.Get(); return c.drawing.selected }

// DeleteSelectedDrawing deletes the selected drawing, if any.
func (c *Chart) DeleteSelectedDrawing() bool { return c.RemoveDrawing(c.drawing.selected) }

func plotPoint(p core.Point) PlotPoint { return PlotPoint{float64(p.X), float64(p.Y)} }

type coordinateFrame struct {
	geometry chartcore.Geometry
	price    chartcore.PriceScale
	volume   float64
	scales   map[PaneID]chartcore.PriceScale
}

func (c *Chart) coordinateFrameFor(size core.Size) coordinateFrame {
	g := c.geometry(size)
	if tile := c.slide.Get(); tile != nil {
		return coordinateFrame{g, tile.price, tile.volume, tile.panes}
	}
	p, v, s := c.paneScales(g, g.Time.Visible())
	return coordinateFrame{g, p, v, s}
}

func (f coordinateFrame) axis(id PaneID) (chartcore.PaneBounds, chartcore.PriceScale, bool) {
	p, ok := f.geometry.Bounds(string(id))
	return p, scaleForPane(id, f.price, f.volume, f.scales), ok
}

func (c *Chart) dataAt(f coordinateFrame, p PlotPoint) (DataPoint, bool) {
	i, ok := f.geometry.Time.Pick(p.X)
	pane := PaneID(f.geometry.Pane(p.Y))
	axis, scale, visible := f.axis(pane)
	if !ok || !visible {
		return DataPoint{}, false
	}
	return DataPoint{Pane: pane, Timestamp: c.data.Bar(i).Timestamp, Value: scale.ValueAt(p.Y, axis.Top, axis.Bottom)}, true
}

// ScreenToData returns the real bar and pane at a logical point. Gaps, axes
// and leading whitespace are not data. X is quantized to the bar's timestamp.
func (c *Chart) ScreenToData(p PlotPoint) (DataPoint, bool) {
	c.revision.Get()
	c.tailRevision.Get()
	return c.dataAt(c.coordinateFrameFor(c.bounds), p)
}

func (c *Chart) screenAt(f coordinateFrame, p DataPoint) (PlotPoint, bool) {
	i, ok := c.data.Index(p.Timestamp)
	axis, scale, visible := f.axis(p.Pane)
	if !ok || !visible || !chartcore.Finite(p.Value) {
		return PlotPoint{}, false
	}
	y := scale.Y(p.Value, axis.Top, axis.Bottom)
	return PlotPoint{f.geometry.Time.Center(i), y}, chartcore.Finite(y)
}

// DataToScreen resolves an exact loaded timestamp and its pane. It may return
// an offscreen position; the flag describes convertibility, not visibility.
func (c *Chart) DataToScreen(p DataPoint) (PlotPoint, bool) {
	c.revision.Get()
	c.tailRevision.Get()
	return c.screenAt(c.coordinateFrameFor(c.bounds), p)
}

func (c *Chart) previewOverlay(p PlotPoint) {
	if c.drawing.start == nil {
		return
	}
	s := &c.drawing
	next, ok := c.ScreenToData(p)
	if !ok || next.Pane != s.start.Pane {
		if s.draft != nil {
			s.draft = nil
			s.touch()
		}
		return
	}
	if s.draft == nil || *s.draft != next {
		s.draft = &next
		s.touch()
	}
}

func (c *Chart) pressOverlay(p PlotPoint) {
	s := &c.drawing
	s.drag = nil
	if s.tool != "" {
		anchor, ok := c.ScreenToData(p)
		if !ok || (s.start != nil && s.start.Pane != anchor.Pane) {
			return
		}
		if s.tool.twoPoints() && s.start == nil {
			s.start = &anchor
			s.touch()
			return
		}
		if s.start != nil && *s.start == anchor {
			return
		}
		var id string
		for {
			s.seq++
			id = fmt.Sprintf("drawing-%d", s.seq)
			if c.drawingIndex(id) < 0 {
				break
			}
		}
		d := Drawing{ID: id, Kind: s.tool, Start: anchor}
		if s.tool.twoPoints() {
			d.Start = *s.start
			d.End = &anchor
		}
		if c.AddDrawing(d) != nil {
			return
		}
		s.tool, s.start, s.draft = "", nil, nil
		s.selected = id
		s.touch()
		return
	}
	i, _ := c.hitDrawing(p)
	id := ""
	if i >= 0 {
		id = s.items[i].ID
	}
	if id != s.selected {
		s.selected = id
		s.touch()
	}
}

func (c *Chart) prepareDrawingDrag(p PlotPoint) {
	s := &c.drawing
	s.drag = nil
	if s.tool != "" {
		return
	}
	i, h := c.hitDrawing(p)
	if i >= 0 {
		s.drag = &drawingDrag{orig: cloneDrawing(s.items[i]), start: p, handle: h}
	}
}

func (c *Chart) dragDrawing(e core.PanEvent) bool {
	s := &c.drawing
	if s.tool != "" {
		// The view suppresses a press after pan activation. Drop only the
		// pointer preview; the tool and its first data anchor survive.
		if e.Phase == core.GestureBegan && s.draft != nil {
			s.draft = nil
			s.touch()
		}
		return false
	}
	p := plotPoint(e.Position)
	if e.Phase == core.GestureBegan && s.drag == nil {
		c.prepareDrawingDrag(PlotPoint{p.X - float64(e.Translation.X), p.Y - float64(e.Translation.Y)})
	}
	d := s.drag
	if d == nil {
		return false
	}
	switch e.Phase {
	case core.GestureBegan:
		d.active = true
		s.selected = d.orig.ID
		s.touch()
	case core.GestureCancelled:
		if d.active {
			if i := c.drawingIndex(d.orig.ID); i >= 0 {
				s.items[i] = d.orig
			}
			s.touch()
		}
		s.drag = nil
		return true
	case core.GestureEnded:
		defer func() { s.drag = nil }()
	}
	if !d.active {
		return false
	}
	f := c.coordinateFrameFor(c.bounds)
	axis, scale, ok := f.axis(d.orig.Start.Pane)
	if !ok {
		return true
	}
	result := cloneDrawing(d.orig)
	if d.orig.Kind == HorizontalLine {
		y := min(axis.Bottom, max(axis.Top, p.Y))
		result.Start.Value = scale.ValueAt(y, axis.Top, axis.Bottom)
	} else if d.orig.Kind == VerticalLine {
		i, ok := f.geometry.Time.Pick(p.X)
		if ok {
			result.Start.Timestamp = c.data.Bar(i).Timestamp
		}
	} else if d.handle != 0 {
		if a, ok := c.dataAt(f, PlotPoint{p.X, min(axis.Bottom-1e-6, max(axis.Top, p.Y))}); ok && a.Pane == d.orig.Start.Pane {
			if d.handle == 1 {
				result.Start = a
			} else {
				result.End = &a
			}
		}
	} else {
		first, ok := c.data.Index(d.orig.Start.Timestamp)
		second, ok2 := c.data.Index(d.orig.End.Timestamp)
		if !ok || !ok2 {
			return true
		}
		dx := int(math.Round((p.X - d.start.X) / f.geometry.Time.Space()))
		dx = max(-min(first, second), min(c.data.Len()-1-max(first, second), dx))
		shiftY := p.Y - d.start.Y
		result.Start.Timestamp = c.data.Bar(first + dx).Timestamp
		result.End.Timestamp = c.data.Bar(second + dx).Timestamp
		result.Start.Value = scale.ValueAt(scale.Y(d.orig.Start.Value, axis.Top, axis.Bottom)+shiftY, axis.Top, axis.Bottom)
		result.End.Value = scale.ValueAt(scale.Y(d.orig.End.Value, axis.Top, axis.Bottom)+shiftY, axis.Top, axis.Bottom)
	}
	if i := c.drawingIndex(d.orig.ID); i >= 0 && c.validatesDrawing(result) {
		s.items[i] = result
		s.touch()
	}
	return true
}

```

## File: pan_test.go
```go
package klinechart

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

func TestViewportPanRetainsGlyphsAndTimeRuler(t *testing.T) {
	bars := historyBars(2000)
	// A volume extreme at the edge must not shrink and inflate the visible
	// range as the pointer crosses it during one gesture.
	bars[len(bars)-1].Volume = 1e7
	for i := range bars {
		if i < len(bars)-1 {
			bars[i].Volume = 10000
		}
		bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close = 20, 24, 16, 21
	}
	app, c := withChart(t, bars)
	var slab *panSlab
	app.Post(func() {
		c.ZoomAt(250, 1)
		c.pointerPan(-12)
		slab = c.slide.Get()
		if slab == nil || slab.volume != 1e7 {
			t.Errorf("first slab didn't retain volume extrema: %v", slab)
		}
	})
	app.Settle()
	glyphs, axes := app.Find("id:klinechart-pan").Drawing, app.Find("id:klinechart-plot").Drawing
	if glyphs == nil || len(glyphs.Ops) < 100 || axes == nil {
		t.Fatal("missing retained UI canvas recording")
	}
	if len(app.Query("id:klinechart-tail")) != 0 {
		t.Error("live tail still visible underneath slide")
	}
	app.Post(func() {
		c.pointerPan(-15)
		if c.slide.Get() != slab {
			t.Error("nearby pan rebuilt slab")
		}
		g := c.geometry(c.bounds)
		if slab == nil {
			return
		}
		i := g.Time.Visible().To - 4
		global := g.Time.Center(i)
		local := slab.geometry.Time.Center(i) + g.Time.X(slab.first)
		if math.Abs(global-local) > 1e-7 {
			t.Errorf("glyph detached from true bar: %g vs %g", local, global)
		}
		p, ok := c.DataToScreen(DataPoint{PricePane, bars[i].Timestamp, bars[i].Close})
		if !ok || math.Abs(p.X-global) > 1e-7 {
			t.Error("persistent drawing and bar have different centers")
		}
	})
	app.Settle()
	if got := app.Find("id:klinechart-pan").Drawing; got != glyphs {
		t.Error("nearby pan re-recorded NSGo price slab")
	}
	if got := app.Find("id:klinechart-plot").Drawing; got != axes {
		t.Error("nearby pan re-recorded price axis")
	}
	labels := 0
	for _, o := range glyphs.Ops {
		if o.Text != "" {
			labels++
		}
	}
	if labels < 9 {
		t.Error("translated slab is missing data-anchored tick labels")
	}
	app.Post(func() {
		c.pointerPan(-200)
		if v := c.slide.Get(); v == nil || v == slab {
			t.Error("large pan failed to refill display")
		}
		c.finishPan()
		if c.slide.Get() != nil || c.coordinateFrameFor(c.bounds).volume != 10000 {
			t.Error("pan release didn't restore tight current scale")
		}
	})
	app.Settle()
	if got := app.Find("id:klinechart-plot").Drawing; got == axes {
		t.Error("finished pan failed to repaint price and volume")
	}
}

func TestPanSlabInvalidationOnRevisionAndScaleChanges(t *testing.T) {
	bars := historyBars(1000)
	app, c := withChart(t, bars)
	app.Post(func() {
		prep := func() {
			c.ScrollToLatest()
			c.pointerPan(-4)
			if c.slide.Get() == nil {
				t.Error("failed to prepare gesture")
			}
		}
		cleared := func(step string) {
			if c.slide.Get() != nil {
				t.Error("stale cached price data after", step)
			}
		}
		prep()
		c.SetTheme(LightTheme())
		cleared("theme")
		prep()
		c.ZoomAt(160, .5)
		cleared("zoom")
		prep()
		c.AddPane(PaneOptions{ID: "custom", Label: "Test"})
		cleared("pane")
		prep()
		b := bars[len(bars)-1]
		b.High += 1000
		if err := c.UpdateBar(b); err != nil {
			t.Error(err)
		}
		cleared("live bar in slab")
		prep()
		c.SetPriceDecimals(3)
		cleared("precision")
	})
	app.Settle()
}

func TestCursorVerticalMotionRetainsTooltipRecordingOnSameBar(t *testing.T) {
	bars := historyBars(160)
	app, c := withChart(t, bars)
	var x float64
	app.Post(func() { x = c.geometry(c.bounds).Time.Center(len(bars) - 7) })
	app.Settle()
	app.HoverAt("id:klinechart", core.Point{X: core.Points(x), Y: 118})
	base := app.Find("id:klinechart-plot").Drawing
	tooltip := app.Find("id:klinechart-cursor").Drawing
	lineX := app.Find("id:klinechart-crosshair-x").Drawing
	lineY := app.Find("id:klinechart-crosshair-y").Drawing
	if tooltip == nil || lineX == nil || lineY == nil {
		t.Fatal("missing crosshair strip")
	}
	app.HoverAt("id:klinechart", core.Point{X: core.Points(x), Y: 183})
	if app.Find("id:klinechart-plot").Drawing != base ||
		app.Find("id:klinechart-cursor").Drawing != tooltip ||
		app.Find("id:klinechart-crosshair-x").Drawing != lineX ||
		app.Find("id:klinechart-crosshair-y").Drawing != lineY {
		t.Error("vertical motion re-recorded a retained canvas")
	}
	app.HoverAt("id:klinechart", core.Point{X: core.Points(x - 25), Y: 183})
	if app.Find("id:klinechart-cursor").Drawing == tooltip {
		t.Error("moving between bars didn't repaint text")
	}
	app.Post(func() {
		c.cursor.Set(cursor{})
		if f := c.cursorFrame.Get(); f.shown {
			t.Error("cursor failed to hide")
		}
	})
	app.Settle()
}

func TestScaleReuseStillContainsVisibleData(t *testing.T) {
	old := chartcore.PriceScale{Low: 100, High: 200}
	for _, x := range []struct {
		s    chartcore.PriceScale
		want bool
	}{
		{chartcore.PriceScale{Low: 104, High: 196}, true},
		{chartcore.PriceScale{Low: 96, High: 200}, false},
		{chartcore.PriceScale{Low: 80, High: 200}, false},
		{chartcore.PriceScale{Low: 100, High: 215}, false},
	} {
		if containsScale(old, x.s) != x.want {
			t.Errorf("old %+v current %+v want %v", old, x.s, x.want)
		}
	}
}

```

## File: pan.go
```go
package klinechart

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
	"math"
	"time"
)

// panSlab retains real price, volume, and indicator glyphs at the original
// zoom and native DPI. The same snapshot is clipped and translated by NSGo,
// not regenerated for every pointer event. No cache spans a zoom, resize,
// data/style revision affecting the slab, or end of the gesture.
type panSlab struct {
	geometry   chartcore.Geometry
	first, end float64
	price      chartcore.PriceScale
	volume     float64
	panes      map[PaneID]chartcore.PriceScale
}

func containsScale(old, current chartcore.PriceScale) bool {
	return old.Mode == current.Mode && old.Base == current.Base && current.Low >= old.Low && current.High <= old.High
}

func (t *panSlab) covers(g chartcore.Geometry) bool {
	return g.Time.Space() == t.geometry.Time.Space() && g.Time.U(0) >= t.first && g.Time.U(g.Width) <= t.end
}

func (t *panSlab) reusable(g chartcore.Geometry, price chartcore.PriceScale, volume float64, panes map[PaneID]chartcore.PriceScale) bool {
	if !t.covers(g) || !containsScale(t.price, price) || volume > t.volume || len(panes) != len(t.panes) {
		return false
	}
	for id, current := range panes {
		old, ok := t.panes[id]
		if !ok || !containsScale(old, current) {
			return false
		}
	}
	return true
}

func (c *Chart) pointerPan(delta float64) {
	tile := c.slide.Get()
	var before chartcore.Geometry
	if tile == nil {
		before = c.geometry(c.bounds)
	}
	if !c.window.Pan(delta) {
		return
	}
	g := c.geometry(c.bounds)
	current := g.Time.Visible()
	// Keep a hard bound for the transient raster at high DPI. The normal
	// vector playback path is always correct beyond this budget.
	const guard = 200.0
	const maxSlabPixels = 8_000_000
	scale := max(1, float64(c.env.PixelRatio()))
	area := (g.Width + 2*guard) * float64(c.bounds.Height) * scale * scale
	if current.From == current.To || g.Width > 1750 || float64(c.bounds.Height) > 950 || area > maxSlabPixels {
		c.invalidate()
		return
	}
	p, v, axes := c.paneScales(g, current)
	if tile == nil || !tile.reusable(g, p, v, axes) {
		union := func(a, b chartcore.PriceScale) chartcore.PriceScale {
			out := a
			out.Low = min(a.Low, b.Low)
			out.High = max(a.High, b.High)
			return out
		}
		// Start with the dimensions just displayed; expand to admit entering
		// extrema without oscillating between two ranges in the same strip.
		// A refill after long travel and gesture release fit the new view.
		if tile == nil {
			oldP, oldV, oldAxes := c.paneScales(before, before.Time.Visible())
			p, v = union(p, oldP), max(v, oldV)
			for id, s := range oldAxes {
				if next, ok := axes[id]; ok {
					axes[id] = union(next, s)
				}
			}
		} else if tile.covers(g) {
			p, v = union(p, tile.price), max(v, tile.volume)
			for id, s := range tile.panes {
				if next, ok := axes[id]; ok {
					axes[id] = union(next, s)
				}
			}
		}
		origin := g.Time.U(-guard)
		end := g.Time.U(g.Width + guard)
		slab := g
		slab.Width = g.Width + 2*guard
		slab.Time = g.Time.Slice(origin, slab.Width)
		c.slide.Set(&panSlab{slab, origin, end, p, v, axes})
	}
	c.invalidateFrame()
}

func (c *Chart) finishPan() {
	if c.slide.Get() != nil {
		c.invalidate()
	}
}

func (c *Chart) panLayer(id string) core.Node {
	return core.View{PointerEvents: core.PointerEventsNone,
		StyleFunc: func() core.Style {
			c.revision.Get()
			s := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Height: core.Pct(100), Overflow: core.Hidden, Width: core.Pt(0)}
			if c.slide.Get() != nil {
				s.Width = core.Pt(core.Points(c.window.Width()))
			}
			return s
		},
		Children: []core.Node{core.Canvas{TestID: id,
			StyleFunc: func() core.Style {
				c.revision.Get()
				s := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Height: core.Pct(100), Width: core.Pt(0)}
				if slab := c.slide.Get(); slab != nil {
					g := c.window.Projection(c.window.Width())
					s.Width = core.Pt(core.Points(slab.geometry.Width))
					x := g.X(slab.first)
					if chartcore.Finite(x) {
						s.Transform = core.Transform{TranslateX: core.Points(x)}
					}
				}
				return s
			},
			Draw: func(d *core.Drawing, _ core.Size) {
				tile := c.slide.Get()
				if tile == nil {
					return
				}
				g := tile.geometry
				r := g.Time.Visible()
				c.recordPriceAndVolume(d, g, r, tile.price, tile.volume, tile.panes)
				c.slabTimeAxis(d, g, r)
				c.drawing.revision.Get()
				c.paintDrawings(d, coordinateFrame{g, tile.price, tile.volume, tile.panes})
			},
		}},
	}
}

// Project the time ruler with the cached strip: ticks are periodic in bar
// space instead of chosen from each screen's endpoints, and move with the
// candles. A native texture translation now updates all pan geometry.
func (c *Chart) slabTimeAxis(d *core.Drawing, g chartcore.Geometry, r Range) {
	if r.From >= r.To {
		return
	}
	at := g.Bottom()
	f := "01-02"
	if float64(c.data.Bar(r.To-1).Timestamp)-float64(c.data.Bar(r.From).Timestamp) < float64((60 * time.Hour).Milliseconds()) {
		f = "01-02 15:04"
	}
	step := max(1, int(math.Ceil(104/g.Time.Space())))
	d.SetTextBaseline(core.BaselineMiddle).SetStrokeColor(c.theme.Grid).SetLineWidth(1).SetFillColor(c.theme.Muted).SetTextAlign(core.TextAlignCenter)
	for i := r.From + (step-r.From%step)%step; i < r.To; i += step {
		x := g.Time.Center(i)
		line(d, x, at, x, at+4)
		text(d, c.date(c.data.Bar(i).Timestamp, f), x, at+14)
	}
}

```

## File: panes.go
```go
package klinechart

import (
	"errors"
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// PaneID identifies a pane independently of its screen position.
type PaneID string

const (
	PricePane  PaneID = "price"
	VolumePane PaneID = "volume"
)

var ErrPane = errors.New("invalid, duplicate, reserved, occupied, or unknown pane")

// PaneOptions describes a pane appended under the built-in price and volume panes.
type PaneOptions struct {
	ID     PaneID
	Label  string
	Weight float64 // Zero defaults to one.
}

func (c *Chart) hasPane(id PaneID) bool {
	return id == PricePane || id == VolumePane || slices.ContainsFunc(c.panes, func(p PaneOptions) bool { return p.ID == id })
}

// AddPane appends an independent indicator pane. A layout must have at least
// 43 points per added pane beyond a base height of 144 points to display them all.
func (c *Chart) AddPane(options PaneOptions) error {
	if options.Weight == 0 {
		options.Weight = 1
	}
	if !validID(string(options.ID)) || !validLabel(options.Label) || c.hasPane(options.ID) ||
		!chartcore.Finite(options.Weight) || options.Weight < .1 || options.Weight > 10 || len(c.panes) >= 8 {
		return ErrPane
	}
	c.panes = append(c.panes, options)
	c.invalidate()
	return nil
}

// RemovePane removes an empty custom pane, preserving all other pane IDs.
func (c *Chart) RemovePane(id PaneID) error {
	if slices.ContainsFunc(c.indicators, func(in indicatorInstance) bool { return in.pane == id }) || c.overlayUsesPane(id) {
		return ErrPane
	}
	for i, p := range c.panes {
		if p.ID == id {
			c.panes = slices.Delete(c.panes, i, i+1)
			c.clearManualScale(id)
			delete(c.collapsed, id)
			if c.maximized == id {
				c.maximized = ""
			}
			c.invalidate()
			return nil
		}
	}
	return ErrPane
}

// Panes lists the configured panes in top-to-bottom order. The returned
// slice belongs to the caller, including built-in panes.
func (c *Chart) Panes() []PaneOptions {
	c.revision.Get()
	return append([]PaneOptions{{ID: PricePane, Label: "Price"}, {ID: VolumePane, Label: "Volume"}}, c.panes...)
}

// SetHeight resizes the mounted component in logical points, preserving its X
// viewport under the same rules as a native window resize.
func (c *Chart) SetHeight(height float64) bool {
	if !chartcore.Finite(height) || height < 140 || height > 32768 || float64(c.options.Height) == height {
		return false
	}
	c.options.Height = core.Points(height)
	c.layoutRevision.Update(func(i uint64) uint64 { return i + 1 })
	return true
}

func paddedRange(low, high, precision float64) chartcore.PriceScale {
	if !chartcore.Finite(low) || !chartcore.Finite(high) {
		return chartcore.PriceScale{Low: 0, High: 1}
	}
	padding := (high - low) * .08
	if padding == 0 {
		padding = max(math.Abs(low)*.01, precision)
	}
	return chartcore.PriceScale{Low: low - padding, High: high + padding}
}

func (c *Chart) percentBaseFor(r Range) float64 {
	if c.priceScaleMode != ScalePercent {
		return 0
	}
	if tile := c.slide.Get(); tile != nil && tile.price.Mode == chartcore.ScaleModePercent && tile.price.Base > 0 {
		return tile.price.Base
	}
	if r.From < r.To && r.From >= 0 && r.From < c.data.Len() {
		if base := c.data.Bar(r.From).Close; base > 0 && chartcore.Finite(base) {
			return base
		}
	}
	return 0
}

func (c *Chart) paneScales(g chartcore.Geometry, r Range) (chartcore.PriceScale, float64, map[PaneID]chartcore.PriceScale) {
	base, volume := chartcore.VisibleScales(&c.data, r, !c.hideDefaultAverages)
	precision := math.Pow10(-c.precision)
	percentBase := c.percentBaseFor(r)
	var raw map[PaneID]chartcore.PriceScale
	if len(c.indicators) > 0 {
		raw = make(map[PaneID]chartcore.PriceScale)
		for _, in := range c.indicators {
			if _, ok := g.Bounds(string(in.pane)); !ok {
				continue
			}
			cur, ok := raw[in.pane]
			if !ok {
				cur = chartcore.PriceScale{Low: math.Inf(1), High: math.Inf(-1)}
			}
			for k, plot := range in.def.Plots {
				if plot.Kind == PlotHistogram {
					cur.Low = min(0, cur.Low)
					cur.High = max(0, cur.High)
				}
				for i := r.From; i < r.To; i++ {
					if v := in.series.Value(i, k); chartcore.Finite(v) {
						cur.Low = min(cur.Low, v)
						cur.High = max(cur.High, v)
					}
				}
			}
			raw[in.pane] = cur
		}
		if cur, ok := raw[PricePane]; ok {
			base = chartcore.PriceScale{Low: min(cur.Low, base.Low), High: max(cur.High, base.High)}
		}
		for _, p := range c.panes {
			if cur, ok := raw[p.ID]; ok {
				raw[p.ID] = paddedRange(cur.Low, cur.High, 1e-6)
			}
		}
		if cur, ok := raw[VolumePane]; ok {
			if cur.Low >= 0 {
				volume = max(volume, cur.High)
				delete(raw, VolumePane)
			} else {
				raw[VolumePane] = paddedRange(cur.Low, max(volume, cur.High), 1e-6)
			}
		}
	}
	price := paddedPriceRange(base.Low, base.High, precision, c.priceScaleMode, percentBase)
	if len(c.manualScales) > 0 {
		if ms, ok := c.manualScales[PricePane]; ok {
			price = ms
		}
		if ms, ok := c.manualScales[VolumePane]; ok {
			if ms.Low == 0 {
				volume = ms.High
				delete(raw, VolumePane)
			} else {
				if raw == nil {
					raw = make(map[PaneID]chartcore.PriceScale)
				}
				raw[VolumePane] = ms
				volume = max(1e-9, math.Abs(ms.High))
			}
		}
		for _, p := range c.panes {
			if ms, ok := c.manualScales[p.ID]; ok {
				if raw == nil {
					raw = make(map[PaneID]chartcore.PriceScale)
				}
				raw[p.ID] = ms
			}
		}
	}
	return price, volume, raw
}

// PaneAutoScale reports whether pane currently auto-fits its vertical scale.
func (c *Chart) PaneAutoScale(pane PaneID) bool {
	c.revision.Get()
	if !c.hasPane(pane) {
		return false
	}
	_, manual := c.manualScales[pane]
	return !manual
}

// ResetPaneScale restores automatic vertical scaling for pane.
func (c *Chart) ResetPaneScale(pane PaneID) bool {
	if _, ok := c.manualScales[pane]; !ok {
		return false
	}
	delete(c.manualScales, pane)
	if c.axisDrag != nil && c.axisDrag.pane == pane {
		c.axisDrag = nil
	}
	c.invalidate()
	return true
}

// ResetAllPaneScales restores automatic vertical scaling for every pane.
func (c *Chart) ResetAllPaneScales() bool {
	if len(c.manualScales) == 0 {
		return false
	}
	c.clearAllManualScales()
	c.invalidate()
	return true
}

func (c *Chart) clearManualScale(pane PaneID) {
	delete(c.manualScales, pane)
	if c.axisDrag != nil && c.axisDrag.pane == pane {
		c.axisDrag = nil
	}
	if c.axisClick.pane == pane {
		c.axisClick = axisClickState{}
	}
}

func (c *Chart) clearAllManualScales() {
	clear(c.manualScales)
	c.axisDrag = nil
	c.axisClick = axisClickState{}
}

type axisDragState struct {
	pane      PaneID
	startY    float64
	orig      chartcore.PriceScale
	hadManual bool
	active    bool
}

type axisClickState struct {
	pane PaneID
	at   time.Time
	pos  PlotPoint
}

func (c *Chart) axisPaneAt(g chartcore.Geometry, size core.Size, p PlotPoint) (PaneID, chartcore.PaneBounds, bool) {
	if g.Width <= 0 || p.X < g.Width || p.X >= float64(size.Width) {
		return "", chartcore.PaneBounds{}, false
	}
	if b, ok := g.Bounds(string(PricePane)); ok && p.Y >= b.Top && p.Y <= b.Bottom {
		return PricePane, b, true
	}
	if b, ok := g.Bounds(string(VolumePane)); ok && p.Y >= b.Top && p.Y <= b.Bottom {
		return VolumePane, b, true
	}
	for _, extra := range g.Extra {
		if p.Y >= extra.Top && p.Y <= extra.Bottom {
			return PaneID(extra.ID), chartcore.PaneBounds{Top: extra.Top, Bottom: extra.Bottom}, true
		}
	}
	return "", chartcore.PaneBounds{}, false
}

func (c *Chart) prepareAxisDrag(p PlotPoint) bool {
	c.axisDrag = nil
	f := c.coordinateFrameFor(c.bounds)
	pane, _, ok := c.axisPaneAt(f.geometry, c.bounds, p)
	if !ok {
		return false
	}
	_, scale, ok := f.axis(pane)
	if !ok || !chartcore.Finite(scale.Low) || !chartcore.Finite(scale.High) || scale.High <= scale.Low {
		return false
	}
	_, hadManual := c.manualScales[pane]
	c.axisDrag = &axisDragState{
		pane:      pane,
		startY:    p.Y,
		orig:      scale,
		hadManual: hadManual,
	}
	return true
}

func scaleAxis(orig chartcore.PriceScale, pane PaneID, dy float64) (chartcore.PriceScale, bool) {
	if !chartcore.Finite(dy) || !chartcore.Finite(orig.Low) || !chartcore.Finite(orig.High) || orig.High <= orig.Low {
		return chartcore.PriceScale{}, false
	}
	factor := math.Exp(min(3, max(-3, dy/140)))
	if pane == VolumePane && orig.Low == 0 {
		high := min(1e18, max(1e-6, orig.High*factor))
		if !chartcore.Finite(high) || high <= 0 {
			return chartcore.PriceScale{}, false
		}
		return chartcore.PriceScale{Low: 0, High: high}, true
	}
	if orig.Mode == chartcore.ScaleModeLog && orig.Low > 0 && orig.High > orig.Low {
		logLow, logHigh := math.Log10(orig.Low), math.Log10(orig.High)
		mid := (logLow + logHigh) / 2
		half := min(15, max(1e-4, (logHigh-logLow)/2*factor))
		lo, hi := math.Pow(10, mid-half), math.Pow(10, mid+half)
		if lo > 0 && hi > lo && chartcore.Finite(lo) && chartcore.Finite(hi) {
			return chartcore.PriceScale{Low: lo, High: hi, Mode: chartcore.ScaleModeLog}, true
		}
		return chartcore.PriceScale{}, false
	}
	mid := (orig.Low + orig.High) / 2
	span := orig.High - orig.Low
	minHalf := max(1e-9, math.Abs(mid)*1e-7)
	maxHalf := max(1e12, span*1e4)
	half := min(maxHalf, max(minHalf, span/2*factor))
	lo, hi := mid-half, mid+half
	if !chartcore.Finite(lo) || !chartcore.Finite(hi) || hi <= lo {
		return chartcore.PriceScale{}, false
	}
	return chartcore.PriceScale{Low: lo, High: hi, Mode: orig.Mode, Base: orig.Base}, true
}

func (c *Chart) dragAxis(e core.PanEvent) bool {
	p := plotPoint(e.Position)
	if e.Phase == core.GestureBegan && c.axisDrag == nil {
		c.prepareAxisDrag(PlotPoint{p.X - float64(e.Translation.X), p.Y - float64(e.Translation.Y)})
	}
	d := c.axisDrag
	if d == nil {
		return false
	}
	switch e.Phase {
	case core.GestureBegan:
		d.active = true
	case core.GestureCancelled:
		if d.active {
			if d.hadManual {
				c.manualScales[d.pane] = d.orig
			} else {
				delete(c.manualScales, d.pane)
			}
			c.invalidate()
		}
		c.axisDrag = nil
		return true
	case core.GestureEnded:
		defer func() { c.axisDrag = nil }()
	}
	if !d.active {
		return false
	}
	if next, ok := scaleAxis(d.orig, d.pane, p.Y-d.startY); ok {
		if c.manualScales == nil {
			c.manualScales = make(map[PaneID]chartcore.PriceScale)
		}
		c.manualScales[d.pane] = next
		c.invalidate()
	}
	return true
}

func (c *Chart) pressAxis(p PlotPoint, now time.Time) bool {
	pane, _, ok := c.axisPaneAt(c.geometry(c.bounds), c.bounds, p)
	if !ok {
		c.axisClick = axisClickState{}
		return false
	}
	const doubleClickWindow = 350 * time.Millisecond
	const doubleClickDist = 6.0
	if c.axisClick.pane == pane && !c.axisClick.at.IsZero() &&
		now.Sub(c.axisClick.at) <= doubleClickWindow &&
		math.Hypot(p.X-c.axisClick.pos.X, p.Y-c.axisClick.pos.Y) <= doubleClickDist {
		c.axisClick = axisClickState{}
		c.ResetPaneScale(pane)
		return true
	}
	c.axisClick = axisClickState{pane: pane, at: now, pos: p}
	return true
}

// PaneWeight returns the current layout weight for pane.
func (c *Chart) PaneWeight(pane PaneID) (float64, bool) {
	c.revision.Get()
	return c.paneWeightRaw(pane)
}

func (c *Chart) paneWeightRaw(pane PaneID) (float64, bool) {
	switch pane {
	case PricePane:
		if c.priceWeight <= 0 {
			return chartcore.DefaultPriceWeight, true
		}
		return c.priceWeight, true
	case VolumePane:
		if c.volumeWeight <= 0 {
			return chartcore.DefaultVolumeWeight, true
		}
		return c.volumeWeight, true
	default:
		for _, p := range c.panes {
			if p.ID == pane {
				return p.Weight, true
			}
		}
	}
	return 0, false
}

func (c *Chart) setPaneWeightRaw(pane PaneID, weight float64) bool {
	switch pane {
	case PricePane:
		c.priceWeight = weight
		return true
	case VolumePane:
		c.volumeWeight = weight
		return true
	default:
		for i := range c.panes {
			if c.panes[i].ID == pane {
				c.panes[i].Weight = weight
				return true
			}
		}
	}
	return false
}

// SetPaneWeight updates the relative height weight for pane in [0.1, 10].
func (c *Chart) SetPaneWeight(pane PaneID, weight float64) error {
	if !c.hasPane(pane) || !chartcore.Finite(weight) || weight < .1 || weight > 10 {
		return ErrPane
	}
	if cur, ok := c.paneWeightRaw(pane); ok && cur == weight {
		return nil
	}
	c.setPaneWeightRaw(pane, weight)
	c.invalidate()
	return nil
}

// PaneCollapsed reports whether pane is currently collapsed.
func (c *Chart) PaneCollapsed(pane PaneID) bool {
	c.revision.Get()
	return c.collapsed[pane]
}

// SetPaneCollapsed collapses or expands a non-price pane while preserving its
// indicators, drawings, and data.
func (c *Chart) SetPaneCollapsed(pane PaneID, collapsed bool) error {
	if !c.hasPane(pane) || (pane == PricePane && collapsed) {
		return ErrPane
	}
	if c.collapsed[pane] == collapsed {
		return nil
	}
	if collapsed {
		if c.collapsed == nil {
			c.collapsed = make(map[PaneID]bool)
		}
		c.collapsed[pane] = true
		if c.maximized == pane {
			c.maximized = ""
		}
	} else {
		delete(c.collapsed, pane)
	}
	c.invalidate()
	return nil
}

// MaximizedPane returns the maximized pane ID, or "" in multi-pane mode.
func (c *Chart) MaximizedPane() PaneID {
	c.revision.Get()
	return c.maximized
}

// SetMaximizedPane expands pane to fill the full plot height, or pass "" to
// restore the multi-pane layout.
func (c *Chart) SetMaximizedPane(pane PaneID) error {
	if pane != "" && !c.hasPane(pane) {
		return ErrPane
	}
	if c.maximized == pane {
		return nil
	}
	c.maximized = pane
	c.invalidate()
	return nil
}

type dividerGuideFrame struct {
	shown    bool
	y, width float64
}

type dividerDragState struct {
	upperID, lowerID                 PaneID
	startY                           float64
	origUpperBot                     float64
	upperNet, lowerNet               float64
	origUpperWeight, origLowerWeight float64
	active                           bool
}

func paneMinHeight(id PaneID) float64 {
	switch id {
	case PricePane:
		return chartcore.PaneMinPrice
	case VolumePane:
		return chartcore.PaneMinVolume
	default:
		return chartcore.PaneMinExtra
	}
}

func (c *Chart) dividerAt(g chartcore.Geometry, p PlotPoint) (upper, lower chartcore.PaneBounds, gapMid float64, ok bool) {
	if c.maximized != "" || g.Width <= 0 || p.X < 0 || p.X >= g.Width {
		return chartcore.PaneBounds{}, chartcore.PaneBounds{}, 0, false
	}
	vis := g.VisiblePanes()
	for i := 0; i < len(vis)-1; i++ {
		if p.Y >= vis[i].Bottom-2 && p.Y <= vis[i+1].Top+2 {
			return vis[i], vis[i+1], (vis[i].Bottom + vis[i+1].Top) / 2, true
		}
	}
	return chartcore.PaneBounds{}, chartcore.PaneBounds{}, 0, false
}

func (c *Chart) prepareDividerDrag(p PlotPoint) bool {
	c.dividerDrag = nil
	g := c.geometry(c.bounds)
	upper, lower, _, ok := c.dividerAt(g, p)
	if !ok {
		return false
	}
	uID, lID := PaneID(upper.ID), PaneID(lower.ID)
	uW, ok1 := c.paneWeightRaw(uID)
	lW, ok2 := c.paneWeightRaw(lID)
	if !ok1 || !ok2 {
		return false
	}
	c.dividerDrag = &dividerDragState{
		upperID:         uID,
		lowerID:         lID,
		startY:          p.Y,
		origUpperBot:    upper.Bottom,
		upperNet:        max(0, (upper.Bottom-upper.Top)-paneMinHeight(uID)),
		lowerNet:        max(0, (lower.Bottom-lower.Top)-paneMinHeight(lID)),
		origUpperWeight: uW,
		origLowerWeight: lW,
	}
	return true
}

func (c *Chart) dragDivider(e core.PanEvent) bool {
	p := plotPoint(e.Position)
	if e.Phase == core.GestureBegan && c.dividerDrag == nil {
		c.prepareDividerDrag(PlotPoint{p.X - float64(e.Translation.X), p.Y - float64(e.Translation.Y)})
	}
	d := c.dividerDrag
	if d == nil {
		return false
	}
	switch e.Phase {
	case core.GestureBegan:
		d.active = true
	case core.GestureCancelled:
		if d.active {
			c.setPaneWeightRaw(d.upperID, d.origUpperWeight)
			c.setPaneWeightRaw(d.lowerID, d.origLowerWeight)
			c.dividerGuide.Set(dividerGuideFrame{})
			c.invalidate()
		}
		c.dividerDrag = nil
		return true
	case core.GestureEnded:
		defer func() {
			c.dividerDrag = nil
			c.dividerGuide.Set(dividerGuideFrame{})
		}()
	}
	if !d.active {
		return false
	}
	dy := min(d.lowerNet, max(-d.upperNet, p.Y-d.startY))
	sumNet := d.upperNet + d.lowerNet
	sumW := d.origUpperWeight + d.origLowerWeight
	if sumNet > 0 && sumW > 0 {
		wMin := min(0.1, sumW/2)
		newUpperW := min(sumW-wMin, max(wMin, sumW*(d.upperNet+dy)/sumNet))
		newLowerW := sumW - newUpperW
		c.setPaneWeightRaw(d.upperID, newUpperW)
		c.setPaneWeightRaw(d.lowerID, newLowerW)
	}
	g := c.geometry(c.bounds)
	if e.Phase != core.GestureEnded {
		c.dividerGuide.Set(dividerGuideFrame{shown: true, y: d.origUpperBot + dy + chartcore.PaneGap/2, width: g.Width})
	}
	c.invalidate()
	return true
}

```

## File: prepend_benchmark_test.go
```go
package klinechart

import (
	"testing"

	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

func BenchmarkPrepend100K(b *testing.B) {
	const page = 100
	bars := historyBars(100_000 + page)
	for _, name := range []string{"store", "BOLL", "MACD"} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			def := bollDefinition()
			if name == "MACD" {
				def = macdDefinition()
			}
			for b.Loop() {
				b.StopTimer()
				var store chartcore.Store
				if err := store.Replace(bars[page:]); err != nil {
					b.Fatal(err)
				}
				var indicator *chartcore.IndicatorSeries
				if name != "store" {
					indicator = chartcore.NewIndicatorSeries(len(def.Plots), def.StateSize, def.Lookback, def.Calculate)
					indicator.Reset(&store)
				}
				b.StartTimer()
				if err := store.Prepend(bars[:page]); err != nil {
					b.Fatal(err)
				}
				if indicator != nil {
					indicator.Prepend(&store, page)
				}
			}
		})
	}
}

```

## File: prepend_followup_test.go
```go
package klinechart

import (
	"errors"
	"fmt"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestPrependPublishesOneAnchoredViewportAndIndicator(t *testing.T) {
	bars := historyBars(400)
	const page = 50
	type snapshot struct {
		visible Range
		value   float64
	}
	var c *Chart
	var trace []snapshot
	read := func() snapshot {
		value, ready := c.IndicatorValue("boll", bars[240].Timestamp, 0)
		if !ready {
			t.Error("fixture needs a ready indicator")
		}
		return snapshot{c.VisibleRange(), value}
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{})
		if err := c.SetData(bars[page:]); err != nil {
			t.Error(err)
		}
		if err := c.AddIndicator("boll", "BOLL", PricePane); err != nil {
			t.Error(err)
		}
		return core.Stack{Children: []core.Node{c.View(), core.Dynamic(func(_ *core.Scope) core.Node {
			state := read()
			trace = append(trace, state)
			return core.Text{Content: fmt.Sprint(state)}
		})}}
	}, nsgotest.Size(950, 450))
	app.Settle()
	var want snapshot
	app.Post(func() {
		c.PanBars(-30)
		want = read()
		want.visible.From += page
		want.visible.To += page
		trace = nil
		if err := c.PrependHistory(bars[:page]); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if len(trace) != 1 || trace[0] != want {
		t.Fatalf("expected one anchored snapshot %v; got %v", want, trace)
	}
	app.Post(func() {
		if err := c.PrependHistory(nil); err != nil {
			t.Error(err)
		}
		if err := c.PrependHistory(bars[:1]); !errors.Is(err, ErrBarOrder) {
			t.Errorf("overlapping page: %v", err)
		}
	})
	app.Settle()
	if len(trace) != 1 {
		t.Fatalf("empty or rejected page notified: %v", trace)
	}
}

```

## File: price_ruler_followup_test.go
```go
package klinechart

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMountedPriceRulerDrawsTheExpectedTickLabels(t *testing.T) {
	bars := historyBars(150)
	const span float64 = (19.9 - 10.1) / 1.16
	for i := range bars {
		bars[i].Open, bars[i].Close, bars[i].High, bars[i].Low, bars[i].Volume = 15, 15, 19.9-.08*span, 10.1+.08*span, 100
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c := New(cx, Options{Height: 185})
		if err := c.SetData(bars); err != nil {
			t.Error(err)
		}
		return c.View()
	}, nsgotest.Size(950, 215))
	body := app.Find("id:klinechart-plot").Drawing
	got := []string{}
	for _, x := range body.Ops {
		if x.Text != "" {
			got = append(got, x.Text)
		}
	}
	for _, want := range []string{"12.50", "15.00", "17.50"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing price label %s in %v", want, got)
		}
	}
}

```

## File: projection_followup_test.go
```go
package klinechart

import (
	"math"
	"testing"

	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

func TestDrawingsRejectDegenerateYWithoutRequiringYForVertical(t *testing.T) {
	bars := historyBars(140)
	app, c := withChart(t, bars)
	app.Post(func() {
		g := c.geometry(c.bounds)
		a := DataPoint{PricePane, bars[98].Timestamp, 100}
		b := DataPoint{PricePane, bars[103].Timestamp, 101}
		horizontal := Drawing{ID: "h", Kind: HorizontalLine, Start: a}
		trend := Drawing{ID: "t", Kind: TrendLine, Start: a, End: &b}
		vertical := Drawing{ID: "v", Kind: VerticalLine, Start: a}
		f := coordinateFrame{geometry: g, volume: 1}
		for _, scale := range []chartcore.PriceScale{
			{Low: 100, High: 100}, {Low: math.NaN(), High: 101}, {Low: 101, High: 100},
		} {
			f.price = scale
			for _, drawing := range []Drawing{horizontal, trend} {
				if _, ok := c.drawingSegment(f, drawing); ok {
					t.Errorf("%s accepted degenerate %v", drawing.Kind, scale)
				}
			}
			if v, ok := c.drawingSegment(f, vertical); !ok || v.a.X != v.b.X || !chartcore.Finite(v.a.X) {
				t.Errorf("vertical time line lost without an applicable Y scale: %v %v", v, ok)
			}
		}
		f.price = chartcore.PriceScale{Low: 0, High: math.SmallestNonzeroFloat64}
		if h, ok := c.drawingSegment(f, horizontal); !ok || h.a.Y != -1e12 || h.b.Y != -1e12 {
			t.Errorf("a valid far-offscreen level did not reach bounded clipping: %v %v", h, ok)
		}
	})
	app.Settle()
}

```

## File: README.md
```md
# KLineChart-nsgo

用 Go 和 [NSGo](https://github.com/nsgo-dev/nsgo) 实现的原生 K 线组件。参考 [KLineChart v10.1.1](https://github.com/klinecharts/KLineChart/tree/v10.1.1) 的数据、窗格、视窗和绘图架构；不嵌入 WebView，不依赖原版 JavaScript，也不是其 API 的直接替代。

## 已实现

- 实体蜡烛、空心蜡烛、OHLC 线、收盘折线与分时面积图（含可选惰性日内均价线 VWAP）。价格、成交量和指标窗格共用时间轴，纵轴独立并支持线性 / 对数 / 百分比坐标。
- MA5 / MA10 / MA20（支持显隐切换），红涨绿跌为默认配色，可通过 Theme 改为其他配色。
- 十字光标和 OHLCV 提示、横向拖动、滚轮（可调灵敏度）与触摸捏合缩放、框选区间放大（按钮或 `Shift + 拖动`）、右轴手势缩放与双击复位、多窗格分割线拖拽改高度与折叠/最大化，以及返回最新行情。
- 成批设置历史、更新当前 K 线、追加新 K 线。停在最新位置时自动跟随，查看历史时保持视窗。
- 七种原生绘图：水平线、趋势线段、垂直线、矩形、射线、无限直线和斐波那契回撤线。按数据坐标编辑并保存。
- Go 指标注册、MACD / EMA / BOLL / RSI / RSI-WILDER / KDJ，图上切换附图；独立 CSV 历史和实时管道输入。

## 运行示例

需要 Go 1.27.5 或更新版本。示例内置模拟数据，不需要外部行情服务。

```sh
go run ./examples/basic
go run ./examples/workstation
go test ./...
```

桌面窗口依赖宿主的 NSGo [平台运行要求](https://nsgo.dev/docs/)。测试使用 NSGo 的无窗口测试驱动，检查图表渲染命令和交互。

## 集成

在应用的 NSGo 根函数中创建图表并把 `chart.View()` 放进布局：

```go
import klinechart "github.com/shenjing023/KLineChart-nsgo"

chart := klinechart.New(cx, klinechart.Options{Height: 420})
if err := chart.SetData([]klinechart.Bar{
    {Timestamp: 1796601600000, Open: 104.5, High: 106.2, Low: 103.9, Close: 105.7, Volume: 126000},
}); err != nil {
    // 交给宿主处理错误。
}
node := chart.View()
```

时间戳为 Unix 毫秒。历史记录按时间严格升序排列，默认显示 UTC；可传入应用的交易所时区。背景行情回调经 `cx.Post` 切回 NSGo 引擎线程，再调用 `UpdateBar`。切换品种或周期时使用 `SetSeries`，宿主按序列版本号提交异步更新。

## 架构

| KLineChart 的职责 | 此实现 |
| --- | --- |
| Chart 调度数据、视窗和输入 | `chart.go`，创建 NSGo 组件并接收手势 |
| Store 持有行情及指标结果 | `internal/chartcore/store.go`、`indicator.go`，校验 OHLCV、维护行情和指标缓存 |
| Pane 与坐标轴负责窗格、可见区和坐标转换 | `internal/chartcore/viewport.go`、`geometry.go`，管理稳定窗格和共享时间坐标 |
| View / Widget / Figure 负责绘图 | `render*.go`，底图、实时尾区、绘图和光标分层，记录为 NSGo Canvas 命令 |

KLineChart 的上游实现为 Apache-2.0；本项目借鉴架构与行为，使用独立的 Go 实现，保留本仓库的 MIT 许可证。不自动连接行情源、不复制上游 JavaScript API；已有能力和明确未移植项见[兼容矩阵](docs/COMPATIBILITY.md)。

## 功能交付与平台状态

首版核心功能以纯 Go 内核提供历史前插与连续位置锚定，当前代码同时包含路线图后续的多窗格、指标、画线行为及中文四皮肤桌面工作台。详见[项目规范](docs/PROJECT-SPEC.md)和[路线图](docs/ROADMAP.md)。

Windows 11 x64 是首个计划支持的平台：150% DPI 下的三轮 10 万根端到端压测已通过，详见[绘制性能复验](docs/PERFORMANCE.md)。

基础示例中的 **Older → Load history → Next live bar** 用来验证浏览历史时补数据、收实时数据不会把视窗拉走；**Latest** 恢复跟随。`PrependHistory` 只接受严格早于当前首根的有序数据，不负责向外部获取行情。使用 `VisibleRange` 查询数据索引时，请在图表布局后读取。

## 绘制策略

可见蜡烛与成交量按颜色批量交给原生 Canvas。浏览历史时，不在可见区的实时末根更新不会重绘图表。可见的同一根蜡烛在参与绘制的各窗格量程不变时，只重绘尾部窄画布及选中的提示；缩放、追加后跟随最新或数值范围变化时仍刷新完整视图。

鼠标拖动时，保留原生分辨率的平移条带，横向移动已绘制的数据与底部日期刻度，不重复栅格化整张图。条带内纵轴只在新极值需要显示时扩大；拖出条带或松手时按当前可见区重新调整。光标两条细线与提示框分开，停在同一根数据内只移动已绘图形。完整的采样方法、Linux 历史数据及 Windows 11 三轮端到端实测见[绘制性能复验](docs/PERFORMANCE.md)。

## 原生中文工作台

```sh
go run ./examples/workstation
go run ./examples/workstation -csv /path/to/bars.csv -symbol SAMPLE -interval 1d -drawings /path/to/annotations.json
```

工作台仅使用图表的公开 Go API，默认标题为 **`KLineChart-nsgo`**（Windows 下自动通过 `window_windows.go` 内嵌图标并更新窗口标题与任务栏图标，同时附带 `nsgo.yaml` 及 `assets/` 图标资源）。既可打开内置模拟数据，也可读取本地 CSV（表头 `timestamp,open,high,low,close,volume`，Unix 毫秒严格升序）；回放按 100 ms 调度，不因渲染变慢而堆积回调，无需账号、API Key 或联网。

- **四套可热切换皮肤**（顶部右上角分段槽或快捷键 `1`–`4` / `↻` 切换，保留视窗、画线与回放进度）：
  - `暗夜`（`-skin obsidian`，默认）：单行顶栏 + 左侧矢量图标画线栏 + 底部状态栏与彩色开高低收量读数
  - `纸墨`（`-skin paper`）：暖纸白浅色主题 + 底部居中悬浮工具坞
  - `复盘`（`-skin studio`）：左侧图标画线栏 + 右侧可折叠检视面板（行情与回放进度、主图形态与附图指标直选、画线管理与 `清空`）
  - `极客`（`-skin terminal`）：高密度网格 + 双层快捷键命令栏
- **周期与视图控制**：演示模式支持在 `15分` / `1时` / `4时` / `日线` / `周线` 间切换（加载外部 `-csv` 或 `-live-stdin` 时锁定真实周期）；支持 `左移`、`前插`、`新K`、`回放`/`暂停`、`最新`、`−`/`+` 缩放、`均线` / `均价` 开关、`框选` 放大、`全屏`/`还原`、`重置Y`，以及 `实体`/`空心`/`OHLC`/`折线`/`分时` 主图形态与 `线性`/`对数`/`百分` 坐标轴切换。
- **多窗格与指标**：默认挂载 MACD 与宿主自定义 7 周期高低中轨（`MID7`）；可通过 **附图** 按钮或 `-indicator` 安装/切换 `RSI`、`RSI-WILDER`（按钮显示 `RSI-W`）、`KDJ`、`EMA`、`BOLL`。`RSI` 保留旧滚动窗口口径，`RSI-WILDER` 为独立 Wilder 平滑版本；绘图所在窗格不会被隐式删除。
- **七种画线与持久化**：左侧/命令栏提供 **水平线**、**趋势线**、**垂直线**、**矩形**、**斐波那契**、**射线**、**直线**，悬停纯图标时底部状态栏显示中文提示；单击选中后可拖整线或端点，**保存** / **恢复** 读写数据锚点（指定 `-drawings` 可落盘跨重启还原）。
- **常用快捷键**：`H`/`T`/`V`/`R`/`F`/`A`/`L` 切换画线工具、`Space` 播放/暂停回放、`1`–`4` 切换皮肤、`+`/`-` 缩放、`Esc` 取消当前工具/选择、`Del` 删除选中画线、`Home` 回到最新、方向键左右平移。

[高级接入](docs/INTEGRATION.md)解释 API、数据所有权、指标与画线；[兼容矩阵](docs/COMPATIBILITY.md)列出交付范围和发布门槛。

### 外部历史 + 实时行情

将自有行情适配器输出的 CSV 行送入工作台。此模式先加载整个历史文件（不分段回放），然后按输入顺序提交真实更新；同一时间戳替换末根，新时间戳追加，旧时间戳、非法数值或无效 OHLC 会停止订阅并在窗口显示错误。关闭窗口取消等待，不创建无限回调队列。

```sh
go run ./examples/workstation -csv history.csv -live-stdin -symbol SAMPLE -interval 1d -style ohlc -indicator RSI < updates.csv
```

- 实时 CSV 可带同名的首行表头，后续每行一根，格式与历史相同；标准输入 EOF 后保留窗口。
- `-style` 取 `candle`、`hollow`、`ohlc`、`line`、`area`；`-indicator` 取 `RSI`、`RSI-WILDER`、`KDJ`、`EMA`、`BOLL`；`-skin` 取 `obsidian`、`paper`、`studio`、`terminal`。

## Windows 实机压测

仓库提供独立的 `cmd/winbench`（仅在 Windows 下执行真实窗口测量，非 Windows 平台为占位入口，不影响 Linux CI）与一键脚本 `scripts/run_winbench.ps1`：

```powershell
# 快速自检（1 轮，约 10 秒）
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1 -Quick

# 正式 3 轮压测（10 万根历史 / 约 250 根可见 / 30 秒拖动+十字线 / 300 次 10 Hz 更新）
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1
```

默认输出 `winbench-report.md` 报告，历史实测结果见[绘制性能复验](docs/PERFORMANCE.md)。

## v0.2 工作台与分层验收

默认工作台开启右侧 8 根空白、双轴光标浮标、最新价线/价签和各窗格按光标读取的数值图例。
内置行情拖到历史最早端会自动前插；「前插」键与自动请求共用同一入口。
CSV 历史仍可手动前插，实时标准输入模式已经装入完整 CSV 历史。图表内核不自行联网。

用 Windows 11 100% / 150% DPI 功能核验后，在 150%、60 Hz 的实机上运行
`./scripts/run_winbench.ps1`（默认 baseline/features 各三轮；`-Quick` 仅作自检）。
托管 CI 的 Windows 构建不代表实机交互或性能。见 [实施与验收合同](docs/V0.2-IMPLEMENTATION.md)
及 [Go 宿主集成](docs/INTEGRATION.md)。

```

## File: render_benchmark_test.go
```go
package klinechart

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// BenchmarkRecordPlot250 records the plot only, without native playback or
// window scheduling. There are 100,000 bars but only 250 visible.
func BenchmarkRecordPlot250(b *testing.B) {
	c := plotFixture(b)
	size := core.Size{Width: 1280, Height: 640}
	sample := core.NewDrawing(nil)
	c.recordPlot(sample, size)
	for _, mode := range []struct {
		name  string
		reuse bool
	}{{"fresh", false}, {"reuse", true}} {
		b.Run(mode.name, func(b *testing.B) {
			d := core.NewDrawing(nil)
			b.ReportAllocs()
			for b.Loop() {
				if mode.reuse {
					d.Reset()
				} else {
					d = core.NewDrawing(nil)
				}
				c.recordPlot(d, size)
			}
			b.ReportMetric(float64(len(sample.Ops)), "commands/op")
		})
	}
}

func plotFixture(t testing.TB) *Chart {
	t.Helper()
	c := &Chart{options: Options{Timezone: time.UTC}, precision: 2, theme: DarkTheme()}
	bars := make([]Bar, 100_000)
	for i := range bars {
		p := 125 + math.Sin(float64(i)/20)*8
		close := p + float64(i%3-1)
		bars[i] = Bar{Timestamp: 1_790_000_000_000 + int64(i)*60_000,
			Open: p, High: max(p, close) + .8, Low: min(p, close) - .8,
			Close: close, Volume: 100_000 + float64(i%17)*250}
	}
	if err := c.data.Replace(bars); err != nil {
		t.Fatal(err)
	}
	c.window.Reset(len(bars))
	w := 1280.0 - 70
	c.window.Resize(w)
	c.window.Zoom(w/250, w)
	if v := c.window.Projection(w).Visible(); v.To-v.From != 250 {
		t.Fatalf("fixture has %d visible candles", v.To-v.From)
	}
	return c
}

```

## File: render_indicators.go
```go
package klinechart

import (
	"strconv"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

func shortNumber(v float64) string { return strconv.FormatFloat(v, 'g', 4, 64) }

func volumeScale(volume float64, scales map[PaneID]chartcore.PriceScale) chartcore.PriceScale {
	if custom, ok := scales[VolumePane]; ok {
		return custom
	}
	if volume == 0 {
		volume = 1
	}
	return chartcore.PriceScale{Low: 0, High: volume}
}
func scaleForPane(pane PaneID, price chartcore.PriceScale, volume float64, scales map[PaneID]chartcore.PriceScale) chartcore.PriceScale {
	switch pane {
	case PricePane:
		return price
	case VolumePane:
		return volumeScale(volume, scales)
	default:
		if result, ok := scales[pane]; ok {
			return result
		}
		return chartcore.PriceScale{Low: 0, High: 1}
	}
}

func (c *Chart) drawPaneLabels(d *core.Drawing, g chartcore.Geometry) {
	for _, pane := range g.Extra {
		for _, p := range c.panes {
			if string(p.ID) != pane.ID {
				continue
			}
			clip(d, 0, pane.Top, g.Width, pane.Bottom-pane.Top)
			d.SetTextAlign(core.TextAlignStart).SetFillColor(c.theme.Muted)
			text(d, p.Label, 8, pane.Top+9)
			d.Restore()
			break
		}
	}
}

func (c *Chart) drawIndicators(d *core.Drawing, g chartcore.Geometry, r Range, price chartcore.PriceScale, volume float64, scales map[PaneID]chartcore.PriceScale) {
	for _, in := range c.indicators {
		pane, ok := g.Bounds(string(in.pane))
		if !ok {
			continue
		}
		p := scaleForPane(in.pane, price, volume, scales)
		py := func(v float64) float64 { return p.Y(v, pane.Top, pane.Bottom) }
		clip(d, 0, pane.Top, g.Width, pane.Bottom-pane.Top)
		for k, plot := range in.def.Plots {
			if plot.Kind == PlotHistogram {
				zero := py(0)
				body := candleWidth(g.Time.Space())
				for _, negative := range []bool{false, true} {
					color := plot.Color
					if negative && plot.NegativeColor != core.Color(0) {
						color = plot.NegativeColor
					}
					d.SetFillColor(color).BeginPath()
					for i := r.From; i < r.To; i++ {
						v := in.series.Value(i, k)
						if !chartcore.Finite(v) || (v < 0) != negative || v == 0 {
							continue
						}
						y := py(v)
						d.Rect(float32(g.Time.Center(i)-body/2), float32(min(y, zero)), float32(body), float32(max(y, zero)-min(y, zero)))
					}
					d.Fill()
				}
				continue
			}
			d.SetStrokeColor(plot.Color).SetLineWidth(1.3).BeginPath()
			started := false
			for i := r.From; i < r.To; i++ {
				v := in.series.Value(i, k)
				if !chartcore.Finite(v) {
					started = false
					continue
				}
				x, y := float32(g.Time.Center(i)), float32(py(v))
				if started {
					d.LineTo(x, y)
				} else {
					d.MoveTo(x, y)
					started = true
				}
			}
			d.Stroke()
		}
		d.Restore()
	}
}

const (
	maxReadoutRows   = 4
	readoutMargin    = 6.0
	readoutRowHeight = 16.0
)

type indicatorReadout struct {
	labels         [maxReadoutRows]indicatorReadoutRow
	count, omitted int
	width, height  float64
}
type indicatorReadoutRow struct {
	name, value string
}

func (c *Chart) cursorIndicators(pane PaneID, index, available int, width float64) indicatorReadout {
	var result indicatorReadout
	if available <= 0 {
		return result
	}
	for _, in := range c.indicators {
		if pane != in.pane {
			continue
		}
		for k, plot := range in.def.Plots {
			v := in.series.Value(index, k)
			if !chartcore.Finite(v) {
				continue
			}
			if result.count < available {
				result.labels[result.count] = indicatorReadoutRow{plot.Name, shortNumber(v)}
				result.count++
			} else {
				result.omitted++
			}
		}
	}
	if result.omitted > 0 && result.count > 1 {
		result.count--
		result.labels[result.count] = indicatorReadoutRow{}
		result.omitted++
	}
	if result.count > 0 {
		result.width = width
		rows := result.count
		if result.omitted > 0 && available > 1 {
			rows++
		}
		result.height = readoutMargin + readoutRowHeight*float64(rows)
	}
	return result
}

func (c *Chart) drawTailIndicators(d *core.Drawing, g chartcore.Geometry, r Range, tile tailRegion, price chartcore.PriceScale, volume float64, scales map[PaneID]chartcore.PriceScale) {
	i := r.To - 1
	for _, in := range c.indicators {
		pane, ok := g.Bounds(string(in.pane))
		if !ok {
			continue
		}
		p := scaleForPane(in.pane, price, volume, scales)
		x := g.Time.Center(i) - tile.left
		clip(d, 0, pane.Top, tile.width, pane.Bottom-pane.Top)
		for k, plot := range in.def.Plots {
			v := in.series.Value(i, k)
			if !chartcore.Finite(v) {
				continue
			}
			y := p.Y(v, pane.Top, pane.Bottom)
			if plot.Kind == PlotHistogram {
				if v == 0 {
					continue
				}
				zero := p.Y(0, pane.Top, pane.Bottom)
				color := plot.Color
				if v < 0 && plot.NegativeColor != 0 {
					color = plot.NegativeColor
				}
				body := candleWidth(g.Time.Space())
				d.SetFillColor(color)
				fill(d, x-body/2, min(y, zero), body, max(y, zero)-min(y, zero))
			} else if i > r.From {
				prev := in.series.Value(i-1, k)
				if chartcore.Finite(prev) {
					d.SetStrokeColor(plot.Color).SetLineWidth(1.3)
					line(d, g.Time.Center(i-1)-tile.left, p.Y(prev, pane.Top, pane.Bottom), x, y)
				}
			}
		}
		d.Restore()
	}
}

```

## File: render_overlays.go
```go
package klinechart

import (
	"math"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

type segment struct{ a, b PlotPoint }

// trimSegment clips before handing coordinates to float32 canvas commands.
func trimSegment(s segment, w, top, bottom float64) (segment, bool) {
	origin := s.a
	dx, dy := s.b.X-s.a.X, s.b.Y-s.a.Y
	t0, t1 := 0.0, 1.0
	for _, edge := range [][2]float64{{-dx, origin.X}, {dx, w - origin.X}, {-dy, origin.Y - top}, {dy, bottom - origin.Y}} {
		p, q := edge[0], edge[1]
		if p == 0 {
			if q < 0 {
				return segment{}, false
			}
			continue
		}
		t := q / p
		if p < 0 {
			t0 = max(t0, t)
		} else {
			t1 = min(t1, t)
		}
		if t1 < t0 {
			return segment{}, false
		}
	}
	point := func(t float64) PlotPoint {
		return PlotPoint{min(w, max(0, origin.X+t*dx)), min(bottom, max(top, origin.Y+t*dy))}
	}
	return segment{point(t0), point(t1)}, true
}

func (c *Chart) drawingSegment(f coordinateFrame, d Drawing) (segment, bool) {
	axis, scale, visible := f.axis(d.Start.Pane)
	if !visible || c.data.Len() == 0 || !chartcore.Finite(f.geometry.Width) ||
		!chartcore.Finite(axis.Top) || !chartcore.Finite(axis.Bottom) || axis.Top >= axis.Bottom {
		return segment{}, false
	}
	xAt := func(ts int64) (float64, bool) {
		i, loaded := c.data.Index(ts)
		if !loaded {
			return 0, false
		}
		x := f.geometry.Time.Center(i)
		return x, chartcore.Finite(x)
	}
	if d.Kind == VerticalLine {
		x, loaded := xAt(d.Start.Timestamp)
		if !loaded {
			return segment{}, false
		}
		// A vertical line needs only its time and the pane's bounds.
		return segment{PlotPoint{x, axis.Top}, PlotPoint{x, axis.Bottom}}, true
	}
	if !chartcore.Finite(scale.Low) || !chartcore.Finite(scale.High) || scale.Low >= scale.High {
		return segment{}, false
	}
	projectY := func(value float64) (float64, bool) {
		if !chartcore.Finite(value) {
			return 0, false
		}
		// A finite point far outside a valid scale may project to infinity.
		// Keep the bounded offscreen sentinel for clipping, but reject NaN.
		y := min(1e12, max(-1e12, scale.Y(value, axis.Top, axis.Bottom)))
		return y, chartcore.Finite(y)
	}
	if d.Kind == HorizontalLine {
		y, good := projectY(d.Start.Value)
		if !good {
			return segment{}, false
		}
		return segment{PlotPoint{0, y}, PlotPoint{f.geometry.Width, y}}, true
	}
	screen := func(p DataPoint) (PlotPoint, bool) {
		x, good := xAt(p.Timestamp)
		if !good {
			return PlotPoint{}, false
		}
		y, good := projectY(p.Value)
		return PlotPoint{x, y}, good
	}
	start, ok := screen(d.Start)
	if !ok || d.End == nil {
		return segment{}, false
	}
	end, ok := screen(*d.End)
	if !ok {
		return segment{}, false
	}
	return segment{start, end}, true
}

var retracementRatios = [...]float64{0, .236, .382, .5, .618, .786, 1}
var retracementLabels = [...]string{"0%", "23.6%", "38.2%", "50%", "61.8%", "78.6%", "100%"}

// Each tool supplies its visible segments to both paint and hit testing.
func drawingPieces(kind DrawingKind, s segment, w, top, bottom float64, visit func(segment, int)) {
	emit := func(x segment, label int) {
		if v, ok := trimSegment(x, w, top, bottom); ok {
			visit(v, label)
		}
	}
	a, b := s.a, s.b
	switch kind {
	case Rectangle:
		p, q := PlotPoint{a.X, b.Y}, PlotPoint{b.X, a.Y}
		for _, v := range []segment{{a, p}, {p, b}, {b, q}, {q, a}} {
			emit(v, -1)
		}
	case FibonacciRetracement:
		for i, r := range retracementRatios {
			y := a.Y + (b.Y-a.Y)*r
			emit(segment{PlotPoint{a.X, y}, PlotPoint{b.X, y}}, i)
		}
	case StraightLine, RayLine:
		dx, dy := b.X-a.X, b.Y-a.Y
		if dx == 0 && dy == 0 {
			return
		}
		lo, hi := math.Inf(-1), math.Inf(1)
		if kind == RayLine {
			lo = 0
		}
		limit := func(orig, delta, low, high float64) bool {
			if delta == 0 {
				return orig >= low && orig <= high
			}
			t1, t2 := (low-orig)/delta, (high-orig)/delta
			lo = max(lo, min(t1, t2))
			hi = min(hi, max(t1, t2))
			return lo <= hi
		}
		if limit(a.X, dx, 0, w) && limit(a.Y, dy, top, bottom) {
			emit(segment{PlotPoint{a.X + lo*dx, a.Y + lo*dy}, PlotPoint{a.X + hi*dx, a.Y + hi*dy}}, -1)
		}
	default:
		emit(s, -1)
	}
}

func distance(a, b PlotPoint) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }
func segmentDistance(p PlotPoint, s segment) float64 {
	dx, dy := s.b.X-s.a.X, s.b.Y-s.a.Y
	l := dx*dx + dy*dy
	if l == 0 {
		return distance(p, s.a)
	}
	t := max(0, min(1, ((p.X-s.a.X)*dx+(p.Y-s.a.Y)*dy)/l))
	return distance(p, PlotPoint{s.a.X + t*dx, s.a.Y + t*dy})
}

func (c *Chart) hitDrawing(p PlotPoint) (int, int) {
	if len(c.drawing.items) == 0 {
		return -1, 0
	}
	f := c.coordinateFrameFor(c.bounds)
	pane := PaneID(f.geometry.Pane(p.Y))
	if pane == "" || p.X < 0 || p.X >= f.geometry.Width {
		return -1, 0
	}
	axis, _, _ := f.axis(pane)
	for i := len(c.drawing.items) - 1; i >= 0; i-- {
		d := c.drawing.items[i]
		if d.Start.Pane != pane {
			continue
		}
		seg, ok := c.drawingSegment(f, d)
		if !ok {
			continue
		}
		if d.Kind.twoPoints() {
			visible := func(v PlotPoint) bool {
				return v.X >= 0 && v.X < f.geometry.Width && v.Y >= axis.Top && v.Y < axis.Bottom
			}
			if visible(seg.a) && distance(p, seg.a) <= 7 {
				return i, 1
			}
			if visible(seg.b) && distance(p, seg.b) <= 7 {
				return i, 2
			}
		}
		hit := false
		drawingPieces(d.Kind, seg, f.geometry.Width, axis.Top, axis.Bottom, func(piece segment, _ int) {
			if segmentDistance(p, piece) <= 6 {
				hit = true
			}
		})
		if hit {
			return i, 0
		}
	}
	return -1, 0
}

func (c *Chart) drawOverlays(d *core.Drawing, size core.Size) {
	if c.slide.Get() != nil {
		return
	}
	c.drawing.revision.Get()
	if len(c.drawing.items) == 0 && c.drawing.start == nil {
		return
	}
	c.revision.Get()
	c.paintDrawings(d, c.coordinateFrameFor(size))
}
func (c *Chart) paintDrawings(d *core.Drawing, f coordinateFrame) {
	s := &c.drawing
	draw := func(item Drawing, selected, draft bool) {
		axis, _, ok := f.axis(item.Start.Pane)
		if !ok {
			return
		}
		seg, ok := c.drawingSegment(f, item)
		if !ok {
			return
		}

		clip(d, 0, axis.Top, f.geometry.Width, axis.Bottom-axis.Top)
		d.SetStrokeColor(c.theme.Average[1]).SetLineWidth(1.5)
		if selected {
			d.SetStrokeColor(c.theme.Average[0]).SetLineWidth(2)
		}
		if draft {
			d.SetLineDash(5, 3)
		}
		drawingPieces(item.Kind, seg, f.geometry.Width, axis.Top, axis.Bottom, func(clipped segment, label int) {
			line(d, clipped.a.X, clipped.a.Y, clipped.b.X, clipped.b.Y)
			if label >= 0 && math.Abs(clipped.a.X-clipped.b.X) > 48 {
				d.SetFillColor(c.theme.Text).SetTextAlign(core.TextAlignStart).SetTextBaseline(core.BaselineMiddle)
				text(d, retracementLabels[label], min(clipped.a.X, clipped.b.X)+2, clipped.a.Y-7)
			}
		})
		d.SetLineDash()
		if selected && item.Kind.twoPoints() {
			d.SetFillColor(c.theme.Average[0])
			for _, p := range []PlotPoint{seg.a, seg.b} {
				if p.X >= 0 && p.X < f.geometry.Width && p.Y >= axis.Top && p.Y < axis.Bottom {
					fill(d, p.X-3, p.Y-3, 6, 6)
				}
			}
		}
		d.Restore()
	}
	for _, item := range s.items {
		draw(item, item.ID == s.selected, false)
	}
	if s.start != nil {
		if s.draft != nil {
			draw(Drawing{Kind: s.tool, Start: *s.start, End: s.draft}, true, true)
		} else if p, ok := c.screenAt(f, *s.start); ok {
			axis, _, visible := f.axis(s.start.Pane)
			if visible && p.X >= 0 && p.X < f.geometry.Width && p.Y >= axis.Top && p.Y < axis.Bottom {
				clip(d, 0, axis.Top, f.geometry.Width, axis.Bottom-axis.Top)
				d.SetFillColor(c.theme.Average[0])
				fill(d, p.X-3, p.Y-3, 6, 6)
				d.Restore()
			}
		}
	}
}

```

## File: render_regression_test.go
```go
package klinechart

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestPlotRecordingStaysWithin2000CommandsAt250VisibleBars(t *testing.T) {
	chart := plotFixture(t)
	d := core.NewDrawing(nil)
	chart.recordPlot(d, core.Size{Width: 1280, Height: 640})
	// Candle and volume batches reduce the former 4,872 commands.
	// Use a budget, rather than pinning unrelated grid or font details.
	if n := len(d.Ops); n == 0 || n > 2000 {
		t.Fatalf("250-bar command budget: got %d, want 1–2000", n)
	}
}

```

## File: render.go
```go
package klinechart

import (
	"math"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

var smallFont = core.Font{Size: 11, Weight: 400}

func line(d *core.Drawing, x0, y0, x1, y1 float64) {
	d.BeginPath().MoveTo(float32(x0), float32(y0)).LineTo(float32(x1), float32(y1)).Stroke()
}
func fill(d *core.Drawing, x, y, w, h float64) {
	d.FillRect(float32(x), float32(y), float32(w), float32(h))
}
func clip(d *core.Drawing, x, y, w, h float64) {
	d.Save().BeginPath().Rect(float32(x), float32(y), float32(w), float32(h)).Clip()
}
func text(d *core.Drawing, s string, x, y float64) { d.FillText(s, float32(x), float32(y), smallFont) }

func (c *Chart) price(p float64) string {
	if math.Abs(p) >= 1e8 || (p != 0 && math.Abs(p) < 1e-6) {
		return strconv.FormatFloat(p, 'g', 4, 64)
	}
	return strconv.FormatFloat(p, 'f', c.precision, 64)
}
func briefVolume(v float64) string {
	abs := math.Abs(v)
	for _, unit := range [...]struct {
		value  float64
		suffix string
	}{{1e12, "T"}, {1e9, "B"}, {1e6, "M"}, {1e3, "K"}} {
		if abs >= unit.value && abs < 1e15 {
			return strconv.FormatFloat(v/unit.value, 'f', 1, 64) + unit.suffix
		}
	}
	return strconv.FormatFloat(v, 'g', 4, 64)
}
func (c *Chart) date(ts int64, f string) string {
	return time.UnixMilli(ts).In(c.options.Timezone).Format(f)
}

type candlePaint uint8

const (
	rising candlePaint = iota
	falling
	unchanged
)

func paintFor(b Bar) candlePaint {
	switch {
	case b.Close > b.Open:
		return rising
	case b.Close < b.Open:
		return falling
	default:
		return unchanged
	}
}

var averageLabels = [...]string{"MA5", "MA10", "MA20"}

func (c *Chart) drawPlot(d *core.Drawing, size core.Size) {
	c.plotRevision.Get()
	c.recordBase(d, size, true, c.slide.Get())
}

// recordPlot records a single complete plot. It is also useful when
// comparing frame command counts without a native node tree.
func (c *Chart) recordPlot(d *core.Drawing, size core.Size) {
	c.recordBase(d, size, false, nil)
	if c.paneLegendsVisible() {
		g := c.geometry(size)
		for slot := 0; slot < len(g.Extra)+2; slot++ {
			m := c.makeLegend(slot, g)
			if m.paint.height > 0 {
				d.Save().Translate(0, float32(m.y))
				drawLegend(d, m.paint)
				d.Restore()
			}
		}
	}
}

func (c *Chart) recordBase(d *core.Drawing, size core.Size, separateTail bool, tile *panSlab) {
	w, h := float64(size.Width), float64(size.Height)
	g := c.geometry(size)
	r := g.Time.Visible()
	t := c.theme
	d.SetFillColor(t.Background)
	fill(d, 0, 0, w, h)
	if g.Width <= 0 {
		return
	}
	d.SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignStart).SetFillColor(t.Text)
	if !c.paneLegendsVisible() || r.To == r.From {
		d.FillText("OHLC  /  VOL", 10, 13, core.Font{Size: 12, Weight: 600})
	}
	if r.To == r.From {
		d.SetTextAlign(core.TextAlignCenter).SetFillColor(t.Muted)
		text(d, "No data", w/2, h/2)
		return
	}
	var p chartcore.PriceScale
	var vol float64
	var scales map[PaneID]chartcore.PriceScale
	if tile == nil {
		if separateTail && size == c.bounds {
			f := c.baseDisplay.Get()
			p, vol, scales = f.price, f.volume, f.scales
		} else {
			p, vol, scales = c.paneScales(g, r)
		}
	} else {
		p, vol, scales = tile.price, tile.volume, tile.panes
	}
	c.drawAxes(d, g, p, vol, scales)
	if !c.paneLegendsVisible() {
		c.drawPaneLabels(d, g)
	}
	if tile == nil {
		c.drawTimeAxis(d, g, g.Bottom(), r)
		priceR := r
		priceClipW := g.Width
		if separateTail {
			if tail, ok := c.tailRegion(g); ok {
				r.To--
				if c.priceStyle == PriceArea {
					priceClipW = tail.left
				} else {
					priceR = r
				}
			}
		}
		c.recordPriceAndVolumeClipped(d, g, priceR, r, priceClipW, p, vol, scales)
	}
	if !c.paneLegendsVisible() && !c.hideDefaultAverages && g.Width >= 166 {
		d.SetTextAlign(core.TextAlignStart)
		for j, label := range averageLabels {
			d.SetFillColor(t.Average[j])
			text(d, label, 10+48*float64(j), 29)
		}
	}
}
func (c *Chart) recordPriceAndVolume(d *core.Drawing, g chartcore.Geometry, r Range, p chartcore.PriceScale, vol float64, scales map[PaneID]chartcore.PriceScale) {
	c.recordPriceAndVolumeClipped(d, g, r, r, g.Width, p, vol, scales)
}
func (c *Chart) recordPriceAndVolumeClipped(d *core.Drawing, g chartcore.Geometry, priceR, r Range, priceClipW float64, p chartcore.PriceScale, vol float64, scales map[PaneID]chartcore.PriceScale) {
	t := c.theme
	body := candleWidth(g.Time.Space())
	py := func(value float64) float64 { return p.Y(value, g.PriceTop, g.PriceBottom) }
	colors := [...]core.Color{t.Rising, t.Falling, t.Unchanged}

	if g.PriceBottom > g.PriceTop && priceClipW > 0 {
		clip(d, 0, g.PriceTop, priceClipW, g.PriceBottom-g.PriceTop)
		if c.priceStyle == "" || c.priceStyle == PriceCandles {
			recordCandles(d, &c.data, g.Time, priceR, body, py, colors)
		} else {
			c.recordStyledPrice(d, g, priceR, body, py, colors, 0, false)
		}
		if !c.hideDefaultAverages {
			for k := range chartcore.AveragePeriods() {
				d.SetStrokeColor(t.Average[k]).SetLineWidth(1.3).BeginPath()
				started := false
				for i := r.From; i < r.To; i++ {
					a := c.data.Average(i)[k]
					if math.IsNaN(a) {
						started = false
						continue
					}
					x, y := float32(g.Time.Center(i)), float32(py(a))
					if started {
						d.LineTo(x, y)
					} else {
						d.MoveTo(x, y)
						started = true
					}
				}
				d.Stroke()
			}
		}
		if c.averagePriceLineVisible {
			c.vwap.ensure(&c.data, c.options.Timezone)
			d.SetStrokeColor(t.Average[0]).SetLineWidth(1.3).BeginPath()
			started := false
			for i := r.From; i < r.To; i++ {
				v, ok := c.vwap.value(i)
				if !ok {
					started = false
					continue
				}
				x, y := float32(g.Time.Center(i)), float32(py(v))
				if started {
					d.LineTo(x, y)
				} else {
					d.MoveTo(x, y)
					started = true
				}
			}
			d.Stroke()
		}
		d.Restore()
	}

	if vol > 0 && g.VolumeBottom > g.VolumeTop {
		clip(d, 0, g.VolumeTop, g.Width, g.VolumeBottom-g.VolumeTop)
		recordVolume(d, &c.data, g, r, body, volumeScale(vol, scales), colors)
		d.Restore()
	}
	c.drawIndicators(d, g, r, p, vol, scales)
}

// Candle columns cannot overlap because each body is narrower than its
// spacing. Grouping by paint cuts native paint calls without changing which
// bars the frame renders. Keep wick and body fills separate so translucent
// user themes retain their original compositing where the two overlap.
func recordCandles(d *core.Drawing, bars *chartcore.Store, projection chartcore.Projection, r Range, body float64, py func(float64) float64, colors [3]core.Color) {
	for slot, color := range colors {
		d.SetFillColor(color).BeginPath()
		for i := r.From; i < r.To; i++ {
			b := bars.Bar(i)
			if paintFor(b) != candlePaint(slot) || b.High == b.Low {
				continue
			}
			x := projection.Center(i)
			high, low := py(b.High), py(b.Low)
			d.Rect(float32(x-.5), float32(high), 1, float32(low-high))
		}
		d.Fill().BeginPath()
		for i := r.From; i < r.To; i++ {
			b := bars.Bar(i)
			if paintFor(b) != candlePaint(slot) {
				continue
			}
			x := projection.Center(i)
			yo, yc := py(b.Open), py(b.Close)
			d.Rect(float32(x-body/2), float32(min(yo, yc)), float32(body), float32(max(1, math.Abs(yc-yo))))
		}
		d.Fill()
	}
}

func recordVolume(d *core.Drawing, bars *chartcore.Store, g chartcore.Geometry, r Range, body float64, volume chartcore.PriceScale, colors [3]core.Color) {
	d.SetAlpha(.68)
	bottom := volume.Y(0, g.VolumeTop, g.VolumeBottom)
	for slot, color := range colors {
		d.SetFillColor(color).BeginPath()
		for i := r.From; i < r.To; i++ {
			b := bars.Bar(i)
			if paintFor(b) != candlePaint(slot) || b.Volume == 0 {
				continue
			}
			y := volume.Y(b.Volume, g.VolumeTop, g.VolumeBottom)
			d.Rect(float32(g.Time.Center(i)-body/2), float32(y), float32(body), float32(max(0, bottom-y)))
		}
		d.Fill()
	}
}

func candleWidth(space float64) float64 { return min(18, space*.69) }

type tailRegion struct{ left, width float64 }

func tailRegionFor(g chartcore.Geometry, count int) (tailRegion, bool) {
	r := g.Time.Visible()
	if g.Width <= 0 || r.From == r.To || r.To != count {
		return tailRegion{}, false
	}
	last := g.Time.Center(count - 1)
	half := max(.5, candleWidth(g.Time.Space())/2)
	start := last - half
	if count-2 >= r.From {
		start = min(start, g.Time.Center(count-2))
	}
	left := max(0, math.Floor(start-2))
	right := min(g.Width, math.Ceil(last+half+2))
	if right <= left {
		return tailRegion{}, false
	}
	return tailRegion{left, right - left}, true
}

func (c *Chart) tailRegion(g chartcore.Geometry) (tailRegion, bool) {
	return tailRegionFor(g, c.data.Len())
}

func (c *Chart) drawTail(d *core.Drawing, size core.Size) {
	if c.slide.Get() != nil {
		return
	}
	c.revision.Get()
	c.tailRevision.Get()
	f := c.displayFrame()
	g := f.geometry
	tile, ok := c.tailRegion(g)
	if !ok || size.Width <= 0 {
		return
	}

	r := g.Time.Visible()
	last := r.To - 1
	limits, volume, scales := f.price, f.volume, f.scales
	py := func(value float64) float64 { return limits.Y(value, g.PriceTop, g.PriceBottom) }
	colors := [3]core.Color{c.theme.Rising, c.theme.Falling, c.theme.Unchanged}
	body := candleWidth(g.Time.Space())
	localX := g.Time.Center(last) - tile.left
	b := c.data.Bar(last)
	ink := colors[paintFor(b)]

	if g.PriceBottom > g.PriceTop {
		clip(d, 0, g.PriceTop, tile.width, g.PriceBottom-g.PriceTop)
		if c.priceStyle == "" || c.priceStyle == PriceCandles {
			d.SetFillColor(ink)
			if high, low := py(b.High), py(b.Low); low > high {
				fill(d, localX-.5, high, 1, low-high)
			}
			yo, yc := py(b.Open), py(b.Close)
			fill(d, localX-body/2, min(yo, yc), body, max(1, math.Abs(yc-yo)))
		} else if c.priceStyle == PriceArea {
			areaFrom := max(r.From, last-1)
			c.recordStyledPrice(d, g, Range{From: areaFrom, To: last + 1}, body, py, colors, tile.left, areaFrom > r.From)
		} else {
			c.recordStyledPrice(d, g, Range{From: last, To: last + 1}, body, py, colors, tile.left, last > r.From)
		}
		if !c.hideDefaultAverages && last > r.From {
			prev, current := c.data.Average(last-1), c.data.Average(last)
			for k, value := range current {
				if math.IsNaN(value) || math.IsNaN(prev[k]) {
					continue
				}
				d.SetStrokeColor(c.theme.Average[k]).SetLineWidth(1.3)
				line(d, g.Time.Center(last-1)-tile.left, py(prev[k]), localX, py(value))
			}
		}
		if c.averagePriceLineVisible && last > r.From {
			c.vwap.ensure(&c.data, c.options.Timezone)
			if prev, ok1 := c.vwap.value(last - 1); ok1 {
				if cur, ok2 := c.vwap.value(last); ok2 {
					d.SetStrokeColor(c.theme.Average[0]).SetLineWidth(1.3)
					line(d, g.Time.Center(last-1)-tile.left, py(prev), localX, py(cur))
				}
			}
		}
		d.Restore()
	}
	if volume > 0 && b.Volume > 0 && g.VolumeBottom > g.VolumeTop {
		clip(d, 0, g.VolumeTop, tile.width, g.VolumeBottom-g.VolumeTop)
		d.SetAlpha(.68).SetFillColor(ink)
		scale := volumeScale(volume, scales)
		y := scale.Y(b.Volume, g.VolumeTop, g.VolumeBottom)
		bottom := scale.Y(0, g.VolumeTop, g.VolumeBottom)
		fill(d, localX-body/2, y, body, bottom-y)
		d.Restore()
	}
	c.drawTailIndicators(d, g, r, tile, limits, volume, scales)
}

func (c *Chart) drawAxes(d *core.Drawing, g chartcore.Geometry, p chartcore.PriceScale, volume float64, scales map[PaneID]chartcore.PriceScale) {
	d.SetStrokeColor(c.theme.Grid).SetLineWidth(1).SetTextAlign(core.TextAlignStart).SetFillColor(c.theme.Muted)
	if g.PriceBottom > g.PriceTop {
		n := min(5, max(2, int((g.PriceBottom-g.PriceTop)/20)))
		values, count := chartcore.PriceTicks(p, n, math.Pow10(-c.precision))
		lastLabel := ""
		for _, value := range values[:count] {
			if label := c.axisPriceLabel(p, value); label != lastLabel {
				y := p.Y(value, g.PriceTop, g.PriceBottom)
				line(d, 0, y, g.Width, y)
				text(d, label, g.Width+5, y)
				lastLabel = label
			}
		}
	}
	line(d, g.Width, g.Top(), g.Width, g.Bottom())
	if g.VolumeBottom > g.VolumeTop {
		line(d, 0, g.VolumeTop, g.Width, g.VolumeTop)
		line(d, 0, g.VolumeBottom, g.Width, g.VolumeBottom)
		vs := volumeScale(volume, scales)
		text(d, briefVolume(vs.High), g.Width+5, g.VolumeTop+8)
		if vs.Low != 0 {
			text(d, briefVolume(vs.Low), g.Width+5, g.VolumeBottom-7)
		}
	}
	for _, pane := range g.Extra {
		scale := scaleForPane(PaneID(pane.ID), p, volume, scales)
		line(d, 0, pane.Top, g.Width, pane.Top)
		line(d, 0, pane.Bottom, g.Width, pane.Bottom)
		if scale.Low < 0 && scale.High > 0 {
			y := scale.Y(0, pane.Top, pane.Bottom)
			line(d, 0, y, g.Width, y)
		}
		text(d, shortNumber(scale.High), g.Width+5, pane.Top+8)
		text(d, shortNumber(scale.Low), g.Width+5, pane.Bottom-7)
	}

}

func (c *Chart) drawTimeAxis(d *core.Drawing, g chartcore.Geometry, y float64, r Range) {
	d.SetTextBaseline(core.BaselineMiddle).SetStrokeColor(c.theme.Grid).SetLineWidth(1).SetFillColor(c.theme.Muted)

	count := r.To - r.From
	n := min(count, min(8, int(g.Width/86)))
	if n == 0 {
		return
	}
	f := "01-02"
	if count > 1 && float64(c.data.Bar(r.To-1).Timestamp)-float64(c.data.Bar(r.From).Timestamp) < float64((48*time.Hour).Milliseconds()) {
		f = "01-02 15:04"
	}
	d.SetTextAlign(core.TextAlignCenter)
	for k := range n {
		i := r.From + count*(2*k+1)/(2*n)
		x := g.Time.Center(i)
		if x < 0 || x >= g.Width {
			continue
		}
		line(d, x, y, x, y+4)
		text(d, c.date(c.data.Bar(i).Timestamp, f), min(g.Width-36, max(36, x)), y+14)
	}
}

```

## File: rsi_wilder_test.go
```go
package klinechart

import (
	"math"
	"testing"
)

func rsiBars(closes []float64) []Bar {
	bars := historyBars(len(closes))
	for i, close := range closes {
		bars[i].Open, bars[i].Close, bars[i].Low, bars[i].High = close, close, close, close
	}
	return bars
}

func TestWilderRSIKeepsLegacyAndMatchesGolden(t *testing.T) {
	bars := rsiBars([]float64{100, 101, 100, 101, 100, 101, 100, 110, 105})
	app, c := withChart(t, bars[:8])
	app.Post(func() {
		for _, id := range []string{"RSI", "RSI-WILDER"} {
			if err := c.AddIndicator(id, id, PricePane); err != nil {
				t.Error(err)
			}
		}
		if _, ok := c.IndicatorValue("RSI-WILDER", bars[5].Timestamp, 0); ok {
			t.Error("should warm up for six price changes")
		}
		if got, ok := c.IndicatorValue("RSI-WILDER", bars[6].Timestamp, 0); !ok || got != 50 {
			t.Errorf("RSI seed = %v %v", got, ok)
		}
		if err := c.UpdateBar(bars[8]); err != nil {
			t.Error(err)
		}
		expect := func(id string, want float64) {
			t.Helper()
			if got, ok := c.IndicatorValue(id, bars[8].Timestamp, 0); !ok || math.Abs(got-want) > 1e-10 {
				t.Errorf("%s = %v want %v", id, got, want)
			}
		}
		expect("RSI", 100*12.0/19)
		expect("RSI-WILDER", 100*125.0/210)
		if err := c.SetData(rsiBars(make([]float64, 9))); err != nil {
			t.Error(err)
		}
		expect("RSI", 50)
		expect("RSI-WILDER", 100)
	})
}

func TestWilderRSIIncrementalValuesMatchCleanLoadForAllPeriods(t *testing.T) {
	input := make([]float64, 120)
	for i := range input {
		input[i] = 125 + 6*math.Sin(float64(i)/3) + float64(i)/16
	}
	bars := rsiBars(input)
	app, c := withChart(t, bars[15:100])
	app.Post(func() {
		if err := c.AddIndicator("wilder", "RSI-WILDER", PricePane); err != nil {
			t.Error(err)
		}
		if err := c.PrependHistory(bars[:15]); err != nil {
			t.Error(err)
		}
		for _, b := range bars[100:] {
			if err := c.UpdateBar(b); err != nil {
				t.Error(err)
			}
		}
		last := &bars[len(bars)-1]
		last.Close, last.High = last.Close+2, last.Close+2
		if err := c.UpdateBar(*last); err != nil {
			t.Error(err)
		}
		type sample struct {
			value float64
			valid bool
		}
		var values [120][3]sample
		for i, b := range bars {
			for j := range 3 {
				values[i][j].value, values[i][j].valid = c.IndicatorValue("wilder", b.Timestamp, j)
			}
		}
		if err := c.SetData(bars); err != nil {
			t.Error(err)
		}
		for i, b := range bars {
			for j, period := range []int{6, 12, 24} {
				got, ok := c.IndicatorValue("wilder", b.Timestamp, j)
				if (sample{got, ok}) != values[i][j] || ok != (i >= period) || (ok && (got < 0 || got > 100)) {
					t.Errorf("difference at %d/%d: incremental %v, clean %v / %v", i, period, values[i][j], got, ok)
				}
			}
		}
	})
}

```

## File: scale.go
```go
package klinechart

import (
	"errors"
	"fmt"
	"math"

	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// PriceScaleMode controls how the price pane maps prices to vertical coordinates.
type PriceScaleMode string

const (
	ScaleLinear  PriceScaleMode = "linear"
	ScaleLog     PriceScaleMode = "log"
	ScalePercent PriceScaleMode = "percent"
)

var ErrScaleMode = errors.New("invalid price scale mode")

// Valid reports whether m is a supported price axis scale mode.
func (m PriceScaleMode) Valid() bool {
	return m == ScaleLinear || m == ScaleLog || m == ScalePercent
}

// PriceScaleMode returns the active price pane vertical scale mode.
func (c *Chart) PriceScaleMode() PriceScaleMode {
	c.revision.Get()
	if c.priceScaleMode == "" {
		return ScaleLinear
	}
	return c.priceScaleMode
}

// SetPriceScaleMode switches the price pane between linear, logarithmic, and
// percentage axis modes without mutating stored OHLCV or drawing coordinates.
func (c *Chart) SetPriceScaleMode(mode PriceScaleMode) error {
	if !mode.Valid() {
		return ErrScaleMode
	}
	if c.PriceScaleMode() == mode {
		return nil
	}
	c.priceScaleMode = mode
	c.clearManualScale(PricePane)
	c.invalidate()
	return nil
}

func paddedPriceRange(low, high, precision float64, mode PriceScaleMode, percentBase float64) chartcore.PriceScale {
	if !chartcore.Finite(low) || !chartcore.Finite(high) {
		return chartcore.PriceScale{Low: 0, High: 1}
	}
	if mode == ScaleLog && low > 0 && high > 0 {
		logLow, logHigh := math.Log10(low), math.Log10(high)
		pad := (logHigh - logLow) * .08
		if pad == 0 {
			pad = .01
		}
		lo, hi := math.Pow(10, logLow-pad), math.Pow(10, logHigh+pad)
		if lo > 0 && hi > lo && chartcore.Finite(lo) && chartcore.Finite(hi) {
			return chartcore.PriceScale{Low: lo, High: hi, Mode: chartcore.ScaleModeLog}
		}
	}
	s := paddedRange(low, high, precision)
	if mode == ScalePercent && percentBase > 0 && chartcore.Finite(percentBase) {
		s.Mode = chartcore.ScaleModePercent
		s.Base = percentBase
	}
	return s
}

func (c *Chart) axisPriceLabel(scale chartcore.PriceScale, value float64) string {
	if scale.Mode == chartcore.ScaleModePercent && scale.Base > 0 && chartcore.Finite(scale.Base) {
		pct := (value/scale.Base - 1) * 100
		if !chartcore.Finite(pct) {
			return "—"
		}
		if math.Abs(pct) < 0.005 {
			return "0.00%"
		}
		return fmt.Sprintf("%+.2f%%", pct)
	}
	return c.price(value)
}

```

## File: series.go
```go
package klinechart

import (
	"errors"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

var ErrSeries = errors.New("invalid series or stale generation")

// Series identifies the host's current market symbol and interval. Interval
// specifies metadata: gaps are neither filled nor aggregated by the chart.
type Series struct {
	Symbol   string `json:"symbol"`
	Interval string `json:"interval"`
}

// SetSeries atomically validates and replaces data, returning a new feed
// generation. Host callbacks use that value to reject stale feed updates.
func (c *Chart) SetSeries(meta Series, bars []Bar) (uint64, error) {
	if !validLabel(meta.Symbol) || !validLabel(meta.Interval) {
		return c.generation, ErrSeries
	}
	if err := c.replaceData(meta, bars); err != nil {
		return c.generation, err
	}
	return c.generation, nil
}

// CurrentSeries returns the series identity and current feed generation.
func (c *Chart) CurrentSeries() (Series, uint64) {
	c.revision.Get()
	return c.series, c.generation
}

// UpdateSeries applies a live bar only to the specified generation.
func (c *Chart) UpdateSeries(generation uint64, b Bar) error {
	if generation == 0 || generation != c.generation {
		return ErrSeries
	}
	return c.UpdateBar(b)
}

// PrependSeries inserts a history page only for the specified generation.
func (c *Chart) PrependSeries(generation uint64, bars []Bar) error {
	if generation == 0 || generation != c.generation {
		return ErrSeries
	}
	return c.PrependHistory(bars)
}

// SetTheme replaces the visual theme without altering coordinates or data.
func (c *Chart) SetTheme(theme Theme) {
	if c.theme == theme {
		return
	}
	c.theme = theme
	c.cursorInk.Set(theme.Cursor)
	c.appearance.Update(func(x uint64) uint64 { return x + 1 })
	c.invalidate()
}

// SetTimezone changes only display labels. A nil timezone means UTC.
func (c *Chart) SetTimezone(tz *time.Location) {
	if tz == nil {
		tz = time.UTC
	}
	if c.options.Timezone != tz {
		c.options.Timezone = tz
		c.vwap.reset()
		c.appearance.Update(func(x uint64) uint64 { return x + 1 })
		c.invalidate()
	}
}

// SetPriceDecimals changes labels and, if necessary, the gutter and flat-price range.
func (c *Chart) SetPriceDecimals(decimals int) {
	decimals = min(12, max(0, decimals))
	if c.precision == decimals {
		return
	}
	c.precision = decimals
	c.appearance.Update(func(x uint64) uint64 { return x + 1 })
	c.window.Resize(chartcore.PlotWidth(float64(c.bounds.Width), float64(c.bounds.Height), decimals))
	c.invalidate()
}

// LightTheme returns a light palette with red up and green down.
func LightTheme() Theme {
	c := func(hex uint32) core.Color { return core.RGBA(hex, 1) }
	return Theme{c(0xfcfdff), c(0xdde4ee), c(0x182536), c(0x52637b), c(0xb92f40), c(0x107f5e), c(0x5c6981), c(0x415775), c(0xe7edf7),
		[3]core.Color{c(0x986000), c(0x0558b1), c(0x7932ab)}}
}

// ValidateData checks sorted, finite OHLCV rows without modifying a chart.
func ValidateData(bars []Bar) error { return chartcore.Validate(bars) }

```

## File: style.go
```go
package klinechart

import (
	"errors"
	"math"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// PriceStyle changes only the native price glyphs. Axes, time anchors, values,
// overlays and the OHLCV cursor always refer to the original OHLCV data.
type PriceStyle string

const (
	PriceCandles PriceStyle = "candle"
	PriceHollow  PriceStyle = "hollow"
	PriceOHLC    PriceStyle = "ohlc"
	PriceLine    PriceStyle = "line"
	PriceArea    PriceStyle = "area"
)

func (s PriceStyle) Valid() bool {
	return s == PriceCandles || s == PriceHollow || s == PriceOHLC || s == PriceLine || s == PriceArea
}
func (c *Chart) PriceStyle() PriceStyle {
	c.revision.Get()
	if c.priceStyle == "" {
		return PriceCandles
	}
	return c.priceStyle
}
func (c *Chart) SetPriceStyle(s PriceStyle) error {
	if !s.Valid() {
		return errors.New("invalid price style")
	}
	if c.priceStyle != s {
		c.priceStyle = s
		c.invalidate()
	}
	return nil
}

// recordStyledPrice handles both global and clipped tail coordinates. A line
// continues from the previous bar when the last bar lives on a separate tile.
func (c *Chart) recordStyledPrice(d *core.Drawing, g chartcore.Geometry, r Range, body float64, py func(float64) float64, colors [3]core.Color, offset float64, connect bool) {
	if r.From >= r.To {
		return
	}
	x := func(i int) float64 { return g.Time.Center(i) - offset }
	if c.priceStyle == PriceLine || c.priceStyle == PriceArea {
		start := r.From
		if connect && r.From > 0 {
			start--
		}
		if c.priceStyle == PriceArea && r.To-start >= 2 {
			d.Save()
			d.SetFillColor(c.theme.Average[1]).SetAlpha(.16).BeginPath()
			bottom := float32(g.PriceBottom)
			d.MoveTo(float32(x(start)), bottom)
			for i := start; i < r.To; i++ {
				d.LineTo(float32(x(i)), float32(py(c.data.Bar(i).Close)))
			}
			d.LineTo(float32(x(r.To-1)), bottom)
			d.ClosePath().Fill()
			d.Restore()
		}
		d.SetStrokeColor(c.theme.Average[1]).SetLineWidth(1.5).BeginPath()
		for i := start; i < r.To; i++ {
			xx, yy := float32(x(i)), float32(py(c.data.Bar(i).Close))
			if i == start {
				d.MoveTo(xx, yy)
			} else {
				d.LineTo(xx, yy)
			}
		}
		d.Stroke()
		if r.To-start == 1 {
			d.SetFillColor(c.theme.Average[1])
			fill(d, x(start)-1, py(c.data.Bar(start).Close)-1, 2, 2)
		}
		return
	}
	for slot, ink := range colors {
		d.SetStrokeColor(ink).SetLineWidth(1).BeginPath()
		for i := r.From; i < r.To; i++ {
			b := c.data.Bar(i)
			if paintFor(b) != candlePaint(slot) {
				continue
			}
			xx := x(i)
			hi, lo, op, cl := py(b.High), py(b.Low), py(b.Open), py(b.Close)
			seg := func(x1, y1, x2, y2 float64) { d.MoveTo(float32(x1), float32(y1)).LineTo(float32(x2), float32(y2)) }
			if c.priceStyle == PriceOHLC {
				seg(xx, hi, xx, lo)
				seg(xx-body/2, op, xx, op)
				seg(xx, cl, xx+body/2, cl)
				continue
			}
			top, bot := min(op, cl), max(op, cl)
			seg(xx, hi, xx, top)
			seg(xx, bot, xx, lo)
			if bot-top < 1 {
				seg(xx-body/2, top, xx+body/2, top)
			} else {
				d.Rect(float32(xx-body/2), float32(top), float32(body), float32(math.Max(1, bot-top)))
			}
		}
		d.Stroke()
	}
}

```

## File: v02_display_test.go
```go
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

```

## File: v02_history_test.go
```go
package klinechart_test

import (
	"errors"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

func TestV02HostPaginationRejectsLateSameGenerationAndAnchorsTwoPages(t *testing.T) {
	bars := make([]chart.Bar, 360)
	for i := range bars {
		bars[i] = chart.Bar{Timestamp: int64(i+1) * 60000, Open: 100, High: 104, Low: 97, Close: 101, Volume: 8000}
	}
	var c *chart.Chart
	var epoch uint64
	var requests []chart.HistoryRequest
	var firstWhere float64
	anchor := chart.DataPoint{Pane: chart.PricePane, Timestamp: bars[160].Timestamp, Value: 101}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = chart.New(cx, chart.Options{Height: 480})
		c.SetRightOffsetBars(8)
		var err error
		epoch, err = c.SetSeries(chart.Series{Symbol: "EXTERNAL", Interval: "1m"}, bars[100:310])
		if err != nil {
			t.Error(err)
		}
		c.SetHistoryHandler(30, func(req chart.HistoryRequest) { requests = append(requests, req) })
		return c.View()
	}, nsgotest.Size(930, 510))
	app.Settle()
	if len(requests) != 0 {
		t.Fatal("mount requested history without a gesture")
	}
	app.Post(func() { c.PanBars(-1000); c.ZoomAt(80, 0) })
	app.Resize(960, 520)
	app.Settle()
	if len(requests) != 0 {
		t.Fatal("layout, zoom, or programmatic pan requested a page")
	}
	drag := func() {
		app.DragAt("id:klinechart", core.Point{X: 240, Y: 145}, core.Point{X: 30}, core.Point{X: 70}, core.Point{X: 130})
		app.Settle()
	}
	drag()
	if len(requests) != 1 || requests[0].EarliestTime != bars[100].Timestamp {
		t.Fatalf("left-edge gesture did not queue the right page: %+v", requests)
	}
	drag()
	if len(requests) != 1 {
		t.Fatal("overlapping automatic history requests")
	}
	a := requests[0]
	app.Post(func() {
		if c.RequestHistory() || !c.FailHistory(a.RequestID) {
			t.Error("pending request not single-flight")
		}
		if p, ok := c.DataToScreen(anchor); !ok {
			t.Error("anchor missing")
		} else {
			firstWhere = p.X
		}
		if !c.RequestHistory() {
			t.Error("manual retry did not queue")
		}
	})
	app.Settle()
	b := requests[1]
	app.Post(func() {
		if a.Generation != b.Generation || a.RequestID == b.RequestID {
			t.Error("retry did not change the request token")
		}
		if err := c.ApplyHistoryPage(a.RequestID, bars[:30], true); !errors.Is(err, chart.ErrHistoryRequest) {
			t.Errorf("older same-generation page accepted: %v", err)
		}
		if _, ok := c.DataToScreen(chart.DataPoint{Pane: chart.PricePane, Timestamp: bars[29].Timestamp, Value: 101}); ok {
			t.Error("stale page mutated the public series")
		}
		if err := c.ApplyHistoryPage(b.RequestID, bars[60:100], true); err != nil {
			t.Error(err)
		}
		if !c.RequestHistory() {
			t.Error("second page not allowed")
		}
	})
	app.Settle()
	page2 := requests[2]
	app.Post(func() {
		if err := c.ApplyHistoryPage(page2.RequestID, bars[20:60], true); err != nil {
			t.Error(err)
		}
		if anchorPos, ok := c.DataToScreen(anchor); !ok || math.Abs(anchorPos.X-firstWhere) > 1 {
			t.Errorf("two prepends moved timestamp anchor %v to %v (convertible %v)", firstWhere, anchorPos.X, ok)
		}
		if !c.RequestHistory() {
			t.Error("third page not allowed")
		}
	})
	app.Settle()
	pending := requests[3]
	app.Post(func() {
		_, err := c.SetSeries(chart.Series{Symbol: "EXTERNAL", Interval: "5m"}, bars[230:])
		if err != nil {
			t.Error(err)
		}
		if err = c.ApplyHistoryPage(pending.RequestID, bars[:20], false); !errors.Is(err, chart.ErrHistoryRequest) {
			t.Error("old series page was not rejected", err)
		}
		if epoch == 0 || !c.RequestHistory() {
			t.Error("new series was not rearmed")
		}
	})
	app.Settle()
	pending = requests[4]
	app.Post(func() {
		if err := c.ApplyHistoryPage(pending.RequestID, nil, false); err != nil || c.RequestHistory() {
			t.Error("empty final page failed to mark exhaustion", err)
		}
	})
	app.Settle()
}

func TestV02ManualPrependInvalidatesQueuedRequestAndInvalidPagesDoNotMuteProvider(t *testing.T) {
	bars := make([]chart.Bar, 100)
	for i := range bars {
		bars[i] = chart.Bar{Timestamp: int64(i+1) * 60000, Open: 4, High: 9, Low: 1, Close: 6, Volume: 50}
	}
	var c *chart.Chart
	var generation uint64
	var seen []chart.HistoryRequest
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = chart.New(cx, chart.Options{})
		var err error
		generation, err = c.SetSeries(chart.Series{Symbol: "EXT", Interval: "1m"}, bars[45:])
		if err != nil {
			t.Error(err)
		}
		c.SetHistoryHandler(0, func(req chart.HistoryRequest) { seen = append(seen, req) })
		return c.View()
	}, nsgotest.Size(800, 430))
	app.Post(func() {
		if !c.RequestHistory() {
			t.Error("manual only handler did not queue")
		}
		if err := c.PrependSeries(generation, bars[30:45]); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if len(seen) != 0 {
		t.Fatalf("cancelled queued request called provider: %v", seen)
	}
	app.Post(func() {
		if !c.RequestHistory() {
			t.Error("manual next page did not queue")
		}
	})
	app.Settle()
	app.Post(func() {
		if err := c.ApplyHistoryPage(seen[0].RequestID, nil, true); !errors.Is(err, chart.ErrHistoryPage) {
			t.Error("empty nonterminal page accepted", err)
		}
		if !c.RequestHistory() {
			t.Error("invalid page stopped retry")
		}
	})
	app.Settle()
	app.Post(func() {
		if err := c.ApplyHistoryPage(seen[1].RequestID, bars[25:34], true); !errors.Is(err, chart.ErrBarOrder) {
			t.Error("overlap did not fail", err)
		}
		if !c.RequestHistory() {
			t.Error("overlap stopped retry")
		}
	})
	app.Settle()
}

```

## File: v02_legend_test.go
```go
package klinechart

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestV02LegendTracksValueNotOnlyIndex(t *testing.T) {
	bars := historyBars(180)
	fixture := len(bars) - 1
	for i := range bars {
		bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close = 100, 105, 95, 100
	}
	app, c := withChart(t, bars)
	var last core.Points
	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "legend-macd", Label: "MACD"}); err != nil {
			t.Error(err)
		}
		if err := c.AddIndicator("legend-macd", "MACD", "legend-macd"); err != nil {
			t.Error(err)
		}
		c.SetPaneLegendsVisible(true)
		last = core.Points(c.geometry(c.bounds).Time.Center(fixture))
	})
	app.Settle()
	base := app.Find("id:klinechart-plot").Drawing
	app.HoverAt("id:klinechart", core.Point{X: last, Y: 100})
	legend := app.Find("id:klinechart-legends-price").Drawing
	if !hasDrawText(legend, func(s string) bool { return s == "C 100.00" }) {
		t.Fatal("legend does not reflect selected bar")
	}
	app.HoverAt("id:klinechart", core.Point{X: last, Y: 155})
	if app.Find("id:klinechart-legends-price").Drawing != legend ||
		app.Find("id:klinechart-plot").Drawing != base || len(app.Query("id:klinechart-cursor-indicators")) != 0 {
		t.Fatal("vertical cursor movement rerecorded the legend/base or left duplicate readout")
	}
	b := bars[fixture]
	b.Close = 101
	app.Post(func() {
		if err := c.UpdateBar(b); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if now := app.Find("id:klinechart-legends-price").Drawing; now == legend ||
		!hasDrawText(now, func(s string) bool { return s == "C 101.00" }) {
		t.Fatal("same-index update failed to change actual legend data")
	}
	app.HoverAt("id:klinechart", core.Point{X: last, Y: 3})
	app.Post(func() { c.PanBars(-40) })
	app.Settle()
	base = app.Find("id:klinechart-plot").Drawing
	b.Timestamp += 60000
	b.Close = 102
	app.Post(func() {
		if err := c.UpdateBar(b); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if now := app.Find("id:klinechart-legends-price").Drawing; !hasDrawText(now, func(s string) bool { return s == "C 102.00" }) ||
		app.Find("id:klinechart-plot").Drawing != base {
		t.Fatal("historical view failed to update the latest fallback without repainting")
	}
	if !hasDrawText(app.Find("id:klinechart-legends-0").Drawing, func(s string) bool { return strings.HasPrefix(s, "DIF ") }) {
		t.Fatal("custom-pane legend missing actual MACD data")
	}
}

func TestV02LegendShowsWarmupAndRespectsHiddenMA(t *testing.T) {
	app, c := withChart(t, historyBars(4))
	app.Post(func() { c.SetPaneLegendsVisible(true) })
	app.Settle()
	id := "id:klinechart-legends-price"
	if !hasDrawText(app.Find(id).Drawing, func(s string) bool { return s == "MA20 —" }) {
		t.Fatal("MA warm-up not distinguished from zero")
	}
	app.Post(func() { c.SetDefaultAveragesVisible(false) })
	app.Settle()
	if hasDrawText(app.Find(id).Drawing, func(s string) bool { return strings.HasPrefix(s, "MA20 ") }) {
		t.Fatal("hidden MA remains in legend")
	}
}

```

## File: v02_price_test.go
```go
package klinechart

import (
	"github.com/nsgo-dev/nsgo/core"
	"testing"
)

func TestV02LatestLineUsesOffscreenCloseWithoutChangingHistoricalPlot(t *testing.T) {
	bars := historyBars(240)
	for i := range bars {
		bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close = 100, 105, 95, 100
	}
	n := len(bars) - 1
	bars[n].Open, bars[n].Close = 104, 102 // falling candle, rising from prior close
	app, c := withChart(t, bars)
	var pos core.Point
	app.Post(func() {
		c.SetCursorAxisBadgesVisible(true)
		c.SetLastPriceLineVisible(true)
		c.PanBars(-45)
		fr := c.lastPrice.Get()
		if fr.value.paint.label != "102.00" || fr.ink.color != c.theme.Rising {
			t.Errorf("wanted global close rising from prior close, got %+v", fr)
		}
		g := c.geometry(c.bounds)
		pos = core.Point{X: core.Points(g.Time.Center(g.Time.Visible().From + 3)), Y: core.Points(fr.y)}
	})
	app.Settle()
	base := app.Find("id:klinechart-plot").Drawing
	app.HoverAt("id:klinechart", pos)
	if len(app.Query("id:klinechart-last-price-value")) != 0 || len(app.Query("id:klinechart-last-price")) != 1 {
		t.Fatal("cursor collision did not hide just the price badge")
	}
	app.HoverAt("id:klinechart", core.Point{X: pos.X, Y: 4})
	b := bars[n]
	b.Close = 99
	app.Post(func() {
		if err := c.UpdateBar(b); err != nil {
			t.Error(err)
		}
		fr := c.lastPrice.Get()
		if fr.value.paint.label != "99.00" || fr.ink.color != c.theme.Falling || c.FollowingLatest() {
			t.Errorf("last price was stale or incorrectly followed: %+v", fr)
		}
	})
	app.Settle()
	if app.Find("id:klinechart-plot").Drawing != base {
		t.Fatal("offscreen last-price update redrew the base")
	}
	b.High, b.Close = 190, 180
	app.Post(func() {
		if err := c.UpdateBar(b); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if len(app.Query("id:klinechart-last-price")) != 0 || app.Find("id:klinechart-plot").Drawing != base {
		t.Fatal("out-of-range latest value expanded the historic chart or left its line visible")
	}
}

```

## File: v03_area_zoom_test.go
```go
package klinechart

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestV03PriceAreaAcrossScalesTailAndPan(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars)

	app.Post(func() {
		if err := c.SetPriceStyle(PriceArea); err != nil {
			t.Fatal(err)
		}
		if c.PriceStyle() != PriceArea {
			t.Fatalf("PriceStyle() = %q, want %q", c.PriceStyle(), PriceArea)
		}
	})
	app.Settle()

	for _, mode := range []PriceScaleMode{ScaleLinear, ScaleLog, ScalePercent} {
		app.Post(func() {
			if err := c.SetPriceScaleMode(mode); err != nil {
				t.Fatalf("SetPriceScaleMode(%v): %v", mode, err)
			}
			// Pan exercises panSlab with PriceArea, then return to latest to exercise drawTail.
			c.pointerPan(-10)
			c.finishPan()
			c.ScrollToLatest()
			// Live same-bar update exercises drawTail with PriceArea non-overlapping clip.
			last := bars[len(bars)-1]
			last.Close += 0.25
			if err := c.UpdateBar(last); err != nil {
				t.Fatalf("UpdateBar(%v): %v", mode, err)
			}
		})
		app.Settle()
		if app.Find("id:klinechart-plot").Drawing == nil || app.Find("id:klinechart-tail").Drawing == nil {
			t.Fatalf("mode %v: missing plot or tail drawing for PriceArea", mode)
		}
	}
}

func TestV03LazyDailyVWAPAndTimezoneBoundary(t *testing.T) {
	// 4 hourly bars crossing UTC midnight: 22:00, 23:00 (Day 1), 00:00, 01:00 (Day 2).
	base := time.Date(2026, 6, 1, 22, 0, 0, 0, time.UTC)
	bars := []Bar{
		{Timestamp: base.UnixMilli(), Open: 10, High: 12, Low: 9, Close: 11, Volume: 100},                 // typical=10.6667
		{Timestamp: base.Add(time.Hour).UnixMilli(), Open: 11, High: 14, Low: 10, Close: 13, Volume: 300}, // typical=12.3333
		{Timestamp: base.Add(2 * time.Hour).UnixMilli(), Open: 20, High: 22, Low: 19, Close: 21, Volume: 0},
		{Timestamp: base.Add(3 * time.Hour).UnixMilli(), Open: 21, High: 25, Low: 20, Close: 23, Volume: 0},
	}
	app, c := withChart(t, bars)

	app.Post(func() {
		// Disabled by default -> zero allocation.
		if c.AveragePriceLineVisible() {
			t.Fatal("AveragePriceLineVisible should default to false")
		}
		if c.vwap.values != nil {
			t.Fatal("vwap buffer must stay nil while disabled")
		}
		c.SetAveragePriceLineVisible(true)
	})
	app.Settle()

	app.Post(func() {
		if len(c.vwap.values) != len(bars) {
			t.Fatalf("len(vwap) = %d, want %d", len(c.vwap.values), len(bars))
		}
		// Day 1 bar 1: ((12+9+11)/3*100 + (14+10+13)/3*300) / 400
		want1 := (((12.0+9+11)/3)*100 + ((14.0+10+13)/3)*300) / 400
		if diff := math.Abs(c.vwap.values[1] - want1); diff > 1e-9 {
			t.Errorf("vwap[1] = %g, want %g", c.vwap.values[1], want1)
		}
		// Day 2 (UTC midnight reset) with zero volume falls back to cumulative close average.
		if diff := math.Abs(c.vwap.values[2] - 21.0); diff > 1e-9 {
			t.Errorf("vwap[2] = %g, want 21", c.vwap.values[2])
		}
		if diff := math.Abs(c.vwap.values[3] - 22.0); diff > 1e-9 {
			t.Errorf("vwap[3] = %g, want 22", c.vwap.values[3])
		}

		// Same-bar UpdateBar updates last VWAP in place.
		b := bars[3]
		b.Close = 25
		if err := c.UpdateBar(b); err != nil {
			t.Fatal(err)
		}
		if diff := math.Abs(c.vwap.values[3] - 23.0); diff > 1e-9 {
			t.Errorf("after UpdateBar vwap[3] = %g, want 23", c.vwap.values[3])
		}

		// Switching timezone to UTC+8 puts all 4 bars on the SAME local day (06:00~09:00),
		// so bar 2 no longer resets at UTC midnight!
		c.SetTimezone(time.FixedZone("UTC+8", 8*3600))
	})
	app.Settle()

	app.Post(func() {
		if math.Abs(c.vwap.values[2]-21.0) < 1.0 {
			t.Errorf("UTC+8 should not reset VWAP at UTC midnight: vwap[2]=%g", c.vwap.values[2])
		}
		// Turning off releases memory back to nil.
		c.SetAveragePriceLineVisible(false)
		if c.vwap.values != nil {
			t.Error("disabling average price line did not release vwap buffer")
		}
	})
	app.Settle()
}

func TestV03BoxZoomAndWheelSensitivity(t *testing.T) {
	bars := historyBars(200)
	app, c := withChart(t, bars)

	app.Post(func() {
		// Wheel zoom sensitivity defaults & clamping.
		if got := c.WheelZoomSensitivity(); got != 1.0 {
			t.Errorf("default WheelZoomSensitivity = %g, want 1.0", got)
		}
		c.SetWheelZoomSensitivity(10)
		if got := c.WheelZoomSensitivity(); got != 4.0 {
			t.Errorf("clamped max WheelZoomSensitivity = %g, want 4.0", got)
		}
		c.SetWheelZoomSensitivity(0.05)
		if got := c.WheelZoomSensitivity(); got != 0.25 {
			t.Errorf("clamped min WheelZoomSensitivity = %g, want 0.25", got)
		}
		c.SetWheelZoomSensitivity(math.NaN())
		if got := c.WheelZoomSensitivity(); got != 0.25 {
			t.Errorf("NaN should not overwrite sensitivity, got %g", got)
		}
		c.SetWheelZoomSensitivity(1.5)

		// BeginBoxZoom + drag zooms onto selected range [from, to] within <= 1 bar error
		// (50 bars -> ~22 pt/bar, within [minSpace=2, maxSpace=36]).
		g := c.geometry(c.bounds)
		vis := g.Time.Visible()
		wantFrom := vis.From + 10
		wantTo := vis.From + 59
		x1 := g.Time.Center(wantFrom)
		x2 := g.Time.Center(wantTo)
		y := (g.PriceTop + g.PriceBottom) / 2

		c.BeginBoxZoom()
		if !c.BoxZoomActive() {
			t.Fatal("BeginBoxZoom should mark BoxZoomActive true")
		}
		if !c.dragBoxZoom(core.PanEvent{
			Phase:    core.GestureBegan,
			Position: core.Point{X: core.Points(x1), Y: core.Points(y)},
		}) {
			t.Fatal("dragBoxZoom did not claim armed gesture")
		}
		c.dragBoxZoom(core.PanEvent{
			Phase:       core.GestureChanged,
			Position:    core.Point{X: core.Points(x2), Y: core.Points(y)},
			Translation: core.Point{X: core.Points(x2 - x1)},
		})
		if !c.boxZoomOverlay.Get().shown {
			t.Error("box zoom overlay should be visible during drag")
		}
		c.dragBoxZoom(core.PanEvent{
			Phase:       core.GestureEnded,
			Position:    core.Point{X: core.Points(x2), Y: core.Points(y)},
			Translation: core.Point{X: core.Points(x2 - x1)},
		})
		if c.BoxZoomActive() || c.boxZoomOverlay.Get().shown {
			t.Error("box zoom should disarm and hide overlay on release")
		}
		if c.FollowingLatest() {
			t.Error("box zoom should exit follow mode")
		}
		after := c.VisibleRange()
		if math.Abs(float64(after.From-wantFrom)) > 1 || math.Abs(float64((after.To-1)-wantTo)) > 1 {
			t.Errorf("box zoom range = [%d,%d), want ~[%d,%d]", after.From, after.To, wantFrom, wantTo)
		}

		// CancelBoxZoom works cleanly.
		c.BeginBoxZoom()
		if !c.CancelBoxZoom() || c.BoxZoomActive() {
			t.Error("CancelBoxZoom failed")
		}
		if c.CancelBoxZoom() {
			t.Error("second CancelBoxZoom should return false")
		}

		// Shift + drag triggers box zoom without BeginBoxZoom.
		c.ScrollToLatest()
		g2 := c.geometry(c.bounds)
		vis2 := g2.Time.Visible()
		sx1 := g2.Time.Center(vis2.From + 5)
		sx2 := g2.Time.Center(vis2.From + 15)
		c.shiftHeld = true
		if !c.dragBoxZoom(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(sx1), Y: core.Points(y)}}) {
			t.Fatal("Shift + drag did not start box zoom")
		}
		c.dragBoxZoom(core.PanEvent{Phase: core.GestureEnded, Position: core.Point{X: core.Points(sx2), Y: core.Points(y)}, Translation: core.Point{X: core.Points(sx2 - sx1)}})
		c.shiftHeld = false
		if c.FollowingLatest() {
			t.Error("Shift + drag box zoom did not zoom into historical range")
		}
	})
	app.Settle()

	if len(app.Query("id:klinechart-box-zoom")) != 0 {
		t.Error("idle chart should have zero box-zoom overlay nodes")
	}
}

```

## File: v03_axis_interaction_test.go
```go
package klinechart

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestV03AxisDragScalesPanesIndependentlyAndLocksDuringPan(t *testing.T) {
	bars := historyBars(240)
	for i := range bars {
		v := 100.0 + float64(i)*0.5
		bars[i].Open = v - 1
		bars[i].High = v + 3
		bars[i].Low = v - 3
		bars[i].Close = v
		bars[i].Volume = 1000 + float64(i%50)*200
	}
	app, c := withChart(t, bars)

	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "macd", Label: "MACD"}); err != nil {
			t.Fatal(err)
		}
		if err := c.AddIndicator("macd", "MACD", "macd"); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()

	app.Post(func() {
		if !c.PaneAutoScale(PricePane) || !c.PaneAutoScale(VolumePane) || !c.PaneAutoScale("macd") {
			t.Fatal("all panes should start in auto-scale mode")
		}
		if c.PaneAutoScale("missing") {
			t.Error("unknown pane should report false")
		}
		if c.ResetPaneScale(PricePane) || c.ResetAllPaneScales() {
			t.Error("resetting already-auto pane should return false")
		}

		f0 := c.displayFrame()
		g := f0.geometry
		axisX := g.Width + 12

		// 1. Drag PricePane right axis downward (+140 px -> expand span by ~e).
		priceMidY := (g.PriceTop + g.PriceBottom) / 2
		origPriceSpan := f0.price.High - f0.price.Low
		origVis := c.VisibleRange()
		dragRightAxis := func(startY, dy float64) {
			if !c.dragAxis(core.PanEvent{
				Phase:    core.GestureBegan,
				Position: core.Point{X: core.Points(axisX), Y: core.Points(startY)},
			}) {
				t.Fatalf("dragAxis did not claim right-axis gesture at y=%g", startY)
			}
			c.dragAxis(core.PanEvent{
				Phase:       core.GestureChanged,
				Position:    core.Point{X: core.Points(axisX), Y: core.Points(startY + dy)},
				Translation: core.Point{Y: core.Points(dy)},
			})
			c.dragAxis(core.PanEvent{
				Phase:       core.GestureEnded,
				Position:    core.Point{X: core.Points(axisX), Y: core.Points(startY + dy)},
				Translation: core.Point{Y: core.Points(dy)},
			})
		}

		dragRightAxis(priceMidY, 140)
		if c.PaneAutoScale(PricePane) {
			t.Error("PricePane should be manual after right-axis drag")
		}
		if !c.PaneAutoScale(VolumePane) || !c.PaneAutoScale("macd") {
			t.Error("dragging PricePane axis must not affect VolumePane or macd")
		}
		if c.VisibleRange() != origVis {
			t.Error("right-axis drag must not pan X viewport")
		}
		f1 := c.displayFrame()
		newPriceSpan := f1.price.High - f1.price.Low
		if ratio := newPriceSpan / origPriceSpan; math.Abs(ratio-math.E) > 0.05 {
			t.Errorf("PricePane span ratio = %g, want ~e (%g)", ratio, math.E)
		}

		// Horizontal pan must keep the locked PricePane scale unchanged.
		lockedPrice := f1.price
		c.pointerPan(-40)
		if got := c.displayFrame().price; got != lockedPrice {
			t.Errorf("PricePane manual scale drifted during pan: got %+v, want %+v", got, lockedPrice)
		}
		c.finishPan()
		if got := c.displayFrame().price; got != lockedPrice {
			t.Errorf("PricePane manual scale drifted after finishPan: got %+v, want %+v", got, lockedPrice)
		}

		// 2. Drag VolumePane right axis upward (-70 px -> shrink High, Low stays 0).
		volMidY := (g.VolumeTop + g.VolumeBottom) / 2
		origVolHigh := f1.volume
		dragRightAxis(volMidY, -70)
		if c.PaneAutoScale(VolumePane) {
			t.Error("VolumePane should be manual after drag")
		}
		f2 := c.displayFrame()
		vs := volumeScale(f2.volume, f2.scales)
		if vs.Low != 0 || vs.High >= origVolHigh {
			t.Errorf("VolumePane drag should pin Low=0 and shrink High: got %+v (orig High=%g)", vs, origVolHigh)
		}

		// 3. Drag MACD custom pane right axis downward (+70 px).
		macdBounds, ok := g.Bounds("macd")
		if !ok {
			t.Fatal("missing macd bounds")
		}
		origMacd := f2.scales["macd"]
		dragRightAxis((macdBounds.Top+macdBounds.Bottom)/2, 70)
		if c.PaneAutoScale("macd") {
			t.Error("macd pane should be manual after drag")
		}
		f3 := c.displayFrame()
		if f3.scales["macd"].High-f3.scales["macd"].Low <= origMacd.High-origMacd.Low {
			t.Errorf("macd span did not expand: before=%+v after=%+v", origMacd, f3.scales["macd"])
		}

		// ResetPaneScale resets only one pane; ResetAllPaneScales resets the rest.
		if !c.ResetPaneScale(VolumePane) || !c.PaneAutoScale(VolumePane) {
			t.Error("ResetPaneScale(VolumePane) failed")
		}
		if c.PaneAutoScale(PricePane) || c.PaneAutoScale("macd") {
			t.Error("ResetPaneScale(VolumePane) affected other panes")
		}
		if !c.ResetAllPaneScales() || !c.PaneAutoScale(PricePane) || !c.PaneAutoScale("macd") {
			t.Error("ResetAllPaneScales failed")
		}
	})
	app.Settle()
}

func TestV03AxisDoubleClickResetAndLifecycle(t *testing.T) {
	bars := historyBars(120)
	for i := range bars {
		v := 50.0 * math.Pow(1.02, float64(i))
		bars[i].Open = v * 0.99
		bars[i].High = v * 1.02
		bars[i].Low = v * 0.98
		bars[i].Close = v
	}
	app, c := withChart(t, bars)

	app.Post(func() {
		if err := c.SetPriceScaleMode(ScaleLog); err != nil {
			t.Fatal(err)
		}
		f := c.displayFrame()
		g := f.geometry
		axisPt := PlotPoint{X: g.Width + 10, Y: (g.PriceTop + g.PriceBottom) / 2}

		// Log-mode right-axis drag keeps positive bounds in log space.
		c.dragAxis(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(axisPt.X), Y: core.Points(axisPt.Y)}})
		c.dragAxis(core.PanEvent{Phase: core.GestureChanged, Position: core.Point{X: core.Points(axisPt.X), Y: core.Points(axisPt.Y + 100)}, Translation: core.Point{Y: 100}})
		c.dragAxis(core.PanEvent{Phase: core.GestureEnded, Position: core.Point{X: core.Points(axisPt.X), Y: core.Points(axisPt.Y + 100)}, Translation: core.Point{Y: 100}})
		if c.PaneAutoScale(PricePane) {
			t.Fatal("expected PricePane manual in log mode")
		}
		if p := c.displayFrame().price; p.Low <= 0 || p.High <= p.Low {
			t.Fatalf("invalid log manual scale: %+v", p)
		}

		// Two clicks > 350ms apart must NOT reset.
		t0 := time.Now()
		if !c.pressAxis(axisPt, t0) {
			t.Fatal("right-axis click should be consumed")
		}
		c.pressAxis(axisPt, t0.Add(500*time.Millisecond))
		if c.PaneAutoScale(PricePane) {
			t.Error("slow second click should not reset manual scale")
		}

		// Two clicks <= 350ms and <= 6pt apart MUST reset.
		c.pressAxis(PlotPoint{X: axisPt.X + 2, Y: axisPt.Y + 2}, t0.Add(650*time.Millisecond))
		if !c.PaneAutoScale(PricePane) {
			t.Error("double-click on right axis did not reset manual scale")
		}

		// GestureCancelled restores prior auto state.
		c.dragAxis(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(axisPt.X), Y: core.Points(axisPt.Y)}})
		c.dragAxis(core.PanEvent{Phase: core.GestureChanged, Position: core.Point{X: core.Points(axisPt.X), Y: core.Points(axisPt.Y - 80)}, Translation: core.Point{Y: -80}})
		if c.PaneAutoScale(PricePane) {
			t.Error("expected manual scale during active drag")
		}
		c.dragAxis(core.PanEvent{Phase: core.GestureCancelled, Position: core.Point{X: core.Points(axisPt.X), Y: core.Points(axisPt.Y - 80)}})
		if !c.PaneAutoScale(PricePane) {
			t.Error("GestureCancelled should restore prior auto-scale state")
		}

		// SetPriceScaleMode clears PricePane manual scale; SetData clears all manual scales.
		c.dragAxis(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(axisPt.X), Y: core.Points(axisPt.Y)}})
		c.dragAxis(core.PanEvent{Phase: core.GestureEnded, Position: core.Point{X: core.Points(axisPt.X), Y: core.Points(axisPt.Y + 60)}, Translation: core.Point{Y: 60}})
		if err := c.SetPriceScaleMode(ScaleLinear); err != nil {
			t.Fatal(err)
		}
		if !c.PaneAutoScale(PricePane) {
			t.Error("SetPriceScaleMode should reset PricePane manual scale")
		}

		volPt := PlotPoint{X: g.Width + 10, Y: (g.VolumeTop + g.VolumeBottom) / 2}
		c.dragAxis(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(volPt.X), Y: core.Points(volPt.Y)}})
		c.dragAxis(core.PanEvent{Phase: core.GestureEnded, Position: core.Point{X: core.Points(volPt.X), Y: core.Points(volPt.Y + 60)}, Translation: core.Point{Y: 60}})
		if c.PaneAutoScale(VolumePane) {
			t.Fatal("expected VolumePane manual before SetData")
		}
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		if !c.PaneAutoScale(VolumePane) {
			t.Error("SetData should clear all manual scales")
		}
	})
	app.Settle()
}

```

## File: v03_panes_test.go
```go
package klinechart

import (
	"errors"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

func TestV03DividerDragTwoPanesAndMultiPaneIsolation(t *testing.T) {
	bars := historyBars(160)
	app, c := withChart(t, bars)

	// 1. Two-pane (Price + Volume only, len(extra)==0) divider drag must work smoothly.
	app.Post(func() {
		g0 := c.geometry(c.bounds)
		gapY := (g0.PriceBottom + g0.VolumeTop) / 2
		origPriceH := g0.PriceBottom - g0.PriceTop
		origVolH := g0.VolumeBottom - g0.VolumeTop
		origVis := c.VisibleRange()

		if !c.dragDivider(core.PanEvent{
			Phase:    core.GestureBegan,
			Position: core.Point{X: 120, Y: core.Points(gapY)},
		}) {
			t.Fatal("divider drag did not hit Price/Volume gap")
		}
		c.dragDivider(core.PanEvent{
			Phase:       core.GestureChanged,
			Position:    core.Point{X: 120, Y: core.Points(gapY - 30)},
			Translation: core.Point{Y: -30},
		})
		if !c.dividerGuide.Get().shown {
			t.Error("divider guide should be visible during active drag")
		}
		c.dragDivider(core.PanEvent{
			Phase:       core.GestureEnded,
			Position:    core.Point{X: 120, Y: core.Points(gapY - 30)},
			Translation: core.Point{Y: -30},
		})
		if c.dividerGuide.Get().shown {
			t.Error("divider guide must unmount after drag ends")
		}
		if c.VisibleRange() != origVis {
			t.Error("divider drag must not pan X viewport")
		}

		g1 := c.geometry(c.bounds)
		if math.Abs((g1.PriceBottom-g1.PriceTop)-(origPriceH-30)) > 2 {
			t.Errorf("Price height = %g, want ~%g", g1.PriceBottom-g1.PriceTop, origPriceH-30)
		}
		if math.Abs((g1.VolumeBottom-g1.VolumeTop)-(origVolH+30)) > 2 {
			t.Errorf("Volume height = %g, want ~%g", g1.VolumeBottom-g1.VolumeTop, origVolH+30)
		}

		// Extreme drag down must clamp strictly to Volume min height (24pt) without overlap.
		gapY2 := (g1.PriceBottom + g1.VolumeTop) / 2
		c.dragDivider(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: 120, Y: core.Points(gapY2)}})
		c.dragDivider(core.PanEvent{Phase: core.GestureEnded, Position: core.Point{X: 120, Y: core.Points(gapY2 + 500)}, Translation: core.Point{Y: 500}})
		g2 := c.geometry(c.bounds)
		if g2.VolumeBottom-g2.VolumeTop < chartcore.PaneMinVolume-1e-6 || g2.PriceBottom+chartcore.PaneGap > g2.VolumeTop+1e-6 {
			t.Errorf("extreme divider drag violated min height or overlapped: %+v", g2)
		}

		// 2. Multi-pane isolation: dragging Volume/MACD divider must not move PricePane bottom.
		if err := c.SetPaneWeight(PricePane, chartcore.DefaultPriceWeight); err != nil {
			t.Fatal(err)
		}
		if err := c.SetPaneWeight(VolumePane, chartcore.DefaultVolumeWeight); err != nil {
			t.Fatal(err)
		}
		if err := c.AddPane(PaneOptions{ID: "macd", Label: "MACD", Weight: 1.2}); err != nil {
			t.Fatal(err)
		}
		if err := c.AddIndicator("macd", "MACD", "macd"); err != nil {
			t.Fatal(err)
		}
		g3 := c.geometry(c.bounds)
		macdB, ok := g3.Bounds("macd")
		if !ok {
			t.Fatal("missing macd bounds")
		}
		priceBotBefore := g3.PriceBottom
		gapVM := (g3.VolumeBottom + macdB.Top) / 2
		c.dragDivider(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: 120, Y: core.Points(gapVM)}})
		c.dragDivider(core.PanEvent{Phase: core.GestureEnded, Position: core.Point{X: 120, Y: core.Points(gapVM - 18)}, Translation: core.Point{Y: -18}})
		g4 := c.geometry(c.bounds)
		if math.Abs(g4.PriceBottom-priceBotBefore) > 1e-6 {
			t.Errorf("Volume/MACD drag moved PriceBottom: before=%g after=%g", priceBotBefore, g4.PriceBottom)
		}
	})
	app.Settle()
	if len(app.Query("id:klinechart-divider-guide")) != 0 {
		t.Error("idle chart should have zero divider-guide canvas nodes")
	}
}

func TestV03PaneCollapseMaximizeAndPreservesState(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars)

	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "rsi", Label: "RSI"}); err != nil {
			t.Fatal(err)
		}
		if err := c.AddIndicator("rsi", "RSI", "rsi"); err != nil {
			t.Fatal(err)
		}
		if err := c.AddDrawing(Drawing{
			ID:    "rsi-line",
			Kind:  HorizontalLine,
			Start: DataPoint{Pane: "rsi", Timestamp: bars[len(bars)-5].Timestamp, Value: 50},
		}); err != nil {
			t.Fatal(err)
		}
		c.SetLastPriceLineVisible(true)
		c.SetPaneLegendsVisible(true)

		// Validation checks.
		if err := c.SetPaneCollapsed(PricePane, true); !errors.Is(err, ErrPane) {
			t.Errorf("collapsing PricePane err = %v, want ErrPane", err)
		}
		if err := c.SetPaneWeight("unknown", 2); !errors.Is(err, ErrPane) {
			t.Errorf("unknown pane weight err = %v, want ErrPane", err)
		}
		if err := c.SetMaximizedPane("unknown"); !errors.Is(err, ErrPane) {
			t.Errorf("unknown maximized pane err = %v, want ErrPane", err)
		}

		// Collapse VolumePane and rsi: only PricePane visible, full height.
		if err := c.SetPaneCollapsed(VolumePane, true); err != nil {
			t.Fatal(err)
		}
		if err := c.SetPaneCollapsed("rsi", true); err != nil {
			t.Fatal(err)
		}
		g := c.geometry(c.bounds)
		if _, ok := g.Bounds(string(VolumePane)); ok {
			t.Error("collapsed VolumePane should return ok=false from Bounds")
		}
		if _, ok := g.Bounds("rsi"); ok {
			t.Error("collapsed rsi should return ok=false from Bounds")
		}
		pb, ok := g.Bounds(string(PricePane))
		if !ok || pb.Bottom-pb.Top < 200 {
			t.Errorf("PricePane should expand to full plot height: %+v", pb)
		}

		// Expand rsi back and maximize rsi: PricePane and VolumePane Bounds must be false.
		if err := c.SetPaneCollapsed("rsi", false); err != nil {
			t.Fatal(err)
		}
		if err := c.SetMaximizedPane("rsi"); err != nil {
			t.Fatal(err)
		}
		if c.MaximizedPane() != "rsi" {
			t.Fatalf("MaximizedPane() = %q, want rsi", c.MaximizedPane())
		}
		gm := c.geometry(c.bounds)
		if _, ok := gm.Bounds(string(PricePane)); ok {
			t.Error("PricePane should be hidden when rsi is maximized")
		}
		if _, ok := gm.Bounds(string(VolumePane)); ok {
			t.Error("VolumePane should be hidden when rsi is maximized")
		}
		rb, ok := gm.Bounds("rsi")
		if !ok || rb.Top != 43 || rb.Bottom != gm.Bottom() {
			t.Errorf("maximized rsi bounds unexpected: %+v (bottom=%g)", rb, gm.Bottom())
		}

		// Restore multi-pane layout and verify drawings + indicators are intact.
		if err := c.SetMaximizedPane(""); err != nil {
			t.Fatal(err)
		}
		if err := c.SetPaneCollapsed(VolumePane, false); err != nil {
			t.Fatal(err)
		}
		if len(c.SnapshotDrawings().Drawings) != 1 {
			t.Error("drawings were lost across collapse/maximize cycle")
		}
	})
	app.Settle()

	// Hovering over maximized/restored chart must render cleanly without panics.
	app.HoverAt("id:klinechart", core.Point{X: 160, Y: 100})
}

```

## File: v03_scale_test.go
```go
package klinechart

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

func TestV03PriceScaleRoundTripAndValidation(t *testing.T) {
	bars := historyBars(120)
	for i := range bars {
		base := 10.0 * math.Pow(1.03, float64(i))
		bars[i].Open = base * 0.99
		bars[i].High = base * 1.04
		bars[i].Low = base * 0.96
		bars[i].Close = base * 1.01
	}
	app, c := withChart(t, bars)

	app.Post(func() {
		if got := c.PriceScaleMode(); got != ScaleLinear {
			t.Errorf("default mode = %v, want ScaleLinear", got)
		}
		if err := c.SetPriceScaleMode(PriceScaleMode("invalid")); !errors.Is(err, ErrScaleMode) {
			t.Errorf("invalid mode err = %v, want ErrScaleMode", err)
		}
		if got := c.PriceScaleMode(); got != ScaleLinear {
			t.Errorf("mode changed after invalid call: %v", got)
		}

		var linearMidY, logMidY float64
		for _, mode := range []PriceScaleMode{ScaleLinear, ScaleLog, ScalePercent} {
			if err := c.SetPriceScaleMode(mode); err != nil {
				t.Fatalf("SetPriceScaleMode(%v): %v", mode, err)
			}
			if c.PriceScaleMode() != mode {
				t.Fatalf("PriceScaleMode() = %v, want %v", c.PriceScaleMode(), mode)
			}
			// Idempotent call must succeed.
			if err := c.SetPriceScaleMode(mode); err != nil {
				t.Fatalf("idempotent SetPriceScaleMode(%v): %v", mode, err)
			}

			f := c.displayFrame()
			vis := f.geometry.Time.Visible()
			idx := (vis.From + vis.To) / 2
			val := bars[idx].Close
			pt, ok := c.DataToScreen(DataPoint{Pane: PricePane, Timestamp: bars[idx].Timestamp, Value: val})
			if !ok {
				t.Fatalf("mode %v: DataToScreen failed", mode)
			}
			back, ok := c.ScreenToData(pt)
			if !ok {
				t.Fatalf("mode %v: ScreenToData failed", mode)
			}
			if diff := math.Abs(back.Value - val); diff > 1e-9 {
				t.Errorf("mode %v: round-trip diff = %g (> 1e-9)", mode, diff)
			}
			if back.Timestamp != bars[idx].Timestamp {
				t.Errorf("mode %v: round-trip timestamp = %d, want %d", mode, back.Timestamp, bars[idx].Timestamp)
			}
			if mode == ScaleLinear {
				linearMidY = pt.Y
			} else if mode == ScaleLog {
				logMidY = pt.Y
			}
		}
		if math.Abs(linearMidY-logMidY) < 1 {
			t.Errorf("expected distinct Y coordinates for exponential series in linear (%g) vs log (%g)", linearMidY, logMidY)
		}
	})
	app.Settle()
}

func TestV03LogScalePaddingAndNonPositiveFallback(t *testing.T) {
	// Low positive prices (0.10 ~ 0.15) must stay in log mode without falling back to linear.
	lowBars := historyBars(60)
	for i := range lowBars {
		v := 0.10 + 0.05*float64(i)/59.0
		lowBars[i].Open = v * 0.99
		lowBars[i].High = v * 1.02
		lowBars[i].Low = v * 0.98
		lowBars[i].Close = v
	}
	app, c := withChart(t, lowBars)
	app.Post(func() {
		if err := c.SetPriceScaleMode(ScaleLog); err != nil {
			t.Fatal(err)
		}
		f := c.displayFrame()
		if f.price.Mode != chartcore.ScaleModeLog {
			t.Errorf("low positive prices fell back from log mode: got %d", f.price.Mode)
		}
		if f.price.Low <= 0 {
			t.Errorf("log scale Low = %g, want > 0", f.price.Low)
		}
		// Y(v <= 0) must stay finite even in log mode.
		for _, v := range []float64{0, -1, -1e9} {
			y := f.price.Y(v, f.geometry.PriceTop, f.geometry.PriceBottom)
			if !chartcore.Finite(y) {
				t.Errorf("PriceScale.Y(%g) in log mode returned non-finite %g", v, y)
			}
		}
	})
	app.Settle()

	// Non-positive visible data must safely fall back to linear without NaN/Inf.
	negBars := historyBars(60)
	for i := range negBars {
		v := -5.0 + 20.0*float64(i)/59.0
		negBars[i].Open = v
		negBars[i].High = v + 1
		negBars[i].Low = v - 1
		negBars[i].Close = v + 0.5
	}
	app2, c2 := withChart(t, negBars)
	app2.Post(func() {
		if err := c2.SetPriceScaleMode(ScaleLog); err != nil {
			t.Fatal(err)
		}
		f := c2.displayFrame()
		if f.price.Mode != chartcore.ScaleModeLinear {
			t.Errorf("non-positive prices should fall back to ScaleModeLinear, got %d", f.price.Mode)
		}
		ticks, n := chartcore.PriceTicks(f.price, 5, 0)
		if n == 0 {
			t.Error("expected finite ticks on log fallback")
		}
		for _, tv := range ticks[:n] {
			if !chartcore.Finite(tv) {
				t.Errorf("non-finite tick %g", tv)
			}
		}
	})
	app2.Settle()
}

func TestV03PercentScalePanSlabReuseAndLabels(t *testing.T) {
	bars := historyBars(400)
	for i := range bars {
		v := 100.0 + 5.0*math.Sin(float64(i)*0.3)
		bars[i].Open = v - 0.5
		bars[i].High = 108.0
		bars[i].Low = 92.0
		bars[i].Close = v
	}
	app, c := withChart(t, bars)

	var x, midY core.Points
	var initialBase float64
	app.Post(func() {
		c.SetCursorAxisBadgesVisible(true)
		c.SetLastPriceLineVisible(true)
		c.SetPaneLegendsVisible(true)
		if err := c.SetPriceScaleMode(ScalePercent); err != nil {
			t.Fatal(err)
		}
		f := c.displayFrame()
		if f.price.Mode != chartcore.ScaleModePercent || f.price.Base <= 0 {
			t.Fatalf("unexpected percent scale: %+v", f.price)
		}
		initialBase = f.price.Base
		x = core.Points(f.geometry.Time.Center(len(bars) - 5))
		midY = core.Points((f.geometry.PriceTop + f.geometry.PriceBottom) / 2)
	})
	app.Settle()

	// Axis ticks must show %.
	axes := app.Find("id:klinechart-plot").Drawing
	if !hasDrawText(axes, func(s string) bool { return strings.HasSuffix(s, "%") }) {
		t.Error("right-axis ticks missing % label in ScalePercent")
	}

	app.HoverAt("id:klinechart", core.Point{X: x, Y: midY})
	cursorBadge := app.Find("id:klinechart-cursor-price").Drawing
	if !hasDrawText(cursorBadge, func(s string) bool { return strings.HasSuffix(s, "%") }) {
		t.Error("cursor price badge missing % label in ScalePercent")
	}

	// Pane OHLCV legend must remain raw prices without %.
	legend := app.Find("id:klinechart-legends-price").Drawing
	if !hasDrawText(legend, func(s string) bool { return strings.HasPrefix(s, "C ") && !strings.HasSuffix(s, "%") }) {
		t.Error("pane OHLCV legend should retain raw prices in ScalePercent")
	}

	app.Post(func() {
		lp := c.lastPrice.Get().value.paint.label
		if !strings.HasSuffix(lp, "%") {
			t.Errorf("last price badge = %q, want %% suffix", lp)
		}

		// Panning must reuse panSlab across nearby deltas and keep Base frozen until finishPan.
		c.pointerPan(-6)
		slab := c.slide.Get()
		if slab == nil {
			t.Fatal("expected panSlab in ScalePercent")
		}
		frozenBase := slab.price.Base
		c.pointerPan(-8)
		if c.slide.Get() != slab {
			t.Error("nearby pan in ScalePercent rebuilt panSlab instead of reusing it")
		}
		if c.slide.Get().price.Base != frozenBase {
			t.Error("percent Base mutated during active panSlab")
		}
		c.pointerPan(-120)
		c.finishPan()
		newBase := c.displayFrame().price.Base
		if newBase == initialBase {
			t.Errorf("percent Base did not refresh after finishPan: still %g", newBase)
		}
	})
	app.Settle()
}

func TestV03LogScaleWholeLineDragPreservesVisualOffset(t *testing.T) {
	bars := historyBars(120)
	for i := range bars {
		v := 10.0 * math.Pow(1.04, float64(i))
		bars[i].Open = v * 0.99
		bars[i].High = v * 1.03
		bars[i].Low = v * 0.97
		bars[i].Close = v
	}
	app, c := withChart(t, bars)

	app.Post(func() {
		if err := c.SetPriceScaleMode(ScaleLog); err != nil {
			t.Fatal(err)
		}
		f := c.displayFrame()
		vis := f.geometry.Time.Visible()
		i1 := vis.From + 5
		i2 := vis.To - 5
		origStart := bars[i1].Close
		origEnd := bars[i2].Close
		if err := c.AddDrawing(Drawing{
			ID:    "trend-log",
			Kind:  TrendLine,
			Start: DataPoint{Pane: PricePane, Timestamp: bars[i1].Timestamp, Value: origStart},
			End:   &DataPoint{Pane: PricePane, Timestamp: bars[i2].Timestamp, Value: origEnd},
		}); err != nil {
			t.Fatal(err)
		}

		// Drag the whole line vertically by -20 px (upward).
		p1, _ := c.DataToScreen(DataPoint{Pane: PricePane, Timestamp: bars[i1].Timestamp, Value: origStart})
		p2, _ := c.DataToScreen(DataPoint{Pane: PricePane, Timestamp: bars[i2].Timestamp, Value: origEnd})
		midX := (p1.X + p2.X) / 2
		midY := (p1.Y + p2.Y) / 2
		const shiftY = -20.0
		if !c.dragDrawing(core.PanEvent{
			Phase:    core.GestureBegan,
			Position: core.Point{X: core.Points(midX), Y: core.Points(midY)},
		}) {
			t.Fatal("failed to begin drawing body drag")
		}
		c.dragDrawing(core.PanEvent{
			Phase:       core.GestureChanged,
			Position:    core.Point{X: core.Points(midX), Y: core.Points(midY + shiftY)},
			Translation: core.Point{Y: core.Points(shiftY)},
		})
		c.dragDrawing(core.PanEvent{
			Phase:       core.GestureEnded,
			Position:    core.Point{X: core.Points(midX), Y: core.Points(midY + shiftY)},
			Translation: core.Point{Y: core.Points(shiftY)},
		})

		doc := c.SnapshotDrawings()
		var got Drawing
		for _, item := range doc.Drawings {
			if item.ID == "trend-log" {
				got = item
			}
		}
		if got.ID == "" || got.End == nil {
			t.Fatal("missing dragged drawing")
		}
		// In log space, equal pixel shift means Start and End scale by the same multiplicative ratio.
		ratioStart := got.Start.Value / origStart
		ratioEnd := got.End.Value / origEnd
		if math.Abs(ratioStart-ratioEnd) > 1e-6 {
			t.Errorf("log whole-line drag distorted slope: start ratio=%g, end ratio=%g", ratioStart, ratioEnd)
		}
		if ratioStart <= 1.0 {
			t.Errorf("upward drag should increase price, got ratio=%g", ratioStart)
		}

		// Serialized drawing document must preserve raw prices.
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var roundTrip DrawingDocument
		if err := json.Unmarshal(raw, &roundTrip); err != nil {
			t.Fatal(err)
		}
		if len(roundTrip.Drawings) != 1 || math.Abs(roundTrip.Drawings[0].Start.Value-got.Start.Value) > 1e-9 {
			t.Errorf("serialized DrawingDocument did not store raw price: %+v", roundTrip.Drawings)
		}
	})
	app.Settle()
}

```

## File: vwap.go
```go
package klinechart

import (
	"time"

	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

type vwapAccum struct {
	dayKey   int
	cumPV    float64
	cumV     float64
	cumClose float64
	dayCount int
}

// vwapState lazily maintains intraday volume-weighted average prices segmented
// by natural calendar day in the chart's active timezone. When disabled, values
// stays nil so zero memory is allocated.
type vwapState struct {
	values []float64
	tz     *time.Location
	cur    vwapAccum
	prev   vwapAccum
}

func (v *vwapState) reset() {
	v.values = nil
	v.tz = nil
	v.cur = vwapAccum{}
	v.prev = vwapAccum{}
}

func vwapStep(acc *vwapAccum, b Bar, tz *time.Location) float64 {
	t := time.UnixMilli(b.Timestamp).In(tz)
	dk := t.Year()*10000 + int(t.Month())*100 + t.Day()
	if dk != acc.dayKey {
		*acc = vwapAccum{dayKey: dk}
	}
	typical := (b.High + b.Low + b.Close) / 3
	acc.cumPV += typical * b.Volume
	acc.cumV += b.Volume
	acc.cumClose += b.Close
	acc.dayCount++
	if acc.cumV > 0 {
		return acc.cumPV / acc.cumV
	}
	return acc.cumClose / float64(acc.dayCount)
}

func (v *vwapState) ensure(store *chartcore.Store, tz *time.Location) {
	if tz == nil {
		tz = time.UTC
	}
	n := store.Len()
	if len(v.values) == n && v.tz == tz {
		return
	}
	v.values = make([]float64, n)
	v.tz = tz
	v.cur = vwapAccum{}
	v.prev = vwapAccum{}
	for i := range n {
		if i == n-1 {
			v.prev = v.cur
		}
		v.values[i] = vwapStep(&v.cur, store.Bar(i), tz)
	}
}

func (v *vwapState) updateLast(store *chartcore.Store, tz *time.Location, appended bool) {
	if len(v.values) == 0 {
		return
	}
	if tz == nil {
		tz = time.UTC
	}
	n := store.Len()
	if v.tz != tz || n == 0 {
		v.reset()
		return
	}
	if appended {
		if len(v.values) != n-1 {
			v.reset()
			return
		}
		v.prev = v.cur
		v.values = append(v.values, vwapStep(&v.cur, store.Bar(n-1), tz))
		return
	}
	if len(v.values) != n {
		v.reset()
		return
	}
	acc := v.prev
	v.values[n-1] = vwapStep(&acc, store.Bar(n-1), tz)
	v.cur = acc
}

func (v *vwapState) value(i int) (float64, bool) {
	if i < 0 || i >= len(v.values) {
		return 0, false
	}
	val := v.values[i]
	return val, chartcore.Finite(val)
}

// AveragePriceLineVisible reports whether the intraday VWAP line is shown.
func (c *Chart) AveragePriceLineVisible() bool {
	c.revision.Get()
	return c.averagePriceLineVisible
}

// SetAveragePriceLineVisible toggles the intraday VWAP line. When disabled,
// the lazy VWAP buffer is released to keep idle memory at zero.
func (c *Chart) SetAveragePriceLineVisible(visible bool) {
	if c.averagePriceLineVisible == visible {
		return
	}
	c.averagePriceLineVisible = visible
	if !visible {
		c.vwap.reset()
	}
	c.invalidate()
}

```

## File: winbench-baseline-run-1.json
```json
{
  "profile": "baseline",
  "official_fixture": true,
  "right_offset_bars": 0,
  "drag_start_bars": 250,
  "live_start_bars": 250,
  "tail_probe_x": 1207.58,
  "pass_fixture": true,
  "run_index": 1,
  "timestamp": "2026-12-22T19:32:41+08:00",
  "bar_count": 100000,
  "visible_bars": 250,
  "window_logical_w": 1280,
  "window_logical_h": 720,
  "client_physical_w": 1920,
  "client_physical_h": 1080,
  "dpi": 144,
  "scale_percent": 150,
  "probe_bitblt_ms": 18.25,
  "first_frame_ms": 35.95,
  "drag_duration_sec": 30.18,
  "drag": {
    "target_samples": 159,
    "matched_samples": 159,
    "missed_samples": 0,
    "min_ms": 15.87,
    "p50_ms": 18.14,
    "p95_ms": 19.03,
    "max_ms": 20.26,
    "mean_ms": 18.14
  },
  "hover": {
    "target_samples": 114,
    "matched_samples": 114,
    "missed_samples": 0,
    "min_ms": 15.75,
    "p50_ms": 17.55,
    "p95_ms": 18.29,
    "max_ms": 19.06,
    "mean_ms": 17.53
  },
  "drag_and_hover": {
    "target_samples": 273,
    "matched_samples": 273,
    "missed_samples": 0,
    "min_ms": 15.75,
    "p50_ms": 17.88,
    "p95_ms": 18.89,
    "max_ms": 20.26,
    "mean_ms": 17.89
  },
  "live_10hz": {
    "target_samples": 300,
    "matched_samples": 300,
    "missed_samples": 0,
    "min_ms": 16.19,
    "p50_ms": 17.92,
    "p95_ms": 19.26,
    "max_ms": 19.79,
    "mean_ms": 17.92
  },
  "working_set_mb": 106.59,
  "peak_working_set_mb": 108.99,
  "go_heap_alloc_mb": 26,
  "go_heap_retained_mb": 15.56,
  "pass_heap": true,
  "pass_first_frame": true,
  "pass_drag_and_hover": true,
  "pass_live_10hz": true,
  "pass_all": true
}
```

## File: winbench-baseline-run-2.json
```json
{
  "profile": "baseline",
  "official_fixture": true,
  "right_offset_bars": 0,
  "drag_start_bars": 250,
  "live_start_bars": 250,
  "tail_probe_x": 1207.58,
  "pass_fixture": true,
  "run_index": 2,
  "timestamp": "2026-12-22T19:33:46+08:00",
  "bar_count": 100000,
  "visible_bars": 250,
  "window_logical_w": 1280,
  "window_logical_h": 720,
  "client_physical_w": 1920,
  "client_physical_h": 1080,
  "dpi": 144,
  "scale_percent": 150,
  "probe_bitblt_ms": 17.2,
  "first_frame_ms": 35.68,
  "drag_duration_sec": 30.15,
  "drag": {
    "target_samples": 158,
    "matched_samples": 158,
    "missed_samples": 0,
    "min_ms": 16.52,
    "p50_ms": 18.19,
    "p95_ms": 18.81,
    "max_ms": 19.32,
    "mean_ms": 18.13
  },
  "hover": {
    "target_samples": 114,
    "matched_samples": 114,
    "missed_samples": 0,
    "min_ms": 15.3,
    "p50_ms": 17.45,
    "p95_ms": 18.19,
    "max_ms": 18.89,
    "mean_ms": 17.4
  },
  "drag_and_hover": {
    "target_samples": 272,
    "matched_samples": 272,
    "missed_samples": 0,
    "min_ms": 15.3,
    "p50_ms": 17.81,
    "p95_ms": 18.76,
    "max_ms": 19.32,
    "mean_ms": 17.82
  },
  "live_10hz": {
    "target_samples": 300,
    "matched_samples": 300,
    "missed_samples": 0,
    "min_ms": 15.61,
    "p50_ms": 17.31,
    "p95_ms": 18.35,
    "max_ms": 18.79,
    "mean_ms": 17.32
  },
  "working_set_mb": 107.05,
  "peak_working_set_mb": 109.23,
  "go_heap_alloc_mb": 25.65,
  "go_heap_retained_mb": 15.56,
  "pass_heap": true,
  "pass_first_frame": true,
  "pass_drag_and_hover": true,
  "pass_live_10hz": true,
  "pass_all": true
}
```

## File: winbench-baseline-run-3.json
```json
{
  "profile": "baseline",
  "official_fixture": true,
  "right_offset_bars": 0,
  "drag_start_bars": 250,
  "live_start_bars": 250,
  "tail_probe_x": 1207.58,
  "pass_fixture": true,
  "run_index": 3,
  "timestamp": "2026-12-22T19:34:50+08:00",
  "bar_count": 100000,
  "visible_bars": 250,
  "window_logical_w": 1280,
  "window_logical_h": 720,
  "client_physical_w": 1920,
  "client_physical_h": 1080,
  "dpi": 144,
  "scale_percent": 150,
  "probe_bitblt_ms": 14.89,
  "first_frame_ms": 36.64,
  "drag_duration_sec": 30.16,
  "drag": {
    "target_samples": 158,
    "matched_samples": 158,
    "missed_samples": 0,
    "min_ms": 16.59,
    "p50_ms": 18.14,
    "p95_ms": 18.83,
    "max_ms": 19.4,
    "mean_ms": 18.09
  },
  "hover": {
    "target_samples": 114,
    "matched_samples": 114,
    "missed_samples": 0,
    "min_ms": 13.56,
    "p50_ms": 17.55,
    "p95_ms": 18.34,
    "max_ms": 19.71,
    "mean_ms": 17.51
  },
  "drag_and_hover": {
    "target_samples": 272,
    "matched_samples": 272,
    "missed_samples": 0,
    "min_ms": 13.56,
    "p50_ms": 17.86,
    "p95_ms": 18.74,
    "max_ms": 19.71,
    "mean_ms": 17.85
  },
  "live_10hz": {
    "target_samples": 300,
    "matched_samples": 300,
    "missed_samples": 0,
    "min_ms": 15.09,
    "p50_ms": 17.92,
    "p95_ms": 19.12,
    "max_ms": 20.04,
    "mean_ms": 17.93
  },
  "working_set_mb": 106.78,
  "peak_working_set_mb": 108.83,
  "go_heap_alloc_mb": 26.42,
  "go_heap_retained_mb": 15.57,
  "pass_heap": true,
  "pass_first_frame": true,
  "pass_drag_and_hover": true,
  "pass_live_10hz": true,
  "pass_all": true
}
```

## File: winbench-features-run-1.json
```json
{
  "profile": "features",
  "official_fixture": true,
  "right_offset_bars": 8,
  "drag_start_bars": 250,
  "live_start_bars": 250,
  "tail_probe_x": 1170.1356589147288,
  "pass_fixture": true,
  "run_index": 1,
  "timestamp": "2026-12-22T19:35:52+08:00",
  "bar_count": 100000,
  "visible_bars": 250,
  "window_logical_w": 1280,
  "window_logical_h": 720,
  "client_physical_w": 1920,
  "client_physical_h": 1080,
  "dpi": 144,
  "scale_percent": 150,
  "probe_bitblt_ms": 16.95,
  "first_frame_ms": 51.44,
  "drag_duration_sec": 30.18,
  "drag": {
    "target_samples": 159,
    "matched_samples": 159,
    "missed_samples": 0,
    "min_ms": 15.65,
    "p50_ms": 18.15,
    "p95_ms": 19.46,
    "max_ms": 35.83,
    "mean_ms": 18.56
  },
  "hover": {
    "target_samples": 114,
    "matched_samples": 114,
    "missed_samples": 0,
    "min_ms": 16.23,
    "p50_ms": 17.66,
    "p95_ms": 18.71,
    "max_ms": 34.59,
    "mean_ms": 17.88
  },
  "drag_and_hover": {
    "target_samples": 273,
    "matched_samples": 273,
    "missed_samples": 0,
    "min_ms": 15.65,
    "p50_ms": 17.9,
    "p95_ms": 19.19,
    "max_ms": 35.83,
    "mean_ms": 18.27
  },
  "live_10hz": {
    "target_samples": 300,
    "matched_samples": 300,
    "missed_samples": 0,
    "min_ms": 15.58,
    "p50_ms": 18.59,
    "p95_ms": 19.77,
    "max_ms": 20.34,
    "mean_ms": 18.42
  },
  "working_set_mb": 122.84,
  "peak_working_set_mb": 122.84,
  "go_heap_alloc_mb": 27.72,
  "go_heap_retained_mb": 21.83,
  "pass_heap": true,
  "pass_first_frame": true,
  "pass_drag_and_hover": true,
  "pass_live_10hz": true,
  "pass_all": true
}
```

## File: winbench-features-run-2.json
```json
{
  "profile": "features",
  "official_fixture": true,
  "right_offset_bars": 8,
  "drag_start_bars": 250,
  "live_start_bars": 250,
  "tail_probe_x": 1170.1356589147288,
  "pass_fixture": true,
  "run_index": 2,
  "timestamp": "2026-12-22T19:36:56+08:00",
  "bar_count": 100000,
  "visible_bars": 250,
  "window_logical_w": 1280,
  "window_logical_h": 720,
  "client_physical_w": 1920,
  "client_physical_h": 1080,
  "dpi": 144,
  "scale_percent": 150,
  "probe_bitblt_ms": 15.9,
  "first_frame_ms": 35.44,
  "drag_duration_sec": 30.15,
  "drag": {
    "target_samples": 159,
    "matched_samples": 159,
    "missed_samples": 0,
    "min_ms": 16.79,
    "p50_ms": 18.07,
    "p95_ms": 19.06,
    "max_ms": 34.45,
    "mean_ms": 18.28
  },
  "hover": {
    "target_samples": 114,
    "matched_samples": 114,
    "missed_samples": 0,
    "min_ms": 16.02,
    "p50_ms": 17.53,
    "p95_ms": 18.46,
    "max_ms": 19.45,
    "mean_ms": 17.5
  },
  "drag_and_hover": {
    "target_samples": 273,
    "matched_samples": 273,
    "missed_samples": 0,
    "min_ms": 16.02,
    "p50_ms": 17.83,
    "p95_ms": 18.88,
    "max_ms": 34.45,
    "mean_ms": 17.95
  },
  "live_10hz": {
    "target_samples": 300,
    "matched_samples": 300,
    "missed_samples": 0,
    "min_ms": 14.93,
    "p50_ms": 18.23,
    "p95_ms": 19.73,
    "max_ms": 20.16,
    "mean_ms": 18.24
  },
  "working_set_mb": 122.43,
  "peak_working_set_mb": 122.48,
  "go_heap_alloc_mb": 27.75,
  "go_heap_retained_mb": 21.83,
  "pass_heap": true,
  "pass_first_frame": true,
  "pass_drag_and_hover": true,
  "pass_live_10hz": true,
  "pass_all": true
}
```

## File: winbench-features-run-3.json
```json
{
  "profile": "features",
  "official_fixture": true,
  "right_offset_bars": 8,
  "drag_start_bars": 250,
  "live_start_bars": 250,
  "tail_probe_x": 1170.1356589147288,
  "pass_fixture": true,
  "run_index": 3,
  "timestamp": "2026-12-22T19:38:00+08:00",
  "bar_count": 100000,
  "visible_bars": 250,
  "window_logical_w": 1280,
  "window_logical_h": 720,
  "client_physical_w": 1920,
  "client_physical_h": 1080,
  "dpi": 144,
  "scale_percent": 150,
  "probe_bitblt_ms": 16.34,
  "first_frame_ms": 36.71,
  "drag_duration_sec": 30.1,
  "drag": {
    "target_samples": 157,
    "matched_samples": 157,
    "missed_samples": 0,
    "min_ms": 16.83,
    "p50_ms": 18.11,
    "p95_ms": 18.98,
    "max_ms": 20.34,
    "mean_ms": 18.13
  },
  "hover": {
    "target_samples": 114,
    "matched_samples": 114,
    "missed_samples": 0,
    "min_ms": 16.18,
    "p50_ms": 17.52,
    "p95_ms": 18.36,
    "max_ms": 29.94,
    "mean_ms": 17.58
  },
  "drag_and_hover": {
    "target_samples": 271,
    "matched_samples": 271,
    "missed_samples": 0,
    "min_ms": 16.18,
    "p50_ms": 17.86,
    "p95_ms": 18.77,
    "max_ms": 29.94,
    "mean_ms": 17.9
  },
  "live_10hz": {
    "target_samples": 300,
    "matched_samples": 300,
    "missed_samples": 0,
    "min_ms": 15.74,
    "p50_ms": 18.17,
    "p95_ms": 19.66,
    "max_ms": 20.51,
    "mean_ms": 18.22
  },
  "working_set_mb": 122.94,
  "peak_working_set_mb": 122.98,
  "go_heap_alloc_mb": 27.48,
  "go_heap_retained_mb": 21.83,
  "pass_heap": true,
  "pass_first_frame": true,
  "pass_drag_and_hover": true,
  "pass_live_10hz": true,
  "pass_all": true
}
```

## File: winbench-report.md
```md
# KLineChart-nsgo Windows 实机性能验收报告

- **测试结论**：两组正式压测通过 (PASS)
- **测试时间**：2026-12-22 19:39:02
- **操作系统**：Microsoft Windows 11 专业版 (Build 26300)
- **处理器 / 内存**：AMD Ryzen 7 7735H with Radeon Graphics / 27.7 GB
- **显卡 / 刷新率**：GameViewer Virtual Display Adapter; AMD Radeon(TM) Graphics / 60 Hz
- **代码版本**：Commit `d1e3074` · go version go1.27.5 windows/amd64 · NSGo `v0.7.0`
- **压测条件**：100000 根内存历史 · 250 根真实可见（三个阶段起点，留白不计） · 1280x720 逻辑点 · 发行构建 · Win32 SendInput + 屏幕像素变化端到端测量

## 三轮实测明细

| 模式 / 轮次 | DPI 缩放 | 真实根数：首帧 / 拖动 / 更新 | 探针开销 (ms) | 首帧 (ms, <=2000) | 拖动+十字线 P50 / P95 (ms, <=33.3) | 拖动+十字线匹配 | 10 Hz P50 / P95 (ms, <=33.3) | 10 Hz 匹配（漏样） | 工作集 / 峰值 (MB) | 结论 |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| baseline #1 | 150% (144 DPI) | 250 / 250 / 250 | 18.25 | 35.95 | 17.88 / 18.89 | 273/273 | 17.92 / 19.26 | 300/300 (0) | 106.59 / 108.99 | **PASS** |
| baseline #2 | 150% (144 DPI) | 250 / 250 / 250 | 17.2 | 35.68 | 17.81 / 18.76 | 272/272 | 17.31 / 18.35 | 300/300 (0) | 107.05 / 109.23 | **PASS** |
| baseline #3 | 150% (144 DPI) | 250 / 250 / 250 | 14.89 | 36.64 | 17.86 / 18.74 | 272/272 | 17.92 / 19.12 | 300/300 (0) | 106.78 / 108.83 | **PASS** |
| features #1 | 150% (144 DPI) | 250 / 250 / 250 | 16.95 | 51.44 | 17.9 / 19.19 | 273/273 | 18.59 / 19.77 | 300/300 (0) | 122.84 / 122.84 | **PASS** |
| features #2 | 150% (144 DPI) | 250 / 250 / 250 | 15.9 | 35.44 | 17.83 / 18.88 | 273/273 | 18.23 / 19.73 | 300/300 (0) | 122.43 / 122.48 | **PASS** |
| features #3 | 150% (144 DPI) | 250 / 250 / 250 | 16.34 | 36.71 | 17.86 / 18.77 | 271/271 | 18.17 / 19.66 | 300/300 (0) | 122.94 / 122.98 | **PASS** |

## 分项拆分（拖动 vs 悬停）

| 模式 / 轮次 | 拖动 P50 / P95 (ms) | 拖动匹配（漏样） | 悬停 P50 / P95 (ms) | 悬停匹配（漏样） | Go 堆运行末采样 / 回收后保留 (MB) |
| --- | ---: | ---: | ---: | ---: | ---: |
| baseline #1 | 18.14 / 19.03 | 159/159 (0) | 17.55 / 18.29 | 114/114 (0) | 26 / 15.56 |
| baseline #2 | 18.19 / 18.81 | 158/158 (0) | 17.45 / 18.19 | 114/114 (0) | 25.65 / 15.56 |
| baseline #3 | 18.14 / 18.83 | 158/158 (0) | 17.55 / 18.34 | 114/114 (0) | 26.42 / 15.57 |
| features #1 | 18.15 / 19.46 | 159/159 (0) | 17.66 / 18.71 | 114/114 (0) | 27.72 / 21.83 |
| features #2 | 18.07 / 19.06 | 159/159 (0) | 17.53 / 18.46 | 114/114 (0) | 27.75 / 21.83 |
| features #3 | 18.11 / 18.98 | 157/157 (0) | 17.52 / 18.36 | 114/114 (0) | 27.48 / 21.83 |

```

## File: workstation_features_test.go
```go
package klinechart

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestExtendedDrawingGeometry(t *testing.T) {
	s := segment{PlotPoint{20, 30}, PlotPoint{80, 70}}
	piece := func(k DrawingKind) []segment {
		var a []segment
		drawingPieces(k, s, 100, 10, 90, func(seg segment, i int) {
			a = append(a, seg)
			if i >= 0 && (i >= len(retracementRatios) || seg.a.Y != seg.b.Y) {
				t.Fatal(seg, i)
			}
		})
		return a
	}
	if a := piece(Rectangle); len(a) != 4 || a[0].a != a[3].b {
		t.Fatal(a)
	}
	if a := piece(FibonacciRetracement); len(a) != 7 || a[3].a.Y != 50 {
		t.Fatal(a)
	}
	if a := piece(RayLine); len(a) != 1 || a[0].a != s.a || a[0].b.X != 100 {
		t.Fatal(a)
	}
	if a := piece(StraightLine); len(a) != 1 || a[0].a.X != 0 || a[0].b.X != 100 {
		t.Fatal(a)
	}
	rev := s
	s = segment{rev.b, rev.a}
	if a := piece(RayLine); len(a) != 1 || a[0].a != rev.b || a[0].b.X != 0 {
		t.Fatal(a)
	}
	s = segment{PlotPoint{30, 30}, PlotPoint{30, 60}}
	if a := piece(StraightLine); len(a) != 1 || a[0].a.Y != 10 || a[0].b.Y != 90 {
		t.Fatal(a)
	}
}
func TestStylesAndDataAnchoredTools(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars)
	app.Post(func() {
		vis := c.VisibleRange()
		if err := c.SetPriceStyle("missing"); err == nil {
			t.Fatal("accepted unknown style")
		}
		signatures := []any{}
		for _, sty := range []PriceStyle{PriceCandles, PriceHollow, PriceOHLC, PriceLine} {
			if e := c.SetPriceStyle(sty); e != nil || c.PriceStyle() != sty {
				t.Fatal(sty, e)
			}
			d := core.NewDrawing(nil)
			c.recordPlot(d, c.bounds)
			if len(d.Ops) == 0 {
				t.Fatal(sty)
			}
			for _, old := range signatures {
				if reflect.DeepEqual(old, d.Ops) {
					t.Fatal("indistinguishable styles", sty)
				}
			}
			signatures = append(signatures, d.Ops)
			if c.VisibleRange() != vis {
				t.Fatal("style moved viewport")
			}
		}
		a, ok := c.ScreenToData(PlotPoint{280, 130})
		if !ok {
			t.Fatal("anchor1")
		}
		b, ok := c.ScreenToData(PlotPoint{650, 220})
		if !ok {
			t.Fatal("anchor2")
		}
		pa, _ := c.DataToScreen(a)
		pb, _ := c.DataToScreen(b)
		for _, k := range []DrawingKind{VerticalLine, Rectangle, FibonacciRetracement, StraightLine, RayLine} {
			if err := c.BeginDrawing(k); err != nil {
				t.Fatal(err)
			}
			c.pressOverlay(pa)
			if k.twoPoints() {
				c.pressOverlay(pb)
			}
			doc := c.SnapshotDrawings()
			if len(doc.Drawings) != 1 || doc.Drawings[0].Kind != k {
				t.Fatal(k, doc)
			}
			p := pa
			switch k {
			case Rectangle:
				p = PlotPoint{pa.X, (pa.Y + pb.Y) * .5}
			case FibonacciRetracement:
				p = PlotPoint{pa.X*.2 + pb.X*.8, (pa.Y + pb.Y) * .5}
			case VerticalLine:
				p.Y += 22
			default:
				p = PlotPoint{(pa.X + pb.X) / 2, (pa.Y + pb.Y) / 2}
			}
			if i, _ := c.hitDrawing(p); i != 0 {
				t.Fatal(k, p, "not hittable")
			}
			var round DrawingDocument
			raw, _ := json.Marshal(doc)
			if err := json.Unmarshal(raw, &round); err != nil {
				t.Fatal(err)
			}
			if !c.DeleteSelectedDrawing() {
				t.Fatal("not selected")
			}
			if err := c.RestoreDrawings(round); err != nil {
				t.Fatal(err)
			}
			if i, _ := c.hitDrawing(p); i != 0 {
				t.Fatal(k, "not restored")
			}
			c.RemoveDrawing(doc.Drawings[0].ID)
		}
		if math.IsNaN(pa.X) {
			t.Fatal(pa)
		}
	})
	app.Settle()
}

```

## File: .github/workflows/ci.yml
```yml
name: Chart CI

on:
  push:
    branches: [main]
  pull_request:

permissions:
  contents: read

jobs:
  linux:
    name: Linux model and NSGo headless tests
    runs-on: ubuntu-24.04
    steps:
      - uses: actions/checkout@de0fac2e4500dabe0009e67214ff5f5447ce83dd # v6.0.2
        with:
          persist-credentials: false
      - uses: actions/setup-go@4b73464bb391d4059bd26b0524d20df3927bd417 # v6.3.0
        with:
          go-version-file: go.mod
          cache-dependency-path: go.sum
      - name: Check formatting
        shell: bash
        run: |
          unformatted="$(gofmt -l .)"
          if [ -n "$unformatted" ]; then
            printf '%s\n' "$unformatted"
            exit 1
          fi
      - run: go test ./...
      - run: go test -race ./...
      - run: go vet ./...

  windows:
    name: Windows x64 example builds
    runs-on: windows-latest
    steps:
      - uses: actions/checkout@de0fac2e4500dabe0009e67214ff5f5447ce83dd # v6.0.2
        with:
          persist-credentials: false
      - uses: actions/setup-go@4b73464bb391d4059bd26b0524d20df3927bd417 # v6.3.0
        with:
          go-version-file: go.mod
          cache-dependency-path: go.sum
      - run: |
          go build -o klinechart-demo.exe ./examples/basic
          go build -o klinechart-workstation.exe ./examples/workstation
        env:
          GOARCH: amd64
          CGO_ENABLED: 0

```

## File: cmd/winbench/main_other.go
```go
//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "cmd/winbench is a Windows 11 native end-to-end benchmark and must be run on Windows.")
	os.Exit(1)
}

```

## File: cmd/winbench/main_windows.go
```go
//go:build windows

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

const (
	inputMouse            = 0
	mouseEventMove        = 0x0001
	mouseEventLeftDown    = 0x0002
	mouseEventLeftUp      = 0x0004
	mouseEventVirtualDesk = 0x4000
	mouseEventAbsolute    = 0x8000

	smCXScreen        = 0
	smCYScreen        = 1
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79

	swpNoSize     = 0x0001
	swpShowWindow = 0x0040
	hwndTopMost   = ^uintptr(0)
	hwndNoTopMost = ^uintptr(1)

	srcCopy = 0x00CC0020
	wmClose = 0x0010
	dibRGB  = 0
	biRGB   = 0
)

var (
	user32                       = syscall.NewLazyDLL("user32.dll")
	gdi32                        = syscall.NewLazyDLL("gdi32.dll")
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	winmm                        = syscall.NewLazyDLL("winmm.dll")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procGetClientRect            = user32.NewProc("GetClientRect")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procClientToScreen           = user32.NewProc("ClientToScreen")
	procSetWindowPos             = user32.NewProc("SetWindowPos")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procSetWindowTextW           = user32.NewProc("SetWindowTextW")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	procSendInput                = user32.NewProc("SendInput")
	procGetDC                    = user32.NewProc("GetDC")
	procReleaseDC                = user32.NewProc("ReleaseDC")
	procGetDpiForWindow          = user32.NewProc("GetDpiForWindow")
	procCreateCompatibleDC       = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC                 = gdi32.NewProc("DeleteDC")
	procCreateDIBSection         = gdi32.NewProc("CreateDIBSection")
	procSelectObject             = gdi32.NewProc("SelectObject")
	procDeleteObject             = gdi32.NewProc("DeleteObject")
	procBitBlt                   = gdi32.NewProc("BitBlt")
	procGetCurrentProcess        = kernel32.NewProc("GetCurrentProcess")
	procK32GetProcessMemoryInfo  = kernel32.NewProc("K32GetProcessMemoryInfo")
	procTimeBeginPeriod          = winmm.NewProc("timeBeginPeriod")
	procTimeEndPeriod            = winmm.NewProc("timeEndPeriod")
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winPoint struct {
	X, Y int32
}

type mouseInput struct {
	dx          int32
	dy          int32
	mouseData   uint32
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type winInput struct {
	typ uint32
	_   uint32
	mi  mouseInput
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type bitmapInfo struct {
	bmiHeader bitmapInfoHeader
	bmiColors [1]uint32
}

type processMemoryCounters struct {
	cb                         uint32
	pageFaultCount             uint32
	peakWorkingSetSize         uintptr
	workingSetSize             uintptr
	quotaPeakPagedPoolUsage    uintptr
	quotaPagedPoolUsage        uintptr
	quotaPeakNonPagedPoolUsage uintptr
	quotaNonPagedPoolUsage     uintptr
	pagefileUsage              uintptr
	peakPagefileUsage          uintptr
}

type screenProbe struct {
	screenDC uintptr
	memDC    uintptr
	bmp      uintptr
	oldBmp   uintptr
	pixels   []byte
	w, h     int
}

func newScreenProbe(w, h int) (*screenProbe, error) {
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("invalid probe size %dx%d", w, h)
	}
	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, errors.New("GetDC(0) failed")
	}
	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		_, _, _ = procReleaseDC.Call(0, screenDC)
		return nil, errors.New("CreateCompatibleDC failed")
	}
	var bmi bitmapInfo
	bmi.bmiHeader.biSize = uint32(unsafe.Sizeof(bmi.bmiHeader))
	bmi.bmiHeader.biWidth = int32(w)
	bmi.bmiHeader.biHeight = -int32(h) // top-down BGRA
	bmi.bmiHeader.biPlanes = 1
	bmi.bmiHeader.biBitCount = 32
	bmi.bmiHeader.biCompression = biRGB

	var bits unsafe.Pointer
	bmp, _, _ := procCreateDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&bmi)),
		dibRGB,
		uintptr(unsafe.Pointer(&bits)),
		0, 0,
	)
	if bmp == 0 || bits == nil {
		_, _, _ = procDeleteDC.Call(memDC)
		_, _, _ = procReleaseDC.Call(0, screenDC)
		return nil, errors.New("CreateDIBSection failed")
	}
	oldBmp, _, _ := procSelectObject.Call(memDC, bmp)
	return &screenProbe{
		screenDC: screenDC,
		memDC:    memDC,
		bmp:      bmp,
		oldBmp:   oldBmp,
		pixels:   unsafe.Slice((*byte)(bits), w*h*4),
		w:        w,
		h:        h,
	}, nil
}

func (p *screenProbe) Close() {
	if p == nil {
		return
	}
	if p.oldBmp != 0 {
		_, _, _ = procSelectObject.Call(p.memDC, p.oldBmp)
	}
	if p.bmp != 0 {
		_, _, _ = procDeleteObject.Call(p.bmp)
	}
	if p.memDC != 0 {
		_, _, _ = procDeleteDC.Call(p.memDC)
	}
	if p.screenDC != 0 {
		_, _, _ = procReleaseDC.Call(0, p.screenDC)
	}
}

func (p *screenProbe) Capture(screenX, screenY int, dst []byte) error {
	ret, _, _ := procBitBlt.Call(
		p.memDC, 0, 0, uintptr(p.w), uintptr(p.h),
		p.screenDC, uintptr(screenX), uintptr(screenY), srcCopy,
	)
	if ret == 0 {
		return errors.New("BitBlt from screen DC failed")
	}
	copy(dst, p.pixels)
	return nil
}

func getSystemMetrics(index int) int {
	v, _, _ := procGetSystemMetrics.Call(uintptr(index))
	return int(int32(v))
}

func sendMouse(screenX, screenY int, flags uint32) {
	vx := getSystemMetrics(smXVirtualScreen)
	vy := getSystemMetrics(smYVirtualScreen)
	vw := getSystemMetrics(smCXVirtualScreen)
	vh := getSystemMetrics(smCYVirtualScreen)
	if vw <= 1 {
		vw = max(1, getSystemMetrics(smCXScreen))
	}
	if vh <= 1 {
		vh = max(1, getSystemMetrics(smCYScreen))
	}
	ax := int32(math.Round(float64(screenX-vx) * 65535.0 / float64(vw-1)))
	ay := int32(math.Round(float64(screenY-vy) * 65535.0 / float64(vh-1)))
	in := winInput{
		typ: inputMouse,
		mi: mouseInput{
			dx:      ax,
			dy:      ay,
			dwFlags: flags | mouseEventAbsolute | mouseEventVirtualDesk,
		},
	}
	_, _, _ = procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func findProcessWindow(timeout time.Duration) (uintptr, error) {
	selfPID := uint32(os.Getpid())
	var found uintptr
	cb := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		var pid uint32
		_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != selfPID {
			return 1
		}
		var cr winRect
		_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr)))
		if cr.Right-cr.Left >= 300 && cr.Bottom-cr.Top >= 200 {
			found = hwnd
			return 0
		}
		return 1
	})
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		found = 0
		_, _, _ = procEnumWindows.Call(cb, 0)
		if found != 0 {
			return found, nil
		}
		time.Sleep(30 * time.Millisecond)
	}
	return 0, errors.New("timed out waiting for visible benchmark window")
}

func windowDPI(hwnd uintptr) int {
	if procGetDpiForWindow.Find() == nil {
		if dpi, _, _ := procGetDpiForWindow.Call(hwnd); dpi > 0 {
			return int(dpi)
		}
	}
	return 96
}

func positionWindowVisible(hwnd uintptr, title string) (winPoint, winRect, error) {
	if ptr, err := syscall.UTF16PtrFromString(title); err == nil {
		_, _, _ = procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(ptr)))
		runtime.KeepAlive(ptr)
	}
	var wr winRect
	_, _, _ = procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
	winW := int(wr.Right - wr.Left)
	winH := int(wr.Bottom - wr.Top)
	scrW := getSystemMetrics(smCXScreen)
	scrH := getSystemMetrics(smCYScreen)

	posX, posY := 40, 40
	if posX+winW > scrW {
		posX = max(0, scrW-winW)
	}
	if posY+winH > scrH {
		posY = max(0, scrH-winH)
	}
	_, _, _ = procSetWindowPos.Call(hwnd, hwndTopMost, uintptr(posX), uintptr(posY), 0, 0, swpNoSize|swpShowWindow)
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	time.Sleep(200 * time.Millisecond)

	var cr winRect
	if ret, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr))); ret == 0 {
		return winPoint{}, winRect{}, errors.New("GetClientRect failed")
	}
	origin := winPoint{X: 0, Y: 0}
	if ret, _, _ := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin))); ret == 0 {
		return winPoint{}, winRect{}, errors.New("ClientToScreen failed")
	}
	return origin, cr, nil
}

func readProcessMemoryMB() (workingSetMB, peakWorkingSetMB, heapAllocMB float64) {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	heapAllocMB = round2(float64(ms.HeapAlloc) / (1024 * 1024))
	if procK32GetProcessMemoryInfo.Find() == nil {
		h, _, _ := procGetCurrentProcess.Call()
		var pmc processMemoryCounters
		pmc.cb = uint32(unsafe.Sizeof(pmc))
		if ret, _, _ := procK32GetProcessMemoryInfo.Call(h, uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.cb)); ret != 0 {
			workingSetMB = round2(float64(pmc.workingSetSize) / (1024 * 1024))
			peakWorkingSetMB = round2(float64(pmc.peakWorkingSetSize) / (1024 * 1024))
		}
	}
	return
}

func main() {
	runIndex := flag.Int("run", 1, "Run index (1..3)")
	profile := flag.String("profile", "baseline", "Benchmark profile: baseline or features")
	barsCount := flag.Int("bars", benchBarCount, "Number of in-memory historical bars")
	dragSec := flag.Int("drag-seconds", 30, "Duration in seconds for drag & crosshair benchmark")
	liveTicks := flag.Int("live-ticks", 300, "Number of 10 Hz last-bar updates (300 = 30s)")
	outFile := flag.String("out", "", "Optional JSON output path")
	flag.Parse()
	if *profile != "baseline" && *profile != "features" {
		fmt.Fprintln(os.Stderr, "-profile must be baseline or features")
		os.Exit(2)
	}
	features := *profile == "features"
	rightOffset := 0
	if features {
		rightOffset = 8
	}

	if *barsCount < benchVisibleBars || *dragSec <= 0 || *liveTicks <= 0 {
		fmt.Fprintln(os.Stderr, "fixture needs at least 250 bars, positive drag duration and live tick count")
		os.Exit(2)
	}

	// Improve Windows sleep precision from ~15.6ms to ~1ms during measurement.
	_, _, _ = procTimeBeginPeriod.Call(1)
	defer procTimeEndPeriod.Call(1)

	// Prepare all 100,000 bars in memory before starting the UI window so
	// generation time is excluded from first-frame latency (per PROJECT-SPEC).
	bars := makeBenchBars(*barsCount)
	lastBase := bars[len(bars)-1]

	var benchErr error
	var report runReport

	nsgo.Run(func(cx *core.Scope) core.Node {
		c := klinechart.New(cx, klinechart.Options{
			Height: benchWindowHeight,
			TestID: "bench-chart",
		})
		if features {
			c.SetRightOffsetBars(float64(rightOffset))
			c.SetCursorAxisBadgesVisible(true)
			c.SetLastPriceLineVisible(true)
			c.SetPaneLegendsVisible(true)
			if err := c.AddPane(klinechart.PaneOptions{ID: "macd", Label: "MACD (12,26,9)"}); err != nil {
				panic(err)
			}
			if err := c.AddIndicator("bench-macd", "MACD", "macd"); err != nil {
				panic(err)
			}
		}

		started := false
		layoutReady := make(chan struct{})
		closeOnce := func() {
			if !started {
				started = true
				close(layoutReady)
			}
		}

		go func() {
			defer func() {
				// Always release left button and unpin topmost before exiting.
				sendMouse(100, 100, mouseEventLeftUp)
			}()
			rep, err := executeBenchmark(cx, c, bars, lastBase, layoutReady, *runIndex, *dragSec, *liveTicks, *profile, rightOffset)
			report, benchErr = rep, err
			if hwnd, ferr := findProcessWindow(500 * time.Millisecond); ferr == nil {
				_, _, _ = procSetWindowPos.Call(hwnd, hwndNoTopMost, 0, 0, 0, 0, swpNoSize)
				_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
			}
			time.Sleep(400 * time.Millisecond)
			finishAndExit(report, benchErr, *outFile)
		}()

		return core.View{
			Style: core.Style{
				Width:      core.Pct(100),
				Height:     core.Pct(100),
				Background: core.RGBA(0x101722, 1),
			},
			OnLayout: func(b core.Bounds) {
				if b.Size.Height >= 140 {
					c.SetHeight(float64(b.Size.Height))
					closeOnce()
				}
			},
			Children: []core.Node{c.View()},
		}
	}, nsgo.WindowSize(benchWindowWidth, benchWindowHeight))

	finishAndExit(report, benchErr, *outFile)
}

func finishAndExit(report runReport, err error, outFile string) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "[winbench] FAILED: %v\n", err)
		os.Exit(1)
	}
	raw, mErr := json.MarshalIndent(report, "", "  ")
	if mErr != nil {
		fmt.Fprintf(os.Stderr, "[winbench] marshal error: %v\n", mErr)
		os.Exit(1)
	}
	if outFile != "" {
		if wErr := os.WriteFile(outFile, raw, 0644); wErr != nil {
			fmt.Fprintf(os.Stderr, "[winbench] write %s: %v\n", outFile, wErr)
			os.Exit(1)
		}
	}
	fmt.Printf("Run #%d | DPI: %d (%d%%) | Client: %dx%d | Visible: %d bars | Probe: %.2f ms\n",
		report.RunIndex, report.DPI, report.ScalePercent,
		report.ClientPhysicalW, report.ClientPhysicalH, report.VisibleBars, report.ProbeBitBltMs)
	fmt.Printf("  First frame  : %6.2f ms (budget <= 2000 ms) [%s]\n", report.FirstFrameMs, passTag(report.PassFirstFrame))
	fmt.Printf("  Drag+Hover   : P50 %6.2f ms | P95 %6.2f ms (%d/%d matched, drag P95=%.2f, hover P95=%.2f) [%s]\n",
		report.DragAndHover.P50Ms, report.DragAndHover.P95Ms,
		report.DragAndHover.MatchedSamples, report.DragAndHover.TargetSamples,
		report.Drag.P95Ms, report.Hover.P95Ms, passTag(report.PassDragAndHover))
	fmt.Printf("  10 Hz Live   : P50 %6.2f ms | P95 %6.2f ms (%d/%d matched) [%s]\n",
		report.Live10Hz.P50Ms, report.Live10Hz.P95Ms,
		report.Live10Hz.MatchedSamples, report.Live10Hz.TargetSamples, passTag(report.PassLive10Hz))
	fmt.Printf("  Memory       : WorkingSet %.1f MB | Peak %.1f MB | GoHeap %.1f MB | Retained %.1f MB\n",
		report.WorkingSetMB, report.PeakWorkingSetMB, report.GoHeapAllocMB, report.GoHeapRetainedMB)
	os.Exit(0)
}

func passTag(ok bool) string {
	if ok {
		return "PASS"
	}
	return "FAIL"
}

func executeBenchmark(
	cx *core.Scope,
	c *klinechart.Chart,
	bars []klinechart.Bar,
	lastBase klinechart.Bar,
	layoutReady <-chan struct{},
	runIndex, dragSec, liveTicks int, profile string, rightOffset int,
) (runReport, error) {
	rep := runReport{
		Profile:         profile,
		RightOffsetBars: rightOffset,
		RunIndex:        runIndex,
		Timestamp:       time.Now().Format(time.RFC3339),
		BarCount:        len(bars),
		WindowLogicalW:  benchWindowWidth,
		WindowLogicalH:  benchWindowHeight,
	}

	select {
	case <-layoutReady:
	case <-time.After(5 * time.Second):
		return rep, errors.New("chart OnLayout did not fire within 5s")
	}

	hwnd, err := findProcessWindow(5 * time.Second)
	if err != nil {
		return rep, err
	}
	title := fmt.Sprintf("KLineChart-nsgo WinBench Run #%d (Do not move mouse)", runIndex)
	origin, cr, err := positionWindowVisible(hwnd, title)
	if err != nil {
		return rep, err
	}
	cw, ch := int(cr.Right-cr.Left), int(cr.Bottom-cr.Top)
	dpi := windowDPI(hwnd)
	scale := float64(dpi) / 96.0
	rep.ClientPhysicalW = cw
	rep.ClientPhysicalH = ch
	rep.DPI = dpi
	rep.ScalePercent = int(math.Round(scale * 100))
	rep.OfficialFixture = dpi == 144 && cw == benchWindowWidth*3/2 && ch == benchWindowHeight*3/2 &&
		len(bars) == benchBarCount && dragSec == 30 && liveTicks == 300

	// Wait briefly for empty "No data" frame to settle cleanly.
	time.Sleep(350 * time.Millisecond)

	// Main ROI covering central candlestick + crosshair + tooltip area.
	gutterPx := int(math.Round(70 * scale))
	plotW := max(200, cw-gutterPx)
	mainX := int(origin.X) + int(float64(plotW)*0.18)
	mainY := int(origin.Y) + int(float64(ch)*0.08)
	mainW := max(160, int(float64(plotW)*0.56))
	mainH := max(160, int(float64(ch)*0.52))

	mainProbe, err := newScreenProbe(mainW, mainH)
	if err != nil {
		return rep, err
	}
	defer mainProbe.Close()

	beforeMain := make([]byte, mainW*mainH*4)
	afterMain := make([]byte, mainW*mainH*4)

	// Measure baseline BitBlt overhead (average of 5 captures).
	tCal := time.Now()
	for range 5 {
		if err := mainProbe.Capture(mainX, mainY, beforeMain); err != nil {
			return rep, err
		}
	}
	rep.ProbeBitBltMs = round2(float64(time.Since(tCal).Microseconds()) / 5000.0)

	// -------------------------------------------------------------------------
	// Phase 1: First Frame (in-memory 100k bars -> visible candles on screen)
	// -------------------------------------------------------------------------
	if err := mainProbe.Capture(mainX, mainY, beforeMain); err != nil {
		return rep, err
	}
	t0 := time.Now()
	setDone := make(chan error, 1)
	cx.Post(func() {
		err := c.SetData(bars)
		if err == nil {
			c.ZoomAt(visibleSpan(true, rightOffset), 1)
		}
		setDone <- err
	})

	firstFrameDeadline := time.Now().Add(10 * time.Second)
	var firstFrameDur time.Duration
	for time.Now().Before(firstFrameDeadline) {
		if err := mainProbe.Capture(mainX, mainY, afterMain); err != nil {
			return rep, err
		}
		if changedRows(beforeMain, afterMain, mainW, 15) >= 16 {
			firstFrameDur = time.Since(t0)
			break
		}
		time.Sleep(1 * time.Millisecond)
	}
	if err := <-setDone; err != nil {
		return rep, fmt.Errorf("SetData failed: %w", err)
	}
	if firstFrameDur == 0 {
		return rep, errors.New("first frame pixel change was not detected (is the window occluded?)")
	}
	rep.FirstFrameMs = round2(float64(firstFrameDur.Microseconds()) / 1000.0)

	time.Sleep(350 * time.Millisecond)

	// Query visible bar count to confirm ~250 visible bars.
	visCh := make(chan int, 1)
	cx.Post(func() {
		r := c.VisibleRange()
		visCh <- r.To - r.From
	})
	rep.VisibleBars = <-visCh

	// -------------------------------------------------------------------------
	// Phase 2: 30s Drag & Crosshair Hover (alternating cycles)
	// -------------------------------------------------------------------------
	// Pan slightly into history so drags in either direction never clamp on edges.
	panReady := make(chan int, 1)
	cx.Post(func() {
		c.PanBars(-2000)
		c.ZoomAt(visibleSpan(false, rightOffset), .5)
		r := c.VisibleRange()
		panReady <- r.To - r.From
	})
	rep.DragStartBars = <-panReady
	time.Sleep(250 * time.Millisecond)

	dragStart := time.Now()
	dragEnd := dragStart.Add(time.Duration(dragSec) * time.Second)

	var dragSamples, hoverSamples, combinedSamples []float64
	dragTargets, hoverTargets := 0, 0

	midY := int(origin.Y) + int(float64(ch)*0.34)
	baseX := int(origin.X) + int(float64(plotW)*0.45)
	stepPx := max(18, int(math.Round(24*scale)))

	cycle := 0
	for time.Now().Before(dragEnd) {
		// Sub-phase 2A: Real pointer drag (press down -> 8 drag steps -> release)
		startX := baseX - stepPx*2
		sendMouse(startX, midY, mouseEventMove)
		time.Sleep(25 * time.Millisecond)
		sendMouse(startX, midY, mouseEventMove|mouseEventLeftDown)
		time.Sleep(25 * time.Millisecond)

		dir := 1
		if cycle%2 == 1 {
			dir = -1
		}
		curX := startX
		// First move exceeds PanActivation (6 logical points) to engage pan.
		curX += dir * stepPx
		for s := 0; s < 8 && time.Now().Before(dragEnd); s++ {
			if err := mainProbe.Capture(mainX, mainY, beforeMain); err != nil {
				sendMouse(curX, midY, mouseEventMove|mouseEventLeftUp)
				return rep, err
			}
			dragTargets++
			tStep := time.Now()
			sendMouse(curX, midY, mouseEventMove)
			lat, ok, perr := waitForPixels(mainProbe, mainX, mainY, afterMain, tStep, 140*time.Millisecond, func(b []byte) bool {
				return changedRows(beforeMain, b, mainW, 12) >= 10
			})
			if perr != nil {
				sendMouse(curX, midY, mouseEventMove|mouseEventLeftUp)
				return rep, perr
			}
			if ok {
				ms := float64(lat.Microseconds()) / 1000.0
				dragSamples = append(dragSamples, ms)
				combinedSamples = append(combinedSamples, ms)
			}
			curX += dir * stepPx
			// Keep cursor comfortably inside plot area.
			if curX < int(origin.X)+int(float64(plotW)*0.22) || curX > int(origin.X)+int(float64(plotW)*0.70) {
				dir = -dir
				curX += dir * stepPx * 2
			}
			// Pace slightly so gestures span the full 30s cleanly.
			if rem := 90*time.Millisecond - time.Since(tStep); rem > 0 {
				time.Sleep(rem)
			}
		}
		sendMouse(curX, midY, mouseEventMove|mouseEventLeftUp)
		time.Sleep(80 * time.Millisecond)

		// Sub-phase 2B: Crosshair hover across distinct candle columns
		for s := 0; s < 6 && time.Now().Before(dragEnd); s++ {
			hx := int(origin.X) + int(float64(plotW)*(0.26+float64(s)*0.07))
			hy := int(origin.Y) + int(float64(ch)*(0.24+float64(s%3)*0.11))
			if err := mainProbe.Capture(mainX, mainY, beforeMain); err != nil {
				return rep, err
			}
			hoverTargets++
			tStep := time.Now()
			sendMouse(hx, hy, mouseEventMove)
			lat, ok, perr := waitForPixels(mainProbe, mainX, mainY, afterMain, tStep, 120*time.Millisecond, func(b []byte) bool {
				return changedPixels(beforeMain, b, 2) >= 12
			})
			if perr != nil {
				return rep, perr
			}
			if ok {
				ms := float64(lat.Microseconds()) / 1000.0
				hoverSamples = append(hoverSamples, ms)
				combinedSamples = append(combinedSamples, ms)
			}
			if rem := 90*time.Millisecond - time.Since(tStep); rem > 0 {
				time.Sleep(rem)
			}
		}
		cycle++
	}
	rep.DragDurationSec = round2(time.Since(dragStart).Seconds())
	rep.Drag = summarize(dragSamples, dragTargets)
	rep.Hover = summarize(hoverSamples, hoverTargets)
	rep.DragAndHover = summarize(combinedSamples, dragTargets+hoverTargets)

	// -------------------------------------------------------------------------
	// Phase 3: 30s 10 Hz Last-Bar Updates (300 ticks at 100ms cadence)
	// -------------------------------------------------------------------------
	// Move cursor out of plot area and snap back to latest ~250 bars.
	sendMouse(int(origin.X)+cw-8, int(origin.Y)+8, mouseEventMove)

	type volumePosition struct {
		count int
		x     float64
		ys    [9]float64 // index 0 is the initial volume; 1..8 are fixture tick levels
		ok    bool
	}
	tailReset := make(chan volumePosition, 1)
	cx.Post(func() {
		c.ScrollToLatest()
		c.ZoomAt(visibleSpan(true, rightOffset), 1)
		r := c.VisibleRange()
		pos := volumePosition{count: r.To - r.From, ok: true}
		for i := range pos.ys {
			volume := lastBase.Volume
			if i > 0 {
				volume = tailTickBar(lastBase, i-1).Volume
			}
			p, ok := c.DataToScreen(klinechart.DataPoint{Pane: klinechart.VolumePane, Timestamp: lastBase.Timestamp, Value: volume})
			pos.x, pos.ys[i], pos.ok = p.X, p.Y, pos.ok && ok
		}
		tailReset <- pos
	})
	pos := <-tailReset
	rep.LiveStartBars, rep.TailProbeX = pos.count, pos.x
	if !pos.ok || pos.x < 0 || int(math.Round(pos.x*scale)) >= plotW {
		return rep, errors.New("cannot resolve the actual last volume bar")
	}
	time.Sleep(350 * time.Millisecond)

	// Probe only inside the actual last volume column. For each update,
	// sample where that specific height transition must add/remove pixels.
	// Latest-price/legend/indicator pixels cannot satisfy this probe.
	const tailW, tailH = 1, 3
	tailX := int(origin.X) + int(math.Round(pos.x*scale))
	tailProbe, err := newScreenProbe(tailW, tailH)
	if err != nil {
		return rep, err
	}
	defer tailProbe.Close()
	beforeTail := make([]byte, tailW*tailH*4)
	afterTail := make([]byte, tailW*tailH*4)
	var liveSamples []float64
	liveStart := time.Now()
	for k := range liveTicks {
		scheduled := liveStart.Add(time.Duration(k) * 100 * time.Millisecond)
		if wait := time.Until(scheduled); wait > 0 {
			time.Sleep(wait)
		}
		current, previous := k%8+1, 0
		if k > 0 {
			previous = (k-1)%8 + 1
		}
		y0, y1 := pos.ys[previous]*scale, pos.ys[current]*scale
		if math.Abs(y0-y1) < tailH+2 {
			return rep, errors.New("last volume height transition is too small for a pixel probe")
		}
		tailY := int(origin.Y) + int(math.Round((y0+y1)/2)) - tailH/2
		if err := tailProbe.Capture(tailX, tailY, beforeTail); err != nil {
			return rep, err
		}
		tickBar := tailTickBar(lastBase, k)
		tickDone := make(chan error, 1)
		tInput := time.Now()
		cx.Post(func() { tickDone <- c.UpdateBar(tickBar) })
		lat, ok, perr := waitForPixels(tailProbe, tailX, tailY, afterTail, tInput, 90*time.Millisecond, func(b []byte) bool {
			return changedPixels(beforeTail, b, 1) >= 2
		})
		select {
		case err := <-tickDone:
			if err != nil {
				return rep, err
			}
		case <-time.After(2 * time.Second):
			return rep, errors.New("last-bar update was not handled")
		}
		if perr != nil {
			return rep, perr
		}
		if ok {
			liveSamples = append(liveSamples, float64(lat.Microseconds())/1000.0)
		}
	}
	rep.Live10Hz = summarize(liveSamples, liveTicks)

	rep.WorkingSetMB, rep.PeakWorkingSetMB, rep.GoHeapAllocMB = readProcessMemoryMB()
	// Record true retained chart heap separately from transient allocations.
	// Collection is after the final event, not inside any latency sample.
	runtime.GC()
	_, _, rep.GoHeapRetainedMB = readProcessMemoryMB()
	runtime.KeepAlive(c)
	rep.score()
	return rep, nil
}

func waitForPixels(
	probe *screenProbe,
	x, y int,
	after []byte,
	t0 time.Time,
	timeout time.Duration,
	match func([]byte) bool,
) (time.Duration, bool, error) {
	deadline := t0.Add(timeout)
	for time.Now().Before(deadline) {
		if err := probe.Capture(x, y, after); err != nil {
			return 0, false, err
		}
		if match(after) {
			return time.Since(t0), true, nil
		}
		time.Sleep(1 * time.Millisecond)
	}
	return 0, false, nil
}

```

## File: cmd/winbench/stats_test.go
```go
package main

import (
	"math"
	"testing"

	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

func TestMakeBenchBarsValidAndStableTailScale(t *testing.T) {
	bars := makeBenchBars(1000)
	if err := klinechart.ValidateData(bars); err != nil {
		t.Fatalf("bench bars invalid: %v", err)
	}
	last := bars[len(bars)-1]
	prevVol := -1.0
	for k := range 16 {
		b := tailTickBar(last, k)
		if err := klinechart.ValidateData([]klinechart.Bar{b}); err != nil {
			t.Fatalf("tick %d invalid: %v", k, err)
		}
		if b.Volume >= tailVolumeCeiling {
			t.Fatalf("tick %d volume %g exceeds ceiling %g", k, b.Volume, tailVolumeCeiling)
		}
		if b.Volume == prevVol {
			t.Fatalf("consecutive ticks %d had identical volume %g", k, b.Volume)
		}
		prevVol = b.Volume
	}
}

func TestSummarizePercentiles(t *testing.T) {
	samples := make([]float64, 100)
	for i := range samples {
		samples[i] = float64(i + 1)
	}
	got := summarize(samples, 100)
	if got.MatchedSamples != 100 || got.MinMs != 1 || got.MaxMs != 100 {
		t.Fatalf("unexpected bounds: %+v", got)
	}
	if math.Abs(got.P50Ms-50.5) > 0.01 || math.Abs(got.P95Ms-95.05) > 0.01 {
		t.Fatalf("unexpected percentiles: %+v", got)
	}
}

func TestRunScoresFixtureAndInteractionIndividually(t *testing.T) {
	pass := summarize([]float64{18, 19}, 2)
	r := runReport{VisibleBars: 250, DragStartBars: 250, LiveStartBars: 250,
		FirstFrameMs: 35, GoHeapRetainedMB: 25, DragAndHover: pass, Drag: pass, Hover: pass, Live10Hz: pass}
	r.score()
	if !r.PassAll || visibleSpan(true, 8) != 258 || visibleSpan(false, 8) != 250 {
		t.Fatal("valid fixture did not pass", r)
	}
	r.LiveStartBars = 242
	r.score()
	if r.PassAll || r.PassFixture {
		t.Fatal("blank slots counted as real bars")
	}
	r.LiveStartBars = 250
	r.Hover = summarize([]float64{18, 19}, 3)
	r.score()
	if r.PassAll || r.PassDragAndHover || r.Hover.MissedSamples != 1 {
		t.Fatal("combined metrics masked a failing hover subgroup")
	}
}

func TestChangedRowsRejectsSingleOverlay(t *testing.T) {
	a, b := make([]byte, 40*20*4), make([]byte, 40*20*4)
	for x := range 40 {
		b[(4*40+x)*4] = 255
	}
	if got := changedRows(a, b, 40, 12); got != 1 {
		t.Fatalf("horizontal overlay matched %d rows; want 1", got)
	}
	for y := 8; y < 19; y++ {
		for x := range 20 {
			b[(y*40+x)*4+1] = 255
		}
	}
	if got := changedRows(a, b, 40, 12); got < 10 {
		t.Fatalf("fixture glyphs matched only %d rows", got)
	}
}

```

## File: cmd/winbench/stats.go
```go
package main

import (
	"math"
	"slices"

	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

const (
	benchBarCount     = 100_000
	benchVisibleBars  = 250
	benchWindowWidth  = 1280
	benchWindowHeight = 720
	tailVolumeCeiling = 360_000.0
)

type metricSummary struct {
	TargetSamples  int     `json:"target_samples"`
	MatchedSamples int     `json:"matched_samples"`
	MissedSamples  int     `json:"missed_samples"`
	MinMs          float64 `json:"min_ms"`
	P50Ms          float64 `json:"p50_ms"`
	P95Ms          float64 `json:"p95_ms"`
	MaxMs          float64 `json:"max_ms"`
	MeanMs         float64 `json:"mean_ms"`
}

type runReport struct {
	Profile          string        `json:"profile"`
	OfficialFixture  bool          `json:"official_fixture"`
	RightOffsetBars  int           `json:"right_offset_bars"`
	DragStartBars    int           `json:"drag_start_bars"`
	LiveStartBars    int           `json:"live_start_bars"`
	TailProbeX       float64       `json:"tail_probe_x"`
	PassFixture      bool          `json:"pass_fixture"`
	RunIndex         int           `json:"run_index"`
	Timestamp        string        `json:"timestamp"`
	BarCount         int           `json:"bar_count"`
	VisibleBars      int           `json:"visible_bars"`
	WindowLogicalW   int           `json:"window_logical_w"`
	WindowLogicalH   int           `json:"window_logical_h"`
	ClientPhysicalW  int           `json:"client_physical_w"`
	ClientPhysicalH  int           `json:"client_physical_h"`
	DPI              int           `json:"dpi"`
	ScalePercent     int           `json:"scale_percent"`
	ProbeBitBltMs    float64       `json:"probe_bitblt_ms"`
	FirstFrameMs     float64       `json:"first_frame_ms"`
	DragDurationSec  float64       `json:"drag_duration_sec"`
	Drag             metricSummary `json:"drag"`
	Hover            metricSummary `json:"hover"`
	DragAndHover     metricSummary `json:"drag_and_hover"`
	Live10Hz         metricSummary `json:"live_10hz"`
	WorkingSetMB     float64       `json:"working_set_mb"`
	PeakWorkingSetMB float64       `json:"peak_working_set_mb"`
	GoHeapAllocMB    float64       `json:"go_heap_alloc_mb"`
	GoHeapRetainedMB float64       `json:"go_heap_retained_mb"`
	PassHeap         bool          `json:"pass_heap"`
	PassFirstFrame   bool          `json:"pass_first_frame"`
	PassDragAndHover bool          `json:"pass_drag_and_hover"`
	PassLive10Hz     bool          `json:"pass_live_10hz"`
	PassAll          bool          `json:"pass_all"`
}

// makeBenchBars generates deterministic OHLCV data matching the repository's
// 100,000-bar fixture while keeping a fixed volume ceiling inside the visible
// tail so 10 Hz updates test the same-scale fast path with 8 distinct heights.
func makeBenchBars(n int) []klinechart.Bar {
	bars := make([]klinechart.Bar, n)
	const startTs int64 = 1_790_000_000_000
	for i := range bars {
		p := 125.0 + math.Sin(float64(i)/20.0)*8.0
		cl := p + float64(i%3-1)*0.5
		bars[i] = klinechart.Bar{
			Timestamp: startTs + int64(i)*60_000,
			Open:      p,
			High:      max(p, cl) + 0.8,
			Low:       min(p, cl) - 0.8,
			Close:     cl,
			Volume:    100_000 + float64(i%17)*250,
		}
	}
	if n >= 20 {
		// Pin the visible volume scale ceiling without distorting price scale.
		bars[n-15].Volume = tailVolumeCeiling
	}
	if n >= 1 {
		last := &bars[n-1]
		last.Open = 125.0
		last.High = 127.0
		last.Low = 123.0
		last.Close = 125.0
		last.Volume = 160_000
	}
	return bars
}

// tailTickBar returns the k-th 10 Hz update for the final bar. It cycles
// through 8 distinct volume heights and close positions inside [Low, High]
// so every tick visibly repaints the tail without rescaling either axis.
func tailTickBar(base klinechart.Bar, step int) klinechart.Bar {
	level := step % 8
	base.Open = 125.0
	base.High = 127.0
	base.Low = 123.0
	base.Close = 124.0 + float64(level)*0.28
	base.Volume = float64(level+1) * 40_000
	return base
}

func summarize(samples []float64, target int) metricSummary {
	out := metricSummary{
		TargetSamples:  target,
		MatchedSamples: len(samples),
		MissedSamples:  max(0, target-len(samples)),
	}
	if len(samples) == 0 {
		return out
	}
	sorted := slices.Clone(samples)
	slices.Sort(sorted)
	sum := 0.0
	for _, v := range sorted {
		sum += v
	}
	out.MinMs = round2(sorted[0])
	out.P50Ms = round2(percentile(sorted, 0.50))
	out.P95Ms = round2(percentile(sorted, 0.95))
	out.MaxMs = round2(sorted[len(sorted)-1])
	out.MeanMs = round2(sum / float64(len(sorted)))
	return out
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	idx := p * float64(len(sorted)-1)
	lo := int(math.Floor(idx))
	hi := int(math.Ceil(idx))
	if lo == hi {
		return sorted[lo]
	}
	frac := idx - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// drag starts away from the right edge, where the whole slot span is data.
// When following, include the explicit blank columns in the requested span.
func visibleSpan(following bool, rightOffset int) int {
	if following {
		return benchVisibleBars + rightOffset
	}
	return benchVisibleBars
}

func metricPass(m metricSummary, minMatch float64) bool {
	return m.TargetSamples > 0 && m.MatchedSamples > 0 &&
		float64(m.MatchedSamples)/float64(m.TargetSamples) >= minMatch && m.P95Ms > 0 && m.P95Ms <= 33.3
}

func (r *runReport) score() {
	r.PassFixture = r.VisibleBars == benchVisibleBars && r.DragStartBars == benchVisibleBars && r.LiveStartBars == benchVisibleBars
	r.PassFirstFrame = r.FirstFrameMs > 0 && r.FirstFrameMs <= 2000
	r.PassDragAndHover = metricPass(r.DragAndHover, .90) && metricPass(r.Drag, .90) && metricPass(r.Hover, .90)
	r.PassLive10Hz = metricPass(r.Live10Hz, .95)
	r.PassHeap = r.GoHeapRetainedMB > 0 && r.GoHeapRetainedMB <= 35
	r.PassAll = r.PassFixture && r.PassFirstFrame && r.PassDragAndHover && r.PassLive10Hz && r.PassHeap
}

// Count actual spans of changed rows, not a single thin overlay across the
// window. In the first-frame/drag ROI, candle glyphs change many pixels in
// many rows; a horizontal latest-price line is not proof of a candle frame.
func changedRows(a, b []byte, width int, minPixels int) int {
	if width <= 0 {
		return 0
	}
	count, step := 0, width*4
	for i := 0; i+step <= min(len(a), len(b)); i += step {
		if changedPixels(a[i:i+step], b[i:i+step], 1) >= minPixels {
			count++
		}
	}
	return count
}

func changedPixels(a, b []byte, stridePixels int) int {
	step := max(1, stridePixels) * 4
	count := 0
	for i := 0; i+2 < len(a) && i+2 < len(b); i += step {
		db := absDiff(a[i], b[i])
		dg := absDiff(a[i+1], b[i+1])
		dr := absDiff(a[i+2], b[i+2])
		if db+dg+dr > 9 {
			count++
		}
	}
	return count
}

func absDiff(a, b byte) int {
	return max(int(a)-int(b), int(b)-int(a))
}

```

## File: docs/AUDIT-FOLLOW-UP.md
```md
# 第二轮核查的收口范围

基线：`main` 的 `bf794dd8e8af14b5f99d438528c3f3bccf75335e`（已合并 PR #3）。

1. 十字光标读数优先留在当前窗格。底部窗格只够一行时显示一行并标记余项，不把框挪到上一窗格；没有空间则不覆盖邻窗。最小 140pt 图仍保留 OHLCV、时间和前收涨跌幅的五行提示，缩小行距，保住时间尺。
2. 价格刻度按可见范围取整，选到稀疏刻度时尝试较细一档。保持精度下界和有界迭代；极窄区间仍可只显示一个能区分的标签。
3. 独立前插分页只发布一个一致快照，空页和重叠页不发通知。工作台的命令行和 Indicator 按钮共用可选指标列表，旧 RSI 的公式不变；`RSI-WILDER` 仍是独立口径，按固定上游约定，全平在预热后为 100。
4. 无状态指标按行留出前插空间，命中余量时只重算新增行及旧预热前缀。预留耗尽仍需复制；递推指标继续从新历史种子重算，数值不打折。
5. 绘图拒绝无效 Y 比例尺和非有限坐标。有效比例尺下极远点仍参与有界裁剪，竖线仍只依赖时间和窗格。

对触控板手势、轴浮标、默认 MA 重构和跨帧尺度缓存不作改动。这是可运行的候选版本，现有 Windows 实机和拖动发布门槛不变。交付说明和同条件数据前插基准见整包的 `evidence/VALIDATION.md`。

```

## File: docs/AUDIT-IMPLEMENTATION.md
```md
# 审查后实施计划与验收项

基线：`main` 的 `dd3467640f92f100c83b075bafe1a53ed97d3787`。
每步小提交独立回退，合并回归从同一份归档源码构建。

| 审查项 | 实施与验收 |
|---|---|
| 1.2 | 先对旧版复现缩量越界。统一替换路径，批量发布数据、品种、代次、视窗和画线。用原始图表和真实按钮入口验证只看见一个完整快照；无效数据与旧代次仍拒绝。 |
| 1.3 | 绘图工具与画线编辑分开；拖动识别取消当前按压时，只清临时预览，保留首锚点。通过 NSGo 拖动、画线编辑回归和 GTK 实窗保存记录。 |
| 1.1 | 水平线按价格与所属窗格渲染、裁剪与命中，保留 v1 JSON 时间戳；验证缺历史、重载、空图、其他类型等待锚点。 |
| 2.2 | OHLCV 与所属窗格的读数分别保留，前收来自上一根已载入行情；测试 MACD 三个输出、无前收和图层不受影响。本轮未加坐标轴悬浮标签。 |
| 1.5 | 保留旧 `RSI`；新增显式 `RSI-WILDER`，以样本、全平、预热和增量/全量一致性验收。 |
| 3.2 | K 线和默认均线预留前插空间，递推指标预留适量容量；验证大跨页、索引、尾更新、等价重建。100k + 100 前插用同条件基准记录时间和分配；递推计算仍必须更换种子后重算。 |
| 2.1 / 3.1 | 默认 MA 行为不变，宿主可整体隐藏；轴范围同步排除隐藏均线。顺带去掉有价格指标时的第二遍原始价轴扫描。暂不引入跨帧尺度缓存，须先证明稳态末根热点和正确的失效边界。 |
| 2.3 | 有界取齐价格单位，测试极端浮点、重复标签、空值和普通坐标。不更改成交量/独立窗格的缩放规则。 |
| 1.4 | 保留目前的触控板横向平移、实体鼠标滚轮缩放和捏合手势。须用真实设备在 GTK、Windows 验证始/终/惯性事件才能安全接保留画布；不给竖滑私自改默认含义。 |

本轮不改变公开版本、不开 PR；Linux 虚拟显示与 Windows 真实交互不是同一验收。

```

## File: docs/COMPATIBILITY.md
```md
# 兼容矩阵与发布门禁

基线是 [KLineChart v10.1.1](https://github.com/klinecharts/KLineChart/tree/4a67cb9c0ac5395b0f0c65197ba5c1230b09cda0)
的核心行为，不是 JavaScript API 或每个内置指标/画线的克隆。此文以
[项目规范](PROJECT-SPEC.md)和[路线图](ROADMAP.md)为验收依据，不更改原发布门槛。

| 能力 | 原生实现 | 验证 |
| --- | --- | --- |
| 数据接入与生命周期 | 批量替换、最新 K 更新/新开 K、历史前插、防止过期版本写入、Data/Scope 清理 | P0 Go/NSGo 回归，工作台本地 CSV、回放以及通过标准输入逐根接收同时间戳更新和新行情 |
| 视窗 | 保留历史锚点、按指针 X 缩放（可配滚轮灵敏度）、独立跟随状态、横移、框选区间放大、统一 X 等距交易记录 | P0 属性/交互回归，GTK XTEST，Windows 11 150% DPI 实机压测 |
| 绘制与可配置外观 | 实体/空心蜡烛、OHLC 线、收盘折线、分时面积图、可选分时均价线（VWAP）、成交量、MA5/10/20（可显隐）、线性/对数/百分比价格轴与时区、空图、自定义主题；中文工作台支持暗夜/纸墨/复盘/极客 4 套可热切换皮肤 | Go/NSGo 回归，GTK 实窗，Windows 11 150% DPI 运行 |
| 多窗格与指标 | 稳定 Pane ID、共享 X、独立 Y（支持右轴拖拽缩放与双击复位）、分割线拖拽改高度、折叠/单窗格最大化、MACD/EMA/BOLL/RSI/RSI-WILDER/KDJ、Go 宿主自定义注册 | 从全量和前插/更新计算结果相同；预热、独立轴、移除与跨窗格命中测试 |
| 绘图工具 | 水平/垂直线、趋势线段、矩形、斐波那契回撤、射线和无限直线；选中、拖动、两点图形的端点编辑、删除、按 Series 保存恢复 | NSGo 操作、数据锚点回归、GTK 实窗 |
| 接入包与压测 | 完整源码、中文四皮肤工作台（含图标与原生窗口标题）、最小图表示例、Go API 与迁移说明、CI 配置、`cmd/winbench` 端到端压测程序 | 本地测试与 Windows 11 150% DPI 三轮压测通过 |

**有意未移植**：上游 JavaScript/DOM API、未列出的指标和各种画线模板、四种已列形态以外的其他价格表现样式、自动行情网络请求、复权、交易日历、周期聚合、跨图表联动、布局导出、
移动端或 Web。可由纯 Go 宿主接入自定义市场数据；没有内置券商接口。
自定义窗格上限 8 个（不含价、量）、活动指标上限 16 个、单序列画线上限 512 条。

## 正式打标签前必须完成

- [x] 按原规范在 **Windows 11 x64 实机**补齐 **100% DPI** 缩放验证，并留存 100% 与 150% 两档截图：拖动、滚轮缩放、十字线列对齐、窗口最大化和还原、长标签不遮挡绘图区（150% DPI 自动化交互与性能已通过）。
- [x] 在同一 Windows 11 x64 条件实际测三次（Commit `1fb7056`、150% DPI / 144 DPI、10 万根历史、250 根可见、1280×720 逻辑点、60 Hz，显卡列表含 `GameViewer Virtual Display Adapter; AMD Radeon(TM) Graphics`）：首帧 **34.53–36.63 ms**（≤ 2 秒）、拖动+十字线 P95 **18.08–18.32 ms**（≤ 33.3 ms，匹配 252–254）、10 Hz 实时更新 P95 **19.19–19.37 ms**（≤ 33.3 ms，匹配 300/300）。详见[绘制性能复验](PERFORMANCE.md)；纯物理直连显示器如需额外复核，可重跑 `scripts/run_winbench.ps1`。
- [x] 触发并检查 GitHub CI（`linux` 与 `windows` 作业全绿），不以本地命令结果替代托管 CI 状态；锁定候选提交。
- [ ] 在独立维护的集成宿主记录生产历史/实时数据回归，再承诺稳定 v1 公共 API。

Linux GTK/X11 的原生处理和像素采样是实测证据，但不是 Windows 物理屏幕呈现、
60 Hz 显示器或外部集成的替代品。未跑通全部门禁前可交付实际构建和源码供评审，
不能打正式版本标签或宣称 v1 稳定。

## 本次桌面包的定位

以项目既定里程碑的原生功能为范围，交付源码、可运行中文工作台和可重复验收；不是上游所有 JavaScript API/内置模板的 1:1 复刻，也没有对未验证的平台作支持承诺。Linux GTK4 + X11 实测、Windows x64 构建、Windows 11 150% DPI 三轮压测与上面的正式打标门禁分别记录。最新 Windows 实测数据见[绘制性能复验](PERFORMANCE.md)。

```

## File: docs/EVOLUTION-PLAN.md
```md
# KLineChart-nsgo 演进规划（v0.2.0 → v1.0.0）

## 1. 背景与定位

`v0.1.0` 已完成纯 Go 行情内核、连续时间锚定、批量合批绘制、尾区热更新、保留式拖动条带、基础多窗格/指标/7 种画线，以及 Windows 11 x64（150% DPI、10 万根历史、250 根可见）三轮端到端压测与 GitHub CI 全绿验证。

但对照专业看盘终端与上游 `KLineChart v10.1.1` 的日常使用体验，`v0.1.0` 仅完成了**底层引擎封顶**。本规划面向“真正顺手的专业看盘工具”，按**看盘痛点频率**拆分为 5 个增量阶段，逐步补齐坐标轴体验、参数化指标、专业画线与多图联动，最终通过真实外部宿主集成冻结 `v1.0.0` 公共 API。

## 2. 架构与性能红线（所有阶段必须守住）

每个版本合入前，除通过 `gofmt -l .`、`go test ./...`、`go test -race ./...`、`go vet ./...` 外，均须在 Windows 11 实机复跑 `scripts/run_winbench.ps1`：

1. **端到端延迟不退化**：100,000 根历史、250 根可见、1280×720 逻辑点条件下，首帧 ≤ 2000 ms，30 秒拖动+十字线 P95 ≤ 33.3 ms，300 次 10 Hz 末根更新 P95 ≤ 33.3 ms。
2. **渲染分层不破坏**：移动十字光标不得触发底图蜡烛重绘；稳态末根更新保持尾区快路径，不退化为全图重绘。
3. **内存克制**：10 万根行情常驻 Go 堆保持在 25–35 MB 级，不引入无界缓存或帧内高频堆分配。
4. **向后兼容**：画线 JSON 保持 `v1` 结构向后兼容（新增样式字段均可选、缺省回落主题色）。

---

## 3. 阶段总览

| 阶段 | 核心定位 | 解决的最高频看盘痛点 | 预估周期 |
| --- | --- | --- | --- |
| **`v0.2.0`** | **看盘基础体验补齐** | 右侧留白、最新价虚线、双轴光标浮标、窗格动态数值图例、触边自动补历史 | 1–2 周 |
| **`v0.3.0`** | **坐标轴与多窗格深度交互** | 对数/百分比坐标、Y 轴手动拉伸与双击还原、窗格边界拖拽改高度、分时面积与均价线 | 1–2 周 |
| **`v0.4.0`** | **参数化指标、量价增强与 K 线标记层** | 自定义均线与指标参数、成交量均线与着色、K 线事件/信号标记（买卖点、九转、缺口） | 2 周 |
| **`v0.5.0`** | **专业画线与复盘工具** | OHLC 磁铁吸附、波段测距尺、平行通道/文字标注、区域填充、单线样式与撤销重做 | 2 周 |
| **`v0.6.0` → `v1.0.0`** | **多图联动与真实宿主实战冻结** | 多周期同屏联动、信息框模式切换与 PNG 导出、外部宿主实盘回归后冻结 v1 API | 2–3 周 |

---

## 4. 分阶段详细任务与验收标准

### 阶段一（`v0.2.0`）：看盘基础体验补齐

*目标：消除“演示原型感”，补齐日常盯盘与浏览历史时最直接的视觉与交互反馈。*

1. **右侧未来留白区（Right Offset）**

   * **涉及文件**：`internal/chartcore/viewport.go`、`chart.go`
   * **实现要点**：在 `Viewport` 增加可配置右侧留白柱数（如 `RightOffsetBars`，默认 8–10 根，支持设为 0 兼容旧行为）；`limits()` 与 `clamp()` 计入留白，`ScrollToLatest()` 回到“最新 K 线 + 留白”位置；拖动时允许在最新 K 线右侧保留趋势延展空间。
   * **验收**：补历史、缩放、窗口 resize 与 `FollowingLatest()` 语义均与留白兼容，不破坏既有视窗锚定测试。

2. **价格轴与时间轴光标联动浮标**

   * **涉及文件**：`crosshair.go`、`render.go`
   * **实现要点**：在现有光标分层画布中新增两个轻量保留标签——右侧价格轴实时高亮鼠标 Y 反算出的精确价位/指标值，底部时间轴高亮当前命中 K 线的日期/时间；通过 `Transform` 移动，不触发底图重绘。
   * **验收**：鼠标移动时 `klinechart-plot` 不重录；在主图、成交量、自定义附图间切换时右侧浮标数值与对应窗格比例尺一致。

3. **最新价水平虚线与实时价签**

   * **涉及文件**：`render.go`、`chart.go`
   * **实现要点**：在主图绘制最新一根 K 线收盘价的水平虚线，并在右侧价格轴绘制涨跌色实时价签；末根同量程更新时走局部刷新路径，不破坏 `TestStableLastBarRepaintsOnlyTailAndSelectedTooltip`。
   * **验收**：最新价位于可见区外时合理夹紧或隐藏虚线；10 Hz 压测 P95 保持 ≤ 33.3 ms。

4. **窗格左上角动态数值图例**

   * **涉及文件**：`render.go`、`render_indicators.go`、`crosshair.go`
   * **实现要点**：主图与各附图左上角由静态标签升级为动态数值读数（如 `MA5 158.42  MA10 155.10  MA20 151.88`、`MACD(12,26,9) DIF ... DEA ...`）；悬停时显示光标所在 K 线数值，离开图表后自动回落显示最新一根数值。
   * **验收**：跨窗格移动指针时仅刷新轻量读数层，不重绘蜡烛底图；窄窗口下不与右侧价格轴重叠。

5. **左滚触边自动请求历史回调（`OnNeedHistory`）**

   * **涉及文件**：`chart.go`、`examples/workstation/main.go`
   * **实现要点**：当可见左边界距离索引 `0` 小于阈值（如 30 根）且处于非加载状态时触发宿主回调，内核仅做去重节流、不发网络请求；宿主拉取完成后通过 `PrependSeries` 注入。
   * **验收**：在 `workstation` 中向左拖动触边可自动无缝前插历史且视窗不跳位；重复拖动不会风暴式触发回调。

---

### 阶段二（`v0.3.0`）：坐标轴与多窗格深度交互

*目标：支持长周期趋势复盘与多窗格自由排布。*

1. **对数坐标（Log）与百分比坐标（Percent）**

   * **涉及文件**：`internal/chartcore/geometry.go`、`internal/chartcore/ticks.go`、`panes.go`
   * **实现要点**：主图 Y 轴支持 `ScaleLinear`、`ScaleLog`、`ScalePercent` 三种模式。对数模式在全正价格区间使用 `math.Log10` 映射（存在 $\le 0$ 价格时安全回退线性）；百分比模式以当前可见首根收盘价为 `0%` 基准并格式化刻度为 `%`。
   * **验收**：三种模式下 `DataToScreen` / `ScreenToData` 互逆误差 $\le 10^{-9}$，画线与十字光标精准对齐。

2. **Y 轴手动拖拽缩放与双击还原**

   * **涉及文件**：`chart.go`、`panes.go`、`internal/chartcore/geometry.go`
   * **实现要点**：在右侧价格轴区域上下拖动时进入手动纵向缩放模式，按指针中心拉伸/压缩当前窗格 Y 轴量程；双击价格轴恢复自动缩放。
   * **验收**：手动缩放期间横向拖动保持用户设定的纵向跨度；双击后立即贴合当前可见极值。

3. **多窗格边界拖拽调整高度**

   * **涉及文件**：`internal/chartcore/geometry.go`、`panes.go`、`chart.go`
   * **实现要点**：命中两窗格分割线时允许上下拖动实时调整相邻窗格的 `Weight`（受最小窗格高度约束），并支持附图的折叠/展开或单窗格最大化。
   * **验收**：拖拽分割线不触发画布平移或画线选中；窗口缩放时保持用户调整后的窗格比例。

4. **分时面积图（含均价线）与框选放大**

   * **涉及文件**：`style.go`、`render.go`、`chart.go`
   * **实现要点**：在 `PriceStyle` 增加分时面积形态（收盘折线 + 半透明底部填充，可选叠加当日均价线）；支持 `Shift + 拖动` 框选时间区间局部放大。
   * **验收**：面积图同样支持尾区热更与保留式拖动；框选放大不与画线工具冲突。

---

### 阶段三（`v0.4.0`）：参数化指标、量价增强与 K 线标记层

*目标：摆脱写死参数，支撑实战量价分析与策略信号可视化。*

1. **参数化内置指标工厂**

   * **涉及文件**：`builtins.go`、`indicator.go`、`internal/chartcore/store.go`
   * **实现要点**：提供参数化构造函数，如 `NewMA(periods ...int)`、`NewEMA(...)`、`NewMACD(fast, slow, signal)`、`NewKDJ(n, m1, m2)`、`NewBOLL(n, k)`、`NewRSIWilder(...)`、`NewVOLMA(periods ...int)`；支持单条输出自定义颜色与线宽。
   * **验收**：保留现有无参内置 ID（`"MACD"`、`"BOLL"` 等）向后兼容；自定义参数指标满足全量/前插/末根更新逐点一致。

2. **成交量窗格增强**

   * **涉及文件**：`render.go`、`render_indicators.go`
   * **实现要点**：支持在成交量窗格叠加 `VOL-MA5 / MA10` 均量线，支持宿主按自定义规则（如倍量、缩量、空心阳量）覆盖单根量柱颜色。
   * **验收**：开启均量线后成交量轴自动包含均量极值，不引入额外全表扫描。

3. **K 线事件与信号标记层（Bar Markers）**

   * **涉及文件**：新增 `markers.go`、`render_markers.go`
   * **实现要点**：提供按 `Timestamp` 锚定在 K 线上方/下方/实体内的轻量标记 API（支持数字、短文本、上下箭头、圆点与颜色），用于承载买卖点（B/S）、序列数字（如九转 1–9）、缺口/财报/除权事件标注。
   * **验收**：标记随缩放、拖动、前插保持时间戳锚定，离屏自动裁剪，不污染价格轴量程。

4. **补充常用技术指标**

   * **涉及文件**：`builtins.go`
   * **实现要点**：按公开 `IndicatorDefinition` 机制补充 `SAR`、`OBV`、`CCI`、`WR`、`ATR`、`DMI`，附带数值基准测试与全平/预热边界测试。

---

### 阶段四（`v0.5.0`）：专业画线与复盘工具

*目标：让画线从“能画”升级为“精准、高效、可回退”。*

1. **OHLC 磁铁吸附（弱磁铁 / 强磁铁）**

   * **涉及文件**：`overlays.go`
   * **实现要点**：支持开启磁铁吸附模式（及按住 `Ctrl` 临时切换）：落点与拖动端点时自动吸附到命中 K 线的最近 `Open / High / Low / Close` 价格。
   * **验收**：吸附结果直接写入 `DataPoint.Value`，缩放与前插后仍精确贴合目标 K 线高低点。

2. **波段测距尺（Price & Date Range Ruler）**

   * **涉及文件**：`overlays.go`、`render_overlays.go`
   * **实现要点**：新增测距工具（支持工具栏激活或 `Shift + 拖动` 临时测量），在两锚点之间绘制半透明选区并即时标注：**涨跌幅（%）、涨跌额、振幅、K 线根数、自然天数、区间累计成交量**。
   * **验收**：正向与反向拖选均正确计算涨跌幅与区间统计，缩放拖动时选区与文字标注不越界。

3. **画线视觉增强与新工具**

   * **涉及文件**：`overlays.go`、`render_overlays.go`
   * **实现要点**：
     * 矩形与斐波那契回撤增加淡色半透明区域填充及右侧价位标注；
     * 新增 **平行通道（3 点）**、**水平射线**、**价格/文字标注**；
     * `Drawing` 扩展可选 `Style`（颜色、线宽、虚线、锁定、隐藏），保持 JSON `v1` 兼容。
   * **验收**：锁定后的画线不可误拖或删除；旧版 `v1` JSON 文件可无损恢复。

4. **画线撤销 / 重做（Undo / Redo）**

   * **涉及文件**：`overlays.go`、`chart.go`
   * **实现要点**：维护有界操作历史栈（如 100 步），覆盖新增、移动、编辑端点、样式修改与删除，绑定 `Ctrl+Z` / `Ctrl+Y`。
   * **验收**：连续撤销/重做后 `SnapshotDrawings()` 与渲染结果完全一致；切换 `Series` 时自动清空历史栈。

---

### 阶段五（`v0.6.0` → `v1.0.0`）：多图联动与实战定型

1. **多图表联动控制器（`SyncGroup`）**
   * **实现要点**：支持 2–4 个独立 `Chart` 实例组成联动组（如日线 / 60 分 / 15 分同屏），移动任一图表的十字光标时，其余图表按时间戳自动同步竖线与读数；可选开启时间范围联动。
2. **信息框模式切换与快照导出**
   * **实现要点**：Tooltip 支持「随光标悬浮」与「固定顶部信息条」切换；提供 `ExportPNG` 导出当前视图用于复盘归档。
3. **独立宿主实战与 `v1.0.0` 冻结**
   * **验收**：在独立维护的外部 Go 桌面宿主中接入真实历史分页与实盘行情推送（含 `Asia/Shanghai` 时区与品种/周期切换），完成完整回归与文档整理后冻结公共 Go API，正式发布 `v1.0.0`。

---

## 5. 防膨胀边界（明确不纳入图表内核）

为守住组件轻量化、低内存与单帧渲染优势，以下能力**长期由宿主负责，不塞进图表内核**：

* 不内置网络请求、券商接口、行情协议、复权计算或 K 线周期合成（由宿主整理为标准 `[]Bar` 传入）；
* 不复制 Web 端上百项嵌套 JSON 样式配置树，保持强类型 Go 结构体与少量高价值配置项；
* 不在图表组件内嵌复杂参数设置弹窗 UI（组件只暴露清晰 Go API 与回调，配置面板由宿主按自身风格绘制）。
```

## File: docs/INTEGRATION.md
```md
# 原生 Go 宿主接入

图表是原生 NSGo `core.Node`，不依赖浏览器、WebView 或 JavaScript。尽量保留
原来宿主的 `New`、`View`、`SetData`、`UpdateBar`、`PrependHistory`、
`PanBars` 和 `ZoomAt` 调用。这些仍可用。

## 独立宿主

`examples/workstation` 仅使用公开接口。作为另一个模块接入时，从该应用
的 `go.mod` 依赖 Git 提交或受审发布；在本地审阅时可用
`go mod edit -replace github.com/shenjing023/KLineChart-nsgo=../source`。
依赖路径区分大小写。示意：

```go
chart := klinechart.New(cx, klinechart.Options{Height: 570})
epoch, err := chart.SetSeries(klinechart.Series{
    Symbol: "SAMPLE", Interval: "1d",
}, initial)
if err != nil {
    return core.Text{Content: err.Error()}
}
// 此处返回 chart.View() 或将它放进宿主树。
// 订阅回调可以在其他 goroutine，但须提交到 NSGo：
onTick := func(bar klinechart.Bar) {
    cx.Post(func() {
        if err := chart.UpdateSeries(epoch, bar); err != nil {
            // ErrSeries 表示旧订阅；其他错误交给宿主处理。
        }
    })
}
_ = onTick
return chart.View()
```

- 每个挂载实例创建一个 Chart 和一个 Scope，不把同一个组件挂载两次。
  `Scope.Post` 在释放后丢弃排队回调，宿主仍负责终止网络订阅和其他资源。
- `SetSeries` 在通过批次校验后才推进版本并发布；`UpdateSeries` /
  `PrependSeries` 比较提交时带的版本。品种或周期改变清空绘图，不会
  把上一个品种的画线带进下一个品种。刷新同一个 Series 不清空画线。
  `SetData` 总是替换数据、清空光标并重置视窗。
- 时间戳为 Unix 毫秒，且严格升序。周期字符串只作元数据。可用
  `ValidateData` 提前检查批次。图表复制输入；宿主不能修改内部数组。
- `VisibleRange` 是半开索引范围，历史前插后索引会变化；应以时间戳作为
  业务标识。只关心可读快照时，可以在 NSGo `ContentFunc` 里读取
  `VisibleRange`、`FollowingLatest`、`Crosshair`、`IndicatorValue` 或
  `SelectedDrawing`。坐标方法采用图表局部逻辑点；`DataToScreen` 可能
  返回屏外位置，`ScreenToData` 不会吸附到虚构时间。

## 窗格和指标

内置 `price`、`volume` 窗格不可删除。自定义窗格有稳定 ID，独立比例尺、
按添加顺序摆放，共享同一个 X 和十字线；不可删除仍含指标或画线的窗格。
高度不足时隐藏最末尾的额外窗格，数据与 ID 不变，扩大高度后复现；
`SetHeight` 能从宿主调整绘图高度。

`RegisterIndicator` 注册当前 chart 实例内的定义，`AddIndicator` 将定义
装入指定窗格；两者 ID 独立。默认 MA5/10/20 与成交量层不属于注册实例。
`SetDefaultAveragesVisible(false)` 可隐藏默认均线和图例，并排除其自动轴范围，
不会影响宿主独立注册的指标。
`RegisteredIndicators` 列出可安装的内置或自定义定义：

| 定义 | 参数与初始化 |
| --- | --- |
| EMA | 6/12/20；首根收盘价为递推种子，对应期数之前不显示 |
| MACD | 12/26/9；首根收盘价初始化快慢 EMA，信号初始 0；第 26 根起 DIF，第 34 根起 DEA 和两倍差值柱 |
| BOLL | 20 根收盘价、两倍总体标准差 |
| RSI | 6/12/24 个变化的涨量占绝对变化比例；全平时 50（旧口径不变） |
| RSI-WILDER | 6/12/24 个变化用简单平均初始化，再用 Wilder 平滑；与上游一样无跌量（含全平）返回 100 |
| KDJ | 9 根高低价窗口，K/D 从 50 起做 1/3 平滑，J=3K−2D；全平窗口 RSV 为 50 |

自定义 `Calculate` 只读取当前及有限历史。未就绪输出保留 NaN，画线不跨空值，
柱的基线是零。无状态指标在前插后仅刷新受影响的缓存前缀；使用
`StateSize` 的递推指标重新计算，因为输入序列起点变了。两者处理末根
替换或新增时都只算一行。不要在回调中做 I/O、改图表、保存临时视图，
或从其他 goroutine 动态修改闭包状态。若更换计算参数，用新定义；不要
在后台突变回调的依赖。

## 绘图持久化

图形通过 `SnapshotDrawings` 得到版本化结构，由宿主选择保存位置。包括
Series、绘图 ID、形状和时间戳/值/窗格 ID。不持久化像素、数组索引和视窗。
时间型绘图的锚点须已加载（可离屏）；多点图形须加载全部时间戳。水平线只
依赖窗格和值，仍保存旧版时间戳，不会在空图绘制。绘图工具启用时可拖动
平移，未完成的第一锚点不变；拖动松开不会落点。跨品种恢复、未知版本、缺失窗格、重复 ID 或无效锚点整批拒绝。
先设置 Series，再创建自定义窗格，最后还原文档。缩放、窗口变化和补历史
不修改锚点；显式拖动才会改。默认主题上涨红、下跌绿；`LightTheme`、
`DarkTheme`、`SetTheme` 只改变外观。


## 原生价格样式和扩展画线

`SetPriceStyle` 接受 `PriceCandles`、`PriceHollow`、`PriceOHLC` 或 `PriceLine`。只切换价格绘制方式；不改变数据、均线、指针读到的 OHLCV、跟随状态或时间/价格锚点。末根图块与底图采用同一形态，收盘折线跨图块保持连续。

`BeginDrawing(VerticalLine)` 与 `HorizontalLine` 只需一个数据锚点。两点工具为 `TrendLine`、`Rectangle`、`FibonacciRetracement`、`RayLine`、`StraightLine`。斐波那契线显示从第一个锚点价格到第二个价格的 0/23.6/38.2/50/61.8/78.6/100%，方向可反转。所有图形共用呈现和命中的裁剪几何，离屏数据不会污染轴范围。两点工具可编辑任一端点或平移整体。水平线只改变值，垂直线只改变时间戳。JSON 仍为 v1 结构；旧应用只识别旧的 kind，遇到未知 kind 会拒绝恢复而不改变已有图形。

工作台的 `-live-stdin` 展示如何将阻塞输入的读取工作放到后台，再通过 `Scope.Post` 逐条提交。只允许一个等待处理的更新，避免生产者快于 UI 时无限挤压内存。截断/错误行直接报错，不静默排序或生成行情。一根只改末尾或追加，历史批次仍通过 `PrependSeries` 提交。


原生拖动画布可复用，以避免鼠标事件滞后。保留条带使用和图上成交量/指标/画线一致的 Y 轴；在一次拖动的小范围内，轴范围不会因暂时离开图边的极值缩小。拖出条带或松手后恢复按当前可见窗口计算。程序化调用 `PanBars` 的行为不变。

十字光标的 OHLCV 框显示上一根**已加载** K 线的收盘涨跌幅；
没有前一根或前收不为正时显示 `—`，不以开盘价替代。指标值单独显示
在当前悬停窗格的读数框内，逐行排列，空间不足时标记省略项；
这些读数不会使蜡烛层重绘。

## v0.2 看盘显示与历史分页

- `SetRightOffsetBars(8)` 预留 8 根柱的 X 空间，默认 0；未来空白不是数据。
  `ZoomAt` 的跨度始终按槽位计算，若需要 250 根真实 K 线且跟随/留白 8，通常使用 `ZoomAt(258, 1)`，
  随后确认 `VisibleRange`。历史区没有留白时仍使用 250。
- `SetCursorAxisBadgesVisible(true)`、`SetLastPriceLineVisible(true)`、`SetPaneLegendsVisible(true)`
  可独立开启。图例开启才会替换旧浮动指标框，OHLCV 提示始终保留。最新价签超出量程或与光标价签
  冲突时隐藏，不改变历史视窗。默认嵌入样式不变，工作台开启这些选项。
- `SetHistoryHandler(30, provider)` 配置触边回调；阈值 0 时仅 `RequestHistory()` 主动发起。
  短促反复拖动不会堆叠请求，布局/缩放本身不会请求。宿主回调在 NSGo 线程排队派发，请立即返回，
  使用宿主自己的 goroutine 及上下文做 I/O，再用 `Scope.Post` 交回结果。
  成功在 NSGo 线程调用 `ApplyHistoryPage(req.RequestID, page, hasMore)`，不要先调用
  `PrependSeries` 再检查令牌。请求只接受严格早于 `EarliestTime` 的升序数据。
  可以提交最后一页数据并置 `hasMore=false`，或提交空终页。失败调用
  `FailHistory(req.RequestID)`，直到下一次用户操作或显式请求才重试。
  过期的令牌返回 `ErrHistoryRequest`，不会写数据。更换序列、设置新处理器或独立
  `PrependSeries` 成功都会使旧令牌失效，宿主可同时取消自己的后台取数。

## v0.3 坐标轴、多窗格与分时框选交互

- **价格坐标模式**：`SetPriceScaleMode(ScaleLinear | ScaleLog | ScalePercent)` / `PriceScaleMode()` 切换主图纵轴映射，不修改已存储的 OHLCV 或画线 JSON 原始价格。可见区含 `<= 0` 价格时对数模式自动安全回退线性；百分比模式以可见区首根收盘价为 `0%` 基准（拖动条带期间锁定基准防重建，松手刷新）。
- **右侧 Y 轴手势缩放与复位**：拖拽任意窗格右轴区域可独立拉伸/压缩该窗格纵轴（成交量固定底边 `0`）；双击右轴（`<= 350 ms`、`<= 6 pt`）或调用 `ResetPaneScale(pane)` / `ResetAllPaneScales()` 恢复自动贴合，`PaneAutoScale(pane)` 查询状态。
- **多窗格拖拽调高、折叠与最大化**：拖拽相邻窗格间隙可等和调整两者权重并受最小高度保护；提供 `PaneWeight` / `SetPaneWeight`、`PaneCollapsed` / `SetPaneCollapsed`（主图不可折叠）及 `MaximizedPane` / `SetMaximizedPane`（传 `""` 恢复），折叠或最大化期间保留全部指标缓存与画线。
- **分时面积图、惰性均价线与框选放大**：`SetPriceStyle(PriceArea)` 启用分时面积图；`SetAveragePriceLineVisible(true)` 按当前时区自然日惰性计算分时 VWAP（关闭时释放缓冲、零分配）；`BeginBoxZoom()` / `CancelBoxZoom()` / `BoxZoomActive()` 或 `Shift + 拖动` 支持框选区间放大；`SetWheelZoomSensitivity(factor)` 调整滚轮灵敏度（默认 `1.0`，范围 `[0.25, 4.0]`）。

```

## File: docs/klinechart-nsgo-v0-3-0-实施方案.md
```md
# KLineChart-nsgo v0.3.0 实施方案

* **版本目标**：补齐《演进规划》阶段二的坐标轴与多窗格深度交互能力（对数/百分比坐标轴、Y 轴手动拖拽缩放与双击还原、多窗格边界拖拽改高度与折叠/最大化、分时面积图与可选均价线、框选放大与滚轮灵敏度）。
* **基线提交**：`main` 分支 `fae32a3`（`v0.2.0` 已通过 Windows 11 150% DPI 双场景 6/6 压测与 GitHub CI 全绿，拖动+十字线 P95 `18.72–19.15 ms`，10 Hz P95 `19.03–19.88 ms`，回收后 Go 堆 `15.56–21.83 MB`）。
* **实施原则**：按「坐标轴数学模型 → 纵向交互 → 多窗格布局交互 → 形态与框选 → 工作台与验收」拆分为 **5 个独立提交**，每批单独通过测试并可独立回退。

---

## 一、架构红线与前置避坑

1. **零破坏 API 与配置收敛**：继续不扩展 `Options` 与 `Theme` 结构体字段，所有 `v0.3.0` 能力均通过 `*Chart` 方法控制；默认保持线性自动缩放、关闭均价线，确保既有 `v0.1` / `v0.2` 测试与 `baseline` 压测零变动。
2. **手势命中优先级明确分层**：在 `chart.go` 建立单一互斥指针调度顺序，杜绝事件互抢：
   1. 右轴 Y 缩放（`axisDrag`）
   2. 窗格分割线拖拽（`dividerDrag`）
   3. 框选区间放大（`boxZoom`）
   4. 画线拖拽与落点（`drawing`）
   5. 常规横向平移（`pan`）
3. **守住渲染快路径与节点克制**：
   * 框选遮罩与分割线拖拽参考线均使用 `core.Dynamic` 按需挂载，闲置时零常驻 `Canvas` 节点；
   * 分时面积图（`PriceArea`）使用 NSGo 已验证的 `BeginPath / MoveTo / LineTo / Fill` 搭配 `SetAlpha` 实现半透明填充，并完整接入 `drawTail` 与 `panSlab`；
   * 分时均价线采用惰性计算，未开启时零内存增量。
4. **数学一致性与画线兼容**：`Linear / Log / Percent` 三种模式下 `DataToScreen` 与 `ScreenToData` 互逆误差均须 $\le 10^{-9}$；画线持久化 JSON `v1` 始终存储原始真实价格，不因切换坐标轴模式而污染锚点数据。

---

## 二、公开 Go API 增量设计

```go
// 1. 坐标轴模式（panes.go / scale.go）
type PriceScaleMode string

const (
	ScaleLinear  PriceScaleMode = "linear"
	ScaleLog     PriceScaleMode = "log"
	ScalePercent PriceScaleMode = "percent"
)

func (m PriceScaleMode) Valid() bool
func (c *Chart) PriceScaleMode() PriceScaleMode
func (c *Chart) SetPriceScaleMode(mode PriceScaleMode) error

// 2. Y 轴手动缩放控制（panes.go）
func (c *Chart) PaneAutoScale(pane PaneID) bool
func (c *Chart) ResetPaneScale(pane PaneID) bool
func (c *Chart) ResetAllPaneScales() bool

// 3. 多窗格权重、折叠与最大化（panes.go）
func (c *Chart) PaneWeight(pane PaneID) (float64, bool)
func (c *Chart) SetPaneWeight(pane PaneID, weight float64) error
func (c *Chart) PaneCollapsed(pane PaneID) bool
func (c *Chart) SetPaneCollapsed(pane PaneID, collapsed bool) error
func (c *Chart) MaximizedPane() PaneID
func (c *Chart) SetMaximizedPane(pane PaneID) error // 传 "" 恢复多窗格

// 4. 分时面积图、均价线、框选放大与滚轮灵敏度（style.go / chart.go）
const PriceArea PriceStyle = "area"

func (c *Chart) AveragePriceLineVisible() bool
func (c *Chart) SetAveragePriceLineVisible(visible bool)

func (c *Chart) BeginBoxZoom()
func (c *Chart) CancelBoxZoom() bool
func (c *Chart) BoxZoomActive() bool

func (c *Chart) WheelZoomSensitivity() float64
func (c *Chart) SetWheelZoomSensitivity(factor float64) // 默认 1.0，范围 [0.25, 4.0]
```

---

## 三、分批实施方案（5 个独立提交）

### 第 1 批：对数坐标（Log）与百分比坐标（Percent）

* **涉及文件**：`internal/chartcore/geometry.go`、`internal/chartcore/ticks.go`、`panes.go`、`render.go`、`display_badges.go`、`last_price.go`、`overlays.go`、`pan.go`、`v03_scale_test.go`（新增）
* **实现要点**：
  * **扩展 `chartcore.PriceScale`（保持可比较值类型）**：新增 `Mode uint8` 与 `Base float64`（百分比基准价），保持 `==` 可直接用于 `UpdateBar` 尾区同量程判断。
  * **对数模式防误回退与安全夹紧**：在 `paddedRange` 中先判断原始数据 `low > 0`；若全正，先转 $\log_{10}$ 后在对数空间加减 $8\%$ 边距再还原为 $10^x$（避免线性减 $8\%$ 导致低价股出现 `Low <= 0` 误触发回退）；若原始可见数据含 $\le 0$ 价格，则该帧自动降级为 `ScaleLinear`。对数模式下 `PriceScale.Y(v, ...)` 对传入的 $v \le 0$（如旧画线锚点或主图自定义指标）做安全夹紧，避免 `math.Log10` 产生 `-Inf/NaN`。
  * **百分比模式与 `panSlab` 协同**：基准 `Base` 取当前可见首根收盘价 `c.data.Bar(r.From).Close`（须 $> 0$，否则退回线性）。为避免拖动时每帧 `r.From` 变动击穿 `panSlab` 缓存，在 `pointerPan` 期间沿用条带建立时的 `Base`，松手 `finishPan()` 后再以新可见首根重算 `0%` 基准；同时 `pan.go` 的 `union` 须显式保留 `Mode` 与 `Base`、`reusable` 校验 `old.Mode == current.Mode`，防止拖动时退回线性坐标。
  * **刻度与格式化**：`ticks.go` 增加对数刻度（优美数 $1/2/5 \times 10^k$ 或对数均分）和百分比刻度（在 $[(Low/Base-1)\times 100,\ (High/Base-1)\times 100]$ 跑 `PriceTicks` 再反算回原价）。百分比模式下右轴刻度、光标价格浮标与最新价签格式化为 `%`（如 `+12.50%`），OHLCV 提示框、动态图例与画线仍使用原始价格。
  * **修复画线整线拖动假设**：`overlays.go` 的 `dragDrawing` 改为先将起点/终点投影为 `origY`，加上像素位移 `p.Y - d.start.Y` 后通过 `scale.ValueAt(...)` 反算新价格，确保对数轴下趋势线平移不畸变。
* **验收**：三种模式下随机有效视窗的 `DataToScreen` / `ScreenToData` 互逆误差 $\le 10^{-9}$；含 $0$ 或负价数据时对数轴安全回退无 `NaN/Inf`；百分比轴拖动期间不每帧重建 `panSlab`；三种模式下画线命中、拖拽与十字光标完全对齐。

### 第 2 批：Y 轴手动拖拽缩放与双击还原

* **涉及文件**：`chart.go`、`panes.go`、`pan.go`、`v03_axis_interaction_test.go`（新增）
* **实现要点**：
  * **状态模型**：`Chart` 增加 `manualScales map[PaneID]chartcore.PriceScale`（按窗格独立管理）。存在手动条目时，`paneScales` 直接返回锁定范围，不再随横向拖动自动贴合可见极值。
  * **右轴拖拽手势**：起点位于右轴区域（`startX >= g.Width && startX < bounds.Width` 且命中有效 `pane`）时进入 `axisDrag`。垂直位移 `dy = p.Y - startY` 映射为缩放倍数 $\text{factor} = \exp(\text{clamp}(dy/140,\ -3,\ 3))$：
    * 线性/百分比模式：围绕 `(orig.Low + orig.High) / 2` 缩放跨度（设最小/最大跨度护栏防止退化）；
    * 对数模式：围绕 $(\log_{10}(\text{orig.Low}) + \log_{10}(\text{orig.High})) / 2$ 在对数域缩放；
    * 成交量窗格（`orig.Low == 0` 时）：固定底边为 $0$，仅缩放 `High`。
  * **超界裁剪护栏**：手动压缩 Y 轴后，K 线、影线或 10 Hz 实时末根可能超出锁定量程，`drawPlot`、`drawTail` 与 `panSlab` 绘制各窗格内容时须严格 `clip` 在对应窗格 `[Top, Bottom]` 内，禁止画穿相邻窗格。
  * **双击还原与生命周期**：`OnPress` 记录右轴点击时间戳、位置与窗格 ID；两次点击间隔 $\le 350\text{ ms}$ 且距离 $\le 6\text{ pt}$ 时调用 `ResetPaneScale(pane)` 恢复自动缩放。`SetSeries`、`SetData`、`SetPriceScaleMode` 或移除窗格时自动清理对应手动缩放态。
* **验收**：主图、成交量、MACD 附图右轴均可独立拉伸/压缩；手动缩放期间横向拖动保持纵轴跨度不变；双击右轴或调用 `ResetPaneScale` 立即恢复自动贴合；右轴操作不触发横向平移或画线选中。

### 第 3 批：多窗格边界拖拽改高度 + 折叠 / 单窗格最大化

* **涉及文件**：`internal/chartcore/geometry.go`、`panes.go`、`chart.go`、`render.go`、`v03_panes_test.go`（新增）
* **实现要点**：
  * **可变权重布局模型**：`Chart` 维护 `priceWeight`（默认 `3.6`）、`volumeWeight`（默认 `1.1`）、`collapsed map[PaneID]bool` 与 `maximized PaneID`。
  * **扩展 `LayoutPanes`**：保留原签名兼容旧测试，内部调用支持主/量权重与折叠/最大化过滤的新布局函数：
    * 无额外附图（`len(extra) == 0`）分支同样接入 `priceWeight / volumeWeight`（默认权重保持与原 20% 量图比例兼容并核验既有几何单测），确保仅主图+成交量时也能拖拽分割线调整高度；
    * `Geometry.Bounds(PricePane/VolumePane)` 改为校验 `Bottom > Top`（不再仅判 `g.Width > 0`），并同步排查直接读取 `g.PriceTop / g.VolumeTop` 的渲染与交互点（`render.go`、`drawTail`、`crosshair.go` 的 `tipY`、`last_price.go`）；
    * `maximized != ""` 且目标窗格存在时，仅该窗格占据 `[PriceTop, VolumeBottom]` 全部高度，其余窗格 `Bounds` 返回 `false`；
    * 被折叠窗格（主图不可单独折叠，且至少保留一个可见窗格）退出高度分配，其指标缓存、数据与画线全部原样保留，展开后立即复原。
  * **分割线命中与拖拽**：遍历当前可见窗格序列 $[P_0, P_1, \dots, P_k]$，相邻窗格间 `10 pt` 间隙对应的命中带为 `x >= 0 && x < g.Width` 且 $y \in [P_i.\text{Bottom} - 2,\ P_{i+1}.\text{Top} + 2]$（`14 pt` 抓取区）。拖拽时按 `dy` 调整相邻两窗格净可用高度（扣除各自最小高度：主图 `40 pt`、量图 `24 pt`、附图 `33 pt`），再按新高度比例回写两者 `Weight`，保证其余窗格位置不动。拖拽期间通过 `core.Dynamic` 渲染 `2 pt` 高亮参考线，松手即卸载。
* **验收**：拖拽分割线不触发平移、画线选中或十字线残留；极值拖拽严格受最小高度约束不重叠；窗口 resize 后按新权重比例等比缩放；折叠/展开及单窗格最大化后画线与指标读数完好无损。

### 第 4 批：分时面积图（含可选均价线）与框选放大

* **涉及文件**：`style.go`、`render.go`、`chart.go`、`vwap.go`（新增）、`box_zoom.go`（新增）、`v03_area_zoom_test.go`（新增）
* **实现要点**：
  * **分时面积图（`PriceArea`）**：`PriceStyle` 新增 `PriceArea`（`"area"`）。沿可见区闭合收盘折线至 `g.PriceBottom`，以 `c.theme.Average[1]` + `SetAlpha(0.16)` 填充底色，再以 `1.5 pt` 实线描边顶缘；同步接入 `drawTail` 与 `panSlab`。分离尾区绘制时，底图与尾区须按 `tail.left` 严格互斥裁剪，避免 `SetAlpha(0.16)` 半透明填充在 `last-1` 处二次叠乘产生竖向深色接缝。
  * **可选分时均价线（`vwap.go`）**：按当前 `c.options.Timezone` 的自然日分段累计典型价成交额：

    $$
    \text{VWAP}_i = \frac{\sum_{k=d}^{i} \frac{H_k + L_k + C_k}{3} \cdot V_k}{\sum_{k=d}^{i} V_k}
    $$

    当某日累计成交量为 $0$ 时回退至当日累计收盘均值。采用惰性缓存：仅在 `averagePriceLineVisible == true` 时按需计算并随 `SetData / PrependHistory / UpdateBar / SetTimezone` 增量维护，默认关闭时零分配。
  * **框选区间放大（`box_zoom.go`）**：支持 `BeginBoxZoom()` 与 `Shift + 拖动`（实施前核验 NSGo `v0.7.0` `PanEvent` 是否带 `Modifiers`，若无则通过 `OnKeyDown/OnKeyUp` 维护 Shift 状态并在 `OnMouseLeave` 清零；明确将 `Shift + 拖动` 固定分配给框选放大，后续 `v0.5.0` 波段测距尺使用独立工具/快捷键 `M`，避免键位冲突）。框选时通过 `core.Dynamic` 渲染半透明选区遮罩；松手若横向跨度 $\ge 12\text{ pt}$ 且覆盖至少 $2$ 根真实 K 线 `[from, to]`，计算 `targetSpace = g.Width / float64(to - from + 1)` 锚定放大并退出跟随；按 `Esc` 取消，不与画线工具冲突。
* **验收**：`PriceArea` 在全量、尾区热更、保留拖动及三种坐标轴下均视觉连续；均价线关闭时堆内存零增加、切换时区后按新自然日重置；框选放大不与画线/分割线/右轴拖拽冲突，放大后可见区间与选区误差 $\le 1$ 根 K 线。

### 第 5 批：工作台接入、文档同步与双场景实机验收

* **涉及文件**：`examples/workstation/main.go`、`examples/workstation/chrome.go`、`examples/workstation/skins_test.go`、`docs/INTEGRATION.md`、`docs/PERFORMANCE.md`、`docs/COMPATIBILITY.md`、`README.md`
* **实现要点**：
  * 四套中文皮肤工作台接入：主图形态扩充为 `实体 / 空心 / OHLC / 折线 / 分时`；新增坐标轴切换（`线性 / 对数 / 百分`）、`均价` 开关、`框选` 放大按钮、以及单窗格最大化/还原与 `重置Y轴` 入口。
  * 同步更新 `docs/INTEGRATION.md`、`README.md`，并将 `v0.3.0` Windows 11 实机 3+3 轮成绩追加写入 `docs/PERFORMANCE.md`。

---

## 四、验收标准与边界

1. **自动化与 CI**：`gofmt -l .`、`go test ./...`、`go test -race ./...`、`go vet ./...` 及 GitHub Actions（`linux` + `windows`）全绿，新增 `v03_*_test.go` 覆盖互逆精度、手势互斥、折叠/最大化、面积图尾区热更与惰性内存。
2. **Windows 11 实机压测门禁**：同机器 150% DPI / 60 Hz、1280×720 逻辑点、10 万根历史、250 根真实可见，复跑 `scripts/run_winbench.ps1`（`baseline` + `features` 各 3 轮）全项 `PASS`：首帧 $\le 2000\text{ ms}$，拖动/悬停/10 Hz P95 $\le 33.3\text{ ms}$，回收后 Go 堆 $\le 35\text{ MB}$。另在实机工作台核验四套皮肤下的对数/百分比轴、右轴拖拽与双击还原、分割线拖拽、分时面积与框选放大。
3. **本轮明确不做**：参数化指标工厂、成交量均量线与 K 线信号标记层（`v0.4.0`）；OHLC 磁铁吸附、波段测距尺与画线撤销重做（`v0.5.0`）；多图联动与 PNG 导出（`v0.6.0`）。
```

## File: docs/PERFORMANCE.md
```md
# KLineChart-nsgo 绘制性能复验

**范围**：针对前一批验收过的历史前插/视窗实现，以及后续合入的保留式拖动、分层十字光标与 Windows 11 实机端到端验收。本轮不改项目规范、路线图或 Go 公共接口。

## 改动与证据（Linux GTK/Xvfb 历史基线）

- 在 Linux GTK/Xvfb 窗口采集基线 CPU profile。原生 Canvas 命令回放占应用 CPU 累计采样约 39%，因此优先减少逐根绘制产生的命令，而不是先改行情算法或降低分辨率。
- 蜡烛、影线、成交量按颜色批量记录，再交给原生 Canvas。固定 100,000 根数据、250 根可见的整图绘制记录微基准从 **4,872 条降至 1,646 条**，减少 **66%**。这不是屏幕延迟。
- 同一末根更新、价轴与量轴未变时，保留旧底图，只重绘窄尾部画布和选中的光标提示；历史中看不见的实时数据不重绘底图。可见范围、蜡烛位置或量程变化时，按完整视图重新绘制。
- 新旧 Linux 原生程序在同一虚拟 X11 环境串行复验，GTK 使用 Cairo 软件绘制。下面是 100,000 根/250 根可见、1,280 × 720 逻辑点、XTEST 真实输入到 X11 像素出现变化的观测，不含编译，不是物理屏幕或 Windows GPU 结果。

| 场景 | P50 前 → 后（ms） | P95 前 → 后（ms） | 匹配样本 前 → 后 |
| --- | ---: | ---: | ---: |
| 悬停 | 16.39 → 13.88 | 45.36 → 27.52 | 48/48 → 48/48 |
| 拖动 | 45.26 → 26.79 | 117.85 → 49.63 | 48/48 → 48/48 |
| 同一末根更新 | 38.03 → 3.31 | 69.48 → 8.57 | 112/120 → 120/120 |

另以 8 档成交量柱高度为帧标记，前后各发送 **300 条 10 Hz 末根更新**，只统计 90 ms 内配对的样本。P95 **43.83 → 6.50 ms**，匹配 **264/300 → 300/300**。这组实时数据的价轴、量轴范围稳定，不能代表每根新 bar 追加或轴范围持续变化的成本。

拖动结果随云端负载波动：上一轮旧版曾为 36–51 ms；本次同机配对的旧版更慢。不要把单次百分比当作跨机器保证，拖动仍须在发布目标设备上复验。

- Linux GTK 100% 与 200% 两档原生窗口：鼠标拖入历史、反拖回最新、滚轮缩放、窗口调整、两页前插及实时追加均完成；固定光标的提示框在前插和离屏实时更新前后逐像素一致。
- 新增 NSGo 测试覆盖时区显示、旧序列回调隔离、挂载清理、尾层与底层失效边界。

## 保留式拖动与十字线

原有的批量绘制与末根快路径均保留；新的拖动快路径只在原生指针手势期间启用。在当前窗格使用的缩放与轴范围可容纳进入视图的数据时，NSGo 只平移已栅格化的图层；日期刻度和画线随同一条带平移，保持与对应数据列对齐。条带在两边各留 256 点，必须满足逻辑尺寸和 8,000,000 像素软预算，过大的画布保留原生矢量路径。新增极值扩大当前条带范围；长距离拖出条带时按当前内容重建。松手、取消、缩放、布局或样式调整、命中条带的实时行情等会清除条带，精确恢复常态轴范围。数据锚点始终走同一个横向视窗。

十字光标拆成两个细条带和一个工具提示，鼠标在同一根 K 线内移动不会重录提示与绘图区。

## Windows 11 x64 实机端到端验收（150% DPI）

使用独立的 `cmd/winbench`（Win32 `SendInput` 真实鼠标输入 + `BitBlt` / DIBSection 客户区像素变化探针，`timeBeginPeriod(1)`，发行参数 `-trimpath -ldflags="-s -w"`、`CGO_ENABLED=0`）连续执行三轮实测。数据在窗口启动前于内存中生成，首帧耗时自 `SetData(100k)` 起算至 K 线实际呈现上屏。

- **测试结论**：三轮全部通过（**PASS**）
- **测试时间**：2026-12-21 23:57:30
- **操作系统**：Microsoft Windows 11 专业版 (Build 26300)
- **处理器 / 内存**：AMD Ryzen 7 7735H with Radeon Graphics / 27.7 GB
- **显卡 / 刷新率**：GameViewer Virtual Display Adapter; AMD Radeon(TM) Graphics / 60 Hz
- **代码版本**：Commit `1fb7056` · `go version go1.27.5 windows/amd64` · NSGo `v0.7.0`
- **压测条件**：100,000 根内存历史 · 250 根可见 · 1,280 × 720 逻辑点 · 150% 缩放（144 DPI）

### 三轮实测明细

| 轮次 | DPI 缩放 | 实测可见根数 | 探针开销 (ms) | 首帧 (ms, ≤2000) | 拖动+十字线 P50 / P95 (ms, ≤33.3) | 拖动+十字线匹配 | 10 Hz P50 / P95 (ms, ≤33.3) | 10 Hz 匹配 | 工作集 / 峰值 (MB) | 结论 |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| Run #1 | 150% (144 DPI) | 250 | 17.03 | 34.53 | 17.23 / 18.08 | 254/254 | 18.24 / 19.37 | 300/300 | 102.89 / 107.82 | **PASS** |
| Run #2 | 150% (144 DPI) | 250 | 16.49 | 34.88 | 17.19 / 18.32 | 252/252 | 18.16 / 19.19 | 300/300 | 107.82 / 108.97 | **PASS** |
| Run #3 | 150% (144 DPI) | 250 | 18.34 | 36.63 | 17.27 / 18.15 | 252/252 | 18.17 / 19.33 | 300/300 | 107.78 / 108.41 | **PASS** |

### 分项拆分（拖动 vs 悬停）

| 轮次 | 拖动 P50 / P95 (ms) | 拖动匹配 | 悬停 P50 / P95 (ms) | 悬停匹配 | Go 堆内存 (MB) |
| --- | ---: | ---: | ---: | ---: | ---: |
| Run #1 | 17.2 / 18.02 | 146/146 | 17.26 / 18.12 | 108/108 | 26.17 |
| Run #2 | 17.18 / 18.44 | 144/144 | 17.19 / 18.06 | 108/108 | 24.19 |
| Run #3 | 17.23 / 17.99 | 144/144 | 17.34 / 18.38 | 108/108 | 26.98 |

**说明与边界**：
- 上述 `BitBlt` 探针自身单次采样耗时约 16.49–18.34 ms（受 60 Hz 单帧节拍影响）；端到端实测延迟包含该采集与合成开销，仍显著低于 33.3 ms 预算，三轮拖动+悬停与 300 次 10 Hz 末根更新均无漏配对样本，Go 堆常驻约 24.19–26.98 MB。
- 测试机挂载了 `GameViewer Virtual Display Adapter` 与 `AMD Radeon(TM) Graphics`；如需纯物理直连显示器补充复测，可在断开虚拟显示适配器后运行同一脚本。
- 本组数据代表稳态轴量程下的 10 Hz 末根更新与保留式拖动，不包含每根新 K 线持续突破极值导致的整图量程重算场景，也不替代托管 GitHub CI。


### 复测入口

```powershell
# 10 秒快速自检
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1 -Quick

# 正式 3 轮压测（默认 100,000 根 / 30 秒拖动+十字线 / 300 次 10 Hz 更新）
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1
```

## v0.2 实机复测契约

`scripts/run_winbench.ps1` 默认跑对照和 v0.2 功能场景，各 3 轮。`-Profile baseline`
不启用新增图层；`-Profile features` 同时启用 8 根留白、双轴浮标、最新价、动态图例和 MACD。
在 1280×720 逻辑点、150% DPI、60Hz、100,000 根、300 次更新条件下，
程序核验三个阶段开始时的 250 根真实 K 线；平移中的边缘部分柱不代表额外槽位。
尾部探针根据真实末根量柱的 X 和本次量柱高度变化定位，新增标签不能代替这个变化。
结果记分为首帧、拖动、悬停/合并及 10 Hz 更新，并保留漏样和回收后的 Go 堆。
`-Quick`、非规范配置或单独运行一个场景不是完整发布验收；旧的 `1fb7056` 成绩不替代 v0.2。

### v0.2.0 Windows 11 x64 双场景验收结果（150% DPI）

对应代码树 Commit `fae32a3`（含按需挂载 v0.2 图层、动态图例去重与行背景合并、最新价纯几何 Memo 及平移条带预留边收口；与实测时的工作区源码逻辑一致，仅提交前对 `last_price.go` 执行了 `gofmt`）。

- **测试结论**：两组正式压测全部通过（**PASS**，6/6）
- **测试时间**：2026-12-22 18:39:01
- **操作系统**：Microsoft Windows 11 专业版 (Build 26300)
- **处理器 / 内存**：AMD Ryzen 7 7735H with Radeon Graphics / 27.7 GB
- **显卡 / 刷新率**：GameViewer Virtual Display Adapter; AMD Radeon(TM) Graphics / 60 Hz
- **代码版本**：Commit `fae32a3` · `go version go1.27.5 windows/amd64` · NSGo `v0.7.0`
- **压测条件**：100,000 根内存历史 · 250 根真实可见（三个阶段起点，留白不计） · 1,280 × 720 逻辑点 · 150% 缩放（144 DPI） · 发行构建

#### 三轮实测明细

| 模式 / 轮次 | DPI 缩放 | 真实根数：首帧 / 拖动 / 更新 | 探针开销 (ms) | 首帧 (ms, ≤2000) | 拖动+十字线 P50 / P95 (ms, ≤33.3) | 拖动+十字线匹配 | 10 Hz P50 / P95 (ms, ≤33.3) | 10 Hz 匹配（漏样） | 工作集 / 峰值 (MB) | 结论 |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| baseline #1 | 150% (144 DPI) | 250 / 250 / 250 | 16.57 | 35.54 | 17.85 / 18.88 | 259/259 | 17.97 / 19.13 | 300/300 (0) | 107.52 / 109.51 | **PASS** |
| baseline #2 | 150% (144 DPI) | 250 / 250 / 250 | 17.68 | 35.40 | 17.79 / 18.72 | 260/260 | 18.02 / 19.11 | 300/300 (0) | 105.57 / 108.01 | **PASS** |
| baseline #3 | 150% (144 DPI) | 250 / 250 / 250 | 16.94 | 35.36 | 17.74 / 18.72 | 257/257 | 17.89 / 19.03 | 300/300 (0) | 105.55 / 108.02 | **PASS** |
| features #1 | 150% (144 DPI) | 250 / 250 / 250 | 15.21 | 53.54 | 17.89 / 19.15 | 260/260 | 18.38 / 19.74 | 300/300 (0) | 121.85 / 121.85 | **PASS** |
| features #2 | 150% (144 DPI) | 250 / 250 / 250 | 17.42 | 51.64 | 17.94 / 18.91 | 263/263 | 18.32 / 19.88 | 300/300 (0) | 123.02 / 123.07 | **PASS** |
| features #3 | 150% (144 DPI) | 250 / 250 / 250 | 16.05 | 52.53 | 17.79 / 19.01 | 260/260 | 18.31 / 19.72 | 300/300 (0) | 122.51 / 122.55 | **PASS** |

#### 分项拆分（拖动 vs 悬停）

| 模式 / 轮次 | 拖动 P50 / P95 (ms) | 拖动匹配（漏样） | 悬停 P50 / P95 (ms) | 悬停匹配（漏样） | Go 堆运行末采样 / 回收后保留 (MB) |
| --- | ---: | ---: | ---: | ---: | ---: |
| baseline #1 | 18.09 / 19.02 | 151/151 (0) | 17.51 / 18.37 | 108/108 (0) | 24.37 / 15.56 |
| baseline #2 | 18.06 / 18.79 | 152/152 (0) | 17.45 / 18.47 | 108/108 (0) | 25.67 / 15.57 |
| baseline #3 | 17.97 / 18.85 | 149/149 (0) | 17.38 / 18.17 | 108/108 (0) | 25.51 / 15.56 |
| features #1 | 18.15 / 19.19 | 152/152 (0) | 17.65 / 18.80 | 108/108 (0) | 25.39 / 21.83 |
| features #2 | 18.17 / 18.96 | 152/152 (0) | 17.38 / 18.64 | 111/111 (0) | 25.91 / 21.83 |
| features #3 | 18.11 / 19.13 | 152/152 (0) | 17.42 / 18.27 | 108/108 (0) | 25.32 / 21.82 |

### v0.3.0 Windows 11 x64 双场景验收结果（150% DPI）

基于 Commit `d1e3074` 之上的 `v0.3.0` 工作区源码实测（含对数/百分比刻度、右轴拖拽缩放与双击复位、多窗格分隔条拖拽与最大化/折叠、分时面积图与惰性日内均价线、`Shift+拖拽` 框选放大及滚轮缩放灵敏度）。由于 `v0.3.0` 新增瞬态浮层（分隔条参考线、框选矩形）采用 `core.Dynamic` 按需挂载且日内均价线惰性计算，常态场景与 `v0.2.0` 基线相比无性能与内存回退。

- **测试结论**：两组正式压测全部通过（**PASS**，6/6）
- **测试时间**：2026-12-22 19:39:02
- **操作系统**：Microsoft Windows 11 专业版 (Build 26300)
- **处理器 / 内存**：AMD Ryzen 7 7735H with Radeon Graphics / 27.7 GB
- **显卡 / 刷新率**：GameViewer Virtual Display Adapter; AMD Radeon(TM) Graphics / 60 Hz
- **代码版本**：基于 Commit `d1e3074`（`v0.3.0` 工作区） · `go version go1.27.5 windows/amd64` · NSGo `v0.7.0`
- **压测条件**：100,000 根内存历史 · 250 根真实可见（三个阶段起点，留白不计） · 1,280 × 720 逻辑点 · 150% 缩放（144 DPI） · 发行构建

#### 三轮实测明细

| 模式 / 轮次 | DPI 缩放 | 真实根数：首帧 / 拖动 / 更新 | 探针开销 (ms) | 首帧 (ms, ≤2000) | 拖动+十字线 P50 / P95 (ms, ≤33.3) | 拖动+十字线匹配 | 10 Hz P50 / P95 (ms, ≤33.3) | 10 Hz 匹配（漏样） | 工作集 / 峰值 (MB) | 结论 |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| baseline #1 | 150% (144 DPI) | 250 / 250 / 250 | 18.25 | 35.95 | 17.88 / 18.89 | 273/273 | 17.92 / 19.26 | 300/300 (0) | 106.59 / 108.99 | **PASS** |
| baseline #2 | 150% (144 DPI) | 250 / 250 / 250 | 17.20 | 35.68 | 17.81 / 18.76 | 272/272 | 17.31 / 18.35 | 300/300 (0) | 107.05 / 109.23 | **PASS** |
| baseline #3 | 150% (144 DPI) | 250 / 250 / 250 | 14.89 | 36.64 | 17.86 / 18.74 | 272/272 | 17.92 / 19.12 | 300/300 (0) | 106.78 / 108.83 | **PASS** |
| features #1 | 150% (144 DPI) | 250 / 250 / 250 | 16.95 | 51.44 | 17.90 / 19.19 | 273/273 | 18.59 / 19.77 | 300/300 (0) | 122.84 / 122.84 | **PASS** |
| features #2 | 150% (144 DPI) | 250 / 250 / 250 | 15.90 | 35.44 | 17.83 / 18.88 | 273/273 | 18.23 / 19.73 | 300/300 (0) | 122.43 / 122.48 | **PASS** |
| features #3 | 150% (144 DPI) | 250 / 250 / 250 | 16.34 | 36.71 | 17.86 / 18.77 | 271/271 | 18.17 / 19.66 | 300/300 (0) | 122.94 / 122.98 | **PASS** |

#### 分项拆分（拖动 vs 悬停）

| 模式 / 轮次 | 拖动 P50 / P95 (ms) | 拖动匹配（漏样） | 悬停 P50 / P95 (ms) | 悬停匹配（漏样） | Go 堆运行末采样 / 回收后保留 (MB) |
| --- | ---: | ---: | ---: | ---: | ---: |
| baseline #1 | 18.14 / 19.03 | 159/159 (0) | 17.55 / 18.29 | 114/114 (0) | 26.00 / 15.56 |
| baseline #2 | 18.19 / 18.81 | 158/158 (0) | 17.45 / 18.19 | 114/114 (0) | 25.65 / 15.56 |
| baseline #3 | 18.14 / 18.83 | 158/158 (0) | 17.55 / 18.34 | 114/114 (0) | 26.42 / 15.57 |
| features #1 | 18.15 / 19.46 | 159/159 (0) | 17.66 / 18.71 | 114/114 (0) | 27.72 / 21.83 |
| features #2 | 18.07 / 19.06 | 159/159 (0) | 17.53 / 18.46 | 114/114 (0) | 27.75 / 21.83 |
| features #3 | 18.11 / 18.98 | 157/157 (0) | 17.52 / 18.36 | 114/114 (0) | 27.48 / 21.83 |

```

## File: docs/PROJECT-SPEC.md
```md
# KLineChart-nsgo 项目规范

- **适用版本**：首个可集成预览版，目标 `v0.1.0`。本文定义发布条件，不表示当前已经实现。
- **仓库落点**：`docs/PROJECT-SPEC.md`。
- **上游基线**：[KLineChart v10.1.1 源码](https://github.com/klinecharts/KLineChart/tree/4a67cb9c0ac5395b0f0c65197ba5c1230b09cda0)及其[架构说明](https://github.com/klinecharts/KLineChart/blob/4a67cb9c0ac5395b0f0c65197ba5c1230b09cda0/docs/guide/local-development.md)。行为对照固定在这个版本，不跟随上游 `main` 漂移。
- **当前起点**：[已合并的原型 PR #1](https://github.com/shenjing023/KLineChart-nsgo/pull/1)验证了 [NSGo Canvas](https://nsgo.dev/docs/canvas/) 绘图和基础交互。原型不是稳定 API：例如还没有历史前插接口，也没有 Windows 实机验收记录，不代替本规范的验收。首版以仓库当前固定的 NSGo v0.7.0 和 Go 工具链为起点；升级单独验证。

## 1. 兼容范围

**兼容可观察的图表行为，不移植上游的 JavaScript API。** 成品是可嵌入 NSGo 应用的 Go 组件，不运行 KLineChart JavaScript、不用 WebView，也不要求图像像素与上游一致。下表的「首版」均为必须交付；标为「后续」的功能不阻塞首版。

| 能力 | 首版约定 | 有意不同或暂缓 |
| --- | --- | --- |
| 行情和数据生命周期 | 同一品种、同一周期的一组 OHLCV；全量替换、最新一根更新、追加新 K 线、向左补历史 | 外部程序负责行情、复权、市场日历和周期聚合；无内置联网、订阅或自动分页协议 |
| 图形和轴 | 实体蜡烛、影线、独立成交量窗格、价格轴、共享时间轴、MA5/10/20 | 上涨默认红、下跌默认绿、平盘中性色，可改；不做对数轴、百分比轴、分时线、面积图或其他图形 |
| 视窗 | 横向拖动、鼠标滚轮以指针为锚缩放、回到最新、窗口缩放后保持上下文 | 不追求惯性与上游的像素一致；移动端双指手势非首版发布条件 |
| 十字光标 | 按所在列命中真实 K 线，上下窗格共享竖线；横线只在当前窗格，提示显示时间和 OHLCV，离开绘图区即清空 | 不做跨图表联动或上游事件对象兼容 |
| 状态和外观 | 明确的空图；可配置价格精度、时区、颜色；可由宿主查询可见范围 | 不做上游完整主题、国际化和 formatter API；首版 Go API 不承诺 `v1` 级稳定性 |
| 扩展 | 内核有时间与数值的稳定坐标模型；只公开首版必需能力 | 自定义指标注册、画线工具、任意数量窗格、布局保存导出放到后续，首版不公开占位接口 |
| 平台 | Windows 11 x64 原生桌面为首个承诺支持的平台；Linux 用于无窗口测试和构建验证 | Linux 原生界面、macOS、移动端和 Web 需各自通过验收才能列为支持；能编译不代表通过 |

## 2. 核心数据模型

### 2.1 行情与数据所有权

`Series` 对应一个品种和一个周期。宿主提供 `Symbol`、`Interval`、可选显示时区与价格小数位；显示时区缺省为 UTC，A 股场景由宿主显式使用 `Asia/Shanghai`。切换品种或周期时替换整个序列，重置指标、光标和视窗。周期是序列元信息，内核不据此合成时间戳。宿主为每次切换分配序列版本，过期回调按版本丢弃。跨线程到达的数据由宿主切到 NSGo 引擎线程后提交；内核不承诺并发调用安全，渲染读取同一版本的布局和数据快照。

- `Timestamp` 是 K 线开盘时刻的 Unix **毫秒**（`int64`）；同一序列严格升序且唯一。周末、休市和缺失区间不生成虚构 K 线。
- `Open/High/Low/Close/Volume` 使用有限的 `float64`；`Low ≤ min(Open, Close) ≤ max(Open, Close) ≤ High`；`Volume ≥ 0`，零为有效值，不代替未知值。价格可为零或负数。若数据使用的单位或数值范围不能由比例计算安全表示，拒绝整批，不裁切、不归零。显示精度不回写历史，不参与指标运算。
- 输入切片归调用者所有，写入后再改原切片不能改变图表。批处理先完整校验，再一次性发布；失败时数据、指标、光标和视窗均保持原状。
- `MA(n)` 是当前及之前 `n−1` 根已加载 K 线的收盘价均值，以当前行索引对齐。期数不足返回无值，不补零、不跨无值连线；更新当前 K 线重算最后一点，补历史要刷新原有序列中受影响的预热段。

| 操作名（定义语义，不锁定签名） | 接受条件 | 视窗与状态约定 |
| --- | --- | --- |
| `SetData` | 批次已排序、唯一且全部有效；空批次有效 | 整体替换，清除光标，恢复默认柱距并跳至最新；空批次显示空图 |
| `UpdateBar` | 空序列接收首根；等于最后时间戳则整行替换；更新的时间戳则追加；更旧时间戳拒绝 | 正在跟随最新时继续跟随；在历史中时不移动视窗。对完全相同的数据重复提交，显示结果不变 |
| `PrependHistory` | 批次内部有序、唯一且全部有效；非空序列须满足批次末尾时间戳早于现有首根，重叠整批拒绝；空批次无操作 | 保留原视窗锚点对应的**时间戳和屏幕 X**；空序列首次补入时显示最新 |
| `ScrollToLatest` | 无前置条件 | 保留柱距，将最新 K 线滚至右侧，进入跟随状态；历史视窗不因单根追加而自动重新跟随 |

### 2.2 视窗、坐标和窗格

数据空间用 **(时间戳, 值, 窗格 ID)** 表示；内核用 float64 计算连续逻辑坐标，到绘图适配处才转为 NSGo 的逻辑点类型，DPI 倍率由平台层处理。按时间戳精确定位数据行，时间戳不存在时不悄悄吸附到附近日期；十字光标通过 X 坐标先命中行，再读真实时间戳。未来画线以数据坐标持久化，禁止落盘像素、数组下标或屏幕截图坐标。

- **X 轴按交易记录等距排列，不按自然时间拉开周末。** 第 `i` 根占连续索引区间 `[i, i+1)`，中心为 `i+0.5`。若 `uL` 是绘图区左边对应的连续索引，`s` 是柱距，则 `x = left + (u − uL) × s`。命中时做逆变换并取 `floor(u)`；窗格边界、坐标轴及超出数据区的留白不可命中。可见数据使用半开区间 `[max(0, floor(uL)), min(N, ceil(uL+W/s)))` 的规范化结果，允许首尾柱部分可见。短历史靠右对齐，首版不预留未来数据列；宽度为零、窗格太小或 `N=0` 时不进行坐标换算。
- **Y 轴按窗格独立计算。** 主图以可见 `Low/High` 和可见且有效的均线点取范围，不受屏外极值或成交量影响；上下各留 8% 边距。平价时以 `max(abs(价格)×1%, 一个显示精度单位)` 为两侧最小余量。映射为 `y = top + (maxPrice−p)/(maxPrice−minPrice) × height`；点击价格轴不命中数据。成交量从零开始，以可见最大值为轴顶；全零时保持可计算量程，但不画有高度的量柱。
- **历史位置显式可恢复。** 平移的偏移可为小数；补历史前保存一根可见 K 线的 `(时间戳, X)`，重算索引后恢复，不靠数组长度猜测。滚轮保存指针下的连续数据坐标，改变柱距后恢复到指针 X。缩放、窗口变化与补历史只在触及边界时允许夹紧。窗口变化时，跟随模式固定右端；历史模式优先保留中间可见时间戳。
- **同一快照提供布局、绘图和命中。** 单一坐标转换服务供蜡烛、网格、成交量、MA、时间轴和十字光标使用。上下窗格共享 X，价格与成交量各有独立 Y；光标位置按真实列中心吸附，不吸附到 MA 或虚构行情。

### 2.3 模块边界

| 模块 | 负责 | 不负责 |
| --- | --- | --- |
| 纯 Go 内核 | OHLCV 校验与历史合并、指标缓存、视窗变换和命中、可见范围计算 | NSGo 节点、系统事件、网络 |
| 图表调度 | 新输入生成一致快照，做数据、布局和光标失效分类，管理挂载与解绑 | 行情服务与持久化 |
| NSGo 适配 | Canvas 绘制、平台坐标和手势处理、主题与文字测量 | 把视觉测量写回行情；让业务状态依赖帧回调顺序 |

不强制复制上游 `Pane / Widget / View / Figure` 类层级。底图与交互层分开：**只动指针时，不重算指标、不重绘蜡烛底图**。价格范围、成交量范围和绘图只遍历可见数据；全量校验与首次指标计算在数据载入时执行，不在鼠标移动路径执行。

## 3. 首版验收标准

### 3.1 自动化验收

用版本控制中的确定性数据，不依赖在线行情。测试需覆盖下表全部 P0 条目；原型已有测试可留，但缺失用例不能靠人工口头放行。

| 编号 | 输入与步骤 | 通过条件 |
| --- | --- | --- |
| P0-01 数据完整性 | 加载两根合法 OHLCV；分别送入重复时间戳、倒序、NaN、Inf、负成交量和不合法 OHLC；提交后修改源切片 | 合法输入完整保存；每次无效操作都保留旧快照；源切片修改不影响图表 |
| P0-02 更新与尾部跟随 | 对最后时间戳更新两次，再提交较旧、较新各一根；分别在最新视窗和历史视窗执行 | 同时刻不增根数，历史修改拒绝，较新数据只追加一次；最新视窗跟随，历史视窗不跳；点击回到最新后恢复跟随 |
| P0-03 补载历史 | 在历史区选择一根未靠边的锚点，连续向左补两次非重叠批次，再提交重叠批次 | 两次后锚点仍是同一时间戳且 X 偏差 ≤ 1 逻辑点；重叠批次不改变状态 |
| P0-04 坐标与轴 | 随机有效视窗做正反变换；加入空图、单根、平盘、全零成交量、跨周末、边界外指针和窗口尺寸变化 | X 命中不偏一列；非退化的 Y 正反变换误差 ≤ 轴跨度的 `1e-9`（浮点凑整前）；空图及平盘无 NaN/Inf；坐标轴不命中；周末不生合成数据 |
| P0-05 均线和配色 | 用收盘价 `1…25`，随后把第 25 根收盘价改成 `30`（同步调整高价）；验证涨、跌和平三种蜡烛 | MA5/10/20 最早有效点分别在第 5/10/20 根；最后一点从 `23/20.5/15.5` 变成 `24/21/15.75`；可换涨跌配色，不改数据或坐标 |
| P0-06 输入与绘制 | 通过实际示例入口，模拟拖动、滚轮缩放、光标移入/移出及窗口缩放；检查 Canvas 分层 | 指针锚定缩放未触边时 X 偏差 ≤ 1 逻辑点；上下窗格竖线对齐；离开后提示清空；只移动光标时底图重绘计数不增加 |
| P0-07 时间与生命周期 | 同一记录分别以 UTC 与 `Asia/Shanghai` 展示；重复挂载/卸载；切换品种与周期后注入旧序列更新 | 时区只改标签；卸载后没有残留绘制或监听；宿主拒绝旧序列更新，不污染新图表 |

在 Linux CI 通过 `go test ./...`、`go test -race ./...` 和 `go vet ./...`；Windows x64 构建在 CI 通过。无窗口测试断言几何、绘图层和行为；视觉快照只对照同一后端和固定字体，不要求跨平台像素相等。

### 3.2 Windows 实机与性能验收

- **实机**：从干净的仓库按 README 启动示例。在 Windows 11 x64 下至少验证 100% 和 150% 缩放：拖动、滚轮缩放、光标列对齐、上下窗格时间对齐、窗口最大化恢复以及长标签不遮挡绘图区。保留截图或录屏，并记录系统和 NSGo 版本。Linux 无窗口截图或 Windows 交叉编译不能代替这项验收。
- **性能测试条件**：Windows 11 x64、60 Hz、1280×720 逻辑点窗口、100,000 根固定测试数据、约 250 根可见；用发行构建，无调试覆盖层。记录 CPU、内存、GPU、缩放倍率、构建提交和 Go/NSGo 版本，运行三次并报告每次结果。
- **首版预算（发布门槛，不是已测性能）**：数据在内存中交给图表起算，到首个完成的图表画面 ≤ 2 秒（不含应用启动或行情 I/O）；分别连续测试 30 秒「拖动与十字光标」和「10 Hz 最新 K 线更新」，从输入或更新被接收到对应绘图呈现的 P95 ≤ 33.3 ms，且交互期间不扫描全部历史数据。若工具只能测绘图命令记录时间，必须另用 Windows 实机追踪端到端耗时，不能用较短的内部耗时替代。未达预算就修复，或用单独的决策记录修改门槛，不在发布说明里悄悄降级。

### 3.3 发布与维护

1. 按依赖顺序拆任务：**行情与合并 → 视窗与坐标 → Canvas 与输入 → Windows 验收**。每个开发 PR 引用对应 P0 编号，新增行为必须有测试；视觉或性能变化附同条件证据。
2. README 必须提供从干净仓库启动的命令、最小嵌入示例、支持平台及已知限制。首版示例要用固定数据走通「打开 → 拖动查看历史 → 补历史 → 返回最新 → 收到实时更新」，不用行情账号。
3. 所有 P0 自动化用例、Windows 实机和性能预算通过后再打 `v0.1.0`；未通过时仍是原型。改兼容范围、数据/坐标约定或发布门槛时，单独记录原因、代价、迁移影响，并在同一 PR 更新本规范与相关测试。不为赶版本把标为后续的功能塞进首版。

```

## File: docs/ROADMAP.md
```md
# KLineChart-nsgo 路线图

本项目的目标是用 Go 和 NSGo 原生实现可嵌入应用的 K 线组件，对齐 [KLineChart v10.1.1](https://github.com/klinecharts/KLineChart/tree/4a67cb9c0ac5395b0f0c65197ba5c1230b09cda0) 的核心图表行为，不复制 JavaScript API。本文负责开发顺序、依赖和发布决策；[项目规范](PROJECT-SPEC.md)负责兼容范围、数据约定和验收标准。版本号是里程碑目标，不是发布日程。

## 本次交付进度

- 下文是立项时锁定的范围；不是当前待办快照。现已交付行情内核、视窗锚定、可注册指标、独立窗格、数据坐标画线、外部历史和实时输入；原生工作台和复验入口见 README。
- 本次功能实现覆盖 v0.1–v0.3 的桌面核心，另含更多价格/画线形态。`v1.0` 稳定性与 Windows 性能门槛仍须有证据，未借功能完成宣布正式版本。
- 特性及实际支持状态以[兼容矩阵](COMPATIBILITY.md)为准。原工程规范保留，不回写历史测试结果。

## 立项时的现状与下一步

[PR #1 的 MVP](https://github.com/shenjing023/KLineChart-nsgo/pull/1)已合入 `main`。它验证了原生 Canvas 绘制和基础交互，已有蜡烛图、成交量、均线和演示程序，但不是首个可集成发行版。最需要补齐的是**历史前插、视窗锚点、独立于 NSGo 的可测内核，以及 Windows 实机发布证据**。

当前只排首版必需工作。下一步先用固定数据写出「历史前插不跳位」「看历史时追加实时数据不跳位」两条会失败的回归测试，再修内核。不要先加指标、画线工具或新平台。

## 版本里程碑

| 版本 | 交付目标 | 完成标准 |
| --- | --- | --- |
| `v0.1.0` 可集成预览 | Windows 原生图表；历史替换、末根更新、追加与前插；蜡烛图、成交量和 MA5/10/20；可见范围、十字光标、拖动缩放；可从干净仓库启动的示例 | 项目规范 P0-01 至 P0-07、Linux CI、Windows 构建和 Windows 实机/性能门槛全部通过；README 写明支持范围和未支持项 |
| `v0.2.0` 多窗格与指标扩展 | 在首版坐标模型上开放稳定的窗格 ID、窗格分配和指标注册；提供一个宿主自定义指标示例，优先用 `MACD` 验证独立窗格 | 外部 Go 应用无需修改图表包即可注册指标；全量、末根更新、历史前插三种结果一致；预热、轴范围、指标删除和多窗格命中均有回归测试 |
| `v0.3.0` 绘图工具 | 先支持水平线和趋势线，并支持选中、拖动与删除；锚点按时间戳、值和窗格 ID 保存 | 两种工具在缩放、前插、窗口变化和保存/恢复后仍锚定同一数据位置；点击命中与价格图、成交量窗格不冲突 |
| 后续平台，独立于功能版本 | 有宿主需求且能提供实机后，一次只纳入一个平台。Linux/macOS 桌面优先于移动端或 Web；触控端单独设计手势 | 每个平台分别留下绘图、输入、DPI、字体和性能证据。通过构建只能标为「可构建」，不能标为「支持」 |
| `v1.0` 稳定组件 | 固化 Go 公共 API、数据与事件语义、扩展协议和支持平台矩阵 | 至少一个独立宿主走通从历史加载到实时更新的真实集成；API 文档、迁移说明、兼容矩阵和回归证据齐全。`v1.0` 不以追完上游功能为条件 |

首版不包含内置联网、复权、周期聚合、自定义指标注册、画线、移动端或 Web 支持。后续也只在有宿主需求和验收能力时推进，不为填满表格排功能。

## 首版施工顺序

以下是建议的工作项编号，不是已创建的 GitHub Issue。每项完成后都应留下可核对的测试、CI 或实机证据。

| 工作项 | 依赖 | 交付与验收 |
| --- | --- | --- |
| `M0` 固定基线 | 无 | 将项目规范和路线图入库；把合成行情、边界数据和参考交互放入版本控制；记录原型实际跑通的测试与缺口，配置 Linux 测试及 Windows 构建。尽早在 Windows 启动现有示例，暴露环境和输入问题，不等发版才找实机 |
| `M1` 纯 Go 行情内核 | `M0` | 明确数据所有权、批次原子性、末根更新和前插；保证重叠历史失败不污染现有数据；验证 MA 预热和增量计算。落地 P0-01，覆盖 P0-02、P0-03、P0-05 的数据部分 |
| `M2` 视窗与坐标 | `M0`；接入依赖 `M1` | 用可见时间戳和连续 X 坐标保存视窗，解决历史前插、尾部跟随和指针锚定缩放；统一 X 映射及独立 Y 量程。完成 P0-02、P0-03 的视窗部分和 P0-04 |
| `M3` NSGo 集成 | `M1` + `M2` | 同一快照驱动底图和命中；把鼠标交互和光标层接回示例；处理挂载、卸载、时区与品种切换。完成 P0-05 的外观部分、P0-06 与 P0-07。用示例串起「历史 → 补载 → 最新 → 实时」 |
| `M4` 发布候选 | `M3` | 从干净仓库验证 README、示例和 CI；在 Windows 11 x64 做 100%/150% 缩放验收及性能测试；整理发布记录和已知限制。有一项必过门槛没达标，就不打正式 `v0.1.0` 标签 |

`M1` 和 `M2` 的纯模型测试可并行，但两者接入组件前先对齐数据与坐标约定。若临近首版出现排期冲突，先移走后续功能，不降低 P0 或实机条件。

## 如何管理 Issue、PR 和发布

### Issue

- 每项包含**用户场景、可观察结果、验收编号、依赖**；缺陷另附系统/NSGo 版本、最小数据和复现步骤。标题写问题或结果，例如「补历史后保持同一根 K 线的屏幕位置」，不要只写「重构 Chart」。
- 用 `P0`、`next`、`later` 分优先级，`blocked` 记录阻塞及解除条件；再按 `core`、`viewport`、`render`、`platform`、`docs` 标区。一个小团队只维护这几类，不为每个层级建复杂看板。
- 先做错误行情、跳图、错位、输入和性能回归，再做外观与新增功能。验收证据和关联 PR 齐全才关闭；只写了实现或只是交叉编译，不关实机验收项。

### PR

- 短分支、小改动、单一目标；引用 Issue 和 P0 编号，说明实际跑了什么、哪些后端未测。需要改坐标、数据协议、公开 API 或发布门槛时，先写明取舍和迁移影响，再据此更新规范和测试。
- 功能和缺陷修复附回归测试；视觉变化附同后端的前后截图；性能变化附固定数据和同条件测量。依赖升级、功能改动和全量格式化分开提交。
- 合入前至少通过 `go test ./...`、`go test -race ./...`、`go vet ./...`，且 Windows x64 构建通过。Windows 输入/缩放相关变动补实机记录。公开 API 或数据/坐标改动单独评审后再合入 `main`。

### 发布与退回

- `v0.x` 优先用小版本承接新能力。已公布的破坏性改动要列在变更记录并附迁移示例，不放进补丁版本。发布候选先锁定提交、Go/NSGo 版本、平台支持矩阵和测试日志，再决定是否打标签。
- 首版的性能门槛按项目规范复现：Windows、100,000 根历史、约 250 根可见；首帧 ≤ 2 秒，拖动/十字光标和 10 Hz 更新的端到端 P95 各 ≤ 33.3 ms。保留三次运行结果；仅记录 Canvas 命令耗时不能代替端到端结果。
- 回归时先撤回或禁用最近引入的问题功能，保持最后已验收版本可用。发现 P0 回归不打新标签；已发版本的问题用修复提交及补丁版本处理，不移动旧标签。

## 上游与 NSGo 依赖如何演进

1. **KLineChart 用于行为对照。** 维持固定的版本、提交和用例；每次拟升级基线，先把上游变化分为「应该对齐」「有意不同」「后续」「不适用」，给需要对齐的变化添对照测试。不要直接跟随 `main`，不因上游增加一项 API 就扩大本项目承诺。保留原项目链接和许可证说明；若将来要引入上游代码，作为独立变更处理来源与许可证。
2. **NSGo 是运行依赖。** 首版从当前固定的稳定版 `v0.7.0` 开始。每次升级有独立 PR，说明收益、Canvas/事件 API 变化及受影响的后端；重跑 Linux CI、Windows 实机关键用例和性能基线。有回归先维持旧版或回退，不与图表功能变更一起甩给用户排查。
3. **在里程碑收尾时复查。** 以测试或宿主反馈调整路线；范围、支持平台、性能预算或版本依赖有变化时，同步修订路线图、项目规范和 README。没有实施与验证证据的条目不标为完成。

```

## File: docs/V0.2-IMPLEMENTATION.md
```md
# KLineChart-nsgo v0.2.0 最终实施方案

基线：`main@6fa87a19e99593b55c1acb9f983aa7e31c3a1bef`。按《演进规划》补齐五项看盘体验：右侧留白、双轴浮标、最新价、动态图例、触边补历史。保留现有四套皮肤、指标和画线 JSON v1；不做通用跨帧缓存、对数轴/窗格高度拖拽、全量 MA 重构、专业画线、PNG 导出、联网或更换渲染后端。

## 第 0 批 · 先固定验证口径

先提交本文，再单独校正 WinBench。保留原场景作为对照，增加启用全部新显示层、8 根留白及 MACD 的场景。正式发布验收同机器分别运行 3 轮：Windows 11 x64，150% DPI / 60 Hz，1280×720 逻辑点，10 万根数据。启动、拖动起点及回到最新后核验 250 根真实 K 线；平移中允许边界多露出一根部分柱，但须保持 250 根跨度口径。旧配置与新配置记录一致的运行条件；无新功能时不可把模拟配置当成功能全开。按实际图上末根与成交量窗格定位像素探针，核对对应变化，不让新浮标、图例或虚线的像素变化代替蜡烛/量柱呈现。记录探针开销、输入次数、匹配与漏样、工作集、Go 常驻堆；不能以内部耗时代替像素呈现。首帧 ≤2,000ms，拖动、悬停、综合及 300 次 10Hz 更新 P95 均 ≤33.3ms，拖动/悬停各 ≥90%、实时 ≥95% 匹配；堆内存约 25–35MB 级，不接受无界增长。历史通过报告只对应 `1fb7056`。

## 第 1 批 · X 坐标与右侧留白

`internal/chartcore/viewport.go` 增加有限、夹紧到 0–200 的留白设置，`Chart.SetRightOffsetBars / RightOffsetBars` 不扩 `Options`。嵌入默认 0，工作台默认 8。跟随且在右端缩放优先保住跟随；历史模式未触界时保住指针锚，不自动回最新。真实数据不足或窗极窄时压缩留白，不使真实柱全部消失。空白不增加 `VisibleRange`、不命中、不产生画线锚。保留 `ZoomAt` 的槽位跨度语义；WinBench 明算留白并核验实际根数。测试空图、单柱、窄窗、跨边界缩放、resize、前插、历史浏览时新 K、回最新，以及外部原 `Options` 无键字面量和可比较性。

## 第 2 批 · 双轴光标浮标

在 `crosshair.go` 用两个只读独立 Canvas 小层实现。右轴读悬停窗格当前实际使用的量程，含保留拖动条带；成交量窗格自定义指标允许负值。复用显示坐标，不在鼠标移动时扫描可见 K 线，不为此重构画线或引入全局缓存。底轴显示真实时间戳，走宿主时区；狭窄时仍不能挡住价轴。留白、轴、窗格间隙、离开及空图隐藏。与显示值分离的变换保留同柱竖移时的时间 Canvas；十字线纯移动时底图录制次数为 0。新显示可独立启用，组件默认外观保持原样，工作台开启。

## 第 3 批 · 最新收盘虚线和价签

用全序列末根 Close 与实际前一根 Close 着色，没有前收或平盘用中性。只用主图当前量程，超界隐藏，不拉伸历史 Y 轴。独立小 Canvas；若与光标价签碰撞，保留虚线、隐藏最新价签。订阅行情变化路径，即使末根在屏外、只发数据版本且历史底图不变也能正确追踪。相同量程下不重录底图，允许尾块、选中 OHLCV 和必要标签更新。保留独立开关，工作台开启；验证跳空、单柱、屏外 tick、历史不跳图、价格跨界和四套配色。

## 第 4 批 · 各窗格动态图例

每窗格轻量显示条复用现有 MA 与自定义指标缓存；全部窗格跟同一真实悬停柱，离开或无命中则回到全序列末根，预热或无效值显示「—」。比较实际显示内容，不仅比较索引；同索引更改、历史视图下最新追加、主题变化仍正确。按真实 pane 和绘图区截断，不占相邻窗格、右轴或时间轴；保留 OHLCV 工具提示，动态图例打开时才替换重复指标浮框/静态读数。回归同柱竖移不重录图例，同量程 tick 底图不重录，默认 MA 隐藏和小窗不会回退。

## 第 5 批 · 历史分页与工作台

图表不联网。宿主用 `SetHistoryHandler(threshold, handler)` 注册；工作台演示阈值 30 根，手动与自动共用请求和提供者。只在用户向更早历史移动时触发，不因挂载、窗口变化、缩放或成功就连续拉取；已在最左边也能检测有意向左的手势。非空、已初始化序列单笔在途；回调 `Scope.Post` 异步派发前后校验。请求携带 `RequestID`、`Series`、`Generation`、`EarliestTime`。以 `ApplyHistoryPage(ID,bars,hasMore)` 在图表线程先校验完整令牌、代次和边界，再通过既有 `PrependSeries` 写入并同批更新请求状态；`FailHistory(ID)` 释放槽位，仅下一次用户操作重试。终止空页合法，不插入假数据；替换数据、切周期、换处理器、取消宿主 Scope 或手动前插改变边界会使旧请求失效。外部宿主用自己的取消上下文管理 I/O。测试连续两页时间锚 X 偏差 ≤1 逻辑点、同代重试的迟到回包、跨代回包、无效/重叠数据、空页、失败、手动和自动互斥、卸载不提交。现有 CSV 和 stdin 完整历史输入默认不拍脑袋启动网络回调。

## 完成定义

各批独立提交并可回滚。对确切候选源码运行 gofmt、全量单测、race、vet、Linux x64 与 Windows x64 构建；在 Linux 原生工作台跑真实指针、缩放、四皮肤、标签、10Hz 和历史分页，Windows 功能需实机在 100%/150% 复验。独立的公开 API 小宿主与旧画线 JSON 回归不等于生产宿主冻结（留给 v1）。提供相同条件的前后基准、Windows 复测入口、独立 Linux/Windows x64 ZIP（各自带源码、运行说明和证据）。若没有 Windows 设备，实机验收明确为待完成，仍交付其余已验证工作；本任务不推送、不合入、不打标签或发版。

```

## File: examples/basic/main_test.go
```go
package main

import (
	"image"
	"image/draw"
	"image/png"
	"os"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestDemoPanZoomAndCrosshair(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(920, 610))
	canvas := app.Find("id:klinechart-plot")
	if canvas.Drawing == nil || len(canvas.Drawing.Ops) < 150 {
		t.Fatal("price and volume canvases did not record candles")
	}
	ops := len(canvas.Drawing.Ops)
	app.Find("text:Latest data")
	app.HoverAt("id:klinechart", core.Point{X: 370, Y: 144})
	overlay := app.Find("id:klinechart-cursor")
	if overlay.Drawing == nil || len(overlay.Drawing.Ops) < 6 {
		t.Fatal("hover did not display crosshair and tooltip")
	}
	if app.Find("id:klinechart-plot").Drawing != canvas.Drawing {
		t.Fatal("moving pointer re-recorded the candle canvas")
	}
	if filename := os.Getenv("KLINECHART_SCREENSHOT"); filename != "" {
		writePreview(t, filename, canvas, app.Find("id:klinechart-tail"), overlay)
	}
	app.Press("id:older")
	app.Find("text:History")
	app.Press("id:latest")
	app.Find("text:Latest data")
	app.Wheel("id:klinechart", core.Point{Y: -120}, core.Modifiers{})
	if got := len(app.Find("id:klinechart-plot").Drawing.Ops); got >= ops {
		t.Fatalf("wheel zoom did not reduce drawn candles: %d >= %d", got, ops)
	}
	app.DragAt("id:klinechart", core.Point{X: 480, Y: 152}, core.Point{X: 120}, core.Point{X: 245})
	app.Find("text:History")
}

func writePreview(t *testing.T, filename string, base *nsgotest.View, layers ...*nsgotest.View) {
	t.Helper()
	frame := base.Bounds()
	background, err := nsgotest.Render(base.Drawing, frame.Size, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, view := range layers {
		bounds := view.Bounds()
		layer, err := nsgotest.Render(view.Drawing, bounds.Size, 1)
		if err != nil {
			t.Fatal(err)
		}
		offset := image.Pt(int(bounds.Origin.X-frame.Origin.X), int(bounds.Origin.Y-frame.Origin.Y))
		draw.Draw(background, layer.Bounds().Add(offset), layer, image.Point{}, draw.Over)
	}
	f, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, background); err != nil {
		t.Fatal(err)
	}
}

func TestDemoLoadsHistoryAndFeedsBarsWhileBrowsing(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(920, 610))
	app.Press("id:older")
	app.Find("text:History")
	app.HoverAt("id:klinechart", core.Point{X: 390, Y: 146})
	initial := cursorLabels(t, app.Find("id:klinechart-cursor").Drawing)
	for _, button := range []string{"id:history", "id:history", "id:live"} {
		app.Press(button)
		app.Find("text:History")
		app.HoverAt("id:klinechart", core.Point{X: 390, Y: 146})
		got := cursorLabels(t, app.Find("id:klinechart-cursor").Drawing)
		if !slices.Equal(got, initial) {
			t.Fatalf("%s changed the bar under the same cursor position: %v → %v", button, initial, got)
		}
	}
	app.Press("id:latest")
	app.Find("text:Latest data")
	app.Press("id:live")
	app.Find("text:Latest data")
}

func cursorLabels(t *testing.T, d *core.Drawing) []string {
	t.Helper()
	if d == nil {
		t.Fatal("no cursor drawing")
	}
	var labels []string
	for _, op := range d.Ops {
		if op.Text != "" {
			labels = append(labels, op.Text)
		}
	}
	if len(labels) != 5 {
		t.Fatalf("expected timestamp, OHLC, VOL and prior change in cursor: %v", labels)
	}
	return labels
}

```

## File: examples/basic/main.go
```go
package main

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

func main() { nsgo.Run(Root, nsgo.WindowSize(920, 610)) }

func Root(cx *core.Scope) core.Node {
	chart := klinechart.New(cx, klinechart.Options{Height: 440})
	bars := sampleBars()
	const initialOffset, initialEnd, pageSize = 60, 190, 30
	head := core.NewSignal(cx, initialOffset)
	end := core.NewSignal(cx, initialEnd)
	loadOlder := func() {
		to := head.Get()
		if to == 0 {
			return
		}
		from := max(0, to-pageSize)
		if err := chart.PrependHistory(bars[from:to]); err != nil {
			panic(err)
		}
		head.Set(from)
	}
	nextBar := func() {
		i := end.Get()
		if i == len(bars) {
			return
		}
		if err := chart.UpdateBar(bars[i]); err != nil {
			panic(err)
		}
		end.Set(i + 1)
	}
	if err := chart.SetData(bars[initialOffset:initialEnd]); err != nil {
		panic(err)
	}
	return core.Scroll{
		Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: core.RGBA(0x0b111a, 1)},
		Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pct(100), Padding: core.All(14), Gap: 8}, Children: []core.Node{
				core.Text{Content: "KLineChart for NSGo", Style: core.Style{FontSize: 21, FontWeight: 600, Color: core.RGBA(0xe8effc, 1)}},
				core.Text{Content: "Simulated daily data · Hover for OHLCV · Drag to browse · Wheel to zoom", Style: core.Style{FontSize: 13, Color: core.RGBA(0xa5b3c8, 1)}},
				chart.View(),
				core.View{Style: core.Style{Direction: core.Row, Gap: 8, Wrap: core.Wrap}, Children: []core.Node{
					ui.Button{Text: "Older", TestID: "older", OnPress: func() { chart.PanBars(-15) }},
					ui.Button{Text: "Load history", TestID: "history", OnPress: loadOlder,
						Disabled: func() bool { return head.Get() == 0 }},
					ui.Button{Text: "Next live bar", TestID: "live", OnPress: nextBar,
						Disabled: func() bool { return end.Get() == len(bars) }},
					ui.Button{Text: "Zoom in", TestID: "zoom-in", OnPress: func() { r := chart.VisibleRange(); chart.ZoomAt((r.To-r.From)*3/4, 1) }},
					ui.Button{Text: "Latest", TestID: "latest", OnPress: chart.ScrollToLatest},
					core.Text{TestID: "visible", ContentFunc: func() string {
						if chart.FollowingLatest() {
							return "Latest data"
						}
						return "History"
					}, Style: core.Style{Color: core.RGBA(0xa5b3c8, 1)}},
				}},
			}},
		},
	}
}

func sampleBars() []klinechart.Bar {
	const count = 205
	out := make([]klinechart.Bar, count)
	start := time.Date(2026, time.January, 5, 0, 0, 0, 0, time.UTC)
	close := 104.0
	for i := range out {
		f := float64(i)
		open := close + math.Sin(f*2.23)*1.4
		close = open + math.Sin(f*.285)*2.7 + math.Cos(f*1.7)*1.9 + 0.20
		if i > 0 {
			start = start.AddDate(0, 0, 1)
			for start.Weekday() == time.Saturday || start.Weekday() == time.Sunday {
				start = start.AddDate(0, 0, 1)
			}
		}
		out[i] = klinechart.Bar{Timestamp: start.UnixMilli(),
			Open: open, High: max(open, close) + .8 + math.Abs(math.Sin(f*1.3)),
			Low: min(open, close) - .8 - math.Abs(math.Cos(f*.9)), Close: close,
			Volume: 85000 + 28000*math.Abs(close-open) + 50000*math.Abs(math.Sin(f*.81))}
	}
	return out
}

```

## File: examples/basic/nsgo.yaml
```yaml
name: KLineChart NSGo
id: dev.klinechart.nsgo.example
version: 0.1.0

dev:
  target: native

```

## File: examples/workstation/chrome.go
```go
package main

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/nsgo/core"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

type btnVariant uint8

const (
	btnGhost btnVariant = iota
	btnSegment
	btnCard
)

type btnOpts struct {
	id         string
	label      string
	labelFunc  func() string
	icon       string
	w, h       float64
	variant    btnVariant
	active     func() bool
	disabled   func() bool
	onClick    func()
	onHover    func(bool)
	skin       skinSpec
	fontSize   core.Points
	railAccent bool
}

type quoteSnap struct {
	bar       chart.Bar
	prevClose float64
	hasPrev   bool
	valid     bool
}

// roundRectPath approximates a smooth rounded rectangle using only MoveTo/LineTo.
func roundRectPath(d *core.Drawing, x, y, w, h, r float64) {
	if w <= 0 || h <= 0 {
		return
	}
	r = min(r, min(w/2, h/2))
	d.BeginPath()
	if r <= 0.5 {
		d.Rect(float32(x), float32(y), float32(w), float32(h))
		return
	}
	const steps = 4
	corners := [4]struct{ cx, cy, a0 float64 }{
		{x + w - r, y + r, -math.Pi / 2},
		{x + w - r, y + h - r, 0},
		{x + r, y + h - r, math.Pi / 2},
		{x + r, y + r, math.Pi},
	}
	first := true
	for _, c := range corners {
		for s := 0; s <= steps; s++ {
			a := c.a0 + (math.Pi/2)*float64(s)/steps
			px := float32(c.cx + r*math.Cos(a))
			py := float32(c.cy + r*math.Sin(a))
			if first {
				d.MoveTo(px, py)
				first = false
			} else {
				d.LineTo(px, py)
			}
		}
	}
	d.LineTo(float32(x+w-r), float32(y))
}

func fillRoundRect(d *core.Drawing, x, y, w, h, r float64, fill core.Color) {
	roundRectPath(d, x, y, w, h, r)
	d.SetFillColor(fill).Fill()
}

func strokeRoundRect(d *core.Drawing, x, y, w, h, r float64, stroke core.Color) {
	roundRectPath(d, x, y, w, h, r)
	d.SetStrokeColor(stroke).SetLineWidth(1).Stroke()
}

// drawBrandLogo paints the KLineChart-nsgo miniature candlestick emblem.
func drawBrandLogo(d *core.Drawing, x, y, size float64) {
	r := size * 0.24
	fillRoundRect(d, x, y, size, size, r, rgb(0x101a2e))
	strokeRoundRect(d, x+0.5, y+0.5, size-1, size-1, r, rgb(0x476496))

	u := size / 24.0
	// Left teal candle
	d.SetFillColor(rgb(0x26a69a))
	d.FillRect(float32(x+6.0*u), float32(y+8.2*u), float32(1.2*u), float32(10.0*u))
	d.FillRect(float32(x+4.8*u), float32(y+11.2*u), float32(3.6*u), float32(4.8*u))
	// Middle coral candle
	d.SetFillColor(rgb(0xef5350))
	d.FillRect(float32(x+11.4*u), float32(y+6.2*u), float32(1.2*u), float32(10.6*u))
	d.FillRect(float32(x+10.2*u), float32(y+8.8*u), float32(3.6*u), float32(5.4*u))
	// Right breakout candle
	d.SetFillColor(rgb(0xf47578))
	d.FillRect(float32(x+16.8*u), float32(y+4.4*u), float32(1.2*u), float32(9.8*u))
	d.FillRect(float32(x+15.6*u), float32(y+6.2*u), float32(3.6*u), float32(5.4*u))
	// Golden rising trend curve
	d.SetStrokeColor(rgb(0xf4bb67)).SetLineWidth(float32(max(1.2, 1.5*u))).BeginPath().
		MoveTo(float32(x+4.2*u), float32(y+17.6*u)).
		LineTo(float32(x+11.8*u), float32(y+13.4*u)).
		LineTo(float32(x+19.4*u), float32(y+6.0*u)).
		Stroke()
}

func flatButton(cx *core.Scope, o btnOpts) core.Node {
	hovered := core.NewSignal(cx, false)
	if o.h <= 0 {
		o.h = 26
	}
	if o.fontSize <= 0 {
		o.fontSize = 11
	}
	isDisabled := func() bool {
		return o.disabled != nil && o.disabled()
	}
	isActive := func() bool {
		return o.active != nil && o.active()
	}

	return core.View{
		TestID: o.id,
		Style: core.Style{
			Width:  core.Pt(core.Points(o.w)),
			Height: core.Pt(core.Points(o.h)),
		},
		OnMouseMove: func(core.MouseEvent) {
			if !isDisabled() {
				if !hovered.Get() {
					hovered.Set(true)
					if o.onHover != nil {
						o.onHover(true)
					}
				}
			}
		},
		OnMouseLeave: func(core.MouseEvent) {
			if hovered.Get() {
				hovered.Set(false)
				if o.onHover != nil {
					o.onHover(false)
				}
			}
		},
		OnPress: func(core.PressEvent) {
			if !isDisabled() && o.onClick != nil {
				o.onClick()
			}
		},
		Children: []core.Node{
			core.Canvas{
				Style: core.Style{
					Width:         core.Pct(100),
					Height:        core.Pct(100),
					PointerEvents: core.PointerEventsNone,
				},
				Draw: func(d *core.Drawing, size core.Size) {
					w, h := float64(size.Width), float64(size.Height)
					if w <= 0 || h <= 0 {
						return
					}
					hov := hovered.Get()
					off := isDisabled()
					act := isActive()
					r := o.skin.radius
					if o.variant == btnSegment {
						r = max(1, r-1)
					}

					var drawBG, drawBorder bool
					var bg, bd, fg core.Color

					switch o.variant {
					case btnGhost:
						fg = o.skin.muted
						if o.icon == "" {
							fg = o.skin.text
						}
						if act {
							drawBG, drawBorder = true, true
							bg, bd, fg = o.skin.btnActiveBG, o.skin.btnActiveBorder, o.skin.btnActiveText
						} else if hov && !off {
							drawBG = true
							bg = o.skin.btnHoverBG
							fg = o.skin.text
						}
					case btnSegment:
						fg = o.skin.muted
						if act {
							drawBG, drawBorder = true, true
							bg, bd, fg = o.skin.btnActiveBG, o.skin.btnActiveBorder, o.skin.btnActiveText
						} else if hov && !off {
							drawBG = true
							bg = o.skin.btnHoverBG
							fg = o.skin.text
						}
					case btnCard:
						drawBG, drawBorder = true, true
						bg, bd, fg = o.skin.btnBG, o.skin.btnBorder, o.skin.text
						if act {
							bg, bd, fg = o.skin.btnActiveBG, o.skin.btnActiveBorder, o.skin.btnActiveText
						} else if hov && !off {
							bg, bd = o.skin.btnHoverBG, o.skin.accent
						}
					}

					if off {
						d.SetAlpha(0.38)
					}
					if drawBG {
						fillRoundRect(d, 0.5, 0.5, w-1, h-1, r, bg)
					}
					if drawBorder {
						strokeRoundRect(d, 0.5, 0.5, w-1, h-1, r, bd)
					}
					if o.railAccent && act {
						d.SetFillColor(o.skin.accent).FillRect(0, 5, 2.5, float32(h-10))
					}

					if o.icon != "" {
						drawToolIcon(d, o.icon, w, h, fg)
						return
					}
					text := o.label
					if o.labelFunc != nil {
						text = o.labelFunc()
					}
					font := core.Font{Size: o.fontSize, Weight: 400}
					if act {
						font.Weight = 600
					}
					d.SetFillColor(fg).
						SetTextBaseline(core.BaselineMiddle).
						SetTextAlign(core.TextAlignCenter).
						FillText(text, float32(w/2), float32(h/2), font)
				},
			},
		},
	}
}

func segmentedTrack(s skinSpec, w, h float64, children []core.Node) core.Node {
	return core.View{
		Style: core.Style{
			Width:  core.Pt(core.Points(w)),
			Height: core.Pt(core.Points(h)),
		},
		Children: []core.Node{
			core.Canvas{
				Style: core.Style{
					Position:      core.Absolute,
					Top:           core.Pt(0),
					Left:          core.Pt(0),
					Width:         core.Pct(100),
					Height:        core.Pct(100),
					PointerEvents: core.PointerEventsNone,
				},
				Draw: func(d *core.Drawing, size core.Size) {
					cw, ch := float64(size.Width), float64(size.Height)
					if cw <= 0 || ch <= 0 {
						return
					}
					fillRoundRect(d, 0.5, 0.5, cw-1, ch-1, s.radius, s.trackBG)
					strokeRoundRect(d, 0.5, 0.5, cw-1, ch-1, s.radius, s.border)
				},
			},
			core.View{
				Style: core.Style{
					Width:     core.Pct(100),
					Height:    core.Pct(100),
					Padding:   core.All(2),
					Direction: core.Row,
					Gap:       2,
				},
				Children: children,
			},
		},
	}
}

func cardBox(s skinSpec, title string, children []core.Node) core.Node {
	content := make([]core.Node, 0, len(children)+2)
	content = append(content,
		core.Text{Content: title, Style: core.Style{FontSize: 11, FontWeight: 600, Color: s.accent}},
		core.Canvas{
			Style: core.Style{Width: core.Pct(100), Height: core.Pt(1), PointerEvents: core.PointerEventsNone},
			Draw: func(d *core.Drawing, size core.Size) {
				d.SetFillColor(s.subtleBorder).FillRect(0, 0, float32(size.Width), 1)
			},
		},
	)
	content = append(content, children...)
	return core.View{
		Style: core.Style{Width: core.Pct(100)},
		Children: []core.Node{
			core.Canvas{
				Style: core.Style{
					Position:      core.Absolute,
					Top:           core.Pt(0),
					Left:          core.Pt(0),
					Width:         core.Pct(100),
					Height:        core.Pct(100),
					PointerEvents: core.PointerEventsNone,
				},
				Draw: func(d *core.Drawing, size core.Size) {
					w, h := float64(size.Width), float64(size.Height)
					if w <= 0 || h <= 0 {
						return
					}
					fillRoundRect(d, 0.5, 0.5, w-1, h-1, s.radius, s.cardBG)
					strokeRoundRect(d, 0.5, 0.5, w-1, h-1, s.radius, s.border)
				},
			},
			core.View{
				Style:    core.Style{Width: core.Pct(100), Padding: core.All(10), Gap: 7},
				Children: content,
			},
		},
	}
}

func floatingDock(s skinSpec, w, h float64, children []core.Node) core.Node {
	return core.View{
		Style: core.Style{
			Width:  core.Pt(core.Points(w)),
			Height: core.Pt(core.Points(h)),
		},
		Children: []core.Node{
			core.Canvas{
				Style: core.Style{
					Position:      core.Absolute,
					Top:           core.Pt(0),
					Left:          core.Pt(0),
					Width:         core.Pct(100),
					Height:        core.Pct(100),
					PointerEvents: core.PointerEventsNone,
				},
				Draw: func(d *core.Drawing, size core.Size) {
					cw, ch := float64(size.Width), float64(size.Height)
					if cw <= 0 || ch <= 0 {
						return
					}
					fillRoundRect(d, 1, 2, cw-2, ch-2, s.radius+2, core.RGBA(0x000000, 0.08))
					fillRoundRect(d, 0.5, 0.5, cw-1, ch-2, s.radius+2, s.cardBG)
					strokeRoundRect(d, 0.5, 0.5, cw-1, ch-2, s.radius+2, s.border)
				},
			},
			core.View{
				Style: core.Style{
					Width:     core.Pct(100),
					Height:    core.Pct(100),
					Padding:   core.All(5),
					Direction: core.Row,
					Gap:       3,
					Wrap:      core.Wrap,
				},
				Children: children,
			},
		},
	}
}

func intervalLabel(iv string) string {
	switch iv {
	case "15m":
		return "15分"
	case "1h":
		return "1时"
	case "4h":
		return "4时"
	case "1d":
		return "日线"
	case "1w":
		return "周线"
	default:
		return iv
	}
}

func symbolHeader(c *chart.Chart, s skinSpec, latest *core.Signal[quoteSnap], w, h float64) core.Node {
	return core.Canvas{
		Style: core.Style{
			Width:         core.Pt(core.Points(w)),
			Height:        core.Pt(core.Points(h)),
			PointerEvents: core.PointerEventsNone,
		},
		Draw: func(d *core.Drawing, size core.Size) {
			cw, ch := float64(size.Width), float64(size.Height)
			if cw <= 0 || ch <= 0 {
				return
			}
			cur, _ := c.CurrentSeries()
			q := latest.Get()
			cy := float32(ch / 2)

			logoSize := min(22.0, ch-4)
			drawBrandLogo(d, 1, (ch-logoSize)/2, logoSize)

			symFont := core.Font{Size: 13, Weight: 600}
			badgeFont := core.Font{Size: 10, Weight: 600}
			priceFont := core.Font{Size: 12, Weight: 600}
			pctFont := core.Font{Size: 11, Weight: 400}

			x := logoSize + 8
			d.SetFillColor(s.text).SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignStart).
				FillText(cur.Symbol, float32(x), cy, symFont)
			x += float64(d.MeasureText(cur.Symbol, symFont)) + 6

			if iv := intervalLabel(cur.Interval); iv != "" {
				bw := float64(d.MeasureText(iv, badgeFont)) + 10
				bh := 18.0
				by := (ch - bh) / 2
				fillRoundRect(d, x, by, bw, bh, max(2, s.radius-2), s.badgeBG)
				d.SetFillColor(s.muted).SetTextAlign(core.TextAlignCenter).
					FillText(iv, float32(x+bw/2), cy, badgeFont)
				x += bw + 7
			}

			if q.valid {
				ink := s.theme.Unchanged
				pctStr := ""
				if q.hasPrev && q.prevClose > 0 {
					pct := 100 * (q.bar.Close - q.prevClose) / q.prevClose
					if !math.IsNaN(pct) && !math.IsInf(pct, 0) {
						if pct > 0 {
							ink = s.theme.Rising
						} else if pct < 0 {
							ink = s.theme.Falling
						}
						pctStr = fmt.Sprintf("%+.2f%%", pct)
					}
				} else if q.bar.Close > q.bar.Open {
					ink = s.theme.Rising
				} else if q.bar.Close < q.bar.Open {
					ink = s.theme.Falling
				}

				pStr := fmt.Sprintf("%.2f", q.bar.Close)
				d.SetFillColor(ink).SetTextAlign(core.TextAlignStart).
					FillText(pStr, float32(x), cy, priceFont)
				x += float64(d.MeasureText(pStr, priceFont)) + 5

				if pctStr != "" && x+float64(d.MeasureText(pctStr, pctFont)) <= cw {
					d.SetFillColor(ink).FillText(pctStr, float32(x), cy, pctFont)
				}
			}
		},
	}
}

func quoteSummaryCard(s skinSpec, latest *core.Signal[quoteSnap], progress func() (loaded, total int)) core.Node {
	return core.Canvas{
		Style: core.Style{
			Width:         core.Pct(100),
			Height:        core.Pt(44),
			PointerEvents: core.PointerEventsNone,
		},
		Draw: func(d *core.Drawing, size core.Size) {
			cw, ch := float64(size.Width), float64(size.Height)
			if cw <= 0 || ch <= 0 {
				return
			}
			q := latest.Get()
			loaded, total := progress()
			ratio := 0.0
			if total > 0 {
				ratio = min(1, max(0, float64(loaded)/float64(total)))
			}

			bigFont := core.Font{Size: 17, Weight: 600}
			subFont := core.Font{Size: 11, Weight: 400}
			d.SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignStart)

			if q.valid {
				ink := s.theme.Unchanged
				pctStr := "—"
				if q.hasPrev && q.prevClose > 0 {
					pct := 100 * (q.bar.Close - q.prevClose) / q.prevClose
					if !math.IsNaN(pct) && !math.IsInf(pct, 0) {
						if pct > 0 {
							ink = s.theme.Rising
						} else if pct < 0 {
							ink = s.theme.Falling
						}
						pctStr = fmt.Sprintf("%+.2f%%", pct)
					}
				}
				pStr := fmt.Sprintf("%.2f", q.bar.Close)
				d.SetFillColor(ink).FillText(pStr, 0, 12, bigFont)
				x := float64(d.MeasureText(pStr, bigFont)) + 8
				d.SetFillColor(ink).FillText(pctStr, float32(x), 13, subFont)
			}

			countStr := fmt.Sprintf("%d / %d 根", loaded, total)
			d.SetFillColor(s.muted).SetTextAlign(core.TextAlignEnd).FillText(countStr, float32(cw), 13, subFont)

			// Progress bar track
			barY := ch - 10
			barH := 5.0
			fillRoundRect(d, 0, barY, cw, barH, 2.5, s.trackBG)
			if ratio > 0 {
				fillRoundRect(d, 0, barY, max(5, cw*ratio), barH, 2.5, s.accent)
			}
		},
	}
}

func ohlcvCanvas(c *chart.Chart, s skinSpec, latest *core.Signal[quoteSnap], w, h float64, alignRight bool) core.Node {
	return core.Canvas{
		Style: core.Style{
			Width:         core.Pt(core.Points(w)),
			Height:        core.Pt(core.Points(h)),
			PointerEvents: core.PointerEventsNone,
		},
		Draw: func(d *core.Drawing, size core.Size) {
			cw, ch := float64(size.Width), float64(size.Height)
			if cw <= 0 || ch <= 0 {
				return
			}
			var bar chart.Bar
			var ok bool
			if hState, hovered := c.Crosshair(); hovered {
				bar, ok = hState.Bar, true
			} else if q := latest.Get(); q.valid {
				bar, ok = q.bar, true
			}
			if !ok {
				return
			}

			valColor := s.theme.Unchanged
			if bar.Close > bar.Open {
				valColor = s.theme.Rising
			} else if bar.Close < bar.Open {
				valColor = s.theme.Falling
			}

			parts := [5]struct {
				k, v string
				col  core.Color
			}{
				{"开 ", fmt.Sprintf("%.2f", bar.Open), s.text},
				{"高 ", fmt.Sprintf("%.2f", bar.High), s.text},
				{"低 ", fmt.Sprintf("%.2f", bar.Low), s.text},
				{"收 ", fmt.Sprintf("%.2f", bar.Close), valColor},
				{"量 ", formatVol(bar.Volume), s.muted},
			}
			font := core.Font{Size: 11, Weight: 400}
			total := 0.0
			for i, p := range parts {
				total += float64(d.MeasureText(p.k, font)) + float64(d.MeasureText(p.v, font))
				if i < len(parts)-1 {
					total += 10
				}
			}
			x := 0.0
			if alignRight {
				x = max(0, cw-total)
			}
			cy := float32(ch / 2)
			d.SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignStart)
			for i, p := range parts {
				d.SetFillColor(s.muted).FillText(p.k, float32(x), cy, font)
				x += float64(d.MeasureText(p.k, font))
				d.SetFillColor(p.col).FillText(p.v, float32(x), cy, font)
				x += float64(d.MeasureText(p.v, font))
				if i < len(parts)-1 {
					x += 10
				}
			}
		},
	}
}

func formatVol(v float64) string {
	switch {
	case v >= 1e9:
		return fmt.Sprintf("%.1fB", v/1e9)
	case v >= 1e6:
		return fmt.Sprintf("%.1fM", v/1e6)
	case v >= 1e3:
		return fmt.Sprintf("%.1fK", v/1e3)
	default:
		return fmt.Sprintf("%.0f", v)
	}
}

func inlineLabel(w, h float64, font core.Font, color core.Color, align core.TextAlign, read func() string) core.Node {
	return core.Canvas{
		Style: core.Style{
			Width:         core.Pt(core.Points(w)),
			Height:        core.Pt(core.Points(h)),
			PointerEvents: core.PointerEventsNone,
		},
		Draw: func(d *core.Drawing, size core.Size) {
			cw, ch := float64(size.Width), float64(size.Height)
			if cw <= 0 || ch <= 0 {
				return
			}
			x := float32(0)
			switch align {
			case core.TextAlignCenter:
				x = float32(cw / 2)
			case core.TextAlignEnd:
				x = float32(cw)
			}
			d.SetFillColor(color).
				SetTextBaseline(core.BaselineMiddle).
				SetTextAlign(align).
				FillText(read(), x, float32(ch/2), font)
		},
	}
}

func toolbarSep(h float64, color core.Color) core.Node {
	return core.Canvas{
		Style: core.Style{
			Width:         core.Pt(9),
			Height:        core.Pt(core.Points(h)),
			PointerEvents: core.PointerEventsNone,
		},
		Draw: func(d *core.Drawing, size core.Size) {
			cx := float32(size.Width) / 2
			d.SetStrokeColor(color).SetLineWidth(1).BeginPath().
				MoveTo(cx, 6).LineTo(cx, float32(size.Height)-6).Stroke()
		},
	}
}

func drawToolIcon(d *core.Drawing, name string, w, h float64, color core.Color) {
	cx, cy := float32(w/2), float32(h/2)
	d.SetStrokeColor(color).SetFillColor(color).SetLineWidth(1.3)

	dot := func(x, y float32) { d.FillRect(x-1.6, y-1.6, 3.2, 3.2) }
	seg := func(x1, y1, x2, y2 float32) {
		d.BeginPath().MoveTo(x1, y1).LineTo(x2, y2).Stroke()
	}

	switch name {
	case "horizontal":
		seg(cx-8, cy, cx+8, cy)
		dot(cx, cy)
	case "trend":
		seg(cx-7, cy+6, cx+7, cy-6)
		dot(cx-7, cy+6)
		dot(cx+7, cy-6)
	case "vertical":
		seg(cx, cy-8, cx, cy+8)
		dot(cx, cy)
	case "rect":
		d.BeginPath().Rect(cx-7, cy-5.5, 14, 11).Stroke()
		dot(cx-7, cy-5.5)
		dot(cx+7, cy+5.5)
	case "fib":
		seg(cx-7.5, cy-6.5, cx+7.5, cy-6.5)
		seg(cx-7.5, cy-2, cx+7.5, cy-2)
		seg(cx-7.5, cy+2.5, cx+7.5, cy+2.5)
		seg(cx-7.5, cy+6.5, cx+7.5, cy+6.5)
	case "ray":
		seg(cx-7, cy+6, cx+8, cy-6.5)
		dot(cx-7, cy+6)
	case "straight":
		seg(cx-8.5, cy+7, cx+8.5, cy-7)
		dot(cx-3.5, cy+2.8)
		dot(cx+3.5, cy-2.8)
	case "delete":
		seg(cx-6.5, cy-4.5, cx+6.5, cy-4.5)
		seg(cx-2.5, cy-6.8, cx+2.5, cy-6.8)
		d.BeginPath().Rect(cx-4.8, cy-4.5, 9.6, 11.5).Stroke()
		seg(cx-1.8, cy-1.5, cx-1.8, cy+4.2)
		seg(cx+1.8, cy-1.5, cx+1.8, cy+4.2)
	}
}

```

## File: examples/workstation/csv.go
```go
package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	chart "github.com/shenjing023/KLineChart-nsgo"
)

func loadCSV(src io.Reader) ([]chart.Bar, error) {
	r := csv.NewReader(src)
	r.FieldsPerRecord = 6
	header, err := r.Read()
	if err != nil {
		return nil, err
	}
	for i, name := range []string{"timestamp", "open", "high", "low", "close", "volume"} {
		if strings.ToLower(strings.TrimSpace(header[i])) != name {
			return nil, fmt.Errorf("unexpected CSV column %d (expected %s)", i+1, name)
		}
	}
	out := make([]chart.Bar, 0, 1024)
	for row := 2; ; row++ {
		record, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		ts, err := strconv.ParseInt(strings.TrimSpace(record[0]), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("row %d timestamp: %w", row, err)
		}
		v := [5]float64{}
		for i := range v {
			v[i], err = strconv.ParseFloat(strings.TrimSpace(record[i+1]), 64)
			if err != nil {
				return nil, fmt.Errorf("row %d column %d: %w", row, i+2, err)
			}
		}
		out = append(out, chart.Bar{Timestamp: ts, Open: v[0], High: v[1], Low: v[2], Close: v[3], Volume: v[4]})
	}
	if len(out) == 0 {
		return nil, errors.New("CSV contains no bars")
	}
	return out, chart.ValidateData(out)
}

```

## File: examples/workstation/drawings.go
```go
package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	chart "github.com/shenjing023/KLineChart-nsgo"
)

var demoDataID = chart.Series{Symbol: "DEMO", Interval: "1d"}

func readDrawings(path string) (chart.DrawingDocument, error) {
	var doc chart.DrawingDocument
	f, err := os.Open(path)
	if err != nil {
		return doc, err
	}
	defer f.Close()
	const maxFile int64 = 512 * 1024
	raw, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return doc, err
	}
	if int64(len(raw)) > maxFile {
		return doc, errors.New("drawing document exceeds 512 KiB")
	}
	err = json.Unmarshal(raw, &doc)
	return doc, err
}

func writeDrawings(path string, doc chart.DrawingDocument) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".kline-drawings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	encoder := json.NewEncoder(f)
	encoder.SetIndent("", "  ")
	err = encoder.Encode(doc)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

```

## File: examples/workstation/live_test.go
```go
package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	chart "github.com/shenjing023/KLineChart-nsgo"
)

func TestExternalCSVFeed(t *testing.T) {
	for _, tc := range []struct {
		rows    string
		wantN   int
		wantErr bool
	}{
		{"timestamp,open,high,low,close,volume\n10,1,2,1,2,123\n10,1,3,1,3,200\n20,3,4,2,2,10\n", 3, false},
		{"10,1,2,1,2,123\n5,1,2,1,2,123\n20,1,2,1,2,123", 1, true},
		{"bad,1,2,1,2,123", 0, true}, {"1,2,3", 0, true}, {"1,1,2,1,2,NaN", 0, true},
	} {
		n := 0
		var last int64
		var failed bool
		streamBars(context.Background(), io.NopCloser(strings.NewReader(tc.rows)), func(f func()) { f() }, func(b chart.Bar) error {
			if e := chart.ValidateData([]chart.Bar{b}); e != nil {
				return e
			}
			if b.Timestamp < last {
				return fmt.Errorf("out of order")
			}
			last = b.Timestamp
			return nil
		}, func(count int, _ int64, err error) { n = count; failed = err != nil })
		if n != tc.wantN || failed != tc.wantErr {
			t.Fatalf("got %v,%v want %+v", n, failed, tc)
		}
	}
}
func TestBlockedReaderStopsOnWindowClose(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		streamBars(ctx, r, func(f func()) { f() }, func(chart.Bar) error { return nil }, func(int, int64, error) {})
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("reader leaked")
	}
}

```

## File: examples/workstation/live.go
```go
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	chart "github.com/shenjing023/KLineChart-nsgo"
)

// Input is deliberately a small fixed six-column protocol: no network access,
// account or market-data provider is implied. One posted operation is in flight.
func streamBars(ctx context.Context, r io.ReadCloser, post func(func()), accept func(chart.Bar) error, report func(int, int64, error)) {
	stop := context.AfterFunc(ctx, func() { _ = r.Close() })
	defer stop()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024), 65536)
	count, line := 0, 0
	var last int64
	for sc.Scan() {
		line++
		if ctx.Err() != nil {
			return
		}
		row := strings.TrimSpace(sc.Text())
		if row == "" {
			continue
		}
		fields := strings.Split(row, ",")
		if line == 1 && strings.ToLower(row) == "timestamp,open,high,low,close,volume" {
			continue
		}
		var b chart.Bar
		var err error
		if len(fields) != 6 {
			err = errors.New("expected six OHLCV columns")
		} else {
			b.Timestamp, err = strconv.ParseInt(strings.TrimSpace(fields[0]), 10, 64)
			vals := []*float64{&b.Open, &b.High, &b.Low, &b.Close, &b.Volume}
			for k, dst := range vals {
				if err != nil {
					break
				}
				*dst, err = strconv.ParseFloat(strings.TrimSpace(fields[k+1]), 64)
			}
		}
		done := make(chan error, 1)
		// err and b remain immutable in this goroutine until the posted work completes.
		post(func() {
			e := err
			if e == nil {
				e = accept(b)
			}
			if e != nil {
				report(count, last, fmt.Errorf("feed row %d: %w", line, e))
			} else {
				report(count+1, b.Timestamp, nil)
			}
			done <- e
		})
		select {
		case <-ctx.Done():
			return
		case e := <-done:
			if e != nil {
				return
			}
		}
		count++
		last = b.Timestamp
	}
	if e := sc.Err(); e != nil && ctx.Err() == nil {
		post(func() { report(count, last, fmt.Errorf("feed input: %w", e)) })
	}
}

```

## File: examples/workstation/main_test.go
```go
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

func TestCSVValidatesHistoryAndFutureBatches(t *testing.T) {
	const header = "timestamp,open,high,low,close,volume\n"
	const rows = "10,3,6,2,4,0\n18,5,8,3,7,1000\n"
	data, err := loadCSV(strings.NewReader(header + rows))
	if err != nil || len(data) != 2 || data[1].Timestamp != 18 {
		t.Fatalf("CSV: %v %v", data, err)
	}
	for _, bad := range []string{"18,5,8,3,7,1000\n", "19,5,8,3,7,NaN\n", "19,5,1,3,7,5\n"} {
		if _, err := loadCSV(strings.NewReader(header + rows + bad)); err == nil {
			t.Errorf("accepts %s", bad)
		}
	}
}

func TestPublicHostWorkflowAndFileReload(t *testing.T) {
	target := filepath.Join(t.TempDir(), "drawings.json")
	bars := demoBars()
	root := func(cx *core.Scope) core.Node { return workstation(cx, bars, demoDataID, target) }
	app := nsgotest.Start(t, root, nsgotest.Size(1190, 760))
	app.Find("id:work-chart-plot")
	app.Press("id:horizontal")
	app.PressAt("id:work-chart", core.Point{X: 350, Y: 175})
	app.Find("text:画线 1 · 已选 drawing-1")
	app.Press("id:save")
	stored, err := readDrawings(target)
	if err != nil || stored.Version != 1 || len(stored.Drawings) != 1 || stored.Drawings[0].Kind != chart.HorizontalLine {
		t.Fatalf("persistence: %#v %v", stored, err)
	}
	app.Press("id:delete")
	app.Find("text:画线 0 · 已选 ")
	app.Press("id:restore")
	app.Find("text:画线 1 · 已选 ")
	app.Press("id:older")
	app.Press("id:history")
	app.Press("id:live")
	app.Press("id:latest")
	app.Press("id:theme")
	other := nsgotest.Start(t, root, nsgotest.Size(1190, 760))
	other.Find("text:画线 1 · 已选 ")
	tooLong := filepath.Join(t.TempDir(), "oversized.json")
	if err := os.WriteFile(tooLong, make([]byte, 512*1024+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readDrawings(tooLong); err == nil {
		t.Fatal("loaded an oversized file")
	}
}

func TestHostReplayAdvancesWithinEngineScope(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node { return Workstation(cx, demoBars()) }, nsgotest.Size(1190, 760))
	state := func() string { return app.Find("id:work-state").Text }
	before := state()
	app.Press("id:replay")
	app.Advance(350 * time.Millisecond)
	after := state()
	if after == before || !strings.Contains(after, "已接收新 K 线") {
		t.Fatalf("replay: %q -> %q", before, after)
	}
	app.Press("id:replay")
	app.Advance(500 * time.Millisecond)
	final := state()
	if !strings.Contains(final, "回放已暂停") || strings.SplitN(final, " · ", 3)[1] != strings.SplitN(after, " · ", 3)[1] {
		t.Fatalf("replay pause: %q -> %q", after, final)
	}
}

func TestIndicatorSelectorMatchesLaunchOptionsIncludingWilder(t *testing.T) {
	for _, start := range []string{"", "RSI-WILDER"} {
		t.Run(start, func(t *testing.T) {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return makeWorkstation(cx, demoBars(), demoDataID, "", hostOptions{indicator: start})
			}, nsgotest.Size(1210, 870))
			want := []string{"RSI", "RSI-WILDER", "KDJ", "EMA", "BOLL", ""}
			if start == "RSI-WILDER" {
				want = append(want[2:], want[:2]...)
			}
			for _, id := range want {
				app.Press("id:indicator-select")
				label := "附图指标: " + id
				if id == "" {
					label = "已关闭附图指标"
				}
				if state := app.Find("id:work-state").Text; !strings.HasSuffix(state, label) {
					t.Fatalf("expected %q, got %q", label, state)
				}
			}
		})
	}
}

```

## File: examples/workstation/main.go
```go
// The workstation is a host app using only KLineChart's public API.
package main

import (
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

// The launch option and on-chart selector use the same indicator order.
var extraIndicators = [...]string{"", "RSI", "RSI-WILDER", "KDJ", "EMA", "BOLL"}

type tfSpec struct {
	id, label string
	w         float64
}

var allTimeframes = [...]tfSpec{
	{"15m", "15分", 34},
	{"1h", "1时", 30},
	{"4h", "4时", 30},
	{"1d", "日线", 34},
	{"1w", "周线", 34},
}

var compactTimeframes = [...]tfSpec{
	{"15m", "15分", 34},
	{"1h", "1时", 30},
	{"1d", "日线", 34},
	{"1w", "周线", 34},
}

const (
	appWindowTitle = "KLineChart-nsgo"
	defaultWindowW = 1190
	defaultWindowH = 760
)

func main() {
	input := flag.String("csv", "", "CSV 行情路径: timestamp,open,high,low,close,volume (Unix 毫秒)")
	drawingFile := flag.String("drawings", "", "可选画线持久化 JSON 文件路径")
	symbol := flag.String("symbol", "", "可选 CSV 品种代码（默认取文件名）")
	interval := flag.String("interval", "source", "可选 CSV 周期元信息")
	live := flag.Bool("live-stdin", false, "先加载完整 CSV 历史，再从标准输入逐行接收实时 OHLCV")
	styles := flag.String("style", "candle", "主图形态: candle, hollow, ohlc, line 或 area")
	extra := flag.String("indicator", "", "可选附图指标: "+strings.Join(extraIndicators[1:], ", "))
	skinFlag := flag.String("skin", string(skinObsidian), "界面皮肤: obsidian, paper, studio 或 terminal")
	flag.Parse()

	sty := chart.PriceStyle(strings.ToLower(*styles))
	if !sty.Valid() {
		fmt.Fprintln(os.Stderr, "未知的 -style 参数:", *styles)
		os.Exit(2)
	}
	ind := strings.ToUpper(strings.TrimSpace(*extra))
	if !slices.Contains(extraIndicators[:], ind) {
		fmt.Fprintln(os.Stderr, "未知的 -indicator 参数:", *extra)
		os.Exit(2)
	}
	sk, ok := parseSkinID(*skinFlag)
	if !ok {
		fmt.Fprintln(os.Stderr, "未知的 -skin 参数:", *skinFlag)
		os.Exit(2)
	}
	if *live && *input == "" {
		fmt.Fprintln(os.Stderr, "-live-stdin 需要配合 -csv history.csv 使用")
		os.Exit(2)
	}
	var feed io.ReadCloser
	if *live {
		feed = os.Stdin
	}
	bars := demoBars()
	external := false
	if *input != "" {
		external = true
		f, err := os.Open(*input)
		if err == nil {
			bars, err = loadCSV(f)
			_ = f.Close()
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	data := demoDataID
	if *input != "" {
		if *symbol == "" {
			*symbol = filepath.Base(*input)
		}
		data = chart.Series{Symbol: *symbol, Interval: *interval}
	}
	applyWindowBranding(appWindowTitle)
	nsgo.Run(func(cx *core.Scope) core.Node {
		return makeWorkstation(cx, bars, data, *drawingFile, hostOptions{
			feed: feed, style: sty, indicator: ind, skin: sk, externalData: external,
		})
	}, nsgo.WindowSize(defaultWindowW, defaultWindowH))
}

func Workstation(cx *core.Scope, bars []chart.Bar) core.Node {
	return workstation(cx, bars, demoDataID, "")
}

func workstation(cx *core.Scope, bars []chart.Bar, meta chart.Series, drawingPath string) core.Node {
	return makeWorkstation(cx, bars, meta, drawingPath, hostOptions{})
}

type hostOptions struct {
	feed         io.ReadCloser
	style        chart.PriceStyle
	indicator    string
	skin         skinID
	externalData bool
}

func makeWorkstation(cx *core.Scope, bars []chart.Bar, meta chart.Series, drawingPath string, o hostOptions) core.Node {
	initialSkin := o.skin
	if initialSkin == "" {
		initialSkin = skinObsidian
	}
	initSpec := lookupSkin(initialSkin)
	initTheme := initSpec.theme
	initLayout := computeLayout(initialSkin, defaultWindowW, defaultWindowH, true)

	c := chart.New(cx, chart.Options{
		Height: core.Points(initLayout.chart.h),
		TestID: "work-chart",
		Theme:  &initTheme,
	})
	c.SetRightOffsetBars(8)
	c.SetCursorAxisBadgesVisible(true)
	c.SetLastPriceLineVisible(true)
	c.SetPaneLegendsVisible(true)
	if o.style != "" {
		_ = c.SetPriceStyle(o.style)
	}

	status := core.NewSignal(cx, "就绪")
	hoverHint := core.NewSignal(cx, "")
	skinSig := core.NewSignal(cx, initialSkin)
	inspectorOpen := core.NewSignal(cx, true)
	maVisible := core.NewSignal(cx, c.DefaultAveragesVisible())
	vwapVisible := core.NewSignal(cx, c.AveragePriceLineVisible())
	extraInd := core.NewSignal(cx, o.indicator)
	replaying := core.NewSignal(cx, false)
	activeTool := core.NewSignal(cx, chart.DrawingKind(""))
	timeframeSig := core.NewSignal(cx, meta.Interval)
	armedCount := 0
	latestQuote := core.NewSignal(cx, quoteSnap{})
	winSize := core.NewSignal(cx, core.Size{Width: defaultWindowW, Height: defaultWindowH})
	lastSize := core.Size{Width: defaultWindowW, Height: defaultWindowH}

	notify := func(message string, err error) {
		if err != nil {
			status.Set("错误: " + err.Error())
			return
		}
		status.Set(message)
	}
	setup := func(err error) {
		if err != nil {
			panic(err)
		}
	}

	setup(c.AddPane(chart.PaneOptions{ID: "macd", Label: "MACD 12 / 26 / 9"}))
	setup(c.AddIndicator("macd-default", "MACD", "macd"))
	setup(c.AddPane(chart.PaneOptions{ID: "trend", Label: "自定义指标 · 7周期高低中轨", Weight: .8}))
	setup(c.RegisterIndicator("MID7", chart.IndicatorDefinition{
		Name: "7周期高低中轨", Lookback: 7,
		Plots: []chart.IndicatorPlot{{Name: "MID7", Kind: chart.PlotLine, Color: core.RGBA(0xe5a451, 1)}},
		Calculate: func(in chart.IndicatorInput, values, _ []float64) {
			if in.Len() < 7 {
				return
			}
			hi, lo := in.Bar(0).High, in.Bar(0).Low
			for i := 1; i < in.Len(); i++ {
				b := in.Bar(i)
				hi = max(hi, b.High)
				lo = min(lo, b.Low)
			}
			values[0] = (hi + lo) * .5
		},
	}))
	setup(c.AddIndicator("midpoint-host", "MID7", "trend"))

	curBars := bars
	head, end := len(curBars)/4, max(1, len(curBars)*4/5)
	end = min(end, len(curBars))
	if o.indicator != "" {
		setup(c.AddPane(chart.PaneOptions{ID: "extra", Label: "附图指标"}))
		setup(c.AddIndicator("extra", o.indicator, "extra"))
	}
	if o.feed != nil {
		head, end = 0, len(curBars)
	}
	initialSlice := curBars[head:end]
	epoch, err := c.SetSeries(meta, initialSlice)
	if err != nil {
		return core.Text{Content: "无法加载行情数据: " + err.Error()}
	}
	syncLatestFromSlice := func(sl []chart.Bar) {
		if len(sl) == 0 {
			latestQuote.Set(quoteSnap{})
			return
		}
		q := quoteSnap{bar: sl[len(sl)-1], valid: true}
		if len(sl) > 1 {
			q.prevClose = sl[len(sl)-2].Close
			q.hasPrev = true
		}
		latestQuote.Set(q)
	}
	syncLatestFromSlice(initialSlice)
	loadedCount := core.NewSignal(cx, len(initialSlice))
	totalCount := core.NewSignal(cx, len(curBars))

	pushQuote := func(b chart.Bar) {
		cur := latestQuote.Get()
		if !cur.valid {
			latestQuote.Set(quoteSnap{bar: b, valid: true})
			return
		}
		if b.Timestamp == cur.bar.Timestamp {
			cur.bar = b
			latestQuote.Set(cur)
			return
		}
		latestQuote.Set(quoteSnap{bar: b, prevClose: cur.bar.Close, hasPrev: true, valid: true})
	}

	if o.feed != nil {
		ctx := cx.Context()
		go streamBars(ctx, o.feed, cx.Post, func(b chart.Bar) error {
			if err := c.UpdateSeries(epoch, b); err != nil {
				return err
			}
			pushQuote(b)
			return nil
		}, func(n int, last int64, err error) {
			if err != nil {
				notify("", err)
				return
			}
			loadedCount.Set(len(curBars) + n)
			totalCount.Set(len(curBars) + n)
			status.Set(fmt.Sprintf("已接收实时流 %d 条 · 最新时间戳 %d", n, last))
		})
	}

	var saved chart.DrawingDocument
	var savedOK bool
	if drawingPath != "" {
		doc, err := readDrawings(drawingPath)
		if err == nil {
			if err = c.RestoreDrawings(doc); err == nil {
				saved, savedOK = doc, true
			}
		}
		if err != nil && !os.IsNotExist(err) {
			notify("", err)
		}
	}

	var stopReplay func() bool
	stopActiveReplay := func() {
		if stopReplay != nil {
			stopReplay()
			stopReplay = nil
			replaying.Set(false)
		}
	}

	historyProvider := func(req chart.HistoryRequest) {
		if req.Generation != epoch || head >= end || curBars[head].Timestamp != req.EarliestTime {
			c.FailHistory(req.RequestID)
			return
		}
		if head == 0 {
			if err := c.ApplyHistoryPage(req.RequestID, nil, false); err != nil {
				notify("", err)
			} else {
				status.Set("没有更早的历史数据")
			}
			return
		}
		next := max(0, head-48)
		if err := c.ApplyHistoryPage(req.RequestID, curBars[next:head], next > 0); err != nil {
			notify("", err)
			return
		}
		head = next
		loadedCount.Set(end - head)
		status.Set("已加载历史数据")
	}
	if o.feed == nil {
		trigger := 30
		if o.externalData {
			trigger = 0
		} // CSV browsing stays manual.
		c.SetHistoryHandler(trigger, historyProvider)
	}
	load := func() {
		if head == 0 {
			status.Set("没有更早的历史数据")
			return
		}
		c.RequestHistory()
	}
	update := func() {
		if end >= len(curBars) {
			status.Set("回放已完成")
			return
		}
		nextBar := curBars[end]
		if err := c.UpdateSeries(epoch, nextBar); err != nil {
			notify("", err)
			return
		}
		pushQuote(nextBar)
		end++
		loadedCount.Set(end - head)
		status.Set("已接收新 K 线")
	}
	var replay func()
	replay = func() {
		if end >= len(curBars) {
			stopReplay = nil
			replaying.Set(false)
			status.Set("回放已完成")
			return
		}
		update()
		stopReplay = cx.AfterFunc(100*time.Millisecond, replay)
	}
	toggleReplay := func() {
		if stopReplay != nil {
			stopActiveReplay()
			status.Set("回放已暂停")
			return
		}
		replaying.Set(true)
		stopReplay = cx.AfterFunc(100*time.Millisecond, replay)
	}
	zoomBy := func(ratio float64) {
		r := c.VisibleRange()
		span := max(10, r.To-r.From)
		nextSpan := max(10, min(500, int(math.Round(float64(span)*ratio))))
		if nextSpan == span {
			if ratio < 1 {
				nextSpan = max(10, span-4)
			} else {
				nextSpan = min(500, span+4)
			}
		}
		if c.FollowingLatest() {
			// The toolbar expresses zoom in real bars; ZoomAt uses slots.
			nextSpan += int(math.Ceil(c.RightOffsetBars()))
		}
		c.ZoomAt(nextSpan, 1)
	}
	switchTimeframe := func(tf string) {
		if o.externalData || o.feed != nil || timeframeSig.Get() == tf {
			return
		}
		stopActiveReplay()
		nextBars := demoBarsFor(tf)
		nextHead, nextEnd := len(nextBars)/4, max(1, len(nextBars)*4/5)
		nextEnd = min(nextEnd, len(nextBars))
		nextMeta := chart.Series{Symbol: meta.Symbol, Interval: tf}
		newEpoch, err := c.SetSeries(nextMeta, nextBars[nextHead:nextEnd])
		if err != nil {
			notify("", err)
			return
		}
		cx.Batch(func() {
			curBars = nextBars
			head, end = nextHead, nextEnd
			epoch = newEpoch
			meta = nextMeta
			activeTool.Set("")
			timeframeSig.Set(tf)
			syncLatestFromSlice(curBars[head:end])
			loadedCount.Set(end - head)
			totalCount.Set(len(curBars))
			status.Set("周期: " + intervalLabel(tf))
		})
	}
	setExtraIndicator := func(next string) {
		cur := extraInd.Get()
		if cur == next {
			return
		}
		if cur != "" {
			c.RemoveIndicator("extra")
		}
		if next != "" {
			present := false
			for _, p := range c.Panes() {
				if p.ID == "extra" {
					present = true
				}
			}
			if !present {
				if e := c.AddPane(chart.PaneOptions{ID: "extra", Label: "附图指标"}); e != nil {
					notify("", e)
					return
				}
			}
			if e := c.AddIndicator("extra", next, "extra"); e != nil {
				notify("", e)
				return
			}
		} else {
			_ = c.RemovePane("extra")
		}
		extraInd.Set(next)
		if next == "" {
			status.Set("已关闭附图指标")
		} else {
			status.Set("附图指标: " + next)
		}
	}
	cycleIndicator := func() {
		cur := extraInd.Get()
		idx := max(0, slices.Index(extraIndicators[:], cur))
		next := extraIndicators[(idx+1)%len(extraIndicators)]
		setExtraIndicator(next)
	}
	styleNameZH := func(s chart.PriceStyle) string {
		switch s {
		case chart.PriceHollow:
			return "空心"
		case chart.PriceOHLC:
			return "OHLC"
		case chart.PriceLine:
			return "折线"
		case chart.PriceArea:
			return "分时"
		default:
			return "实体"
		}
	}
	setPriceStyle := func(next chart.PriceStyle) {
		notify("主图形态: "+styleNameZH(next), c.SetPriceStyle(next))
	}
	cyclePriceStyle := func() {
		m := map[chart.PriceStyle]chart.PriceStyle{
			chart.PriceCandles: chart.PriceHollow,
			chart.PriceHollow:  chart.PriceOHLC,
			chart.PriceOHLC:    chart.PriceLine,
			chart.PriceLine:    chart.PriceArea,
			chart.PriceArea:    chart.PriceCandles,
		}
		setPriceStyle(m[c.PriceStyle()])
	}
	scaleNameZH := func(m chart.PriceScaleMode) string {
		switch m {
		case chart.ScaleLog:
			return "对数"
		case chart.ScalePercent:
			return "百分"
		default:
			return "线性"
		}
	}
	setScaleMode := func(next chart.PriceScaleMode) {
		notify("价格坐标: "+scaleNameZH(next), c.SetPriceScaleMode(next))
	}
	cycleScaleMode := func() {
		m := map[chart.PriceScaleMode]chart.PriceScaleMode{
			chart.ScaleLinear:  chart.ScaleLog,
			chart.ScaleLog:     chart.ScalePercent,
			chart.ScalePercent: chart.ScaleLinear,
		}
		setScaleMode(m[c.PriceScaleMode()])
	}
	toggleMA := func() {
		next := !c.DefaultAveragesVisible()
		cx.Batch(func() {
			c.SetDefaultAveragesVisible(next)
			maVisible.Set(next)
			if next {
				status.Set("已显示均线")
			} else {
				status.Set("已隐藏均线")
			}
		})
	}
	toggleVWAP := func() {
		next := !c.AveragePriceLineVisible()
		cx.Batch(func() {
			c.SetAveragePriceLineVisible(next)
			vwapVisible.Set(next)
			if next {
				status.Set("已开启分时均价线")
			} else {
				status.Set("已关闭分时均价线")
			}
		})
	}
	toggleBoxZoom := func() {
		if c.BoxZoomActive() {
			c.CancelBoxZoom()
			status.Set("已取消框选放大")
			return
		}
		activeTool.Set("")
		c.BeginBoxZoom()
		status.Set("拖拽框选区间放大 [Esc 取消]")
	}
	toggleMaximizePrice := func() {
		if c.MaximizedPane() != "" {
			notify("已恢复多窗格", c.SetMaximizedPane(""))
			return
		}
		notify("主图已最大化", c.SetMaximizedPane(chart.PricePane))
	}
	resetYScales := func() {
		if c.ResetAllPaneScales() {
			status.Set("已重置全部 Y 轴缩放")
		} else {
			status.Set("所有窗格均为自动 Y 轴")
		}
	}
	isToolActive := func(kind chart.DrawingKind) bool {
		if activeTool.Get() != kind {
			return false
		}
		return len(c.SnapshotDrawings().Drawings) == armedCount && c.SelectedDrawing() == ""
	}
	armDrawing := func(kind chart.DrawingKind, msg string) {
		if isToolActive(kind) {
			c.CancelDrawing()
			activeTool.Set("")
			status.Set("已取消画线")
			return
		}
		if err := c.BeginDrawing(kind); err != nil {
			notify("", err)
			return
		}
		armedCount = len(c.SnapshotDrawings().Drawings)
		activeTool.Set(kind)
		status.Set(msg)
	}
	deleteDrawing := func() {
		activeTool.Set("")
		if c.DeleteSelectedDrawing() {
			status.Set("已删除画线")
		}
	}
	clearAllDrawings := func() {
		activeTool.Set("")
		doc := c.SnapshotDrawings()
		if len(doc.Drawings) == 0 {
			return
		}
		doc.Drawings = nil
		if err := c.RestoreDrawings(doc); err != nil {
			notify("", err)
			return
		}
		status.Set("已清空全部画线")
	}
	saveDrawings := func() {
		doc := c.SnapshotDrawings()
		if drawingPath != "" {
			if err := writeDrawings(drawingPath, doc); err != nil {
				notify("", err)
				return
			}
		}
		saved, savedOK = doc, true
		notify("画线已保存", nil)
	}
	restoreDrawings := func() {
		if !savedOK {
			status.Set("暂无已保存画线")
			return
		}
		activeTool.Set("")
		notify("画线已恢复", c.RestoreDrawings(saved))
	}
	syncChartHeight := func(id skinID, sz core.Size, open bool) {
		f := computeLayout(id, float64(sz.Width), float64(sz.Height), open)
		c.SetHeight(f.chart.h)
	}
	applySkin := func(next skinID) {
		s := lookupSkin(next)
		cx.Batch(func() {
			skinSig.Set(next)
			c.SetTheme(s.theme)
			syncChartHeight(next, winSize.Get(), inspectorOpen.Get())
			status.Set("皮肤: " + s.name)
		})
	}
	toggleInspector := func() {
		next := !inspectorOpen.Get()
		cx.Batch(func() {
			inspectorOpen.Set(next)
			syncChartHeight(skinSig.Get(), winSize.Get(), next)
		})
	}

	feedDisabled := func(id string) func() bool {
		if o.feed != nil && (id == "replay" || id == "live" || id == "history") {
			return func() bool { return true }
		}
		return nil
	}

	actionBtn := func(sc *core.Scope, s skinSpec, v btnVariant, id, label string, w float64, click func()) core.Node {
		return flatButton(sc, btnOpts{
			id: id, label: label, w: w, h: 26, variant: v,
			disabled: feedDisabled(id), onClick: click, skin: s,
		})
	}

	const skinTrackW = 196.0
	skinSwitcher := func(sc *core.Scope, s skinSpec, active skinID) core.Node {
		items := make([]core.Node, 0, len(skinOrder)+1)
		for _, id := range skinOrder {
			spec := lookupSkin(id)
			target := id
			items = append(items, flatButton(sc, btnOpts{
				id: "skin-" + string(id), label: spec.shortName, w: 40, h: 24,
				variant: btnSegment, active: func() bool { return target == active },
				onClick: func() { applySkin(target) }, skin: s,
			}))
		}
		items = append(items, flatButton(sc, btnOpts{
			id: "theme", label: "↻", w: 24, h: 24, variant: btnSegment,
			onClick: func() { applySkin(nextSkin(skinSig.Get())) }, skin: s,
		}))
		return segmentedTrack(s, skinTrackW, 28, items)
	}

	timeframeBar := func(sc *core.Scope, s skinSpec, compact bool) core.Node {
		if o.externalData || o.feed != nil {
			return nil
		}
		list := allTimeframes[:]
		totalW := 172.0
		if compact {
			list = compactTimeframes[:]
			totalW = 142.0
		}
		items := make([]core.Node, 0, len(list))
		for _, tf := range list {
			tSpec := tf
			items = append(items, flatButton(sc, btnOpts{
				id: "tf-" + tSpec.id, label: tSpec.label, w: tSpec.w, h: 24,
				variant: btnSegment,
				active:  func() bool { return timeframeSig.Get() == tSpec.id },
				onClick: func() { switchTimeframe(tSpec.id) },
				skin:    s,
			}))
		}
		return segmentedTrack(s, totalW, 28, items)
	}

	navGroup := func(sc *core.Scope, s skinSpec, v btnVariant) []core.Node {
		return []core.Node{
			actionBtn(sc, s, v, "older", "左移", 36, func() { c.PanBars(-36) }),
			actionBtn(sc, s, v, "history", "前插", 36, load),
			actionBtn(sc, s, v, "live", "新K", 34, update),
			flatButton(sc, btnOpts{
				id: "replay", w: 42, h: 26, variant: v, skin: s,
				disabled: feedDisabled("replay"),
				active:   func() bool { return replaying.Get() },
				labelFunc: func() string {
					if replaying.Get() {
						return "暂停"
					}
					return "回放"
				},
				onClick: toggleReplay,
			}),
			actionBtn(sc, s, v, "latest", "最新", 36, c.ScrollToLatest),
			actionBtn(sc, s, v, "zoom-out", "−", 24, func() { zoomBy(1.33) }),
			actionBtn(sc, s, v, "zoom-in", "+", 24, func() { zoomBy(0.75) }),
		}
	}

	viewGroup := func(sc *core.Scope, s skinSpec, v btnVariant) []core.Node {
		return []core.Node{
			flatButton(sc, btnOpts{
				id: "indicator-select", w: 46, h: 26, variant: v, skin: s,
				active: func() bool { return extraInd.Get() != "" },
				labelFunc: func() string {
					if cur := extraInd.Get(); cur != "" {
						if cur == "RSI-WILDER" {
							return "RSI-W"
						}
						return cur
					}
					return "附图"
				},
				onClick: cycleIndicator,
			}),
			flatButton(sc, btnOpts{
				id: "style", w: 36, h: 26, variant: v, skin: s,
				labelFunc: func() string { return styleNameZH(c.PriceStyle()) },
				onClick:   cyclePriceStyle,
			}),
			flatButton(sc, btnOpts{
				id: "scale-mode", w: 34, h: 26, variant: v, skin: s,
				active:    func() bool { return c.PriceScaleMode() != chart.ScaleLinear },
				labelFunc: func() string { return scaleNameZH(c.PriceScaleMode()) },
				onClick:   cycleScaleMode,
			}),
			flatButton(sc, btnOpts{
				id: "ma-toggle", label: "均线", w: 34, h: 26, variant: v, skin: s,
				active:  func() bool { return maVisible.Get() },
				onClick: toggleMA,
			}),
			flatButton(sc, btnOpts{
				id: "vwap-toggle", label: "均价", w: 34, h: 26, variant: v, skin: s,
				active:  func() bool { return vwapVisible.Get() },
				onClick: toggleVWAP,
			}),
			flatButton(sc, btnOpts{
				id: "box-zoom", label: "框选", w: 34, h: 26, variant: v, skin: s,
				active:  func() bool { return c.BoxZoomActive() },
				onClick: toggleBoxZoom,
			}),
			flatButton(sc, btnOpts{
				id: "pane-max", w: 34, h: 26, variant: v, skin: s,
				active: func() bool { return c.MaximizedPane() != "" },
				labelFunc: func() string {
					if c.MaximizedPane() != "" {
						return "还原"
					}
					return "全屏"
				},
				onClick: toggleMaximizePrice,
			}),
			flatButton(sc, btnOpts{
				id: "reset-y", label: "重置Y", w: 40, h: 26, variant: v, skin: s,
				active:  func() bool { return !c.PaneAutoScale(chart.PricePane) || !c.PaneAutoScale(chart.VolumePane) },
				onClick: resetYScales,
			}),
		}
	}

	persistGroup := func(sc *core.Scope, s skinSpec, v btnVariant) []core.Node {
		return []core.Node{
			actionBtn(sc, s, v, "save", "保存", 36, saveDrawings),
			actionBtn(sc, s, v, "restore", "恢复", 36, restoreDrawings),
		}
	}

	type toolDef struct {
		id, name, term, hint string
		kind                 chart.DrawingKind
		msg                  string
		w                    float64
	}
	tools := []toolDef{
		{"horizontal", "水平线", "[H]水平", "水平线 [H] · 点击一点画价位线", chart.HorizontalLine, "点击 K 线绘制水平线", 56},
		{"trend", "趋势线", "[T]趋势", "趋势线 [T] · 同窗格点击两点", chart.TrendLine, "在同窗格点击两点绘制趋势线", 56},
		{"vertical", "垂直线", "[V]垂直", "垂直线 [V] · 点击一点标时间", chart.VerticalLine, "点击 K 线标记垂直时间线", 56},
		{"rect", "矩形", "[R]矩形", "矩形 [R] · 点击对角两点", chart.Rectangle, "点击对角两点绘制矩形区域", 56},
		{"fib", "斐波那契", "[F]斐波", "斐波那契 [F] · 点击高低两点", chart.FibonacciRetracement, "点击高低两点绘制斐波那契回撤", 56},
		{"ray", "射线", "[A]射线", "射线 [A] · 点击起点与方向", chart.RayLine, "点击起点与方向绘制射线", 56},
		{"straight", "直线", "[L]直线", "无限直线 [L] · 点击两点", chart.StraightLine, "点击两点绘制无限延伸直线", 56},
	}

	drawingKindZH := func(k chart.DrawingKind) string {
		switch k {
		case chart.HorizontalLine:
			return "水平线"
		case chart.TrendLine:
			return "趋势线"
		case chart.VerticalLine:
			return "垂直线"
		case chart.Rectangle:
			return "矩形"
		case chart.FibonacciRetracement:
			return "斐波那契"
		case chart.RayLine:
			return "射线"
		case chart.StraightLine:
			return "无限直线"
		default:
			return string(k)
		}
	}

	iconDrawGroup := func(sc *core.Scope, s skinSpec, size float64, rail bool) []core.Node {
		nodes := make([]core.Node, 0, len(tools)+1)
		for _, td := range tools {
			tdef := td
			nodes = append(nodes, flatButton(sc, btnOpts{
				id: tdef.id, icon: tdef.id, w: size, h: size, variant: btnGhost,
				railAccent: rail,
				active:     func() bool { return isToolActive(tdef.kind) },
				onHover: func(on bool) {
					if on {
						hoverHint.Set(tdef.hint)
					} else if hoverHint.Get() == tdef.hint {
						hoverHint.Set("")
					}
				},
				onClick: func() { armDrawing(tdef.kind, tdef.msg) },
				skin:    s,
			}))
		}
		const delHint = "删除选中画线 [Del]"
		nodes = append(nodes, flatButton(sc, btnOpts{
			id: "delete", icon: "delete", w: size, h: size, variant: btnGhost,
			onHover: func(on bool) {
				if on {
					hoverHint.Set(delHint)
				} else if hoverHint.Get() == delHint {
					hoverHint.Set("")
				}
			},
			onClick: deleteDrawing, skin: s,
		}))
		return nodes
	}

	termDrawGroup := func(sc *core.Scope, s skinSpec) []core.Node {
		nodes := make([]core.Node, 0, len(tools)+1)
		for _, td := range tools {
			tdef := td
			nodes = append(nodes, flatButton(sc, btnOpts{
				id: tdef.id, label: tdef.term, w: tdef.w, h: 24, variant: btnCard,
				active:  func() bool { return isToolActive(tdef.kind) },
				onClick: func() { armDrawing(tdef.kind, tdef.msg) },
				skin:    s,
			}))
		}
		nodes = append(nodes, flatButton(sc, btnOpts{
			id: "delete", label: "[Del]", w: 42, h: 24, variant: btnCard,
			onClick: deleteDrawing, skin: s,
		}))
		return nodes
	}

	stateText := func(s skinSpec) core.Node {
		return core.Text{
			TestID: "work-state",
			ContentFunc: func() string {
				r := c.VisibleRange()
				mode := "历史"
				if c.FollowingLatest() {
					mode = "最新"
				}
				return fmt.Sprintf("%s · 可见 [%d,%d) · %s", mode, r.From, r.To, status.Get())
			},
			Style: core.Style{FontSize: 11, Color: s.muted},
		}
	}

	selectionText := func(s skinSpec) core.Node {
		return core.Text{
			TestID: "work-selection",
			ContentFunc: func() string {
				return fmt.Sprintf("画线 %d · 已选 %s", len(c.SnapshotDrawings().Drawings), c.SelectedDrawing())
			},
			Style: core.Style{FontSize: 11, Color: s.muted},
		}
	}

	hintText := func(s skinSpec) core.Node {
		return core.Text{
			ContentFunc: func() string {
				if h := hoverHint.Get(); h != "" {
					return "· " + h
				}
				return ""
			},
			Style: core.Style{FontSize: 11, Color: s.accent},
		}
	}

	return core.View{
		StyleFunc: func() core.Style {
			s := lookupSkin(skinSig.Get())
			return core.Style{
				Width:      core.Pct(100),
				Height:     core.Pct(100),
				Background: s.appBG,
				Overflow:   core.Hidden,
			}
		},
		OnKeyDown: func(e core.KeyEvent) bool {
			switch e.Key {
			case "h", "H":
				armDrawing(chart.HorizontalLine, "点击 K 线绘制水平线")
				return true
			case "t", "T":
				armDrawing(chart.TrendLine, "在同窗格点击两点绘制趋势线")
				return true
			case "v", "V":
				armDrawing(chart.VerticalLine, "点击 K 线标记垂直时间线")
				return true
			case "r", "R":
				armDrawing(chart.Rectangle, "点击对角两点绘制矩形区域")
				return true
			case "f", "F":
				armDrawing(chart.FibonacciRetracement, "点击高低两点绘制斐波那契回撤")
				return true
			case "a", "A":
				armDrawing(chart.RayLine, "点击起点与方向绘制射线")
				return true
			case "l", "L":
				armDrawing(chart.StraightLine, "点击两点绘制无限延伸直线")
				return true
			case " ", "Space":
				if o.feed == nil {
					toggleReplay()
					return true
				}
			case "1":
				applySkin(skinObsidian)
				return true
			case "2":
				applySkin(skinPaper)
				return true
			case "3":
				applySkin(skinStudio)
				return true
			case "4":
				applySkin(skinTerminal)
				return true
			case "+", "=":
				zoomBy(0.75)
				return true
			case "-", "_":
				zoomBy(1.33)
				return true
			}
			return false
		},
		OnLayout: func(b core.Bounds) {
			if b.Size.Width <= 0 || b.Size.Height <= 0 || b.Size == lastSize {
				return
			}
			lastSize = b.Size
			cx.Batch(func() {
				winSize.Set(b.Size)
				syncChartHeight(skinSig.Get(), b.Size, inspectorOpen.Get())
			})
		},
		Children: []core.Node{
			// Main chart slot stays mounted across all skin switches.
			core.View{
				StyleFunc: func() core.Style {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					return rectStyle(f.chart, s.theme.Background)
				},
				Children: []core.Node{c.View()},
			},

			// Top bar zone.
			core.View{
				StyleFunc: func() core.Style {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					return rectStyle(f.top, s.chromeBG)
				},
				Children: []core.Node{core.Dynamic(func(sc *core.Scope) core.Node {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					w := f.top.w

					var children []core.Node
					switch id {
					case skinPaper:
						tf := timeframeBar(sc, s, false)
						if f.narrow {
							row2 := []core.Node{}
							if tf != nil {
								row2 = append(row2, tf, toolbarSep(28, s.border))
							}
							row2 = append(row2, ohlcvCanvas(c, s, latestQuote, max(200, w-220), 28, false))
							children = append(children,
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(16), Top: core.Pt(8)},
									Children: []core.Node{symbolHeader(c, s, latestQuote, 224, 28)},
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(16, w-skinTrackW-16))), Top: core.Pt(8)},
									Children: []core.Node{skinSwitcher(sc, s, id)},
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(16), Top: core.Pt(44), Direction: core.Row, Gap: 4},
									Children: row2,
								},
							)
						} else {
							left := []core.Node{symbolHeader(c, s, latestQuote, 224, 28)}
							if tf != nil {
								left = append(left, toolbarSep(28, s.border), tf)
							}
							left = append(left, toolbarSep(28, s.border), ohlcvCanvas(c, s, latestQuote, 360, 28, false))
							children = append(children,
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(16), Top: core.Pt(10), Direction: core.Row, Gap: 4},
									Children: left,
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(16, w-skinTrackW-16))), Top: core.Pt(10)},
									Children: []core.Node{skinSwitcher(sc, s, id)},
								},
							)
						}
					case skinStudio:
						panelBtn := flatButton(sc, btnOpts{
							id: "inspector-toggle", w: 50, h: 28, variant: btnCard, skin: s,
							active: func() bool { return inspectorOpen.Get() },
							labelFunc: func() string {
								if inspectorOpen.Get() {
									return "收起"
								}
								return "面板"
							},
							onClick: toggleInspector,
						})
						rightW := skinTrackW + 6 + 50
						tf := timeframeBar(sc, s, false)
						if f.narrow {
							row2 := []core.Node{}
							if tf != nil {
								row2 = append(row2, tf, toolbarSep(28, s.border))
							}
							row2 = append(row2, ohlcvCanvas(c, s, latestQuote, max(200, w-220), 28, false))
							children = append(children,
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(12), Top: core.Pt(8)},
									Children: []core.Node{symbolHeader(c, s, latestQuote, 220, 28)},
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(12, w-rightW-12))), Top: core.Pt(8), Direction: core.Row, Gap: 6},
									Children: []core.Node{skinSwitcher(sc, s, id), panelBtn},
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(12), Top: core.Pt(42), Direction: core.Row, Gap: 4},
									Children: row2,
								},
							)
						} else {
							left := []core.Node{symbolHeader(c, s, latestQuote, 220, 28)}
							if tf != nil {
								left = append(left, toolbarSep(28, s.border), tf)
							}
							left = append(left, toolbarSep(28, s.border), ohlcvCanvas(c, s, latestQuote, 350, 28, false))
							children = append(children,
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(12), Top: core.Pt(8), Direction: core.Row, Gap: 4},
									Children: left,
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(12, w-rightW-12))), Top: core.Pt(8), Direction: core.Row, Gap: 6},
									Children: []core.Node{skinSwitcher(sc, s, id), panelBtn},
								},
							)
						}
					case skinTerminal:
						tf := timeframeBar(sc, s, false)
						row1Left := []core.Node{symbolHeader(c, s, latestQuote, 220, 28)}
						if tf != nil {
							row1Left = append(row1Left, toolbarSep(28, s.border), tf)
						}
						if !f.narrow {
							row1Left = append(row1Left, toolbarSep(28, s.border), ohlcvCanvas(c, s, latestQuote, 350, 28, false))
						}
						row2 := make([]core.Node, 0, 26)
						row2 = append(row2, navGroup(sc, s, btnCard)...)
						row2 = append(row2, toolbarSep(26, s.border))
						row2 = append(row2, termDrawGroup(sc, s)...)
						row2 = append(row2, toolbarSep(26, s.border))
						row2 = append(row2, viewGroup(sc, s, btnCard)...)
						row2 = append(row2, toolbarSep(26, s.border))
						row2 = append(row2, persistGroup(sc, s, btnCard)...)
						children = append(children,
							core.View{
								Style:    core.Style{Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(4), Direction: core.Row, Gap: 4},
								Children: row1Left,
							},
							core.View{
								Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(10, w-skinTrackW-10))), Top: core.Pt(4)},
								Children: []core.Node{skinSwitcher(sc, s, id)},
							},
							dividerH(s.subtleBorder, 35, w),
							core.View{
								Style:    core.Style{Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(41), Width: core.Pt(core.Points(w - 20)), Direction: core.Row, Gap: 3, Wrap: core.Wrap},
								Children: row2,
							},
						)
					default: // skinObsidian
						tf := timeframeBar(sc, s, true)
						actions := make([]core.Node, 0, 20)
						if tf != nil {
							actions = append(actions, tf, toolbarSep(26, s.border))
						}
						actions = append(actions, navGroup(sc, s, btnGhost)...)
						actions = append(actions, toolbarSep(26, s.border))
						actions = append(actions, viewGroup(sc, s, btnGhost)...)
						actions = append(actions, toolbarSep(26, s.border))
						actions = append(actions, persistGroup(sc, s, btnGhost)...)
						if f.narrow {
							children = append(children,
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(8)},
									Children: []core.Node{symbolHeader(c, s, latestQuote, 224, 28)},
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(10, w-skinTrackW-10))), Top: core.Pt(8)},
									Children: []core.Node{skinSwitcher(sc, s, id)},
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(44), Width: core.Pt(core.Points(w - 20)), Direction: core.Row, Gap: 3, Wrap: core.Wrap},
									Children: actions,
								},
							)
						} else {
							left := append([]core.Node{
								symbolHeader(c, s, latestQuote, 212, 28),
								toolbarSep(28, s.border),
							}, actions...)
							children = append(children,
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(8), Direction: core.Row, Gap: 3},
									Children: left,
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(10, w-skinTrackW-10))), Top: core.Pt(8)},
									Children: []core.Node{skinSwitcher(sc, s, id)},
								},
							)
						}
					}

					children = append(children, dividerH(s.border, f.top.h-1, w))
					return core.View{
						Style:    core.Style{Width: core.Pct(100), Height: core.Pct(100)},
						Children: children,
					}
				})},
			},

			// Left vertical ghost icon drawing rail (Obsidian & Studio).
			core.View{
				StyleFunc: func() core.Style {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					return rectStyle(f.left, s.chromeBG)
				},
				Children: []core.Node{core.Dynamic(func(sc *core.Scope) core.Node {
					id := skinSig.Get()
					sz := winSize.Get()
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					if f.left.w <= 0 {
						return nil
					}
					s := lookupSkin(id)
					items := iconDrawGroup(sc, s, 32, true)
					return core.View{
						Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
						Children: []core.Node{
							core.Scroll{
								Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
								Children: []core.Node{
									core.View{Style: core.Style{Width: core.Pct(100), Padding: core.All(7), Gap: 4}, Children: items},
								},
							},
							dividerV(s.border, f.left.w-1, f.left.h),
						},
					}
				})},
			},

			// Right collapsible inspector panel (Studio).
			core.View{
				StyleFunc: func() core.Style {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					return rectStyle(f.right, s.chromeBG)
				},
				Children: []core.Node{core.Dynamic(func(sc *core.Scope) core.Node {
					id := skinSig.Get()
					sz := winSize.Get()
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					if !f.showInspector {
						return nil
					}
					s := lookupSkin(id)

					// Card 1: Playback & progress
					summary := quoteSummaryCard(s, latestQuote, func() (int, int) {
						return loadedCount.Get(), totalCount.Get()
					})
					playbackRow := core.View{Style: core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap}, Children: navGroup(sc, s, btnCard)}

					// Card 2: Direct price styles + scale mode + indicators
					styleChoices := []struct {
						id, label string
						style     chart.PriceStyle
					}{
						{"style-candle", "实体", chart.PriceCandles},
						{"style-hollow", "空心", chart.PriceHollow},
						{"style-ohlc", "OHLC", chart.PriceOHLC},
						{"style-line", "折线", chart.PriceLine},
						{"style-area", "分时", chart.PriceArea},
					}
					styleBtns := make([]core.Node, 0, len(styleChoices))
					for _, scItem := range styleChoices {
						item := scItem
						styleBtns = append(styleBtns, flatButton(sc, btnOpts{
							id: item.id, label: item.label, w: 43, h: 24, variant: btnSegment, skin: s,
							active:  func() bool { return c.PriceStyle() == item.style },
							onClick: func() { setPriceStyle(item.style) },
						}))
					}
					styleBar := segmentedTrack(s, 232, 28, styleBtns)

					scaleChoices := []struct {
						id, label string
						mode      chart.PriceScaleMode
					}{
						{"scale-linear", "线性坐标", chart.ScaleLinear},
						{"scale-log", "对数坐标", chart.ScaleLog},
						{"scale-percent", "百分比", chart.ScalePercent},
					}
					scaleBtns := make([]core.Node, 0, len(scaleChoices))
					for _, sm := range scaleChoices {
						item := sm
						scaleBtns = append(scaleBtns, flatButton(sc, btnOpts{
							id: item.id, label: item.label, w: 74, h: 24, variant: btnSegment, skin: s,
							active:  func() bool { return c.PriceScaleMode() == item.mode },
							onClick: func() { setScaleMode(item.mode) },
						}))
					}
					scaleBar := segmentedTrack(s, 232, 28, scaleBtns)

					indGrid := make([]core.Node, 0, len(extraIndicators))
					for _, indID := range extraIndicators {
						tid := indID
						lbl := tid
						btnID := "ind-" + tid
						if tid == "" {
							lbl = "无附图"
							btnID = "ind-none"
						} else if tid == "RSI-WILDER" {
							lbl = "RSI-W"
						}
						indGrid = append(indGrid, flatButton(sc, btnOpts{
							id: btnID, label: lbl, w: 72, h: 24, variant: btnCard, skin: s,
							active:  func() bool { return extraInd.Get() == tid },
							onClick: func() { setExtraIndicator(tid) },
						}))
					}
					quickViewRow := core.View{
						Style:    core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap},
						Children: viewGroup(sc, s, btnCard),
					}
					indRow := core.View{
						Style:    core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap},
						Children: indGrid,
					}

					// Card 3: Drawings management
					persistRow := core.View{
						Style: core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap},
						Children: append(persistGroup(sc, s, btnCard),
							actionBtn(sc, s, btnCard, "clear-drawings", "清空", 44, clearAllDrawings),
						),
					}
					drawingList := core.Dynamic(func(dsc *core.Scope) core.Node {
						doc := c.SnapshotDrawings()
						sel := c.SelectedDrawing()
						if len(doc.Drawings) == 0 {
							return core.Text{Content: "暂无画线，请在左侧选择工具绘制", Style: core.Style{FontSize: 11, Color: s.muted}}
						}
						rows := make([]core.Node, 0, len(doc.Drawings))
						for _, d := range doc.Drawings {
							did := d.ID
							label := fmt.Sprintf("%s · %.2f", drawingKindZH(d.Kind), d.Start.Value)
							col := s.text
							if did == sel {
								col = s.btnActiveText
							}
							rows = append(rows, core.View{
								Style: core.Style{Direction: core.Row, Gap: 6},
								Children: []core.Node{
									inlineLabel(198, 22, core.Font{Size: 11, Weight: 400}, col, core.TextAlignStart, func() string {
										if did == sel {
											return "● " + label
										}
										return label
									}),
									flatButton(dsc, btnOpts{
										id: "rm-" + did, label: "×", w: 22, h: 22, variant: btnGhost, skin: s,
										onClick: func() {
											if c.RemoveDrawing(did) {
												status.Set("已删除画线")
											}
										},
									}),
								},
							})
						}
						return core.View{Style: core.Style{Width: core.Pct(100), Gap: 4}, Children: rows}
					})

					return core.View{
						Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
						Children: []core.Node{
							core.Scroll{
								Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
								Children: []core.Node{
									core.View{
										Style: core.Style{Width: core.Pct(100), Padding: core.All(10), Gap: 10},
										Children: []core.Node{
											cardBox(s, "行情与回放", []core.Node{summary, playbackRow}),
											cardBox(s, "视图与指标", []core.Node{styleBar, scaleBar, quickViewRow, indRow}),
											cardBox(s, "画线管理", []core.Node{persistRow, drawingList}),
										},
									},
								},
							},
							dividerV(s.border, 0, f.right.h),
						},
					}
				})},
			},

			// Bottom floating dock / status bar.
			core.View{
				StyleFunc: func() core.Style {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					bg := s.chromeBG
					if f.showBottomDock {
						bg = s.appBG
					}
					return rectStyle(f.bottom, bg)
				},
				Children: []core.Node{core.Dynamic(func(sc *core.Scope) core.Node {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					w := f.bottom.w

					var children []core.Node
					statusY := 7.0

					if f.showBottomDock {
						controls := make([]core.Node, 0, 26)
						controls = append(controls, navGroup(sc, s, btnGhost)...)
						controls = append(controls, toolbarSep(26, s.border))
						if id == skinPaper {
							controls = append(controls, iconDrawGroup(sc, s, 26, false)...)
							controls = append(controls, toolbarSep(26, s.border))
						}
						controls = append(controls, viewGroup(sc, s, btnGhost)...)
						controls = append(controls, toolbarSep(26, s.border))
						controls = append(controls, persistGroup(sc, s, btnGhost)...)

						dockW := min(w-24, 980.0)
						if id == skinStudio {
							dockW = min(w-24, 720.0)
						}
						dockH := 38.0
						if f.narrow {
							dockW = w - 20
							dockH = 70.0
						}
						dockX := max(10, (w-dockW)/2)
						children = append(children, core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(dockX)), Top: core.Pt(6)},
							Children: []core.Node{floatingDock(s, dockW, dockH, controls)},
						})
						statusY = dockH + 14
					}

					// Left status text + hover tool hint.
					children = append(children, core.View{
						Style:    core.Style{Position: core.Absolute, Left: core.Pt(12), Top: core.Pt(core.Points(statusY)), Direction: core.Row, Gap: 12},
						Children: []core.Node{stateText(s), selectionText(s), hintText(s)},
					})

					// Right-aligned live info in status strip.
					if !f.narrow {
						switch id {
						case skinObsidian:
							children = append(children, core.View{
								Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(12, w-390-12))), Top: core.Pt(0)},
								Children: []core.Node{ohlcvCanvas(c, s, latestQuote, 390, f.bottom.h, true)},
							})
						case skinTerminal:
							children = append(children, core.View{
								Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(12, w-340-12))), Top: core.Pt(0)},
								Children: []core.Node{inlineLabel(340, f.bottom.h, core.Font{Size: 10, Weight: 400}, s.muted, core.TextAlignEnd, func() string { return "[1-4] 换肤  [Space] 回放  [ESC] 取消  [DEL] 删除  [HOME] 最新" })},
							})
						case skinPaper:
							children = append(children, core.View{
								Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(12, w-240-12))), Top: core.Pt(core.Points(statusY - 4))},
								Children: []core.Node{inlineLabel(240, 22, core.Font{Size: 10, Weight: 400}, s.muted, core.TextAlignEnd, func() string { return "纸墨工作台 · 拖拽浏览 · 滚轮缩放" })},
							})
						}
					}

					children = append(children, dividerH(s.border, 0, w))
					return core.View{
						Style:    core.Style{Width: core.Pct(100), Height: core.Pct(100)},
						Children: children,
					}
				})},
			},
		},
	}
}

func demoBars() []chart.Bar {
	return demoBarsFor("1d")
}

func demoBarsFor(interval string) []chart.Bar {
	const count = 320
	out := make([]chart.Bar, count)
	start := time.Date(2026, time.January, 5, 9, 30, 0, 0, time.UTC)
	if interval == "1d" || interval == "1w" {
		start = time.Date(2026, time.January, 5, 0, 0, 0, 0, time.UTC)
	}
	var step time.Duration
	scale, volScale, phase := 1.0, 1.0, 0.0
	switch interval {
	case "15m":
		step, scale, volScale, phase = 15*time.Minute, 0.35, 0.22, 1.2
	case "1h":
		step, scale, volScale, phase = time.Hour, 0.55, 0.45, 2.4
	case "4h":
		step, scale, volScale, phase = 4*time.Hour, 0.80, 0.72, 3.6
	case "1w":
		step, scale, volScale, phase = 7*24*time.Hour, 1.95, 4.2, 0.7
	default: // "1d"
		step, scale, volScale, phase = 0, 1.0, 1.0, 0.0
	}

	close := 104.0
	for i := range out {
		f := float64(i) + phase
		open := close + math.Sin(f*2.23)*1.4*scale
		close = open + (math.Sin(f*.285)*2.7+math.Cos(f*1.7)*1.9+.20)*scale
		if i > 0 {
			if step == 0 {
				for {
					start = start.AddDate(0, 0, 1)
					if start.Weekday() != time.Saturday && start.Weekday() != time.Sunday {
						break
					}
				}
			} else {
				start = start.Add(step)
			}
		}
		out[i] = chart.Bar{
			Timestamp: start.UnixMilli(),
			Open:      open,
			High:      max(open, close) + (.8+math.Abs(math.Sin(f*1.3)))*scale,
			Low:       min(open, close) - (.8+math.Abs(math.Cos(f*.9)))*scale,
			Close:     close,
			Volume:    (85000 + 28000*math.Abs(close-open)/max(0.2, scale) + 50000*math.Abs(math.Sin(f*.81))) * volScale,
		}
	}
	return out
}

```

## File: examples/workstation/nsgo.yaml
```yaml
name: KLineChart-nsgo
id: dev.klinechart.nsgo.workstation
version: 0.1.0
icon: assets/icon.png

dev:
  target: native

```

## File: examples/workstation/skins_test.go
```go
package main

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestParseSkinID(t *testing.T) {
	for input, want := range map[string]skinID{
		"":         skinObsidian,
		"obsidian": skinObsidian,
		" PAPER ":  skinPaper,
		"Studio":   skinStudio,
		"terminal": skinTerminal,
	} {
		got, ok := parseSkinID(input)
		if !ok || got != want {
			t.Fatalf("parseSkinID(%q) = %q, %v; want %q, true", input, got, ok, want)
		}
	}
	if _, ok := parseSkinID("unknown"); ok {
		t.Fatal("accepted unknown skin")
	}
}

func TestSkinsSwitchWithoutLosingDrawingsOrHistoryMode(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Workstation(cx, demoBars())
	}, nsgotest.Size(1190, 760))

	app.Press("id:horizontal")
	app.PressAt("id:work-chart", core.Point{X: 350, Y: 175})
	app.Find("text:画线 1 · 已选 drawing-1")
	app.Press("id:older")
	if s := app.Find("id:work-state").Text; !strings.HasPrefix(s, "历史 ·") {
		t.Fatalf("expected history mode before switch, got %q", s)
	}

	for _, id := range []string{"skin-paper", "skin-studio", "skin-terminal", "skin-obsidian"} {
		app.Press("id:" + id)
		app.Find("id:work-chart-plot")
		if sel := app.Find("id:work-selection").Text; !strings.HasPrefix(sel, "画线 1 ·") {
			t.Fatalf("skin %s lost drawings: %q", id, sel)
		}
		if st := app.Find("id:work-state").Text; !strings.HasPrefix(st, "历史 ·") {
			t.Fatalf("skin %s reset history mode: %q", id, st)
		}
	}
}

func TestStudioInspectorDirectControlsAndTimeframes(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return makeWorkstation(cx, demoBars(), demoDataID, "", hostOptions{skin: skinStudio})
	}, nsgotest.Size(1190, 760))

	// Direct style & indicator controls in Studio inspector
	app.Press("id:style-ohlc")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "主图形态: OHLC") {
		t.Fatalf("expected OHLC style, got %q", st)
	}
	app.Press("id:ind-KDJ")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "附图指标: KDJ") {
		t.Fatalf("expected KDJ indicator, got %q", st)
	}

	// Timeframe switching & zoom
	app.Press("id:tf-1h")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "周期: 1时") {
		t.Fatalf("expected 1h timeframe, got %q", st)
	}
	app.Press("id:zoom-in")
	app.Press("id:zoom-out")

	// Collapse and reopen inspector
	wideOpen := app.Find("id:work-chart").Bounds().Size.Width
	app.Press("id:inspector-toggle")
	collapsed := app.Find("id:work-chart").Bounds().Size.Width
	if collapsed <= wideOpen {
		t.Fatalf("collapsing studio inspector did not widen chart: %g -> %g", wideOpen, collapsed)
	}
	app.Press("id:inspector-toggle")
	reopened := app.Find("id:work-chart").Bounds().Size.Width
	if reopened != wideOpen {
		t.Fatalf("reopening studio inspector did not restore chart width: %g != %g", reopened, wideOpen)
	}

	// MA toggle
	app.Press("id:ma-toggle")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已隐藏均线") {
		t.Fatalf("expected MA hidden, got %q", st)
	}
	app.Press("id:ma-toggle")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已显示均线") {
		t.Fatalf("expected MA shown, got %q", st)
	}

	// v0.3 controls: PriceArea, scale modes, VWAP, box zoom, pane maximize, reset Y.
	app.Press("id:style-area")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "主图形态: 分时") {
		t.Fatalf("expected area style, got %q", st)
	}
	app.Press("id:scale-log")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "价格坐标: 对数") {
		t.Fatalf("expected log scale, got %q", st)
	}
	app.Press("id:scale-percent")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "价格坐标: 百分") {
		t.Fatalf("expected percent scale, got %q", st)
	}
	app.Press("id:scale-linear")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "价格坐标: 线性") {
		t.Fatalf("expected linear scale, got %q", st)
	}
	app.Press("id:vwap-toggle")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已开启分时均价线") {
		t.Fatalf("expected VWAP enabled, got %q", st)
	}
	app.Press("id:box-zoom")
	if st := app.Find("id:work-state").Text; !strings.Contains(st, "框选") {
		t.Fatalf("expected box zoom armed, got %q", st)
	}
	app.Press("id:box-zoom")
	app.Press("id:pane-max")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "主图已最大化") {
		t.Fatalf("expected maximized price pane, got %q", st)
	}
	app.Press("id:pane-max")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已恢复多窗格") {
		t.Fatalf("expected restored multi-pane, got %q", st)
	}
	app.Press("id:reset-y")
}

```

## File: examples/workstation/skins.go
```go
package main

import (
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

type skinID string

const (
	skinObsidian skinID = "obsidian"
	skinPaper    skinID = "paper"
	skinStudio   skinID = "studio"
	skinTerminal skinID = "terminal"
)

var skinOrder = [...]skinID{skinObsidian, skinPaper, skinStudio, skinTerminal}

type skinSpec struct {
	id              skinID
	name            string
	shortName       string
	radius          float64
	appBG           core.Color
	chromeBG        core.Color
	trackBG         core.Color
	cardBG          core.Color
	border          core.Color
	subtleBorder    core.Color
	text            core.Color
	muted           core.Color
	accent          core.Color
	btnBG           core.Color
	btnHoverBG      core.Color
	btnBorder       core.Color
	btnActiveBG     core.Color
	btnActiveBorder core.Color
	btnActiveText   core.Color
	badgeBG         core.Color
	theme           chart.Theme
}

func rgb(hex uint32) core.Color { return core.RGBA(hex, 1) }

func parseSkinID(raw string) (skinID, bool) {
	id := skinID(strings.ToLower(strings.TrimSpace(raw)))
	if id == "" {
		return skinObsidian, true
	}
	if slices.Contains(skinOrder[:], id) {
		return id, true
	}
	return "", false
}

func nextSkin(cur skinID) skinID {
	idx := slices.Index(skinOrder[:], cur)
	if idx < 0 {
		return skinOrder[0]
	}
	return skinOrder[(idx+1)%len(skinOrder)]
}

func lookupSkin(id skinID) skinSpec {
	switch id {
	case skinPaper:
		return skinSpec{
			id: skinPaper, name: "纸墨工作台", shortName: "纸墨", radius: 7,
			appBG: rgb(0xf3efe7), chromeBG: rgb(0xf8f6f1), trackBG: rgb(0xece7dd),
			cardBG: rgb(0xffffff), border: rgb(0xdad3c6), subtleBorder: rgb(0xe6e0d5),
			text: rgb(0x1c232b), muted: rgb(0x6b7480), accent: rgb(0xb45309),
			btnBG: rgb(0xf6f3ec), btnHoverBG: rgb(0xece7dd), btnBorder: rgb(0xd5cdc0),
			btnActiveBG: rgb(0xffffff), btnActiveBorder: core.RGBA(0xb45309, 0.55), btnActiveText: rgb(0x9a3412),
			badgeBG: rgb(0xebe5da),
			theme: chart.Theme{
				Background: rgb(0xfbf9f5), Grid: rgb(0xeae5db), Text: rgb(0x1c232b), Muted: rgb(0x6e7782),
				Rising: rgb(0xc0392b), Falling: rgb(0x157a5e), Unchanged: rgb(0x7c858e),
				Cursor: rgb(0x4b5563), Tooltip: rgb(0xeeeae1),
				Average: [3]core.Color{rgb(0xb45309), rgb(0x1d4ed8), rgb(0x7e22ce)},
			},
		}
	case skinStudio:
		return skinSpec{
			id: skinStudio, name: "双栏复盘室", shortName: "复盘", radius: 6,
			appBG: rgb(0x0e1015), chromeBG: rgb(0x151821), trackBG: rgb(0x0f121a),
			cardBG: rgb(0x1a1e2a), border: rgb(0x272e3e), subtleBorder: rgb(0x1f2533),
			text: rgb(0xedf1f7), muted: rgb(0x8894a8), accent: rgb(0x6366f1),
			btnBG: rgb(0x212736), btnHoverBG: rgb(0x2a3145), btnBorder: rgb(0x313a4f),
			btnActiveBG: core.RGBA(0x6366f1, 0.22), btnActiveBorder: core.RGBA(0x818cf8, 0.65), btnActiveText: rgb(0xc7d2fe),
			badgeBG: rgb(0x23293a),
			theme: chart.Theme{
				Background: rgb(0x12141a), Grid: rgb(0x202533), Text: rgb(0xedf1f7), Muted: rgb(0x8a95a8),
				Rising: rgb(0xf47578), Falling: rgb(0x38bc95), Unchanged: rgb(0x94a3b8),
				Cursor: rgb(0x818cf8), Tooltip: rgb(0x222736),
				Average: [3]core.Color{rgb(0xf59e0b), rgb(0x38bdf8), rgb(0xa78bfa)},
			},
		}
	case skinTerminal:
		return skinSpec{
			id: skinTerminal, name: "极客紧凑屏", shortName: "极客", radius: 2,
			appBG: rgb(0x05070a), chromeBG: rgb(0x0a0d12), trackBG: rgb(0x06080c),
			cardBG: rgb(0x0e131b), border: rgb(0x1d2633), subtleBorder: rgb(0x151c26),
			text: rgb(0xdce6f2), muted: rgb(0x707e91), accent: rgb(0x10b981),
			btnBG: rgb(0x0e131b), btnHoverBG: rgb(0x161f2b), btnBorder: rgb(0x222e3e),
			btnActiveBG: core.RGBA(0x10b981, 0.16), btnActiveBorder: core.RGBA(0x10b981, 0.72), btnActiveText: rgb(0x6ee7b7),
			badgeBG: rgb(0x121923),
			theme: chart.Theme{
				Background: rgb(0x090b0e), Grid: rgb(0x151b24), Text: rgb(0xdce6f2), Muted: rgb(0x6d7b8e),
				Rising: rgb(0xff5c5c), Falling: rgb(0x22c55e), Unchanged: rgb(0x8a95a5),
				Cursor: rgb(0x10b981), Tooltip: rgb(0x131922),
				Average: [3]core.Color{rgb(0xfacc15), rgb(0x38bdf8), rgb(0xe879f9)},
			},
		}
	default:
		return skinSpec{
			id: skinObsidian, name: "暗夜终端", shortName: "暗夜", radius: 6,
			appBG: rgb(0x080b12), chromeBG: rgb(0x0e131d), trackBG: rgb(0x090d14),
			cardBG: rgb(0x131a27), border: rgb(0x1c2536), subtleBorder: rgb(0x151d2b),
			text: rgb(0xe8effc), muted: rgb(0x8192ab), accent: rgb(0x3b82f6),
			btnBG: rgb(0x151d2b), btnHoverBG: rgb(0x1d283b), btnBorder: rgb(0x26344a),
			btnActiveBG: core.RGBA(0x3b82f6, 0.20), btnActiveBorder: core.RGBA(0x60a5fa, 0.65), btnActiveText: rgb(0x93c5fd),
			badgeBG: rgb(0x192233),
			theme: chart.Theme{
				Background: rgb(0x0b0f17), Grid: rgb(0x17202f), Text: rgb(0xe8effc), Muted: rgb(0x8192ab),
				Rising: rgb(0xef5350), Falling: rgb(0x26a69a), Unchanged: rgb(0x9aaac0),
				Cursor: rgb(0x64748b), Tooltip: rgb(0x182233),
				Average: [3]core.Color{rgb(0xf4bb67), rgb(0x60a5fa), rgb(0xc084fc)},
			},
		}
	}
}

type rect struct {
	x, y, w, h float64
}

type layoutRects struct {
	top, left, right, bottom, chart rect
	narrow                          bool
	showInspector                   bool
	showBottomDock                  bool
}

func computeLayout(id skinID, w, h float64, inspectorOpen bool) layoutRects {
	w = max(320, w)
	h = max(280, h)
	narrow := w < 1100

	var out layoutRects
	out.narrow = narrow
	var topH, leftW, rightW, bottomH float64

	switch id {
	case skinPaper:
		topH, bottomH = 48, 76
		if narrow {
			topH, bottomH = 82, 110
		}
		out.showBottomDock = true
	case skinStudio:
		topH, leftW = 44, 46
		if narrow {
			topH = 78
		}
		out.showInspector = inspectorOpen && w >= 780
		if out.showInspector {
			rightW, bottomH = 280, 28
		} else {
			bottomH = 74
			if narrow {
				bottomH = 106
			}
			out.showBottomDock = true
		}
	case skinTerminal:
		topH, bottomH = 72, 26
		if narrow {
			topH, bottomH = 108, 42
		}
	default: // skinObsidian
		topH, leftW, bottomH = 44, 46, 28
		if narrow {
			topH = 78
		}
	}

	chartH := max(140, h-topH-bottomH)
	chartW := max(136, w-leftW-rightW)

	out.top = rect{0, 0, w, topH}
	if leftW > 0 {
		out.left = rect{0, topH, leftW, chartH}
	}
	if rightW > 0 {
		out.right = rect{w - rightW, topH, rightW, chartH}
	}
	out.chart = rect{leftW, topH, chartW, chartH}
	out.bottom = rect{0, topH + chartH, w, bottomH}
	return out
}

func rectStyle(r rect, bg core.Color) core.Style {
	if r.w <= 0 || r.h <= 0 {
		return core.Style{
			Position: core.Absolute,
			Left:     core.Pt(0),
			Top:      core.Pt(0),
			Width:    core.Pt(0),
			Height:   core.Pt(0),
			Overflow: core.Hidden,
		}
	}
	return core.Style{
		Position:   core.Absolute,
		Left:       core.Pt(core.Points(r.x)),
		Top:        core.Pt(core.Points(r.y)),
		Width:      core.Pt(core.Points(r.w)),
		Height:     core.Pt(core.Points(r.h)),
		Overflow:   core.Hidden,
		Background: bg,
	}
}

func dividerH(color core.Color, y, w float64) core.Node {
	return core.View{
		PointerEvents: core.PointerEventsNone,
		Style: core.Style{
			Position:   core.Absolute,
			Left:       core.Pt(0),
			Top:        core.Pt(core.Points(y)),
			Width:      core.Pt(core.Points(w)),
			Height:     core.Pt(1),
			Background: color,
		},
	}
}

func dividerV(color core.Color, x, h float64) core.Node {
	return core.View{
		PointerEvents: core.PointerEventsNone,
		Style: core.Style{
			Position:   core.Absolute,
			Left:       core.Pt(core.Points(x)),
			Top:        core.Pt(0),
			Width:      core.Pt(1),
			Height:     core.Pt(core.Points(h)),
			Background: color,
		},
	}
}

```

## File: examples/workstation/window_other.go
```go
//go:build !windows

package main

func applyWindowBranding(string) {}

```

## File: examples/workstation/window_windows.go
```go
//go:build windows

package main

import (
	_ "embed"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

//go:embed assets/icon_32.png
var icon32PNG []byte

//go:embed assets/icon_64.png
var icon64PNG []byte

const (
	wmSetIcon  = 0x0080
	iconSmall  = 0
	iconBig    = 1
	smCXIcon   = 11
	smCYIcon   = 12
	smCXSMIcon = 49
	smCYSMIcon = 50
)

var (
	user32                       = syscall.NewLazyDLL("user32.dll")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procSetWindowTextW           = user32.NewProc("SetWindowTextW")
	procSendMessageW             = user32.NewProc("SendMessageW")
	procCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
)

func createPNGIcon(pngData []byte, cx, cy int) uintptr {
	if len(pngData) == 0 {
		return 0
	}
	h, _, _ := procCreateIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&pngData[0])),
		uintptr(len(pngData)),
		1,
		0x00030000,
		uintptr(cx),
		uintptr(cy),
		0,
	)
	runtime.KeepAlive(pngData)
	return h
}

func getSystemMetrics(index int) int {
	v, _, _ := procGetSystemMetrics.Call(uintptr(index))
	return int(v)
}

func setWindowTitle(hwnd uintptr, title string) {
	ptr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	_, _, _ = procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(ptr)))
	runtime.KeepAlive(ptr)
}

// applyWindowBranding updates the native Win32 window title and taskbar/titlebar
// icon once NSGo creates the process window.
func applyWindowBranding(title string) {
	go func() {
		smallW, smallH := getSystemMetrics(smCXSMIcon), getSystemMetrics(smCYSMIcon)
		bigW, bigH := getSystemMetrics(smCXIcon), getSystemMetrics(smCYIcon)
		smallIcon := createPNGIcon(icon32PNG, smallW, smallH)
		bigIcon := createPNGIcon(icon64PNG, bigW, bigH)

		selfPID := uint32(os.Getpid())
		var found []uintptr
		cb := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
			vis, _, _ := procIsWindowVisible.Call(hwnd)
			if vis == 0 {
				return 1
			}
			var pid uint32
			_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
			if pid == selfPID {
				found = append(found, hwnd)
			}
			return 1
		})

		applied := false
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			found = found[:0]
			_, _, _ = procEnumWindows.Call(cb, 0)
			if len(found) > 0 {
				for _, hwnd := range found {
					setWindowTitle(hwnd, title)
					if smallIcon != 0 {
						_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, smallIcon)
					}
					if bigIcon != 0 {
						_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconBig, bigIcon)
					}
				}
				if applied {
					return
				}
				applied = true
				time.Sleep(350 * time.Millisecond)
				continue
			}
			time.Sleep(40 * time.Millisecond)
		}
	}()
}

```

## File: internal/chartcore/geometry.go
```go
package chartcore

import "math"

const (
	PricePane  = "price"
	VolumePane = "volume"
)

type Pane struct {
	ID     string
	Weight float64
}
type PaneBounds struct {
	ID          string
	Top, Bottom float64
}
type Geometry struct {
	Width, PriceTop, PriceBottom, VolumeTop, VolumeBottom float64
	Time                                                  Projection
	Extra                                                 []PaneBounds
}

func PlotWidth(w, h float64, precision int) float64 {
	if !Finite(w) || !Finite(h) || w < 136 || h < 140 {
		return 0
	}
	return max(0, w-(70+5*float64(max(0, precision-2))))
}

const (
	DefaultPriceWeight  = 3.6
	DefaultVolumeWeight = 1.1
	PaneMinPrice        = 40.0
	PaneMinVolume       = 24.0
	PaneMinExtra        = 33.0
	PaneGap             = 10.0
)

type LayoutConfig struct {
	PriceWeight     float64
	VolumeWeight    float64
	VolumeCollapsed bool
	Maximized       string
	Extra           []Pane
}

func Layout(w, h float64, precision int, view Viewport) Geometry {
	return LayoutPanes(w, h, precision, view, nil)
}

func LayoutPanes(w, h float64, precision int, view Viewport, extra []Pane) Geometry {
	return LayoutPanesConfig(w, h, precision, view, LayoutConfig{
		PriceWeight:  DefaultPriceWeight,
		VolumeWeight: DefaultVolumeWeight,
		Extra:        extra,
	})
}

func LayoutPanesConfig(w, h float64, precision int, view Viewport, cfg LayoutConfig) Geometry {
	width := PlotWidth(w, h, precision)
	if width == 0 {
		return Geometry{}
	}
	const top = 43.0
	bottom := h - 27.0
	g := Geometry{Width: width, Time: view.Projection(width)}

	if cfg.Maximized != "" {
		switch cfg.Maximized {
		case PricePane:
			g.PriceTop, g.PriceBottom = top, bottom
			return g
		case VolumePane:
			g.VolumeTop, g.VolumeBottom = top, bottom
			return g
		default:
			for _, p := range cfg.Extra {
				if p.ID == cfg.Maximized {
					g.Extra = []PaneBounds{{ID: p.ID, Top: top, Bottom: bottom}}
					return g
				}
			}
		}
	}

	pw := cfg.PriceWeight
	if !Finite(pw) || pw <= 0 {
		pw = DefaultPriceWeight
	}
	vw := cfg.VolumeWeight
	if !Finite(vw) || vw <= 0 {
		vw = DefaultVolumeWeight
	}

	baseMin := 144.0
	if cfg.VolumeCollapsed {
		baseMin = 110.0
	}
	count := min(len(cfg.Extra), max(0, int((h-baseMin)/43)))
	extra := cfg.Extra[:count]

	if len(extra) == 0 {
		if cfg.VolumeCollapsed {
			g.PriceTop, g.PriceBottom = top, bottom
			return g
		}
		g.PriceTop = top
		g.VolumeBottom = bottom
		if pw == DefaultPriceWeight && vw == DefaultVolumeWeight {
			g.VolumeTop = g.VolumeBottom - max(PaneMinVolume, (g.VolumeBottom-g.PriceTop)*.20)
			g.PriceBottom = g.VolumeTop - PaneGap
			return g
		}
		remaining := max(0, bottom-top-PaneGap-PaneMinPrice-PaneMinVolume)
		g.PriceBottom = top + PaneMinPrice + remaining*pw/(pw+vw)
		g.VolumeTop = g.PriceBottom + PaneGap
		return g
	}

	fixed := PaneMinPrice + float64(count)*(PaneGap+PaneMinExtra)
	totalWeight := pw
	if !cfg.VolumeCollapsed {
		fixed += PaneGap + PaneMinVolume
		totalWeight += vw
	}
	for _, p := range extra {
		totalWeight += p.Weight
	}
	remaining := max(0, bottom-top-fixed)
	g.PriceTop = top
	g.PriceBottom = top + PaneMinPrice + remaining*pw/totalWeight
	last := g.PriceBottom
	if !cfg.VolumeCollapsed {
		g.VolumeTop = last + PaneGap
		g.VolumeBottom = g.VolumeTop + PaneMinVolume + remaining*vw/totalWeight
		last = g.VolumeBottom
	}
	g.Extra = make([]PaneBounds, 0, count)
	for _, p := range extra {
		etop := last + PaneGap
		last = etop + PaneMinExtra + remaining*p.Weight/totalWeight
		g.Extra = append(g.Extra, PaneBounds{p.ID, etop, last})
	}
	return g
}

func (g Geometry) VisiblePanes() []PaneBounds {
	if g.Width <= 0 {
		return nil
	}
	out := make([]PaneBounds, 0, 2+len(g.Extra))
	if g.PriceBottom > g.PriceTop {
		out = append(out, PaneBounds{PricePane, g.PriceTop, g.PriceBottom})
	}
	if g.VolumeBottom > g.VolumeTop {
		out = append(out, PaneBounds{VolumePane, g.VolumeTop, g.VolumeBottom})
	}
	for _, p := range g.Extra {
		if p.Bottom > p.Top {
			out = append(out, p)
		}
	}
	return out
}

func (g Geometry) Pane(y float64) string {
	if g.PriceBottom > g.PriceTop && y >= g.PriceTop && y < g.PriceBottom {
		return PricePane
	}
	if g.VolumeBottom > g.VolumeTop && y >= g.VolumeTop && y < g.VolumeBottom {
		return VolumePane
	}
	for _, p := range g.Extra {
		if p.Bottom > p.Top && y >= p.Top && y < p.Bottom {
			return p.ID
		}
	}
	return ""
}
func (g Geometry) Bounds(id string) (PaneBounds, bool) {
	switch id {
	case PricePane:
		return PaneBounds{PricePane, g.PriceTop, g.PriceBottom}, g.Width > 0 && g.PriceBottom > g.PriceTop
	case VolumePane:
		return PaneBounds{VolumePane, g.VolumeTop, g.VolumeBottom}, g.Width > 0 && g.VolumeBottom > g.VolumeTop
	}
	for _, p := range g.Extra {
		if p.ID == id && p.Bottom > p.Top {
			return p, true
		}
	}
	return PaneBounds{}, false
}
func (g Geometry) Top() float64 {
	if g.PriceBottom > g.PriceTop {
		return g.PriceTop
	}
	if g.VolumeBottom > g.VolumeTop {
		return g.VolumeTop
	}
	if len(g.Extra) > 0 {
		return g.Extra[0].Top
	}
	return 0
}
func (g Geometry) Bottom() float64 {
	if n := len(g.Extra); n > 0 {
		return g.Extra[n-1].Bottom
	}
	if g.VolumeBottom > g.VolumeTop {
		return g.VolumeBottom
	}
	if g.PriceBottom > g.PriceTop {
		return g.PriceBottom
	}
	return 0
}

const (
	ScaleModeLinear  uint8 = 0
	ScaleModeLog     uint8 = 1
	ScaleModePercent uint8 = 2
)

type PriceScale struct {
	Low, High float64
	Mode      uint8
	Base      float64
}

func (p PriceScale) isLog() bool {
	return p.Mode == ScaleModeLog && p.Low > 0 && p.High > p.Low && Finite(p.Low) && Finite(p.High)
}

func (p PriceScale) isPercent() bool {
	return p.Mode == ScaleModePercent && p.Base > 0 && Finite(p.Base)
}

func RawPriceScale(s *Store, r Range) PriceScale {
	p, _ := VisibleScales(s, r, true)
	return p
}
func VisibleScales(s *Store, r Range, averages bool) (PriceScale, float64) {
	p := PriceScale{Low: math.Inf(1), High: math.Inf(-1)}
	volume := 0.0
	for i := r.From; i < r.To; i++ {
		b := s.Bar(i)
		p.Low, p.High = min(p.Low, b.Low), max(p.High, b.High)
		volume = max(volume, b.Volume)
		if averages {
			for _, a := range s.Average(i) {
				if !math.IsNaN(a) {
					p.Low, p.High = min(p.Low, a), max(p.High, a)
				}
			}
		}
	}
	return p, volume
}
func ScaleFor(s *Store, r Range, precision int) (p PriceScale, volume float64) {
	p, volume = VisibleScales(s, r, true)
	if !Finite(p.Low) {
		return PriceScale{Low: 0, High: 1}, 0
	}
	pad := (p.High - p.Low) * .08
	if pad == 0 {
		pad = max(math.Abs(p.Low)*.01, math.Pow10(-max(0, min(12, precision))))
	}
	p.Low, p.High = p.Low-pad, p.High+pad
	return p, volume
}

func (p PriceScale) Y(v, top, bottom float64) float64 {
	if p.isLog() {
		if v <= 0 {
			v = p.Low * 1e-6
			if v <= 0 {
				v = math.SmallestNonzeroFloat64
			}
		}
		logLow, logHigh := math.Log10(p.Low), math.Log10(p.High)
		return top + ((logHigh-math.Log10(v))/(logHigh-logLow))*(bottom-top)
	}
	return top + ((p.High-v)/(p.High-p.Low))*(bottom-top)
}
func (p PriceScale) ValueAt(y, top, bottom float64) float64 {
	if p.isLog() {
		logLow, logHigh := math.Log10(p.Low), math.Log10(p.High)
		logV := logHigh - ((y-top)/(bottom-top))*(logHigh-logLow)
		return math.Pow(10, logV)
	}
	return p.High - ((y-top)/(bottom-top))*(p.High-p.Low)
}

```

## File: internal/chartcore/indicator_followup_test.go
```go
package chartcore

import (
	"math"
	"testing"
)

func TestStatelessIndicatorReserveGrowthAndCleanRebuild(t *testing.T) {
	const lookback = 5
	var calls int
	calc := func(in IndicatorInput, v, _ []float64) {
		calls++
		if in.Len() != lookback {
			return
		}
		sum := 0.0
		for i := 0; i < in.Len(); i++ {
			sum += in.Bar(i).Close
		}
		v[1] = sum
		v[0] = in.Current().Close - in.Bar(0).Close
	}
	bars := fixture(1020)
	newSeries := func() *IndicatorSeries { return NewIndicatorSeries(2, 0, lookback, calc) }
	cached := newSeries()
	var s Store
	if err := s.Replace(bars[650:998]); err != nil {
		t.Fatal(err)
	}
	cached.Reset(&s)
	original := &cached.points[0]

	check := func() {
		t.Helper()
		fresh := newSeries()
		fresh.Reset(&s)
		if len(cached.active()) != s.Len()*2 {
			t.Fatalf("exposed reserved space: %d active floats, %d rows", len(cached.active()), s.Len())
		}
		for row := 0; row < s.Len(); row++ {
			for p := range 2 {
				got, want := cached.Value(row, p), fresh.Value(row, p)
				if got != want && !(math.IsNaN(got) && math.IsNaN(want)) {
					t.Fatalf("row %d plot %d: got %v want %v", row, p, got, want)
				}
			}
		}
	}
	prepend := func(page []Bar) {
		t.Helper()
		if err := s.Prepend(page); err != nil {
			t.Fatal(err)
		}
		calls = 0
		cached.Prepend(&s, len(page))
		if calls != min(s.Len(), len(page)+lookback-1) {
			t.Fatalf("recomputed %d rows for page %d", calls, len(page))
		}
		check()
	}
	update := func(bar Bar, expectAppend bool) {
		t.Helper()
		changed, appended, err := s.Update(bar)
		if err != nil || !changed || appended != expectAppend {
			t.Fatalf("update: %v %v %v", changed, appended, err)
		}
		calls = 0
		cached.Update(&s)
		if calls != 1 {
			t.Fatalf("tail recalculation count: %d", calls)
		}
		check()
	}

	prepend(bars[550:650])
	if &cached.points[0] != original || cached.head == 0 || !math.IsNaN(cached.Value(0, 0)) {
		t.Fatal("first page did not reuse the preallocated prefix or leaked a prior row")
	}
	update(bars[998], true)
	edited := bars[998]
	edited.Close, edited.High = edited.Close+2, edited.Close+2
	update(edited, false)
	beforeGrowth := &cached.points[0]
	prepend(bars[240:550])
	if &cached.points[0] == beforeGrowth {
		t.Fatal("fixture did not exhaust the remaining headroom")
	}
	prepend(bars[:240])
	update(bars[999], true)
	editedAgain := bars[999]
	editedAgain.Close, editedAgain.Low = editedAgain.Close-2, editedAgain.Close-2
	update(editedAgain, false)

	if err := s.Replace(nil); err != nil {
		t.Fatal(err)
	}
	cached.Reset(&s)
	if cached.points != nil || cached.head != 0 {
		t.Fatal("cleared series retained its prior prefix")
	}
	prepend(bars[:8])
	update(bars[8], true)
}

```

## File: internal/chartcore/indicator.go
```go
package chartcore

import (
	"math"
	"slices"
)

// IndicatorInput gives a bounded, read-only history ending at the current bar.
// Bar(0) is the oldest available input; there is never a future bar.
type IndicatorInput struct {
	store   *Store
	end     int
	maxBars int
	state   []float64
}

func (i IndicatorInput) Len() int { return min(i.end, i.maxBars) }
func (i IndicatorInput) Bar(n int) Bar {
	if n < 0 || n >= i.Len() {
		panic("indicator bar index out of bounds")
	}
	return i.store.Bar(i.end - i.Len() + n)
}
func (i IndicatorInput) Current() Bar { return i.Bar(i.Len() - 1) }

// PreviousState returns the preceding row's state, or NaN on the first row.
func (i IndicatorInput) PreviousState(index int) float64 { return i.state[index] }

// Calculator writes values and optional next-row state into NaN-filled slices.
type Calculator func(input IndicatorInput, values, state []float64)

type IndicatorSeries struct {
	plots, state, lookback int
	calculate              Calculator
	points, initial        []float64
	head                   int // reserved rows before row zero (only stateless)
}

func NewIndicatorSeries(plots, state, lookback int, calculate Calculator) *IndicatorSeries {
	s := &IndicatorSeries{plots: plots, state: state, lookback: lookback, calculate: calculate, initial: make([]float64, state)}
	for i := range s.initial {
		s.initial[i] = math.NaN()
	}
	return s
}

func (s *IndicatorSeries) active() []float64 {
	return s.points[s.head*(s.plots+s.state):]
}

func (s *IndicatorSeries) Value(row, plot int) float64 {
	return s.active()[row*(s.plots+s.state)+plot]
}

func (s *IndicatorSeries) Reset(store *Store) {
	stride := s.plots + s.state
	n := store.Len() * stride
	if n == 0 {
		s.points, s.head = nil, 0
		return
	}
	if s.state == 0 {
		// Every row will be recalculated, so the active prefix can be
		// repositioned without preserving the old rows.
		s.head = historyReserve(store.Len())
		n += s.head * stride
	} else {
		s.head = 0
	}
	if cap(s.points) < n {
		spare := 0
		if s.state > 0 {
			// Prepending still recalculates recursive values from their
			// new seed. Keep modest room to avoid allocating a second
			// full series when the next history page is small.
			spare = min(1024, max(128, store.Len()/16)) * stride
		}
		s.points = make([]float64, n, n+spare)
	} else {
		s.points = s.points[:n]
	}
	for index := range store.Len() {
		s.row(store, index)
	}
}

func (s *IndicatorSeries) Update(store *Store) {
	i := store.Len() - 1
	stride := s.plots + s.state
	n := (i + 1 + s.head) * stride
	s.points = slices.Grow(s.points, n-len(s.points))[:n]
	s.row(store, i)
}

func (s *IndicatorSeries) Prepend(store *Store, added int) {
	if s.state > 0 {
		// Recursive indicators depend on the new starting point.
		s.Reset(store)
		return
	}
	if added <= 0 {
		return
	}
	if s.head < added {
		reserve := historyReserve(store.Len())
		head := reserve + added
		next := make([]float64, (reserve+store.Len())*s.plots)
		copy(next[head*s.plots:], s.active())
		s.points, s.head = next, head
	}
	s.head -= added
	for i := 0; i < min(store.Len(), added+s.lookback-1); i++ {
		s.row(store, i)
	}
}

func (s *IndicatorSeries) row(store *Store, index int) {
	stride := s.plots + s.state
	start, end := index*stride, (index+1)*stride
	p := s.active()
	previous := s.initial
	if index > 0 {
		previous = p[start-s.state : start : start]
	}
	for j := start; j < end; j++ {
		p[j] = math.NaN()
	}
	values, state := p[start:start+s.plots:start+s.plots], p[start+s.plots:end:end]
	s.calculate(IndicatorInput{store: store, end: index + 1, maxBars: s.lookback, state: previous}, values, state)
	for j := range values {
		if !Finite(values[j]) || math.Abs(values[j]) > 1e200 {
			values[j] = math.NaN()
		}
	}
	for j := range state {
		if !Finite(state[j]) || math.Abs(state[j]) > 1e200 {
			state[j] = math.NaN()
		}
	}
}

```

## File: internal/chartcore/store_test.go
```go
package chartcore

import (
	"errors"
	"math"
	"testing"
)

func fixture(n int) []Bar {
	out := make([]Bar, n)
	for i := range out {
		p := float64(i + 1)
		out[i] = Bar{Timestamp: int64(i) * 60_000, Open: p - .25, High: p + 1, Low: p - 1, Close: p, Volume: 100 * p}
	}
	return out
}

func TestPrependMatchesFreshLoad(t *testing.T) {
	bars := fixture(78)
	var partial, full Store
	if err := partial.Replace(bars[27:]); err != nil {
		t.Fatal(err)
	}
	for _, page := range [][]Bar{bars[14:27], bars[:14]} {
		if err := partial.Prepend(page); err != nil {
			t.Fatal(err)
		}
	}
	if err := full.Replace(bars); err != nil {
		t.Fatal(err)
	}
	if full.Len() != partial.Len() {
		t.Fatal("prepend changed row count")
	}
	for i := range bars {
		if full.Bar(i) != partial.Bar(i) {
			t.Fatalf("row %d changed", i)
		}
		for j, want := range full.Average(i) {
			got := partial.Average(i)[j]
			if want != got && !(math.IsNaN(want) && math.IsNaN(got)) {
				t.Fatalf("average[%d,%d]=%g want %g", i, j, got, want)
			}
		}
	}
	bars[0].Close = 999
	if partial.Bar(0).Close != 1 {
		t.Fatal("history page aliases caller's slice")
	}
}

func TestRejectedBatchLeavesHistoryAndIndicatorsUnchanged(t *testing.T) {
	bars := fixture(46)
	var s Store
	if err := s.Replace(bars[20:]); err != nil {
		t.Fatal(err)
	}
	before := s.Bar(0)
	lastIndex := s.Len() - 1
	beforeMA := s.Average(lastIndex)
	bad := [][]Bar{
		{bars[4], bars[3]},
		{bars[4], bars[4]},
		{bars[19], bars[20]},
		{{Timestamp: 0, High: math.NaN()}},
		{{Timestamp: 0, Open: math.Inf(1)}},
		{{Timestamp: 0, Volume: -1}},
		{{Timestamp: 0, Open: 1, High: 0}},
	}
	want := []error{ErrBarOrder, ErrBarOrder, ErrBarOrder, ErrInvalidBar, ErrInvalidBar, ErrInvalidBar, ErrInvalidBar}
	for i, b := range bad {
		if err := s.Prepend(b); !errors.Is(err, want[i]) {
			t.Fatalf("bad page %d: %v want %v", i, err, want[i])
		}
		if s.Len() != 26 || s.Bar(0) != before || s.Average(lastIndex) != beforeMA {
			t.Fatalf("bad page %d mutated old store", i)
		}
	}
	if err := s.Replace(bad[0]); !errors.Is(err, ErrBarOrder) || s.Len() != 26 {
		t.Fatal("invalid reset mutated store")
	}
	if err := s.Prepend(nil); err != nil || s.Len() != 26 {
		t.Fatal("empty prepend is not a no-op")
	}
}

func TestAverageWarmupAndIdempotentTailUpdate(t *testing.T) {
	bars := fixture(25)
	var s Store
	if err := s.Replace(bars); err != nil {
		t.Fatal(err)
	}
	for j, p := range AveragePeriods() {
		if !math.IsNaN(s.Average(p - 2)[j]) || math.IsNaN(s.Average(p - 1)[j]) {
			t.Fatalf("MA%d warmup", p)
		}
	}
	if got := s.Average(24); got != [3]float64{23, 20.5, 15.5} {
		t.Fatalf("last MA before edit = %v", got)
	}
	b := bars[24]
	b.Close, b.High = 30, 30
	changed, appended, err := s.Update(b)
	if err != nil || !changed || appended || s.Len() != 25 {
		t.Fatalf("replacement = %v %v %v", changed, appended, err)
	}
	if got := s.Average(24); got != [3]float64{24, 21, 15.75} {
		t.Fatalf("last MA after edit = %v", got)
	}
	if changed, appended, err := s.Update(b); err != nil || changed || appended {
		t.Fatalf("identical update = %v %v %v", changed, appended, err)
	}
	if changed, appended, err := s.Update(bars[12]); !errors.Is(err, ErrBarOrder) || changed || appended {
		t.Fatalf("old update = %v %v %v", changed, appended, err)
	}
	b.Timestamp++
	if changed, appended, err := s.Update(b); err != nil || !changed || !appended || s.Len() != 26 {
		t.Fatalf("new update = %v %v %v", changed, appended, err)
	}
}

func BenchmarkVisibleScale100K(b *testing.B) {
	var s Store
	if err := s.Replace(fixture(100_000)); err != nil {
		b.Fatal(err)
	}
	r := Range{99_750, 100_000}
	b.ReportAllocs()
	for b.Loop() {
		ScaleFor(&s, r, 2)
	}
}

func TestHistoryReserveGrowthWithAppendReplaceAndTimestampIndex(t *testing.T) {
	bars := fixture(820)
	var got, want Store
	if err := got.Replace(bars[610:800]); err != nil {
		t.Fatal(err)
	}
	originalBacking := &got.bars[0]
	if err := got.Prepend(bars[420:610]); err != nil {
		t.Fatal(err)
	}
	if &got.bars[0] != originalBacking {
		t.Fatal("first page displaced the reserved store")
	}
	if idx, ok := got.Index(bars[419].Timestamp); ok || idx != 0 {
		t.Error("unused headroom leaked into timestamp index")
	}
	if err := got.Prepend(bars[:420]); err != nil {
		t.Fatal(err)
	}
	if &got.bars[0] == originalBacking {
		t.Fatal("expected page to exhaust the reserve")
	}
	for _, b := range bars[800:] {
		if _, created, err := got.Update(b); err != nil || !created {
			t.Fatalf("append: %v %v", created, err)
		}
	}
	tail := &bars[len(bars)-1]
	tail.Close, tail.High = tail.Close+2, tail.Close+2
	if _, created, err := got.Update(*tail); err != nil || created {
		t.Fatalf("replace tail: %v %v", created, err)
	}
	if err := want.Replace(bars); err != nil {
		t.Fatal(err)
	}
	for i, b := range bars {
		if j, ok := got.Index(b.Timestamp); !ok || i != j || got.Bar(i) != want.Bar(i) {
			t.Fatalf("row/index %d -> %d, %v", i, j, ok)
		}
		for j, a := range got.Average(i) {
			w := want.Average(i)[j]
			if a != w && !(math.IsNaN(a) && math.IsNaN(w)) {
				t.Fatalf("MA[%d][%d] = %g want %g", i, j, a, w)
			}
		}
	}
	if err := got.Replace(nil); err != nil || got.Len() != 0 || got.head != 0 {
		t.Fatalf("clear retained data: %d %v", got.Len(), err)
	}
	if err := got.Prepend(bars[:1]); err != nil || got.Bar(0) != bars[0] {
		t.Fatalf("prepend into cleared store: %v", err)
	}
}

```

## File: internal/chartcore/store.go
```go
// Package chartcore owns market data, viewport math, and plot geometry.
// It does not depend on NSGo, native graphics, or an external data feed.
package chartcore

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// Bar is one OHLCV record. Timestamp is the opening time in Unix milliseconds.
type Bar struct {
	Timestamp                      int64
	Open, High, Low, Close, Volume float64
}

var (
	ErrInvalidBar = errors.New("invalid OHLCV bar")
	ErrBarOrder   = errors.New("bar timestamps must strictly increase without overlap")
)

const (
	AverageCount   = 3
	longestAverage = 20
	// Bound finite input to a range where the price projection and
	// bounded moving-average sums cannot overflow.
	maxMagnitude = 1e100
)

func AveragePeriods() [AverageCount]int { return [AverageCount]int{5, 10, longestAverage} }
func Finite(v float64) bool             { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func (b Bar) validate() error {
	for _, v := range [...]float64{b.Open, b.High, b.Low, b.Close, b.Volume} {
		if !Finite(v) || math.Abs(v) > maxMagnitude {
			return ErrInvalidBar
		}
	}
	if b.High < max(b.Open, b.Close) || b.Low > min(b.Open, b.Close) || b.Volume < 0 {
		return ErrInvalidBar
	}
	return nil
}

func validateBatch(bars []Bar) error {
	for i, b := range bars {
		if err := b.validate(); err != nil {
			return fmt.Errorf("bar %d: %w", i, err)
		}
		if i > 0 && b.Timestamp <= bars[i-1].Timestamp {
			return fmt.Errorf("bar %d: %w", i, ErrBarOrder)
		}
	}
	return nil
}

// Store alone owns its history and indicator arrays. No operation mutates
// either until validation succeeds.
type Store struct {
	bars     []Bar
	averages [][AverageCount]float64
	head     int // unused slots before logical bar 0
}

func (s *Store) Len() int                            { return len(s.bars) - s.head }
func (s *Store) Bar(i int) Bar                       { return s.bars[s.head:][i] }
func (s *Store) Average(i int) [AverageCount]float64 { return s.averages[s.head:][i] }

func (s *Store) Replace(bars []Bar) error {
	if err := validateBatch(bars); err != nil {
		return err
	}
	if len(bars) == 0 {
		*s = Store{}
		return nil
	}
	// Reserve a prefix once so the first small history page, not just
	// later pages, avoids moving the loaded history.
	s.head = historyReserve(len(bars))
	s.bars = make([]Bar, s.head+len(bars))
	s.averages = make([][AverageCount]float64, len(s.bars))
	copy(s.bars[s.head:], bars)
	for i := range s.Len() {
		s.calculate(i)
	}
	return nil
}

// Reserve proportional headroom to amortize repeated prepends, with a
// small floor for demo-sized histories. Unused head slots are never exposed.
func historyReserve(rows int) int { return max(256, rows/8) }

func (s *Store) Prepend(bars []Bar) error {
	if len(bars) == 0 {
		return nil
	}
	if err := validateBatch(bars); err != nil {
		return err
	}
	if s.Len() > 0 && bars[len(bars)-1].Timestamp >= s.Bar(0).Timestamp {
		return ErrBarOrder
	}

	added := len(bars)
	if s.head < added {
		count := s.Len() + added
		reserve := historyReserve(count)
		newBars := make([]Bar, count+reserve)
		newAverages := make([][AverageCount]float64, len(newBars))
		copy(newBars[reserve+added:], s.bars[s.head:])
		copy(newAverages[reserve+added:], s.averages[s.head:])
		s.bars, s.averages, s.head = newBars, newAverages, reserve+added
	}
	s.head -= added
	copy(s.bars[s.head:], bars)
	// Only the inserted rows and the old indicator warm-up prefix
	// can acquire newly available inputs.
	for i := 0; i < min(s.Len(), added+longestAverage-1); i++ {
		s.calculate(i)
	}
	return nil
}

// Update returns changed and appended separately. Repeating an identical
// last row does not invalidate the UI; a replacement recalculates only it.
func (s *Store) Update(b Bar) (changed, appended bool, err error) {
	if err := b.validate(); err != nil {
		return false, false, err
	}
	n := s.Len()
	if n > 0 {
		switch last := s.Bar(n - 1); {
		case b.Timestamp < last.Timestamp:
			return false, false, ErrBarOrder
		case b == last:
			return false, false, nil
		case b.Timestamp == last.Timestamp:
			s.bars[s.head+n-1] = b
			s.calculate(n - 1)
			return true, false, nil
		}
	}
	s.bars = append(s.bars, b)
	s.averages = append(s.averages, [AverageCount]float64{})
	s.calculate(n)
	return true, true, nil
}

func (s *Store) calculate(i int) {
	// Bounded direct sums avoid accumulated drift and make a tail update
	// or prepend produce the same values as a clean full load.
	for j, p := range AveragePeriods() {
		if i+1 < p {
			s.averages[s.head+i][j] = math.NaN()
			continue
		}
		sum := 0.0
		for k := i + 1 - p; k <= i; k++ {
			sum += s.Bar(k).Close
		}
		s.averages[s.head+i][j] = sum / float64(p)
	}
}

// Index resolves an exact timestamp; missing sessions are not synthesized.
func (s *Store) Index(ts int64) (int, bool) {
	return slices.BinarySearchFunc(s.bars[s.head:], ts, func(b Bar, t int64) int {
		if b.Timestamp < t {
			return -1
		}
		if b.Timestamp > t {
			return 1
		}
		return 0
	})
}

// Validate checks a history batch without taking ownership.
func Validate(bars []Bar) error { return validateBatch(bars) }

```

## File: internal/chartcore/ticks_test.go
```go
package chartcore

import (
	"math"
	"slices"
	"testing"
)

func TestPriceTicksAlignedAndBounded(t *testing.T) {
	got, n := PriceTicks(PriceScale{Low: -3.5, High: 14.3}, 5, .01)
	if !slices.Equal(got[:n], []float64{0, 5, 10}) {
		t.Fatalf("not on the expected grid: %v", got[:n])
	}
	for _, p := range []PriceScale{
		{Low: 1e15, High: math.Nextafter(1e15, math.Inf(1))},
		{Low: 1e100, High: math.Nextafter(1e100, math.Inf(1))},
		{Low: -math.MaxFloat64, High: math.MaxFloat64},
		{Low: 0, High: math.SmallestNonzeroFloat64},
		{Low: 42, High: 42},
		{Low: .004001, High: .004003},
	} {
		values, size := PriceTicks(p, 77, 0)
		if size < 1 || size > 5 {
			t.Fatalf("count %d for %v", size, p)
		}
		for i, tick := range values[:size] {
			if !Finite(tick) || tick < p.Low || tick > p.High || (i > 0 && tick <= values[i-1]) {
				t.Fatalf("invalid ticks for %v: %v", p, values[:size])
			}
		}
	}
	for _, p := range []PriceScale{{Low: math.NaN(), High: 1}, {Low: 2, High: 1}, {Low: 0, High: math.Inf(1)}} {
		if _, count := PriceTicks(p, 5, 0); count != 0 {
			t.Fatalf("invalid scale generated ticks: %v", p)
		}
	}
}

func TestPriceTicksOrdinaryPrecisionAndBoundedFallback(t *testing.T) {
	for _, tc := range []struct {
		low, high, minStep float64
		limit              int
		want               []float64
	}{
		{10.1, 19.9, .01, 4, []float64{12.5, 15, 17.5}},
		{100.2, 109.8, .01, 5, []float64{102, 104, 106, 108}},
		//  The 5-unit grid has only one
		// visible point although a 2.5 grid can yield two.
		{4.2, 9.9, .01, 2, []float64{5, 7.5}},
		{10.001, 10.004, .01, 5, []float64{10.0025}},
		{math.Copysign(0, -1), math.Copysign(0, -1), .01, 4, []float64{0}},
	} {
		ticks, n := PriceTicks(PriceScale{Low: tc.low, High: tc.high}, tc.limit, tc.minStep)
		if !slices.Equal(ticks[:n], tc.want) || (ticks[0] == 0 && math.Signbit(ticks[0])) {
			t.Errorf("[%g,%g] budget %d: got %v, want %v", tc.low, tc.high, tc.limit, ticks[:n], tc.want)
		}
	}
}

```

## File: internal/chartcore/ticks.go
```go
package chartcore

import "math"

// PriceTicks returns at most limit in-range ticks on a human-readable grid.
// Integer-indexed candidates bound work even when a tick is smaller than
// one ULP at the axis magnitude; the fallback requires no continuation.
func PriceTicks(scale PriceScale, limit int, minStep float64) (ticks [5]float64, count int) {
	low, high := scale.Low, scale.High
	if limit <= 0 || !Finite(low) || !Finite(high) || low > high {
		return
	}
	if scale.isLog() {
		return logPriceTicks(low, high, min(limit, len(ticks)), minStep)
	}
	if scale.isPercent() {
		return percentPriceTicks(low, high, scale.Base, min(limit, len(ticks)))
	}
	return linearPriceTicks(low, high, limit, minStep)
}

func logPriceTicks(low, high float64, limit int, minStep float64) (ticks [5]float64, count int) {
	if limit == 1 || low == high {
		ticks[0] = math.Pow(10, (math.Log10(low)+math.Log10(high))/2)
		return ticks, 1
	}
	logLow, logHigh := math.Log10(low), math.Log10(high)
	span := logHigh - logLow
	if span < 0.6 {
		return linearPriceTicks(low, high, limit, minStep)
	}
	minExp := int(math.Floor(logLow))
	maxExp := int(math.Ceil(logHigh))
	// Choose nice multipliers based on decade span so ticks fit comfortably.
	multipliers := []float64{1, 2, 5}
	if span > 2.5 {
		multipliers = []float64{1}
	}
	var cands []float64
	for exp := minExp; exp <= maxExp && len(cands) < 64; exp++ {
		decade := math.Pow10(exp)
		for _, m := range multipliers {
			v := m * decade
			if v >= low && v <= high && Finite(v) {
				cands = append(cands, v)
			}
		}
	}
	if len(cands) >= 2 {
		if len(cands) <= limit {
			for _, v := range cands {
				ticks[count] = v
				count++
			}
			return
		}
		for i := range limit {
			idx := i * (len(cands) - 1) / (limit - 1)
			v := cands[idx]
			if count == 0 || v > ticks[count-1] {
				ticks[count] = v
				count++
			}
		}
		return
	}
	// Fallback: evenly spaced in log10 space.
	for i := range limit {
		frac := float64(i+1) / float64(limit+1)
		v := math.Pow(10, logLow+span*frac)
		if Finite(v) && v >= low && v <= high {
			ticks[count] = v
			count++
		}
	}
	if count == 0 {
		ticks[0] = math.Pow(10, (logLow+logHigh)/2)
		return ticks, 1
	}
	return
}

func percentPriceTicks(low, high, base float64, limit int) (ticks [5]float64, count int) {
	pLow := (low/base - 1) * 100
	pHigh := (high/base - 1) * 100
	if !Finite(pLow) || !Finite(pHigh) || pLow > pHigh {
		return linearPriceTicks(low, high, limit, 0)
	}
	pTicks, n := linearPriceTicks(pLow, pHigh, limit, 0)
	for i := range n {
		v := base * (1 + pTicks[i]/100)
		if Finite(v) {
			v = min(high, max(low, v))
			if count == 0 || v > ticks[count-1] {
				ticks[count] = v
				count++
			}
		}
	}
	if count == 0 {
		ticks[0] = min(high, max(low, base))
		return ticks, 1
	}
	return
}

func linearPriceTicks(low, high float64, limit int, minStep float64) (ticks [5]float64, count int) {
	center := 0 + min(high, max(low, low/2+high/2))
	if limit == 1 || low == high {
		ticks[0] = center
		return ticks, 1
	}
	limit = min(limit, len(ticks))
	target := (high - low) / float64(limit)
	if Finite(minStep) {
		target = max(target, minStep)
	} else {
		minStep = 0
	}
	if target > 0 && Finite(target) {
		base := math.Pow(10, math.Floor(math.Log10(target)))
		if base > 0 && Finite(base) {
			// Divide by the label budget, not one fewer: the grid is
			// clipped to the domain, so neither edge is necessarily a tick.
			unit := target / base
			lower, step := .5*base, 10*base
			for _, nice := range [...]float64{1, 2, 2.5, 5} {
				if unit <= nice {
					step = nice * base
					break
				}
				lower = nice * base
			}
			ticks, count = priceGrid(low, high, step, limit)
			if count < 2 && lower >= minStep && lower < step {
				if dense, n := priceGrid(low, high, lower, limit); n > count {
					ticks, count = dense, n
				}
			}
		}
	}
	if count == 0 {
		ticks[0] = center
		return ticks, 1
	}
	return
}

func priceGrid(low, high, step float64, limit int) (ticks [5]float64, count int) {
	if step <= 0 || !Finite(step) {
		return
	}
	first, last := math.Ceil(low/step), math.Floor(high/step)
	if !Finite(first) || !Finite(last) || first > last {
		return
	}
	// In an aligned interval there can be one extra candidate, or more
	// when using the smaller fallback step. Center the bounded selection
	// instead of dropping every extra tick from the upper edge.
	if extra := last - first + 1 - float64(limit); Finite(extra) && extra > 0 {
		first += math.Floor(extra / 2)
	}
	for i := 0; i < limit; i++ {
		v := (first + float64(i)) * step
		if !Finite(v) || v > high || (count > 0 && v <= ticks[count-1]) {
			break
		}
		if v >= low {
			ticks[count] = 0 + v
			count++
		}
	}
	return
}

```

## File: internal/chartcore/viewport_test.go
```go
package chartcore

import (
	"math"
	"math/rand/v2"
	"testing"
)

func TestFractionalAnchorAfterTwoPrependsAndLiveAppend(t *testing.T) {
	var v Viewport
	v.Reset(300)
	v.Resize(782)
	v.Pan(-70.375)
	p := v.Projection(v.Width())
	i, ok := p.Pick(317.125)
	if !ok {
		t.Fatal("fixture lacks center anchor")
	}
	x := p.Center(i)
	for _, n := range []int{15, 30} {
		v.Prepend(n)
		i += n
		q := v.Projection(v.Width())
		got, ok := q.Pick(x)
		if !ok || got != i || math.Abs(q.Center(i)-x) > 1e-9 {
			t.Fatalf("prepend anchor = index %d (want %d), x %g (want %g)", got, i, q.Center(i), x)
		}
	}
	v.Append()
	if q := v.Projection(v.Width()); v.Following() || math.Abs(q.Center(i)-x) > 1e-9 {
		t.Fatal("live append moved historical viewport")
	}
	v.Latest()
	v.Append()
	if r := v.Projection(v.Width()).Visible(); !v.Following() || r.To != 347 {
		t.Fatalf("did not follow tail: %+v", r)
	}
}

func TestResizeClampingDoesNotSilentlyEnableFollow(t *testing.T) {
	var v Viewport
	v.Reset(100)
	v.Resize(400)
	v.Pan(-30)
	v.Resize(1100)
	if v.Following() {
		t.Fatal("resize should not implicitly follow")
	}
	v.Resize(400)
	v.Pan(-10)
	v.Append()
	if v.Following() {
		t.Fatal("historical state was lost")
	}
}

func TestZoomUsesPointerAnchorAndProjectionRoundTrips(t *testing.T) {
	random := rand.New(rand.NewPCG(29, 81))
	for trial := 0; trial < 500; trial++ {
		width := 300 + random.Float64()*1000
		pos := random.Float64() * width
		var v Viewport
		v.Reset(2000)
		v.Resize(width)
		v.Pan(-300)
		old := v.Projection(width)
		u := old.U(pos)
		v.Zoom(11+random.Float64()*19, pos)
		z := v.Projection(width)
		if math.Abs(z.X(u)-pos) > 1e-9 {
			t.Fatalf("zoom moved the pointer: %g != %g", z.X(u), pos)
		}
		for i := z.Visible().From; i < z.Visible().To; i++ {
			x := z.Center(i)
			if x < 0 || x >= width {
				continue
			} // A partially clipped edge has no visible center.
			if got, ok := z.Pick(x); !ok || got != i {
				t.Fatalf("pick(%g) = %v,%v want %d", x, got, ok, i)
			}
		}
	}
}

func TestEmptyAndShortHistory(t *testing.T) {
	var v Viewport
	v.Reset(0)
	v.Resize(500)
	empty := v.Projection(500)
	if empty.Visible() != (Range{}) {
		t.Fatal("empty range")
	}
	if _, ok := empty.Pick(450); ok {
		t.Fatal("pick in empty series")
	}
	v.Prepend(2)
	p := v.Projection(500)
	if p.Visible() != (Range{0, 2}) || p.Center(1) != 495 {
		t.Fatalf("short history: %+v %g", p.Visible(), p.Center(1))
	}
	if _, ok := p.Pick(23); ok {
		t.Fatal("left padding is not a candle")
	}
	if _, ok := p.Pick(500); ok {
		t.Fatal("right axis is not a candle")
	}
	if i, ok := p.Pick(499.25); !ok || i != 1 {
		t.Fatalf("last candle boundary: %v %v", i, ok)
	}
}

func TestScaleFlatNegativeAndZeroVolume(t *testing.T) {
	var s Store
	if err := s.Replace([]Bar{{Timestamp: 1, Open: -5, High: -5, Low: -5, Close: -5}}); err != nil {
		t.Fatal(err)
	}
	p, volume := ScaleFor(&s, Range{0, 1}, 0)
	if p.Low != -6 || p.High != -4 || volume != 0 {
		t.Fatalf("flat scale %+v volume %g", p, volume)
	}
	for _, v := range []float64{-6, -5.2, -5, -4.9, -4} {
		if got := p.ValueAt(p.Y(v, 45, 315), 45, 315); math.Abs(got-v) > 1e-9 {
			t.Fatalf("price round trip %g = %g", v, got)
		}
	}
	if err := s.Replace([]Bar{
		{Timestamp: 1, Open: 10, High: 100, Low: 10, Close: 10},
		{Timestamp: 2, Open: 10, High: 10.5, Low: 9.5, Close: 10, Volume: 15},
	}); err != nil {
		t.Fatal(err)
	}
	p, volume = ScaleFor(&s, Range{1, 2}, 2)
	if p.Low != 9.42 || p.High != 10.58 || volume != 15 {
		t.Fatalf("screen-off data affected scale: %+v, volume %g", p, volume)
	}
}

func TestRightOffsetEffectiveGapKeepsLatestAtRightZoom(t *testing.T) {
	var v Viewport
	v.Resize(100)
	v.Reset(100)
	v.SetRightOffset(10)
	v.Zoom(20, 100)
	if got := v.Projection(100).Visible(); got != (Range{99, 100}) || !v.Following() {
		t.Fatalf("narrow zoom lost its real bar or follow mode: %+v", got)
	}
	v.Zoom(10, 100) // the gap changes from four slots to nine
	p := v.Projection(100)
	if !v.Following() || p.Visible() != (Range{99, 100}) || p.Center(99) != 5 {
		t.Fatalf("right-edge zoom dropped follow or shifted past the last candle: %+v", p)
	}
	if _, ok := p.Pick(15); ok {
		t.Fatal("blank future slot is pickable")
	}
	v.Append()
	if p := v.Projection(100); p.Visible() != (Range{100, 101}) || p.Center(100) != 5 {
		t.Fatalf("append after right zoom failed to follow: %+v", p)
	}
}

func TestRightOffsetHistoryAnchorAndReset(t *testing.T) {
	var v Viewport
	v.Resize(300)
	v.Reset(500)
	v.SetRightOffset(8)
	v.Pan(-200)
	old := v.Projection(300)
	i, ok := old.Pick(150)
	if !ok {
		t.Fatal("fixture has no anchor")
	}
	x := old.Center(i)
	v.Zoom(12, x)
	v.Prepend(40)
	v.Append()
	if got := v.Projection(300).Center(i + 40); math.Abs(got-x) > 1e-9 || v.Following() {
		t.Fatalf("historical anchor drifted: want %g got %g, following %v", x, got, v.Following())
	}
	v.Resize(60)
	if v.Following() {
		t.Fatal("resize made history follow")
	}
	v.Reset(0)
	if v.RightOffset() != 8 || v.Projection(60).Visible() != (Range{}) {
		t.Fatal("empty chart lost retained configuration or invented bars")
	}
	v.Reset(1)
	p := v.Projection(60)
	if p.Visible() != (Range{0, 1}) {
		t.Fatal("narrow chart hid the only bar")
	}
	if v.SetRightOffset(math.NaN()) || v.SetRightOffset(math.Inf(1)) || v.RightOffset() != 8 {
		t.Fatal("accepted a non-finite offset")
	}
	if !v.SetRightOffset(-1) || v.RightOffset() != 0 ||
		!v.SetRightOffset(1000) || v.RightOffset() != 200 {
		t.Fatal("invalid offset clamp")
	}
}

func TestWheelZoomInsideTrailingWhitespaceCannotLoseFollow(t *testing.T) {
	var v Viewport
	v.Resize(1000)
	v.Reset(300)
	v.SetRightOffset(8)
	if _, ok := v.Projection(1000).Pick(980); ok {
		t.Fatal("fixture must be in the gap")
	}
	v.Zoom(15, 980)
	if !v.Following() {
		t.Fatal("wheel zoom inside blank space lost live following")
	}
	v.Pan(-100)
	v.Zoom(20, 980)
	if v.Following() {
		t.Fatal("historical wheel zoom unexpectedly re-entered live following")
	}
}

```

## File: internal/chartcore/viewport.go
```go
package chartcore

import "math"

const (
	defaultSpace = 10.0
	minSpace     = 2.0
	maxSpace     = 36.0
)

// Range uses zero-based indices with To excluded.
type Range struct{ From, To int }

// Viewport stores continuous series coordinates. Bars are equal-width
// ordinal units even when sessions have gaps. Following is explicit: a
// clamp caused by resizing does not turn historical inspection into follow.
type Viewport struct {
	count                           int
	width, left, space, rightOffset float64
	follow                          bool
}

func (v *Viewport) Reset(count int) {
	v.count, v.space, v.follow = count, defaultSpace, true
	v.clamp()
}

// SetRightOffset configures blank ordinal slots to the right of the series.
func (v *Viewport) SetRightOffset(bars float64) bool {
	if !Finite(bars) {
		return false
	}
	bars = min(200, max(0, bars))
	if v.rightOffset == bars {
		return false
	}
	v.rightOffset = bars
	v.clamp()
	return true
}

func (v Viewport) RightOffset() float64 { return v.rightOffset }

func (v *Viewport) Latest() bool {
	old := *v
	v.follow = true
	v.clamp()
	return *v != old
}

func (v *Viewport) Prepend(added int) {
	if added <= 0 {
		return
	}
	if v.count == 0 {
		v.Reset(added)
		return
	}
	v.count += added
	v.left += float64(added)
	v.clamp()
}

func (v *Viewport) Append() {
	if v.count == 0 {
		v.Reset(1)
		return
	}
	v.count++
	v.clamp()
}

func (v *Viewport) Resize(width float64) bool {
	if !Finite(width) || width < 0 {
		return false
	}
	if width == v.width {
		return false
	}
	if v.space <= 0 {
		v.space = defaultSpace
	}
	mid := v.left + (v.width/v.space)/2
	v.width = width
	v.left = mid - (width/v.space)/2
	v.clamp()
	return true
}

func (v *Viewport) Pan(bars float64) bool {
	if !Finite(bars) || bars == 0 || v.count == 0 || v.width <= 0 {
		return false
	}
	lo, hi := v.limits()
	next := min(hi, max(lo, v.left+bars))
	if next == v.left && !(bars > 0 && next == hi && !v.follow) {
		return false
	}
	v.left, v.follow = next, bars > 0 && next == hi
	return true
}

func (v *Viewport) Zoom(space, x float64) bool {
	if v.width <= 0 || v.count == 0 || !Finite(space) || !Finite(x) {
		return false
	}
	space = min(maxSpace, max(minSpace, space))
	if space == v.space {
		return false
	}
	x = min(v.width, max(0, x))
	anchor := v.left + x/v.space
	v.space = space
	lo, hi := v.limits()
	if v.follow && (x == v.width || snapIndex(anchor) >= float64(v.count)) {
		// Whitespace has no real time anchor. Stick to the newest bar
		// when zooming at the edge or within the trailing blank slots.
		v.left = hi
		return true
	}
	v.left = anchor - x/space
	// Reaching the edge due solely to zoom does not opt a historical
	// view back into following. An anchored zoom away from the edge
	// does stop following so the cursor target remains stable.
	v.left = min(hi, max(lo, v.left))
	v.follow = v.follow && v.left == hi
	return true
}

// FocusRange zooms to display bars [from, to] inclusive and exits follow mode.
func (v *Viewport) FocusRange(from, to int) bool {
	if v.width <= 0 || v.count == 0 || from < 0 || to >= v.count || to <= from {
		return false
	}
	old := *v
	span := float64(to - from + 1)
	v.space = min(maxSpace, max(minSpace, v.width/span))
	v.left = float64(from)
	v.follow = false
	v.clamp()
	return *v != old
}

func (v Viewport) limits() (lo, hi float64) {
	if v.count == 0 || v.space <= 0 {
		return 0, 0
	}
	span := v.width / v.space
	effectiveGap := min(v.rightOffset, max(0, span-1))
	hi = float64(v.count) + effectiveGap - span
	return min(0, hi), hi
}

func (v *Viewport) clamp() {
	lo, hi := v.limits()
	if v.follow {
		v.left = hi
	} else {
		v.left = min(hi, max(lo, v.left))
	}
}

func (v Viewport) Following() bool { return v.follow }
func (v Viewport) Space() float64  { return v.space }
func (v Viewport) Width() float64  { return v.width }

func (v Viewport) Projection(width float64) Projection {
	v.Resize(width)
	return Projection{left: v.left, space: v.space, width: v.width, count: v.count}
}

// Projection is the shared X transform for the candle, volume, and cursor
// layers. Indices denote centers. Screen positions use logical points.
type Projection struct {
	left, space, width float64
	count              int
}

func (p Projection) Space() float64           { return p.space }
func (p Projection) Center(index int) float64 { return p.X(float64(index) + .5) }
func (p Projection) X(u float64) float64      { return (u - p.left) * p.space }
func (p Projection) U(x float64) float64      { return p.left + x/p.space }

func (p Projection) Visible() Range {
	if p.width <= 0 || p.space <= 0 || p.count == 0 {
		return Range{}
	}
	start := max(0, min(p.count, int(math.Floor(snapIndex(p.left)))))
	end := max(start, min(p.count, int(math.Ceil(snapIndex(p.U(p.width))))))
	return Range{start, end}
}

func (p Projection) Pick(x float64) (int, bool) {
	if !Finite(x) || p.space <= 0 || x < 0 || x >= p.width {
		return 0, false
	}
	i := int(math.Floor(snapIndex(p.U(x))))
	if i < 0 || i >= p.count {
		return 0, false
	}
	return i, true
}

func snapIndex(value float64) float64 {
	integer := math.Round(value)
	if math.Abs(value-integer) < 1e-10 {
		return integer
	}
	return value
}

// Slice translates a chart's horizontal projection into a retained drawing
// whose origin can be placed independently under the clipped viewport.
func (p Projection) Slice(left, width float64) Projection {
	p.left, p.width = left, width
	return p
}

```

