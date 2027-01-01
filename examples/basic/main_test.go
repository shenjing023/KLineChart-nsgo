package main

import (
	"image"
	"image/draw"
	"image/png"
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestDemoPanZoomAndCrosshair(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(920, 610))
	canvas := app.Find("id:klinechart-plot")
	if canvas.Drawing == nil || len(canvas.Drawing.Ops) < 150 {
		t.Fatal("price and volume canvases did not record candles")
	}
	ops := len(canvas.Drawing.Ops)
	app.Find("text:Latest data")
	app.HoverAt("id:klinechart", core.Point{X: 370, Y: 144})
	overlay := app.Find("id:klinechart-cursor")
	if overlay.Drawing == nil || len(overlay.Drawing.Ops) < 6 {
		t.Fatal("hover did not display crosshair and tooltip")
	}
	if app.Find("id:klinechart-plot").Drawing != canvas.Drawing {
		t.Fatal("moving pointer re-recorded the candle canvas")
	}
	if filename := os.Getenv("KLINECHART_SCREENSHOT"); filename != "" {
		layers := []*nsgotest.View{app.Find("id:klinechart-tail"), overlay}
		for i := 1; i <= 6; i++ {
			for _, v := range app.Query("id:klinechart-cursor-" + strconv.Itoa(i)) {
				if v.Drawing != nil && v.Bounds().Size.Width > 0 && v.Bounds().Size.Height > 0 {
					layers = append(layers, v)
				}
			}
		}
		writePreview(t, filename, canvas, layers...)
	}
	app.Press("id:older")
	app.Find("text:History")
	app.Press("id:latest")
	app.Find("text:Latest data")
	app.Wheel("id:klinechart", core.Point{Y: 120}, core.Modifiers{})
	if got := len(app.Find("id:klinechart-plot").Drawing.Ops); got >= ops {
		t.Fatalf("wheel zoom did not reduce drawn candles: %d >= %d", got, ops)
	}
	app.DragAt("id:klinechart", core.Point{X: 480, Y: 152}, core.Point{X: 120}, core.Point{X: 245})
	app.Find("text:History")
}

func writePreview(t *testing.T, filename string, base *nsgotest.View, layers ...*nsgotest.View) {
	t.Helper()
	frame := base.WindowFrame()
	background, err := nsgotest.Render(base.Drawing, frame.Size, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, view := range layers {
		bounds := view.WindowFrame()
		layer, err := nsgotest.Render(view.Drawing, bounds.Size, 1)
		if err != nil {
			t.Fatal(err)
		}
		offset := image.Pt(int(bounds.Origin.X-frame.Origin.X), int(bounds.Origin.Y-frame.Origin.Y))
		region := layer.Bounds().Add(offset)
		if view.Parent.Style.Clip {
			clip := view.Parent.WindowFrame()
			x, y := int(clip.Origin.X-frame.Origin.X), int(clip.Origin.Y-frame.Origin.Y)
			region = region.Intersect(image.Rect(x, y, x+int(clip.Size.Width), y+int(clip.Size.Height)))
		}
		draw.Draw(background, region, layer, region.Min.Sub(offset), draw.Over)
	}
	f, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := png.Encode(f, background); err != nil {
		t.Fatal(err)
	}
}

func TestDemoLoadsHistoryAndFeedsBarsWhileBrowsing(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(920, 610))
	app.Press("id:older")
	app.Find("text:History")
	app.HoverAt("id:klinechart", core.Point{X: 390, Y: 146})
	initial := cursorLabels(t, app.Find("id:klinechart-cursor").Drawing)
	for _, button := range []string{"id:history", "id:history", "id:live"} {
		app.Press(button)
		app.Find("text:History")
		app.HoverAt("id:klinechart", core.Point{X: 390, Y: 146})
		got := cursorLabels(t, app.Find("id:klinechart-cursor").Drawing)
		if !slices.Equal(got, initial) {
			t.Fatalf("%s changed the bar under the same cursor position: %v → %v", button, initial, got)
		}
	}
	app.Press("id:latest")
	app.Find("text:Latest data")
	app.Press("id:live")
	app.Find("text:Latest data")
}

func cursorLabels(t *testing.T, d *core.Drawing) []string {
	t.Helper()
	if d == nil {
		t.Fatal("no cursor drawing")
	}
	var labels []string
	for i := range d.Ops {
		if text := d.OpText(&d.Ops[i]); text != "" {
			labels = append(labels, text)
		}
	}
	if len(labels) != 5 {
		t.Fatalf("expected timestamp, OHLC, VOL and prior change in cursor: %v", labels)
	}
	return labels
}
