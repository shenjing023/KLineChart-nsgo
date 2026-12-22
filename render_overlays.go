package klinechart

import (
	"math"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

type segment struct{ a, b PlotPoint }

// trimSegment clips before handing coordinates to float32 canvas commands.
func trimSegment(s segment, w, top, bottom float64) (segment, bool) {
	origin := s.a
	dx, dy := s.b.X-s.a.X, s.b.Y-s.a.Y
	t0, t1 := 0.0, 1.0
	for _, edge := range [][2]float64{{-dx, origin.X}, {dx, w - origin.X}, {-dy, origin.Y - top}, {dy, bottom - origin.Y}} {
		p, q := edge[0], edge[1]
		if p == 0 {
			if q < 0 {
				return segment{}, false
			}
			continue
		}
		t := q / p
		if p < 0 {
			t0 = max(t0, t)
		} else {
			t1 = min(t1, t)
		}
		if t1 < t0 {
			return segment{}, false
		}
	}
	point := func(t float64) PlotPoint {
		return PlotPoint{min(w, max(0, origin.X+t*dx)), min(bottom, max(top, origin.Y+t*dy))}
	}
	return segment{point(t0), point(t1)}, true
}

func (c *Chart) drawingSegment(f coordinateFrame, d Drawing) (segment, bool) {
	axis, scale, visible := f.axis(d.Start.Pane)
	if !visible || c.data.Len() == 0 || !chartcore.Finite(f.geometry.Width) ||
		!chartcore.Finite(axis.Top) || !chartcore.Finite(axis.Bottom) || axis.Top >= axis.Bottom {
		return segment{}, false
	}
	xAt := func(ts int64) (float64, bool) {
		i, loaded := c.data.Index(ts)
		if !loaded {
			return 0, false
		}
		x := f.geometry.Time.Center(i)
		return x, chartcore.Finite(x)
	}
	if d.Kind == VerticalLine {
		x, loaded := xAt(d.Start.Timestamp)
		if !loaded {
			return segment{}, false
		}
		// A vertical line needs only its time and the pane's bounds.
		return segment{PlotPoint{x, axis.Top}, PlotPoint{x, axis.Bottom}}, true
	}
	if !chartcore.Finite(scale.Low) || !chartcore.Finite(scale.High) || scale.Low >= scale.High {
		return segment{}, false
	}
	projectY := func(value float64) (float64, bool) {
		if !chartcore.Finite(value) {
			return 0, false
		}
		// A finite point far outside a valid scale may project to infinity.
		// Keep the bounded offscreen sentinel for clipping, but reject NaN.
		y := min(1e12, max(-1e12, scale.Y(value, axis.Top, axis.Bottom)))
		return y, chartcore.Finite(y)
	}
	if d.Kind == HorizontalLine {
		y, good := projectY(d.Start.Value)
		if !good {
			return segment{}, false
		}
		return segment{PlotPoint{0, y}, PlotPoint{f.geometry.Width, y}}, true
	}
	screen := func(p DataPoint) (PlotPoint, bool) {
		x, good := xAt(p.Timestamp)
		if !good {
			return PlotPoint{}, false
		}
		y, good := projectY(p.Value)
		return PlotPoint{x, y}, good
	}
	start, ok := screen(d.Start)
	if !ok || d.End == nil {
		return segment{}, false
	}
	end, ok := screen(*d.End)
	if !ok {
		return segment{}, false
	}
	return segment{start, end}, true
}

var retracementRatios = [...]float64{0, .236, .382, .5, .618, .786, 1}
var retracementLabels = [...]string{"0%", "23.6%", "38.2%", "50%", "61.8%", "78.6%", "100%"}

// Each tool supplies its visible segments to both paint and hit testing.
func drawingPieces(kind DrawingKind, s segment, w, top, bottom float64, visit func(segment, int)) {
	emit := func(x segment, label int) {
		if v, ok := trimSegment(x, w, top, bottom); ok {
			visit(v, label)
		}
	}
	a, b := s.a, s.b
	switch kind {
	case Rectangle:
		p, q := PlotPoint{a.X, b.Y}, PlotPoint{b.X, a.Y}
		for _, v := range []segment{{a, p}, {p, b}, {b, q}, {q, a}} {
			emit(v, -1)
		}
	case FibonacciRetracement:
		for i, r := range retracementRatios {
			y := a.Y + (b.Y-a.Y)*r
			emit(segment{PlotPoint{a.X, y}, PlotPoint{b.X, y}}, i)
		}
	case StraightLine, RayLine:
		dx, dy := b.X-a.X, b.Y-a.Y
		if dx == 0 && dy == 0 {
			return
		}
		lo, hi := math.Inf(-1), math.Inf(1)
		if kind == RayLine {
			lo = 0
		}
		limit := func(orig, delta, low, high float64) bool {
			if delta == 0 {
				return orig >= low && orig <= high
			}
			t1, t2 := (low-orig)/delta, (high-orig)/delta
			lo = max(lo, min(t1, t2))
			hi = min(hi, max(t1, t2))
			return lo <= hi
		}
		if limit(a.X, dx, 0, w) && limit(a.Y, dy, top, bottom) {
			emit(segment{PlotPoint{a.X + lo*dx, a.Y + lo*dy}, PlotPoint{a.X + hi*dx, a.Y + hi*dy}}, -1)
		}
	default:
		emit(s, -1)
	}
}

func distance(a, b PlotPoint) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }
func segmentDistance(p PlotPoint, s segment) float64 {
	dx, dy := s.b.X-s.a.X, s.b.Y-s.a.Y
	l := dx*dx + dy*dy
	if l == 0 {
		return distance(p, s.a)
	}
	t := max(0, min(1, ((p.X-s.a.X)*dx+(p.Y-s.a.Y)*dy)/l))
	return distance(p, PlotPoint{s.a.X + t*dx, s.a.Y + t*dy})
}

func (c *Chart) hitDrawing(p PlotPoint) (int, int) {
	if len(c.drawing.items) == 0 {
		return -1, 0
	}
	f := c.coordinateFrameFor(c.bounds)
	pane := PaneID(f.geometry.Pane(p.Y))
	if pane == "" || p.X < 0 || p.X >= f.geometry.Width {
		return -1, 0
	}
	axis, _, _ := f.axis(pane)
	for i := len(c.drawing.items) - 1; i >= 0; i-- {
		d := c.drawing.items[i]
		if d.Start.Pane != pane {
			continue
		}
		seg, ok := c.drawingSegment(f, d)
		if !ok {
			continue
		}
		if d.Kind.twoPoints() {
			visible := func(v PlotPoint) bool {
				return v.X >= 0 && v.X < f.geometry.Width && v.Y >= axis.Top && v.Y < axis.Bottom
			}
			if visible(seg.a) && distance(p, seg.a) <= 7 {
				return i, 1
			}
			if visible(seg.b) && distance(p, seg.b) <= 7 {
				return i, 2
			}
		}
		hit := false
		drawingPieces(d.Kind, seg, f.geometry.Width, axis.Top, axis.Bottom, func(piece segment, _ int) {
			if segmentDistance(p, piece) <= 6 {
				hit = true
			}
		})
		if hit {
			return i, 0
		}
	}
	return -1, 0
}

func (c *Chart) drawOverlays(d *core.Drawing, size core.Size) {
	if c.slide.Get() != nil {
		return
	}
	c.drawing.revision.Get()
	c.markers.revision.Get()
	hasDrawings := len(c.drawing.items) > 0 || c.drawing.start != nil
	hasMarkers := len(c.markers.items) > 0 && c.data.Len() > 0
	if !hasDrawings && !hasMarkers {
		return
	}
	c.revision.Get()
	f := c.coordinateFrameFor(size)
	if hasDrawings {
		c.paintDrawings(d, f)
	}
	if hasMarkers {
		c.appearance.Get()
		r := f.geometry.Time.Visible()
		if r.From < r.To {
			// Only subscribe to tailRevision when a visible marker sits on the latest bar,
			// keeping steady-state 10 Hz updates off the overlay canvas otherwise.
			if r.To == c.data.Len() {
				lastTS := c.data.Bar(c.data.Len() - 1).Timestamp
				if hasMarkerAt(c.markers.items, lastTS) {
					c.tailRevision.Get()
				}
			}
			c.paintMarkers(d, f)
		}
	}
}
func (c *Chart) paintDrawings(d *core.Drawing, f coordinateFrame) {
	s := &c.drawing
	draw := func(item Drawing, selected, draft bool) {
		axis, _, ok := f.axis(item.Start.Pane)
		if !ok {
			return
		}
		seg, ok := c.drawingSegment(f, item)
		if !ok {
			return
		}

		clip(d, 0, axis.Top, f.geometry.Width, axis.Bottom-axis.Top)
		d.SetStrokeColor(c.theme.Average[1]).SetLineWidth(1.5)
		if selected {
			d.SetStrokeColor(c.theme.Average[0]).SetLineWidth(2)
		}
		if draft {
			d.SetLineDash(5, 3)
		}
		drawingPieces(item.Kind, seg, f.geometry.Width, axis.Top, axis.Bottom, func(clipped segment, label int) {
			line(d, clipped.a.X, clipped.a.Y, clipped.b.X, clipped.b.Y)
			if label >= 0 && math.Abs(clipped.a.X-clipped.b.X) > 48 {
				d.SetFillColor(c.theme.Text).SetTextAlign(core.TextAlignStart).SetTextBaseline(core.BaselineMiddle)
				text(d, retracementLabels[label], min(clipped.a.X, clipped.b.X)+2, clipped.a.Y-7)
			}
		})
		d.SetLineDash()
		if selected && item.Kind.twoPoints() {
			d.SetFillColor(c.theme.Average[0])
			for _, p := range []PlotPoint{seg.a, seg.b} {
				if p.X >= 0 && p.X < f.geometry.Width && p.Y >= axis.Top && p.Y < axis.Bottom {
					fill(d, p.X-3, p.Y-3, 6, 6)
				}
			}
		}
		d.Restore()
	}
	for _, item := range s.items {
		draw(item, item.ID == s.selected, false)
	}
	if s.start != nil {
		if s.draft != nil {
			draw(Drawing{Kind: s.tool, Start: *s.start, End: s.draft}, true, true)
		} else if p, ok := c.screenAt(f, *s.start); ok {
			axis, _, visible := f.axis(s.start.Pane)
			if visible && p.X >= 0 && p.X < f.geometry.Width && p.Y >= axis.Top && p.Y < axis.Bottom {
				clip(d, 0, axis.Top, f.geometry.Width, axis.Bottom-axis.Top)
				d.SetFillColor(c.theme.Average[0])
				fill(d, p.X-3, p.Y-3, 6, 6)
				d.Restore()
			}
		}
	}
}
