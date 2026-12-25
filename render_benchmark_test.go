package klinechart

import (
	"fmt"
	"image/png"
	"io"
	"math"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/raster"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
	"golang.org/x/image/font/gofont/gomono"
)

var benchmarkScenarios = []struct {
	name  string
	setup func(*testing.B, *Chart)
}{
	{"none", func(*testing.B, *Chart) {}},
	{"MA1", func(b *testing.B, c *Chart) {
		spec, err := NewMA(1)
		if err != nil {
			b.Fatal(err)
		}
		if err := c.RegisterIndicator("MA1", spec); err != nil {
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

func benchmarkChart(b *testing.B, setup func(*testing.B, *Chart)) (*nsgotest.App, *Chart, []Bar) {
	b.Helper()
	bars := make([]Bar, 100_000)
	for i := range bars {
		p := 125 + math.Sin(float64(i)/20)*8
		cl := p + float64(i%3-1)
		bars[i] = Bar{
			Timestamp: 1_790_000_000_000 + int64(i)*60_000,
			Open:      p,
			High:      max(p, cl) + 0.8,
			Low:       min(p, cl) - 0.8,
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

// BenchmarkRecordPlot250 measures recording 250 visible bars out of 100,000 history.
func BenchmarkRecordPlot250(b *testing.B) {
	app, c, _ := benchmarkChart(b, nil)
	var sample *core.Drawing
	app.Post(func() {
		snap := c.frame.Snapshot()
		px := gfx.NewPixelAlign(1, 0)
		req := c.makeFrameRequest(render.ScopeBasePlot, *snap.Layout, snap.Scales.Scales, px, nil, false)
		sample = core.NewDrawing(nil)
		c.pipeline.Execute(render.NewNSGoPainter(sample), render.ScopeBasePlot, &req)
	})
	app.Settle()

	for _, mode := range []struct {
		name  string
		reuse bool
	}{{"fresh", false}, {"reuse", true}} {
		b.Run(mode.name, func(b *testing.B) {
			app.Post(func() {
				snap := c.frame.Snapshot()
				px := gfx.NewPixelAlign(1, 0)
				req := c.makeFrameRequest(render.ScopeBasePlot, *snap.Layout, snap.Scales.Scales, px, nil, false)
				d := core.NewDrawing(nil)
				np := render.NewNSGoPainter(d)
				b.ReportAllocs()
				b.ResetTimer()
				for b.Loop() {
					if mode.reuse {
						d.Reset()
						np.Reset(d)
					} else {
						d = core.NewDrawing(nil)
						np = render.NewNSGoPainter(d)
					}
					c.pipeline.Execute(np, render.ScopeBasePlot, &req)
				}
				b.ReportMetric(float64(len(sample.Ops)), "commands/op")
			})
			app.Settle()
		})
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
	sameFirst.Close = minClose - 0.3
	sameSecond.Close = minClose + 0.4
	expandFirst, expandSecond = last, last
	expandFirst.High, expandFirst.Close = maxHigh+10, maxHigh+9.5
	expandSecond.High, expandSecond.Close = maxHigh+20, maxHigh+19.5
	return sameFirst, sameSecond, expandFirst, expandSecond
}

// BenchmarkTailUpdate measures mounted same-range and expand-range last-bar updates.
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

// BenchmarkPanSlabReuse measures retained PanSlab reuse and out-of-range rebuilds.
func BenchmarkPanSlabReuse(b *testing.B) {
	for _, scenario := range benchmarkScenarios {
		b.Run(scenario.name, func(b *testing.B) {
			b.Run("reuse", func(b *testing.B) {
				app, c, _ := benchmarkChart(b, scenario.setup)
				app.Post(func() { c.pointerPan(-0.5) })
				app.Settle()
				var slab *render.PanSlab
				app.Post(func() { slab = c.panSlab })
				app.Settle()
				if slab == nil {
					b.Fatal("panning failed to create a retained slab")
				}
				var panDelta float64
				var rebuilt bool
				pan := func() {
					c.pointerPan(panDelta)
					if c.panSlab != slab {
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
					prev := c.panSlab
					c.pointerPan(panDelta)
					if prev == nil || c.panSlab == prev {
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

func exportFixture1080p(b *testing.B) (*nsgotest.App, *Chart, ExportOptions) {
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
	return app, c, opts
}

// BenchmarkExport1080p measures offscreen 1920x1080 PNG export breakdown
// (record, raster, png_encode, total) with fixed gomono.TTF font bytes.
func BenchmarkExport1080p(b *testing.B) {
	app, c, opts := exportFixture1080p(b)

	var fonts *raster.FontEngine
	var sample *gfx.Tape
	app.Post(func() {
		fonts = raster.NewFontEngine(opts.FontData)
		sample = c.recordExportTape(opts.Width, opts.Height, opts.PixelRatio, fonts, opts)
	})
	app.Settle()

	b.Run("record", func(b *testing.B) {
		app.Post(func() {
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				_ = c.recordExportTape(opts.Width, opts.Height, opts.PixelRatio, fonts, opts)
			}
			b.ReportMetric(float64(sample.Len()), "batches/op")
		})
		app.Settle()
	})

	b.Run("raster", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = raster.Rasterize(sample, opts.Width, opts.Height, opts.PixelRatio, fonts)
		}
	})

	img := raster.Rasterize(sample, opts.Width, opts.Height, opts.PixelRatio, fonts)
	b.Run("png_encode", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := png.Encode(io.Discard, img); err != nil {
				b.Fatal(err)
			}
		}
		var size pngByteCount
		if err := png.Encode(&size, img); err != nil {
			b.Fatal(err)
		}
		b.ReportMetric(float64(size), "png-B/op")
	})
	b.Run("total", func(b *testing.B) {
		app.Post(func() {
			b.ReportAllocs()
			for b.Loop() {
				if err := c.ExportPNG(io.Discard, opts); err != nil {
					b.Fatal(err)
				}
			}
			var actual pngByteCount
			if err := c.ExportPNG(&actual, opts); err != nil {
				b.Fatal(err)
			}
			b.ReportMetric(float64(actual), "png-B/op")
		})
		app.Settle()
	})
}

type pngByteCount int

func (n *pngByteCount) Write(p []byte) (int, error) {
	*n += pngByteCount(len(p))
	return len(p), nil
}

// Total includes one engine-thread recording per batch. Prepared reuses a snapshot.
// first-ns measures the first invocation of each subbenchmark, not process startup.
func BenchmarkPreparePNG1080p(b *testing.B) {
	app, c, opts := exportFixture1080p(b)
	b.Run("record", func(b *testing.B) {
		app.Post(func() {
			benchmarkExportStep(b, func() (int, error) {
				_, err := c.PreparePNG(opts)
				return 0, err
			})
		})
		app.Settle()
	})
	for _, copies := range []int{1, 2} {
		b.Run(fmt.Sprintf("copies=%d", copies), func(b *testing.B) {
			b.Run("total", func(b *testing.B) {
				app.Post(func() {
					benchmarkExportStep(b, func() (int, error) {
						encode, err := c.PreparePNG(opts)
						if err != nil {
							return 0, err
						}
						return exportCopies(copies, encode)
					})
				})
				app.Settle()
			})
			b.Run("prepared", func(b *testing.B) {
				var encode func(io.Writer) error
				app.Post(func() {
					var err error
					encode, err = c.PreparePNG(opts)
					if err != nil {
						b.Fatal(err)
					}
				})
				app.Settle()
				benchmarkExportStep(b, func() (int, error) { return exportCopies(copies, encode) })
			})
			fonts := raster.NewFontEngine(opts.FontData)
			var tape *gfx.Tape
			app.Post(func() { tape = c.recordExportTape(opts.Width, opts.Height, opts.PixelRatio, fonts, opts) })
			app.Settle()
			b.Run("raster", func(b *testing.B) {
				benchmarkExportStep(b, func() (int, error) {
					return exportCopies(copies, func(io.Writer) error {
						raster.Rasterize(tape, opts.Width, opts.Height, opts.PixelRatio, fonts)
						return nil
					})
				})
			})
			b.Run("png_encode", func(b *testing.B) {
				img := raster.Rasterize(tape, opts.Width, opts.Height, opts.PixelRatio, fonts)
				benchmarkExportStep(b, func() (int, error) {
					return exportCopies(copies, func(dst io.Writer) error { return png.Encode(dst, img) })
				})
			})
		})
	}
}

func exportCopies(copies int, encode func(io.Writer) error) (int, error) {
	var size pngByteCount
	if copies == 1 {
		err := encode(&size)
		return int(size), err
	}
	var other pngByteCount
	var otherErr error
	var wg sync.WaitGroup
	wg.Go(func() { otherErr = encode(&other) })
	err := encode(&size)
	wg.Wait()
	if err != nil {
		return 0, err
	}
	if otherErr != nil {
		return 0, otherErr
	}
	if size != other {
		return 0, fmt.Errorf("concurrent output sizes differ: %d and %d", size, other)
	}
	return int(size + other), nil
}

func benchmarkExportStep(b *testing.B, run func() (int, error)) {
	b.Helper()
	// B.Elapsed uses the Windows performance counter even for sub-millisecond recordings.
	b.ResetTimer()
	size, err := run()
	first := b.Elapsed()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := run(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(first.Nanoseconds()), "first-ns")
	if size > 0 {
		b.ReportMetric(float64(size), "png-B/op")
	}
	reportExportHeap(b, run)
}

// Sample a separate replay so GC and ReadMemStats never enter the latency samples.
func reportExportHeap(b *testing.B, run func() (int, error)) {
	heap := func() uint64 {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	runtime.GC()
	before := heap()
	peak := before
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				peak = max(peak, heap())
			case <-stop:
				return
			}
		}
	})
	_, err := run()
	close(stop)
	wg.Wait()
	if err != nil {
		b.Fatal(err)
	}
	peak = max(peak, heap())
	runtime.GC()
	after := heap()
	runtime.KeepAlive(run)
	b.ReportMetric(float64(before), "heap-before-B")
	b.ReportMetric(float64(peak), "heap-peak-sampled-B")
	b.ReportMetric(float64(after), "heap-after-GC-B")
}

// Compare compression choices on exactly the same fixed-font pixels.
func BenchmarkExportPNGVariants1080p(b *testing.B) {
	app, c, opts := exportFixture1080p(b)
	var sample *gfx.Tape
	fonts := raster.NewFontEngine(opts.FontData)
	app.Post(func() { sample = c.recordExportTape(opts.Width, opts.Height, opts.PixelRatio, fonts, opts) })
	app.Settle()
	img := raster.Rasterize(sample, opts.Width, opts.Height, opts.PixelRatio, fonts)
	for _, tc := range []struct {
		name  string
		level png.CompressionLevel
		pool  bool
	}{
		{"default", png.DefaultCompression, false}, {"default_pool", png.DefaultCompression, true},
		{"best_speed", png.BestSpeed, false}, {"best_speed_pool", png.BestSpeed, true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			enc := png.Encoder{CompressionLevel: tc.level}
			if tc.pool {
				enc.BufferPool = &benchPNGPool{}
			}
			b.ReportAllocs()
			for b.Loop() {
				if err := enc.Encode(io.Discard, img); err != nil {
					b.Fatal(err)
				}
			}
			var n pngByteCount
			if err := enc.Encode(&n, img); err != nil {
				b.Fatal(err)
			}
			b.ReportMetric(float64(n), "png-B/op")
		})
	}
}

type benchPNGPool struct{ p *png.EncoderBuffer }

func (b *benchPNGPool) Get() *png.EncoderBuffer {
	if b.p == nil {
		return new(png.EncoderBuffer)
	}
	p := b.p
	b.p = nil
	return p
}
func (b *benchPNGPool) Put(p *png.EncoderBuffer) { b.p = p }
