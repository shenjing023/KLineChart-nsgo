package klinechart

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestV04VolumeMAAndLegendIntegration(t *testing.T) {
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

func TestV04VolumeCustomStyleTailPanAndOverflow(t *testing.T) {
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
