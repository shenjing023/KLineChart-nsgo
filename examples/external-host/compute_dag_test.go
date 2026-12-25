package main

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

type spreadKernel struct{}

func (spreadKernel) ComputeRange(_ *time.Location, _ klinechart.ComputeBarView, inputs []klinechart.ComputeSeriesView, out klinechart.ComputeOutputWriter, from, to int, _ bool) {
	a, b := inputs[0], inputs[1]
	for i := from; i < to; i++ {
		out.Set(i, 0, a.At(i)-b.At(i))
	}
}

func (spreadKernel) UpdateTail(_ *time.Location, _ klinechart.ComputeBarView, inputs []klinechart.ComputeSeriesView, out klinechart.ComputeOutputWriter, _ bool) {
	n := inputs[0].Len()
	if n == 0 {
		return
	}
	out.Set(n-1, 0, inputs[0].At(n-1)-inputs[1].At(n-1))
}

func TestExternalHostComputeDAGCompositeAndCustomNode(t *testing.T) {
	eng := klinechart.NewComputeEngine(time.UTC)

	// 1. Register MA2(MA2(Close)) composite chain and verify prepend counterexample.
	ma1, err := klinechart.NewMA(2)
	if err != nil {
		t.Fatal(err)
	}
	ma1 = ma1.WithID("ma1")
	ma2, err := klinechart.NewMA(2)
	if err != nil {
		t.Fatal(err)
	}
	ma2 = ma2.WithID("ma2").WithInput(ma1.Output(0))
	if err := eng.AddNode(ma1); err != nil {
		t.Fatal(err)
	}
	if err := eng.AddNode(ma2); err != nil {
		t.Fatal(err)
	}
	// Verify fixed-input specs reject WithInput via AddNode.
	kdj, err := klinechart.NewKDJ(9, 3, 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.AddNode(kdj.WithID("kdj_bad").WithInput(ma1.Output(0))); !errors.Is(err, klinechart.ErrIndicator) {
		t.Fatalf("fixed-input KDJ WithInput err = %v, want ErrIndicator", err)
	}
	if err := eng.ReplaceBars([]klinechart.Bar{
		{Timestamp: 2000, Open: 2, High: 2, Low: 2, Close: 2, Volume: 1},
		{Timestamp: 3000, Open: 3, High: 3, Low: 3, Close: 3, Volume: 1},
	}); err != nil {
		t.Fatal(err)
	}
	if err := eng.PrependBars([]klinechart.Bar{
		{Timestamp: 1000, Open: 1, High: 1, Low: 1, Close: 1, Volume: 1},
	}); err != nil {
		t.Fatal(err)
	}
	if v, ok := eng.ValueByTime("ma2", 3000, 0); !ok || math.Abs(v-2.0) > 1e-12 {
		t.Fatalf("MA2(MA2) at ts=3000 = (%v,%v), want (2.0,true)", v, ok)
	}

	// 2. Register EMA(RSI(14), 9) + custom host ComputeKernel reading two upstream nodes.
	rsi, err := klinechart.NewRSIWilder(14)
	if err != nil {
		t.Fatal(err)
	}
	rsi = rsi.WithID("rsi14")
	emaRSI, err := klinechart.NewEMA(9)
	if err != nil {
		t.Fatal(err)
	}
	emaRSI = emaRSI.WithID("ema_rsi").WithInput(rsi.Output(0))
	spread := klinechart.ComputeNodeSpec{
		ID:       "rsi_spread",
		Label:    "RSI Spread",
		Lookback: 1,
		Inputs: []klinechart.ComputeInput{
			klinechart.NodeOutput("rsi14", 0),
			klinechart.NodeOutput("ema_rsi", 0),
		},
		Outputs: []klinechart.ComputePlotSpec{
			{Name: "SPREAD", Kind: klinechart.PlotHistogram},
		},
		IncrementalPrepend: true,
		Factory:            func() klinechart.ComputeKernel { return spreadKernel{} },
	}
	for _, spec := range []klinechart.ComputeNodeSpec{rsi, emaRSI, spread} {
		if err := eng.AddNode(spec); err != nil {
			t.Fatalf("AddNode(%s): %v", spec.ID, err)
		}
	}

	bars := make([]klinechart.Bar, 60)
	for i := range bars {
		p := 100.0 + float64(i%7)*1.5 + float64(i)*0.1
		bars[i] = klinechart.Bar{
			Timestamp: 1_700_000_000_000 + int64(i)*60_000,
			Open:      p, High: p + 1, Low: p - 1, Close: p + 0.3, Volume: 500,
		}
	}
	if err := eng.ReplaceBars(bars); err != nil {
		t.Fatal(err)
	}
	rVal, rOK := eng.Value("rsi14", 59, 0)
	eVal, eOK := eng.Value("ema_rsi", 59, 0)
	sVal, sOK := eng.Value("rsi_spread", 59, 0)
	if !rOK || !eOK || !sOK || math.Abs(sVal-(rVal-eVal)) > 1e-12 {
		t.Fatalf("custom spread mismatch: rsi=(%v,%v) ema=(%v,%v) spread=(%v,%v)", rVal, rOK, eVal, eOK, sVal, sOK)
	}
}

func TestChartComputeNodeReservedIDs(t *testing.T) {
	ma, err := klinechart.NewMA(2)
	if err != nil {
		t.Fatal(err)
	}
	bars := []klinechart.Bar{
		{Timestamp: 1000, Open: 2, High: 2, Low: 2, Close: 2, Volume: 1},
		{Timestamp: 2000, Open: 4, High: 4, Low: 4, Close: 4, Volume: 1},
	}
	for _, attachedFirst := range []bool{false, true} {
		name := "before"
		if attachedFirst {
			name = "after"
		}
		t.Run(name, func(t *testing.T) {
			var c *klinechart.Chart
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				c = klinechart.New(cx, klinechart.Options{Height: 400, TestID: "reserved"})
				if err := c.SetData(bars); err != nil {
					t.Fatal(err)
				}
				return c.View()
			}, nsgotest.Size(900, 400))
			app.Settle()
			if attachedFirst {
				app.Post(func() {
					if err := c.AddIndicator("collision", "MA", klinechart.PricePane); err != nil {
						t.Fatal(err)
					}
				})
				app.Settle()
			}
			before := app.Find("id:reserved-plot").Drawing
			factoryCalls := 0
			custom := klinechart.ComputeNodeSpec{
				Lookback: 1, Outputs: []klinechart.ComputePlotSpec{{Name: "spread"}},
				Factory: func() klinechart.ComputeKernel { factoryCalls++; return spreadKernel{} },
				Inputs:  []klinechart.ComputeInput{ma.WithID("dep").Output(0), ma.WithID("dep").Output(0)},
			}
			app.Post(func() {
				if err := c.AddComputeNode(ma.WithID("dep")); err != nil {
					t.Fatal(err)
				}
			})
			app.Settle()
			app.Post(func() {
				for _, id := range []string{"ind:collision", "__builtin_host", ""} {
					if err := c.AddComputeNode(custom.WithID(id)); !errors.Is(err, klinechart.ErrIndicator) {
						t.Errorf("custom ID %q: %v", id, err)
					}
				}
				for _, id := range []string{"ind:unused", "__builtin_host"} {
					spec := ma.WithID(id)
					spec.ID = ""
					if err := c.AddComputeNode(spec); !errors.Is(err, klinechart.ErrIndicator) {
						t.Errorf("cleared ID %q: %v", id, err)
					}
				}
			})
			app.Settle()
			if factoryCalls != 0 {
				t.Errorf("invalid registration invoked factory %d times", factoryCalls)
			}
			if app.Find("id:reserved-plot").Drawing != before {
				t.Error("compute registration re-recorded base layer")
			}
			app.Post(func() {
				if !attachedFirst {
					if err := c.AddIndicator("collision", "MA", klinechart.PricePane); err != nil {
						t.Errorf("indicator collision: %v", err)
					}
				}
				if v, ok := c.ComputeValue("dep", 2000, 0); !ok || v != 3 {
					t.Errorf("old output=(%v,%v)", v, ok)
				}
				if err := c.AddComputeNode(custom.WithID("host")); err != nil {
					t.Fatal(err)
				}
				if err := c.UpdateBar(klinechart.Bar{Timestamp: 3000, Open: 6, High: 6, Low: 6, Close: 6, Volume: 1}); err != nil {
					t.Fatal(err)
				}
				if v, ok := c.ComputeValue("host", 3000, 0); !ok || v != 0 {
					t.Errorf("host output=(%v,%v)", v, ok)
				}
				if !c.RemoveIndicator("collision") {
					t.Error("indicator missing")
				}
			})
			app.Settle()
		})
	}
	eng := klinechart.NewComputeEngine(time.UTC)
	for _, id := range []string{"ind:collision", "__builtin_host"} {
		if err := eng.AddNode(ma.WithID(id)); err != nil {
			t.Fatal(err)
		}
	}
	if err := eng.ReplaceBars(bars); err != nil {
		t.Fatal(err)
	}
	if v, ok := eng.Value("ind:collision", 1, 0); !ok || v != 3 {
		t.Fatalf("independent output=(%v,%v)", v, ok)
	}
}

type countCopyKernel struct{ calls *int }

func (k countCopyKernel) ComputeRange(_ *time.Location, _ klinechart.ComputeBarView, in []klinechart.ComputeSeriesView, out klinechart.ComputeOutputWriter, from, to int, full bool) {
	if full {
		*k.calls++
	}
	for i := from; i < to; i++ {
		out.Set(i, 0, in[0].At(i))
	}
}
func (k countCopyKernel) UpdateTail(loc *time.Location, src klinechart.ComputeBarView, in []klinechart.ComputeSeriesView, out klinechart.ComputeOutputWriter, _ bool) {
	k.ComputeRange(loc, src, in, out, in[0].Len()-1, in[0].Len(), false)
}

func TestExternalHostUpdateNodeOnce(t *testing.T) {
	eng := klinechart.NewComputeEngine(time.UTC)
	ma, _ := klinechart.NewMA(1)
	ma = ma.WithID("input")
	var a, b int
	root := klinechart.ComputeNodeSpec{ID: "root", Lookback: 1, Inputs: []klinechart.ComputeInput{ma.Output(0)}, Outputs: []klinechart.ComputePlotSpec{{Name: "copy"}}, Factory: func() klinechart.ComputeKernel { return countCopyKernel{&a} }}
	child := root.WithID("child").WithInput(root.Output(0))
	child.Factory = func() klinechart.ComputeKernel { return countCopyKernel{&b} }
	for _, spec := range []klinechart.ComputeNodeSpec{ma, root, child} {
		if err := eng.AddNode(spec); err != nil {
			t.Fatal(err)
		}
	}
	if err := eng.ReplaceBars([]klinechart.Bar{
		{Timestamp: 1000, Open: 2, High: 2, Low: 2, Close: 2, Volume: 1},
		{Timestamp: 2000, Open: 4, High: 4, Low: 4, Close: 4, Volume: 1},
	}); err != nil {
		t.Fatal(err)
	}
	a, b = 0, 0
	if err := eng.UpdateNode(root); err != nil {
		t.Fatal(err)
	}
	if a != 1 || b != 1 {
		t.Errorf("root=%d child=%d full calls", a, b)
	}
	if v, ok := eng.ValueByTime("child", 2000, 0); !ok || v != 4 {
		t.Fatalf("child=%v %v", v, ok)
	}
	if err := eng.UpdateNode(root.WithInput(child.Output(0))); !errors.Is(err, klinechart.ErrIndicator) {
		t.Fatalf("cycle=%v", err)
	}
	if _, _, err := eng.UpdateBar(klinechart.Bar{Timestamp: 3000, Open: 6, High: 6, Low: 6, Close: 6, Volume: 1}); err != nil {
		t.Fatal(err)
	}
	if v, ok := eng.ValueByTime("child", 3000, 0); !ok || v != 6 {
		t.Fatalf("updated child=%v %v", v, ok)
	}
}
