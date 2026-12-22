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
