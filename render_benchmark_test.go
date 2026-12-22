package klinechart

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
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

// BenchmarkNewMA100K measures 6-period stateless MA initialization (100k bars)
// and 200-bar history prepend recalculation.
func BenchmarkNewMA100K(b *testing.B) {
	c := plotFixture(b)
	def := mustDef(NewMA(5, 10, 20, 30, 60, 120))
	b.Run("reset_100k", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s := chartcore.NewIndicatorSeries(len(def.Plots), def.StateSize, def.Lookback, def.Calculate)
			s.Reset(&c.data)
		}
	})
	b.Run("prepend_200", func(b *testing.B) {
		base := make([]Bar, 100_000)
		for i := range base {
			p := 125 + math.Sin(float64(i)/20)*8
			base[i] = Bar{
				Timestamp: 1_790_000_000_000 + int64(i)*60_000,
				Open:      p, High: p + 1, Low: p - 1, Close: p + 0.2, Volume: 10_000,
			}
		}
		var store chartcore.Store
		_ = store.Replace(base)
		s := chartcore.NewIndicatorSeries(len(def.Plots), def.StateSize, def.Lookback, def.Calculate)
		s.Reset(&store)
		page := make([]Bar, 200)
		earliest := base[0].Timestamp
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			b.StopTimer()
			earliest -= int64(len(page)) * 60_000
			for i := range page {
				p := 120 + math.Sin(float64(i)/10)*4
				page[i] = Bar{
					Timestamp: earliest + int64(i)*60_000,
					Open:      p, High: p + 1, Low: p - 1, Close: p + 0.1, Volume: 10_000,
				}
			}
			_ = store.Prepend(page)
			b.StartTimer()
			s.Prepend(&store, len(page))
		}
	})
}

// BenchmarkMarkersPaint2000 measures single-frame marker painting on 100k bars
// with 2,000 markers distributed across the series.
func BenchmarkMarkersPaint2000(b *testing.B) {
	c := plotFixture(b)
	size := core.Size{Width: 1280, Height: 640}
	items := make([]BarMarker, 2000)
	for i := range items {
		idx := i * (c.data.Len() / 2000)
		items[i] = BarMarker{
			Pane:      PricePane,
			Timestamp: c.data.Bar(idx).Timestamp,
			Position:  MarkerAboveBar,
			Shape:     MarkerArrowDown,
			Text:      "9",
		}
	}
	c.markers.items = items
	g := c.geometry(size)
	p, vol, scales := c.paneScales(g, g.Time.Visible())
	frame := coordinateFrame{g, p, vol, scales}
	d := core.NewDrawing(nil)
	b.ReportAllocs()
	for b.Loop() {
		d.Reset()
		c.paintMarkers(d, frame)
	}
}

// BenchmarkOverlaysPaint100 measures single-frame painting of 100 mixed v0.5.0
// drawings (filled rectangles, Fibonacci retracements, parallel channels,
// horizontal rays, text annotations, and trend lines) on a 100k-bar fixture.
func BenchmarkOverlaysPaint100(b *testing.B) {
	c := plotFixture(b)
	size := core.Size{Width: 1280, Height: 640}
	g := c.geometry(size)
	vis := g.Time.Visible()
	items := make([]Drawing, 0, 100)
	for i := 0; i < 100; i++ {
		i1 := vis.From + (i*2)%max(1, vis.To-vis.From-20)
		i2 := min(vis.To-1, i1+15)
		i3 := min(vis.To-1, i1+8)
		p1 := DataPoint{Pane: PricePane, Timestamp: c.data.Bar(i1).Timestamp, Value: c.data.Bar(i1).Low}
		p2 := DataPoint{Pane: PricePane, Timestamp: c.data.Bar(i2).Timestamp, Value: c.data.Bar(i2).High}
		p3 := DataPoint{Pane: PricePane, Timestamp: c.data.Bar(i3).Timestamp, Value: c.data.Bar(i3).High + 2.5}
		switch i % 5 {
		case 0:
			items = append(items, Drawing{ID: "r", Kind: Rectangle, Start: p1, End: &p2, Style: &DrawingStyle{FillAlpha: 0.12}})
		case 1:
			items = append(items, Drawing{ID: "f", Kind: FibonacciRetracement, Start: p1, End: &p2})
		case 2:
			items = append(items, Drawing{ID: "c", Kind: ParallelChannel, Start: p1, End: &p2, Third: &p3})
		case 3:
			items = append(items, Drawing{ID: "t", Kind: TextAnnotation, Start: p1, Text: "突破位"})
		default:
			items = append(items, Drawing{ID: "h", Kind: HorizontalRay, Start: p1})
		}
	}
	c.drawing.items = items
	p, vol, scales := c.paneScales(g, vis)
	frame := coordinateFrame{g, p, vol, scales}
	d := core.NewDrawing(nil)
	b.ReportAllocs()
	for b.Loop() {
		d.Reset()
		c.paintDrawings(d, frame)
	}
}
