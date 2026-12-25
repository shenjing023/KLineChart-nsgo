package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

func TestExternalHostMAExtremeCancellation(t *testing.T) {
	bars := []chart.Bar{
		{Timestamp: 1000, Open: 1e18, High: 1e18, Low: 1e18, Close: 1e18, Volume: 1e18},
		{Timestamp: 2000, Open: 10, High: 10, Low: 10, Close: 10, Volume: 10},
		{Timestamp: 3000, Open: 10, High: 10, Low: 10, Close: 10, Volume: 10},
	}
	spec, err := chart.NewMA(2)
	if err != nil {
		t.Fatal(err)
	}
	spec = spec.WithID("ma_extreme")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{"full", "prepend", "append", "replace"} {
		t.Run(mode, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			eng := chart.NewComputeEngine(time.UTC)
			if err := eng.AddNode(spec); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "full":
				must(eng.ReplaceBars(bars))
			case "prepend":
				must(eng.ReplaceBars(bars[1:]))
				must(eng.PrependBars(bars[:1]))
			case "append":
				must(eng.ReplaceBars(bars[:2]))
				_, _, err := eng.UpdateBar(bars[2])
				must(err)
			case "replace":
				initial := append([]chart.Bar(nil), bars...)
				initial[2].Close = 11
				initial[2].High = 11
				must(eng.ReplaceBars(initial))
				_, _, err := eng.UpdateBar(bars[2])
				must(err)
			}
			if _, ok := eng.ValueByTime("ma_extreme", 1000, 0); ok {
				t.Fatal("warmup must have no value")
			}
			if v, ok := eng.ValueByTime("ma_extreme", 3000, 0); !ok || v != 10 {
				t.Fatalf("%s: got %g,%v want 10,true", mode, v, ok)
			}
		})
	}
	var c *chart.Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = chart.New(cx, chart.Options{})
		must(c.AddComputeNode(spec))
		must(c.SetData(bars))
		return c.View()
	}, nsgotest.Size(640, 350))
	app.Settle()
	app.Post(func() {
		if v, ok := c.ComputeValue("ma_extreme", 3000, 0); !ok || v != 10 {
			t.Fatalf("chart readout got %g,%v", v, ok)
		}
	})
	app.Settle()
}

func TestExternalHostBOLLStableCustomInput(t *testing.T) {
	// The public custom node emits signed Close-Open, not a private compute
	// input. Every path must retain the meaningful residual of cancellation.
	for _, tc := range []struct {
		name     string
		values   []float64
		period   int
		expected []float64
	}{
		{"outlier-leaves", []float64{1e18, 10, 11}, 2, []float64{10.5, 11.5, 9.5}},
		{"signed-residual", []float64{1e18, 1, -1e18}, 3, []float64{1.0 / 3}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bars := make([]chart.Bar, len(tc.values))
			for i, v := range tc.values {
				bars[i] = chart.Bar{Timestamp: int64(1000 * (i + 1)), Open: 0, Close: v, High: max(0, v), Low: min(0, v), Volume: 1}
			}
			spread := chart.ComputeNodeSpec{ID: "signed", Label: "signed", Lookback: 1, Inputs: []chart.ComputeInput{{Kind: chart.ComputeInputClose}, {Kind: chart.ComputeInputOpen}}, Outputs: []chart.ComputePlotSpec{{Name: "signed"}}, IncrementalPrepend: true, Factory: func() chart.ComputeKernel { return spreadKernel{} }}
			boll, err := chart.NewBOLL(tc.period, 2)
			if err != nil {
				t.Fatal(err)
			}
			boll = boll.WithID("stable_boll").WithInput(spread.Output(0))
			for _, mode := range []string{"reset", "prepend", "append", "replace"} {
				t.Run(mode, func(t *testing.T) {
					must := func(err error) {
						t.Helper()
						if err != nil {
							t.Fatal(err)
						}
					}
					e := chart.NewComputeEngine(time.UTC)
					must(e.AddNode(spread))
					must(e.AddNode(boll))
					switch mode {
					case "reset":
						must(e.ReplaceBars(bars))
					case "prepend":
						must(e.ReplaceBars(bars[1:]))
						must(e.PrependBars(bars[:1]))
					case "append":
						must(e.ReplaceBars(bars[:2]))
						_, _, err := e.UpdateBar(bars[2])
						must(err)
					case "replace":
						initial := append([]chart.Bar(nil), bars...)
						initial[2].Close = 0
						must(e.ReplaceBars(initial))
						_, _, err := e.UpdateBar(bars[2])
						must(err)
					}
					if _, ok := e.ValueByTime("stable_boll", 1000, 0); ok {
						t.Fatal("initial warmup should remain absent")
					}
					for i, want := range tc.expected {
						got, ok := e.ValueByTime("stable_boll", 3000, i)
						if !ok || got != want {
							t.Fatalf("plot %d: got %g,%t want %g", i, got, ok, want)
						}
					}
				})
			}
		})
	}
}
