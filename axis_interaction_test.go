package klinechart

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestAxisDragScalesPanesIndependentlyAndLocksDuringPan(t *testing.T) {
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
		origMacd, _ := f2.scales.get("macd")
		dragRightAxis((macdBounds.Top+macdBounds.Bottom)/2, 70)
		if c.PaneAutoScale("macd") {
			t.Error("macd pane should be manual after drag")
		}
		f3 := c.displayFrame()
		afterMacd, _ := f3.scales.get("macd")
		if afterMacd.High-afterMacd.Low <= origMacd.High-origMacd.Low {
			t.Errorf("macd span did not expand: before=%+v after=%+v", origMacd, afterMacd)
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

func TestAxisDoubleClickResetAndLifecycle(t *testing.T) {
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
