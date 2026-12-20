package klinechart

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

var smallFont = core.Font{Size: 11, Weight: 400}

func line(d *core.Drawing, x0, y0, x1, y1 float32) {
	d.BeginPath().MoveTo(x0, y0).LineTo(x1, y1).Stroke()
}
func (c *Chart) price(p float64) string {
	if math.Abs(p) >= 1e8 || (p != 0 && math.Abs(p) < 1e-6) {
		return strconv.FormatFloat(p, 'g', 4, 64)
	}
	return strconv.FormatFloat(p, 'f', c.precision, 64)
}
func briefVolume(v float64) string {
	for _, u := range []struct {
		value  float64
		suffix string
	}{{1e12, "T"}, {1e9, "B"}, {1e6, "M"}, {1e3, "K"}} {
		if v >= u.value && v < 1e15 {
			return strconv.FormatFloat(v/u.value, 'f', 1, 64) + u.suffix
		}
	}
	return strconv.FormatFloat(v, 'g', 4, 64)
}
func (c *Chart) date(ts int64, f string) string {
	return time.UnixMilli(ts).In(c.options.Timezone).Format(f)
}
func (c *Chart) ink(b Bar) core.Color {
	switch {
	case b.Close > b.Open:
		return c.theme.Rising
	case b.Close < b.Open:
		return c.theme.Falling
	default:
		return c.theme.Unchanged
	}
}

func (c *Chart) drawPlot(d *core.Drawing, size core.Size) {
	r := c.VisibleRange()
	w, h := float32(size.Width), float32(size.Height)
	g := layout(w, h, r)
	t := c.theme
	d.SetFillColor(t.Background).FillRect(0, 0, w, h)
	if g.plotW <= 0 {
		return
	}
	d.SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignStart).SetFillColor(t.Text)
	d.FillText("OHLC  /  VOL", 10, 13, core.Font{Size: 12, Weight: 600})
	if r.To == r.From {
		d.SetTextAlign(core.TextAlignCenter).SetFillColor(t.Muted).FillText("No data", w/2, h/2, smallFont)
		return
	}
	p, vol := scaleFor(&c.data, r)
	c.drawAxes(d, g, p, vol)
	body := max(0.7, min(16, g.step*.69))
	// Clip series and moving averages to the price pane, not the price labels.
	d.Save().BeginPath().Rect(0, g.priceTop, g.plotW, g.priceBottom-g.priceTop).Clip()
	for i := r.From; i < r.To; i++ {
		b := c.data.bars[i]
		x := g.x(i)
		ink := c.ink(b)
		d.SetStrokeColor(ink).SetLineWidth(1)
		line(d, x, p.y(b.High, g), x, p.y(b.Low, g))
		yo, yc := p.y(b.Open, g), p.y(b.Close, g)
		d.SetFillColor(ink).FillRect(x-body/2, min(yo, yc), body, max(1, float32(math.Abs(float64(yc-yo)))))
	}
	for k := range maPeriods {
		d.SetStrokeColor(t.Average[k]).SetLineWidth(1.3).BeginPath()
		first := true
		for i := r.From; i < r.To; i++ {
			a := c.data.averages[i][k]
			if math.IsNaN(a) {
				continue
			}
			if first {
				d.MoveTo(g.x(i), p.y(a, g))
				first = false
			} else {
				d.LineTo(g.x(i), p.y(a, g))
			}
		}
		if !first {
			d.Stroke()
		}
	}
	d.Restore()
	// Volume pane shares the X scale, but never the price scale.
	d.Save().BeginPath().Rect(0, g.volTop, g.plotW, g.volBottom-g.volTop).Clip().SetAlpha(.68)
	for i := r.From; i < r.To; i++ {
		b := c.data.bars[i]
		vh := float32(b.Volume/vol) * (g.volBottom - g.volTop)
		if vh > 0 {
			d.SetFillColor(c.ink(b)).FillRect(g.x(i)-body/2, g.volBottom-vh, body, vh)
		}
	}
	d.Restore()
	if g.plotW >= 166 {
		d.SetTextAlign(core.TextAlignStart)
		for i, n := range maPeriods {
			d.SetFillColor(t.Average[i]).FillText(fmt.Sprintf("MA%d", n), 10+48*float32(i), 29, smallFont)
		}
	}
}

func (c *Chart) drawAxes(d *core.Drawing, g geometry, p priceScale, vol float64) {
	d.SetStrokeColor(c.theme.Grid).SetLineWidth(1).SetTextAlign(core.TextAlignStart).SetFillColor(c.theme.Muted)
	ys := min(5, max(2, int((g.priceBottom-g.priceTop)/20)))
	for i := range ys {
		y := g.priceTop + (g.priceBottom-g.priceTop)*float32(i)/float32(ys-1)
		line(d, 0, y, g.plotW, y)
		d.FillText(c.price(p.hi-(p.hi-p.lo)*float64(i)/float64(ys-1)), g.plotW+5, y, smallFont)
	}
	line(d, 0, g.volTop, g.plotW, g.volTop)
	line(d, 0, g.volBottom, g.plotW, g.volBottom)
	line(d, g.plotW, g.priceTop, g.plotW, g.volBottom)
	d.FillText(briefVolume(vol), g.plotW+5, g.volTop+8, smallFont)
	r := g.r
	count := r.To - r.From
	n := min(count, min(8, int(g.plotW/78)))
	if n == 0 {
		return
	}
	f := "01-02"
	if count > 1 && float64(c.data.bars[r.To-1].Timestamp)-float64(c.data.bars[r.From].Timestamp) < float64((48*time.Hour).Milliseconds()) {
		f = "01-02 15:04"
	}
	d.SetTextAlign(core.TextAlignCenter)
	for k := range n {
		i := r.From + count*(2*k+1)/(2*n)
		x := min(g.plotW-36, max(36, g.x(i)))
		line(d, x, g.volBottom, x, g.volBottom+4)
		d.FillText(c.date(c.data.bars[i].Timestamp, f), x, g.volBottom+14, smallFont)
	}
}

func (c *Chart) drawCursor(d *core.Drawing, size core.Size) {
	cur := c.cursor.Get()
	if !cur.shown {
		return
	}
	g := layout(float32(size.Width), float32(size.Height), c.VisibleRange())
	i, ok := g.pick(cur.x)
	if !ok || cur.y < g.priceTop || cur.y > g.volBottom {
		return
	}
	x, y := g.x(i), cur.y
	d.SetLineWidth(1).SetStrokeColor(c.theme.Cursor).SetLineDash(4, 4)
	line(d, x, g.priceTop, x, g.volBottom)
	line(d, 0, y, g.plotW, y)
	d.SetLineDash()
	b := c.data.bars[i]
	if g.plotW < 215 {
		return
	}
	// The crosshair layer reacts to hover by itself; the candle and volume
	// layer only re-records on data, viewport or size changes.
	const boxWidth float32 = 177
	tx := x + 11
	if tx+boxWidth > g.plotW-4 {
		tx = x - 11 - boxWidth
	}
	tx = max(4, min(g.plotW-boxWidth-4, tx))
	ty := g.priceTop + 4
	d.SetFillColor(c.theme.Tooltip).FillRect(tx, ty, boxWidth, 68)
	d.SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignStart).SetFillColor(c.theme.Text)
	d.Save().BeginPath().Rect(tx+6, ty+2, boxWidth-12, 64).Clip()
	d.FillText(c.date(b.Timestamp, "2006-01-02 15:04"), tx+8, ty+10, smallFont)
	d.FillText("O "+c.price(b.Open)+"   H "+c.price(b.High), tx+8, ty+26, smallFont)
	d.FillText("L "+c.price(b.Low)+"   C "+c.price(b.Close), tx+8, ty+42, smallFont)
	d.FillText("VOL "+briefVolume(b.Volume), tx+8, ty+58, smallFont)
	d.Restore()
}
