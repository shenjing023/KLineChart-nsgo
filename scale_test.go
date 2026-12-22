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

func TestV03LogScalePanAcrossNonPositiveRange(t *testing.T) {
	bars := historyBars(260)
	for i := range bars {
		if i < 160 {
			bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close = 100, 110, 90, 105
		} else {
			bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close = -2, 5, -5, 1
		}
	}
	app, c := withChart(t, bars)

	app.Post(func() {
		if err := c.SetPriceScaleMode(ScaleLog); err != nil {
			t.Fatal(err)
		}
		// Start on the non-positive right side (falls back to linear) and pan into the positive left side.
		for range 25 {
			c.pointerPan(-8)
			if slab := c.slide.Get(); slab != nil {
				if slab.price.Mode == chartcore.ScaleModeLog && slab.price.Low <= 0 {
					t.Fatalf("invalid log panSlab scale with Low<=0: %+v", slab.price)
				}
			}
		}
		c.finishPan()
		// Now on the positive left side (ScaleModeLog); pan back into the non-positive right side.
		for range 25 {
			c.pointerPan(8)
			if slab := c.slide.Get(); slab != nil {
				if slab.price.Mode == chartcore.ScaleModeLog && slab.price.Low <= 0 {
					t.Fatalf("invalid log panSlab scale when panning back: %+v", slab.price)
				}
			}
		}
		c.finishPan()
	})
	app.Settle()
}
