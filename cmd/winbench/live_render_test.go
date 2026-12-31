package main

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

// Same 100k history, 250 real visible bars, default MA and eight tail levels
// as the Windows fixture. Features also exercises MACD, legends and badges.
// Only the headless engine/recording path is measured here, never VSync.
func mountLiveFixture(t testing.TB, features bool) (*nsgotest.App, *klinechart.Chart, klinechart.Bar) {
	t.Helper()
	bars := makeBenchBars(benchBarCount)
	var c *klinechart.Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = klinechart.New(cx, klinechart.Options{Height: benchWindowHeight, TestID: "live-fixture"})
		if features {
			c.SetRightOffsetBars(8)
			c.SetCursorAxisBadgesVisible(true)
			c.SetLastPriceLineVisible(true)
			c.SetPaneLegendsVisible(true)
			if err := c.AddPane(klinechart.PaneOptions{ID: "macd", Label: "MACD (12,26,9)"}); err != nil {
				t.Fatal(err)
			}
			if err := c.AddIndicator("bench-macd", "MACD", "macd"); err != nil {
				t.Fatal(err)
			}
		}
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(benchWindowWidth, benchWindowHeight))
	app.Settle()
	app.Post(func() {
		offset := 0
		if features {
			offset = 8
		}
		c.ZoomAt(visibleSpan(true, offset), 1)
		r := c.VisibleRange()
		if r.To-r.From != benchVisibleBars {
			t.Fatalf("visible fixture = %d bars", r.To-r.From)
		}
	})
	app.Settle()
	return app, c, bars[len(bars)-1]
}

func TestLiveFixtureRetainsPlot(t *testing.T) {
	for _, mode := range []struct {
		name     string
		features bool
	}{{"baseline", false}, {"features", true}} {
		t.Run(mode.name, func(t *testing.T) {
			app, c, base := mountLiveFixture(t, mode.features)
			plot := app.Find("id:live-fixture-plot").Drawing
			for i := range 300 {
				tail := app.Find("id:live-fixture-tail").Drawing
				app.Post(func() {
					if err := c.UpdateBar(tailTickBar(base, i)); err != nil {
						t.Fatal(err)
					}
				})
				app.Settle()
				if app.Find("id:live-fixture-plot").Drawing != plot {
					t.Fatalf("tick %d dirtied the static plot", i)
				}
				if app.Find("id:live-fixture-tail").Drawing == tail {
					t.Fatalf("tick %d left the rendered tail unchanged", i)
				}
			}
		})
	}
}

func BenchmarkLiveFixture(b *testing.B) {
	for _, mode := range []struct {
		name     string
		features bool
	}{{"baseline", false}, {"features", true}} {
		b.Run(mode.name, func(b *testing.B) {
			app, c, base := mountLiveFixture(b, mode.features)
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				app.Post(func() {
					if err := c.UpdateBar(tailTickBar(base, i)); err != nil {
						b.Fatal(err)
					}
				})
				app.Settle()
			}
			// Count every level rather than depend on the benchmark's final step.
			// Advance to a different known level so the first measured redraw
			// is not a same-bar no-op.
			app.Post(func() {
				if err := c.UpdateBar(tailTickBar(base, 7)); err != nil {
					b.Fatal(err)
				}
			})
			app.Settle()
			clips, commands := 0, 0
			for i := range 8 {
				app.Post(func() {
					if err := c.UpdateBar(tailTickBar(base, i)); err != nil {
						b.Fatal(err)
					}
				})
				app.Settle()
				ops := app.Find("id:live-fixture-tail").Drawing.Ops
				commands += len(ops)
				for _, op := range ops {
					if op.Kind == core.DrawClip {
						clips++
					}
				}
			}
			b.ReportMetric(float64(clips)/8, "native-tail-clips/frame")
			b.ReportMetric(float64(commands)/8, "native-tail-ops/frame")
		})
	}
}
