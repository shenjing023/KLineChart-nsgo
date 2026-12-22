package klinechart

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestV04FactoryValidationAndStyleBounds(t *testing.T) {
	if _, err := NewMA(); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewMA() err = %v, want ErrIndicator", err)
	}
	if _, err := NewMA(5, 5); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewMA duplicate err = %v, want ErrIndicator", err)
	}
	if _, err := NewMA(1, 2, 3, 4, 5, 6, 7, 8, 9); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewMA >8 periods err = %v, want ErrIndicator", err)
	}
	if _, err := NewMA(0); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewMA(0) err = %v, want ErrIndicator", err)
	}
	if _, err := NewMA(2001); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewMA(2001) err = %v, want ErrIndicator", err)
	}
	if _, err := NewVOLMA(5, 5); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewVOLMA duplicate err = %v, want ErrIndicator", err)
	}
	if _, err := NewEMA(10, 10); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewEMA duplicate err = %v, want ErrIndicator", err)
	}
	if _, err := NewRSI(6, 6); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewRSI duplicate err = %v, want ErrIndicator", err)
	}
	if _, err := NewRSIWilder(6, 6); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewRSIWilder duplicate err = %v, want ErrIndicator", err)
	}
	if _, err := NewMACD(12, 12, 9); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewMACD fast==slow err = %v, want ErrIndicator", err)
	}
	if _, err := NewMACD(0, 26, 9); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewMACD fast<1 err = %v, want ErrIndicator", err)
	}
	if _, err := NewBOLL(1, 2); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewBOLL period<2 err = %v, want ErrIndicator", err)
	}
	if _, err := NewBOLL(20, 0); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewBOLL mult<=0 err = %v, want ErrIndicator", err)
	}
	if _, err := NewBOLL(20, math.NaN()); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewBOLL NaN mult err = %v, want ErrIndicator", err)
	}
	if _, err := NewKDJ(0, 3, 3); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewKDJ period<1 err = %v, want ErrIndicator", err)
	}
	if _, err := NewKDJ(9, 0, 3); !errors.Is(err, ErrIndicator) {
		t.Fatalf("NewKDJ kSmooth<1 err = %v, want ErrIndicator", err)
	}

	app, c := withChart(t, historyBars(40))
	app.Post(func() {
		// 8-period Wilder RSI needs StateSize = 17 (> 16, <= 32).
		w8, err := NewRSIWilder(2, 4, 6, 8, 10, 12, 14, 16)
		if err != nil {
			t.Fatalf("NewRSIWilder(8 periods) err = %v", err)
		}
		if w8.StateSize != 17 {
			t.Fatalf("StateSize = %d, want 17", w8.StateSize)
		}
		if err := c.RegisterIndicator("RSIW8", w8); err != nil {
			t.Fatalf("RegisterIndicator(RSIW8) err = %v", err)
		}

		// Invalid LineWidth and StateSize > 32 must be rejected.
		badW, _ := NewMA(5)
		badW.Plots[0].LineWidth = -1
		if err := c.RegisterIndicator("BADW1", badW); !errors.Is(err, ErrIndicator) {
			t.Errorf("negative LineWidth err = %v, want ErrIndicator", err)
		}
		badW.Plots[0].LineWidth = 12.1
		if err := c.RegisterIndicator("BADW2", badW); !errors.Is(err, ErrIndicator) {
			t.Errorf("LineWidth > 12 err = %v, want ErrIndicator", err)
		}
		badW.Plots[0].LineWidth = math.NaN()
		if err := c.RegisterIndicator("BADW3", badW); !errors.Is(err, ErrIndicator) {
			t.Errorf("NaN LineWidth err = %v, want ErrIndicator", err)
		}
		badState, _ := NewMA(5)
		badState.StateSize = 33
		if err := c.RegisterIndicator("BADS", badState); !errors.Is(err, ErrIndicator) {
			t.Errorf("StateSize > 32 err = %v, want ErrIndicator", err)
		}
	})
	app.Settle()
}

func TestV04FactoriesPrependAndTailConsistency(t *testing.T) {
	all := historyBars(160)
	fullApp, full := withChart(t, all)
	incApp, inc := withChart(t, all[80:159])

	defs := map[string]struct {
		def  IndicatorDefinition
		pane PaneID
	}{
		"CMA":    {mustDef(NewMA(5, 10, 20, 60)), PricePane},
		"CVOLMA": {mustDef(NewVOLMA(5, 10)), VolumePane},
		"CEMA":   {mustDef(NewEMA(5, 13)), PricePane},
		"CMACD":  {mustDef(NewMACD(6, 13, 5)), PaneID("sub1")},
		"CBOLL":  {mustDef(NewBOLL(10, 1.5)), PricePane},
		"CRSI":   {mustDef(NewRSI(5, 10)), PaneID("sub2")},
		"CRSIW":  {mustDef(NewRSIWilder(5, 10)), PaneID("sub2")},
		"CKDJ":   {mustDef(NewKDJ(5, 2, 2)), PaneID("sub1")},
	}

	install := func(c *Chart) {
		if err := c.AddPane(PaneOptions{ID: PaneID("sub1"), Label: "Sub 1", Weight: 1}); err != nil {
			t.Fatal(err)
		}
		if err := c.AddPane(PaneOptions{ID: PaneID("sub2"), Label: "Sub 2", Weight: 1}); err != nil {
			t.Fatal(err)
		}
		for id, spec := range defs {
			if err := c.RegisterIndicator(id, spec.def); err != nil {
				t.Fatalf("RegisterIndicator(%s): %v", id, err)
			}
			if err := c.AddIndicator("inst-"+id, id, spec.pane); err != nil {
				t.Fatalf("AddIndicator(%s): %v", id, err)
			}
		}
	}

	fullApp.Post(func() { install(full) })
	fullApp.Settle()

	incApp.Post(func() {
		install(inc)
		if err := inc.PrependHistory(all[40:80]); err != nil {
			t.Fatal(err)
		}
		if err := inc.PrependHistory(all[0:40]); err != nil {
			t.Fatal(err)
		}
		if err := inc.UpdateBar(all[159]); err != nil {
			t.Fatal(err)
		}
	})
	incApp.Settle()

	fullApp.Post(func() {
		incApp.Post(func() {
			for id, spec := range defs {
				instID := "inst-" + id
				for _, b := range all {
					for out := range spec.def.Plots {
						fv, fok := full.IndicatorValue(instID, b.Timestamp, out)
						iv, iok := inc.IndicatorValue(instID, b.Timestamp, out)
						if fok != iok {
							t.Fatalf("%s out=%d ts=%d presence mismatch: full=%v inc=%v", id, out, b.Timestamp, fok, iok)
						}
						if fok && math.Abs(fv-iv) > 1e-9 {
							t.Fatalf("%s out=%d ts=%d value mismatch: full=%g inc=%g", id, out, b.Timestamp, fv, iv)
						}
					}
				}
			}
		})
	})
	fullApp.Settle()
	incApp.Settle()
}

func TestV04UpdateAndUnregisterIndicatorAndPlotDotDashed(t *testing.T) {
	bars := historyBars(80)
	app, c := withChart(t, bars)

	app.Post(func() {
		c.SetPaneLegendsVisible(true)
		ma1 := mustDef(NewMA(5, 10))
		ma1.Plots[0].LineWidth = 2.0
		ma1.Plots[1].Dashed = true
		if err := c.RegisterIndicator("MYMA", ma1); err != nil {
			t.Fatal(err)
		}
		if err := c.AddIndicator("ma-inst", "MYMA", PricePane); err != nil {
			t.Fatal(err)
		}
		// Unregister removes definition from registry without touching running instance.
		if !c.UnregisterIndicator("MYMA") {
			t.Fatal("UnregisterIndicator(MYMA) returned false")
		}
		if c.UnregisterIndicator("MYMA") {
			t.Fatal("second UnregisterIndicator(MYMA) should return false")
		}
		if _, ok := c.IndicatorValue("ma-inst", bars[len(bars)-1].Timestamp, 0); !ok {
			t.Fatal("running indicator lost values after UnregisterIndicator")
		}
		// Same ID can be re-registered after unregistering.
		if err := c.RegisterIndicator("MYMA", mustDef(NewMA(3))); err != nil {
			t.Fatalf("re-register MYMA failed: %v", err)
		}

		// UpdateIndicator replaces definition in place and preserves pane & order.
		dotDef := IndicatorDefinition{
			Name:     "CloseDot",
			Lookback: 1,
			Plots: []IndicatorPlot{
				{Name: "DOT", Kind: PlotDot, Color: core.RGBA(0xf4bb67, 1), LineWidth: 2.0},
			},
			Calculate: func(in IndicatorInput, v, _ []float64) {
				v[0] = in.Current().Close
			},
		}
		if err := c.UpdateIndicator("ma-inst", dotDef); err != nil {
			t.Fatalf("UpdateIndicator failed: %v", err)
		}
		if err := c.UpdateIndicator("missing", dotDef); !errors.Is(err, ErrIndicator) {
			t.Errorf("UpdateIndicator unknown err = %v, want ErrIndicator", err)
		}
		v, ok := c.IndicatorValue("ma-inst", bars[len(bars)-1].Timestamp, 0)
		if !ok || math.Abs(v-bars[len(bars)-1].Close) > 1e-9 {
			t.Fatalf("updated PlotDot value = %g (ok=%v), want %g", v, ok, bars[len(bars)-1].Close)
		}
	})
	app.Settle()

	legend := app.Find("id:klinechart-legends-price").Drawing
	if !hasDrawText(legend, func(s string) bool { return strings.HasPrefix(s, "DOT ") }) {
		t.Error("expected updated indicator plot DOT in price pane legend")
	}

	// Single-bar chart tail must still render PlotDot cleanly without panic.
	oneApp, one := withChart(t, bars[:1])
	oneApp.Post(func() {
		dotDef := IndicatorDefinition{
			Name:     "OneDot",
			Lookback: 1,
			Plots:    []IndicatorPlot{{Name: "D", Kind: PlotDot, Color: core.RGBA(0xf4bb67, 1)}},
			Calculate: func(in IndicatorInput, v, _ []float64) {
				v[0] = in.Current().Close
			},
		}
		if err := one.RegisterIndicator("ONEDOT", dotDef); err != nil {
			t.Fatal(err)
		}
		if err := one.AddIndicator("od", "ONEDOT", PricePane); err != nil {
			t.Fatal(err)
		}
	})
	oneApp.Settle()
	tail := oneApp.Find("id:klinechart-tail").Drawing
	if tail == nil {
		t.Error("expected non-empty tail drawing for single-bar PlotDot")
	}
}
