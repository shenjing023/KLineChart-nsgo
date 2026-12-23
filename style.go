package klinechart

import (
	"errors"
	"math"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// PriceStyle changes only the native price glyphs. Axes, time anchors, values,
// overlays and the OHLCV cursor always refer to the original OHLCV data.
type PriceStyle string

const (
	uiRadius      = 4.0
	uiBorderWidth = 1.0
)

func cornerRadius(w, h float64) float64 { return min(uiRadius, min(w, h)/2) }

// roundedPanel draws a filled and stroked rounded rectangle whose radius never
// exceeds half of the shorter side.
func roundedPanel(d *core.Drawing, x, y, w, h float64, fill, border core.Color, fillAlpha, borderWidth float64) {
	if w <= 0 || h <= 0 {
		return
	}
	r := float32(cornerRadius(w, h))
	d.Save()
	if fillAlpha != 1 {
		d.SetAlpha(float32(fillAlpha))
	}
	d.SetFillColor(fill)
	d.BeginPath()
	d.RoundRect(float32(x), float32(y), float32(w), float32(h), r)
	d.Fill()
	d.Restore()
	d.SetStrokeColor(border).SetLineWidth(float32(borderWidth))
	d.BeginPath()
	d.RoundRect(float32(x), float32(y), float32(w), float32(h), r)
	d.Stroke()
}

// Price styles select the native price glyphs.
const (
	PriceCandles PriceStyle = "candle"
	PriceHollow  PriceStyle = "hollow"
	PriceOHLC    PriceStyle = "ohlc"
	PriceLine    PriceStyle = "line"
	PriceArea    PriceStyle = "area"
)

// ErrPriceStyle is returned when an unsupported PriceStyle is passed to SetPriceStyle.
var ErrPriceStyle = errors.New("invalid price style")

// Valid reports whether s is a supported PriceStyle.
func (s PriceStyle) Valid() bool {
	return s == PriceCandles || s == PriceHollow || s == PriceOHLC || s == PriceLine || s == PriceArea
}

// PriceStyle returns the configured price glyph style, defaulting to PriceCandles.
func (c *Chart) PriceStyle() PriceStyle {
	c.revision.Get()
	if c.priceStyle == "" {
		return PriceCandles
	}
	return c.priceStyle
}

// SetPriceStyle selects the price glyph style and redraws when it changes.
func (c *Chart) SetPriceStyle(s PriceStyle) error {
	if !s.Valid() {
		return ErrPriceStyle
	}
	if c.priceStyle != s {
		c.priceStyle = s
		c.invalidate()
	}
	return nil
}

// recordStyledPrice handles both global and clipped tail coordinates. A line
// continues from the previous bar when the last bar lives on a separate tile.
func (c *Chart) recordStyledPrice(d *core.Drawing, g chartcore.Geometry, r Range, body float64, py func(float64) float64, colors [3]core.Color, offset float64, connect bool, px pixelAlign) {
	if r.From >= r.To {
		return
	}
	x := func(i int) float64 { return g.Time.Center(i) - offset }
	if c.priceStyle == PriceLine || c.priceStyle == PriceArea {
		start := r.From
		if connect && r.From > 0 {
			start--
		}
		if c.priceStyle == PriceArea && r.To-start >= 2 {
			d.Save()
			d.SetFillColor(c.theme.Average[1]).SetAlpha(.16).BeginPath()
			bottom := float32(g.PriceBottom)
			d.MoveTo(float32(x(start)), bottom)
			for i := start; i < r.To; i++ {
				d.LineTo(float32(x(i)), float32(py(c.data.Bar(i).Close)))
			}
			d.LineTo(float32(x(r.To-1)), bottom)
			d.ClosePath().Fill()
			d.Restore()
		}
		d.SetStrokeColor(c.theme.Average[1]).SetLineWidth(1.5).BeginPath()
		for i := start; i < r.To; i++ {
			xx, yy := float32(x(i)), float32(py(c.data.Bar(i).Close))
			if i == start {
				d.MoveTo(xx, yy)
			} else {
				d.LineTo(xx, yy)
			}
		}
		d.Stroke()
		if r.To-start == 1 {
			d.SetFillColor(c.theme.Average[1])
			fill(d, x(start)-1, py(c.data.Bar(start).Close)-1, 2, 2)
		}
		return
	}
	for slot, ink := range colors {
		d.SetStrokeColor(ink).SetLineWidth(float32(px.width())).BeginPath()
		for i := r.From; i < r.To; i++ {
			b := c.data.Bar(i)
			if paintFor(b) != candlePaint(slot) {
				continue
			}
			xx := x(i)
			sx := px.strokeX(xx)
			rawOp, rawCl := py(b.Open), py(b.Close)
			hi, lo := px.strokeY(py(b.High)), px.strokeY(py(b.Low))
			op, cl := px.strokeY(rawOp), px.strokeY(rawCl)
			seg := func(x1, y1, x2, y2 float64) { d.MoveTo(float32(x1), float32(y1)).LineTo(float32(x2), float32(y2)) }
			if c.priceStyle == PriceOHLC {
				seg(sx, hi, sx, lo)
				seg(xx-body/2, op, sx, op)
				seg(sx, cl, xx+body/2, cl)
				continue
			}
			top, bot := min(op, cl), max(op, cl)
			seg(sx, hi, sx, top)
			seg(sx, bot, sx, lo)
			if math.Abs(rawCl-rawOp) < 1 {
				seg(xx-body/2, top, xx+body/2, top)
			} else {
				left, right := px.strokeX(xx-body/2), px.strokeX(xx+body/2)
				topEdge, bottomEdge := px.strokeY(min(rawOp, rawCl)), px.strokeY(max(rawOp, rawCl))
				if right <= left {
					right = left + px.width()
				}
				if bottomEdge <= topEdge {
					bottomEdge = topEdge + px.width()
				}
				d.Rect(float32(left), float32(topEdge), float32(right-left), float32(bottomEdge-topEdge))
			}
		}
		d.Stroke()
	}
}
