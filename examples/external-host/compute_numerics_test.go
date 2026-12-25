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
