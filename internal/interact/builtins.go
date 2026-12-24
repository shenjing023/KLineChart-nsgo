package interact

import (
	"math"
	"strconv"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
)

// Built-in overlay kind identifiers.
const (
	KindHorizontalLine       = "horizontal_line"
	KindVerticalLine         = "vertical_line"
	KindTrendLine            = "trend_line"
	KindRayLine              = "ray_line"
	KindExtendedLine         = "extended_line"
	KindHorizontalRay        = "horizontal_ray"
	KindRectangle            = "rectangle"
	KindParallelChannel      = "parallel_channel"
	KindFibonacciRetracement = "fibonacci_retracement"
	KindTextAnnotation       = "text_annotation"
)

const (
	handleHitRadius = 7.0
	lineHitRadius   = 6.0
)

func registerBuiltins(r *Registry) {
	specs := []OverlaySpec{
		horizontalLineSpec{},
		verticalLineSpec{},
		trendLineSpec{kind: KindTrendLine},
		trendLineSpec{kind: KindRayLine, ray: true},
		trendLineSpec{kind: KindExtendedLine, extended: true},
		horizontalRaySpec{},
		rectangleSpec{},
		parallelChannelSpec{},
		fibSpec{},
		textAnnotationSpec{},
	}
	for _, sp := range specs {
		_ = r.Register(sp)
	}
}

func resolveStyle(ov Overlay, f OverlayFrame, hovered bool) (col gfx.Color, lineW float64, dash []float64, fillAlpha float64) {
	col = f.Accent
	if col == 0 {
		col = gfx.RGB(0x73, 0xb7, 0xfa)
	}
	lineW = 1.5
	fillAlpha = 0.12
	if ov.Style != nil {
		if ov.Style.Color.Alpha() > 0 {
			col = ov.Style.Color
		}
		if ov.Style.LineWidth > 0 {
			lineW = ov.Style.LineWidth
		}
		if ov.Style.Dashed {
			dash = []float64{5, 3}
		}
		if ov.Style.FillAlpha > 0 {
			fillAlpha = min(1, ov.Style.FillAlpha)
		}
	}
	if hovered {
		lineW += 0.6
	}
	return col, lineW, dash, fillAlpha
}

func paintHandles(p gfx.Painter, pts []gfx.Point, col, bg gfx.Color) {
	const r = 3.5
	for _, pt := range pts {
		p.RoundRectPanel(gfx.Rect{X: pt.X - r, Y: pt.Y - r, W: 2 * r, H: 2 * r}, r, bg, col, 1.5)
	}
}

func hitTestHandles(pts []gfx.Point, target gfx.Point) (int, bool) {
	for i, pt := range pts {
		if math.Hypot(pt.X-target.X, pt.Y-target.Y) <= handleHitRadius {
			return i, true
		}
	}
	return -1, false
}

func pointSegDist(p, a, b gfx.Point) float64 {
	dx, dy := b.X-a.X, b.Y-a.Y
	lenSq := dx*dx + dy*dy
	if lenSq < 1e-9 {
		return math.Hypot(p.X-a.X, p.Y-a.Y)
	}
	t := ((p.X-a.X)*dx + (p.Y-a.Y)*dy) / lenSq
	t = max(0, min(1, t))
	return math.Hypot(p.X-(a.X+t*dx), p.Y-(a.Y+t*dy))
}

func defaultApplyDrag(ov Overlay, f OverlayFrame, handle int, startOv Overlay, startPt, curPt gfx.Point) (Overlay, SnapResult) {
	out := ov.Clone()
	if handle >= 0 && handle < len(out.Points) {
		snap := f.SnapPoint(curPt, false)
		if snap.Anchor.Timestamp > 0 || snap.Anchor.Value != 0 {
			out.Points[handle] = snap.Anchor
		}
		return out, snap
	}
	// Whole-body drag: shift every point using OverlayFrame.ShiftAnchor so
	// anchors crossing between real bars and future whitespace stay aligned.
	u0 := f.Layout.Time.U(startPt.X - (f.Layout.PlotLeft - f.OffsetX))
	u1 := f.Layout.Time.U(curPt.X - (f.Layout.PlotLeft - f.OffsetX))
	deltaBars := int(math.Round(u1 - u0))
	v0 := f.Scale.ValueAt(startPt.Y, f.Axis.Top, f.Axis.Bottom)
	v1 := f.Scale.ValueAt(curPt.Y, f.Axis.Top, f.Axis.Bottom)
	deltaVal := v1 - v0
	for i := range out.Points {
		if i < len(startOv.Points) {
			out.Points[i] = f.ShiftAnchor(startOv.Points[i], deltaBars, deltaVal)
		}
	}
	return out, SnapResult{}
}

// 1. HorizontalLine
type horizontalLineSpec struct{}

func (horizontalLineSpec) Kind() string        { return KindHorizontalLine }
func (horizontalLineSpec) MinPoints() int      { return 1 }
func (horizontalLineSpec) MaxPoints() int      { return 1 }
func (horizontalLineSpec) UnboundedTime() bool { return true }

func (horizontalLineSpec) Paint(p gfx.Painter, ov Overlay, f OverlayFrame, selected, hovered, _ bool) {
	if len(ov.Points) < 1 {
		return
	}
	y := f.Pixel.StrokeY(f.Scale.Y(ov.Points[0].Value, f.Axis.Top, f.Axis.Bottom))
	if !data.Finite(y) {
		return
	}
	col, lw, dash, _ := resolveStyle(ov, f, hovered)
	x0, x1 := f.Layout.PlotLeft-f.OffsetX, f.Layout.PlotRight()-f.OffsetX
	p.StrokeSegments(col, lw, dash, []gfx.Segment{{X1: x0, Y1: y, X2: x1, Y2: y}})
	if selected {
		if pt, ok := f.AnchorToScreen(ov.Points[0]); ok {
			paintHandles(p, []gfx.Point{{X: pt.X, Y: y}}, col, f.BGColor)
		}
	}
}

func (horizontalLineSpec) HitTest(ov Overlay, f OverlayFrame, pt gfx.Point) (int, bool) {
	if len(ov.Points) < 1 {
		return -1, false
	}
	y := f.Scale.Y(ov.Points[0].Value, f.Axis.Top, f.Axis.Bottom)
	if ap, ok := f.AnchorToScreen(ov.Points[0]); ok {
		if math.Hypot(pt.X-ap.X, pt.Y-y) <= handleHitRadius {
			return 0, true
		}
	}
	if math.Abs(pt.Y-y) <= lineHitRadius && pt.X >= f.Layout.PlotLeft && pt.X <= f.Layout.PlotRight() {
		return -1, true
	}
	return -1, false
}

func (horizontalLineSpec) ApplyDrag(ov Overlay, f OverlayFrame, handle int, startOv Overlay, startPt, curPt gfx.Point) (Overlay, SnapResult) {
	return defaultApplyDrag(ov, f, handle, startOv, startPt, curPt)
}

// 2. VerticalLine
type verticalLineSpec struct{}

func (verticalLineSpec) Kind() string        { return KindVerticalLine }
func (verticalLineSpec) MinPoints() int      { return 1 }
func (verticalLineSpec) MaxPoints() int      { return 1 }
func (verticalLineSpec) UnboundedTime() bool { return true }

func (verticalLineSpec) Paint(p gfx.Painter, ov Overlay, f OverlayFrame, selected, hovered, _ bool) {
	if len(ov.Points) < 1 {
		return
	}
	pt, ok := f.AnchorToScreen(ov.Points[0])
	if !ok {
		return
	}
	x := f.Pixel.StrokeX(pt.X)
	col, lw, dash, _ := resolveStyle(ov, f, hovered)
	p.StrokeSegments(col, lw, dash, []gfx.Segment{{X1: x, Y1: f.Axis.Top, X2: x, Y2: f.Axis.Bottom}})
	if selected {
		paintHandles(p, []gfx.Point{{X: x, Y: (f.Axis.Top + f.Axis.Bottom) / 2}}, col, f.BGColor)
	}
}

func (verticalLineSpec) HitTest(ov Overlay, f OverlayFrame, pt gfx.Point) (int, bool) {
	if len(ov.Points) < 1 {
		return -1, false
	}
	ap, ok := f.AnchorToScreen(ov.Points[0])
	if !ok {
		return -1, false
	}
	midY := (f.Axis.Top + f.Axis.Bottom) / 2
	if math.Hypot(pt.X-ap.X, pt.Y-midY) <= handleHitRadius {
		return 0, true
	}
	if math.Abs(pt.X-ap.X) <= lineHitRadius && pt.Y >= f.Axis.Top && pt.Y <= f.Axis.Bottom {
		return -1, true
	}
	return -1, false
}

func (verticalLineSpec) ApplyDrag(ov Overlay, f OverlayFrame, handle int, startOv Overlay, startPt, curPt gfx.Point) (Overlay, SnapResult) {
	return defaultApplyDrag(ov, f, handle, startOv, startPt, curPt)
}

// 3/4/5. TrendLine, RayLine, ExtendedLine
type trendLineSpec struct {
	kind     string
	ray      bool
	extended bool
}

func (s trendLineSpec) Kind() string        { return s.kind }
func (s trendLineSpec) MinPoints() int      { return 2 }
func (s trendLineSpec) MaxPoints() int      { return 2 }
func (s trendLineSpec) UnboundedTime() bool { return s.ray || s.extended }

func (s trendLineSpec) endpoints(a, b gfx.Point, f OverlayFrame) (gfx.Point, gfx.Point, bool) {
	if !s.ray && !s.extended {
		return a, b, true
	}
	dx, dy := b.X-a.X, b.Y-a.Y
	if math.Hypot(dx, dy) < 1e-9 {
		return a, b, true
	}
	const pad = 16.0
	minX := f.Layout.PlotLeft - f.OffsetX - pad
	maxX := f.Layout.PlotRight() - f.OffsetX + pad
	minY := f.Pane.Top - pad
	maxY := f.Pane.Bottom + pad

	tMin := math.Inf(-1)
	if s.ray {
		tMin = 0
	}
	tMax := math.Inf(1)

	clip := func(p, q float64) bool {
		if p == 0 {
			return q >= 0
		}
		r := q / p
		if p < 0 {
			if r > tMax {
				return false
			}
			if r > tMin {
				tMin = r
			}
		} else {
			if r < tMin {
				return false
			}
			if r < tMax {
				tMax = r
			}
		}
		return true
	}
	if !clip(-dx, a.X-minX) || !clip(dx, maxX-a.X) || !clip(-dy, a.Y-minY) || !clip(dy, maxY-a.Y) || tMin > tMax {
		return gfx.Point{}, gfx.Point{}, false
	}
	return gfx.Point{X: a.X + dx*tMin, Y: a.Y + dy*tMin}, gfx.Point{X: a.X + dx*tMax, Y: a.Y + dy*tMax}, true
}

func (s trendLineSpec) Paint(p gfx.Painter, ov Overlay, f OverlayFrame, selected, hovered, draft bool) {
	if len(ov.Points) == 0 {
		return
	}
	col, lw, dash, _ := resolveStyle(ov, f, hovered)
	p0, ok0 := f.AnchorToScreen(ov.Points[0])
	if !ok0 {
		return
	}
	if len(ov.Points) == 1 {
		if draft || selected {
			paintHandles(p, []gfx.Point{p0}, col, f.BGColor)
		}
		return
	}
	p1, ok1 := f.AnchorToScreen(ov.Points[1])
	if !ok1 {
		return
	}
	if e0, e1, ok := s.endpoints(p0, p1, f); ok {
		p.StrokeSegments(col, lw, dash, []gfx.Segment{{X1: e0.X, Y1: e0.Y, X2: e1.X, Y2: e1.Y}})
	}
	if selected || draft {
		paintHandles(p, []gfx.Point{p0, p1}, col, f.BGColor)
	}
}

func (s trendLineSpec) HitTest(ov Overlay, f OverlayFrame, pt gfx.Point) (int, bool) {
	if len(ov.Points) < 2 {
		return -1, false
	}
	p0, ok0 := f.AnchorToScreen(ov.Points[0])
	p1, ok1 := f.AnchorToScreen(ov.Points[1])
	if !ok0 || !ok1 {
		return -1, false
	}
	if h, ok := hitTestHandles([]gfx.Point{p0, p1}, pt); ok {
		return h, true
	}
	e0, e1, ok := s.endpoints(p0, p1, f)
	if !ok {
		return -1, false
	}
	if pointSegDist(pt, e0, e1) <= lineHitRadius {
		return -1, true
	}
	return -1, false
}

func (s trendLineSpec) ApplyDrag(ov Overlay, f OverlayFrame, handle int, startOv Overlay, startPt, curPt gfx.Point) (Overlay, SnapResult) {
	return defaultApplyDrag(ov, f, handle, startOv, startPt, curPt)
}

// 6. HorizontalRay
type horizontalRaySpec struct{}

func (horizontalRaySpec) Kind() string        { return KindHorizontalRay }
func (horizontalRaySpec) MinPoints() int      { return 1 }
func (horizontalRaySpec) MaxPoints() int      { return 1 }
func (horizontalRaySpec) UnboundedTime() bool { return true }

func (horizontalRaySpec) Paint(p gfx.Painter, ov Overlay, f OverlayFrame, selected, hovered, _ bool) {
	if len(ov.Points) < 1 {
		return
	}
	pt, ok := f.AnchorToScreen(ov.Points[0])
	if !ok {
		return
	}
	y := f.Pixel.StrokeY(pt.Y)
	col, lw, dash, _ := resolveStyle(ov, f, hovered)
	x1 := f.Layout.PlotRight() - f.OffsetX
	if x1 > pt.X {
		p.StrokeSegments(col, lw, dash, []gfx.Segment{{X1: pt.X, Y1: y, X2: x1, Y2: y}})
	}
	if selected {
		paintHandles(p, []gfx.Point{{X: pt.X, Y: y}}, col, f.BGColor)
	}
}

func (horizontalRaySpec) HitTest(ov Overlay, f OverlayFrame, pt gfx.Point) (int, bool) {
	if len(ov.Points) < 1 {
		return -1, false
	}
	ap, ok := f.AnchorToScreen(ov.Points[0])
	if !ok {
		return -1, false
	}
	if math.Hypot(pt.X-ap.X, pt.Y-ap.Y) <= handleHitRadius {
		return 0, true
	}
	if pt.X >= ap.X-lineHitRadius && pt.X <= f.Layout.PlotRight() && math.Abs(pt.Y-ap.Y) <= lineHitRadius {
		return -1, true
	}
	return -1, false
}

func (horizontalRaySpec) ApplyDrag(ov Overlay, f OverlayFrame, handle int, startOv Overlay, startPt, curPt gfx.Point) (Overlay, SnapResult) {
	return defaultApplyDrag(ov, f, handle, startOv, startPt, curPt)
}

// 7. Rectangle
type rectangleSpec struct{}

func (rectangleSpec) Kind() string        { return KindRectangle }
func (rectangleSpec) MinPoints() int      { return 2 }
func (rectangleSpec) MaxPoints() int      { return 2 }
func (rectangleSpec) UnboundedTime() bool { return false }

func (rectangleSpec) Paint(p gfx.Painter, ov Overlay, f OverlayFrame, selected, hovered, draft bool) {
	if len(ov.Points) == 0 {
		return
	}
	col, lw, _, fillAlpha := resolveStyle(ov, f, hovered)
	p0, ok0 := f.AnchorToScreen(ov.Points[0])
	if !ok0 {
		return
	}
	if len(ov.Points) == 1 {
		if draft || selected {
			paintHandles(p, []gfx.Point{p0}, col, f.BGColor)
		}
		return
	}
	p1, ok1 := f.AnchorToScreen(ov.Points[1])
	if !ok1 {
		return
	}
	r := gfx.Rect{X: min(p0.X, p1.X), Y: min(p0.Y, p1.Y), W: math.Abs(p1.X - p0.X), H: math.Abs(p1.Y - p0.Y)}
	p.RoundRectPanel(r, 0, col.WithAlphaFrac(fillAlpha), col, lw)
	if selected || draft {
		paintHandles(p, []gfx.Point{p0, p1}, col, f.BGColor)
	}
}

func (rectangleSpec) HitTest(ov Overlay, f OverlayFrame, pt gfx.Point) (int, bool) {
	if len(ov.Points) < 2 {
		return -1, false
	}
	p0, ok0 := f.AnchorToScreen(ov.Points[0])
	p1, ok1 := f.AnchorToScreen(ov.Points[1])
	if !ok0 || !ok1 {
		return -1, false
	}
	if h, ok := hitTestHandles([]gfx.Point{p0, p1}, pt); ok {
		return h, true
	}
	r := gfx.Rect{X: min(p0.X, p1.X) - lineHitRadius, Y: min(p0.Y, p1.Y) - lineHitRadius, W: math.Abs(p1.X-p0.X) + 2*lineHitRadius, H: math.Abs(p1.Y-p0.Y) + 2*lineHitRadius}
	if r.Contains(pt) {
		return -1, true
	}
	return -1, false
}

func (rectangleSpec) ApplyDrag(ov Overlay, f OverlayFrame, handle int, startOv Overlay, startPt, curPt gfx.Point) (Overlay, SnapResult) {
	return defaultApplyDrag(ov, f, handle, startOv, startPt, curPt)
}

// 8. ParallelChannel (3 points: base line p0-p1, parallel line through p2)
type parallelChannelSpec struct{}

func (parallelChannelSpec) Kind() string        { return KindParallelChannel }
func (parallelChannelSpec) MinPoints() int      { return 3 }
func (parallelChannelSpec) MaxPoints() int      { return 3 }
func (parallelChannelSpec) UnboundedTime() bool { return false }

func channelOffsets(p0, p1, p2 gfx.Point) (p3, p4 gfx.Point) {
	dx, dy := p1.X-p0.X, p1.Y-p0.Y
	len2 := dx*dx + dy*dy
	if len2 < 1e-9 {
		return p2, p2
	}
	// Perpendicular (normal) offset of p2 from base line p0->p1 (handles horizontal, diagonal, and vertical baselines).
	t := ((p2.X-p0.X)*dx + (p2.Y-p0.Y)*dy) / len2
	ox := p2.X - (p0.X + t*dx)
	oy := p2.Y - (p0.Y + t*dy)
	return gfx.Point{X: p0.X + ox, Y: p0.Y + oy}, gfx.Point{X: p1.X + ox, Y: p1.Y + oy}
}

func (parallelChannelSpec) Paint(p gfx.Painter, ov Overlay, f OverlayFrame, selected, hovered, draft bool) {
	if len(ov.Points) == 0 {
		return
	}
	col, lw, dash, fillAlpha := resolveStyle(ov, f, hovered)
	p0, ok0 := f.AnchorToScreen(ov.Points[0])
	if !ok0 {
		return
	}
	if len(ov.Points) == 1 {
		if draft || selected {
			paintHandles(p, []gfx.Point{p0}, col, f.BGColor)
		}
		return
	}
	p1, ok1 := f.AnchorToScreen(ov.Points[1])
	if !ok1 {
		return
	}
	if len(ov.Points) == 2 {
		p.StrokeSegments(col, lw, dash, []gfx.Segment{{X1: p0.X, Y1: p0.Y, X2: p1.X, Y2: p1.Y}})
		if draft || selected {
			paintHandles(p, []gfx.Point{p0, p1}, col, f.BGColor)
		}
		return
	}
	p2, ok2 := f.AnchorToScreen(ov.Points[2])
	if !ok2 {
		return
	}
	q0, q1 := channelOffsets(p0, p1, p2)
	p.FillPolygon(col.WithAlphaFrac(fillAlpha), []gfx.Point{p0, p1, q1, q0})
	p.StrokeSegments(col, lw, dash, []gfx.Segment{
		{X1: p0.X, Y1: p0.Y, X2: p1.X, Y2: p1.Y},
		{X1: q0.X, Y1: q0.Y, X2: q1.X, Y2: q1.Y},
	})
	mid0 := gfx.Point{X: (p0.X + q0.X) / 2, Y: (p0.Y + q0.Y) / 2}
	mid1 := gfx.Point{X: (p1.X + q1.X) / 2, Y: (p1.Y + q1.Y) / 2}
	p.StrokeSegments(col.WithAlphaFrac(0.6), 1.0, []float64{4, 3}, []gfx.Segment{{X1: mid0.X, Y1: mid0.Y, X2: mid1.X, Y2: mid1.Y}})
	if selected || draft {
		paintHandles(p, []gfx.Point{p0, p1, p2}, col, f.BGColor)
	}
}

func (parallelChannelSpec) HitTest(ov Overlay, f OverlayFrame, pt gfx.Point) (int, bool) {
	if len(ov.Points) < 3 {
		return -1, false
	}
	p0, ok0 := f.AnchorToScreen(ov.Points[0])
	p1, ok1 := f.AnchorToScreen(ov.Points[1])
	p2, ok2 := f.AnchorToScreen(ov.Points[2])
	if !ok0 || !ok1 || !ok2 {
		return -1, false
	}
	if h, ok := hitTestHandles([]gfx.Point{p0, p1, p2}, pt); ok {
		return h, true
	}
	q0, q1 := channelOffsets(p0, p1, p2)
	if pointSegDist(pt, p0, p1) <= lineHitRadius || pointSegDist(pt, q0, q1) <= lineHitRadius {
		return -1, true
	}
	return -1, false
}

func (parallelChannelSpec) ApplyDrag(ov Overlay, f OverlayFrame, handle int, startOv Overlay, startPt, curPt gfx.Point) (Overlay, SnapResult) {
	return defaultApplyDrag(ov, f, handle, startOv, startPt, curPt)
}

// 9. FibonacciRetracement
type fibSpec struct{}

var fibRatios = [...]float64{0, 0.236, 0.382, 0.5, 0.618, 0.786, 1.0}

func (fibSpec) Kind() string        { return KindFibonacciRetracement }
func (fibSpec) MinPoints() int      { return 2 }
func (fibSpec) MaxPoints() int      { return 2 }
func (fibSpec) UnboundedTime() bool { return false }

func (fibSpec) Paint(p gfx.Painter, ov Overlay, f OverlayFrame, selected, hovered, draft bool) {
	if len(ov.Points) == 0 {
		return
	}
	col, lw, dash, _ := resolveStyle(ov, f, hovered)
	p0, ok0 := f.AnchorToScreen(ov.Points[0])
	if !ok0 {
		return
	}
	if len(ov.Points) == 1 {
		if draft || selected {
			paintHandles(p, []gfx.Point{p0}, col, f.BGColor)
		}
		return
	}
	p1, ok1 := f.AnchorToScreen(ov.Points[1])
	if !ok1 {
		return
	}
	x0, x1 := min(p0.X, p1.X), max(p0.X, p1.X)
	v0, v1 := ov.Points[0].Value, ov.Points[1].Value
	segs := make([]gfx.Segment, 0, len(fibRatios))
	fontSpec := gfx.FontSpec{Size: 10.5, Weight: gfx.WeightNormal}
	for _, r := range fibRatios {
		val := v1 + (v0-v1)*r
		y := f.Pixel.StrokeY(f.Scale.Y(val, f.Axis.Top, f.Axis.Bottom))
		segs = append(segs, gfx.Segment{X1: x0, Y1: y, X2: x1, Y2: y})
		lbl := strconv.FormatFloat(r*100, 'f', 1, 64) + "% (" + strconv.FormatFloat(val, 'f', f.Precision, 64) + ")"
		p.DrawText(lbl, gfx.Point{X: x0 + 4, Y: y - 7}, fontSpec, col, gfx.AlignLeft, gfx.BaselineMiddle)
	}
	p.StrokeSegments(col, lw, dash, segs)
	if selected || draft {
		paintHandles(p, []gfx.Point{p0, p1}, col, f.BGColor)
	}
}

func (fibSpec) HitTest(ov Overlay, f OverlayFrame, pt gfx.Point) (int, bool) {
	if len(ov.Points) < 2 {
		return -1, false
	}
	p0, ok0 := f.AnchorToScreen(ov.Points[0])
	p1, ok1 := f.AnchorToScreen(ov.Points[1])
	if !ok0 || !ok1 {
		return -1, false
	}
	if h, ok := hitTestHandles([]gfx.Point{p0, p1}, pt); ok {
		return h, true
	}
	x0, x1 := min(p0.X, p1.X), max(p0.X, p1.X)
	if pt.X < x0-lineHitRadius || pt.X > x1+lineHitRadius {
		return -1, false
	}
	v0, v1 := ov.Points[0].Value, ov.Points[1].Value
	for _, r := range fibRatios {
		y := f.Scale.Y(v1+(v0-v1)*r, f.Axis.Top, f.Axis.Bottom)
		if math.Abs(pt.Y-y) <= lineHitRadius {
			return -1, true
		}
	}
	return -1, false
}

func (fibSpec) ApplyDrag(ov Overlay, f OverlayFrame, handle int, startOv Overlay, startPt, curPt gfx.Point) (Overlay, SnapResult) {
	return defaultApplyDrag(ov, f, handle, startOv, startPt, curPt)
}

// 10. TextAnnotation (uses f.Measurer directly, eliminating v1 textBoxes render side-effect cache)
type textAnnotationSpec struct{}

func (textAnnotationSpec) Kind() string        { return KindTextAnnotation }
func (textAnnotationSpec) MinPoints() int      { return 1 }
func (textAnnotationSpec) MaxPoints() int      { return 1 }
func (textAnnotationSpec) UnboundedTime() bool { return false }

func textBoxRect(ov Overlay, f OverlayFrame) (gfx.Rect, gfx.Point, gfx.FontSpec, bool) {
	if len(ov.Points) < 1 {
		return gfx.Rect{}, gfx.Point{}, gfx.FontSpec{}, false
	}
	pt, ok := f.AnchorToScreen(ov.Points[0])
	if !ok {
		return gfx.Rect{}, gfx.Point{}, gfx.FontSpec{}, false
	}
	sz := 12.0
	if ov.Style != nil && ov.Style.FontSize > 0 {
		sz = ov.Style.FontSize
	}
	fontSpec := gfx.FontSpec{Size: sz, Weight: gfx.WeightMedium}
	txt := ov.Text
	if txt == "" {
		txt = "Note"
	}
	var w, h float64
	if f.Measurer != nil {
		m := f.Measurer.MeasureText(txt, fontSpec)
		w, h = m.Width, m.Height
	} else {
		w = float64(len([]rune(txt))) * sz * 0.6
		h = sz * 1.25
	}
	padX, padY := 6.0, 3.0
	rect := gfx.Rect{X: pt.X - padX, Y: pt.Y - h/2 - padY, W: w + 2*padX, H: h + 2*padY}
	return rect, pt, fontSpec, true
}

func (textAnnotationSpec) Paint(p gfx.Painter, ov Overlay, f OverlayFrame, selected, hovered, _ bool) {
	rect, pt, fontSpec, ok := textBoxRect(ov, f)
	if !ok {
		return
	}
	col, lw, _, _ := resolveStyle(ov, f, hovered)
	txt := ov.Text
	if txt == "" {
		txt = "Note"
	}
	bg := f.BGColor.WithAlphaFrac(0.85)
	border := gfx.Color(0)
	if selected || hovered {
		border = col
	}
	p.RoundRectPanel(rect, 3, bg, border, lw)
	p.DrawText(txt, pt, fontSpec, col, gfx.AlignLeft, gfx.BaselineMiddle)
}

func (textAnnotationSpec) HitTest(ov Overlay, f OverlayFrame, pt gfx.Point) (int, bool) {
	rect, _, _, ok := textBoxRect(ov, f)
	if !ok {
		return -1, false
	}
	if rect.Contains(pt) {
		return 0, true
	}
	return -1, false
}

func (textAnnotationSpec) ApplyDrag(ov Overlay, f OverlayFrame, handle int, startOv Overlay, startPt, curPt gfx.Point) (Overlay, SnapResult) {
	return defaultApplyDrag(ov, f, handle, startOv, startPt, curPt)
}
