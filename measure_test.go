package klinechart

import (
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestMeasureClickDragStatsAndMutualExclusion(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars[40:])

	app.Post(func() {
		// Mutual exclusion: BoxZoom <-> Measure <-> Drawing.
		c.BeginBoxZoom()
		if !c.BoxZoomActive() {
			t.Fatal("BoxZoom should be active")
		}
		c.BeginMeasure()
		if c.BoxZoomActive() || !c.MeasureActive() {
			t.Fatalf("BeginMeasure should cancel BoxZoom: box=%v measure=%v", c.BoxZoomActive(), c.MeasureActive())
		}
		if err := c.BeginDrawing(TrendLine); err != nil {
			t.Fatal(err)
		}
		if c.MeasureActive() {
			t.Fatal("BeginDrawing should cancel Measure")
		}

		// Two-click measurement with MagnetStrong and pan between 1st and 2nd click.
		if err := c.SetMagnetMode(MagnetStrong); err != nil {
			t.Fatal(err)
		}
		c.BeginMeasure()
		f := c.coordinateFrameFor(c.bounds)
		p1, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[80].Timestamp, Value: bars[80].Low})
		if !c.pressMeasure(PlotPoint{X: p1.X, Y: p1.Y + 4}) {
			t.Fatal("1st click should be consumed by armed measure")
		}
		// While 1st point is placed, prepareMeasureDrag must return false so user can pan freely.
		if c.prepareMeasureDrag(p1) {
			t.Fatal("prepareMeasureDrag must allow panning after 1st point is placed")
		}
		c.pointerPan(-4)
		c.finishPan()

		// 2nd click finalizes and disarms measure.
		f = c.coordinateFrameFor(c.bounds)
		p2, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[95].Timestamp, Value: bars[95].High})
		if !c.pressMeasure(PlotPoint{X: p2.X, Y: p2.Y - 4}) {
			t.Fatal("2nd click should finalize measure")
		}
		if c.MeasureActive() {
			t.Fatal("MeasureActive should be false after finalizing")
		}
		stats, ok := c.MeasureResult()
		if !ok {
			t.Fatal("MeasureResult should be available after finalizing")
		}
		if stats.BarCount != 16 {
			t.Fatalf("BarCount = %d, want 16", stats.BarCount)
		}
		wantDelta := bars[95].High - bars[80].Low
		if math.Abs(stats.PriceDelta-wantDelta) > 1e-9 {
			t.Fatalf("PriceDelta = %v, want %v", stats.PriceDelta, wantDelta)
		}
		if !stats.HasPercent || !stats.HasAmplitude || stats.TotalVolume <= 0 {
			t.Fatalf("invalid MeasureStats: %+v", stats)
		}
		if stats.DurationMs != bars[95].Timestamp-bars[80].Timestamp {
			t.Fatalf("DurationMs = %d, want %d", stats.DurationMs, bars[95].Timestamp-bars[80].Timestamp)
		}
		// Measure must NOT pollute DrawingDocument.
		if len(c.SnapshotDrawings().Drawings) != 0 {
			t.Fatal("measure polluted DrawingDocument")
		}
	})
	app.Settle()

	// Verify measurement card renders on its independent layer while visible.
	d := app.Find("id:klinechart-measure").Drawing
	if !hasDrawText(d, func(s string) bool { return strings.Contains(s, "16 bars") }) {
		t.Error("expected measurement stats card text on klinechart-measure")
	}

	// PrependHistory preserves anchors; clicking blank canvas clears finalized measure.
	app.Post(func() {
		if err := c.PrependHistory(bars[:40]); err != nil {
			t.Fatal(err)
		}
		stats, ok := c.MeasureResult()
		if !ok || stats.BarCount != 16 {
			t.Fatalf("PrependHistory broke measure: ok=%v stats=%+v", ok, stats)
		}
		// Drag-measure from armed state directly.
		c.BeginMeasure()
		f := c.coordinateFrameFor(c.bounds)
		pA, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[105].Timestamp, Value: bars[105].High})
		pB, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[95].Timestamp, Value: bars[95].Low})
		if !c.prepareMeasureDrag(pA) {
			t.Fatal("prepareMeasureDrag should capture initial drag when start==nil")
		}
		c.dragMeasure(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(pB.X), Y: core.Points(pB.Y)}})
		c.dragMeasure(core.PanEvent{Phase: core.GestureEnded, Position: core.Point{X: core.Points(pB.X), Y: core.Points(pB.Y)}})
		revStats, ok := c.MeasureResult()
		if !ok || revStats.PriceDelta >= 0 || revStats.BarCount != 11 {
			t.Fatalf("reverse drag measure mismatch: ok=%v stats=%+v", ok, revStats)
		}

		// Clicking blank area clears finalized measure.
		c.pressOverlay(PlotPoint{X: 10, Y: 10})
		if _, ok := c.MeasureResult(); ok {
			t.Fatal("clicking blank area should clear finalized measure")
		}
	})
	app.Settle()
}

func TestMeasureNegativeStartAndPaneRemoval(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars)

	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "osc", Label: "OSC"}); err != nil {
			t.Fatal(err)
		}
		// Simulate negative starting value on custom pane: HasPercent must be false (no NaN/Inf).
		c.measure.start = &DataPoint{Pane: "osc", Timestamp: bars[80].Timestamp, Value: -5.0}
		c.measure.end = &DataPoint{Pane: "osc", Timestamp: bars[80].Timestamp, Value: 3.0}
		c.touchMeasure()
		stats, ok := c.MeasureResult()
		if !ok {
			t.Fatal("expected valid stats on custom pane")
		}
		if stats.HasPercent || stats.HasAmplitude || stats.BarCount != 1 || stats.PriceDelta != 8.0 {
			t.Fatalf("unexpected negative/single-bar stats: %+v", stats)
		}
		// Removing custom pane must clear its measure.
		if err := c.RemovePane("osc"); err != nil {
			t.Fatalf("RemovePane(osc) err = %v", err)
		}
		if _, ok := c.MeasureResult(); ok {
			t.Fatal("RemovePane should clear measure anchored to removed pane")
		}
	})
	app.Settle()
}

func TestFinalizedRulerRefreshesWhenOnlyTheTailChanges(t *testing.T) {
	bars := historyBars(200)
	for i := range bars {
		bars[i].Volume = 20_000
	}
	bars[195].Volume = 100_000 // Axis unchanged by following updates.
	bars[198].Volume = 15_600
	app, c := withChart(t, bars)
	var x1, x2 core.Points
	app.Post(func() {
		c.BeginMeasure()
		g := c.geometry(c.bounds)
		x1, x2 = core.Points(g.Time.Center(190)), core.Points(g.Time.Center(199))
	})
	app.Settle()
	app.PressAt("id:klinechart", core.Point{X: x1, Y: 138})
	app.PressAt("id:klinechart", core.Point{X: x2, Y: 156})
	app.Settle()
	assertVolume := func(want string) {
		t.Helper()
		d := app.Find("id:klinechart-measure").Drawing
		if !hasDrawText(d, func(s string) bool { return strings.Contains(s, want) }) {
			var texts []string
			if d != nil {
				for _, op := range d.Ops {
					if op.Text != "" {
						texts = append(texts, op.Text)
					}
				}
			}
			var result MeasureStats
			var ok bool
			app.Post(func() { result, ok = c.MeasureResult() })
			app.Settle()
			t.Fatalf("expected recorded ruler text to contain %q, got %v; stats=%+v, ok=%v (x1=%g, x2=%g)", want, texts, result, ok, x1, x2)
		}
	}
	assertVolume("Vol 275.6K")
	plotBefore := app.Find("id:klinechart-plot").Drawing
	drawingsBefore := app.Find("id:klinechart-drawings").Drawing
	last := bars[len(bars)-1]
	last.Volume = 45_000
	app.Post(func() {
		p0, r0 := c.plotRevision.Get(), c.tailRevision.Get()
		if err := c.UpdateBar(last); err != nil {
			t.Fatal(err)
		}
		if c.plotRevision.Get() != p0 || c.tailRevision.Get() != r0+1 {
			t.Fatal("expected a same-scale tail-only update")
		}
		if stats, ok := c.MeasureResult(); !ok || stats.TotalVolume != 300_600 {
			t.Fatalf("unexpected MeasureResult: %+v, ok=%v", stats, ok)
		}
	})
	app.Settle()
	assertVolume("Vol 300.6K")
	if app.Find("id:klinechart-plot").Drawing != plotBefore || app.Find("id:klinechart-drawings").Drawing != drawingsBefore {
		t.Fatal("tail ruler refresh re-recorded an unrelated layer")
	}
	// Once a new bar arrives the finalized selection does not follow it.
	next := last
	next.Timestamp += bars[199].Timestamp - bars[198].Timestamp
	app.Post(func() {
		if err := c.UpdateBar(next); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	assertVolume("Vol 300.6K")
	stableRuler := app.Find("id:klinechart-measure").Drawing
	next.Volume = 50_000
	app.Post(func() {
		if err := c.UpdateBar(next); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	if app.Find("id:klinechart-measure").Drawing != stableRuler {
		t.Fatal("a tick outside the finalized selection re-recorded the ruler")
	}
}

func TestMeasurePreviewAndDragKeepDrawingsLayerStable(t *testing.T) {
	bars := historyBars(160)
	app, c := withChart(t, bars)
	var start, hover core.Point
	app.Post(func() {
		if err := c.SetMagnetMode(MagnetOff); err != nil {
			t.Fatal(err)
		}
		g := c.geometry(c.bounds)
		vr := g.Time.Visible()
		mid := (vr.From + vr.To) / 2
		anchor := DataPoint{Pane: PricePane, Timestamp: bars[mid].Timestamp, Value: bars[mid].Close}
		if err := c.AddDrawing(Drawing{ID: "keep", Kind: HorizontalLine, Start: anchor}); err != nil {
			t.Fatal(err)
		}
		c.BeginMeasure()
		start = core.Point{X: core.Points(g.Time.Center(mid)), Y: core.Points((g.PriceTop + g.PriceBottom) / 2)}
		hover = core.Point{X: core.Points(g.Time.Center(mid + 10)), Y: core.Points((g.PriceTop+g.PriceBottom)/2 + 24)}
	})
	app.Settle()
	drawings := app.Find("id:klinechart-drawings").Drawing
	if drawings == nil {
		t.Fatal("missing drawings layer")
	}

	app.PressAt("id:klinechart", start)
	app.Settle()
	if app.Find("id:klinechart-drawings").Drawing != drawings {
		t.Fatal("placing the measure start re-recorded the drawings layer")
	}
	measure := app.Find("id:klinechart-measure").Drawing
	app.HoverAt("id:klinechart", hover)
	app.Settle()
	if app.Find("id:klinechart-drawings").Drawing != drawings {
		t.Fatal("measure preview re-recorded the drawings layer")
	}
	if app.Find("id:klinechart-measure").Drawing == measure {
		t.Fatal("measure preview did not update the measure layer")
	}
	app.PressAt("id:klinechart", hover)
	app.Settle()
	if app.Find("id:klinechart-drawings").Drawing != drawings {
		t.Fatal("finalizing measure re-recorded the drawings layer")
	}
	var stats MeasureStats
	var measured bool
	app.Post(func() {
		stats, measured = c.MeasureResult()
		c.BeginMeasure()
	})
	app.Settle()
	if !measured || stats.TotalVolume <= 0 {
		t.Fatalf("unexpected measure result: %+v ok=%v", stats, measured)
	}
	app.DragAt("id:klinechart", start, core.Point{X: hover.X - start.X, Y: hover.Y - start.Y})
	app.Settle()
	if app.Find("id:klinechart-drawings").Drawing != drawings {
		t.Fatal("measure drag re-recorded the drawings layer")
	}
	app.Post(func() { _, measured = c.MeasureResult() })
	app.Settle()
	if !measured {
		t.Fatal("measure drag did not finalize")
	}
}
