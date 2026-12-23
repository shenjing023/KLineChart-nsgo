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

// clipPolygonToRect clips a convex or simple polygon against [0, w] x [top, bottom]
// using Sutherland-Hodgman entirely on fixed-size stack buffers (zero heap allocation).
func clipPolygonToRect(in [4]PlotPoint, w, top, bottom float64) ([12]PlotPoint, int) {
	var bufA, bufB [12]PlotPoint
	n := 4
	copy(bufA[:4], in[:])

	clipEdge := func(src *[12]PlotPoint, count int, dst *[12]PlotPoint, inside func(PlotPoint) bool, intersect func(a, b PlotPoint) PlotPoint) int {
		if count == 0 {
			return 0
		}
		out := 0
		prev := src[count-1]
		prevIn := inside(prev)
		for i := 0; i < count; i++ {
			cur := src[i]
			curIn := inside(cur)
			if curIn {
				if !prevIn && out < len(dst) {
					dst[out] = intersect(prev, cur)
					out++
				}
				if out < len(dst) {
					dst[out] = cur
					out++
				}
			} else if prevIn && out < len(dst) {
				dst[out] = intersect(prev, cur)
				out++
			}
			prev, prevIn = cur, curIn
		}
		return out
	}

	intersectX := func(x float64) func(a, b PlotPoint) PlotPoint {
		return func(a, b PlotPoint) PlotPoint {
			dx := b.X - a.X
			if dx == 0 {
				return PlotPoint{x, a.Y}
			}
			t := (x - a.X) / dx
			return PlotPoint{x, a.Y + t*(b.Y-a.Y)}
		}
	}
	intersectY := func(y float64) func(a, b PlotPoint) PlotPoint {
		return func(a, b PlotPoint) PlotPoint {
			dy := b.Y - a.Y
			if dy == 0 {
				return PlotPoint{a.X, y}
			}
			t := (y - a.Y) / dy
			return PlotPoint{a.X + t*(b.X-a.X), y}
		}
	}

	n = clipEdge(&bufA, n, &bufB, func(p PlotPoint) bool { return p.X >= 0 }, intersectX(0))
	n = clipEdge(&bufB, n, &bufA, func(p PlotPoint) bool { return p.X <= w }, intersectX(w))
	n = clipEdge(&bufA, n, &bufB, func(p PlotPoint) bool { return p.Y >= top }, intersectY(top))
	n = clipEdge(&bufB, n, &bufA, func(p PlotPoint) bool { return p.Y <= bottom }, intersectY(bottom))
	for i := 0; i < n; i++ {
		bufA[i].X = min(w, max(0, bufA[i].X))
		bufA[i].Y = min(bottom, max(top, bufA[i].Y))
	}
	return bufA, n
}

func projectClampedY(scale chartcore.PriceScale, value, top, bottom float64) (float64, bool) {
	if !chartcore.Finite(value) {
		return 0, false
	}
	// A finite point far outside a valid scale may project to infinity.
	// Keep the bounded offscreen sentinel for clipping, but reject NaN.
	y := min(1e12, max(-1e12, scale.Y(value, top, bottom)))
	return y, chartcore.Finite(y)
}

func fibLevelValue(v0, v1, r float64, logScale bool) float64 {
	if logScale && v0 > 0 && v1 > 0 {
		l0, l1 := math.Log10(v0), math.Log10(v1)
		return math.Pow(10, l0+(l1-l0)*r)
	}
	return v0 + (v1-v0)*r
}

func estimateTextWidth(s string) float64 {
	w := 0.0
	for _, r := range s {
		if r < 128 {
			w += 6.5
		} else {
			w += 11.5
		}
	}
	return w
}

func drawingFillAlpha(s *DrawingStyle, fallback float64) float64 {
	if s != nil && s.FillAlpha > 0 {
		return s.FillAlpha
	}
	return fallback
}

type channelGeom struct {
	a, b   PlotPoint
	c, d   PlotPoint
	m1, m2 PlotPoint
	third  PlotPoint
}

func (c *Chart) drawingChannel(f coordinateFrame, d Drawing) (channelGeom, bool) {
	if d.Kind != ParallelChannel || d.End == nil || d.Third == nil {
		return channelGeom{}, false
	}
	axis, scale, visible := f.axis(d.Start.Pane)
	if !visible || c.data.Len() == 0 || !chartcore.Finite(f.geometry.Width) ||
		!chartcore.Finite(axis.Top) || !chartcore.Finite(axis.Bottom) || axis.Top >= axis.Bottom ||
		!chartcore.Finite(scale.Low) || !chartcore.Finite(scale.High) || scale.Low >= scale.High {
		return channelGeom{}, false
	}
	screen := func(p DataPoint) (PlotPoint, bool) {
		i, loaded := c.data.Index(p.Timestamp)
		if !loaded {
			return PlotPoint{}, false
		}
		x := f.geometry.Time.Center(i)
		if !chartcore.Finite(x) {
			return PlotPoint{}, false
		}
		y, good := projectClampedY(scale, p.Value, axis.Top, axis.Bottom)
		return PlotPoint{x, y}, good
	}
	a, ok1 := screen(d.Start)
	b, ok2 := screen(*d.End)
	third, ok3 := screen(*d.Third)
	if !ok1 || !ok2 || !ok3 {
		return channelGeom{}, false
	}
	var ch channelGeom
	ch.a, ch.b, ch.third = a, b, third
	if b.X != a.X {
		baseY := a.Y + (b.Y-a.Y)*(third.X-a.X)/(b.X-a.X)
		dy := third.Y - baseY
		if !chartcore.Finite(dy) {
			return channelGeom{}, false
		}
		ch.c = PlotPoint{a.X, a.Y + dy}
		ch.d = PlotPoint{b.X, b.Y + dy}
		ch.m1 = PlotPoint{a.X, a.Y + dy*0.5}
		ch.m2 = PlotPoint{b.X, b.Y + dy*0.5}
	} else {
		dx := third.X - a.X
		ch.c = PlotPoint{a.X + dx, a.Y}
		ch.d = PlotPoint{b.X + dx, b.Y}
		ch.m1 = PlotPoint{a.X + dx*0.5, a.Y}
		ch.m2 = PlotPoint{b.X + dx*0.5, b.Y}
	}
	return ch, true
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
	if d.Kind == HorizontalLine {
		y, good := projectClampedY(scale, d.Start.Value, axis.Top, axis.Bottom)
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
		y, good := projectClampedY(scale, p.Value, axis.Top, axis.Bottom)
		return PlotPoint{x, y}, good
	}
	if d.Kind == HorizontalRay {
		start, ok := screen(d.Start)
		if !ok || start.X > f.geometry.Width {
			return segment{}, false
		}
		return segment{start, PlotPoint{f.geometry.Width, start.Y}}, true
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

func (c *Chart) textAnnotationLabel(d Drawing, scale chartcore.PriceScale) string {
	if d.Text != "" {
		return d.Text
	}
	return c.axisPriceLabel(scale, d.Start.Value)
}

func (c *Chart) hitDrawing(p PlotPoint) (int, int) {
	index, handle, _, hit := c.hitDrawingInFrame(c.coordinateFrameFor(c.bounds), p)
	if !hit {
		return -1, 0
	}
	return index, handle
}

// hitDrawingInFrame resolves the topmost drawing under p using an existing
// coordinate frame. Hidden drawings are skipped; a locked target still stops
// the search so callers can decide whether to show an interactive highlight.
func (c *Chart) hitDrawingInFrame(f coordinateFrame, p PlotPoint) (index, handle int, locked, hit bool) {
	if len(c.drawing.items) == 0 {
		return -1, 0, false, false
	}
	pane := PaneID(f.geometry.Pane(p.Y))
	if pane == "" || p.X < 0 || p.X >= f.geometry.Width {
		return -1, 0, false, false
	}
	axis, scale, _ := f.axis(pane)
	visible := func(v PlotPoint) bool {
		return v.X >= 0 && v.X < f.geometry.Width && v.Y >= axis.Top && v.Y < axis.Bottom
	}
	found := func(i, h int) (int, int, bool, bool) {
		return i, h, c.drawing.items[i].isLocked(), true
	}
	for i := len(c.drawing.items) - 1; i >= 0; i-- {
		d := c.drawing.items[i]
		if d.Start.Pane != pane || d.isHidden() {
			continue
		}
		switch d.Kind {
		case TextAnnotation:
			anchor, ok := c.screenAt(f, d.Start)
			if !ok {
				continue
			}
			var bw, bh float64
			if box, cached := c.drawing.textBoxes[d.ID]; cached && box.w > 0 && box.h > 0 {
				bw, bh = box.w, box.h
			} else {
				label := c.textAnnotationLabel(d, scale)
				bw = max(28.0, estimateTextWidth(label)+20)
				bh = 20.0
			}
			bx, by := anchor.X-bw/2, anchor.Y-bh/2
			if p.X >= bx && p.X <= bx+bw && p.Y >= by && p.Y <= by+bh {
				return found(i, 0)
			}
		case ParallelChannel:
			ch, ok := c.drawingChannel(f, d)
			if !ok {
				continue
			}
			if visible(ch.a) && distance(p, ch.a) <= 7 {
				return found(i, 1)
			}
			if visible(ch.b) && distance(p, ch.b) <= 7 {
				return found(i, 2)
			}
			if visible(ch.third) && distance(p, ch.third) <= 7 {
				return found(i, 3)
			}
			for _, edge := range [3]segment{{ch.a, ch.b}, {ch.c, ch.d}, {ch.m1, ch.m2}} {
				if piece, ok := trimSegment(edge, f.geometry.Width, axis.Top, axis.Bottom); ok {
					if segmentDistance(p, piece) <= 6 {
						return found(i, 0)
					}
				}
			}
		default:
			seg, ok := c.drawingSegment(f, d)
			if !ok {
				continue
			}
			if d.Kind == HorizontalRay {
				if visible(seg.a) && distance(p, seg.a) <= 7 {
					return found(i, 1)
				}
			} else if d.Kind.twoPoints() {
				if visible(seg.a) && distance(p, seg.a) <= 7 {
					return found(i, 1)
				}
				if visible(seg.b) && distance(p, seg.b) <= 7 {
					return found(i, 2)
				}
			}
			hitPiece := false
			drawingPieces(d.Kind, seg, f.geometry.Width, axis.Top, axis.Bottom, func(piece segment, _ int) {
				if segmentDistance(p, piece) <= 6 {
					hitPiece = true
				}
			})
			if hitPiece {
				return found(i, 0)
			}
		}
	}
	return -1, 0, false, false
}

func (c *Chart) drawOverlays(d *core.Drawing, size core.Size) {
	if c.slide.Get() != nil {
		return
	}
	c.drawing.revision.Get()
	c.markers.revision.Get()
	hasDrawings := len(c.drawing.items) > 0 || c.drawing.start != nil
	hasMarkers := len(c.markers.items) > 0 && c.data.Len() > 0
	hasMagnetPreview := c.magnetSnap != nil
	if !hasDrawings && !hasMarkers && !hasMagnetPreview {
		return
	}
	c.revision.Get()
	f := c.coordinateFrameFor(size)
	if hasDrawings || hasMagnetPreview {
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
	c.paintDrawingsWithHitCache(d, f, true)
}

// Export uses its own geometry and font metrics and must never update
// the live chart's hit-test cache.
func (c *Chart) paintDrawingsWithHitCache(d *core.Drawing, f coordinateFrame, updateHitCache bool) {
	s := &c.drawing
	drawHandle := func(axis chartcore.PaneBounds, color core.Color, p PlotPoint) {
		if p.X >= 0 && p.X < f.geometry.Width && p.Y >= axis.Top && p.Y < axis.Bottom {
			d.SetFillColor(color)
			fill(d, p.X-3, p.Y-3, 6, 6)
		}
	}
	draw := func(item Drawing, selected, draft bool) {
		if item.isHidden() {
			return
		}
		axis, scale, ok := f.axis(item.Start.Pane)
		if !ok {
			return
		}
		strokeColor := c.theme.Average[1]
		if selected {
			strokeColor = c.theme.Average[0]
		}
		if item.Style != nil && item.Style.Color != 0 {
			strokeColor = item.Style.Color
		}
		fillColor := strokeColor
		if item.Style != nil && item.Style.FillColor != 0 {
			fillColor = item.Style.FillColor
		}
		lineW := 1.5
		if item.Style != nil && item.Style.LineWidth > 0 {
			lineW = item.Style.LineWidth
		}
		if selected && lineW < 2 {
			lineW = 2
		}
		dashed := draft || (item.Style != nil && item.Style.Dashed)

		switch item.Kind {
		case TextAnnotation:
			anchor, ok := c.screenAt(f, item.Start)
			if !ok {
				return
			}
			label := c.textAnnotationLabel(item, scale)
			tw := float64(d.MeasureText(label, smallFont))
			if tw <= 0 {
				tw = estimateTextWidth(label)
			}
			bw := max(28.0, tw+20)
			bh := 20.0
			if updateHitCache && !draft && item.ID != "" {
				if s.textBoxes == nil {
					s.textBoxes = make(map[string]textBoxRect)
				}
				s.textBoxes[item.ID] = textBoxRect{w: bw, h: bh}
			}
			bx, by := anchor.X-bw/2, anchor.Y-bh/2
			if bx+bw < 0 || bx > f.geometry.Width || by+bh < axis.Top || by > axis.Bottom {
				return
			}
			clip(d, 0, axis.Top, f.geometry.Width, axis.Bottom-axis.Top)
			fillColor, fillAlpha := c.theme.Tooltip, 1.0
			if item.Style != nil && item.Style.FillColor != 0 {
				fillColor = item.Style.FillColor
				fillAlpha = drawingFillAlpha(item.Style, 0.85)
			}
			if dashed {
				d.SetLineDash(5, 3)
			}
			roundedPanel(d, bx, by, bw, bh, fillColor, strokeColor, fillAlpha, lineW)
			d.SetLineDash()
			textColor := c.theme.Text
			if item.Style != nil && item.Style.Color != 0 {
				textColor = item.Style.Color
			}
			d.SetFillColor(textColor).SetTextAlign(core.TextAlignCenter).SetTextBaseline(core.BaselineMiddle)
			text(d, label, bx+bw/2, by+bh/2)
			d.Restore()
			return

		case ParallelChannel:
			ch, ok := c.drawingChannel(f, item)
			if !ok {
				return
			}
			clip(d, 0, axis.Top, f.geometry.Width, axis.Bottom-axis.Top)
			poly, n := clipPolygonToRect([4]PlotPoint{ch.a, ch.b, ch.d, ch.c}, f.geometry.Width, axis.Top, axis.Bottom)
			if n >= 3 {
				d.SetAlpha(float32(drawingFillAlpha(item.Style, 0.10))).SetFillColor(fillColor)
				d.BeginPath()
				d.MoveTo(float32(poly[0].X), float32(poly[0].Y))
				for k := 1; k < n; k++ {
					d.LineTo(float32(poly[k].X), float32(poly[k].Y))
				}
				d.ClosePath()
				d.Fill()
				d.SetAlpha(1)
			}
			d.SetStrokeColor(strokeColor).SetLineWidth(float32(lineW))
			if dashed {
				d.SetLineDash(5, 3)
			}
			for _, edge := range [2]segment{{ch.a, ch.b}, {ch.c, ch.d}} {
				if clipped, ok := trimSegment(edge, f.geometry.Width, axis.Top, axis.Bottom); ok {
					line(d, clipped.a.X, clipped.a.Y, clipped.b.X, clipped.b.Y)
				}
			}
			if clipped, ok := trimSegment(segment{ch.m1, ch.m2}, f.geometry.Width, axis.Top, axis.Bottom); ok {
				d.SetLineWidth(float32(max(1.0, lineW*0.75))).SetLineDash(4, 3)
				line(d, clipped.a.X, clipped.a.Y, clipped.b.X, clipped.b.Y)
			}
			d.SetLineDash()
			if selected {
				drawHandle(axis, strokeColor, ch.a)
				drawHandle(axis, strokeColor, ch.b)
				drawHandle(axis, strokeColor, ch.third)
			}
			d.Restore()
			return
		default:
			// Remaining kinds draw through the shared segment path below.
		}

		seg, ok := c.drawingSegment(f, item)
		if !ok {
			return
		}

		clip(d, 0, axis.Top, f.geometry.Width, axis.Bottom-axis.Top)
		if item.Kind == Rectangle {
			left := max(0, min(seg.a.X, seg.b.X))
			right := min(f.geometry.Width, max(seg.a.X, seg.b.X))
			top := max(axis.Top, min(seg.a.Y, seg.b.Y))
			bottom := min(axis.Bottom, max(seg.a.Y, seg.b.Y))
			if right > left && bottom > top {
				d.SetAlpha(float32(drawingFillAlpha(item.Style, 0.12))).SetFillColor(fillColor)
				fill(d, left, top, right-left, bottom-top)
				d.SetAlpha(1)
			}
		} else if item.Kind == FibonacciRetracement && item.End != nil {
			logScale := scale.Mode == chartcore.ScaleModeLog
			var levelVals [len(retracementRatios)]float64
			var levelYs [len(retracementRatios)]float64
			for i, r := range retracementRatios {
				levelVals[i] = fibLevelValue(item.Start.Value, item.End.Value, r, logScale)
				if y, good := projectClampedY(scale, levelVals[i], axis.Top, axis.Bottom); good {
					levelYs[i] = y
				} else {
					levelYs[i] = seg.a.Y + (seg.b.Y-seg.a.Y)*r
				}
			}
			bandLeft := max(0, min(seg.a.X, seg.b.X))
			bandRight := min(f.geometry.Width, max(seg.a.X, seg.b.X))
			if bandRight > bandLeft {
				alpha := float32(drawingFillAlpha(item.Style, 0.06))
				d.SetAlpha(alpha).SetFillColor(fillColor)
				for i := 0; i+1 < len(retracementRatios); i += 2 {
					top := max(axis.Top, min(levelYs[i], levelYs[i+1]))
					bottom := min(axis.Bottom, max(levelYs[i], levelYs[i+1]))
					if bottom > top {
						fill(d, bandLeft, top, bandRight-bandLeft, bottom-top)
					}
				}
				d.SetAlpha(1)
			}
			d.SetStrokeColor(strokeColor).SetLineWidth(float32(lineW))
			if dashed {
				d.SetLineDash(5, 3)
			}
			for i := range retracementRatios {
				if clipped, ok := trimSegment(segment{PlotPoint{seg.a.X, levelYs[i]}, PlotPoint{seg.b.X, levelYs[i]}}, f.geometry.Width, axis.Top, axis.Bottom); ok {
					line(d, clipped.a.X, clipped.a.Y, clipped.b.X, clipped.b.Y)
					spanW := math.Abs(clipped.a.X - clipped.b.X)
					if spanW > 48 {
						lbl := retracementLabels[i]
						if spanW > 96 {
							lbl = lbl + " (" + c.axisPriceLabel(scale, levelVals[i]) + ")"
						}
						d.SetFillColor(c.theme.Text).SetTextAlign(core.TextAlignStart).SetTextBaseline(core.BaselineMiddle)
						text(d, lbl, min(clipped.a.X, clipped.b.X)+2, clipped.a.Y-7)
					}
				}
			}
			d.SetLineDash()
			if selected {
				drawHandle(axis, strokeColor, seg.a)
				drawHandle(axis, strokeColor, seg.b)
			}
			d.Restore()
			return
		}

		d.SetStrokeColor(strokeColor).SetLineWidth(float32(lineW))
		if dashed {
			d.SetLineDash(5, 3)
		}
		drawingPieces(item.Kind, seg, f.geometry.Width, axis.Top, axis.Bottom, func(clipped segment, _ int) {
			line(d, clipped.a.X, clipped.a.Y, clipped.b.X, clipped.b.Y)
		})
		d.SetLineDash()
		if selected {
			if item.Kind == HorizontalRay {
				drawHandle(axis, strokeColor, seg.a)
			} else if item.Kind.twoPoints() {
				drawHandle(axis, strokeColor, seg.a)
				drawHandle(axis, strokeColor, seg.b)
			}
		}
		d.Restore()
	}
	for _, item := range s.items {
		draw(item, item.ID == s.selected, false)
	}
	if s.start != nil {
		if s.tool == ParallelChannel {
			switch {
			case s.second != nil && s.draft != nil:
				draw(Drawing{Kind: ParallelChannel, Start: *s.start, End: s.second, Third: s.draft}, true, true)
			case s.second != nil:
				draw(Drawing{Kind: TrendLine, Start: *s.start, End: s.second}, true, true)
			case s.draft != nil:
				draw(Drawing{Kind: TrendLine, Start: *s.start, End: s.draft}, true, true)
			default:
				if p, ok := c.screenAt(f, *s.start); ok {
					axis, _, visible := f.axis(s.start.Pane)
					if visible {
						clip(d, 0, axis.Top, f.geometry.Width, axis.Bottom-axis.Top)
						drawHandle(axis, c.theme.Average[0], p)
						d.Restore()
					}
				}
			}
		} else if s.draft != nil {
			draw(Drawing{Kind: s.tool, Start: *s.start, End: s.draft}, true, true)
		} else if p, ok := c.screenAt(f, *s.start); ok {
			axis, _, visible := f.axis(s.start.Pane)
			if visible {
				clip(d, 0, axis.Top, f.geometry.Width, axis.Bottom-axis.Top)
				drawHandle(axis, c.theme.Average[0], p)
				d.Restore()
			}
		}
	}
	if c.magnetSnap != nil {
		if p, ok := c.screenAt(f, *c.magnetSnap); ok {
			axis, _, visible := f.axis(c.magnetSnap.Pane)
			if visible && p.X >= 0 && p.X < f.geometry.Width && p.Y >= axis.Top && p.Y < axis.Bottom {
				clip(d, 0, axis.Top, f.geometry.Width, axis.Bottom-axis.Top)
				paintMagnetRing(d, p, c.theme.Average[0])
				d.Restore()
			}
		}
	}
}
