package main

import (
	"image"
	"image/draw"
	"image/png"
	"os"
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
		writePreview(t, filename, canvas.Drawing, overlay.Drawing, canvas.Bounds().Size)
	}
	app.Press("id:older")
	app.Find("text:History")
	app.Press("id:latest")
	app.Find("text:Latest data")
	app.Wheel("id:klinechart", core.Point{Y: -120}, core.Modifiers{})
	if got := len(app.Find("id:klinechart-plot").Drawing.Ops); got >= ops {
		t.Fatalf("wheel zoom did not reduce drawn candles: %d >= %d", got, ops)
	}
	app.DragAt("id:klinechart", core.Point{X: 480, Y: 152}, core.Point{X: 120}, core.Point{X: 245})
	app.Find("text:History")
}

func writePreview(t *testing.T, filename string, base, over *core.Drawing, size core.Size) {
	t.Helper()
	background, err := nsgotest.Render(base, size, 1)
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := nsgotest.Render(over, size, 1)
	if err != nil {
		t.Fatal(err)
	}
	draw.Draw(background, background.Bounds(), cursor, image.Point{}, draw.Over)
	f, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, background); err != nil {
		t.Fatal(err)
	}
}
