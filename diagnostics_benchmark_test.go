package klinechart

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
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
	app, c, bars := benchmarkChart(b, func(_ *testing.B, c *Chart) {
		c.SetPaneLegendsVisible(true)
		c.SetLastPriceLineVisible(true)
		_ = c.AddAxis(PricePane, AxisOptions{ID: "left", Side: AxisLeft, Mode: ScaleLinear, Precision: 2})
		_ = c.AddIndicator("diag-boll", "BOLL", PricePane)
		_ = c.AddPane(PaneOptions{ID: "macd", Label: "MACD", Weight: 1.0})
		_ = c.AddIndicator("diag-macd", "MACD", "macd")
	})
	app.Post(func() {
		_ = c.AddCompareSeries("diag-cmp", PricePane, "left", AlignExact, core.RGBA(0x38bdf8, 1), "IDX", bars)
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
		req := c.makeFrameRequest(*snap.Layout, snap.Scales.Scales, px, nil, false)
		var tape gfx.Tape
		c.pipeline.Execute(&tape, render.ScopeBasePlot|render.ScopeMarkers|render.ScopeLastPrice|render.ScopeLegends, &req)
		d := core.NewDrawing(nil)
		np := render.NewNSGoPainter(d)
		c.pipeline.Execute(np, render.ScopeBasePlot|render.ScopeMarkers|render.ScopeLastPrice|render.ScopeLegends, &req)
		ops := len(d.Ops)
		batches := tape.Len()

		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			d.Reset()
			np.Reset(d)
			c.pipeline.Execute(np, render.ScopeBasePlot|render.ScopeMarkers|render.ScopeLastPrice|render.ScopeLegends, &req)
		}
		b.ReportMetric(float64(batches), "tape_batches/op")
		b.ReportMetric(float64(ops), "drawing_ops/op")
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
			return ComputeMA("ma", ComputeInput{Kind: ComputeInputClose}, 5, 10, 20, 60)
		},
		func() (ComputeNodeSpec, error) {
			return ComputeBOLL("boll", ComputeInput{Kind: ComputeInputClose}, 20, 2)
		},
		func() (ComputeNodeSpec, error) {
			return ComputeMACD("macd", ComputeInput{Kind: ComputeInputClose}, 12, 26, 9)
		},
		func() (ComputeNodeSpec, error) {
			return ComputeRSIWilder("rsi", ComputeInput{Kind: ComputeInputClose}, 6, 12, 24)
		},
		func() (ComputeNodeSpec, error) { return ComputeKDJ("kdj", 9, 3, 3) },
		func() (ComputeNodeSpec, error) { return ComputeATR("atr", 14) },
		func() (ComputeNodeSpec, error) { return ComputeDMI("dmi", 14, 6) },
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
	if err := eng.AddNode(ComputeVWAP("vwap")); err != nil {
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

// BenchmarkDiagnosticOverlays512 profiles single-frame painting and HitTest of 512 mixed overlays.
func BenchmarkDiagnosticOverlays512(b *testing.B) {
	app, c, bars := benchmarkChart(b, nil)
	app.Post(func() {
		vis := c.VisibleRange()
		for i := range 512 {
			i1 := vis.From + (i*3)%max(1, vis.To-vis.From-12)
			i2 := min(vis.To-1, i1+10)
			a1 := Anchor{Timestamp: bars[i1].Timestamp, Value: bars[i1].Low}
			a2 := Anchor{Timestamp: bars[i2].Timestamp, Value: bars[i2].High}
			var ov Overlay
			switch i % 4 {
			case 0:
				ov = Overlay{ID: fmt.Sprintf("ov-%d", i), Kind: OverlayHorizontalLine, Pane: PricePane, Points: []Anchor{a1}}
			case 1:
				ov = Overlay{ID: fmt.Sprintf("ov-%d", i), Kind: OverlayTrendLine, Pane: PricePane, Points: []Anchor{a1, a2}}
			case 2:
				ov = Overlay{ID: fmt.Sprintf("ov-%d", i), Kind: OverlayRectangle, Pane: PricePane, Points: []Anchor{a1, a2}}
			default:
				ov = Overlay{ID: fmt.Sprintf("ov-%d", i), Kind: OverlayHorizontalRay, Pane: PricePane, Points: []Anchor{a1}}
			}
			if err := c.AddOverlay(ov); err != nil {
				b.Fatal(err)
			}
		}
	})
	app.Settle()

	b.Run("paint_512", func(b *testing.B) {
		app.Post(func() {
			snap := c.frame.Snapshot()
			px := gfx.NewPixelAlign(1, 0)
			req := c.makeFrameRequest(*snap.Layout, snap.Scales.Scales, px, nil, false)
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
	})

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
}
