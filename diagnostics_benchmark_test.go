package klinechart

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/interact"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

// Standalone M4 diagnostic profiles isolated from WinBench -RequireOfficial
// (does not modify scripts/winbench_official.ps1 or run_winbench.tests.ps1).

func makeDiagBars(n int) []Bar {
	bars := make([]Bar, n)
	for i := range bars {
		p := 125 + math.Sin(float64(i)/20)*8
		cl := p + float64(i%3-1)
		bars[i] = Bar{
			Timestamp: 1_790_000_000_000 + int64(i)*60_000,
			Open:      p,
			High:      max(p, cl) + 0.8,
			Low:       min(p, cl) - 0.8,
			Close:     cl,
			Volume:    100_000 + float64(i%17)*250,
		}
	}
	return bars
}

// BenchmarkDiagnosticPanoramic100K profiles 100k-bar FitAll dual-Y panoramic recording
// with MA + BOLL + MACD + 2,000 markers.
func BenchmarkDiagnosticPanoramic100K(b *testing.B) {
	benchmarkPanoramic100K(b, false)
}

func BenchmarkDiagnosticPanoramicFullRefresh100K(b *testing.B) {
	benchmarkPanoramic100K(b, true)
}

func benchmarkPanoramic100K(b *testing.B, refreshScales bool) {
	app, c, bars := benchmarkChart(b, func(b *testing.B, c *Chart) {
		c.SetPaneLegendsVisible(true)
		c.SetLastPriceLineVisible(true)
		if err := c.AddAxis(PricePane, AxisOptions{ID: "left", Side: AxisLeft, Mode: ScaleLinear, Precision: 2}); err != nil {
			b.Fatal(err)
		}
		if err := c.AddIndicator("diag-boll", "BOLL", PricePane); err != nil {
			b.Fatal(err)
		}
		if err := c.AddPane(PaneOptions{ID: "macd", Label: "MACD", Weight: 1.0}); err != nil {
			b.Fatal(err)
		}
		if err := c.AddIndicator("diag-macd", "MACD", "macd"); err != nil {
			b.Fatal(err)
		}
	})
	app.Post(func() {
		if err := c.AddCompareSeries("diag-cmp", PricePane, "left", AlignExact, core.RGBA(0x38bdf8, 1), "IDX", bars); err != nil {
			b.Fatal(err)
		}
		markers := make([]BarMarker, 2000)
		for i := range markers {
			idx := i * (len(bars) / 2000)
			markers[i] = BarMarker{Pane: PricePane, Timestamp: bars[idx].Timestamp, Position: MarkerAboveBar, Shape: MarkerArrowDown}
		}
		c.SetMarkers(markers)
		c.SetFitAll(true)
	})
	app.Settle()

	app.Post(func() {
		vr := c.VisibleRange()
		if vr.From != 0 || vr.To != len(bars) {
			b.Fatalf("panoramic fixture visible = %+v, want [0, %d)", vr, len(bars))
		}
		snap := c.frame.Snapshot()
		px := gfx.NewPixelAlign(1.5, 0)
		scope := render.ScopeBasePlot | render.ScopeMarkers | render.ScopeLastPrice | render.ScopeLegends
		req := c.makeFrameRequest(scope, *snap.Layout, snap.Scales.Scales, px, nil, false)
		var tape gfx.Tape
		c.pipeline.Execute(&tape, scope, &req)
		d := core.NewDrawing(nil)
		np := render.NewNSGoPainter(d)
		c.pipeline.Execute(np, scope, &req)
		ops := len(d.Ops)
		batches := tape.Len()

		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			if refreshScales {
				snap = c.frame.Commit(gfx.DirtyScale, c.commitInput())
				req = c.makeFrameRequest(scope, *snap.Layout, snap.Scales.Scales, px, nil, false)
			}
			d.Reset()
			np.Reset(d)
			c.pipeline.Execute(np, scope, &req)
		}
		if ops == 0 || len(d.Ops) != ops {
			b.Fatalf("recorded %d ops, expected %d", len(d.Ops), ops)
		}
		b.ReportMetric(float64(batches), "tape_batches/op")
		b.ReportMetric(float64(len(d.Ops)), "drawing_ops/op")
	})
	app.Settle()
}

// BenchmarkDiagnosticHeavyDAG100K profiles 100k-bar heavy compute DAG tail replacement
// across MA + BOLL + MACD + RSI-WILDER + KDJ + ATR + DMI + VWAP.
func BenchmarkDiagnosticHeavyDAG100K(b *testing.B) {
	bars := makeDiagBars(100_000)
	eng := NewComputeEngine(time.UTC)
	if err := eng.ReplaceBars(bars); err != nil {
		b.Fatal(err)
	}
	specs := []func() (ComputeNodeSpec, error){
		func() (ComputeNodeSpec, error) {
			sp, err := NewMA(5, 10, 20, 60)
			return sp.WithID("ma"), err
		},
		func() (ComputeNodeSpec, error) {
			sp, err := NewBOLL(20, 2)
			return sp.WithID("boll"), err
		},
		func() (ComputeNodeSpec, error) {
			sp, err := NewMACD(12, 26, 9)
			return sp.WithID("macd"), err
		},
		func() (ComputeNodeSpec, error) {
			sp, err := NewRSIWilder(6, 12, 24)
			return sp.WithID("rsi"), err
		},
		func() (ComputeNodeSpec, error) {
			sp, err := NewKDJ(9, 3, 3)
			return sp.WithID("kdj"), err
		},
		func() (ComputeNodeSpec, error) {
			sp, err := NewATR(14)
			return sp.WithID("atr"), err
		},
		func() (ComputeNodeSpec, error) {
			sp, err := NewDMI(14, 6)
			return sp.WithID("dmi"), err
		},
	}
	for _, fn := range specs {
		sp, err := fn()
		if err != nil {
			b.Fatal(err)
		}
		if err := eng.AddNode(sp); err != nil {
			b.Fatal(err)
		}
	}
	if err := eng.AddNode(NewVWAP().WithID("vwap")); err != nil {
		b.Fatal(err)
	}

	last := bars[len(bars)-1]
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		cur := last
		if i%2 == 0 {
			cur.Close += 0.2
		} else {
			cur.Close -= 0.2
		}
		if _, _, err := eng.UpdateBar(cur); err != nil {
			b.Fatal(err)
		}
	}
}

type diagnosticSpread struct{}

func (diagnosticSpread) ComputeRange(_ *time.Location, _ ComputeBarView, in []ComputeSeriesView, out ComputeOutputWriter, from, to int, _ bool) {
	for i := from; i < to; i++ {
		out.Set(i, 0, in[0].At(i)-in[1].At(i))
	}
}

func (s diagnosticSpread) UpdateTail(tz *time.Location, src ComputeBarView, in []ComputeSeriesView, out ComputeOutputWriter, _ bool) {
	s.ComputeRange(tz, src, in, out, src.Len()-1, src.Len(), false)
}

// Include the public adapter and an independent built-in alongside MA -> EMA -> Spread.
func BenchmarkDiagnosticHostDAG100K(b *testing.B) {
	bars := makeDiagBars(100_000)
	eng := NewComputeEngine(time.UTC)
	ma, err := NewMA(10)
	if err != nil {
		b.Fatal(err)
	}
	ema, err := NewEMA(20)
	if err != nil {
		b.Fatal(err)
	}
	ma = ma.WithID("ma")
	ema = ema.WithID("ema").WithInput(ma.Output(0))
	spread := ComputeNodeSpec{
		ID: "spread", Lookback: 1, IncrementalPrepend: true,
		Inputs:  []ComputeInput{ma.Output(0), ema.Output(0)},
		Outputs: []ComputePlotSpec{{Name: "Spread", Kind: PlotLine}},
		Factory: func() ComputeKernel { return diagnosticSpread{} },
	}
	for _, spec := range []ComputeNodeSpec{ma, ema, spread, NewVWAP().WithID("vwap")} {
		if err := eng.AddNode(spec); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := eng.ReplaceBars(bars); err != nil {
			b.Fatal(err)
		}
	}
	last := len(bars) - 1
	x, okX := eng.Value("ma", last, 0)
	y, okY := eng.Value("ema", last, 0)
	got, ok := eng.Value("spread", last, 0)
	if !ok || !okX || !okY || got != x-y {
		b.Fatalf("spread = %g, want %g - %g", got, x, y)
	}
}

type diagnosticSquare struct{}

func (diagnosticSquare) Kind() string        { return "diagnostic-square" }
func (diagnosticSquare) MinPoints() int      { return 1 }
func (diagnosticSquare) MaxPoints() int      { return 1 }
func (diagnosticSquare) UnboundedTime() bool { return false }
func (diagnosticSquare) Paint(p OverlayPainter, ov Overlay, f OverlayFrame, _, _, _ bool) {
	if a, ok := f.AnchorToScreen(ov.Points[0]); ok {
		p.FillRects(core.RGBA(0x15b374, 1), []OverlayRect{{X: a.X - 6, Y: a.Y - 6, W: 12, H: 12}})
	}
}
func (diagnosticSquare) HitTest(ov Overlay, f OverlayFrame, pt PlotPoint) (int, bool) {
	a, ok := f.AnchorToScreen(ov.Points[0])
	return 0, ok && math.Abs(pt.X-a.X) <= 6 && math.Abs(pt.Y-a.Y) <= 6
}
func (diagnosticSquare) ApplyDrag(ov Overlay, f OverlayFrame, _ int, _ Overlay, _, pt PlotPoint) (Overlay, SnapResult) {
	s := f.SnapPoint(pt)
	ov.Points[0] = s.Anchor
	return ov, s
}

func diagnosticOverlayDoc(bars []Bar, vis Range, mixed bool) OverlayDocument {
	doc := OverlayDocument{Version: OverlayDocumentVersion, Overlays: make([]Overlay, 512)}
	for i := range doc.Overlays {
		i1 := vis.From + (i*3)%max(1, vis.To-vis.From-12)
		i2 := min(vis.To-1, i1+10)
		a1 := Anchor{Timestamp: bars[i1].Timestamp, Value: bars[i1].Low}
		a2 := Anchor{Timestamp: bars[i2].Timestamp, Value: bars[i2].High}
		ov := Overlay{ID: fmt.Sprintf("ov-%d", i), Pane: PricePane, Points: []Anchor{a1}}
		switch i % 4 {
		case 0:
			ov.Kind = OverlayHorizontalLine
		case 1:
			ov.Kind, ov.Points = OverlayTrendLine, []Anchor{a1, a2}
		case 2:
			ov.Kind, ov.Points = OverlayRectangle, []Anchor{a1, a2}
		default:
			ov.Kind = OverlayHorizontalRay
		}
		if mixed {
			switch i % 8 {
			case 1:
				ov.Kind = OverlayRayLine
			case 3:
				ov.Kind = diagnosticSquare{}.Kind()
			}
			if i == 504 {
				ov.Kind, ov.Text = OverlayTextAnnotation, "Label"
			}
			ov.Hidden = i%17 == 0
			ov.Locked = i%13 == 0
		}
		doc.Overlays[i] = ov
	}
	return doc
}

func BenchmarkDiagnosticOverlays512(b *testing.B) {
	app, c, bars := benchmarkChart(b, nil)
	app.Post(func() {
		if err := c.RestoreOverlays(diagnosticOverlayDoc(bars, c.VisibleRange(), false)); err != nil {
			b.Fatal(err)
		}
	})
	app.Settle()

	paint := func(b *testing.B) {
		app.Post(func() {
			snap := c.frame.Snapshot()
			px := gfx.NewPixelAlign(1, 0)
			req := c.makeFrameRequest(render.ScopeDrawings, *snap.Layout, snap.Scales.Scales, px, nil, false)
			d := core.NewDrawing(nil)
			np := render.NewNSGoPainter(d)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				d.Reset()
				np.Reset(d)
				c.pipeline.Execute(np, render.ScopeDrawings, &req)
			}
		})
		app.Settle()
	}
	b.Run("paint_512", paint)
	b.Run("hittest_512", func(b *testing.B) {
		app.Post(func() {
			ctx := c.interactContext(true)
			pt := gfx.Point{X: 600, Y: 220}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				_ = c.interact.HitTest(ctx, pt)
			}
		})
		app.Settle()
	})

	run := func(name string, bench func(*testing.B, interact.FrameContext)) {
		b.Run(name, func(b *testing.B) {
			app.Post(func() {
				ctx := c.interactContext(true)
				_ = c.interact.HitTest(ctx, gfx.Point{X: 600, Y: 220})
				b.ReportAllocs()
				bench(b, ctx)
			})
			app.Settle()
		})
	}
	run("first_hit", func(b *testing.B, ctx interact.FrameContext) {
		doc := c.interact.Store().Snapshot("", "")
		for b.Loop() {
			// Restore outside the timer so each lookup starts with an untouched controller.
			b.StopTimer()
			ctrl := interact.NewController(c.interact.Registry(), nil)
			if err := ctrl.Store().Restore(doc, "", ctrl.Registry(), ctx.HasPaneAxis); err != nil {
				b.Fatal(err)
			}
			b.StartTimer()
			_ = ctrl.HitTest(ctx, gfx.Point{X: 600, Y: 220})
		}
	})
	run("cold_burst_10", func(b *testing.B, ctx interact.FrameContext) {
		doc := c.interact.Store().Snapshot("", "")
		for b.Loop() {
			b.StopTimer()
			ctrl := interact.NewController(c.interact.Registry(), nil)
			if err := ctrl.Store().Restore(doc, "", ctrl.Registry(), ctx.HasPaneAxis); err != nil {
				b.Fatal(err)
			}
			b.StartTimer()
			for i := range 10 {
				_ = ctrl.HitTest(ctx, gfx.Point{X: 600 + float64(i), Y: 220})
			}
		}
	})
	run("blank_miss", func(b *testing.B, ctx interact.FrameContext) {
		pt := gfx.Point{X: 600, Y: ctx.Layout.Panes[0].Top + 1}
		if hit := c.interact.HitTest(ctx, pt); hit.Kind != interact.HitPlotArea {
			b.Fatalf("expected a miss, got %+v", hit)
		}
		for b.Loop() {
			_ = c.interact.HitTest(ctx, pt)
		}
	})
	run("top_handle", func(b *testing.B, ctx interact.FrameContext) {
		ov, _ := c.interact.Store().Get("ov-511")
		a := ov.Points[0]
		pt, ok := c.DataToScreen(DataPoint{Timestamp: a.Timestamp, Value: a.Value})
		if hit := c.interact.HitTest(ctx, pt); !ok || hit.Kind != interact.HitOverlayHandle || hit.OverlayID != ov.ID {
			b.Fatalf("expected top handle, got %+v", hit)
		}
		for b.Loop() {
			_ = c.interact.HitTest(ctx, pt)
		}
	})
	move := func(b *testing.B, ctx interact.FrameContext) {
		var path [1024]gfx.Point
		for i := range path {
			path[i] = gfx.Point{X: 80 + float64(i), Y: 240 + 140*math.Sin(float64(i)/120)}
		}
		for i := 0; b.Loop(); i++ {
			_ = c.interact.HitTest(ctx, path[i%len(path)])
		}
	}
	run("moving", move)
	for _, mode := range []string{"data", "viewport"} {
		run(mode+"_invalidation", func(b *testing.B, ctx interact.FrameContext) {
			last := bars[len(bars)-1]
			for i := 0; b.Loop(); i++ {
				b.StopTimer()
				if mode == "data" {
					tail := last
					tail.High = last.High + float64(1-i%2)*20
					if err := c.UpdateBar(tail); err != nil {
						b.Fatal(err)
					}
				} else {
					c.PanBars(2*(i%2) - 1)
				}
				ctx = c.interactContext(true)
				b.StartTimer()
				_ = c.interact.HitTest(ctx, gfx.Point{X: 600, Y: 220})
			}
			if err := c.UpdateBar(last); err != nil {
				b.Fatal(err)
			}
			c.ScrollToLatest()
		})
	}
	app.Post(func() {
		if err := c.RegisterOverlay(diagnosticSquare{}); err != nil {
			b.Fatal(err)
		}
		if err := c.RestoreOverlays(diagnosticOverlayDoc(bars, c.VisibleRange(), true)); err != nil {
			b.Fatal(err)
		}
	})
	app.Settle()
	run("plugin_mixed", move)
	b.Run("paint_plugin_mixed", paint)
}

func TestDiagnosticOverlayHits512(t *testing.T) {
	bars := makeDiagBars(500)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 720})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		if err := c.RegisterOverlay(diagnosticSquare{}); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1280, 720))
	app.Settle()
	app.Post(func() {
		c.ZoomAt(250, 1)
		if err := c.RestoreOverlays(diagnosticOverlayDoc(bars, c.VisibleRange(), true)); err != nil {
			t.Fatal(err)
		}
		ctx := c.interactContext(true)
		pane := ctx.Layout.Panes[0]
		axis := pane.Axes[0]
		frame := interact.OverlayFrame{
			Layout: ctx.Layout, Pane: pane, Axis: axis, Primary: ctx.Primary,
			Measurer: ctx.Measurer, Pixel: ctx.Pixel,
			Scale: ctx.Scales[scene.AxisKey{Pane: PricePane, Axis: DefaultAxis}],
		}
		items := c.interact.Store().Items()
		rng := rand.New(rand.NewPCG(42, 17))
		for i := range 10000 {
			pt := gfx.Point{X: ctx.Layout.PlotLeft + rng.Float64()*ctx.Layout.PlotWidth, Y: axis.Top + rng.Float64()*(axis.Bottom-axis.Top)}
			// Independent forward traversal: locked bodies reset lower handles.
			want := interact.HitResult{Kind: interact.HitPlotArea, Pane: PricePane, Axis: DefaultAxis}
			for _, ov := range items {
				if ov.Hidden {
					continue
				}
				spec, _ := c.interact.Registry().Get(ov.Kind)
				handle, hit := spec.HitTest(ov, frame, pt)
				if !hit {
					continue
				}
				if ov.Locked {
					handle = -1
				}
				if handle < 0 && !ov.Locked && want.Kind == interact.HitOverlayHandle {
					continue
				}
				want.Kind = interact.HitOverlayBody
				if handle >= 0 {
					want.Kind = interact.HitOverlayHandle
				}
				want.OverlayID, want.Handle, want.Locked = ov.ID, handle, ov.Locked
			}
			if got := c.interact.HitTest(ctx, pt); got != want {
				t.Fatalf("point %d %+v: got %+v want %+v", i, pt, got, want)
			}
		}
	})
	app.Settle()
}

// Exercise the real chart and text measurement: click a label whose anchor is
// one candle to the left of the viewport but whose visible portion is in plot.
func TestDiagnosticVisibleTextHit(t *testing.T) {
	bars := makeDiagBars(1000)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 720, TestID: "edge-text"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1280, 720))
	app.Settle()
	var click core.Point
	app.Post(func() {
		c.ZoomAt(300, 1)
		ctx := c.interactContext(true)
		vis := ctx.Layout.Time.Visible()
		if vis.From < 1 {
			t.Fatal("fixture requires hidden history")
		}
		pane := ctx.Layout.Panes[0]
		axis := pane.Axes[0]
		scale := ctx.Scales[scene.AxisKey{Pane: PricePane, Axis: DefaultAxis}]
		y := (axis.Top + axis.Bottom) / 2
		ov := Overlay{ID: "edge-label", Kind: OverlayTextAnnotation, Pane: PricePane, Text: "Visible annotation", Points: []Anchor{{Timestamp: bars[vis.From-1].Timestamp, Value: scale.ValueAt(y, axis.Top, axis.Bottom)}}}
		if err := c.AddOverlay(ov); err != nil {
			t.Fatal(err)
		}
		click = core.Point{X: core.Points(ctx.Layout.PlotLeft + 20), Y: core.Points(y)}
	})
	app.Settle()
	app.MouseDownAt("id:edge-text", click, core.MouseButtonLeft)
	app.MouseUpAt("id:edge-text", click, core.MouseButtonLeft)
	app.Settle()
	app.Post(func() {
		if got := c.SelectedOverlay(); got != "edge-label" {
			t.Errorf("click on visible label selected %q", got)
		}
	})
	app.Settle()
}
