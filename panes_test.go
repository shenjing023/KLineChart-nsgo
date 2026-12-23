package klinechart

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

func TestDividerDragTwoPanesAndMultiPaneIsolation(t *testing.T) {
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

func TestPaneCollapseMaximizeAndPreservesState(t *testing.T) {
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

func TestPaneScaleSetValueSemantics(t *testing.T) {
	var set paneScaleSet
	set.set("zero", chartcore.PriceScale{})
	if set.n != 1 {
		t.Fatalf("a real zero scale must occupy a slot: n=%d", set.n)
	}
	if scale, ok := set.get("zero"); !ok || scale != (chartcore.PriceScale{}) {
		t.Fatalf("zero scale lookup = %+v, %v", scale, ok)
	}
	set.set("b", chartcore.PriceScale{Low: 1})
	set.remove("zero")
	if _, ok := set.get("zero"); ok {
		t.Fatal("removed slot was not cleared")
	}
	if scale, ok := set.get("b"); !ok || scale.Low != 1 {
		t.Fatalf("surviving slot = %+v, %v", scale, ok)
	}
	if set == (paneScaleSet{}) {
		t.Fatal("non-empty set equals the empty set")
	}
	snapshot := set
	set.set("c", chartcore.PriceScale{High: 2})
	if _, ok := snapshot.get("c"); ok {
		t.Fatal("value copy was mutated by a later set")
	}
	set.remove("b")
	set.set("b", chartcore.PriceScale{Low: 3})
	if scale, _ := set.get("b"); scale.Low != 3 {
		t.Fatalf("re-membered slot = %+v", scale)
	}
	if snapshot.n != 1 {
		t.Fatalf("snapshot changed through the source set: n=%d", snapshot.n)
	}
}

func TestTenIndicatorAxesSurviveEveryRegistrationOrder(t *testing.T) {
	bars := historyBars(150)
	orders := []struct {
		name  string
		steps []string
	}{
		{"main last", []string{"panes", "volume", "main"}},
		{"volume last", []string{"main", "panes", "volume"}},
		{"sub last", []string{"main", "volume", "panes"}},
	}
	for _, order := range orders {
		t.Run(order.name, func(t *testing.T) {
			app, c := withChart(t, bars)
			app.Post(func() {
				if err := c.RegisterIndicator("MA1", mustDef(NewMA(1))); err != nil {
					t.Error(err)
				}
				for _, step := range order.steps {
					switch step {
					case "main":
						if err := c.AddIndicator("main-ma", "MA1", PricePane); err != nil {
							t.Error(err)
						}
					case "volume":
						if err := c.AddIndicator("vol-ma", "MA1", VolumePane); err != nil {
							t.Error(err)
						}
					case "panes":
						for i := 0; i < 8; i++ {
							id := PaneID(fmt.Sprintf("p%d", i))
							if err := c.AddPane(PaneOptions{ID: id, Label: string(id)}); err != nil {
								t.Error(err)
							}
							if err := c.AddIndicator(fmt.Sprintf("p%d-ma", i), "MA1", id); err != nil {
								t.Error(err)
							}
						}
					}
				}
			})
			app.Settle()
			var frame coordinateFrame
			app.Post(func() { frame = c.displayFrame() })
			app.Settle()
			r := frame.geometry.Time.Visible()
			want := paddedRange(c.data.Bar(r.From).Close, c.data.Bar(r.To-1).Close, 1e-6)
			if frame.scales.n != 8 {
				t.Fatalf("scale set has %d slots, want 8 custom panes", frame.scales.n)
			}
			for i := 0; i < 8; i++ {
				id := PaneID(fmt.Sprintf("p%d", i))
				scale, ok := frame.scales.get(id)
				if !ok {
					t.Errorf("pane %s missing from the scale set", id)
					continue
				}
				if math.Abs(scale.Low-want.Low) > 1e-9 || math.Abs(scale.High-want.High) > 1e-9 {
					t.Errorf("pane %s scale = %+v, want %+v", id, scale, want)
				}
				axis, _, visible := frame.axis(id)
				pt, ok := c.screenAt(frame, DataPoint{Pane: id, Timestamp: bars[len(bars)-1].Timestamp, Value: 150})
				if !visible || !ok || pt.Y < axis.Top || pt.Y > axis.Bottom {
					t.Errorf("pane %s does not project the latest value inside its bounds", id)
				}
			}
			if _, ok := frame.scales.get(VolumePane); ok {
				t.Error("a non-negative volume indicator must merge into the volume axis")
			}
			vs := volumeScale(frame.volume, frame.scales)
			if vs.Low != 0 || vs.High < 150 {
				t.Errorf("volume scale = %+v", vs)
			}
			if frame.price.High < 150 {
				t.Errorf("price scale misses main indicator or candles: %+v", frame.price)
			}
			plot := app.Find("id:klinechart-plot").Drawing
			labels := 0
			if plot != nil {
				wantLabel := shortNumber(want.High)
				for _, op := range plot.Ops {
					if op.Text == wantLabel {
						labels++
					}
				}
			}
			if labels < 8 {
				t.Errorf("plot drew %d custom pane axis labels for %s, want at least 8", labels, shortNumber(want.High))
			}
		})
	}
}

func TestTenPaneScalesKeepSignedVolumeManualTailAndPan(t *testing.T) {
	bars := historyBars(150)
	app, c := withChart(t, bars)
	app.Post(func() {
		if err := c.RegisterIndicator("MA1", mustDef(NewMA(1))); err != nil {
			t.Error(err)
		}
		signed := IndicatorDefinition{
			Name:     "Signed",
			Lookback: 1,
			Plots:    []IndicatorPlot{{Name: "S", Kind: PlotLine, Color: core.RGBA(0xffffff, 1)}},
			Calculate: func(in IndicatorInput, values, _ []float64) {
				values[0] = (in.Current().Close - 100) * 1000
			},
		}
		if err := c.RegisterIndicator("SIGNED", signed); err != nil {
			t.Error(err)
		}
		if err := c.AddIndicator("main-ma", "MA1", PricePane); err != nil {
			t.Error(err)
		}
		if err := c.AddIndicator("signed-vol", "SIGNED", VolumePane); err != nil {
			t.Error(err)
		}
		for i := 0; i < 8; i++ {
			id := PaneID(fmt.Sprintf("p%d", i))
			if err := c.AddPane(PaneOptions{ID: id, Label: string(id)}); err != nil {
				t.Error(err)
			}
			if err := c.AddIndicator(fmt.Sprintf("p%d-ma", i), "MA1", id); err != nil {
				t.Error(err)
			}
		}
		c.manualScales = map[PaneID]chartcore.PriceScale{"p7": {Low: 0, High: 1000}}
		c.invalidate()
	})
	app.Settle()
	app.Post(func() {
		f := c.displayFrame()
		if f.scales.n != 9 {
			t.Fatalf("scale set has %d slots, want signed volume plus 8 custom panes", f.scales.n)
		}
		vol, ok := f.scales.get(VolumePane)
		if !ok || vol.Low >= 0 {
			t.Fatalf("signed volume scale missing or not crossing zero: %+v, %v", vol, ok)
		}
		if manual, ok := f.scales.get("p7"); !ok || manual != (chartcore.PriceScale{Low: 0, High: 1000}) {
			t.Fatalf("manual pane scale = %+v, %v", manual, ok)
		}
		if p6, ok := f.scales.get("p6"); !ok || p6.High < 150 {
			t.Fatalf("p6 scale = %+v, %v", p6, ok)
		}
	})
	app.Settle()

	var beforePan []chartcore.PriceScale
	var afterPan []chartcore.PriceScale
	var slab *panSlab
	app.Post(func() {
		f := c.displayFrame()
		for i := 0; i < 8; i++ {
			s, _ := f.scales.get(PaneID(fmt.Sprintf("p%d", i)))
			beforePan = append(beforePan, s)
		}
		last := bars[len(bars)-1]
		last.Close += 0.4
		if err := c.UpdateBar(last); err != nil {
			t.Error(err)
		}
		f = c.displayFrame()
		if p6, ok := f.scales.get("p6"); !ok || p6.High <= beforePan[6].High {
			t.Errorf("tail update did not grow the p6 axis: %+v -> %+v", beforePan[6], p6)
		}
		c.ZoomAt(100, 1)
		c.pointerPan(-10)
		slab = c.slide.Get()
		if slab == nil {
			t.Error("drag did not build a retained slab")
			return
		}
		if slab.panes.n != 9 {
			t.Errorf("slab scale set has %d slots, want 9", slab.panes.n)
		}
		if _, ok := slab.panes.get("p7"); !ok {
			t.Error("slab lost the eighth custom pane")
		}
		if _, ok := slab.panes.get(VolumePane); !ok {
			t.Error("slab lost the signed volume axis")
		}
		c.finishPan()
		f = c.displayFrame()
		for i := 0; i < 8; i++ {
			s, _ := f.scales.get(PaneID(fmt.Sprintf("p%d", i)))
			afterPan = append(afterPan, s)
		}
	})
	app.Settle()
	if len(afterPan) != 8 {
		t.Fatalf("after pan collected %d scales", len(afterPan))
	}

	var exportTexts []string
	app.Post(func() {
		const w, h = 800, 500
		d := core.NewDrawing(nil)
		c.recordExport(d, w, h, ExportOptions{Width: w, Height: h})
		for _, op := range d.Ops {
			if op.Text != "" {
				exportTexts = append(exportTexts, op.Text)
			}
		}
		viewCopy := c.window
		viewCopy.Resize(chartcore.PlotWidth(w, h, c.precision))
		g := c.geometryForViewport(core.Size{Width: w, Height: h}, viewCopy)
		r := g.Time.Visible()
		want := paddedRange(c.data.Bar(r.From).Close, c.data.Bar(r.To-1).Close, 1e-6)
		count, manual := 0, 0
		for _, text := range exportTexts {
			switch text {
			case shortNumber(want.High):
				count++
			case shortNumber(1000):
				manual++
			}
		}
		if count < 7 {
			t.Errorf("export drew %d automatic pane labels for %s, want at least 7", count, shortNumber(want.High))
		}
		if manual == 0 {
			t.Error("export lost the manual pane scale label")
		}
	})
	app.Settle()
	_ = afterPan
}

func TestTwoPaneDefaultWeightHasNoHeightJump(t *testing.T) {
	app, c := withChart(t, historyBars(120))
	app.Post(func() {
		size := core.Size{Width: 1180, Height: 620}
		before := c.geometry(size)
		if err := c.SetPaneWeight(PricePane, chartcore.DefaultPriceWeight+0.01); err != nil {
			t.Fatal(err)
		}
		after := c.geometry(size)
		if delta := math.Abs(after.PriceBottom - before.PriceBottom); delta >= 1.0 {
			t.Fatalf("two-pane PriceBottom jumped %g pt after a 0.01 weight change: %g -> %g", delta, before.PriceBottom, after.PriceBottom)
		}
	})
	app.Settle()
}
