package render

import (
	"slices"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
)

// NSGoPainter streams gfx.Painter commands directly into a *core.Drawing with
// zero intermediate Tape buffering on the live screen hot path.
// Batches rects into a single path to keep recorded DrawOp count low, caches
// line-dash state to avoid slices.Clone heap escapes in SetLineDash, and uses
// native line joins.
type NSGoPainter struct {
	d                                                             *core.Drawing
	dashBuf                                                       []float32
	dashActive                                                    bool
	dashLen                                                       int
	lastJoin                                                      gfx.LineJoin
	dashKnown, joinKnown                                          bool
	fillKnown, strokeKnown, widthKnown, alignKnown, baselineKnown bool
	lastFill, lastStroke                                          gfx.Color
	lastWidth                                                     float32
	lastAlign                                                     core.TextAlign
	lastBaseline                                                  core.TextBaseline
	pendingClip                                                   gfx.Rect
	clipMargin                                                    float64
	clipStart                                                     int
	clipPending                                                   bool
}

// NewNSGoPainter wraps d for direct screen recording.
func NewNSGoPainter(d *core.Drawing) *NSGoPainter {
	p := &NSGoPainter{}
	p.Reset(d)
	return p
}

// Reset rebinds the painter to d without reallocating the dash cache buffer.
func (p *NSGoPainter) Reset(d *core.Drawing) {
	p.d = d
	p.clipPending = false
	p.clearState()
}

func (p *NSGoPainter) clearState() {
	p.fillKnown, p.strokeKnown, p.widthKnown, p.alignKnown, p.baselineKnown = false, false, false, false, false
	p.dashKnown, p.joinKnown = false, false
	p.dashActive = false
	p.dashLen = 0
	p.lastJoin = gfx.JoinMiter
}

// Save pushes transform, clip, and drawing state.
func (p *NSGoPainter) Save() {
	p.flushClip()
	p.d.Save()
	p.clearState()
}

// Restore pops the saved state and resets local dash cache tracking.
func (p *NSGoPainter) Restore() {
	// A deferred clip that was never needed must not escape this save/restore scope.
	p.clipPending = false
	p.d.Restore()
	p.clearState()
}

// Translate shifts subsequent drawing coordinates by (dx, dy).
func (p *NSGoPainter) Translate(dx, dy float64) {
	p.flushClip()
	p.d.Translate(float32(dx), float32(dy))
}

// ClipRect intersects the active clip region with axis-aligned rectangle r.
func (p *NSGoPainter) ClipRect(r gfx.Rect) {
	p.flushClip()
	p.d.BeginPath().Rect(float32(r.X), float32(r.Y), float32(r.W), float32(r.H)).Clip()
}

// Omit the native layer when every tail primitive stays inside the pane.
func (p *NSGoPainter) deferTailClip(r gfx.Rect, pixelWidth float64) {
	p.flushClip()
	p.pendingClip = r
	p.clipMargin = max(pixelWidth, .01)
	p.clipStart = len(p.d.Ops)
	p.clipPending = true
}

func (p *NSGoPainter) flushClip() {
	if !p.clipPending {
		return
	}
	p.clipPending = false
	// Direct2D blends clipped primitives in a separate layer. Move the clip
	// ahead of this pane's unbound ops to preserve alpha blending order.
	n := len(p.d.Ops)
	p.ClipRect(p.pendingClip)
	p.d.Ops = slices.Insert(p.d.Ops[:n], p.clipStart, p.d.Ops[n:]...)
}

func (p *NSGoPainter) checkClipBounds(x0, y0, x1, y1, strokePad float64) {
	if !p.clipPending {
		return
	}
	r := p.pendingClip
	m := p.clipMargin + strokePad
	if !(x0-m >= r.X && y0-m >= r.Y && x1+m <= r.Right() && y1+m <= r.Bottom()) {
		p.flushClip()
	}
}

func (p *NSGoPainter) checkClipRects(rects []gfx.Rect, pad float64) {
	if p.clipPending {
		for _, r := range rects {
			p.checkClipBounds(min(r.X, r.Right()), min(r.Y, r.Bottom()), max(r.X, r.Right()), max(r.Y, r.Bottom()), pad)
		}
	}
}

func (p *NSGoPainter) syncDash(dash []float64) {
	if len(dash) == 0 {
		if !p.dashKnown || p.dashActive {
			p.d.SetLineDash()
			p.dashKnown = true
			p.dashActive = false
			p.dashLen = 0
		}
		return
	}
	if p.dashKnown && p.dashActive && p.dashLen == len(dash) {
		same := true
		for i, v := range dash {
			if p.dashBuf[i] != float32(v) {
				same = false
				break
			}
		}
		if same {
			return
		}
	}
	if cap(p.dashBuf) < len(dash) {
		p.dashBuf = make([]float32, len(dash))
	} else {
		p.dashBuf = p.dashBuf[:len(dash)]
	}
	for i, v := range dash {
		p.dashBuf[i] = float32(v)
	}
	p.d.SetLineDash(p.dashBuf...)
	p.dashKnown = true
	p.dashActive = true
	p.dashLen = len(dash)
}

func (p *NSGoPainter) fill(c gfx.Color) {
	if !p.fillKnown || p.lastFill != c {
		p.d.SetFillColor(core.Color(c))
		p.fillKnown, p.lastFill = true, c
	}
}

func (p *NSGoPainter) stroke(c gfx.Color, width float64) {
	if !p.strokeKnown || p.lastStroke != c {
		p.d.SetStrokeColor(core.Color(c))
		p.strokeKnown, p.lastStroke = true, c
	}
	w := float32(width)
	if !p.widthKnown || p.lastWidth != w {
		p.d.SetLineWidth(w)
		p.widthKnown, p.lastWidth = true, w
	}
}

// FillRects emits all rects in one BeginPath().Rect()...Fill() batch, recording
// N+2 DrawOps instead of 4 per core.Drawing.FillRect call.
func (p *NSGoPainter) FillRects(c gfx.Color, rects []gfx.Rect) {
	if c.Alpha() == 0 || len(rects) == 0 {
		return
	}
	p.checkClipRects(rects, 0)
	p.fill(c)
	p.d.BeginPath()
	for _, r := range rects {
		if r.W == 0 || r.H == 0 {
			continue
		}
		p.d.Rect(float32(r.X), float32(r.Y), float32(r.W), float32(r.H))
	}
	p.d.Fill()
}

// StrokeSegments emits all segments in a single batched path stroke.
func (p *NSGoPainter) StrokeSegments(c gfx.Color, width float64, dash []float64, segs []gfx.Segment) {
	if c.Alpha() == 0 || width <= 0 || len(segs) == 0 {
		return
	}
	if p.clipPending {
		for _, s := range segs {
			p.checkClipBounds(min(s.X1, s.X2), min(s.Y1, s.Y2), max(s.X1, s.X2), max(s.Y1, s.Y2), width)
		}
	}
	p.syncDash(dash)
	p.stroke(c, width)
	p.d.BeginPath()
	for _, s := range segs {
		p.d.MoveTo(float32(s.X1), float32(s.Y1)).LineTo(float32(s.X2), float32(s.Y2))
	}
	p.d.Stroke()
}

// StrokePolyline emits a continuous polyline with explicit LineJoin.
func (p *NSGoPainter) StrokePolyline(c gfx.Color, width float64, dash []float64, join gfx.LineJoin, pts []gfx.Point) {
	if c.Alpha() == 0 || width <= 0 || len(pts) < 2 {
		return
	}
	if p.clipPending {
		// Two-point tail connectors have no join or protruding miter. For
		// longer paths keep the original clip without guessing their bounds.
		if len(pts) != 2 {
			p.flushClip()
		} else {
			a, b := pts[0], pts[1]
			p.checkClipBounds(min(a.X, b.X), min(a.Y, b.Y), max(a.X, b.X), max(a.Y, b.Y), width/2)
		}
	}
	p.syncDash(dash)
	if !p.joinKnown || join != p.lastJoin {
		var cj core.LineJoin
		switch join {
		case gfx.JoinRound:
			cj = core.JoinRound
		case gfx.JoinBevel:
			cj = core.JoinBevel
		default:
			cj = core.JoinMiter
		}
		p.d.SetLineJoin(cj)
		p.joinKnown, p.lastJoin = true, join
	}
	p.stroke(c, width)
	p.d.BeginPath()
	p.d.MoveTo(float32(pts[0].X), float32(pts[0].Y))
	for _, pt := range pts[1:] {
		p.d.LineTo(float32(pt.X), float32(pt.Y))
	}
	p.d.Stroke()
}

// FillPolygon emits a closed filled polygon.
func (p *NSGoPainter) FillPolygon(c gfx.Color, pts []gfx.Point) {
	if c.Alpha() == 0 || len(pts) < 3 {
		return
	}
	if p.clipPending {
		for _, pt := range pts {
			p.checkClipBounds(pt.X, pt.Y, pt.X, pt.Y, 0)
		}
	}
	p.fill(c)
	p.d.BeginPath()
	p.d.MoveTo(float32(pts[0].X), float32(pts[0].Y))
	for _, pt := range pts[1:] {
		p.d.LineTo(float32(pt.X), float32(pt.Y))
	}
	p.d.ClosePath().Fill()
}

// RoundRectPanel emits a rounded rectangle panel with optional fill and stroke.
func (p *NSGoPainter) RoundRectPanel(rect gfx.Rect, radius float64, fill gfx.Color, stroke gfx.Color, strokeWidth float64) {
	if rect.Empty() {
		return
	}
	doFill := fill.Alpha() > 0
	doStroke := stroke.Alpha() > 0 && strokeWidth > 0
	if !doFill && !doStroke {
		return
	}
	pad := 0.0
	if doStroke {
		pad = strokeWidth
	}
	p.checkClipBounds(rect.X, rect.Y, rect.Right(), rect.Bottom(), pad)
	p.d.BeginPath()
	if radius > 0 {
		p.d.RoundRect(float32(rect.X), float32(rect.Y), float32(rect.W), float32(rect.H), float32(radius))
	} else {
		p.d.Rect(float32(rect.X), float32(rect.Y), float32(rect.W), float32(rect.H))
	}
	if doFill {
		p.fill(fill)
		p.d.Fill()
	}
	if doStroke {
		p.syncDash(nil)
		p.stroke(stroke, strokeWidth)
		p.d.Stroke()
	}
}

// DrawText emits a single-line text operation with explicit alignment and baseline.
func (p *NSGoPainter) DrawText(txt string, pos gfx.Point, spec gfx.FontSpec, c gfx.Color, align gfx.TextAlign, baseline gfx.TextBaseline) {
	if txt == "" || c.Alpha() == 0 {
		return
	}
	p.flushClip() // Text bounds depend on native glyph metrics.
	var ca core.TextAlign
	switch align {
	case gfx.AlignCenter:
		ca = core.TextAlignCenter
	case gfx.AlignRight:
		ca = core.TextAlignEnd
	default:
		ca = core.TextAlignStart
	}
	var cb core.TextBaseline
	switch baseline {
	case gfx.BaselineTop:
		cb = core.BaselineTop
	case gfx.BaselineMiddle:
		cb = core.BaselineMiddle
	case gfx.BaselineBottom:
		cb = core.BaselineBottom
	default:
		cb = core.BaselineAlphabetic
	}
	fSize := spec.Size
	if fSize <= 0 {
		fSize = 11
	}
	fWeight := core.FontWeight(spec.Weight)
	if fWeight == 0 {
		fWeight = core.FontWeight(gfx.WeightNormal)
	}
	p.fill(c)
	if !p.alignKnown || p.lastAlign != ca {
		p.d.SetTextAlign(ca)
		p.alignKnown, p.lastAlign = true, ca
	}
	if !p.baselineKnown || p.lastBaseline != cb {
		p.d.SetTextBaseline(cb)
		p.baselineKnown, p.lastBaseline = true, cb
	}
	p.d.FillText(txt, float32(pos.X), float32(pos.Y), core.Font{Size: core.Points(fSize), Weight: fWeight})
}

// ScopeTextMeasurer adapts (*core.Scope).MeasureText to gfx.TextMeasurer,
// sharing NSGo's 2-generation 1024-entry TextMetricsCache.
type ScopeTextMeasurer struct {
	Scope     *core.Scope
	Untracked bool
}

// MeasureText measures text in logical points; wraps Scope.MeasureText in
// core.Untracked when Untracked is true (required for HitTest and non-reactive callers).
func (m ScopeTextMeasurer) MeasureText(text string, spec gfx.FontSpec) gfx.TextMetrics {
	fSize := spec.Size
	if fSize <= 0 {
		fSize = 11
	}
	fWeight := core.FontWeight(spec.Weight)
	if fWeight == 0 {
		fWeight = core.FontWeight(gfx.WeightNormal)
	}
	if m.Scope == nil {
		// Deterministic fallback for headless/unmounted tests without a Scope.
		return gfx.TextMetrics{
			Width:   fallbackTextWidth(text, fSize),
			Height:  fSize * 1.2,
			Ascent:  fSize * 0.9,
			Descent: fSize * 0.3,
		}
	}
	font := core.Font{Size: core.Points(fSize), Weight: fWeight}
	var tm core.TextMetrics
	if m.Untracked {
		tm = core.Untracked(m.Scope, func() core.TextMetrics {
			return m.Scope.MeasureText(text, font)
		})
	} else {
		tm = m.Scope.MeasureText(text, font)
	}
	return gfx.TextMetrics{
		Width:   float64(tm.Width),
		Height:  float64(tm.LineHeight),
		Ascent:  float64(tm.Ascent),
		Descent: float64(tm.Descent),
	}
}

// disjointStrokeRects requires enough physical-pixel clearance that even
// antialiased stroke edges cannot share pixels. The input is in X order.
func disjointStrokeRects(rects []gfx.Rect, width float64) bool {
	if len(rects) < 2 || width <= 0 {
		return false
	}
	for i, r := range rects {
		if r.Empty() || (i > 0 && r.X-(rects[i-1].X+rects[i-1].W) < 2*width) {
			return false
		}
	}
	return true
}

func (p *NSGoPainter) strokeRects(c gfx.Color, width float64, rects []gfx.Rect) {
	if len(rects) == 0 || c.Alpha() == 0 || width <= 0 {
		return
	}
	p.checkClipRects(rects, width)
	p.d.BeginPath()
	for _, r := range rects {
		p.d.Rect(float32(r.X), float32(r.Y), float32(r.W), float32(r.H))
	}
	p.syncDash(nil)
	p.stroke(c, width)
	p.d.Stroke()
}
