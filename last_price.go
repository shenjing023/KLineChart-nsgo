package klinechart

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

type lastPriceInk struct {
	width float64
	color core.Color
}

type lastPriceFrame struct {
	y     float64
	ink   lastPriceInk
	value displayBadge
}

// SetLastPriceLineVisible enables a trailing quote line and right-axis badge.
// It is off by default for embedded charts and never expands the price range.
func (c *Chart) SetLastPriceLineVisible(visible bool) { c.lastPriceEnabled.Set(visible) }

// LastPriceLineVisible reports whether the latest quote display is enabled.
func (c *Chart) LastPriceLineVisible() bool { return c.lastPriceEnabled.Get() }

func (c *Chart) makeLastPrice() lastPriceFrame {
	if !c.lastPriceEnabled.Get() {
		return lastPriceFrame{}
	}
	// An offscreen tick deliberately does not invalidate the retained plot.
	c.dataRevision.Get()
	c.appearance.Get()
	f := c.displayFrame()
	n := c.data.Len()
	if n == 0 || f.geometry.Width <= 0 {
		return lastPriceFrame{}
	}
	w := c.window.Width()
	axis, scale, ok := f.axis(PricePane)
	last := c.data.Bar(n - 1).Close
	if !ok || w <= 0 || last < scale.Low || last > scale.High {
		return lastPriceFrame{}
	}
	y := scale.Y(last, axis.Top, axis.Bottom)
	if !chartcore.Finite(y) {
		return lastPriceFrame{}
	}
	ink := c.theme.Unchanged
	if n > 1 {
		prior := c.data.Bar(n - 2).Close
		if last > prior {
			ink = c.theme.Rising
		} else if last < prior {
			ink = c.theme.Falling
		}
	}
	return lastPriceFrame{y, lastPriceInk{w, ink}, c.rightBadge(w, axis, y, c.axisPriceLabel(scale, last), ink, c.theme.Background)}
}

func (c *Chart) makeLastPriceBadge() displayBadge {
	p := c.lastPrice.Get().value
	if p.paint.label == "" {
		return p
	}
	h := c.cursorValueBadge.Get()
	if h.paint.label != "" && h.y < p.y+p.paint.height && p.y < h.y+h.paint.height {
		return displayBadge{}
	}
	return p
}

type lastPriceGeom struct {
	y, width float64
}

func (c *Chart) lastPriceLayer(sc *core.Scope, id string) core.Node {
	const strip = 3.0
	geom := core.NewMemo(sc, func() lastPriceGeom {
		f := c.lastPrice.Get()
		return lastPriceGeom{f.y, f.ink.width}
	})
	ink := core.NewMemo(sc, func() lastPriceInk { return c.lastPrice.Get().ink })
	return core.Canvas{TestID: id,
		StyleFunc: func() core.Style {
			f := geom.Get()
			height := core.Points(0)
			y := f.y
			if f.width > 0 {
				height = strip
				y = newPixelAlign(c.pixelRatio(), 0).strokeY(f.y)
			}
			return core.Style{PointerEvents: core.PointerEventsNone, Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0),
				Width: core.Pt(core.Points(f.width)), Height: core.Pt(height),
				Transform: core.Transform{TranslateY: core.Points(y - strip/2)}}
		},
		Draw: func(d *core.Drawing, _ core.Size) {
			f := ink.Get()
			if f.width > 0 {
				d.SetLineWidth(float32(newPixelAlign(c.pixelRatio(), 0).width())).SetStrokeColor(f.color).SetLineDash(4, 3)
				line(d, 0, strip/2, f.width, strip/2)
			}
		},
	}
}
