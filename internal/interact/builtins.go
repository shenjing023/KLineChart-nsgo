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

var (
	defaultDash    = []float64{5, 3}
	channelMidDash = []float64{4, 3}
	fibRatios      = [...]float64{0, 0.236, 0.382, 0.5, 0.618, 0.786, 1.0}
)

func registerBuiltins(r *Registry) {
	specs := []OverlaySpec{
		axisLineSpec{kind: KindHorizontalLine, mode: axisLineHorizontal},
		axisLineSpec{kind: KindVerticalLine, mode: axisLineVertical},
		trendLineSpec{kind: KindTrendLine},
		trendLineSpec{kind: KindRayLine, ray: true},
		trendLineSpec{kind: KindExtendedLine, extended: true},
		axisLineSpec{kind: KindHorizontalRay, mode: axisLineHorizontalRay},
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
			dash = defaultDash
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

func resolvePoints(ov Overlay, f OverlayFrame, dst []gfx.Point) int {
	n := min(len(ov.Points), len(dst))
	for i := range n {
		pt, ok := f.AnchorToScreen(ov.Points[i])
		if !ok {
			return i
		}
		dst[i] = pt
	}
	return n
}

func paintHandles(p gfx.Painter, pts []gfx.Point, col, bg gfx.Color) {
	const r = 3.5
	for _, pt := range pts {
		p.RoundRectPanel(gfx.Rect{X: pt.X - r, Y: pt.Y - r, W: 2 * r, H: 2 * r}, r, bg, col, 1.5)
	}
}

func hitTestHandles(pts []gfx.Point, target gfx.Point) (int, bool) {
	for i, pt := range pts {
		if withinRadius(pt.X-target.X, pt.Y-target.Y, handleHitRadius) {
			return i, true
		}
	}
	return -1, false
}

func withinRadius(dx, dy, radius float64) bool {
	return dx*dx+dy*dy <= radius*radius
}

func pointSegDist(p, a, b gfx.Point) float64 {
	dx, dy := b.X-a.X, b.Y-a.Y
	lenSq := dx*dx + dy*dy
	if lenSq < 1e-9 {
		return math.Hypot(p.X-a.X, p.Y-a.Y)
	}
	t := max(0, min(1, ((p.X-a.X)*dx+(p.Y-a.Y)*dy)/lenSq))
	return math.Hypot(p.X-(a.X+t*dx), p.Y-(a.Y+t*dy))
}

type defaultDrag struct{}

func (defaultDrag) ApplyDrag(ov Overlay, f OverlayFrame, handle int, startOv Overlay, startPt, curPt gfx.Point) (Overlay, SnapResult) {
	out := ov.Clone()
	if handle >= 0 && handle < len(out.Points) {
		snap := f.SnapPoint(curPt)
		if snap.Valid {
			out.Points[handle] = snap.Anchor
		}
		return out, snap
	}
	// Whole-body drag: shift every point using OverlayFrame.ShiftAnchor so
	// anchors crossing between real bars and future whitespace stay aligned.
	var deltaBars int
	s0, ok0 := f.Layout.Time.SlotAt(startPt.X - (f.Layout.PlotLeft - f.OffsetX))
	s1, ok1 := f.Layout.Time.SlotAt(curPt.X - (f.Layout.PlotLeft - f.OffsetX))
	if ok0 && ok1 {
		deltaBars = s1 - s0
	} else {
		u0 := f.Layout.Time.U(startPt.X - (f.Layout.PlotLeft - f.OffsetX))
		u1 := f.Layout.Time.U(curPt.X - (f.Layout.PlotLeft - f.OffsetX))
		deltaBars = int(math.Round(u1 - u0))
	}
	deltaVal := f.Scale.ValueAt(curPt.Y, f.Axis.Top, f.Axis.Bottom) - f.Scale.ValueAt(startPt.Y, f.Axis.Top, f.Axis.Bottom)
	for i := range out.Points {
		if i < len(startOv.Points) {
			out.Points[i] = f.ShiftAnchor(startOv.Points[i], deltaBars, deltaVal)
		}
	}
	return out, SnapResult{}
}

// 1/2/6. HorizontalLine, VerticalLine, HorizontalRay
type axisLineMode uint8

const (
	axisLineHorizontal axisLineMode = iota
	axisLineVertical
	axisLineHorizontalRay
)

type axisLineSpec struct {
	defaultDrag
	kind string
	mode axisLineMode
}

func (s axisLineSpec) Kind() string      { return s.kind }
func (axisLineSpec) MinPoints() int      { return 1 }
func (axisLineSpec) MaxPoints() int      { return 1 }
func (axisLineSpec) UnboundedTime() bool { return true }

func (s axisLineSpec) Paint(p gfx.Painter, ov Overlay, f OverlayFrame, selected, hovered, _ bool) {
	if len(ov.Points) < 1 {
		return
	}
	col, lw, dash, _ := resolveStyle(ov, f, hovered)
	switch s.mode {
	case axisLineHorizontal:
		y := f.Pixel.StrokeY(f.Scale.Y(ov.Points[0].Value, f.Axis.Top, f.Axis.Bottom))
		if !data.Finite(y) {
			return
		}
		x0, x1 := f.Layout.PlotLeft-f.OffsetX, f.Layout.PlotRight()-f.OffsetX
		p.StrokeSegments(col, lw, dash, []gfx.Segment{{X1: x0, Y1: y, X2: x1, Y2: y}})
		if selected {
			if pt, ok := f.AnchorToScreen(ov.Points[0]); ok {
				paintHandles(p, []gfx.Point{{X: pt.X, Y: y}}, col, f.BGColor)
			}
		}
	case axisLineVertical:
		pt, ok := f.AnchorToScreen(ov.Points[0])
		if !ok {
			return
		}
		x := f.Pixel.StrokeX(pt.X)
		p.StrokeSegments(col, lw, dash, []gfx.Segment{{X1: x, Y1: f.Axis.Top, X2: x, Y2: f.Axis.Bottom}})
		if selected {
			paintHandles(p, []gfx.Point{{X: x, Y: (f.Axis.Top + f.Axis.Bottom) / 2}}, col, f.BGColor)
		}
	case axisLineHorizontalRay:
		pt, ok := f.AnchorToScreen(ov.Points[0])
		if !ok {
			return
		}
		y := f.Pixel.StrokeY(pt.Y)
		x1 := f.Layout.PlotRight() - f.OffsetX
		if x1 > pt.X {
			p.StrokeSegments(col, lw, dash, []gfx.Segment{{X1: pt.X, Y1: y, X2: x1, Y2: y}})
		}
		if selected {
			paintHandles(p, []gfx.Point{{X: pt.X, Y: y}}, col, f.BGColor)
		}
	}
}

func (s axisLineSpec) HitTest(ov Overlay, f OverlayFrame, pt gfx.Point) (int, bool) {
	if len(ov.Points) < 1 {
		return -1, false
	}
	switch s.mode {
	case axisLineHorizontal:
		y := f.Scale.Y(ov.Points[0].Value, f.Axis.Top, f.Axis.Bottom)
		if ap, ok := f.AnchorToScreen(ov.Points[0]); ok && withinRadius(pt.X-ap.X, pt.Y-y, handleHitRadius) {
			return 0, true
		}
		if math.Abs(pt.Y-y) <= lineHitRadius && pt.X >= f.Layout.PlotLeft && pt.X <= f.Layout.PlotRight() {
			return -1, true
		}
	case axisLineVertical:
		ap, ok := f.AnchorToScreen(ov.Points[0])
		if !ok {
			return -1, false
		}
		midY := (f.Axis.Top + f.Axis.Bottom) / 2
		if withinRadius(pt.X-ap.X, pt.Y-midY, handleHitRadius) {
			return 0, true
		}
		if math.Abs(pt.X-ap.X) <= lineHitRadius && pt.Y >= f.Axis.Top && pt.Y <= f.Axis.Bottom {
			return -1, true
		}
	case axisLineHorizontalRay:
		ap, ok := f.AnchorToScreen(ov.Points[0])
		if !ok {
			return -1, false
		}
		if withinRadius(pt.X-ap.X, pt.Y-ap.Y, handleHitRadius) {
			return 0, true
		}
		if pt.X >= ap.X-lineHitRadius && pt.X <= f.Layout.PlotRight() && math.Abs(pt.Y-ap.Y) <= lineHitRadius {
			return -1, true
		}
	}
	return -1, false
}

// 3/4/5. TrendLine, RayLine, ExtendedLine
type trendLineSpec struct {
	defaultDrag
	kind     string
	ray      bool
	extended bool
}

func (s trendLineSpec) Kind() string        { return s.kind }
func (trendLineSpec) MinPoints() int        { return 2 }
func (trendLineSpec) MaxPoints() int        { return 2 }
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
	var pts [2]gfx.Point
	n := resolvePoints(ov, f, pts[:])
	if n == 0 {
		return
	}
	col, lw, dash, _ := resolveStyle(ov, f, hovered)
	if n == 2 {
		if e0, e1, ok := s.endpoints(pts[0], pts[1], f); ok {
			p.StrokeSegments(col, lw, dash, []gfx.Segment{{X1: e0.X, Y1: e0.Y, X2: e1.X, Y2: e1.Y}})
		}
	}
	if selected || draft {
		paintHandles(p, pts[:n], col, f.BGColor)
	}
}

func (s trendLineSpec) HitTest(ov Overlay, f OverlayFrame, pt gfx.Point) (int, bool) {
	var pts [2]gfx.Point
	if resolvePoints(ov, f, pts[:]) < 2 {
		return -1, false
	}
	if h, ok := hitTestHandles(pts[:], pt); ok {
		return h, true
	}
	e0, e1, ok := s.endpoints(pts[0], pts[1], f)
	if !ok {
		return -1, false
	}
	if pointSegDist(pt, e0, e1) <= lineHitRadius {
		return -1, true
	}
	return -1, false
}

// 7. Rectangle
type rectangleSpec struct{ defaultDrag }

func (rectangleSpec) Kind() string        { return KindRectangle }
func (rectangleSpec) MinPoints() int      { return 2 }
func (rectangleSpec) MaxPoints() int      { return 2 }
func (rectangleSpec) UnboundedTime() bool { return false }

func (rectangleSpec) Paint(p gfx.Painter, ov Overlay, f OverlayFrame, selected, hovered, draft bool) {
	var pts [2]gfx.Point
	n := resolvePoints(ov, f, pts[:])
	if n == 0 {
		return
	}
	col, lw, _, fillAlpha := resolveStyle(ov, f, hovered)
	if n == 2 {
		r := gfx.Rect{X: min(pts[0].X, pts[1].X), Y: min(pts[0].Y, pts[1].Y), W: math.Abs(pts[1].X - pts[0].X), H: math.Abs(pts[1].Y - pts[0].Y)}
		fill := gfx.Color(0)
		if !hovered {
			fill = col.WithAlphaFrac(fillAlpha)
		}
		p.RoundRectPanel(r, 0, fill, col, lw)
	}
	if selected || draft {
		paintHandles(p, pts[:n], col, f.BGColor)
	}
}

func (rectangleSpec) HitTest(ov Overlay, f OverlayFrame, pt gfx.Point) (int, bool) {
	var pts [2]gfx.Point
	if resolvePoints(ov, f, pts[:]) < 2 {
		return -1, false
	}
	if h, ok := hitTestHandles(pts[:], pt); ok {
		return h, true
	}
	r := gfx.Rect{X: min(pts[0].X, pts[1].X) - lineHitRadius, Y: min(pts[0].Y, pts[1].Y) - lineHitRadius, W: math.Abs(pts[1].X-pts[0].X) + 2*lineHitRadius, H: math.Abs(pts[1].Y-pts[0].Y) + 2*lineHitRadius}
	if r.Contains(pt) {
		return -1, true
	}
	return -1, false
}

// 8. ParallelChannel (3 points: base line p0-p1, parallel line through p2)
type parallelChannelSpec struct{ defaultDrag }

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
	t := ((p2.X-p0.X)*dx + (p2.Y-p0.Y)*dy) / len2
	ox := p2.X - (p0.X + t*dx)
	oy := p2.Y - (p0.Y + t*dy)
	return gfx.Point{X: p0.X + ox, Y: p0.Y + oy}, gfx.Point{X: p1.X + ox, Y: p1.Y + oy}
}

func (parallelChannelSpec) Paint(p gfx.Painter, ov Overlay, f OverlayFrame, selected, hovered, draft bool) {
	var pts [3]gfx.Point
	n := resolvePoints(ov, f, pts[:])
	if n == 0 {
		return
	}
	col, lw, dash, fillAlpha := resolveStyle(ov, f, hovered)
	if n == 2 {
		p.StrokeSegments(col, lw, dash, []gfx.Segment{{X1: pts[0].X, Y1: pts[0].Y, X2: pts[1].X, Y2: pts[1].Y}})
	} else if n == 3 {
		q0, q1 := channelOffsets(pts[0], pts[1], pts[2])
		poly := [4]gfx.Point{pts[0], pts[1], q1, q0}
		if !hovered {
			p.FillPolygon(col.WithAlphaFrac(fillAlpha), poly[:])
		}
		edges := [2]gfx.Segment{
			{X1: pts[0].X, Y1: pts[0].Y, X2: pts[1].X, Y2: pts[1].Y},
			{X1: q0.X, Y1: q0.Y, X2: q1.X, Y2: q1.Y},
		}
		p.StrokeSegments(col, lw, dash, edges[:])
		mid := [1]gfx.Segment{{
			X1: (pts[0].X + q0.X) / 2, Y1: (pts[0].Y + q0.Y) / 2,
			X2: (pts[1].X + q1.X) / 2, Y2: (pts[1].Y + q1.Y) / 2,
		}}
		if !hovered {
			p.StrokeSegments(col.WithAlphaFrac(0.6), 1.0, channelMidDash, mid[:])
		}
	}
	if selected || draft {
		paintHandles(p, pts[:n], col, f.BGColor)
	}
}

func (parallelChannelSpec) HitTest(ov Overlay, f OverlayFrame, pt gfx.Point) (int, bool) {
	var pts [3]gfx.Point
	if resolvePoints(ov, f, pts[:]) < 3 {
		return -1, false
	}
	if h, ok := hitTestHandles(pts[:], pt); ok {
		return h, true
	}
	q0, q1 := channelOffsets(pts[0], pts[1], pts[2])
	if pointSegDist(pt, pts[0], pts[1]) <= lineHitRadius || pointSegDist(pt, q0, q1) <= lineHitRadius {
		return -1, true
	}
	return -1, false
}

// 9. FibonacciRetracement
type fibSpec struct{ defaultDrag }

func (fibSpec) Kind() string        { return KindFibonacciRetracement }
func (fibSpec) MinPoints() int      { return 2 }
func (fibSpec) MaxPoints() int      { return 2 }
func (fibSpec) UnboundedTime() bool { return false }

func (fibSpec) Paint(p gfx.Painter, ov Overlay, f OverlayFrame, selected, hovered, draft bool) {
	var pts [2]gfx.Point
	n := resolvePoints(ov, f, pts[:])
	if n == 0 {
		return
	}
	col, lw, dash, _ := resolveStyle(ov, f, hovered)
	if n == 2 {
		x0, x1 := min(pts[0].X, pts[1].X), max(pts[0].X, pts[1].X)
		v0, v1 := ov.Points[0].Value, ov.Points[1].Value
		var segs [len(fibRatios)]gfx.Segment
		segCount := 0
		fontSpec := gfx.FontSpec{Size: 10.5, Weight: gfx.WeightNormal}
		for _, r := range fibRatios {
			val := v1 + (v0-v1)*r
			y := f.Pixel.StrokeY(f.Scale.Y(val, f.Axis.Top, f.Axis.Bottom))
			if !data.Finite(y) {
				continue
			}
			segs[segCount] = gfx.Segment{X1: x0, Y1: y, X2: x1, Y2: y}
			segCount++
			if !hovered {
				lbl := strconv.FormatFloat(r*100, 'f', 1, 64) + "% (" + strconv.FormatFloat(val, 'f', f.Precision, 64) + ")"
				p.DrawText(lbl, gfx.Point{X: x0 + 4, Y: y - 7}, fontSpec, col, gfx.AlignLeft, gfx.BaselineMiddle)
			}
		}
		if segCount > 0 {
			p.StrokeSegments(col, lw, dash, segs[:segCount])
		}
	}
	if selected || draft {
		paintHandles(p, pts[:n], col, f.BGColor)
	}
}

func (fibSpec) HitTest(ov Overlay, f OverlayFrame, pt gfx.Point) (int, bool) {
	var pts [2]gfx.Point
	if resolvePoints(ov, f, pts[:]) < 2 {
		return -1, false
	}
	if h, ok := hitTestHandles(pts[:], pt); ok {
		return h, true
	}
	x0, x1 := min(pts[0].X, pts[1].X), max(pts[0].X, pts[1].X)
	if pt.X < x0-lineHitRadius || pt.X > x1+lineHitRadius {
		return -1, false
	}
	v0, v1 := ov.Points[0].Value, ov.Points[1].Value
	for _, r := range fibRatios {
		y := f.Scale.Y(v1+(v0-v1)*r, f.Axis.Top, f.Axis.Bottom)
		if data.Finite(y) && math.Abs(pt.Y-y) <= lineHitRadius {
			return -1, true
		}
	}
	return -1, false
}

// 10. TextAnnotation
type textAnnotationSpec struct{ defaultDrag }

func (textAnnotationSpec) Kind() string        { return KindTextAnnotation }
func (textAnnotationSpec) MinPoints() int      { return 1 }
func (textAnnotationSpec) MaxPoints() int      { return 1 }
func (textAnnotationSpec) UnboundedTime() bool { return false }

func textBoxRect(ov Overlay, f OverlayFrame) (gfx.Rect, gfx.Point, gfx.FontSpec, string, bool) {
	if len(ov.Points) < 1 {
		return gfx.Rect{}, gfx.Point{}, gfx.FontSpec{}, "", false
	}
	pt, ok := f.AnchorToScreen(ov.Points[0])
	if !ok {
		return gfx.Rect{}, gfx.Point{}, gfx.FontSpec{}, "", false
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
	return rect, pt, fontSpec, txt, true
}

func (textAnnotationSpec) Paint(p gfx.Painter, ov Overlay, f OverlayFrame, selected, hovered, _ bool) {
	rect, pt, fontSpec, txt, ok := textBoxRect(ov, f)
	if !ok {
		return
	}
	col, lw, _, _ := resolveStyle(ov, f, hovered)
	if hovered {
		p.RoundRectPanel(rect, 3, 0, col, lw)
		return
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
	rect, _, _, _, ok := textBoxRect(ov, f)
	if !ok {
		return -1, false
	}
	if rect.Contains(pt) {
		return 0, true
	}
	return -1, false
}
