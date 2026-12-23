package klinechart

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestVolumeMAAndLegendIntegration(t *testing.T) {
	bars := historyBars(120)
	// Spike earlier bars so VOL-MA stays high even when recent bars have lower volume.
	for i := 80; i < 110; i++ {
		bars[i].Volume = 50_000
	}
	for i := 110; i < 120; i++ {
		bars[i].Volume = 5_000
	}
	app, c := withChart(t, bars)

	app.Post(func() {
		c.SetPaneLegendsVisible(true)
		if err := c.AddIndicator("volma", "VOL-MA", VolumePane); err != nil {
			t.Fatalf("AddIndicator(VOL-MA): %v", err)
		}
		f := c.displayFrame()
		lastTS := bars[len(bars)-1].Timestamp
		v5, ok5 := c.IndicatorValue("volma", lastTS, 0)
		v10, ok10 := c.IndicatorValue("volma", lastTS, 1)
		if !ok5 || !ok10 {
			t.Fatalf("VOL-MA values missing: ok5=%v ok10=%v", ok5, ok10)
		}
		if f.volume < max(v5, v10) {
			t.Errorf("volume axis high %g < VOL-MA %g", f.volume, max(v5, v10))
		}
	})
	app.Settle()

	legend := app.Find("id:klinechart-legends-volume").Drawing
	if !hasDrawText(legend, func(s string) bool { return strings.HasPrefix(s, "VOLMA5 ") }) {
		t.Error("expected VOLMA5 readout in volume pane legend")
	}
}

func TestVolumeCustomStyleTailPanAndOverflow(t *testing.T) {
	bars := historyBars(120)
	bars[len(bars)-1].Volume = bars[len(bars)-2].Volume * 3
	app, c := withChart(t, bars)

	var tailCalled bool
	var tailHadPrev bool
	app.Post(func() {
		// Styled volume with double-volume highlight + hollow up bars.
		c.SetVolumeStyleFunc(func(ctx VolumeBarContext) VolumeBarStyle {
			if ctx.Index == len(bars)-1 {
				tailCalled = true
				tailHadPrev = ctx.HasPrev && ctx.Prev.Timestamp == bars[len(bars)-2].Timestamp
			}
			if ctx.HasPrev && ctx.Bar.Volume >= 2*ctx.Prev.Volume {
				return VolumeBarStyle{Color: core.RGBA(0xf59e0b, 0.9), Hollow: false}
			}
			if ctx.Bar.Close > ctx.Bar.Open {
				return VolumeBarStyle{Hollow: true}
			}
			return VolumeBarStyle{}
		})
	})
	app.Settle()

	app.Post(func() {
		// Live tail update must pass through volumeStyleFn with Prev set.
		tailCalled, tailHadPrev = false, false
		last := bars[len(bars)-1]
		last.Volume += 100
		if err := c.UpdateBar(last); err != nil {
			t.Fatal(err)
		}
		// Pan slab must also render cleanly with custom volume style.
		c.pointerPan(-8)
		c.finishPan()
	})
	app.Settle()

	if !tailCalled || !tailHadPrev {
		t.Errorf("tail volumeStyleFn not invoked properly: called=%v hadPrev=%v", tailCalled, tailHadPrev)
	}

	// Overflow >12 distinct colors (both solid & hollow) must render cleanly.
	app.Post(func() {
		c.SetVolumeStyleFunc(func(ctx VolumeBarContext) VolumeBarStyle {
			rgb := uint32(0x102030 + (ctx.Index%20)*0x050703)
			return VolumeBarStyle{
				Color:  core.RGBA(rgb, 0.85),
				Hollow: ctx.Index%2 == 0,
			}
		})
	})
	app.Settle()

	// Passing nil restores default fast path cleanly.
	app.Post(func() {
		c.SetVolumeStyleFunc(nil)
		if c.volumeStyleFn != nil {
			t.Error("SetVolumeStyleFunc(nil) did not clear callback")
		}
	})
	app.Settle()
}

func TestStyledVolumeAlignsAcrossDPIRatios(t *testing.T) {
	bars := historyBars(80)
	for _, ratio := range []float64{1, 1.25, 1.5} {
		for _, hollow := range []bool{false, true} {
			mode := "solid"
			if hollow {
				mode = "hollow"
			}
			t.Run(fmt.Sprintf("%gx_%s", ratio, mode), func(t *testing.T) {
				var c *Chart
				app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
					c = New(cx, Options{Height: 420})
					if err := c.SetData(bars); err != nil {
						t.Error(err)
					}
					c.SetVolumeStyleFunc(func(VolumeBarContext) VolumeBarStyle {
						if hollow {
							return VolumeBarStyle{Hollow: true}
						}
						return VolumeBarStyle{Color: core.RGBA(0xf59e0b, 1)}
					})
					return c.View()
				}, nsgotest.Size(900, 420), nsgotest.Environment(core.Environment{PixelRatio: float32(ratio)}))
				app.Settle()

				var bodyLeft, bodyTop, bodyW, bodyH, tailLeft, tailTop, tailW, tailH, tailOffset float64
				var hasTail bool
				app.Post(func() {
					f := c.displayFrame()
					g := f.geometry
					vr := g.Time.Visible()
					if vr.To-vr.From < 3 {
						t.Fatalf("visible range too small: %+v", vr)
					}
					body := candleWidth(g.Time.Space())
					scale := volumeScale(f.volume, f.scales)
					bottom := scale.Y(0, g.VolumeTop, g.VolumeBottom)
					idx := vr.To - 2
					bodyLeft, bodyW = newPixelAlign(ratio, 0).spanX(g.Time.Center(idx)-body/2, body)
					bodyTop, bodyH = newPixelAlign(ratio, 0).spanY(scale.Y(bars[idx].Volume, g.VolumeTop, g.VolumeBottom), bottom)
					tile, ok := c.tailRegion(g)
					hasTail = ok
					if !ok {
						return
					}
					last := vr.To - 1
					tailOffset = tile.left
					localX := g.Time.Center(last) - tile.left
					pxTail := newPixelAlign(ratio, tile.left)
					tailLeft, tailW = pxTail.spanX(localX-body/2, body)
					tailTop, tailH = pxTail.spanY(scale.Y(bars[last].Volume, g.VolumeTop, g.VolumeBottom), bottom)
				})
				app.Settle()
				if !hasTail {
					t.Fatal("missing tail region")
				}
				plot := app.Find("id:klinechart-plot").Drawing
				tail := app.Find("id:klinechart-tail").Drawing
				if plot == nil || tail == nil {
					t.Fatal("missing plot or tail recording")
				}
				if !hollow {
					if !hasRectOp(plot, bodyLeft, bodyTop, bodyW, bodyH) {
						t.Fatalf("styled solid volume rect not aligned: want %g,%g %gx%g", bodyLeft, bodyTop, bodyW, bodyH)
					}
					if !hasRectOp(tail, tailLeft, tailTop, tailW, tailH) {
						t.Fatalf("tail styled solid volume rect not aligned: want %g,%g %gx%g", tailLeft, tailTop, tailW, tailH)
					}
					return
				}
				if !hasLineWidth(plot, 1/ratio) {
					t.Fatalf("styled hollow volume has no %.3f pt stroke", 1/ratio)
				}
				if !hasLineWidth(tail, 1/ratio) {
					t.Fatalf("tail styled hollow volume has no %.3f pt stroke", 1/ratio)
				}
				aligned := func(d *core.Drawing, offset float64) bool {
					for _, op := range d.Ops {
						if op.Kind != core.DrawRect {
							continue
						}
						x, y, w, h := float64(op.X)+offset, float64(op.Y), float64(op.W), float64(op.H)
						if isHalfPixel(x*ratio) && isHalfPixel((x+w)*ratio) && isHalfPixel(y*ratio) && isHalfPixel((y+h)*ratio) {
							return true
						}
					}
					return false
				}
				if !aligned(plot, 0) {
					t.Fatal("styled hollow volume path is not aligned to pixel centers")
				}
				if !aligned(tail, tailOffset) {
					t.Fatal("tail styled hollow volume path is not aligned to pixel centers")
				}
			})
		}
	}
}
