package klinechart

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMountedPriceRulerDrawsTheExpectedTickLabels(t *testing.T) {
	bars := historyBars(150)
	const span float64 = (19.9 - 10.1) / 1.16
	for i := range bars {
		bars[i].Open, bars[i].Close, bars[i].High, bars[i].Low, bars[i].Volume = 15, 15, 19.9-.08*span, 10.1+.08*span, 100
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c := New(cx, Options{Height: 185})
		if err := c.SetData(bars); err != nil {
			t.Error(err)
		}
		return c.View()
	}, nsgotest.Size(950, 215))
	body := app.Find("id:klinechart-plot").Drawing
	got := []string{}
	for _, x := range body.Ops {
		if x.Text != "" {
			got = append(got, x.Text)
		}
	}
	for _, want := range []string{"12.50", "15.00", "17.50"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing price label %s in %v", want, got)
		}
	}
}
