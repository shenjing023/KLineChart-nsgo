package klinechart

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// BenchmarkRecordPlot250 records the plot only, without native playback or
// window scheduling. There are 100,000 bars but only 250 visible.
func BenchmarkRecordPlot250(b *testing.B) {
	c := plotFixture(b)
	size := core.Size{Width: 1280, Height: 640}
	sample := core.NewDrawing(nil)
	c.recordPlot(sample, size)
	for _, mode := range []struct {
		name  string
		reuse bool
	}{{"fresh", false}, {"reuse", true}} {
		b.Run(mode.name, func(b *testing.B) {
			d := core.NewDrawing(nil)
			b.ReportAllocs()
			for b.Loop() {
				if mode.reuse {
					d.Reset()
				} else {
					d = core.NewDrawing(nil)
				}
				c.recordPlot(d, size)
			}
			b.ReportMetric(float64(len(sample.Ops)), "commands/op")
		})
	}
}

func plotFixture(t testing.TB) *Chart {
	t.Helper()
	c := &Chart{options: Options{Timezone: time.UTC}, precision: 2, theme: DarkTheme()}
	bars := make([]Bar, 100_000)
	for i := range bars {
		p := 125 + math.Sin(float64(i)/20)*8
		close := p + float64(i%3-1)
		bars[i] = Bar{Timestamp: 1_790_000_000_000 + int64(i)*60_000,
			Open: p, High: max(p, close) + .8, Low: min(p, close) - .8,
			Close: close, Volume: 100_000 + float64(i%17)*250}
	}
	if err := c.data.Replace(bars); err != nil {
		t.Fatal(err)
	}
	c.window.Reset(len(bars))
	w := 1280.0 - 70
	c.window.Resize(w)
	c.window.Zoom(w/250, w)
	if v := c.window.Projection(w).Visible(); v.To-v.From != 250 {
		t.Fatalf("fixture has %d visible candles", v.To-v.From)
	}
	return c
}
