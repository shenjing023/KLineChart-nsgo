package raster

import (
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"math"
	"sync"

	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// Export bounds enforced identically across all offscreen render paths.
const (
	MinWidth   = 136
	MinHeight  = 140
	MaxDim     = 4096
	MaxPixels  = 16_000_000
	DefaultW   = 1280
	DefaultH   = 720
	miterLimit = 4.0
)

// ErrInvalidExport reports out-of-range dimensions, invalid pixel ratio, or pixel budget overflow.
var ErrInvalidExport = errors.New("invalid export dimensions or pixel ratio")

// ResolveParams validates and clamps offscreen export dimensions and pixel ratio.
func ResolveParams(width, height, fallbackW, fallbackH int, pixelRatio float64) (w, h int, ratio float64, err error) {
	w = width
	if w <= 0 {
		if fallbackW > 0 {
			w = fallbackW
		} else {
			w = DefaultW
		}
	}
	h = height
	if h <= 0 {
		if fallbackH > 0 {
			h = fallbackH
		} else {
			h = DefaultH
		}
	}
	if w > MaxDim || h > MaxDim {
		return 0, 0, 0, ErrInvalidExport
	}
	w = max(MinWidth, w)
	h = max(MinHeight, h)

	ratio = pixelRatio
	if ratio == 0 {
		ratio = 1.0
	}
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < 0 || ratio > 3.0 {
		return 0, 0, 0, ErrInvalidExport
	}
	if ratio < 1.0 {
		ratio = 1.0
	}
	physW := int64(math.Round(float64(w) * ratio))
	physH := int64(math.Round(float64(h) * ratio))
	if physW <= 0 || physH <= 0 || physW*physH > MaxPixels {
		return 0, 0, 0, ErrInvalidExport
	}
	return w, h, ratio, nil
}

type state struct {
	tx   float64
	ty   float64
	clip image.Rectangle
}

type rgba8 struct {
	r, g, b, a uint8
}

func unpackColor(c gfx.Color) rgba8 {
	r, g, b, a := c.RGBA8()
	return rgba8{r: r, g: g, b: b, a: a}
}

type session struct {
	dst          *image.RGBA
	scale        float64
	fonts        *FontEngine
	faces        *faceSet
	cur          state
	stack        []state
	ras          vector.Rasterizer
	mask         image.Alpha
	textMask     image.Alpha
	polyBuf      []gfx.Point
	dashBuf      []float64
	rowBuf       []byte
	strokeMask   image.Alpha
	strokeActive bool
}

// Rasterize replays an immutable gfx.Tape into a freshly allocated RGBA image
// while pooling rasterizer and alpha scratch buffers across all commands in the session.
func Rasterize(tape *gfx.Tape, width, height int, pixelRatio float64, fonts *FontEngine) *image.RGBA {
	pw, ph, ratio := physicalSize(width, height, pixelRatio)
	dst := image.NewRGBA(image.Rect(0, 0, pw, ph))
	replayFrame(dst, tape, width, height, ratio, fonts)
	return dst
}

func physicalSize(width, height int, ratio float64) (int, int, float64) {
	if ratio <= 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0) {
		ratio = 1
	}
	return max(1, int(math.Round(float64(width)*ratio))), max(1, int(math.Round(float64(height)*ratio))), ratio
}

// A bounded private image pool is used only while synchronously encoding PNG.
// Independent image exports and immutable Prepared tapes never borrow it.
var imagePool sync.Pool
var imageLeaseSlots = make(chan struct{}, 2)

// WithRasterized renders into a bounded leased image for the synchronous consumer.
func WithRasterized(tape *gfx.Tape, width, height int, ratio float64, fonts *FontEngine, consume func(*image.RGBA) error) error {
	pw, ph, ratio := physicalSize(width, height, ratio)
	var dst *image.RGBA
	leased := false
	if pw*ph <= 4_000_000 {
		select {
		case imageLeaseSlots <- struct{}{}:
			leased = true
			if v := imagePool.Get(); v != nil {
				dst = v.(*image.RGBA)
			}
		default:
		}
	}
	if dst == nil || cap(dst.Pix) < pw*ph*4 {
		dst = image.NewRGBA(image.Rect(0, 0, pw, ph))
	} else {
		dst.Rect = image.Rect(0, 0, pw, ph)
		dst.Stride = pw * 4
		dst.Pix = dst.Pix[:pw*ph*4]
		if _, opaque := fullBackground(tape, width, height); !opaque {
			clear(dst.Pix)
		}
	}
	defer func() {
		if leased {
			if cap(dst.Pix) <= 4_000_000*4 {
				imagePool.Put(dst)
			}
			<-imageLeaseSlots
		}
	}()
	replayFrame(dst, tape, width, height, ratio, fonts)
	return consume(dst)
}

// A full-canvas first rectangle is replayed over every rounded physical
// pixel. Only an opaque one can replace clearing a reused destination.
func fullBackground(tape *gfx.Tape, w, h int) (gfx.Color, bool) {
	if tape == nil || len(tape.Ops) == 0 {
		return 0, false
	}
	op := tape.Ops[0]
	if op.Kind == gfx.OpFillRects && op.DataLen == 1 && tape.Rects[op.DataStart] == (gfx.Rect{W: float64(w), H: float64(h)}) {
		return op.Color, op.Color.Alpha() == 255
	}
	return 0, false
}

var sessionPool sync.Pool
var sessionLeaseSlots = make(chan struct{}, 2)

func replayFrame(dst *image.RGBA, tape *gfx.Tape, width, height int, ratio float64, fonts *FontEngine) {
	if tape == nil {
		return
	}
	if fonts == nil {
		fonts = NewFontEngine(nil)
	}
	fs := fonts.acquireFaceSet()
	defer fonts.releaseFaceSet(fs)
	var s *session
	leased := false
	if dst.Rect.Dx()*dst.Rect.Dy() <= 4_000_000 {
		select {
		case sessionLeaseSlots <- struct{}{}:
			leased = true
			if v := sessionPool.Get(); v != nil {
				s = v.(*session)
			}
		default:
		}
	}
	if s == nil {
		s = &session{stack: make([]state, 0, 16)}
	}
	s.dst, s.fonts, s.faces, s.scale = dst, fonts, fs, ratio
	s.cur = state{clip: dst.Bounds()}
	s.stack = s.stack[:0]
	s.strokeActive = false
	defer func() {
		// Never retain an image, font engine or face set with a session.
		s.dst, s.fonts, s.faces = nil, nil, nil
		if leased {
			// Both vector buffers are bounded by the largest matching mask
			// allocated in the session. Do not retain a giant export scratch.
			if cap(s.mask.Pix) <= 512*512 && cap(s.strokeMask.Pix) <= 1_000_000 && cap(s.textMask.Pix) <= 64_000 && cap(s.polyBuf) <= 4096 && cap(s.rowBuf) <= 64_000 && cap(s.dashBuf) <= 128 && cap(s.stack) <= 128 {
				sessionPool.Put(s)
			}
			<-sessionLeaseSlots
		}
	}()
	if len(tape.Ops) > 0 {
		op := tape.Ops[0]
		if op.Kind == gfx.OpFillRects && op.DataLen == 1 && tape.Rects[op.DataStart] == (gfx.Rect{W: float64(width), H: float64(height)}) {
			s.fillRectPhysical(0, 0, float64(dst.Rect.Dx()), float64(dst.Rect.Dy()), unpackColor(op.Color))
			local := *tape
			local.Ops = tape.Ops[1:]
			local.Replay(s)
			return
		}
	}
	tape.Replay(s)
}

func (s *session) Save() {
	s.stack = append(s.stack, s.cur)
}

func (s *session) Restore() {
	if n := len(s.stack); n > 0 {
		s.cur = s.stack[n-1]
		s.stack = s.stack[:n-1]
	}
}

func (s *session) Translate(dx, dy float64) {
	s.cur.tx += dx * s.scale
	s.cur.ty += dy * s.scale
}

func (s *session) ClipRect(r gfx.Rect) {
	x0 := s.cur.tx + r.X*s.scale
	y0 := s.cur.ty + r.Y*s.scale
	x1 := s.cur.tx + (r.X+r.W)*s.scale
	y1 := s.cur.ty + (r.Y+r.H)*s.scale
	cr := image.Rect(int(math.Floor(x0)), int(math.Floor(y0)), int(math.Ceil(x1)), int(math.Ceil(y1)))
	s.cur.clip = s.cur.clip.Intersect(cr)
}

func (s *session) FillRects(c gfx.Color, rects []gfx.Rect) {
	col := unpackColor(c)
	if col.a == 0 || len(rects) == 0 || s.cur.clip.Empty() {
		return
	}
	for _, r := range rects {
		if r.W == 0 || r.H == 0 {
			continue
		}
		x0 := s.cur.tx + r.X*s.scale
		y0 := s.cur.ty + r.Y*s.scale
		x1 := s.cur.tx + (r.X+r.W)*s.scale
		y1 := s.cur.ty + (r.Y+r.H)*s.scale
		s.fillRectPhysical(x0, y0, x1, y1, col)
	}
}

func (s *session) StrokeSegments(c gfx.Color, width float64, dash []float64, segs []gfx.Segment) {
	col := unpackColor(c)
	if col.a == 0 || width <= 0 || len(segs) == 0 || s.cur.clip.Empty() {
		return
	}
	halfW := max(0.5, width*s.scale*0.5)
	hasDash := len(dash) >= 2
	for _, seg := range segs {
		a := gfx.Point{X: s.cur.tx + seg.X1*s.scale, Y: s.cur.ty + seg.Y1*s.scale}
		b := gfx.Point{X: s.cur.tx + seg.X2*s.scale, Y: s.cur.ty + seg.Y2*s.scale}
		if !hasDash {
			s.strokeSegPhysical(a, b, halfW, col)
			continue
		}
		pair := [2]gfx.Point{a, b}
		s.strokeDashedPath(pair[:], halfW, dash, gfx.JoinBevel, true, col)
	}
}

func (s *session) StrokePolyline(c gfx.Color, width float64, dash []float64, join gfx.LineJoin, pts []gfx.Point) {
	col := unpackColor(c)
	if col.a == 0 || width <= 0 || len(pts) < 2 || s.cur.clip.Empty() {
		return
	}
	halfW := max(0.5, width*s.scale*0.5)
	if col.a < 255 {
		s.beginStroke(pts, halfW, false)
		defer s.endStroke(col)
	}
	if len(dash) >= 2 {
		s.strokeDashedPath(pts, halfW, dash, join, false, col)
		return
	}
	var prevA, prevB gfx.Point
	hasPrev := false
	for i := 0; i < len(pts)-1; i++ {
		a := gfx.Point{X: s.cur.tx + pts[i].X*s.scale, Y: s.cur.ty + pts[i].Y*s.scale}
		b := gfx.Point{X: s.cur.tx + pts[i+1].X*s.scale, Y: s.cur.ty + pts[i+1].Y*s.scale}
		if math.Hypot(b.X-a.X, b.Y-a.Y) < 1e-6 {
			continue
		}
		s.strokeSegPhysical(a, b, halfW, col)
		if hasPrev {
			s.fillJoin(prevA, prevB, b, halfW, join, col)
		}
		prevA, prevB = a, b
		hasPrev = true
	}
}

func (s *session) FillPolygon(c gfx.Color, pts []gfx.Point) {
	col := unpackColor(c)
	if col.a == 0 || len(pts) < 3 || s.cur.clip.Empty() {
		return
	}
	s.polyBuf = s.polyBuf[:0]
	for _, p := range pts {
		s.polyBuf = append(s.polyBuf, gfx.Point{
			X: s.cur.tx + p.X*s.scale,
			Y: s.cur.ty + p.Y*s.scale,
		})
	}
	s.fillPolygonPhysical(s.polyBuf, col)
}

func (s *session) RoundRectPanel(rect gfx.Rect, radius float64, fill gfx.Color, stroke gfx.Color, strokeWidth float64) {
	if rect.Empty() || s.cur.clip.Empty() {
		return
	}
	fillCol := unpackColor(fill)
	strokeCol := unpackColor(stroke)
	doFill := fillCol.a > 0
	doStroke := strokeCol.a > 0 && strokeWidth > 0
	if !doFill && !doStroke {
		return
	}
	rr := min(radius, min(rect.W*0.5, rect.H*0.5))
	if rr <= 0 {
		x0 := s.cur.tx + rect.X*s.scale
		y0 := s.cur.ty + rect.Y*s.scale
		x1 := s.cur.tx + (rect.X+rect.W)*s.scale
		y1 := s.cur.ty + (rect.Y+rect.H)*s.scale
		if doFill {
			s.fillRectPhysical(x0, y0, x1, y1, fillCol)
		}
		if doStroke {
			halfW := max(0.5, strokeWidth*s.scale*0.5)
			loop := [4]gfx.Point{
				{X: x0, Y: y0},
				{X: x1, Y: y0},
				{X: x1, Y: y1},
				{X: x0, Y: y1},
			}
			s.strokePhysicalLoop(loop[:], halfW, gfx.JoinMiter, strokeCol)
		}
		return
	}

	const steps = 6
	s.polyBuf = s.polyBuf[:0]
	addArc := func(cx, cy, a0, a1 float64) {
		for i := 0; i <= steps; i++ {
			a := a0 + (a1-a0)*float64(i)/steps
			lx := cx + rr*math.Cos(a)
			ly := cy + rr*math.Sin(a)
			s.polyBuf = append(s.polyBuf, gfx.Point{
				X: s.cur.tx + lx*s.scale,
				Y: s.cur.ty + ly*s.scale,
			})
		}
	}
	addArc(rect.X+rect.W-rr, rect.Y+rr, -math.Pi/2, 0)
	addArc(rect.X+rect.W-rr, rect.Y+rect.H-rr, 0, math.Pi/2)
	addArc(rect.X+rr, rect.Y+rect.H-rr, math.Pi/2, math.Pi)
	addArc(rect.X+rr, rect.Y+rr, math.Pi, 3*math.Pi/2)

	if doFill {
		s.fillPolygonPhysical(s.polyBuf, fillCol)
	}
	if doStroke {
		halfW := max(0.5, strokeWidth*s.scale*0.5)
		s.strokePhysicalLoop(s.polyBuf, halfW, gfx.JoinRound, strokeCol)
	}
}

func (s *session) strokePhysicalLoop(pts []gfx.Point, halfW float64, join gfx.LineJoin, col rgba8) {
	n := len(pts)
	if n < 2 {
		return
	}
	if col.a < 255 {
		s.beginStroke(pts, halfW, true)
		defer s.endStroke(col)
	}
	var firstA, firstB, prevA, prevB gfx.Point
	hasPrev := false
	for i := 0; i < n; i++ {
		a := pts[i]
		b := pts[(i+1)%n]
		if math.Hypot(b.X-a.X, b.Y-a.Y) < 1e-6 {
			continue
		}
		s.strokeSegPhysical(a, b, halfW, col)
		if hasPrev {
			s.fillJoin(prevA, prevB, b, halfW, join, col)
		} else {
			firstA, firstB = a, b
		}
		prevA, prevB = a, b
		hasPrev = true
	}
	if hasPrev {
		s.fillJoin(prevA, prevB, firstB, halfW, join, col)
		_ = firstA
	}
}

func (s *session) DrawText(txt string, pos gfx.Point, spec gfx.FontSpec, c gfx.Color, align gfx.TextAlign, baseline gfx.TextBaseline) {
	col := unpackColor(c)
	if col.a == 0 || txt == "" || s.cur.clip.Empty() {
		return
	}
	fSize := spec.Size
	if fSize <= 0 {
		fSize = 11
	}
	face, isBasic := s.fonts.faceFrom(s.faces, fSize*s.scale)
	if isBasic {
		txt = normalizeBasicText(txt)
	}
	m := face.Metrics()
	ascentPx := m.Ascent.Ceil()
	descentPx := m.Descent.Ceil()
	ascent := float64(m.Ascent) / 64.0
	descent := float64(m.Descent) / 64.0
	textW := float64(font.MeasureString(face, txt)) / 64.0
	adv := int(math.Ceil(textW)) + 4
	th := ascentPx + descentPx + 2
	if adv <= 0 || th <= 0 {
		return
	}

	px := s.cur.tx + pos.X*s.scale
	py := s.cur.ty + pos.Y*s.scale
	if math.IsNaN(px) || math.IsInf(px, 0) || math.IsNaN(py) || math.IsInf(py, 0) {
		return
	}
	var ox int
	switch align {
	case gfx.AlignCenter:
		ox = int(math.Round(px - textW/2))
	case gfx.AlignRight:
		ox = int(math.Round(px - textW))
	default:
		ox = int(math.Round(px))
	}

	// Match NSGo driver.Drawing baseline offsets exactly:
	// BaselineMiddle shifts the alphabetic baseline by (Ascent - Descent) / 2.
	var baselineY float64
	switch baseline {
	case gfx.BaselineTop:
		baselineY = py + ascent
	case gfx.BaselineMiddle:
		baselineY = py + (ascent-descent)/2
	case gfx.BaselineBottom:
		baselineY = py - descent
	default:
		baselineY = py
	}
	oy := int(math.Round(baselineY)) - ascentPx

	clip := s.cur.clip
	yStart := max(0, clip.Min.Y-oy)
	yEnd := min(th, clip.Max.Y-oy)
	xStart := max(0, clip.Min.X-ox)
	xEnd := min(adv, clip.Max.X-ox)
	if xStart >= xEnd || yStart >= yEnd {
		return
	}
	visW := xEnd - xStart
	mask := acquireAlpha(&s.textMask, visW, th)
	dr := font.Drawer{
		Dst:  mask,
		Src:  image.Opaque,
		Face: face,
		Dot:  fixed.P(-xStart, ascentPx),
	}
	dr.DrawString(txt)

	dst := s.dst
	dxStart := ox + xStart
	for my := yStart; my < yEnd; my++ {
		mRow := mask.Pix[my*mask.Stride:]
		dy := oy + my
		dRow := dst.Pix[dst.PixOffset(dxStart, dy):]
		for mx := 0; mx < visW; mx++ {
			cov := mRow[mx]
			if cov > 0 {
				blendPixelSlice(dRow[mx*4:], col, cov)
			}
		}
	}
}

func acquireAlpha(dst *image.Alpha, w, h int) *image.Alpha {
	return resizeAlpha(dst, w, h, true)
}
func resizeAlpha(dst *image.Alpha, w, h int, clearPixels bool) *image.Alpha {
	need := w * h
	if cap(dst.Pix) < need {
		dst.Pix = make([]uint8, need)
	} else {
		dst.Pix = dst.Pix[:need]
		if clearPixels {
			clear(dst.Pix)
		}
	}
	dst.Stride = w
	dst.Rect = image.Rect(0, 0, w, h)
	return dst
}

// beginStroke bounds temporary alpha coverage to the polyline's physical
// footprint. Segments and joins contribute to one mask; source color is
// composited once, instead of darkening translucent inner corners.
func (s *session) beginStroke(pts []gfx.Point, halfW float64, physical bool) {
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range pts {
		if !physical {
			p.X = s.cur.tx + p.X*s.scale
			p.Y = s.cur.ty + p.Y*s.scale
		}
		if !finitePt(p) {
			continue
		}
		minX = min(minX, p.X)
		minY = min(minY, p.Y)
		maxX = max(maxX, p.X)
		maxY = max(maxY, p.Y)
	}
	pad := miterLimit*halfW + 2
	clip := s.cur.clip
	x0 := int(max(float64(clip.Min.X), min(float64(clip.Max.X), math.Floor(minX-pad))))
	y0 := int(max(float64(clip.Min.Y), min(float64(clip.Max.Y), math.Floor(minY-pad))))
	x1 := int(max(float64(clip.Min.X), min(float64(clip.Max.X), math.Ceil(maxX+pad))))
	y1 := int(max(float64(clip.Min.Y), min(float64(clip.Max.Y), math.Ceil(maxY+pad))))
	bounds := image.Rect(x0, y0, x1, y1)
	if minX > maxX || minY > maxY {
		bounds = image.Rectangle{}
	}
	acquireAlpha(&s.strokeMask, bounds.Dx(), bounds.Dy())
	s.strokeMask.Rect = bounds
	s.strokeActive = true
}
func (s *session) cover(x, y int, cov uint8) {
	pt := image.Pt(x, y)
	if !pt.In(s.strokeMask.Rect) {
		return
	}
	i := s.strokeMask.PixOffset(x, y)
	if cov > s.strokeMask.Pix[i] {
		s.strokeMask.Pix[i] = cov
	}
}
func (s *session) endStroke(col rgba8) {
	s.strokeActive = false
	r := s.strokeMask.Rect
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := s.strokeMask.Pix[s.strokeMask.PixOffset(r.Min.X, y):]
		dst := s.dst.Pix[s.dst.PixOffset(r.Min.X, y):]
		for x := 0; x < r.Dx(); x++ {
			if cov := row[x]; cov > 0 {
				blendPixelSlice(dst[x*4:], col, cov)
			}
		}
	}
}

func (s *session) fillRectPhysical(x0, y0, x1, y1 float64, col rgba8) {
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	clip := s.cur.clip
	ix0 := max(clip.Min.X, int(math.Floor(x0)))
	iy0 := max(clip.Min.Y, int(math.Floor(y0)))
	ix1 := min(clip.Max.X, int(math.Ceil(x1)))
	iy1 := min(clip.Max.Y, int(math.Ceil(y1)))
	if ix0 >= ix1 || iy0 >= iy1 {
		return
	}

	// Interior fully covered pixel rectangle [fx0, fx1) x [fy0, fy1).
	fx0 := max(ix0, int(math.Ceil(x0)))
	fx1 := min(ix1, int(math.Floor(x1)))
	fy0 := max(iy0, int(math.Ceil(y0)))
	fy1 := min(iy1, int(math.Floor(y1)))

	if s.strokeActive {
		for y := iy0; y < iy1; y++ {
			cy := min(float64(y+1), y1) - max(float64(y), y0)
			for x := ix0; x < ix1; x++ {
				cx := min(float64(x+1), x1) - max(float64(x), x0)
				if cx > 0 && cy > 0 {
					s.cover(x, y, uint8(math.Round(cx*cy*255)))
				}
			}
		}
		return
	}

	dst := s.dst
	if fx0 < fx1 && fy0 < fy1 {
		if col.a == 255 {
			s.fillOpaqueRowBlock(fx0, fy0, fx1, fy1, col)
		} else {
			a := uint32(col.a)
			inv := 255 - a
			r, g, b := uint32(col.r)*a+127, uint32(col.g)*a+127, uint32(col.b)*a+127
			for y := fy0; y < fy1; y++ {
				off := dst.PixOffset(fx0, y)
				row := dst.Pix[off : off+(fx1-fx0)*4]
				for len(row) >= 4 {
					row[0] = uint8((r + uint32(row[0])*inv) / 255)
					row[1] = uint8((g + uint32(row[1])*inv) / 255)
					row[2] = uint8((b + uint32(row[2])*inv) / 255)
					row[3] = uint8(a + (uint32(row[3])*inv+127)/255)
					row = row[4:]
				}
			}
		}
		// Partial top rows.
		for y := iy0; y < fy0; y++ {
			s.fillRectPartialRow(y, ix0, ix1, x0, x1, y0, y1, col)
		}
		// Partial bottom rows.
		for y := fy1; y < iy1; y++ {
			s.fillRectPartialRow(y, ix0, ix1, x0, x1, y0, y1, col)
		}
		// Partial left/right edges on interior rows.
		for y := fy0; y < fy1; y++ {
			if ix0 < fx0 {
				s.fillRectPartialRow(y, ix0, fx0, x0, x1, y0, y1, col)
			}
			if fx1 < ix1 {
				s.fillRectPartialRow(y, fx1, ix1, x0, x1, y0, y1, col)
			}
		}
		return
	}

	for y := iy0; y < iy1; y++ {
		s.fillRectPartialRow(y, ix0, ix1, x0, x1, y0, y1, col)
	}
}

func (s *session) fillOpaqueRowBlock(x0, y0, x1, y1 int, col rgba8) {
	rowBytes := (x1 - x0) * 4
	// The dominant wick/small-column cases are fixed-width stores, not
	// a variable-length memmove per row.
	if rowBytes <= 16 {
		d := s.dst
		off := d.PixOffset(x0, y0)
		rgba := uint32(col.r) | uint32(col.g)<<8 | uint32(col.b)<<16 | 0xff000000
		for y := y0; y < y1; y++ {
			row := d.Pix[off : off+rowBytes]
			for len(row) >= 4 {
				binary.LittleEndian.PutUint32(row, rgba)
				row = row[4:]
			}
			off += d.Stride
		}
		return
	}
	if cap(s.rowBuf) < rowBytes {
		s.rowBuf = make([]byte, rowBytes)
	}
	pat := s.rowBuf[:rowBytes]
	pat[0], pat[1], pat[2], pat[3] = col.r, col.g, col.b, 255
	for filled := 4; filled < rowBytes; filled *= 2 {
		copy(pat[filled:], pat[:filled])
	}
	dst := s.dst
	off := dst.PixOffset(x0, y0)
	stride := dst.Stride
	for y := y0; y < y1; y++ {
		copy(dst.Pix[off:off+rowBytes], pat)
		off += stride
	}
}

func (s *session) fillRectPartialRow(y, ix0, ix1 int, x0, x1, y0, y1 float64, col rgba8) {
	covY := min(float64(y+1), y1) - max(float64(y), y0)
	if covY <= 0 {
		return
	}
	dst := s.dst
	row := dst.Pix[dst.PixOffset(ix0, y):]
	edge := func(x int) {
		covX := min(float64(x+1), x1) - max(float64(x), x0)
		if covX > 0 {
			cov := uint8(math.Round(covX * covY * 255))
			if cov > 0 {
				blendPixelSlice(row[(x-ix0)*4:], col, cov)
			}
		}
	}
	x := ix0
	// At most the left and right edge pixels need fractional X coverage.
	if x < ix1 && float64(x) < x0 {
		edge(x)
		x++
	}
	right := min(ix1, int(math.Floor(x1)))
	if x < right {
		cov := uint8(math.Round(covY * 255))
		blendUniformRow(row[(x-ix0)*4:(right-ix0)*4], col, cov)
		x = right
	}
	for ; x < ix1; x++ {
		edge(x)
	}
}
func blendUniformRow(row []byte, col rgba8, cov uint8) {
	a := (uint32(col.a)*uint32(cov) + 127) / 255
	if a == 0 {
		return
	}
	if a == 255 {
		rgba := uint32(col.r) | uint32(col.g)<<8 | uint32(col.b)<<16 | 0xff000000
		for len(row) >= 4 {
			binary.LittleEndian.PutUint32(row, rgba)
			row = row[4:]
		}
		return
	}
	inv := 255 - a
	r, g, b := uint32(col.r)*a+127, uint32(col.g)*a+127, uint32(col.b)*a+127
	for len(row) >= 4 {
		row[0] = uint8((r + uint32(row[0])*inv) / 255)
		row[1] = uint8((g + uint32(row[1])*inv) / 255)
		row[2] = uint8((b + uint32(row[2])*inv) / 255)
		row[3] = uint8(a + (uint32(row[3])*inv+127)/255)
		row = row[4:]
	}
}

func (s *session) fillPolygonPhysical(pts []gfx.Point, col rgba8) {
	if len(pts) < 3 {
		return
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, p := range pts {
		minX = min(minX, p.X)
		minY = min(minY, p.Y)
		maxX = max(maxX, p.X)
		maxY = max(maxY, p.Y)
	}
	clip := s.cur.clip
	bx0 := max(clip.Min.X, int(math.Floor(minX))-1)
	by0 := max(clip.Min.Y, int(math.Floor(minY))-1)
	bx1 := min(clip.Max.X, int(math.Ceil(maxX))+1)
	by1 := min(clip.Max.Y, int(math.Ceil(maxY))+1)
	if bx0 >= bx1 || by0 >= by1 {
		return
	}
	rw, rh := bx1-bx0, by1-by0
	s.ras.Reset(rw, rh)
	s.ras.MoveTo(float32(pts[0].X-float64(bx0)), float32(pts[0].Y-float64(by0)))
	for _, p := range pts[1:] {
		s.ras.LineTo(float32(p.X-float64(bx0)), float32(p.Y-float64(by0)))
	}
	s.ras.ClosePath()
	// x/image v0.49's small fixed-point mask Src is exactly equivalent
	// to Over onto zero, and writes every pixel. Preserve the floating
	// rasterizer's original Over path for larger masks.
	overwrite := rw <= 512 && rh <= 512
	mask := resizeAlpha(&s.mask, rw, rh, !overwrite)
	if overwrite {
		s.ras.DrawOp = draw.Src
	}
	s.ras.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})

	if s.strokeActive {
		for y := 0; y < rh; y++ {
			for x, cov := range mask.Pix[y*mask.Stride : y*mask.Stride+rw] {
				if cov > 0 {
					s.cover(bx0+x, by0+y, cov)
				}
			}
		}
		return
	}
	dst := s.dst
	for y := 0; y < rh; y++ {
		mRow := mask.Pix[y*mask.Stride:]
		dRow := dst.Pix[dst.PixOffset(bx0, by0+y):]
		for x := 0; x < rw; x++ {
			cov := mRow[x]
			if cov > 0 {
				blendPixelSlice(dRow[x*4:], col, cov)
			}
		}
	}
}

func finitePt(p gfx.Point) bool {
	return !math.IsNaN(p.X) && !math.IsInf(p.X, 0) && !math.IsNaN(p.Y) && !math.IsInf(p.Y, 0)
}

// clipSegmentToRect computes the visible parameter interval [t0, t1] subset [0, 1]
// of segment a->b against [minX, maxX] x [minY, maxY] via Liang-Barsky.
func clipSegmentToRect(a, b gfx.Point, minX, minY, maxX, maxY float64) (t0, t1 float64, ok bool) {
	if !finitePt(a) || !finitePt(b) || minX > maxX || minY > maxY {
		return 0, 0, false
	}
	dx, dy := b.X-a.X, b.Y-a.Y
	t0, t1 = 0.0, 1.0
	clipEdge := func(p, q float64) bool {
		if p == 0 {
			return q >= 0
		}
		r := q / p
		if p < 0 {
			if r > t1 {
				return false
			}
			if r > t0 {
				t0 = r
			}
		} else {
			if r < t0 {
				return false
			}
			if r < t1 {
				t1 = r
			}
		}
		return true
	}
	if !clipEdge(-dx, a.X-minX) ||
		!clipEdge(dx, maxX-a.X) ||
		!clipEdge(-dy, a.Y-minY) ||
		!clipEdge(dy, maxY-a.Y) {
		return 0, 0, false
	}
	return t0, t1, t0 <= t1
}

type dashCursor struct {
	pattern []float64
	cycle   float64
	idx     int
	rem     float64
}

func (s *session) makeDashCursor(dash []float64) dashCursor {
	n := len(dash)
	if n == 0 {
		return dashCursor{}
	}
	patLen := n
	if n%2 == 1 {
		patLen = n * 2
	}
	if cap(s.dashBuf) < patLen {
		s.dashBuf = make([]float64, patLen)
	}
	pat := s.dashBuf[:patLen]
	cycle := 0.0
	for i := 0; i < patLen; i++ {
		v := max(0.5, dash[i%n]*s.scale)
		pat[i] = v
		cycle += v
	}
	return dashCursor{
		pattern: pat,
		cycle:   cycle,
		idx:     0,
		rem:     pat[0],
	}
}

func (dc *dashCursor) advance(dist float64) {
	if len(dc.pattern) == 0 || dc.cycle <= 0 || dist <= 0 || math.IsNaN(dist) || math.IsInf(dist, 0) {
		return
	}
	rem := math.Mod(dist, dc.cycle)
	for rem > 1e-9 {
		if rem < dc.rem-1e-9 {
			dc.rem -= rem
			return
		}
		rem -= dc.rem
		dc.idx = (dc.idx + 1) % len(dc.pattern)
		dc.rem = dc.pattern[dc.idx]
	}
}

func (s *session) strokeSegPhysical(a, b gfx.Point, halfW float64, col rgba8) {
	if !finitePt(a) || !finitePt(b) || s.cur.clip.Empty() {
		return
	}
	pad := math.Ceil(halfW) + 2
	clip := s.cur.clip
	ct0, ct1, ok := clipSegmentToRect(a, b,
		float64(clip.Min.X)-pad, float64(clip.Min.Y)-pad,
		float64(clip.Max.X)+pad, float64(clip.Max.Y)+pad,
	)
	if !ok {
		return
	}
	dx0, dy0 := b.X-a.X, b.Y-a.Y
	ca := gfx.Point{X: a.X + dx0*ct0, Y: a.Y + dy0*ct0}
	cb := gfx.Point{X: a.X + dx0*ct1, Y: a.Y + dy0*ct1}

	dx, dy := cb.X-ca.X, cb.Y-ca.Y
	dist := math.Hypot(dx, dy)
	if dist < 1e-6 {
		s.fillRectPhysical(ca.X-halfW, ca.Y-halfW, ca.X+halfW, ca.Y+halfW, col)
		return
	}
	if math.Abs(dy) < 1e-6 {
		s.fillRectPhysical(ca.X, ca.Y-halfW, cb.X, cb.Y+halfW, col)
		return
	}
	if math.Abs(dx) < 1e-6 {
		s.fillRectPhysical(ca.X-halfW, ca.Y, cb.X+halfW, cb.Y, col)
		return
	}
	nx := -dy / dist * halfW
	ny := dx / dist * halfW
	quad := [4]gfx.Point{
		{X: ca.X + nx, Y: ca.Y + ny},
		{X: cb.X + nx, Y: cb.Y + ny},
		{X: cb.X - nx, Y: cb.Y - ny},
		{X: ca.X - nx, Y: ca.Y - ny},
	}
	s.fillPolygonPhysical(quad[:], col)
}

func (s *session) strokeDashedPath(pts []gfx.Point, halfW float64, dash []float64, join gfx.LineJoin, isPhysical bool, col rgba8) {
	if len(pts) < 2 || len(dash) == 0 || s.cur.clip.Empty() {
		return
	}
	dc := s.makeDashCursor(dash)
	pad := math.Ceil(halfW) + 2
	clip := s.cur.clip
	minX, minY := float64(clip.Min.X)-pad, float64(clip.Min.Y)-pad
	maxX, maxY := float64(clip.Max.X)+pad, float64(clip.Max.Y)+pad

	var prevA, prevB gfx.Point
	hasPrevOn := false
	for i := 0; i < len(pts)-1; i++ {
		a, b := pts[i], pts[i+1]
		if !isPhysical {
			a = gfx.Point{X: s.cur.tx + a.X*s.scale, Y: s.cur.ty + a.Y*s.scale}
			b = gfx.Point{X: s.cur.tx + b.X*s.scale, Y: s.cur.ty + b.Y*s.scale}
		}
		if !finitePt(a) || !finitePt(b) {
			hasPrevOn = false
			continue
		}
		dx, dy := b.X-a.X, b.Y-a.Y
		segLen := math.Hypot(dx, dy)
		if segLen < 1e-6 || math.IsNaN(segLen) || math.IsInf(segLen, 0) {
			continue
		}
		ct0, ct1, ok := clipSegmentToRect(a, b, minX, minY, maxX, maxY)
		if !ok {
			dc.advance(segLen)
			hasPrevOn = false
			continue
		}
		if ct0 > 0 {
			dc.advance(ct0 * segLen)
			hasPrevOn = false
		}
		ca := gfx.Point{X: a.X + dx*ct0, Y: a.Y + dy*ct0}
		cb := gfx.Point{X: a.X + dx*ct1, Y: a.Y + dy*ct1}
		cdx, cdy := cb.X-ca.X, cb.Y-ca.Y
		visLen := math.Hypot(cdx, cdy)
		if visLen < 1e-6 {
			dc.advance((1 - ct0) * segLen)
			continue
		}
		pos := 0.0
		for pos < visLen {
			step := min(dc.rem, visLen-pos)
			if step <= 0 || pos+step <= pos {
				break
			}
			t0 := pos / visLen
			t1 := (pos + step) / visLen
			p0 := gfx.Point{X: ca.X + cdx*t0, Y: ca.Y + cdy*t0}
			p1 := gfx.Point{X: ca.X + cdx*t1, Y: ca.Y + cdy*t1}
			if dc.idx%2 == 0 {
				s.strokeSegPhysical(p0, p1, halfW, col)
				if hasPrevOn && ct0 == 0 && pos == 0 {
					s.fillJoin(prevA, prevB, p1, halfW, join, col)
				}
				prevA, prevB = p0, p1
				hasPrevOn = true
			} else {
				hasPrevOn = false
			}
			pos += step
			dc.rem -= step
			if dc.rem <= 1e-6 {
				dc.idx = (dc.idx + 1) % len(dc.pattern)
				dc.rem = dc.pattern[dc.idx]
			}
		}
		if ct1 < 1 {
			dc.advance((1 - ct1) * segLen)
			hasPrevOn = false
		}
	}
}

func (s *session) fillJoin(a, b, c gfx.Point, halfW float64, join gfx.LineJoin, col rgba8) {
	v1x, v1y := b.X-a.X, b.Y-a.Y
	v2x, v2y := c.X-b.X, c.Y-b.Y
	l1 := math.Hypot(v1x, v1y)
	l2 := math.Hypot(v2x, v2y)
	if l1 < 1e-6 || l2 < 1e-6 {
		return
	}
	u1x, u1y := v1x/l1, v1y/l1
	u2x, u2y := v2x/l2, v2y/l2
	cross := u1x*u2y - u1y*u2x
	if math.Abs(cross) < 1e-5 {
		return
	}
	// Pick the outward normal on the convex side of the bend.
	sign := 1.0
	if cross > 0 {
		sign = -1.0
	}
	n1x, n1y := -u1y*sign*halfW, u1x*sign*halfW
	n2x, n2y := -u2y*sign*halfW, u2x*sign*halfW
	p1 := gfx.Point{X: b.X + n1x, Y: b.Y + n1y}
	p2 := gfx.Point{X: b.X + n2x, Y: b.Y + n2y}

	switch join {
	case gfx.JoinMiter:
		// Intersect p1 + t*u1 with p2 + s*u2.
		denom := u1x*u2y - u1y*u2x
		if math.Abs(denom) > 1e-6 {
			dx, dy := p2.X-p1.X, p2.Y-p1.Y
			t := (dx*u2y - dy*u2x) / denom
			miter := gfx.Point{X: p1.X + u1x*t, Y: p1.Y + u1y*t}
			if math.Hypot(miter.X-b.X, miter.Y-b.Y) <= miterLimit*halfW {
				quad := [4]gfx.Point{b, p1, miter, p2}
				s.fillPolygonPhysical(quad[:], col)
				return
			}
		}
		// Fall back to bevel when miter exceeds miterLimit.
		tri := [3]gfx.Point{b, p1, p2}
		s.fillPolygonPhysical(tri[:], col)
	case gfx.JoinRound:
		a1 := math.Atan2(n1y, n1x)
		a2 := math.Atan2(n2y, n2x)
		diff := a2 - a1
		for diff > math.Pi {
			diff -= 2 * math.Pi
		}
		for diff < -math.Pi {
			diff += 2 * math.Pi
		}
		steps := max(3, min(8, int(math.Ceil(math.Abs(diff)/(math.Pi/6)))))
		var fan [10]gfx.Point
		fan[0] = b
		for i := 0; i <= steps; i++ {
			ang := a1 + diff*float64(i)/float64(steps)
			fan[i+1] = gfx.Point{
				X: b.X + math.Cos(ang)*halfW,
				Y: b.Y + math.Sin(ang)*halfW,
			}
		}
		s.fillPolygonPhysical(fan[:steps+2], col)
	default: // JoinBevel
		tri := [3]gfx.Point{b, p1, p2}
		s.fillPolygonPhysical(tri[:], col)
	}
}

func blendPixelSlice(px []byte, src rgba8, cov uint8) {
	effA := (uint32(src.a)*uint32(cov) + 127) / 255
	if effA == 0 {
		return
	}
	if effA == 255 {
		px[0] = src.r
		px[1] = src.g
		px[2] = src.b
		px[3] = 255
		return
	}
	invA := 255 - effA
	sr := uint32(src.r) * effA
	sg := uint32(src.g) * effA
	sb := uint32(src.b) * effA
	px[0] = uint8((sr + uint32(px[0])*invA + 127) / 255)
	px[1] = uint8((sg + uint32(px[1])*invA + 127) / 255)
	px[2] = uint8((sb + uint32(px[2])*invA + 127) / 255)
	px[3] = uint8(effA + (uint32(px[3])*invA+127)/255)
}
