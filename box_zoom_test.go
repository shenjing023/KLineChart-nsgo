package klinechart

import (
	"math"
	"strings"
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

func TestV03ReviewFixesBoxZoomMutualExclusionAndVWAPLegend(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars)

	var clickPt core.Point
	app.Post(func() {
		c.SetPaneLegendsVisible(true)
		c.SetAveragePriceLineVisible(true)

		// BeginDrawing must symmetrically cancel armed box zoom.
		c.BeginBoxZoom()
		if !c.BoxZoomActive() {
			t.Fatal("expected BoxZoomActive true")
		}
		if err := c.BeginDrawing(TrendLine); err != nil {
			t.Fatal(err)
		}
		if c.BoxZoomActive() {
			t.Error("BeginDrawing did not cancel armed box zoom")
		}
		c.CancelDrawing()

		// Clicking while boxZoomArmed must not select an existing drawing.
		f := c.displayFrame()
		vis := f.geometry.Time.Visible()
		idx := vis.From + (vis.To-vis.From)/2
		val := bars[idx].Close
		if err := c.AddDrawing(Drawing{
			ID:    "h-block",
			Kind:  HorizontalLine,
			Start: DataPoint{Pane: PricePane, Timestamp: bars[idx].Timestamp, Value: val},
		}); err != nil {
			t.Fatal(err)
		}
		pt, ok := c.DataToScreen(DataPoint{Pane: PricePane, Timestamp: bars[idx].Timestamp, Value: val})
		if !ok {
			t.Fatal("DataToScreen failed")
		}
		clickPt = core.Point{X: core.Points(pt.X), Y: core.Points(pt.Y)}
		c.BeginBoxZoom()
	})
	app.Settle()

	app.PressAt("id:klinechart", clickPt)
	app.Post(func() {
		if c.SelectedDrawing() != "" {
			t.Errorf("click while boxZoomArmed selected drawing %q", c.SelectedDrawing())
		}
		if c.boxZoomDrag != nil {
			t.Error("click while boxZoomArmed left stale boxZoomDrag")
		}
	})
	app.Settle()

	// Price pane legend should include AVG readout when VWAP is visible.
	legend := app.Find("id:klinechart-legends-price").Drawing
	if !hasDrawText(legend, func(s string) bool { return strings.HasPrefix(s, "AVG ") }) {
		t.Error("expected AVG readout in price pane legend when VWAP is visible")
	}

	// Shift key name matching across desktop backends.
	for _, key := range []string{"shift", "Shift", "ShiftLeft", "ShiftRight", "Shift_L", "Shift_R"} {
		if !isShiftKey(key) {
			t.Errorf("isShiftKey(%q) = false, want true", key)
		}
	}
	for _, key := range []string{"", "ControlLeft", "Alt", "Escape"} {
		if isShiftKey(key) {
			t.Errorf("isShiftKey(%q) = true, want false", key)
		}
	}
}
