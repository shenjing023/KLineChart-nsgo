package klinechart

import (
	"math"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

var smallFont = core.Font{Size: 11, Weight: 400}

func line(d *core.Drawing, x0, y0, x1, y1 float64) {
	d.BeginPath().MoveTo(float32(x0), float32(y0)).LineTo(float32(x1), float32(y1)).Stroke()
}
func fill(d *core.Drawing, x, y, w, h float64) {
	d.FillRect(float32(x), float32(y), float32(w), float32(h))
}
func clip(d *core.Drawing, x, y, w, h float64) {
	d.Save().BeginPath().Rect(float32(x), float32(y), float32(w), float32(h)).Clip()
}
func text(d *core.Drawing, s string, x, y float64) { d.FillText(s, float32(x), float32(y), smallFont) }

func (c *Chart) price(p float64) string {
	if math.Abs(p) >= 1e8 || (p != 0 && math.Abs(p) < 1e-6) {
		return strconv.FormatFloat(p, 'g', 4, 64)
	}
	return strconv.FormatFloat(p, 'f', c.precision, 64)
}
func briefVolume(v float64) string {
	abs := math.Abs(v)
	for _, unit := range [...]struct {
		value  float64
		suffix string
	}{{1e12, "T"}, {1e9, "B"}, {1e6, "M"}, {1e3, "K"}} {
		if abs >= unit.value && abs < 1e15 {
			return strconv.FormatFloat(v/unit.value, 'f', 1, 64) + unit.suffix
		}
	}
	return strconv.FormatFloat(v, 'g', 4, 64)
}
func (c *Chart) date(ts int64, f string) string {
	return time.UnixMilli(ts).In(c.options.Timezone).Format(f)
}

type candlePaint uint8

const (
	rising candlePaint = iota
	falling
	unchanged
)

func paintFor(b Bar) candlePaint {
	switch {
	case b.Close > b.Open:
		return rising
	case b.Close < b.Open:
		return falling
	default:
		return unchanged
	}
}

var averageLabels = [...]string{"MA5", "MA10", "MA20"}

func (c *Chart) drawPlot(d *core.Drawing, size core.Size) {
	c.plotRevision.Get()
	c.recordBase(d, size, true, c.slide.Get())
}

// recordPlot records a single complete plot. It is also useful when
// comparing frame command counts without a native node tree.
func (c *Chart) recordPlot(d *core.Drawing, size core.Size) {
	c.recordBase(d, size, false, nil)
	if len(c.markers.items) > 0 {
		g := c.geometry(size)
		p, vol, scales := c.paneScales(g, g.Time.Visible())
		c.paintMarkers(d, coordinateFrame{g, p, vol, scales})
	}
	if c.tooltipModeValue() == TooltipFixed {
		g := c.geometry(size)
		if p := c.makeFixedTooltip(g); p.height > 0 {
			d.Save().Translate(0, float32(fixedTooltipY))
			c.drawFixedTooltip(d, p)
			d.Restore()
		}
	}
	if c.paneLegendsVisible() {
		g := c.geometry(size)
		for slot := 0; slot < len(g.Extra)+2; slot++ {
			m := c.makeLegend(slot, g)
			if m.paint.height > 0 {
				d.Save().Translate(0, float32(m.y))
				drawLegend(d, m.paint)
				d.Restore()
			}
		}
	}
}

func (c *Chart) recordBase(d *core.Drawing, size core.Size, separateTail bool, tile *panSlab) {
	g := c.geometry(size)
	r := g.Time.Visible()
	var p chartcore.PriceScale
	var vol float64
	var scales map[PaneID]chartcore.PriceScale
	if r.To > r.From {
		if tile == nil {
			if separateTail && size == c.bounds {
				f := c.baseDisplay.Get()
				p, vol, scales = f.price, f.volume, f.scales
			} else {
				p, vol, scales = c.paneScales(g, r)
			}
		} else {
			p, vol, scales = tile.price, tile.volume, tile.panes
		}
	}
	c.recordBaseFrame(d, size, g, r, p, vol, scales, separateTail, tile)
}

func (c *Chart) recordBaseFrame(d *core.Drawing, size core.Size, g chartcore.Geometry, r Range, p chartcore.PriceScale, vol float64, scales map[PaneID]chartcore.PriceScale, separateTail bool, tile *panSlab) {
	w, h := float64(size.Width), float64(size.Height)
	t := c.theme
	d.SetFillColor(t.Background)
	fill(d, 0, 0, w, h)
	if g.Width <= 0 {
		return
	}
	d.SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignStart).SetFillColor(t.Text)
	if (!c.paneLegendsVisible() && c.tooltipModeValue() != TooltipFixed) || r.To == r.From {
		d.FillText("OHLC  /  VOL", 10, 13, core.Font{Size: 12, Weight: 600})
	}
	if r.To == r.From {
		d.SetTextAlign(core.TextAlignCenter).SetFillColor(t.Muted)
		text(d, "No data", w/2, h/2)
		return
	}
	c.drawAxes(d, g, p, vol, scales)
	if !c.paneLegendsVisible() {
		c.drawPaneLabels(d, g)
	}
	if tile == nil {
		c.drawTimeAxis(d, g, g.Bottom(), r)
		priceR := r
		priceClipW := g.Width
		if separateTail {
			if tail, ok := c.tailRegion(g); ok {
				r.To--
				if c.priceStyle == PriceArea {
					priceClipW = tail.left
				} else {
					priceR = r
				}
			}
		}
		c.recordPriceAndVolumeClipped(d, g, priceR, r, priceClipW, p, vol, scales)
	}
	if !c.paneLegendsVisible() && !c.hideDefaultAverages && g.Width >= 166 {
		d.SetTextAlign(core.TextAlignStart)
		for j, label := range averageLabels {
			d.SetFillColor(t.Average[j])
			text(d, label, 10+48*float64(j), 29)
		}
	}
}
func (c *Chart) recordPriceAndVolume(d *core.Drawing, g chartcore.Geometry, r Range, p chartcore.PriceScale, vol float64, scales map[PaneID]chartcore.PriceScale) {
	c.recordPriceAndVolumeClipped(d, g, r, r, g.Width, p, vol, scales)
}
func (c *Chart) recordPriceAndVolumeClipped(d *core.Drawing, g chartcore.Geometry, priceR, r Range, priceClipW float64, p chartcore.PriceScale, vol float64, scales map[PaneID]chartcore.PriceScale) {
	t := c.theme
	body := candleWidth(g.Time.Space())
	py := func(value float64) float64 { return p.Y(value, g.PriceTop, g.PriceBottom) }
	colors := [...]core.Color{t.Rising, t.Falling, t.Unchanged}

	if g.PriceBottom > g.PriceTop {
		if priceClipW > 0 {
			clip(d, 0, g.PriceTop, priceClipW, g.PriceBottom-g.PriceTop)
			if c.priceStyle == "" || c.priceStyle == PriceCandles {
				recordCandles(d, &c.data, g.Time, priceR, body, py, colors)
			} else {
				c.recordStyledPrice(d, g, priceR, body, py, colors, 0, false)
			}
			d.Restore()
		}
		if !c.hideDefaultAverages || c.averagePriceLineVisible {
			clip(d, 0, g.PriceTop, g.Width, g.PriceBottom-g.PriceTop)
			if !c.hideDefaultAverages {
				for k := range chartcore.AveragePeriods() {
					d.SetStrokeColor(t.Average[k]).SetLineWidth(1.3).BeginPath()
					started := false
					for i := r.From; i < r.To; i++ {
						a := c.data.Average(i)[k]
						if math.IsNaN(a) {
							started = false
							continue
						}
						x, y := float32(g.Time.Center(i)), float32(py(a))
						if started {
							d.LineTo(x, y)
						} else {
							d.MoveTo(x, y)
							started = true
						}
					}
					d.Stroke()
				}
			}
			if c.averagePriceLineVisible {
				c.vwap.ensure(&c.data, c.options.Timezone)
				d.SetStrokeColor(t.Average[0]).SetLineWidth(1.3).SetLineDash(5, 3).BeginPath()
				started := false
				for i := r.From; i < r.To; i++ {
					v, ok := c.vwap.value(i)
					if !ok {
						started = false
						continue
					}
					x, y := float32(g.Time.Center(i)), float32(py(v))
					if started {
						d.LineTo(x, y)
					} else {
						d.MoveTo(x, y)
						started = true
					}
				}
				d.Stroke().SetLineDash()
			}
			d.Restore()
		}
	}

	if vol > 0 && g.VolumeBottom > g.VolumeTop {
		clip(d, 0, g.VolumeTop, g.Width, g.VolumeBottom-g.VolumeTop)
		if c.volumeStyleFn == nil {
			recordVolume(d, &c.data, g, r, body, volumeScale(vol, scales), colors)
		} else {
			recordStyledVolume(d, &c.data, g, r, body, volumeScale(vol, scales), colors, c.volumeStyleFn)
		}
		d.Restore()
	}
	c.drawIndicators(d, g, r, p, vol, scales)
}

// Candle columns cannot overlap because each body is narrower than its
// spacing. Grouping by paint cuts native paint calls without changing which
// bars the frame renders. Keep wick and body fills separate so translucent
// user themes retain their original compositing where the two overlap.
func recordCandles(d *core.Drawing, bars *chartcore.Store, projection chartcore.Projection, r Range, body float64, py func(float64) float64, colors [3]core.Color) {
	for slot, color := range colors {
		d.SetFillColor(color).BeginPath()
		for i := r.From; i < r.To; i++ {
			b := bars.Bar(i)
			if paintFor(b) != candlePaint(slot) || b.High == b.Low {
				continue
			}
			x := projection.Center(i)
			high, low := py(b.High), py(b.Low)
			d.Rect(float32(x-.5), float32(high), 1, float32(low-high))
		}
		d.Fill().BeginPath()
		for i := r.From; i < r.To; i++ {
			b := bars.Bar(i)
			if paintFor(b) != candlePaint(slot) {
				continue
			}
			x := projection.Center(i)
			yo, yc := py(b.Open), py(b.Close)
			d.Rect(float32(x-body/2), float32(min(yo, yc)), float32(body), float32(max(1, math.Abs(yc-yo))))
		}
		d.Fill()
	}
}

func recordVolume(d *core.Drawing, bars *chartcore.Store, g chartcore.Geometry, r Range, body float64, volume chartcore.PriceScale, colors [3]core.Color) {
	d.SetAlpha(.68)
	bottom := volume.Y(0, g.VolumeTop, g.VolumeBottom)
	for slot, color := range colors {
		d.SetFillColor(color).BeginPath()
		for i := r.From; i < r.To; i++ {
			b := bars.Bar(i)
			if paintFor(b) != candlePaint(slot) || b.Volume == 0 {
				continue
			}
			y := volume.Y(b.Volume, g.VolumeTop, g.VolumeBottom)
			d.Rect(float32(g.Time.Center(i)-body/2), float32(y), float32(body), float32(max(0, bottom-y)))
		}
		d.Fill()
	}
}

func candleWidth(space float64) float64 { return min(18, space*.69) }

type tailRegion struct{ left, width float64 }

func tailRegionFor(g chartcore.Geometry, count int) (tailRegion, bool) {
	r := g.Time.Visible()
	if g.Width <= 0 || r.From == r.To || r.To != count {
		return tailRegion{}, false
	}
	last := g.Time.Center(count - 1)
	half := max(.5, candleWidth(g.Time.Space())/2)
	start := last - half
	if count-2 >= r.From {
		start = min(start, g.Time.Center(count-2))
	}
	left := max(0, math.Floor(start-2))
	right := min(g.Width, math.Ceil(last+half+2))
	if right <= left {
		return tailRegion{}, false
	}
	return tailRegion{left, right - left}, true
}

func (c *Chart) tailRegion(g chartcore.Geometry) (tailRegion, bool) {
	return tailRegionFor(g, c.data.Len())
}

func (c *Chart) drawTail(d *core.Drawing, size core.Size) {
	if c.slide.Get() != nil {
		return
	}
	c.revision.Get()
	c.tailRevision.Get()
	f := c.displayFrame()
	g := f.geometry
	tile, ok := c.tailRegion(g)
	if !ok || size.Width <= 0 {
		return
	}

	r := g.Time.Visible()
	last := r.To - 1
	limits, volume, scales := f.price, f.volume, f.scales
	py := func(value float64) float64 { return limits.Y(value, g.PriceTop, g.PriceBottom) }
	colors := [3]core.Color{c.theme.Rising, c.theme.Falling, c.theme.Unchanged}
	body := candleWidth(g.Time.Space())
	localX := g.Time.Center(last) - tile.left
	b := c.data.Bar(last)
	ink := colors[paintFor(b)]

	if g.PriceBottom > g.PriceTop {
		clip(d, 0, g.PriceTop, tile.width, g.PriceBottom-g.PriceTop)
		if c.priceStyle == "" || c.priceStyle == PriceCandles {
			d.SetFillColor(ink)
			if high, low := py(b.High), py(b.Low); low > high {
				fill(d, localX-.5, high, 1, low-high)
			}
			yo, yc := py(b.Open), py(b.Close)
			fill(d, localX-body/2, min(yo, yc), body, max(1, math.Abs(yc-yo)))
		} else if c.priceStyle == PriceArea {
			areaFrom := max(r.From, min(last-1, int(math.Floor(g.Time.U(tile.left)))))
			c.recordStyledPrice(d, g, Range{From: areaFrom, To: last + 1}, body, py, colors, tile.left, areaFrom > r.From)
		} else {
			c.recordStyledPrice(d, g, Range{From: last, To: last + 1}, body, py, colors, tile.left, last > r.From)
		}
		if !c.hideDefaultAverages && last > r.From {
			prev, current := c.data.Average(last-1), c.data.Average(last)
			for k, value := range current {
				if math.IsNaN(value) || math.IsNaN(prev[k]) {
					continue
				}
				d.SetStrokeColor(c.theme.Average[k]).SetLineWidth(1.3)
				line(d, g.Time.Center(last-1)-tile.left, py(prev[k]), localX, py(value))
			}
		}
		if c.averagePriceLineVisible && last > r.From {
			c.vwap.ensure(&c.data, c.options.Timezone)
			if prev, ok1 := c.vwap.value(last - 1); ok1 {
				if cur, ok2 := c.vwap.value(last); ok2 {
					d.SetStrokeColor(c.theme.Average[0]).SetLineWidth(1.3).SetLineDash(5, 3)
					line(d, g.Time.Center(last-1)-tile.left, py(prev), localX, py(cur))
					d.SetLineDash()
				}
			}
		}
		d.Restore()
	}
	if volume > 0 && b.Volume > 0 && g.VolumeBottom > g.VolumeTop {
		clip(d, 0, g.VolumeTop, tile.width, g.VolumeBottom-g.VolumeTop)
		scale := volumeScale(volume, scales)
		y := scale.Y(b.Volume, g.VolumeTop, g.VolumeBottom)
		bottom := scale.Y(0, g.VolumeTop, g.VolumeBottom)
		if c.volumeStyleFn == nil {
			d.SetAlpha(.68).SetFillColor(ink)
			fill(d, localX-body/2, y, body, bottom-y)
		} else {
			drawTailVolume(d, &c.data, last, localX, body, y, bottom, ink, c.volumeStyleFn)
		}
		d.Restore()
	}
	c.drawTailIndicators(d, g, r, tile, limits, volume, scales)
}

func (c *Chart) drawAxes(d *core.Drawing, g chartcore.Geometry, p chartcore.PriceScale, volume float64, scales map[PaneID]chartcore.PriceScale) {
	d.SetStrokeColor(c.theme.Grid).SetLineWidth(1).SetTextAlign(core.TextAlignStart).SetFillColor(c.theme.Muted)
	if g.PriceBottom > g.PriceTop {
		n := min(5, max(2, int((g.PriceBottom-g.PriceTop)/20)))
		values, count := chartcore.PriceTicks(p, n, math.Pow10(-c.precision))
		lastLabel := ""
		for _, value := range values[:count] {
			if label := c.axisPriceLabel(p, value); label != lastLabel {
				y := p.Y(value, g.PriceTop, g.PriceBottom)
				line(d, 0, y, g.Width, y)
				text(d, label, g.Width+5, y)
				lastLabel = label
			}
		}
	}
	line(d, g.Width, g.Top(), g.Width, g.Bottom())
	if g.VolumeBottom > g.VolumeTop {
		line(d, 0, g.VolumeTop, g.Width, g.VolumeTop)
		line(d, 0, g.VolumeBottom, g.Width, g.VolumeBottom)
		vs := volumeScale(volume, scales)
		text(d, briefVolume(vs.High), g.Width+5, g.VolumeTop+8)
		if vs.Low != 0 {
			text(d, briefVolume(vs.Low), g.Width+5, g.VolumeBottom-7)
		}
	}
	for _, pane := range g.Extra {
		scale := scaleForPane(PaneID(pane.ID), p, volume, scales)
		line(d, 0, pane.Top, g.Width, pane.Top)
		line(d, 0, pane.Bottom, g.Width, pane.Bottom)
		if scale.Low < 0 && scale.High > 0 {
			y := scale.Y(0, pane.Top, pane.Bottom)
			line(d, 0, y, g.Width, y)
		}
		text(d, shortNumber(scale.High), g.Width+5, pane.Top+8)
		text(d, shortNumber(scale.Low), g.Width+5, pane.Bottom-7)
	}

}

func (c *Chart) drawTimeAxis(d *core.Drawing, g chartcore.Geometry, y float64, r Range) {
	d.SetTextBaseline(core.BaselineMiddle).SetStrokeColor(c.theme.Grid).SetLineWidth(1).SetFillColor(c.theme.Muted)

	count := r.To - r.From
	n := min(count, min(8, int(g.Width/86)))
	if n == 0 {
		return
	}
	f := "01-02"
	if count > 1 && float64(c.data.Bar(r.To-1).Timestamp)-float64(c.data.Bar(r.From).Timestamp) < float64((48*time.Hour).Milliseconds()) {
		f = "01-02 15:04"
	}
	d.SetTextAlign(core.TextAlignCenter)
	for k := range n {
		i := r.From + count*(2*k+1)/(2*n)
		x := g.Time.Center(i)
		if x < 0 || x >= g.Width {
			continue
		}
		line(d, x, y, x, y+4)
		text(d, c.date(c.data.Bar(i).Timestamp, f), min(g.Width-36, max(36, x)), y+14)
	}
}
