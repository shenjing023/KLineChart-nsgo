# Project Structure

- audit_regression_test.go
- builtins.go
- chart_history_test.go
- chart_session_test.go
- chart_test.go
- chart.go
- complete_test.go
- crosshair.go
- go.mod
- indicator.go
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
- series.go
- style.go
- workstation_features_test.go
- .github/workflows/ci.yml
- docs/AUDIT-FOLLOW-UP.md
- docs/AUDIT-IMPLEMENTATION.md
- docs/COMPATIBILITY.md
- docs/INTEGRATION.md
- docs/PERFORMANCE.md
- docs/PROJECT-SPEC.md
- docs/ROADMAP.md
- examples/basic/main_test.go
- examples/basic/main.go
- examples/basic/nsgo.yaml
- examples/workstation/csv.go
- examples/workstation/drawings.go
- examples/workstation/live_test.go
- examples/workstation/live.go
- examples/workstation/main_test.go
- examples/workstation/main.go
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
	scope               *core.Scope
	options             Options
	priceStyle          PriceStyle
	theme               Theme
	precision           int
	hideDefaultAverages bool
	data                chartcore.Store
	window              chartcore.Viewport
	revision            *core.Signal[uint64]
	plotRevision        *core.Signal[uint64]
	tailRevision        *core.Signal[uint64]
	cursor              *core.Signal[cursor]
	cursorFrame         *core.Memo[cursorFrame]
	cursorDetails       *core.Memo[cursorContent]
	cursorReadout       *core.Memo[indicatorReadout]
	cursorInk           *core.Signal[core.Color]
	appearance          *core.Signal[uint64]
	slide               *core.Signal[*panSlab]
	env                 *core.Env
	bounds              core.Size
	layoutRevision      *core.Signal[uint64]
	dataRevision        *core.Signal[uint64]
	registry            map[string]IndicatorDefinition
	indicators          []indicatorInstance
	panes               []PaneOptions
	drawing             drawingState
	series              Series
	generation          uint64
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
		revision: core.NewSignal(cx, uint64(0)), tailRevision: core.NewSignal(cx, uint64(0)), cursor: core.NewSignal(cx, cursor{})}
	c.plotRevision = core.NewSignal(cx, uint64(0))
	c.layoutRevision = core.NewSignal(cx, uint64(0))
	c.dataRevision = core.NewSignal(cx, uint64(0))
	c.drawing.revision = core.NewSignal(cx, uint64(0))
	c.slide = core.NewSignal[*panSlab](cx, nil)
	c.env = cx.Env()
	c.cursorInk = core.NewSignal(cx, c.theme.Cursor)
	c.appearance = core.NewSignal(cx, uint64(0))
	c.cursorFrame = core.NewMemo(cx, c.makeCursorFrame)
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
	c.slide.Set(nil)
	c.plotRevision.Update(func(n uint64) uint64 { return n + 1 })
	c.invalidateFrame()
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
		c.window.Prepend(len(bars))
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
	var limits chartcore.PriceScale
	var volume float64
	var scales map[PaneID]chartcore.PriceScale
	var patchTail bool
	if n > 0 && r.To == n && b.Timestamp == c.data.Bar(n-1).Timestamp && b != c.data.Bar(n-1) {
		// Same-period ticks that don't change either axis can repaint only
		// the narrow retained Canvas for the newest bar and its MA edge.
		_, patchTail = tailRegionFor(c.geometry(c.bounds), n)
		if patchTail {
			limits, volume, scales = c.paneScales(c.geometry(c.bounds), r)
		}
	}
	changed, appended, err := c.data.Update(b)
	if err != nil || !changed {
		return err
	}
	for _, in := range c.indicators {
		in.series.Update(&c.data)
	}
	if appended {
		c.window.Append()
	}
	c.dataChanged()
	after := c.window.Projection(c.window.Width())
	if tile := c.slide.Get(); tile != nil && (appended && c.window.Following() || tile.geometry.Time.Visible().To >= c.data.Len()-1) {
		c.invalidate()
		return nil
	}
	// A tick outside the displayed interval cannot change candle geometry,
	// visible indicators or the hovered tooltip. Keep recording the same
	// frame if appending also left the viewport unchanged.
	if r.From < r.To && r == after.Visible() && c.data.Len()-1 >= r.To &&
		before.Center(r.From) == after.Center(r.From) {
		return nil
	}
	if patchTail {
		nextLimits, nextVolume, nextScales := c.paneScales(c.geometry(c.bounds), r)
		if nextLimits == limits && nextVolume == volume && maps.Equal(nextScales, scales) {
			c.tailRevision.Update(func(version uint64) uint64 { return version + 1 })
			return nil
		}
	}
	c.invalidate()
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

// ScrollToLatest returns the viewport to the latest bar and resumes following.
func (c *Chart) ScrollToLatest() {
	if c.window.Latest() {
		c.invalidate()
	}
}

func (c *Chart) geometry(size core.Size) chartcore.Geometry {
	if len(c.panes) == 0 {
		return chartcore.Layout(float64(size.Width), float64(size.Height), c.precision, c.window)
	}
	var panes [8]chartcore.Pane
	for i, p := range c.panes {
		panes[i] = chartcore.Pane{ID: string(p.ID), Weight: p.Weight}
	}
	return chartcore.LayoutPanes(float64(size.Width), float64(size.Height), c.precision, c.window, panes[:len(c.panes)])
}

// View returns the native chart node. Mount it once per Chart.
func (c *Chart) View() core.Node {
	id := c.options.TestID
	point := func(p core.Point) { c.cursor.Set(cursor{float64(p.X), float64(p.Y), true}) }
	hide := func() { c.cursor.Set(cursor{}) }
	var panLast, pinchSpace float64
	var suppressPanPress bool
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
		OnMouseLeave: func(core.MouseEvent) { hide() },
		OnPress: func(e core.PressEvent) {
			if !e.Keyboard && !suppressPanPress {
				point(e.Position)
				c.pressOverlay(plotPoint(e.Position))
			}
		},
		OnKeyDown: func(e core.KeyEvent) bool {
			switch e.Key {
			case "Escape":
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
		OnPressDown: func(e core.PressEvent) {
			if !e.Keyboard {
				suppressPanPress = false
				c.prepareDrawingDrag(plotPoint(e.Position))
			}
		},
		PanActivation: core.PanActivation{ActiveOffsetX: 6, ActiveOffsetY: 6},
		OnPan: func(e core.PanEvent) {
			if e.Phase == core.GestureBegan {
				panLast = 0
				// GTK can report drag-end before the click recognizer
				// sees the same release. Only a new down re-arms press.
				suppressPanPress = true
				hide()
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
					return
				}
				c.finishPan()
				return
			}
			c.pointerPan(delta)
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
				c.pan(float64(e.Delta.X) / g.Time.Space())
				return
			}
			if e.Delta.Y == 0 {
				return
			}
			factor := math.Exp(min(2, max(-2, -float64(e.Delta.Y)/240)))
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
			core.View{PointerEvents: core.PointerEventsNone, Style: absolute, Children: []core.Node{
				core.Canvas{Style: canvasSize, TestID: id + "-drawings", Draw: c.drawOverlays},
			}},
			c.cursorLayer(id+"-crosshair-x", cursorVertical),
			c.cursorLayer(id+"-crosshair-y", cursorHorizontal),
			c.cursorLayer(id+"-cursor", cursorTooltip),
			c.cursorLayer(id+"-cursor-indicators", cursorIndicatorReadout),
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
	tipY := g.PriceTop + 4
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
	if axis, found := g.Bounds(pane); found {
		firstY := max(readoutY, axis.Top)
		room := min(maxReadoutRows, int((axis.Bottom-firstY-readoutMargin)/readoutRowHeight))
		readout = c.cursorIndicators(PaneID(pane), i, room, boxW)
		if readout.count > 0 {
			readoutY = min(max(firstY, axis.Top+4), axis.Bottom-readout.height)
		}
	}
	return cursorFrame{
		shown: true, x: x, y: cur.y, plotWidth: g.Width, top: g.PriceTop, bottom: g.Bottom(),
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
		dy := (d.start.Y - p.Y) / (axis.Bottom - axis.Top) * (scale.High - scale.Low)
		result.Start.Timestamp = c.data.Bar(first + dx).Timestamp
		result.End.Timestamp = c.data.Bar(second + dx).Timestamp
		result.Start.Value += dy
		result.End.Value += dy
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
	return current.Low >= old.Low && current.High <= old.High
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
	const guard = 256.0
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
			return chartcore.PriceScale{Low: min(a.Low, b.Low), High: max(a.High, b.High)}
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

func (c *Chart) paneScales(g chartcore.Geometry, r Range) (chartcore.PriceScale, float64, map[PaneID]chartcore.PriceScale) {
	base, volume := chartcore.VisibleScales(&c.data, r, !c.hideDefaultAverages)
	precision := math.Pow10(-c.precision)
	if len(c.indicators) == 0 {
		return paddedRange(base.Low, base.High, precision), volume, nil
	}
	raw := make(map[PaneID]chartcore.PriceScale)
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
		} else {
			raw[VolumePane] = paddedRange(cur.Low, max(volume, cur.High), 1e-6)
		}
	}
	return paddedRange(base.Low, base.High, precision), volume, raw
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

- 实体蜡烛、空心蜡烛、OHLC 线和收盘折线。价格、成交量和指标窗格共用时间轴，纵轴独立。
- MA5 / MA10 / MA20，红涨绿跌为默认配色，可通过 Theme 改为其他配色。
- 十字光标和 OHLCV 提示、横向拖动、滚轮与触摸捏合缩放，以及返回最新行情。
- 成批设置历史、更新当前 K 线、追加新 K 线。停在最新位置时自动跟随，查看历史时保持视窗。

- 七种原生绘图：水平线、趋势线段、垂直线、矩形、射线、无限直线和斐波那契回撤线。按数据坐标编辑并保存。
- Go 指标注册、MACD/EMA/BOLL/RSI/RSI-WILDER/KDJ，图上切换附图；独立 CSV 历史和实时管道输入。

## 运行示例

需要 Go 1.27.5 或更新版本。示例内置模拟数据，不需要外部行情服务。

    go run ./examples/basic
    go test ./...

桌面窗口依赖宿主的 NSGo [平台运行要求](https://nsgo.dev/docs/)。测试使用 NSGo 的无窗口测试驱动，检查图表渲染命令和交互。

## 集成

在应用的 NSGo 根函数中创建图表并把 chart.View() 放进布局：

    import klinechart "github.com/shenjing023/KLineChart-nsgo"

    chart := klinechart.New(cx, klinechart.Options{Height: 420})
    if err := chart.SetData([]klinechart.Bar{
        {Timestamp: 1796601600000, Open: 104.5, High: 106.2, Low: 103.9, Close: 105.7, Volume: 126000},
    }); err != nil {
        // 交给宿主处理错误。
    }
    node := chart.View()

时间戳为 Unix 毫秒。历史记录按时间严格升序排列，默认显示 UTC；可传入应用的交易所时区。背景行情回调经 cx.Post 切回 NSGo 引擎线程，再调用 UpdateBar。切换品种或周期时使用 SetSeries，宿主按序列版本号提交异步更新。

## 架构

| KLineChart 的职责 | 此实现 |
| --- | --- |
| Chart 调度数据、视窗和输入 | chart.go，创建 NSGo 组件并接收手势 |
| Store 持有行情及指标结果 | internal/chartcore/store.go、indicator.go，校验 OHLCV、维护行情和指标缓存 |
| Pane 与坐标轴负责窗格、可见区和坐标转换 | internal/chartcore/viewport.go、geometry.go，管理稳定窗格和共享时间坐标 |
| View / Widget / Figure 负责绘图 | render*.go，底图、实时尾区、绘图和光标分层，记录为 NSGo Canvas 命令 |

KLineChart 的上游实现为 Apache-2.0；本项目借鉴架构与行为，使用独立的 Go 实现，保留本仓库的 MIT 许可证。不自动连接行情源、不复制上游 JavaScript API；已有能力和明确未移植项见下文兼容矩阵。

## 功能交付与平台状态

首版核心功能以纯 Go 内核提供历史前插与连续位置锚定。本候选包同时加入路线图后续的多窗格、指标和画线行为。详见[项目规范](docs/PROJECT-SPEC.md)和[路线图](docs/ROADMAP.md)。Windows 是首个计划支持的平台；在通过实机、DPI 和端到端性能门槛之前不视为已发布。

示例中的 **Older → Load history → Next live bar** 用来验证浏览历史时补数据、收实时数据不会把视窗拉走；**Latest** 恢复跟随。PrependHistory 只接受严格早于当前首根的有序数据，不负责向外部获取行情。使用 VisibleRange 查询数据索引时，请在图表布局后读取。

## 绘制策略

可见蜡烛与成交量按颜色批量交给原生 Canvas。浏览历史时，不在可见区的实时末根更新不会重绘图表。可见的同一根蜡烛在参与绘制的各窗格量程不变时，只重绘尾部窄画布及选中的提示；缩放、追加后跟随最新或数值范围变化时仍刷新完整视图。

完整的采样方法、前后数据和待验收的平台门槛见[绘制性能复验](docs/PERFORMANCE.md)。

鼠标拖动时，保留原生分辨率的平移条带，横向移动已绘制的数据与底部日期刻度，不重复栅格化整张图。条带内纵轴只在新极值需要显示时扩大；拖出条带或松手时按当前可见区重新调整。光标两条细线与提示框分开，停在同一根数据内只移动已绘图形。这个策略不降低 DPI 或更改行情与画线锚点。最新同机数据见交付包的性能验收报告。

## 原生工作台

```sh
go run ./examples/workstation
go run ./examples/workstation -csv /path/to/bars.csv -symbol SAMPLE -interval 1d -drawings /path/to/annotations.json
```

工作台只用图表的公开 Go API，既可打开内置模拟数据，也可读取本地 CSV。
表头为 `timestamp,open,high,low,close,volume`；时间戳用 Unix 毫秒，严格升序。
回放按 100 ms 调度，不因渲染变慢而堆积回调。无需账号、API Key 或联网。

- 价量与多指标窗格共享时间轴，纵轴各自缩放。工作台同时示范 MACD 和宿主自定义指标；还可安装 EMA、BOLL、RSI、RSI-WILDER 和 KDJ。
- **Horizontal** 点一次创建水平线；**Trend line** 在同一窗格点两次创建趋势线。单击选中，拖整线或趋势线端点；用 **Delete** 删除、**Escape** 取消。
- **Save drawings** 保存数据锚点；指定 `-drawings` 可退出后重开还原。未指定时仅保存到当前程序内存。指定 CSV 时建议用 `-symbol` 明确标识，可在后续追加或前插数据而不丢画线。
- **Theme** 切换深浅配色，不重置视窗。

[高级接入](docs/INTEGRATION.md)解释 API、数据所有权、指标与画线；
[兼容矩阵](docs/COMPATIBILITY.md)列出交付范围和未完成的发布门槛。Windows
可构建，但不把交叉编译视作 Windows 11 的原生验收。


### 外部历史 + 实时行情

将自有行情适配器输出的 CSV 行送入工作台。此模式先加载整个历史文件（不分段回放），然后按输入顺序提交真实更新；同一时间戳替换末根，新时间戳追加，旧时间戳、非法数值或无效 OHLC 会停止订阅并在窗口显示错误。关闭窗口取消等待，不创建无限回调队列。

```sh
go run ./examples/workstation -csv history.csv -live-stdin -symbol SAMPLE -interval 1d -style ohlc -indicator RSI < updates.csv
```

- 实时 CSV 可带同名的首行表头，后续每行一根，格式与历史相同；标准输入 EOF 后保留窗口。
- `-style` 取 `candle`、`hollow`、`ohlc`、`line`；亦可点底部 **Price style** 切换。
- `-indicator` 可选 RSI / RSI-WILDER / KDJ / EMA / BOLL；**Indicator** 可切换额外窗格，绘图所在窗格不会被强制删除。RSI 保持原窗口口径；RSI-WILDER 为独立的 Wilder 平滑版本。
- 底部绘图工具栏还有 **Fibonacci / Rectangle / Vertical / Ray / Straight**。窗口较矮时向下滚动。百分比刻度标的是两锚点价格之间的线性分位，不是买卖建议。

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
	if custom, ok := scales[VolumePane]; ok && custom.Low < 0 {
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
	for _, unit := range [...]struct {
		value  float64
		suffix string
	}{{1e12, "T"}, {1e9, "B"}, {1e6, "M"}, {1e3, "K"}} {
		if v >= unit.value && v < 1e15 {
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
	d.FillText("OHLC  /  VOL", 10, 13, core.Font{Size: 12, Weight: 600})
	if r.To == r.From {
		d.SetTextAlign(core.TextAlignCenter).SetFillColor(t.Muted)
		text(d, "No data", w/2, h/2)
		return
	}
	var p chartcore.PriceScale
	var vol float64
	var scales map[PaneID]chartcore.PriceScale
	if tile == nil {
		p, vol, scales = c.paneScales(g, r)
	} else {
		p, vol, scales = tile.price, tile.volume, tile.panes
	}
	c.drawAxes(d, g, p, vol, scales)
	c.drawPaneLabels(d, g)
	if tile == nil {
		c.drawTimeAxis(d, g, g.Bottom(), r)
		if separateTail {
			if _, ok := c.tailRegion(g); ok {
				r.To--
			}
		}
		c.recordPriceAndVolume(d, g, r, p, vol, scales)
	}
	if !c.hideDefaultAverages && g.Width >= 166 {
		d.SetTextAlign(core.TextAlignStart)
		for j, label := range averageLabels {
			d.SetFillColor(t.Average[j])
			text(d, label, 10+48*float64(j), 29)
		}
	}
}
func (c *Chart) recordPriceAndVolume(d *core.Drawing, g chartcore.Geometry, r Range, p chartcore.PriceScale, vol float64, scales map[PaneID]chartcore.PriceScale) {
	t := c.theme
	body := candleWidth(g.Time.Space())
	py := func(value float64) float64 { return p.Y(value, g.PriceTop, g.PriceBottom) }
	colors := [...]core.Color{t.Rising, t.Falling, t.Unchanged}

	clip(d, 0, g.PriceTop, g.Width, g.PriceBottom-g.PriceTop)
	if c.priceStyle == "" || c.priceStyle == PriceCandles {
		recordCandles(d, &c.data, g.Time, r, body, py, colors)
	} else {
		c.recordStyledPrice(d, g, r, body, py, colors, 0, false)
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
	d.Restore()

	if vol > 0 {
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
	g := c.geometry(c.bounds)
	tile, ok := c.tailRegion(g)
	if !ok || size.Width <= 0 {
		return
	}

	r := g.Time.Visible()
	last := r.To - 1
	limits, volume, scales := c.paneScales(g, r)
	py := func(value float64) float64 { return limits.Y(value, g.PriceTop, g.PriceBottom) }
	colors := [3]core.Color{c.theme.Rising, c.theme.Falling, c.theme.Unchanged}
	body := candleWidth(g.Time.Space())
	localX := g.Time.Center(last) - tile.left
	b := c.data.Bar(last)
	ink := colors[paintFor(b)]

	clip(d, 0, g.PriceTop, tile.width, g.PriceBottom-g.PriceTop)
	if c.priceStyle == "" || c.priceStyle == PriceCandles {
		d.SetFillColor(ink)
		if high, low := py(b.High), py(b.Low); low > high {
			fill(d, localX-.5, high, 1, low-high)
		}
		yo, yc := py(b.Open), py(b.Close)
		fill(d, localX-body/2, min(yo, yc), body, max(1, math.Abs(yc-yo)))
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
	d.Restore()
	if volume > 0 && b.Volume > 0 {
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
	n := min(5, max(2, int((g.PriceBottom-g.PriceTop)/20)))
	values, count := chartcore.PriceTicks(p, n, math.Pow10(-c.precision))
	lastLabel := ""
	for _, value := range values[:count] {
		if label := c.price(value); label != lastLabel {
			y := p.Y(value, g.PriceTop, g.PriceBottom)
			line(d, 0, y, g.Width, y)
			text(d, label, g.Width+5, y)
			lastLabel = label
		}
	}
	line(d, 0, g.VolumeTop, g.Width, g.VolumeTop)
	line(d, 0, g.VolumeBottom, g.Width, g.VolumeBottom)
	line(d, g.Width, g.PriceTop, g.Width, g.Bottom())
	vs := volumeScale(volume, scales)
	labelMax := volume
	if vs.Low < 0 {
		labelMax = vs.High
	}
	text(d, briefVolume(labelMax), g.Width+5, g.VolumeTop+8)
	if vs.Low < 0 {
		text(d, briefVolume(vs.Low), g.Width+5, g.VolumeBottom-7)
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
)

func (s PriceStyle) Valid() bool {
	return s == PriceCandles || s == PriceHollow || s == PriceOHLC || s == PriceLine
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
	if c.priceStyle == PriceLine {
		start := r.From
		if connect && r.From > 0 {
			start--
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
| 视窗 | 保留历史锚点、按指针 X 缩放、独立跟随状态、横移、统一 X 等距交易记录 | P0 属性/交互回归，GTK XTEST |
| 绘制与可配置外观 | 实体/空心蜡烛、OHLC 线、收盘折线、成交量、MA5/10/20、价量轴与时区、空图、深浅主题 | Go/NSGo 回归，GTK 实窗 |
| 多窗格与指标 | 稳定 Pane ID、共享 X、独立 Y、MACD/EMA/BOLL/RSI/RSI-WILDER/KDJ、Go 宿主自定义注册 | 从全量和前插/更新计算结果相同；预热、独立轴、移除与跨窗格命中测试 |
| 绘图工具 | 水平/垂直线、趋势线段、矩形、斐波那契回撤、射线和无限直线；选中、拖动、两点图形的端点编辑、删除、按 Series 保存恢复 | NSGo 操作、数据锚点回归、GTK 实窗 |
| 接入包 | 完整源码、可运行工作台、最小图表示例、Go API 与迁移说明、CI 配置 | 从干净 checkout 验证本地流程 |

**有意未移植**：上游 JavaScript/DOM API、未列出的指标和各种画线模板、四种已列形态以外的其他价格表现样式、自动行情网络请求、复权、交易日历、周期聚合、跨图表联动、布局导出、
移动端或 Web。可由纯 Go 宿主接入自定义市场数据；没有内置券商接口。
自定义窗格上限 8 个（不含价、量）、活动指标上限 16 个、单序列画线上限 512 条。

## 正式打标签前必须完成

- [ ] 按原规范在 **Windows 11 x64 实机**验证 100% 和 150% DPI、拖动、滚轮、十字线、窗口最大化和还原。
- [ ] 在同一 Windows 条件实际测三次：10 万根历史、约 250 根可见、1280×720 逻辑点、60 Hz、首帧 ≤ 2 秒、拖动/十字线和实时更新端到端 P95 ≤ 33.3 ms。
- [ ] 触发并检查 GitHub CI，不以本地命令结果替代托管 CI 状态；锁定候选提交。
- [ ] 在独立维护的集成宿主记录生产历史/实时数据回归，再承诺稳定 v1 公共 API。

Linux GTK/X11 的原生处理和像素采样是实测证据，但不是 Windows、物理屏幕呈现、
60 Hz 显示器或外部集成的替代品。未跑通门禁时可交付实际构建和源码供评审，
不能打正式版本标签或宣称 v1 稳定。


## 本次桌面包的定位

以项目既定里程碑的原生功能为范围，交付源码、可运行工作台和可重复验收；不是上游所有 JavaScript API/内置模板的 1:1 复刻，也没有对未验证的平台作支持承诺。Linux GTK4 + X11 实测、Windows x64 构建和上面的正式打标门禁是三个不同的结论。交付包的 `evidence/native-validation.md` 是与本次构建配套的报告；早期 `PERFORMANCE.md` 中更快的结果仅对应当时的构建。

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

```

## File: docs/PERFORMANCE.md
```md
# KLineChart-nsgo 绘制性能复验

**范围**：针对前一批验收过的历史前插/视窗实现。本轮不改项目规范、路线图、Go 公共接口或 Windows 发布门槛。

## 改动与证据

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

## 回归与发布状态

- Linux GTK 100% 与 200% 两档原生窗口：鼠标拖入历史、反拖回最新、滚轮缩放、窗口调整、两页前插及实时追加均完成；固定光标的提示框在前插和离屏实时更新前后逐像素一致。
- 新增 NSGo 测试覆盖时区显示、旧序列回调隔离、挂载清理、尾层与底层失效边界。项目普通测试、竞态检测、Go 静态检查、Linux 构建与 Windows x64 交叉构建均通过。
- 真实 GitHub CI 未触发；Windows 11 实机输入、100%/150% DPI 与端到端性能尚未验证，未打标签或发布。


## 保留式拖动与十字线

本轮在独立桌面工作树覆盖第一个性能缺口。原有绘制和末根快路径均保留；新的拖动快路径只在原生指针手势期间启用。在当前窗格使用的缩放与轴范围可容纳进入视图的数据时，NSGo 只平移已栅格化的图层；日期刻度和画线随同一条带平移，保持与对应数据列对齐。条带在两边各留 256 点，必须满足逻辑尺寸和 8,000,000 像素软预算，过大的画布保留原生矢量路径。新增极值扩大当前条带范围；长距离拖出条带时按当前内容重建。松手、取消、缩放、布局或样式调整、命中条带的实时行情等会清除条带，精确恢复常态轴范围。数据锚点始终走同一个横向视窗。

十字光标拆成两个细条带和一个工具提示，鼠标在同一根 K 线内移动不会重录提示与绘图区。坐标测试、实际 GTK 输入与像素复验、构建来源及未达成门槛详见此交付包 `evidence/PERFORMANCE-ACCEPTANCE.md`，不要将本文件上面更早的数字当作新一版结果。Windows 不以 Linux 代验。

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
	app.Find("text:Drawings 1 · Selected drawing-1")
	app.Press("id:save")
	stored, err := readDrawings(target)
	if err != nil || stored.Version != 1 || len(stored.Drawings) != 1 || stored.Drawings[0].Kind != chart.HorizontalLine {
		t.Fatalf("persistence: %#v %v", stored, err)
	}
	app.Press("id:delete")
	app.Find("text:Drawings 0 · Selected ")
	app.Press("id:restore")
	app.Find("text:Drawings 1 · Selected ")
	app.Press("id:older")
	app.Press("id:history")
	app.Press("id:live")
	app.Press("id:latest")
	app.Press("id:theme")
	other := nsgotest.Start(t, root, nsgotest.Size(1190, 760))
	other.Find("text:Drawings 1 · Selected ")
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
	if after == before || !strings.Contains(after, "Live bar accepted") {
		t.Fatalf("replay: %q -> %q", before, after)
	}
	app.Press("id:replay")
	app.Advance(500 * time.Millisecond)
	final := state()
	if !strings.Contains(final, "Replay paused") || strings.SplitN(final, " · ", 3)[1] != strings.SplitN(after, " · ", 3)[1] {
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
				label := "Extra indicator: " + id
				if id == "" {
					label = "Extra indicator off"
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
	"github.com/nsgo-dev/nsgo/ui"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

// The launch option and on-chart selector use the same indicator order.
var extraIndicators = [...]string{"", "RSI", "RSI-WILDER", "KDJ", "EMA", "BOLL"}

func main() {
	input := flag.String("csv", "", "CSV data source: timestamp,open,high,low,close,volume (Unix milliseconds)")
	drawingFile := flag.String("drawings", "", "Optional versioned JSON file for drawing persistence")
	symbol := flag.String("symbol", "", "Optional CSV series identity (default: filename)")
	interval := flag.String("interval", "source", "Optional CSV interval metadata")
	live := flag.Bool("live-stdin", false, "Load the complete CSV history, then read incremental OHLCV rows from stdin")
	styles := flag.String("style", "candle", "Price display: candle, hollow, ohlc or line")
	extra := flag.String("indicator", "", "Optional bottom pane: "+strings.Join(extraIndicators[1:], ", "))
	flag.Parse()
	sty := chart.PriceStyle(strings.ToLower(*styles))
	if !sty.Valid() {
		fmt.Fprintln(os.Stderr, "unknown -style:", *styles)
		os.Exit(2)
	}
	ind := strings.ToUpper(strings.TrimSpace(*extra))
	if !slices.Contains(extraIndicators[:], ind) {
		fmt.Fprintln(os.Stderr, "unknown -indicator:", *extra)
		os.Exit(2)
	}
	if *live && *input == "" {
		fmt.Fprintln(os.Stderr, "-live-stdin requires -csv history.csv")
		os.Exit(2)
	}
	var feed io.ReadCloser
	if *live {
		feed = os.Stdin
	}
	bars := demoBars()
	if *input != "" {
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
	nsgo.Run(func(cx *core.Scope) core.Node {
		return makeWorkstation(cx, bars, data, *drawingFile, hostOptions{feed: feed, style: sty, indicator: ind})
	}, nsgo.WindowSize(1190, 760))
}

func Workstation(cx *core.Scope, bars []chart.Bar) core.Node {
	return workstation(cx, bars, demoDataID, "")
}

func workstation(cx *core.Scope, bars []chart.Bar, meta chart.Series, drawingPath string) core.Node {
	return makeWorkstation(cx, bars, meta, drawingPath, hostOptions{})
}

type hostOptions struct {
	feed      io.ReadCloser
	style     chart.PriceStyle
	indicator string
}

func makeWorkstation(cx *core.Scope, bars []chart.Bar, meta chart.Series, drawingPath string, o hostOptions) core.Node {
	c := chart.New(cx, chart.Options{Height: 575, TestID: "work-chart"})
	if o.style != "" {
		_ = c.SetPriceStyle(o.style)
	}
	status := core.NewSignal(cx, "Ready")
	dark := true
	notify := func(message string, err error) {
		if err != nil {
			status.Set("Error: " + err.Error())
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
	setup(c.AddPane(chart.PaneOptions{ID: "trend", Label: "Host indicator · 7-period range midpoint", Weight: .8}))
	setup(c.RegisterIndicator("MID7", chart.IndicatorDefinition{
		Name: "7-period range midpoint", Lookback: 7,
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
	head, end := len(bars)/4, max(1, len(bars)*4/5)
	end = min(end, len(bars))
	if o.indicator != "" {
		setup(c.AddPane(chart.PaneOptions{ID: "extra", Label: "Selected indicator"}))
		setup(c.AddIndicator("extra", o.indicator, "extra"))
	}
	if o.feed != nil {
		head, end = 0, len(bars)
	}
	epoch, err := c.SetSeries(meta, bars[head:end])
	if err != nil {
		return core.Text{Content: "Cannot load data: " + err.Error()}
	}
	if o.feed != nil {
		// Capture the mounting scope once. Only the UI goroutine mutates the chart;
		// a producer cannot enqueue a second bar until the first has been accepted.
		ctx := cx.Context()
		go streamBars(ctx, o.feed, cx.Post, func(b chart.Bar) error { return c.UpdateSeries(epoch, b) }, func(n int, last int64, err error) {
			if err != nil {
				notify("", err)
				return
			}
			status.Set(fmt.Sprintf("Stream accepted %d · Last %d", n, last))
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
	load := func() {
		if head == 0 {
			status.Set("No older bars")
			return
		}
		next := max(0, head-48)
		if err := c.PrependSeries(epoch, bars[next:head]); err != nil {
			notify("", err)
			return
		}
		head = next
		status.Set("History loaded")
	}
	update := func() {
		if end >= len(bars) {
			status.Set("Feed complete")
			return
		}
		if err := c.UpdateSeries(epoch, bars[end]); err != nil {
			notify("", err)
			return
		}
		end++
		status.Set("Live bar accepted")
	}
	var stopReplay func() bool
	var replay func()
	replay = func() {
		if end >= len(bars) {
			stopReplay = nil
			status.Set("Feed complete")
			return
		}
		update()
		stopReplay = cx.AfterFunc(100*time.Millisecond, replay)
	}
	toggleReplay := func() {
		if stopReplay != nil {
			stopReplay()
			stopReplay = nil
			status.Set("Replay paused")
			return
		}
		stopReplay = cx.AfterFunc(100*time.Millisecond, replay)
	}
	cycleIndicator := func() {
		idx := max(0, slices.Index(extraIndicators[:], o.indicator))
		next := extraIndicators[(idx+1)%len(extraIndicators)]
		if o.indicator != "" {
			c.RemoveIndicator("extra")
		}
		// A pane with saved drawings must never be removed implicitly.
		if next != "" {
			present := false
			for _, p := range c.Panes() {
				if p.ID == "extra" {
					present = true
				}
			}
			if !present {
				if e := c.AddPane(chart.PaneOptions{ID: "extra", Label: "Selected indicator"}); e != nil {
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
		o.indicator = next
		if next == "" {
			status.Set("Extra indicator off")
		} else {
			status.Set("Extra indicator: " + next)
		}
	}
	button := func(id, name string, click func()) core.Node {
		return ui.Button{Text: name, TestID: id, OnPress: click, Disabled: func() bool { return o.feed != nil && (id == "replay" || id == "live" || id == "history") }}
	}
	muted := core.RGBA(0xa5b3c8, 1)
	return core.Scroll{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: core.RGBA(0x0b111a, 1)},
		Children: []core.Node{core.View{Style: core.Style{Width: core.Pct(100), Padding: core.All(14), Gap: 8}, Children: []core.Node{
			core.Text{Content: "KLineChart · Native NSGo Workstation", Style: core.Style{FontSize: 21, FontWeight: 600, Color: core.RGBA(0xe8effc, 1)}},
			core.Text{Content: "Drag candles to browse; wheel zooms at the pointer. Draw on any pane. Click a line to select it.", Style: core.Style{Color: muted}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 7, Wrap: core.Wrap}, Children: []core.Node{
				button("older", "Older", func() { c.PanBars(-36) }),
				button("history", "Load history", load),
				button("live", "Next bar", update),
				button("replay", "Replay", toggleReplay),
				button("latest", "Latest", c.ScrollToLatest),
				button("horizontal", "Horizontal", func() { notify("Click a bar to draw a level", c.BeginDrawing(chart.HorizontalLine)) }),
				button("trend", "Trend line", func() { notify("Click two points on one pane", c.BeginDrawing(chart.TrendLine)) }),
				button("delete", "Delete", func() {
					if c.DeleteSelectedDrawing() {
						status.Set("Drawing removed")
					}
				}),
				button("save", "Save drawings", func() {
					doc := c.SnapshotDrawings()
					if drawingPath != "" {
						if err := writeDrawings(drawingPath, doc); err != nil {
							notify("", err)
							return
						}
					}
					saved, savedOK = doc, true
					notify("Drawings saved", nil)
				}),
				button("restore", "Restore", func() {
					if !savedOK {
						status.Set("No saved drawings")
						return
					}
					notify("Drawings restored", c.RestoreDrawings(saved))
				}),
				button("theme", "Theme", func() {
					dark = !dark
					if dark {
						c.SetTheme(chart.DarkTheme())
					} else {
						c.SetTheme(chart.LightTheme())
					}
				}),
			}},
			c.View(),
			core.Text{TestID: "work-state", ContentFunc: func() string {
				r := c.VisibleRange()
				mode := "History"
				if c.FollowingLatest() {
					mode = "Latest"
				}
				return fmt.Sprintf("%s · Visible [%d,%d) · %s", mode, r.From, r.To, status.Get())
			}, Style: core.Style{Color: muted}},
			core.Text{TestID: "work-selection", ContentFunc: func() string {
				return fmt.Sprintf("Drawings %d · Selected %s", len(c.SnapshotDrawings().Drawings), c.SelectedDrawing())
			}, Style: core.Style{Color: muted}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 6, Wrap: core.Wrap}, Children: []core.Node{
				button("fib", "Fibonacci", func() { notify("Pick two Fibonacci anchors", c.BeginDrawing(chart.FibonacciRetracement)) }),
				button("rect", "Rectangle", func() { notify("Pick opposite corners", c.BeginDrawing(chart.Rectangle)) }),
				button("vertical", "Vertical", func() { notify("Pick a timestamp", c.BeginDrawing(chart.VerticalLine)) }),
				button("ray", "Ray", func() { notify("Pick a start and direction", c.BeginDrawing(chart.RayLine)) }),
				button("straight", "Straight", func() { notify("Pick two points", c.BeginDrawing(chart.StraightLine)) }),
				button("indicator-select", "Indicator", cycleIndicator),
				button("style", "Price style", func() {
					m := map[chart.PriceStyle]chart.PriceStyle{chart.PriceCandles: chart.PriceHollow, chart.PriceHollow: chart.PriceOHLC, chart.PriceOHLC: chart.PriceLine, chart.PriceLine: chart.PriceCandles}
					next := m[c.PriceStyle()]
					notify("Price: "+string(next), c.SetPriceStyle(next))
				}),
			}},
		}}},
	}
}

func demoBars() []chart.Bar {
	out := make([]chart.Bar, 320)
	start := time.Date(2026, time.January, 5, 0, 0, 0, 0, time.UTC)
	close := 104.0
	for i := range out {
		f := float64(i)
		open := close + math.Sin(f*2.23)*1.4
		close = open + math.Sin(f*.285)*2.7 + math.Cos(f*1.7)*1.9 + .20
		if i > 0 {
			for {
				start = start.AddDate(0, 0, 1)
				if start.Weekday() != time.Saturday && start.Weekday() != time.Sunday {
					break
				}
			}
		}
		out[i] = chart.Bar{Timestamp: start.UnixMilli(), Open: open, High: max(open, close) + .8 + math.Abs(math.Sin(f*1.3)), Low: min(open, close) - .8 - math.Abs(math.Cos(f*.9)), Close: close, Volume: 85000 + 28000*math.Abs(close-open) + 50000*math.Abs(math.Sin(f*.81))}
	}
	return out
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

func Layout(w, h float64, precision int, view Viewport) Geometry {
	return LayoutPanes(w, h, precision, view, nil)
}

func LayoutPanes(w, h float64, precision int, view Viewport, extra []Pane) Geometry {
	width := PlotWidth(w, h, precision)
	if width == 0 {
		return Geometry{}
	}
	g := Geometry{Width: width, PriceTop: 43, VolumeBottom: h - 27, Time: view.Projection(width)}
	g.VolumeTop = g.VolumeBottom - max(24, (g.VolumeBottom-g.PriceTop)*.20)
	g.PriceBottom = g.VolumeTop - 10
	if len(extra) == 0 {
		return g
	}
	count := min(len(extra), max(0, int((h-144)/43)))
	if count == 0 {
		return g
	}
	extra = extra[:count]
	remaining := g.VolumeBottom - g.PriceTop - 10*float64(count+1) - 40 - 24 - 33*float64(count)
	totalWeight := 4.7
	for _, p := range extra {
		totalWeight += p.Weight
	}
	g.PriceBottom = g.PriceTop + 40 + remaining*3.6/totalWeight
	g.VolumeTop = g.PriceBottom + 10
	g.VolumeBottom = g.VolumeTop + 24 + remaining*1.1/totalWeight
	g.Extra = make([]PaneBounds, 0, count)
	last := g.VolumeBottom
	for _, p := range extra {
		top := last + 10
		last = top + 33 + remaining*p.Weight/totalWeight
		g.Extra = append(g.Extra, PaneBounds{p.ID, top, last})
	}
	return g
}

func (g Geometry) Pane(y float64) string {
	if y >= g.PriceTop && y < g.PriceBottom {
		return PricePane
	}
	if y >= g.VolumeTop && y < g.VolumeBottom {
		return VolumePane
	}
	for _, p := range g.Extra {
		if y >= p.Top && y < p.Bottom {
			return p.ID
		}
	}
	return ""
}
func (g Geometry) Bounds(id string) (PaneBounds, bool) {
	switch id {
	case PricePane:
		return PaneBounds{PricePane, g.PriceTop, g.PriceBottom}, g.Width > 0
	case VolumePane:
		return PaneBounds{VolumePane, g.VolumeTop, g.VolumeBottom}, g.Width > 0
	}
	for _, p := range g.Extra {
		if p.ID == id {
			return p, true
		}
	}
	return PaneBounds{}, false
}
func (g Geometry) Bottom() float64 {
	if n := len(g.Extra); n > 0 {
		return g.Extra[n-1].Bottom
	}
	return g.VolumeBottom
}

type PriceScale struct{ Low, High float64 }

func RawPriceScale(s *Store, r Range) PriceScale {
	p, _ := VisibleScales(s, r, true)
	return p
}
func VisibleScales(s *Store, r Range, averages bool) (PriceScale, float64) {
	p := PriceScale{math.Inf(1), math.Inf(-1)}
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
		return PriceScale{0, 1}, 0
	}
	pad := (p.High - p.Low) * .08
	if pad == 0 {
		pad = max(math.Abs(p.Low)*.01, math.Pow10(-max(0, min(12, precision))))
	}
	p.Low, p.High = p.Low-pad, p.High+pad
	return p, volume
}

func (p PriceScale) Y(v, top, bottom float64) float64 {
	return top + ((p.High-v)/(p.High-p.Low))*(bottom-top)
}
func (p PriceScale) ValueAt(y, top, bottom float64) float64 {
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
		{1e15, math.Nextafter(1e15, math.Inf(1))},
		{1e100, math.Nextafter(1e100, math.Inf(1))},
		{-math.MaxFloat64, math.MaxFloat64},
		{0, math.SmallestNonzeroFloat64},
		{42, 42},
		{.004001, .004003},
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
		ticks, n := PriceTicks(PriceScale{tc.low, tc.high}, tc.limit, tc.minStep)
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
	count              int
	width, left, space float64
	follow             bool
}

func (v *Viewport) Reset(count int) {
	v.count, v.space, v.follow = count, defaultSpace, true
	v.clamp()
}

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
	v.left = anchor - x/space
	lo, hi := v.limits()
	// Reaching the edge due solely to zoom does not opt a historical
	// view back into following. An anchored zoom away from the edge
	// does stop following so the cursor target remains stable.
	v.left = min(hi, max(lo, v.left))
	v.follow = v.follow && v.left == hi
	return true
}

func (v Viewport) limits() (lo, hi float64) {
	if v.count == 0 || v.space <= 0 {
		return 0, 0
	}
	hi = float64(v.count) - v.width/v.space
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

