package klinechart

import (
	"errors"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestV05MagnetModesThresholdAndCtrlToggle(t *testing.T) {
	bars := historyBars(120)
	// Make bar 100 have wide OHLC spread for unambiguous threshold testing.
	bars[100].Open = 110
	bars[100].High = 135
	bars[100].Low = 95
	bars[100].Close = 120
	app, c := withChart(t, bars)

	if c.MagnetMode() != MagnetOff {
		t.Fatalf("default MagnetMode = %q, want %q", c.MagnetMode(), MagnetOff)
	}
	if !MagnetOff.Valid() || !MagnetWeak.Valid() || !MagnetStrong.Valid() || MagnetMode("invalid").Valid() {
		t.Fatal("MagnetMode.Valid() mismatch")
	}
	if err := c.SetMagnetMode("bad"); !errors.Is(err, ErrMagnet) {
		t.Fatalf("SetMagnetMode(bad) = %v, want ErrMagnet", err)
	}

	app.Post(func() {
		f := c.coordinateFrameFor(c.bounds)
		highPt, ok := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[100].Timestamp, Value: bars[100].High})
		if !ok {
			t.Fatal("bar 100 High not convertible to screen")
		}
		axis, _, _ := f.axis(PricePane)

		// 1. MagnetOff: no snapping even 2 pt away from High.
		nearHigh := PlotPoint{X: highPt.X, Y: max(axis.Top+1, highPt.Y-2)}
		dpOff, snappedOff, ok := c.snapDataAt(f, nearHigh)
		if !ok || snappedOff || dpOff.Value == bars[100].High {
			t.Fatalf("MagnetOff should not snap: dp=%+v snapped=%v ok=%v", dpOff, snappedOff, ok)
		}

		// 2. MagnetWeak: <= 16pt snaps to High; > 16pt does not snap.
		if err := c.SetMagnetMode(MagnetWeak); err != nil {
			t.Fatal(err)
		}
		within := PlotPoint{X: highPt.X, Y: max(axis.Top+1, highPt.Y-10)}
		dpWeakIn, snappedIn, ok := c.snapDataAt(f, within)
		if !ok || !snappedIn || dpWeakIn.Value != bars[100].High {
			t.Fatalf("MagnetWeak within 16pt = (%v, snapped=%v, ok=%v), want High=%v", dpWeakIn.Value, snappedIn, ok, bars[100].High)
		}
		// Pick a point far below Low (near axis.Bottom) so distance > 16pt from all OHLC.
		lowPt, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[100].Timestamp, Value: bars[100].Low})
		farY := min(axis.Bottom-1, lowPt.Y+30)
		if math.Abs(farY-lowPt.Y) > magnetWeakThreshold {
			dpWeakOut, snappedOut, ok := c.snapDataAt(f, PlotPoint{X: highPt.X, Y: farY})
			if !ok || snappedOut {
				t.Fatalf("MagnetWeak outside 16pt should not snap: dp=%+v snapped=%v", dpWeakOut, snappedOut)
			}
		}

		// 3. MagnetStrong: snaps even far from Low.
		if err := c.SetMagnetMode(MagnetStrong); err != nil {
			t.Fatal(err)
		}
		dpStrong, snappedStrong, ok := c.snapDataAt(f, PlotPoint{X: highPt.X, Y: farY})
		if !ok || !snappedStrong || dpStrong.Value != bars[100].Low {
			t.Fatalf("MagnetStrong far = (%v, snapped=%v, ok=%v), want Low=%v", dpStrong.Value, snappedStrong, ok, bars[100].Low)
		}

		// 4. Ctrl temporary inversion: Strong + Ctrl => Off; Off + Ctrl => Weak.
		c.ctrlHeld = true
		_, snappedStrongCtrl, _ := c.snapDataAt(f, nearHigh)
		if snappedStrongCtrl {
			t.Fatal("MagnetStrong with ctrlHeld should temporarily disable snapping")
		}
		_ = c.SetMagnetMode(MagnetOff)
		dpOffCtrl, snappedOffCtrl, _ := c.snapDataAt(f, within)
		if !snappedOffCtrl || dpOffCtrl.Value != bars[100].High {
			t.Fatalf("MagnetOff with ctrlHeld should temporarily snap like Weak: dp=%+v snapped=%v", dpOffCtrl, snappedOffCtrl)
		}
		c.ctrlHeld = false

		// 5. Non-PricePane never snaps.
		_ = c.SetMagnetMode(MagnetStrong)
		volAxis, _, hasVol := f.axis(VolumePane)
		if hasVol {
			_, snappedVol, ok := c.snapDataAt(f, PlotPoint{X: highPt.X, Y: (volAxis.Top + volAxis.Bottom) / 2})
			if !ok || snappedVol {
				t.Fatalf("VolumePane should never magnet-snap: snapped=%v ok=%v", snappedVol, ok)
			}
		}
	})
	app.Settle()
}

func TestV05MagnetPlacementLogScaleAndIdleHoverZeroCost(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars[40:])

	var revBefore, revAfter uint64
	app.Post(func() {
		if err := c.SetMagnetMode(MagnetStrong); err != nil {
			t.Fatal(err)
		}
		revBefore = c.drawing.revision.Get()
		// Idle hover with no active tool must NOT touch drawing.revision or magnetSnap.
		f := c.coordinateFrameFor(c.bounds)
		p, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[100].Timestamp, Value: bars[100].High})
		c.previewOverlay(p)
		revAfter = c.drawing.revision.Get()
		if revAfter != revBefore || c.magnetSnap != nil {
			t.Fatalf("idle hover touched drawing state: rev %d->%d snap=%v", revBefore, revAfter, c.magnetSnap)
		}

		// Verify placement and preview under ScaleLog.
		if err := c.SetPriceScaleMode(ScaleLog); err != nil {
			t.Fatal(err)
		}
		if err := c.BeginDrawing(TrendLine); err != nil {
			t.Fatal(err)
		}
		f = c.coordinateFrameFor(c.bounds)
		p1, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[90].Timestamp, Value: bars[90].High})
		p2, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[105].Timestamp, Value: bars[105].Low})
		c.previewOverlay(PlotPoint{X: p1.X, Y: p1.Y - 4})
		if c.magnetSnap == nil || c.magnetSnap.Value != bars[90].High {
			t.Fatalf("expected magnet preview ring at bar 90 High=%v, got %+v", bars[90].High, c.magnetSnap)
		}
		c.pressOverlay(PlotPoint{X: p1.X, Y: p1.Y - 4})
		c.pressOverlay(PlotPoint{X: p2.X, Y: p2.Y + 4})
		if c.magnetSnap != nil {
			t.Fatalf("magnetSnap should clear after completing drawing: %+v", c.magnetSnap)
		}
		snap := c.SnapshotDrawings()
		if len(snap.Drawings) != 1 {
			t.Fatalf("expected 1 drawing, got %d", len(snap.Drawings))
		}
		d := snap.Drawings[0]
		if d.Start.Value != bars[90].High || d.End.Value != bars[105].Low {
			t.Fatalf("snapped endpoints mismatch under ScaleLog: start=%v (want %v) end=%v (want %v)",
				d.Start.Value, bars[90].High, d.End.Value, bars[105].Low)
		}

		// PrependHistory preserves exact snapped OHLC values.
		if err := c.PrependHistory(bars[:40]); err != nil {
			t.Fatal(err)
		}
		snap2 := c.SnapshotDrawings()
		if snap2.Drawings[0].Start.Value != bars[90].High || snap2.Drawings[0].End.Value != bars[105].Low {
			t.Fatal("PrependHistory altered snapped drawing values")
		}

		// Whole-line drag must NOT magnet-snap; HorizontalLine drag MUST magnet-snap.
		if err := c.AddDrawing(Drawing{
			ID:    "h1",
			Kind:  HorizontalLine,
			Start: DataPoint{Pane: PricePane, Timestamp: bars[100].Timestamp, Value: bars[100].Open},
		}); err != nil {
			t.Fatal(err)
		}
		f = c.coordinateFrameFor(c.bounds)
		hStart, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[100].Timestamp, Value: bars[100].Open})
		hTarget, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[100].Timestamp, Value: bars[100].High})
		c.drawing.drag = &drawingDrag{
			orig:   cloneDrawing(c.drawing.items[c.drawingIndex("h1")]),
			start:  hStart,
			handle: 0,
		}
		c.dragDrawing(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(hTarget.X), Y: core.Points(hTarget.Y - 5)}})
		c.dragDrawing(core.PanEvent{Phase: core.GestureEnded, Position: core.Point{X: core.Points(hTarget.X), Y: core.Points(hTarget.Y - 5)}})
		if got := c.drawing.items[c.drawingIndex("h1")].Start.Value; got != bars[100].High {
			t.Fatalf("HorizontalLine drag did not magnet-snap: got %v, want %v", got, bars[100].High)
		}
	})
	app.Settle()
}
