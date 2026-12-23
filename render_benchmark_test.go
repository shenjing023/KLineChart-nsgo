package klinechart

import (
	"fmt"
	"image/png"
	"io"
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
	"golang.org/x/image/font/gofont/gomono"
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
		cl := p + float64(i%3-1)
		bars[i] = Bar{Timestamp: 1_790_000_000_000 + int64(i)*60_000,
			Open: p, High: max(p, cl) + .8, Low: min(p, cl) - .8,
			Close: cl, Volume: 100_000 + float64(i%17)*250}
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

// benchmarkScenarios cover pane-scale construction with no added indicator,
// a main-pane MA(1), a MACD sub-pane, and all eight custom panes occupied.
var benchmarkScenarios = []struct {
	name  string
	setup func(*testing.B, *Chart)
}{
	{"none", func(*testing.B, *Chart) {}},
	{"MA1", func(b *testing.B, c *Chart) {
		if err := c.RegisterIndicator("MA1", mustDef(NewMA(1))); err != nil {
			b.Fatal(err)
		}
		if err := c.AddIndicator("MA1", "MA1", PricePane); err != nil {
			b.Fatal(err)
		}
	}},
	{"MACD", func(b *testing.B, c *Chart) {
		if err := c.AddPane(PaneOptions{ID: "macd", Label: "MACD"}); err != nil {
			b.Fatal(err)
		}
		if err := c.AddIndicator("MACD", "MACD", "macd"); err != nil {
			b.Fatal(err)
		}
	}},
	{"eight_panes", func(b *testing.B, c *Chart) {
		for i := 1; i <= 8; i++ {
			id := PaneID(fmt.Sprintf("pane-%d", i))
			if err := c.AddPane(PaneOptions{ID: id, Label: string(id)}); err != nil {
				b.Fatal(err)
			}
			if err := c.AddIndicator("macd-"+string(id), "MACD", id); err != nil {
				b.Fatal(err)
			}
		}
	}},
}

var (
	benchmarkScaleSink  chartcore.PriceScale
	benchmarkVolumeSink float64
	benchmarkScalesSink paneScaleSet
)

func benchmarkChart(b *testing.B, setup func(*testing.B, *Chart)) (*nsgotest.App, *Chart, []Bar) {
	b.Helper()
	bars := make([]Bar, 100_000)
	for i := range bars {
		p := 125 + math.Sin(float64(i)/20)*8
		cl := p + float64(i%3-1)
		bars[i] = Bar{
			Timestamp: 1_790_000_000_000 + int64(i)*60_000,
			Open:      p,
			High:      max(p, cl) + .8,
			Low:       min(p, cl) - .8,
			Close:     cl,
			Volume:    100_000 + float64(i%17)*250,
		}
	}
	var c *Chart
	app := nsgotest.Start(b, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 720})
		if err := c.SetData(bars); err != nil {
			b.Fatal(err)
		}
		if setup != nil {
			setup(b, c)
		}
		return c.View()
	}, nsgotest.Size(1280, 720))
	app.Settle()
	app.Post(func() { c.ZoomAt(250, 1) })
	app.Settle()
	var visible Range
	app.Post(func() { visible = c.VisibleRange() })
	app.Settle()
	if visible.To-visible.From != 250 {
		b.Fatalf("benchmark fixture has %d visible bars, want 250", visible.To-visible.From)
	}
	return app, c, bars
}

// BenchmarkPaneScales measures the pane scale set built for each frame.
func BenchmarkPaneScales(b *testing.B) {
	for _, scenario := range benchmarkScenarios {
		b.Run(scenario.name, func(b *testing.B) {
			app, c, _ := benchmarkChart(b, scenario.setup)
			app.Post(func() {
				g := c.geometry(c.bounds)
				r := g.Time.Visible()
				benchmarkScaleSink, benchmarkVolumeSink, benchmarkScalesSink = c.paneScales(g, r)
				b.ReportAllocs()
				for b.Loop() {
					benchmarkScaleSink, benchmarkVolumeSink, benchmarkScalesSink = c.paneScales(g, r)
				}
			})
			app.Settle()
		})
	}
}

type scaleSnapshot struct {
	price  chartcore.PriceScale
	volume float64
	scales paneScaleSet
}

func snapshotScales(c *Chart) scaleSnapshot {
	g := c.geometry(c.bounds)
	p, v, scales := c.paneScales(g, g.Time.Visible())
	scales.remove(PricePane)
	return scaleSnapshot{price: p, volume: v, scales: scales}
}

func (s scaleSnapshot) equal(other scaleSnapshot) bool {
	return s.price == other.price && s.volume == other.volume && s.scales == other.scales
}

func applyTail(b *testing.B, app *nsgotest.App, c *Chart, bar Bar) {
	b.Helper()
	var err error
	app.Post(func() { err = c.UpdateBar(bar) })
	app.Settle()
	if err != nil {
		b.Fatal(err)
	}
}

func tailPairs(bars []Bar) (sameFirst, sameSecond, expandFirst, expandSecond Bar) {
	last := bars[len(bars)-1]
	visible := bars[len(bars)-250:]
	minClose, maxHigh := math.Inf(1), math.Inf(-1)
	for _, bar := range visible[:len(visible)-1] {
		minClose = min(minClose, bar.Close)
		maxHigh = max(maxHigh, bar.High)
	}
	sameFirst, sameSecond = last, last
	// Both closes stay inside the last bar's High/Low envelope, so the
	// effective price scale is unchanged. The first close drops below every
	// other visible close, changing the raw MA(1) extrema compared with the
	// second close.
	sameFirst.Close = minClose - 0.3
	sameSecond.Close = minClose + 0.4
	expandFirst, expandSecond = last, last
	expandFirst.High, expandFirst.Close = maxHigh+10, maxHigh+9.5
	expandSecond.High, expandSecond.Close = maxHigh+20, maxHigh+19.5
	return sameFirst, sameSecond, expandFirst, expandSecond
}

// BenchmarkTailUpdate alternates two closes on the visible last timestamp and
// measures the mounted update path, separately for same-range and expanded
// effective ranges.
func BenchmarkTailUpdate(b *testing.B) {
	for _, scenario := range benchmarkScenarios {
		b.Run(scenario.name, func(b *testing.B) {
			for _, mode := range []string{"same_range", "expand_range"} {
				b.Run(mode, func(b *testing.B) {
					app, c, bars := benchmarkChart(b, scenario.setup)
					sameFirst, sameSecond, expandFirst, expandSecond := tailPairs(bars)
					first, second := sameFirst, sameSecond
					if mode == "expand_range" {
						first, second = expandFirst, expandSecond
					}
					applyTail(b, app, c, first)
					var afterFirst scaleSnapshot
					app.Post(func() { afterFirst = snapshotScales(c) })
					app.Settle()
					applyTail(b, app, c, second)
					var afterSecond scaleSnapshot
					app.Post(func() { afterSecond = snapshotScales(c) })
					app.Settle()
					if mode == "same_range" && !afterFirst.equal(afterSecond) {
						b.Fatalf("same_range pair changes effective pane scales: %+v vs %+v", afterFirst, afterSecond)
					}
					if mode == "expand_range" && afterFirst.price == afterSecond.price {
						b.Fatal("expand_range pair keeps the same price axis")
					}

					var current Bar
					var err error
					update := func() { err = c.UpdateBar(current) }
					current = first
					app.Post(update)
					app.Settle()
					if err != nil {
						b.Fatal(err)
					}
					b.ReportAllocs()
					for i := 0; b.Loop(); i++ {
						if i%2 == 0 {
							current = second
						} else {
							current = first
						}
						app.Post(update)
						app.Settle()
						if err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		})
	}
}

// BenchmarkPanSlabReuse measures panning with the retained strip reused and
// with out-of-range jumps that force a rebuild.
func BenchmarkPanSlabReuse(b *testing.B) {
	for _, scenario := range benchmarkScenarios {
		b.Run(scenario.name, func(b *testing.B) {
			b.Run("reuse", func(b *testing.B) {
				app, c, _ := benchmarkChart(b, scenario.setup)
				app.Post(func() { c.pointerPan(-0.5) })
				app.Settle()
				var slab *panSlab
				app.Post(func() { slab = c.slide.Get() })
				app.Settle()
				if slab == nil {
					b.Fatal("panning failed to create a retained slab")
				}
				var panDelta float64
				var rebuilt bool
				pan := func() {
					c.pointerPan(panDelta)
					if c.slide.Get() != slab {
						rebuilt = true
					}
				}
				panDelta = 0.25
				app.Post(pan)
				app.Settle()
				b.ReportAllocs()
				for i := 0; b.Loop(); i++ {
					if i%2 == 0 {
						panDelta = -0.25
					} else {
						panDelta = 0.25
					}
					app.Post(pan)
					app.Settle()
				}
				if rebuilt {
					b.Fatal("sub-bar panning replaced the retained slab")
				}
			})
			b.Run("rebuild", func(b *testing.B) {
				app, c, _ := benchmarkChart(b, scenario.setup)
				app.Post(func() { c.pointerPan(-120) })
				app.Settle()
				var panDelta float64
				var notRebuilt bool
				pan := func() {
					prev := c.slide.Get()
					c.pointerPan(panDelta)
					if prev == nil || c.slide.Get() == prev {
						notRebuilt = true
					}
				}
				panDelta = 120
				app.Post(pan)
				app.Settle()
				panDelta = -120
				app.Post(pan)
				app.Settle()
				b.ReportAllocs()
				for i := 0; b.Loop(); i++ {
					if i%2 == 0 {
						panDelta = 120
					} else {
						panDelta = -120
					}
					app.Post(pan)
					app.Settle()
				}
				if notRebuilt {
					b.Fatal("out-of-range panning reused a stale retained slab")
				}
			})
		})
	}
}

var benchmarkStringSink string

// BenchmarkFormatting covers price decimals, scientific notation and the
// K/M/B/T display thresholds without changing the canvas text ownership.
func BenchmarkFormatting(b *testing.B) {
	b.Run("price", func(b *testing.B) {
		for _, decimals := range []int{0, 2, 8} {
			c := &Chart{precision: decimals}
			b.Run(fmt.Sprintf("fixed_%d", decimals), func(b *testing.B) {
				for b.Loop() {
					benchmarkStringSink = c.price(1234.5678)
				}
			})
		}
		for _, tc := range []struct {
			name  string
			value float64
		}{{"scientific_large", 1.2345e9}, {"scientific_small", 1.2345e-7}} {
			c := &Chart{precision: 2}
			b.Run(tc.name, func(b *testing.B) {
				for b.Loop() {
					benchmarkStringSink = c.price(tc.value)
				}
			})
		}
	})
	b.Run("short_number", func(b *testing.B) {
		for b.Loop() {
			benchmarkStringSink = shortNumber(12345.6789)
		}
	})
	for _, tc := range []struct {
		name  string
		value float64
	}{
		{"below_k", 999.9},
		{"k_boundary", 1e3},
		{"below_m", 999_949},
		{"m_boundary", 1e6},
		{"b_boundary", 1e9},
		{"t_boundary", 1e12},
		{"beyond_t", 1e15},
	} {
		b.Run("brief_volume_"+tc.name, func(b *testing.B) {
			for b.Loop() {
				benchmarkStringSink = briefVolume(tc.value)
			}
		})
	}
}

var benchmarkHoverSink hoverHit

// BenchmarkHoverHit measures drawing hit resolution for idle hover across
// zero, 100 and 512 drawings, covering first, last and missed targets.
func BenchmarkHoverHit(b *testing.B) {
	for _, count := range []int{0, 100, 512} {
		for _, target := range []string{"miss", "first", "last"} {
			if count == 0 && target != "miss" {
				continue
			}
			b.Run(fmt.Sprintf("%d/%s", count, target), func(b *testing.B) {
				app, c, _ := benchmarkChart(b, nil)
				app.Post(func() {
					f := c.displayFrame()
					g := f.geometry
					farY := g.PriceTop + 8
					targetY := g.PriceTop + 80
					farValue := f.price.ValueAt(farY, g.PriceTop, g.PriceBottom)
					targetValue := f.price.ValueAt(targetY, g.PriceTop, g.PriceBottom)
					items := make([]Drawing, count)
					for i := range items {
						v := farValue
						if (target == "first" && i == 0) || (target == "last" && i == count-1) {
							v = targetValue
						}
						items[i] = Drawing{ID: fmt.Sprintf("hover-%d", i), Kind: HorizontalLine, Start: DataPoint{Pane: PricePane, Value: v}}
					}
					c.drawing.items = items
					point := PlotPoint{X: g.Width / 2, Y: targetY}
					benchmarkHoverSink = c.computeHover(f, point)
					b.ReportAllocs()
					for b.Loop() {
						benchmarkHoverSink = c.computeHover(f, point)
					}
				})
				app.Settle()
			})
		}
	}
}

// BenchmarkExport1080p measures offscreen 1920x1080 PNG export breakdown
// (record, raster, png_encode, and total) using fixed gomono.TTF font bytes
// on 100k history with 250 visible bars, MACD, legends, and last price line.
func BenchmarkExport1080p(b *testing.B) {
	app, c, _ := benchmarkChart(b, func(b *testing.B, c *Chart) {
		c.SetPaneLegendsVisible(true)
		c.SetLastPriceLineVisible(true)
		if err := c.AddPane(PaneOptions{ID: "macd", Label: "MACD", Weight: 1.0}); err != nil {
			b.Fatal(err)
		}
		if err := c.AddIndicator("macd-bench", "MACD", "macd"); err != nil {
			b.Fatal(err)
		}
	})
	opts := ExportOptions{
		Width:      1920,
		Height:     1080,
		PixelRatio: 1.0,
		FontData:   gomono.TTF,
	}
	var fonts *exportFontEngine
	var sample *core.Drawing
	app.Post(func() {
		fonts = newExportFontEngine(opts.FontData)
		sample = core.NewDrawing(fonts)
		c.recordExport(sample, opts.Width, opts.Height, opts)
	})
	app.Settle()

	b.Run("record", func(b *testing.B) {
		app.Post(func() {
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				d := core.NewDrawing(fonts)
				c.recordExport(d, opts.Width, opts.Height, opts)
			}
			b.ReportMetric(float64(len(sample.Ops)), "commands/op")
		})
		app.Settle()
	})

	b.Run("raster", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = rasterizeDrawing(sample, opts.Width, opts.Height, opts.PixelRatio, fonts)
		}
	})

	img := rasterizeDrawing(sample, opts.Width, opts.Height, opts.PixelRatio, fonts)
	b.Run("png_encode", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := png.Encode(io.Discard, img); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("total", func(b *testing.B) {
		app.Post(func() {
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if err := c.ExportPNG(io.Discard, opts); err != nil {
					b.Fatal(err)
				}
			}
		})
		app.Settle()
	})
}
