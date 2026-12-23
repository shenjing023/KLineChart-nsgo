package klinechart

import (
	"fmt"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// MeasureStats holds computed statistics for a Price & Date Range Ruler selection.
type MeasureStats struct {
	Pane          PaneID
	Start, End    DataPoint
	PriceDelta    float64 // End.Value - Start.Value (signed)
	PercentChange float64 // (End.Value - Start.Value) / Start.Value * 100
	HasPercent    bool    // true only when Start.Value > 0
	Amplitude     float64 // (MaxHigh - MinLow) / MinLow * 100 on PricePane when MinLow > 0
	HasAmplitude  bool
	BarCount      int     // inclusive bar count: abs(endIdx - startIdx) + 1
	DurationMs    int64   // abs(End.Timestamp - Start.Timestamp)
	TotalVolume   float64 // sum of volume across [lo, hi]
}

type measureState struct {
	armed        bool
	dragging     bool
	pendingStart *DataPoint
	start        *DataPoint
	end          *DataPoint
	active       *core.Signal[bool]
	visible      *core.Signal[bool]
	historical   measureAggregate
	revision     *core.Signal[uint64]
}

func (c *Chart) touchMeasure() {
	c.measure.visible.Set(c.measure.start != nil)
	c.measure.revision.Update(func(n uint64) uint64 { return n + 1 })
	c.drawing.touch()
}

// BeginMeasure arms the transient price & date range ruler tool.
func (c *Chart) BeginMeasure() {
	c.CancelBoxZoom()
	if c.drawing.tool != "" || c.drawing.start != nil || c.drawing.draft != nil {
		c.drawing.tool, c.drawing.start, c.drawing.draft = "", nil, nil
	}
	c.magnetSnap = nil
	c.measure.historical = measureAggregate{}
	c.measure.armed = true
	c.measure.dragging = false
	c.measure.pendingStart = nil
	c.measure.start = nil
	c.measure.end = nil
	c.measure.active.Set(true)
	c.touchMeasure()
}

// CancelMeasure disarms measurement and clears any active or finalized ruler.
func (c *Chart) CancelMeasure() bool {
	m := &c.measure
	if !m.armed && !m.dragging && m.pendingStart == nil && m.start == nil && m.end == nil {
		return false
	}
	m.armed = false
	m.historical = measureAggregate{}
	m.dragging = false
	m.pendingStart = nil
	m.start = nil
	m.end = nil
	m.active.Set(false)
	c.magnetSnap = nil
	c.touchMeasure()
	return true
}

// MeasureActive reports whether the range ruler tool is armed or dragging.
func (c *Chart) MeasureActive() bool {
	return c.measure.active.Get()
}

// MeasureResult reactively returns the current measurement statistics, if any.
func (c *Chart) MeasureResult() (MeasureStats, bool) {
	c.measure.revision.Get()
	c.dataRevision.Get()
	return c.computeMeasureStats(true)
}

func (c *Chart) computeMeasureStats(cacheHistory bool) (MeasureStats, bool) {
	m := &c.measure
	if m.start == nil || m.end == nil || c.data.Len() == 0 {
		return MeasureStats{}, false
	}
	i1, ok1 := c.data.Index(m.start.Timestamp)
	i2, ok2 := c.data.Index(m.end.Timestamp)
	if !ok1 || !ok2 {
		return MeasureStats{}, false
	}
	lo, hi := min(i1, i2), max(i1, i2)
	delta := m.end.Value - m.start.Value
	stats := MeasureStats{
		Pane:       m.start.Pane,
		Start:      *m.start,
		End:        *m.end,
		PriceDelta: delta,
		BarCount:   hi - lo + 1,
		DurationMs: absInt64(m.end.Timestamp - m.start.Timestamp),
	}
	if m.start.Value > 0 && chartcore.Finite(delta) {
		pct := (delta / m.start.Value) * 100
		if chartcore.Finite(pct) {
			stats.PercentChange = pct
			stats.HasPercent = true
		}
	}
	// Only the store tail is mutable. Cache the immutable portion by endpoint
	// timestamps so a large finalized ruler can repaint in O(1) at 10 Hz.
	historyEnd := min(hi, c.data.Len()-2)
	var values measureAggregate
	if lo <= historyEnd {
		from, to := c.data.Bar(lo).Timestamp, c.data.Bar(historyEnd).Timestamp
		cache := &m.historical
		if cache.valid && cache.from == from && cache.to == to {
			values = *cache
		} else {
			first := lo
			if historyEnd > lo && cache.valid && cache.from == from && cache.to == c.data.Bar(historyEnd-1).Timestamp {
				values, first = *cache, historyEnd
			}
			for i := first; i <= historyEnd; i++ {
				values.add(c.data.Bar(i))
			}
			values.from, values.to = from, to
			if cacheHistory {
				*cache = values
			}
		}
	}
	if hi > historyEnd {
		values.add(c.data.Bar(hi))
	}
	stats.TotalVolume = values.volume
	minLow, maxHigh := values.minLow, values.maxHigh
	if m.start.Pane == PricePane && chartcore.Finite(minLow) && chartcore.Finite(maxHigh) && minLow > 0 {
		amp := ((maxHigh - minLow) / minLow) * 100
		if chartcore.Finite(amp) {
			stats.Amplitude = amp
			stats.HasAmplitude = true
		}
	}
	return stats, true
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

type measureAggregate struct {
	from, to                int64
	minLow, maxHigh, volume float64
	valid                   bool
}

func (a *measureAggregate) add(b Bar) {
	if !a.valid {
		a.minLow, a.maxHigh = b.Low, b.High
		a.valid = true
	} else {
		a.minLow, a.maxHigh = min(a.minLow, b.Low), max(a.maxHigh, b.High)
	}
	if chartcore.Finite(b.Volume) && b.Volume > 0 {
		a.volume += b.Volume
	}
}

func (c *Chart) measureLayer(id string, absolute, canvasSize core.Style) core.Node {
	return core.Dynamic(func(_ *core.Scope) core.Node {
		if !c.measure.visible.Get() {
			return nil
		}
		return core.View{PointerEvents: core.PointerEventsNone, Style: absolute, Children: []core.Node{
			core.Canvas{Style: canvasSize, TestID: id, Draw: c.drawMeasure},
		}}
	})
}

func (c *Chart) drawMeasure(d *core.Drawing, size core.Size) {
	if c.slide.Get() != nil {
		return // During retained panning the slab draws the ruler with the chart.
	}
	c.measure.revision.Get()
	if c.measure.start == nil {
		return
	}
	c.revision.Get()
	if c.measure.end != nil && c.data.Len() > 0 {
		tail := c.data.Bar(c.data.Len() - 1).Timestamp
		if c.measure.start.Timestamp == tail || c.measure.end.Timestamp == tail {
			c.tailRevision.Get()
		}
	}
	c.paintMeasure(d, c.coordinateFrameFor(size), true)
}

func (c *Chart) previewMeasure(p PlotPoint) bool {
	m := &c.measure
	if !m.armed {
		return false
	}
	f := c.coordinateFrameFor(c.bounds)
	next, snapped, ok := c.snapDataAt(f, p)
	if ok && snapped && (m.start == nil || next.Pane == m.start.Pane) {
		c.setMagnetSnap(&next)
	} else {
		c.clearMagnetSnap()
	}
	if m.start == nil {
		return true
	}
	if !ok || next.Pane != m.start.Pane {
		return true
	}
	if m.end == nil || *m.end != next {
		v := next
		m.end = &v
		c.touchMeasure()
	}
	return true
}

func (c *Chart) prepareMeasureDrag(p PlotPoint) bool {
	m := &c.measure
	m.pendingStart = nil
	// When 1st point is already placed, allow normal chart panning to find 2nd point.
	if !m.armed || m.start != nil {
		return false
	}
	anchor, _, ok := c.snapDataAt(c.coordinateFrameFor(c.bounds), p)
	if !ok {
		return false
	}
	m.pendingStart = &anchor
	return true
}

func (c *Chart) dragMeasure(e core.PanEvent) bool {
	m := &c.measure
	if !m.armed || (m.pendingStart == nil && !m.dragging) {
		return false
	}
	p := plotPoint(e.Position)
	switch e.Phase {
	case core.GestureBegan:
		if m.pendingStart == nil {
			startPt := PlotPoint{p.X - float64(e.Translation.X), p.Y - float64(e.Translation.Y)}
			if !c.prepareMeasureDrag(startPt) {
				return false
			}
		}
		m.dragging = true
		m.start = m.pendingStart
		m.pendingStart = nil
	case core.GestureCancelled:
		m.dragging = false
		m.pendingStart = nil
		m.start = nil
		m.end = nil
		c.magnetSnap = nil
		c.touchMeasure()
		return true
	}
	if !m.dragging || m.start == nil {
		return false
	}
	f := c.coordinateFrameFor(c.bounds)
	axis, _, ok := f.axis(m.start.Pane)
	if ok {
		clamped := PlotPoint{p.X, min(axis.Bottom-1e-6, max(axis.Top, p.Y))}
		if next, snapped, ok := c.snapDataAt(f, clamped); ok && next.Pane == m.start.Pane {
			v := next
			m.end = &v
			if e.Phase != core.GestureEnded {
				if snapped {
					c.setMagnetSnap(&v)
				} else {
					c.clearMagnetSnap()
				}
			}
		}
	}
	if e.Phase == core.GestureEnded {
		m.dragging = false
		m.armed = false
		m.active.Set(false)
		c.magnetSnap = nil
	}
	c.touchMeasure()
	return true
}

func (c *Chart) pressMeasure(p PlotPoint) bool {
	m := &c.measure
	m.pendingStart = nil
	if !m.armed {
		return false
	}
	anchor, _, ok := c.snapDataAt(c.coordinateFrameFor(c.bounds), p)
	if !ok {
		return true
	}
	if m.start == nil {
		m.start = &anchor
		m.end = nil
		c.touchMeasure()
		return true
	}
	if anchor.Pane != m.start.Pane {
		return true
	}
	m.end = &anchor
	m.armed = false
	m.active.Set(false)
	c.magnetSnap = nil
	c.touchMeasure()
	return true
}

func formatMeasureDuration(ms int64) string {
	if ms < 0 {
		ms = -ms
	}
	d := time.Duration(ms) * time.Millisecond
	if d < 24*time.Hour {
		hours := int(d / time.Hour)
		mins := int((d % time.Hour) / time.Minute)
		if hours > 0 {
			return fmt.Sprintf("%dh %dm", hours, mins)
		}
		return fmt.Sprintf("%dm", mins)
	}
	days := int(d / (24 * time.Hour))
	hours := int((d % (24 * time.Hour)) / time.Hour)
	if hours > 0 {
		return fmt.Sprintf("%dd %dh", days, hours)
	}
	return fmt.Sprintf("%dd", days)
}

func (c *Chart) paintMeasure(d *core.Drawing, f coordinateFrame, cacheHistory bool) {
	m := &c.measure
	if m.start == nil {
		return
	}
	axis, _, visible := f.axis(m.start.Pane)
	if !visible || f.geometry.Width <= 0 || axis.Bottom <= axis.Top {
		return
	}
	p1, ok1 := c.screenAt(f, *m.start)
	if !ok1 {
		return
	}
	clip(d, 0, axis.Top, f.geometry.Width, axis.Bottom-axis.Top)
	defer d.Restore()

	if m.end == nil {
		if p1.X >= 0 && p1.X < f.geometry.Width && p1.Y >= axis.Top && p1.Y < axis.Bottom {
			d.SetFillColor(c.theme.Average[0])
			fill(d, p1.X-3, p1.Y-3, 6, 6)
		}
		return
	}
	p2, ok2 := c.screenAt(f, *m.end)
	if !ok2 {
		return
	}
	stats, ok := c.computeMeasureStats(cacheHistory)
	if !ok {
		return
	}

	accent := c.theme.Rising
	if stats.PriceDelta < 0 {
		accent = c.theme.Falling
	}

	// Clamp selection box to visible pane bounds before drawing.
	left := max(0, min(p1.X, p2.X))
	right := min(f.geometry.Width, max(p1.X, p2.X))
	top := max(axis.Top, min(p1.Y, p2.Y))
	bottom := min(axis.Bottom, max(p1.Y, p2.Y))

	if right > left && bottom > top {
		d.SetAlpha(0.14).SetFillColor(accent)
		fill(d, left, top, right-left, bottom-top)
		d.SetAlpha(1).SetStrokeColor(accent).SetLineWidth(1)
		d.BeginPath()
		d.Rect(float32(left), float32(top), float32(right-left), float32(bottom-top))
		d.Stroke()

		// Dashed center crosshair guides inside the measured region.
		midX := (left + right) / 2
		midY := (top + bottom) / 2
		d.SetStrokeColor(accent).SetLineWidth(1).SetLineDash(4, 3)
		line(d, left, midY, right, midY)
		line(d, midX, top, midX, bottom)
		d.SetLineDash()
	}

	// Build multi-line stats card text.
	sign := "+"
	if stats.PriceDelta < 0 {
		sign = ""
	}
	var line1 string
	if stats.HasPercent {
		line1 = fmt.Sprintf("%s%s (%s%.2f%%)", sign, c.price(stats.PriceDelta), sign, stats.PercentChange)
	} else {
		line1 = fmt.Sprintf("%s%s (—)", sign, c.price(stats.PriceDelta))
	}
	line2 := fmt.Sprintf("%d bars · %s", stats.BarCount, formatMeasureDuration(stats.DurationMs))
	var line3 string
	if stats.HasAmplitude {
		line3 = fmt.Sprintf("Amp %.2f%% · Vol %s", stats.Amplitude, briefVolume(stats.TotalVolume))
	} else {
		line3 = fmt.Sprintf("Vol %s", briefVolume(stats.TotalVolume))
	}
	lines := [3]string{line1, line2, line3}

	maxTextW := 0.0
	for _, s := range lines {
		w := float64(d.MeasureText(s, smallFont))
		if w <= 0 {
			w = float64(len(s)) * 6.5
		}
		if w > maxTextW {
			maxTextW = w
		}
	}
	const padX, padY, rowH = 8.0, 5.0, 14.0
	cardW := min(f.geometry.Width-8, maxTextW+padX*2)
	cardH := min(axis.Bottom-axis.Top-8, rowH*float64(len(lines))+padY*2)
	if cardW < 24 || cardH < 16 {
		return
	}

	// Anchor card near the end point, clamped strictly inside the pane safe area.
	cardX := (left + right - cardW) / 2
	cardX = max(4, min(f.geometry.Width-cardW-4, cardX))
	var cardY float64
	if stats.PriceDelta >= 0 {
		cardY = top - cardH - 6
		if cardY < axis.Top+4 {
			cardY = bottom + 6
		}
	} else {
		cardY = bottom + 6
		if cardY+cardH > axis.Bottom-4 {
			cardY = top - cardH - 6
		}
	}
	cardY = max(axis.Top+4, min(axis.Bottom-cardH-4, cardY))

	d.SetFillColor(c.theme.Tooltip)
	fill(d, cardX, cardY, cardW, cardH)
	d.SetStrokeColor(accent).SetLineWidth(1).BeginPath()
	d.Rect(float32(cardX), float32(cardY), float32(cardW), float32(cardH))
	d.Stroke()

	d.SetTextAlign(core.TextAlignStart).SetTextBaseline(core.BaselineMiddle)
	for i, s := range lines {
		ty := cardY + padY + rowH*float64(i) + rowH/2
		if ty > cardY+cardH-2 {
			break
		}
		if i == 0 {
			d.SetFillColor(accent)
		} else {
			d.SetFillColor(c.theme.Text)
		}
		text(d, s, cardX+padX, ty)
	}
}
