package main

import (
	"bytes"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	klinechart "github.com/shenjing023/KLineChart-nsgo"
	"github.com/shenjing023/KLineChart-nsgo/cmd/winbench/diag"
)

func TestWindowsRetainedPlot(t *testing.T) {
	app, c, base := mountLiveFixture(t, true)
	plot := func() *core.Drawing { return app.Find("id:live-fixture-plot").Drawing }
	cached := func() *core.OffscreenCanvas {
		t.Helper()
		d := plot()
		if len(d.Ops) != 1 || d.Ops[0].Kind != core.DrawImage || len(d.Images) != 1 || d.Images[0].Offscreen == nil {
			t.Fatalf("expected cached plot, got %d ops, %d images", len(d.Ops), len(d.Images))
		}
		return d.Images[0].Offscreen
	}
	for _, ratio := range []float32{1, 1.25, 1.5, 2} {
		app.SetEnvironment(core.Environment{OS: core.OSWindows, PixelRatio: ratio, CanRenderDrawings: true})
		app.Settle()
		layer := cached()
		if layer.Scale != ratio || len(layer.Drawing.Ops) < 1000 {
			t.Fatalf("ratio=%v scale=%v ops=%d", ratio, layer.Scale, len(layer.Drawing.Ops))
		}
		want, err := nsgotest.Render(layer.Drawing, layer.Size, float64(ratio))
		if err != nil {
			t.Fatal(err)
		}
		got, err := nsgotest.Render(plot(), layer.Size, float64(ratio))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Pix, want.Pix) {
			t.Errorf("cached plot changed pixels at %g", ratio)
		}
		t.Logf("ratio=%g plot ops=%d cached=%d", ratio, len(layer.Drawing.Ops), len(plot().Ops))
		for i := range 8 {
			app.Post(func() {
				if err := c.UpdateBar(tailTickBar(base, i)); err != nil {
					t.Fatal(err)
				}
			})
			app.Settle()
			if cached() != layer {
				t.Fatal("same-scale tick invalidated base")
			}
		}
	}
	old := cached()
	app.Post(func() { c.SetTheme(klinechart.LightTheme()) })
	app.Settle()
	light := cached()
	if light.ID != old.ID || light.Version <= old.Version {
		t.Fatal("theme change did not refresh the retained image")
	}
	app.Post(func() { c.ZoomAt(150, 1) })
	app.Settle()
	if cached().Version <= light.Version {
		t.Fatal("zoom left a stale bitmap")
	}
	app.Resize(960, 720)
	if cached().Size.Width != 960 {
		t.Fatal("resize left a stale bitmap")
	}
	app.Post(func() { c.SetPaneLegendsVisible(false) })
	app.Settle()
	if len(plot().Images) != 0 {
		t.Fatal("legend teardown still draws a cached image")
	}
	app.Post(func() { c.SetPaneLegendsVisible(true) })
	app.Settle()
	if cached().ID == old.ID {
		t.Fatal("remounted plot reused the old resource")
	}
}

func TestWindowsPlotVectorFallback(t *testing.T) {
	app, c, _ := mountLiveFixture(t, true)
	check := func(want bool) {
		t.Helper()
		app.Settle()
		d := app.Find("id:live-fixture-plot").Drawing
		if got := len(d.Images) == 1 && d.Images[0].Offscreen != nil; got != want {
			t.Fatalf("got bitmap=%t, want %t bounds=%v", got, want, app.Find("id:live-fixture-plot").Bounds())
		}
	}
	check(true)
	app.SetEnvironment(core.Environment{OS: core.OSWindows, PixelRatio: 1.5, CanRenderDrawings: true})
	app.Resize(1279.5, 720)
	check(true)
	app.Resize(1280, 720)
	check(true)
	app.SetEnvironment(core.Environment{OS: core.OSWindows, PixelRatio: 3, CanRenderDrawings: true})
	check(false)
	app.SetEnvironment(core.Environment{OS: core.OSWindows, PixelRatio: 1.5, CanRenderDrawings: true})
	check(true)
	app.Post(func() {
		theme := c.Theme()
		theme.Background = core.RGBA(0x202020, .7)
		c.SetTheme(theme)
	})
	check(false)
	app.Post(func() {
		c.SetTheme(klinechart.DarkTheme())
		c.SetVolumeStyle(func(klinechart.Bar, int) klinechart.VolumeStyle { return klinechart.VolumeStyle{} })
	})
	check(false)
	app.Post(func() { c.SetVolumeStyle(nil) })
	check(true)
	app.Post(func() { c.PanBars(-100) })
	check(true)
	app.Post(func() { c.ScrollToLatest() })
	check(true)
	app.SetEnvironment(core.Environment{OS: core.OSWindows, PixelRatio: 1.5})
	check(false)
}

func TestWindowsHistoryAndPanCache(t *testing.T) {
	for _, features := range []bool{false, true} {
		app, c, _ := mountLiveFixture(t, features)
		app.Post(func() { c.PanBars(-2000); c.ZoomAt(250, .5) })
		app.Settle()
		const chart = "id:live-fixture"
		get := func(suffix string) *core.Drawing { return app.Find(chart + suffix).Drawing }
		for _, ratio := range []float32{1, 1.25, 1.5, 2} {
			app.SetEnvironment(core.Environment{OS: core.OSWindows, PixelRatio: ratio, CanRenderDrawings: true})
			app.Settle()
			check := func(suffix string) *core.OffscreenCanvas {
				t.Helper()
				d := get(suffix)
				if len(d.Images) != 1 || d.Images[0].Offscreen == nil || len(d.Ops) != 1 {
					t.Fatalf("features=%v ratio=%v %s: ops=%d images=%d bounds=%v", features, ratio, suffix, len(d.Ops), len(d.Images), app.Find(chart+suffix).Bounds())
				}
				layer := d.Images[0].Offscreen
				if layer.Scale != ratio {
					t.Fatalf("stale ratio: %v", layer.Scale)
				}
				want, err := nsgotest.Render(layer.Drawing, layer.Size, float64(ratio))
				if err != nil {
					t.Fatal(err)
				}
				got, err := nsgotest.Render(d, layer.Size, float64(ratio))
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(want.Pix, got.Pix) {
					t.Fatalf("%s cache changed pixels at %g", suffix, ratio)
				}
				t.Logf("features=%v scale=%g %s %v ops=%d", features, ratio, suffix, layer.Size, len(layer.Drawing.Ops))
				return layer
			}
			base := check("-plot")
			at := core.Point{X: 480, Y: 240}
			app.HoverAt(chart, at)
			if get("-plot").Images[0].Offscreen != base {
				t.Fatal("hover invalidated history")
			}
			app.MouseDownAt(chart, at, core.MouseButtonLeft)
			at.X += 24
			app.HoverAt(chart, at)
			panX := func() float64 {
				return float64(app.Find(chart+"-pan").WindowFrame().Origin.X) * float64(ratio)
			}
			startX := panX()
			at.X++
			app.HoverAt(chart, at)
			currentX := panX()
			panPerPoint := currentX - startX
			if panPerPoint == 0 {
				t.Fatal("drag did not change the pan slab position")
			}
			at.X += core.Points((math.Round(currentX) - currentX) / panPerPoint)
			app.HoverAt(chart, at)
			slab := check("-pan")
			at.X += 24
			app.HoverAt(chart, at)
			if next := get("-pan"); len(next.Images) != 1 || next.Images[0].Offscreen != slab {
				t.Fatal("integer pan did not retain slab")
			}
			at.X += .25
			app.HoverAt(chart, at)
			if d := get("-pan"); len(d.Images) != 0 || len(d.Ops) < 100 {
				t.Fatal("fractional pan needs vector fallback")
			}
			at.X -= .25
			app.HoverAt(chart, at)
			if len(get("-pan").Images) != 1 {
				t.Fatal("aligned pan did not recover")
			}
			app.MouseUpAt(chart, at, core.MouseButtonLeft)
			if len(app.Query(chart+"-pan")) != 0 || len(get("-plot").Images) != 1 {
				t.Fatal("pan release did not restore history")
			}
		}
	}
}

func TestDiagnosticRepeatedMoves(t *testing.T) {
	if !diag.Enabled {
		t.Skip("requires diagnostic build")
	}
	app, _, _ := mountLiveFixture(t, true)
	if err := diag.Start(); err != nil {
		t.Fatal(err)
	}
	pt := core.Point{X: 400, Y: 154}
	app.HoverAt("id:live-fixture", pt)
	for range 6 {
		app.HoverAt("id:live-fixture", pt)
	}
	pt.Y++
	app.HoverAt("id:live-fixture", pt)
	repeats := 0
	for _, e := range diag.Stop().Events {
		if e.Stage == "cursor.unchanged" {
			repeats++
		}
	}
	if repeats != 6 {
		t.Fatalf("unchanged cursor events: %d", repeats)
	}
}
