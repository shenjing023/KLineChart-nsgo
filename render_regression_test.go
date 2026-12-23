package klinechart

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

func TestPlotRecordingStaysWithin2000CommandsAt250VisibleBars(t *testing.T) {
	chart := plotFixture(t)
	d := core.NewDrawing(nil)
	chart.recordPlot(d, core.Size{Width: 1280, Height: 640})
	// Candle and volume batches reduce the former 4,872 commands.
	// Use a budget, rather than pinning unrelated grid or font details.
	if n := len(d.Ops); n == 0 || n > 2000 {
		t.Fatalf("250-bar command budget: got %d, want 1–2000", n)
	}
}

func hasLineWidth(d *core.Drawing, width float64) bool {
	if d == nil {
		return false
	}
	for _, op := range d.Ops {
		if op.Kind == core.DrawLineWidth && math.Abs(float64(op.W)-width) < 1e-5 {
			return true
		}
	}
	return false
}

func isHalfPixel(v float64) bool {
	return math.Abs(v-math.Floor(v)-0.5) < 1e-4
}

func alignedRect(ratio, x, w, y0, y1 float64) (left, top, rw, rh float64) {
	edge := func(v float64) float64 { return math.Round(v*ratio) / ratio }
	left = edge(x)
	right := edge(x + w)
	if right <= left {
		right = left + 1/ratio
	}
	top = edge(math.Min(y0, y1))
	bottom := edge(math.Max(y0, y1))
	if bottom <= top {
		bottom = top + 1/ratio
	}
	return left, top, right - left, bottom - top
}

func hasRectOp(d *core.Drawing, x, y, w, h float64) bool {
	if d == nil {
		return false
	}
	for _, op := range d.Ops {
		if op.Kind != core.DrawRect {
			continue
		}
		if math.Abs(float64(op.X)-x) < 1e-3 && math.Abs(float64(op.Y)-y) < 1e-3 &&
			math.Abs(float64(op.W)-w) < 1e-3 && math.Abs(float64(op.H)-h) < 1e-3 {
			return true
		}
	}
	return false
}

func horizontalGridLines(d *core.Drawing, width float64) []float64 {
	var ys []float64
	if d == nil {
		return nil
	}
	for i := 1; i+1 < len(d.Ops); i++ {
		m, l := d.Ops[i], d.Ops[i+1]
		if m.Kind == core.DrawMoveTo && l.Kind == core.DrawLineTo &&
			float64(m.X) == 0 && math.Abs(float64(l.X)-width) < 0.6 && m.Y == l.Y {
			ys = append(ys, float64(m.Y))
		}
	}
	return ys
}

func verticalAxisLines(d *core.Drawing, width float64) []float64 {
	var xs []float64
	if d == nil {
		return nil
	}
	for i := 1; i+1 < len(d.Ops); i++ {
		m, l := d.Ops[i], d.Ops[i+1]
		if m.Kind == core.DrawMoveTo && l.Kind == core.DrawLineTo &&
			m.X == l.X && math.Abs(float64(m.X)-width) < 0.6 {
			xs = append(xs, float64(m.X))
		}
	}
	return xs
}

func TestPixelAlignmentAcrossDPIRatios(t *testing.T) {
	bars := historyBars(80)
	for i := range bars {
		bars[i].High += 0.5
	}
	for _, ratio := range []float64{1, 1.25, 1.5} {
		t.Run(fmt.Sprintf("screen_%gx", ratio), func(t *testing.T) {
			var c *Chart
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				c = New(cx, Options{Height: 420})
				if err := c.SetData(bars); err != nil {
					t.Error(err)
				}
				return c.View()
			}, nsgotest.Size(900, 420), nsgotest.Environment(core.Environment{PixelRatio: float32(ratio)}))
			app.Settle()
			app.Post(func() { c.SetLastPriceLineVisible(true) })
			app.Settle()

			var g chartcore.Geometry
			var p chartcore.PriceScale
			var tile tailRegion
			app.Post(func() {
				f := c.displayFrame()
				g, p = f.geometry, f.price
				tile, _ = c.tailRegion(g)
				c.BeginMeasure()
				p1, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[len(bars)-15].Timestamp, Value: bars[len(bars)-15].Low})
				p2, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[len(bars)-5].Timestamp, Value: bars[len(bars)-5].High})
				c.pressMeasure(p1)
				c.pressMeasure(p2)
			})
			app.Settle()

			body := app.Find("id:klinechart-plot").Drawing
			if body == nil {
				t.Fatal("missing plot recording")
			}
			if !hasLineWidth(body, 1/ratio) {
				t.Fatalf("plot has no %.3f pt stroke for one physical pixel", 1/ratio)
			}
			grid := horizontalGridLines(body, g.Width)
			if len(grid) == 0 {
				t.Fatal("no horizontal grid lines recorded")
			}
			for _, y := range grid {
				if !isHalfPixel(y * ratio) {
					t.Fatalf("grid line y=%g is not on a half pixel at ratio %g", y, ratio)
				}
			}
			axes := verticalAxisLines(body, g.Width)
			if len(axes) == 0 {
				t.Fatal("no vertical axis line recorded")
			}
			for _, x := range axes {
				if !isHalfPixel(x * ratio) {
					t.Fatalf("axis line x=%g is not on a half pixel at ratio %g", x, ratio)
				}
			}

			py := func(v float64) float64 { return p.Y(v, g.PriceTop, g.PriceBottom) }
			bodyWidth := candleWidth(g.Time.Space())
			plotBar := bars[len(bars)-2]
			plotX := g.Time.Center(len(bars) - 2)
			wx, wy, ww, wh := alignedRect(ratio, plotX-1/(2*ratio), 1/ratio, py(plotBar.High), py(plotBar.Low))
			if !hasRectOp(body, wx, wy, ww, wh) {
				t.Fatalf("wick rectangle for x=%g not aligned: want %g,%g %gx%g", plotX, wx, wy, ww, wh)
			}
			bx, by, bw, bh := alignedRect(ratio, plotX-bodyWidth/2, bodyWidth, py(plotBar.Open), py(plotBar.Close))
			if !hasRectOp(body, bx, by, bw, bh) {
				t.Fatalf("body rectangle for x=%g not aligned: want %g,%g %gx%g", plotX, bx, by, bw, bh)
			}

			tail := app.Find("id:klinechart-tail").Drawing
			if tail == nil {
				t.Fatal("missing tail recording")
			}
			lastBar := bars[len(bars)-1]
			lastX := g.Time.Center(len(bars) - 1)
			wx, wy, ww, wh = alignedRect(ratio, lastX-1/(2*ratio), 1/ratio, py(lastBar.High), py(lastBar.Low))
			if !hasRectOp(tail, wx-tile.left, wy, ww, wh) {
				t.Fatalf("tail wick is not aligned with the plot origin: want local x=%g", wx-tile.left)
			}

			measure := app.Find("id:klinechart-measure").Drawing
			if measure == nil {
				t.Fatal("missing measure recording")
			}
			if !hasLineWidth(measure, 1/ratio) {
				t.Fatalf("measure has no %.3f pt stroke", 1/ratio)
			}
			alignedSelection := false
			for _, op := range measure.Ops {
				if op.Kind == core.DrawRect && isHalfPixel(float64(op.X)*ratio) && isHalfPixel(float64(op.Y)*ratio) {
					alignedSelection = true
					break
				}
			}
			if !alignedSelection {
				t.Fatal("measure selection border is not stroke aligned")
			}

			app.HoverAt("id:klinechart", core.Point{X: core.Points(g.Time.Center(len(bars) - 10)), Y: 140})
			cross := app.Find("id:klinechart-crosshair-x")
			if cross == nil || cross.Drawing == nil {
				t.Fatal("missing crosshair strip")
			}
			if !hasLineWidth(cross.Drawing, 1/ratio) {
				t.Fatalf("crosshair has no %.3f pt stroke", 1/ratio)
			}
			if center := float64(cross.Style.Transform.TranslateX) + 2; !isHalfPixel(center * ratio) {
				t.Fatalf("crosshair center x=%g is not on a half pixel at ratio %g", center, ratio)
			}

			lastPrice := app.Find("id:klinechart-last-price")
			if lastPrice == nil || lastPrice.Drawing == nil {
				t.Fatal("missing last price strip")
			}
			if !hasLineWidth(lastPrice.Drawing, 1/ratio) {
				t.Fatalf("last price has no %.3f pt stroke", 1/ratio)
			}
			if center := float64(lastPrice.Style.Transform.TranslateY) + 1.5; !isHalfPixel(center * ratio) {
				t.Fatalf("last price center y=%g is not on a half pixel at ratio %g", center, ratio)
			}
		})

		t.Run(fmt.Sprintf("export_%gx", ratio), func(t *testing.T) {
			app, c := withChart(t, bars)
			app.Post(func() { c.SetLastPriceLineVisible(true) })
			app.Settle()
			const w, h = 900, 420
			d := core.NewDrawing(nil)
			c.recordExport(d, w, h, ExportOptions{Width: w, Height: h, PixelRatio: ratio})
			if !hasLineWidth(d, 1/ratio) {
				t.Fatalf("export has no %.3f pt stroke", 1/ratio)
			}
			viewCopy := c.window
			viewCopy.Resize(chartcore.PlotWidth(float64(w), float64(h), c.precision))
			g := c.geometryForViewport(core.Size{Width: w, Height: h}, viewCopy)
			grid := horizontalGridLines(d, g.Width)
			if len(grid) == 0 {
				t.Fatal("export has no horizontal grid lines")
			}
			for _, y := range grid {
				if !isHalfPixel(y * ratio) {
					t.Fatalf("export grid y=%g is not on a half pixel at ratio %g", y, ratio)
				}
			}
		})
	}
}

func TestHollowCandleStrokeAlignsToPixelCenters(t *testing.T) {
	bars := []Bar{{Timestamp: 60_000, Open: 10, High: 20, Low: 10, Close: 20, Volume: 100}}
	for _, ratio := range []float64{1, 1.25, 1.5} {
		t.Run(fmt.Sprintf("%gx", ratio), func(t *testing.T) {
			c := &Chart{options: Options{Timezone: time.UTC}, precision: 2, theme: DarkTheme(), priceStyle: PriceHollow}
			if err := c.data.Replace(bars); err != nil {
				t.Fatal(err)
			}
			c.window.Reset(1)
			size := core.Size{Width: 270, Height: 200}
			g := c.geometry(size)
			r := g.Time.Visible()
			if r.From >= r.To {
				t.Fatal("fixture has no visible bar")
			}
			p, _, _ := c.paneScales(g, r)
			px := newPixelAlign(ratio, 0)
			py := func(v float64) float64 { return p.Y(v, g.PriceTop, g.PriceBottom) }
			body := candleWidth(g.Time.Space())
			colors := [3]core.Color{core.RGBA(0xff0000, 1), core.RGBA(0x00ff00, 1), core.RGBA(0x0000ff, 1)}
			d := core.NewDrawing(nil)
			c.recordStyledPrice(d, g, r, body, py, colors, 0, false, px)

			x := g.Time.Center(r.From)
			leftCol := int(math.Floor(px.strokeX(x-body/2) * ratio))
			midY := px.strokeY((py(bars[0].Open) + py(bars[0].Close)) / 2)
			midRow := int(math.Floor(midY * ratio))
			img := rasterizeDrawing(d, int(size.Width), int(size.Height), ratio, newExportFontEngine(nil))
			if px := img.RGBAAt(leftCol, midRow); px.R < 250 || px.A < 250 {
				t.Fatalf("left body edge pixel = %+v, want full red at pixel center", px)
			}
			if px := img.RGBAAt(leftCol-1, midRow); px.A != 0 {
				t.Fatalf("stroke leaked into the adjacent column: %+v", px)
			}
		})
	}
}
