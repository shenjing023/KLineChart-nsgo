package klinechart

import (
	"image"
	"image/color"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/core"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

var (
	exportSysFontOnce sync.Once
	exportSysFont     *opentype.Font
)

func parseExportFontBytes(data []byte) *opentype.Font {
	if len(data) == 0 {
		return nil
	}
	if f, err := opentype.Parse(data); err == nil {
		return f
	}
	if col, err := opentype.ParseCollection(data); err == nil && col.NumFonts() > 0 {
		if f, err := col.Font(0); err == nil {
			return f
		}
	}
	return nil
}

func loadExportSystemFont() *opentype.Font {
	exportSysFontOnce.Do(func() {
		var paths []string
		switch runtime.GOOS {
		case "windows":
			paths = []string{
				`C:\Windows\Fonts\msyh.ttc`,
				`C:\Windows\Fonts\simhei.ttf`,
				`C:\Windows\Fonts\segoeui.ttf`,
				`C:\Windows\Fonts\arial.ttf`,
			}
		case "darwin":
			paths = []string{
				"/System/Library/Fonts/PingFang.ttc",
				"/System/Library/Fonts/Helvetica.ttc",
				"/Library/Fonts/Arial.ttf",
			}
		default:
			paths = []string{
				"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
				"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
				"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
				"/usr/share/fonts/TTF/DejaVuSans.ttf",
			}
		}
		for _, p := range paths {
			data, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			if f := parseExportFontBytes(data); f != nil {
				exportSysFont = f
				return
			}
		}
	})
	return exportSysFont
}

type exportFontEngine struct {
	ot    *opentype.Font
	mu    sync.Mutex
	faces map[int]font.Face
}

func newExportFontEngine(fontData []byte) *exportFontEngine {
	var f *opentype.Font
	if len(fontData) > 0 {
		f = parseExportFontBytes(fontData)
	}
	if f == nil {
		f = loadExportSystemFont()
	}
	return &exportFontEngine{
		ot:    f,
		faces: make(map[int]font.Face),
	}
}

func (e *exportFontEngine) faceFor(sizePx float64) (font.Face, bool) {
	if e == nil || e.ot == nil {
		return basicfont.Face7x13, true
	}
	if sizePx < 6 {
		sizePx = 6
	}
	key := int(math.Round(sizePx * 2))
	e.mu.Lock()
	defer e.mu.Unlock()
	if face, ok := e.faces[key]; ok {
		return face, false
	}
	face, err := opentype.NewFace(e.ot, &opentype.FaceOptions{
		Size:    float64(key) / 2.0,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return basicfont.Face7x13, true
	}
	e.faces[key] = face
	return face, false
}

func normalizeExportBasicText(s string) string {
	return strings.NewReplacer("—", "-", "…", "...", "·", ".").Replace(s)
}

// Prepare resolves the export face and measures the attributed text.
func (e *exportFontEngine) Prepare(at *core.AttributedText) core.PreparedText {
	if at == nil {
		return exportPreparedText{}
	}
	size := float64(at.Style.Font.Size)
	if size <= 0 {
		size = 11
	}
	face, isBasic := e.faceFor(size)
	txt := at.Text
	if isBasic {
		txt = normalizeExportBasicText(txt)
	}
	adv := float64(font.MeasureString(face, txt)) / 64.0
	m := face.Metrics()
	h := float64(m.Ascent+m.Descent) / 64.0
	if h <= 0 {
		h = size * 1.2
	}
	return exportPreparedText{w: core.Points(adv), h: core.Points(h)}
}

type exportPreparedText struct {
	w, h core.Points
}

// Measure returns the prepared text extents.
func (p exportPreparedText) Measure(core.Points) core.Size { return core.Size{Width: p.w, Height: p.h} }

// Layout returns a no-op layout; the export rasterizer draws recorded text runs directly.
func (p exportPreparedText) Layout(core.Size) core.TextLayout { return exportNopLayout{} }

// Release frees no resources because the prepared text holds only measured extents.
func (p exportPreparedText) Release() {}

type exportNopLayout struct{}

// Release frees no resources for the no-op layout.
func (exportNopLayout) Release() {}

type rasterPt struct{ x, y float64 }

type rasterState struct {
	tx, ty       float64
	sx, sy       float64
	clip         image.Rectangle
	fillColor    core.Color
	strokeColor  core.Color
	lineWidth    float64
	alpha        float64
	dash         []float32
	textAlign    core.TextAlign
	textBaseline core.TextBaseline
}

func (s rasterState) clone() rasterState {
	out := s
	if len(s.dash) > 0 {
		out.dash = append([]float32(nil), s.dash...)
	}
	return out
}

func (s rasterState) mapPt(x, y float32) rasterPt {
	return rasterPt{
		x: s.tx + float64(x)*s.sx,
		y: s.ty + float64(y)*s.sy,
	}
}

func rasterColorNRGBA(c core.Color, globalAlpha float64) color.NRGBA {
	a := float64(c&0xff) * min(1, max(0, globalAlpha))
	return color.NRGBA{
		R: uint8(c >> 24 & 0xff),
		G: uint8(c >> 16 & 0xff),
		B: uint8(c >> 8 & 0xff),
		A: uint8(math.Round(a)),
	}
}

func rasterBlendOver(dst *image.RGBA, x, y int, src color.NRGBA, cov uint8) {
	effA := (uint32(src.A)*uint32(cov) + 127) / 255
	if effA == 0 {
		return
	}
	off := dst.PixOffset(x, y)
	if effA == 255 {
		dst.Pix[off+0] = src.R
		dst.Pix[off+1] = src.G
		dst.Pix[off+2] = src.B
		dst.Pix[off+3] = 255
		return
	}
	invA := 255 - effA
	sr := uint32(src.R) * effA
	sg := uint32(src.G) * effA
	sb := uint32(src.B) * effA
	dst.Pix[off+0] = uint8((sr + uint32(dst.Pix[off+0])*invA + 127) / 255)
	dst.Pix[off+1] = uint8((sg + uint32(dst.Pix[off+1])*invA + 127) / 255)
	dst.Pix[off+2] = uint8((sb + uint32(dst.Pix[off+2])*invA + 127) / 255)
	dst.Pix[off+3] = uint8(effA + (uint32(dst.Pix[off+3])*invA+127)/255)
}

func rasterFillRectClipped(dst *image.RGBA, clip image.Rectangle, x0, y0, x1, y1 float64, c color.NRGBA) {
	if c.A == 0 {
		return
	}
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	ix0 := max(clip.Min.X, int(math.Floor(x0)))
	iy0 := max(clip.Min.Y, int(math.Floor(y0)))
	ix1 := min(clip.Max.X, int(math.Ceil(x1)))
	iy1 := min(clip.Max.Y, int(math.Ceil(y1)))
	if ix0 >= ix1 || iy0 >= iy1 {
		return
	}
	for y := iy0; y < iy1; y++ {
		covY := min(float64(y+1), y1) - max(float64(y), y0)
		if covY <= 0 {
			continue
		}
		for x := ix0; x < ix1; x++ {
			covX := min(float64(x+1), x1) - max(float64(x), x0)
			if covX <= 0 {
				continue
			}
			cov := uint8(math.Round(covX * covY * 255))
			rasterBlendOver(dst, x, y, c, cov)
		}
	}
}

type rasterSubpath struct {
	pts    []rasterPt
	closed bool
}

func rasterAppendRoundRect(paths *[]rasterSubpath, s rasterState, x, y, w, h, r float32) {
	if w <= 0 || h <= 0 {
		return
	}
	rr := float64(r)
	fw, fh := float64(w), float64(h)
	if rr > fw/2 {
		rr = fw / 2
	}
	if rr > fh/2 {
		rr = fh / 2
	}
	if rr <= 0 {
		p0 := s.mapPt(x, y)
		p1 := s.mapPt(x+w, y)
		p2 := s.mapPt(x+w, y+h)
		p3 := s.mapPt(x, y+h)
		*paths = append(*paths, rasterSubpath{pts: []rasterPt{p0, p1, p2, p3}, closed: true})
		return
	}
	fx, fy := float64(x), float64(y)
	const steps = 6
	pts := make([]rasterPt, 0, 4*(steps+1))
	addArc := func(cx, cy, a0, a1 float64) {
		for i := 0; i <= steps; i++ {
			a := a0 + (a1-a0)*float64(i)/steps
			pts = append(pts, s.mapPt(float32(cx+rr*math.Cos(a)), float32(cy+rr*math.Sin(a))))
		}
	}
	addArc(fx+fw-rr, fy+rr, -math.Pi/2, 0)
	addArc(fx+fw-rr, fy+fh-rr, 0, math.Pi/2)
	addArc(fx+rr, fy+fh-rr, math.Pi/2, math.Pi)
	addArc(fx+rr, fy+rr, math.Pi, 3*math.Pi/2)
	*paths = append(*paths, rasterSubpath{pts: pts, closed: true})
}

func rasterFillPolygons(dst *image.RGBA, clip image.Rectangle, paths []rasterSubpath, col color.NRGBA) {
	if col.A == 0 || len(paths) == 0 || clip.Empty() {
		return
	}
	if len(paths) == 1 && len(paths[0].pts) == 4 && paths[0].closed {
		p := paths[0].pts
		if p[0].y == p[1].y && p[1].x == p[2].x && p[2].y == p[3].y && p[3].x == p[0].x {
			rasterFillRectClipped(dst, clip, p[0].x, p[0].y, p[2].x, p[2].y, col)
			return
		}
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, sp := range paths {
		for _, p := range sp.pts {
			if p.x < minX {
				minX = p.x
			}
			if p.y < minY {
				minY = p.y
			}
			if p.x > maxX {
				maxX = p.x
			}
			if p.y > maxY {
				maxY = p.y
			}
		}
	}
	bx0 := max(clip.Min.X, int(math.Floor(minX))-1)
	by0 := max(clip.Min.Y, int(math.Floor(minY))-1)
	bx1 := min(clip.Max.X, int(math.Ceil(maxX))+1)
	by1 := min(clip.Max.Y, int(math.Ceil(maxY))+1)
	if bx0 >= bx1 || by0 >= by1 {
		return
	}
	rw, rh := bx1-bx0, by1-by0
	ras := vector.NewRasterizer(rw, rh)
	for _, sp := range paths {
		if len(sp.pts) < 3 {
			continue
		}
		ras.MoveTo(float32(sp.pts[0].x-float64(bx0)), float32(sp.pts[0].y-float64(by0)))
		for _, p := range sp.pts[1:] {
			ras.LineTo(float32(p.x-float64(bx0)), float32(p.y-float64(by0)))
		}
		ras.ClosePath()
	}
	mask := image.NewAlpha(image.Rect(0, 0, rw, rh))
	ras.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	for y := 0; y < rh; y++ {
		for x := 0; x < rw; x++ {
			cov := mask.AlphaAt(x, y).A
			if cov > 0 {
				rasterBlendOver(dst, bx0+x, by0+y, col, cov)
			}
		}
	}
}

func rasterStrokeSegment(dst *image.RGBA, clip image.Rectangle, a, b rasterPt, halfW float64, col color.NRGBA) {
	dx, dy := b.x-a.x, b.y-a.y
	dist := math.Hypot(dx, dy)
	if dist < 1e-6 {
		rasterFillRectClipped(dst, clip, a.x-halfW, a.y-halfW, a.x+halfW, a.y+halfW, col)
		return
	}
	if math.Abs(dy) < 1e-6 {
		rasterFillRectClipped(dst, clip, a.x, a.y-halfW, b.x, b.y+halfW, col)
		return
	}
	if math.Abs(dx) < 1e-6 {
		rasterFillRectClipped(dst, clip, a.x-halfW, a.y, b.x+halfW, b.y, col)
		return
	}
	nx := -dy / dist * halfW
	ny := dx / dist * halfW
	quad := rasterSubpath{
		pts: []rasterPt{
			{a.x + nx, a.y + ny},
			{b.x + nx, b.y + ny},
			{b.x - nx, b.y - ny},
			{a.x - nx, a.y - ny},
		},
		closed: true,
	}
	rasterFillPolygons(dst, clip, []rasterSubpath{quad}, col)
}

func rasterStrokePaths(dst *image.RGBA, clip image.Rectangle, paths []rasterSubpath, lineW float64, dash []float32, scale float64, col color.NRGBA) {
	if col.A == 0 || len(paths) == 0 || clip.Empty() {
		return
	}
	halfW := max(0.5, lineW*scale/2.0)
	hasDash := len(dash) >= 2
	for _, sp := range paths {
		n := len(sp.pts)
		if n < 2 {
			continue
		}
		segCount := n - 1
		if sp.closed {
			segCount = n
		}
		dashIdx := 0
		dashRem := 0.0
		if hasDash {
			dashRem = max(0.5, float64(dash[0])*scale)
		}
		for i := 0; i < segCount; i++ {
			a := sp.pts[i]
			b := sp.pts[(i+1)%n]
			if !hasDash {
				rasterStrokeSegment(dst, clip, a, b, halfW, col)
				continue
			}
			dx, dy := b.x-a.x, b.y-a.y
			segLen := math.Hypot(dx, dy)
			if segLen < 1e-6 {
				continue
			}
			pos := 0.0
			for pos < segLen {
				step := min(dashRem, segLen-pos)
				t0 := pos / segLen
				t1 := (pos + step) / segLen
				if dashIdx%2 == 0 {
					rasterStrokeSegment(dst, clip,
						rasterPt{a.x + dx*t0, a.y + dy*t0},
						rasterPt{a.x + dx*t1, a.y + dy*t1},
						halfW, col)
				}
				pos += step
				dashRem -= step
				if dashRem <= 1e-6 {
					dashIdx = (dashIdx + 1) % len(dash)
					dashRem = max(0.5, float64(dash[dashIdx])*scale)
				}
			}
		}
	}
}

func rasterDrawTextClipped(dst *image.RGBA, clip image.Rectangle, x, y float64, txt string, fontSize float64, align core.TextAlign, baseline core.TextBaseline, col color.NRGBA, fonts *exportFontEngine) {
	if col.A == 0 || txt == "" || clip.Empty() {
		return
	}
	face, isBasic := fonts.faceFor(fontSize)
	if isBasic {
		txt = normalizeExportBasicText(txt)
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
	mask := image.NewAlpha(image.Rect(0, 0, adv, th))
	dr := font.Drawer{
		Dst:  mask,
		Src:  image.Opaque,
		Face: face,
		Dot:  fixed.P(0, ascentPx),
	}
	dr.DrawString(txt)

	var ox int
	switch align {
	case core.TextAlignCenter:
		ox = int(math.Round(x - textW/2))
	case core.TextAlignEnd, core.TextAlignRight:
		ox = int(math.Round(x - textW))
	default:
		ox = int(math.Round(x))
	}
	var oy int
	switch baseline {
	case core.BaselineTop:
		oy = int(math.Round(y))
	case core.BaselineHanging:
		oy = int(math.Round(y - ascent*0.2))
	case core.BaselineMiddle:
		oy = int(math.Round(y - (ascent+descent)/2))
	case core.BaselineBottom, core.BaselineIdeographic:
		oy = int(math.Round(y - (ascent + descent)))
	default:
		oy = int(math.Round(y)) - ascentPx
	}
	for my := 0; my < th; my++ {
		dy := oy + my
		if dy < clip.Min.Y || dy >= clip.Max.Y {
			continue
		}
		for mx := 0; mx < adv; mx++ {
			dx := ox + mx
			if dx < clip.Min.X || dx >= clip.Max.X {
				continue
			}
			cov := mask.AlphaAt(mx, my).A
			if cov > 0 {
				rasterBlendOver(dst, dx, dy, col, cov)
			}
		}
	}
}

func rasterizeDrawing(d *core.Drawing, width, height int, pixelRatio float64, fonts *exportFontEngine) *image.RGBA {
	if pixelRatio <= 0 {
		pixelRatio = 1
	}
	physW := max(1, int(math.Round(float64(width)*pixelRatio)))
	physH := max(1, int(math.Round(float64(height)*pixelRatio)))
	dst := image.NewRGBA(image.Rect(0, 0, physW, physH))
	if d == nil {
		return dst
	}
	if fonts == nil {
		fonts = newExportFontEngine(nil)
	}

	state := rasterState{
		sx:          pixelRatio,
		sy:          pixelRatio,
		clip:        dst.Bounds(),
		fillColor:   core.RGB(0x000000),
		strokeColor: core.RGB(0x000000),
		lineWidth:   1,
		alpha:       1,
	}
	var stack []rasterState
	var paths []rasterSubpath

	for _, op := range d.Ops {
		switch op.Kind {
		case core.DrawSave:
			stack = append(stack, state.clone())
		case core.DrawRestore:
			if n := len(stack); n > 0 {
				state = stack[n-1]
				stack = stack[:n-1]
			}
		case core.DrawTranslate:
			state.tx += float64(op.X) * state.sx
			state.ty += float64(op.Y) * state.sy
		case core.DrawScale:
			state.sx *= float64(op.X)
			state.sy *= float64(op.Y)
		case core.DrawFillColor:
			state.fillColor = op.Color
		case core.DrawStrokeColor:
			state.strokeColor = op.Color
		case core.DrawLineWidth:
			state.lineWidth = float64(op.W)
		case core.DrawAlpha:
			state.alpha = float64(op.A)
		case core.DrawLineDash:
			if op.Dash == nil || len(*op.Dash) == 0 {
				state.dash = nil
			} else {
				state.dash = append([]float32(nil), (*op.Dash)...)
			}
		case core.DrawTextAlign:
			state.textAlign = op.TextAlign
		case core.DrawTextBaseline:
			state.textBaseline = op.TextBaseline
		case core.DrawBeginPath:
			paths = paths[:0]
		case core.DrawMoveTo:
			paths = append(paths, rasterSubpath{pts: []rasterPt{state.mapPt(op.X, op.Y)}})
		case core.DrawLineTo:
			p := state.mapPt(op.X, op.Y)
			if len(paths) == 0 {
				paths = append(paths, rasterSubpath{pts: []rasterPt{p}})
			} else {
				paths[len(paths)-1].pts = append(paths[len(paths)-1].pts, p)
			}
		case core.DrawRect:
			p0 := state.mapPt(op.X, op.Y)
			p1 := state.mapPt(op.X+op.W, op.Y)
			p2 := state.mapPt(op.X+op.W, op.Y+op.H)
			p3 := state.mapPt(op.X, op.Y+op.H)
			paths = append(paths, rasterSubpath{pts: []rasterPt{p0, p1, p2, p3}, closed: true})
		case core.DrawRoundRect:
			rasterAppendRoundRect(&paths, state, op.X, op.Y, op.W, op.H, op.R)
		case core.DrawArc:
			a0, a1 := float64(op.A0), float64(op.A1)
			if op.CCW && a1 > a0 {
				a1 -= 2 * math.Pi
			} else if !op.CCW && a1 < a0 {
				a1 += 2 * math.Pi
			}
			const segs = 24
			pts := make([]rasterPt, 0, segs+1)
			for i := 0; i <= segs; i++ {
				a := a0 + (a1-a0)*float64(i)/segs
				pts = append(pts, state.mapPt(op.X+op.R*float32(math.Cos(a)), op.Y+op.R*float32(math.Sin(a))))
			}
			if len(paths) == 0 {
				paths = append(paths, rasterSubpath{pts: pts})
			} else {
				paths[len(paths)-1].pts = append(paths[len(paths)-1].pts, pts...)
			}
		case core.DrawClosePath:
			if len(paths) > 0 {
				paths[len(paths)-1].closed = true
			}
		case core.DrawClip:
			if len(paths) > 0 {
				minX, minY := math.Inf(1), math.Inf(1)
				maxX, maxY := math.Inf(-1), math.Inf(-1)
				for _, sp := range paths {
					for _, p := range sp.pts {
						if p.x < minX {
							minX = p.x
						}
						if p.y < minY {
							minY = p.y
						}
						if p.x > maxX {
							maxX = p.x
						}
						if p.y > maxY {
							maxY = p.y
						}
					}
				}
				r := image.Rect(int(math.Floor(minX)), int(math.Floor(minY)), int(math.Ceil(maxX)), int(math.Ceil(maxY)))
				state.clip = state.clip.Intersect(r)
			}
		case core.DrawFill:
			rasterFillPolygons(dst, state.clip, paths, rasterColorNRGBA(state.fillColor, state.alpha))
		case core.DrawStroke:
			rasterStrokePaths(dst, state.clip, paths, state.lineWidth, state.dash, (state.sx+state.sy)/2.0, rasterColorNRGBA(state.strokeColor, state.alpha))
		case core.DrawFillText:
			pos := state.mapPt(op.X, op.Y)
			fSize := float64(op.Font.Size)
			if fSize <= 0 {
				fSize = 11
			}
			align := op.TextAlign
			if align == 0 {
				align = state.textAlign
			}
			baseline := op.TextBaseline
			if baseline == 0 {
				baseline = state.textBaseline
			}
			rasterDrawTextClipped(dst, state.clip, pos.x, pos.y, op.Text, fSize*state.sy, align, baseline, rasterColorNRGBA(state.fillColor, state.alpha), fonts)
		case core.DrawClear:
			p0 := state.mapPt(op.X, op.Y)
			p1 := state.mapPt(op.X+op.W, op.Y+op.H)
			r := image.Rect(int(math.Floor(p0.x)), int(math.Floor(p0.y)), int(math.Ceil(p1.x)), int(math.Ceil(p1.y))).Intersect(state.clip)
			for y := r.Min.Y; y < r.Max.Y; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					off := dst.PixOffset(x, y)
					dst.Pix[off+0], dst.Pix[off+1], dst.Pix[off+2], dst.Pix[off+3] = 0, 0, 0, 0
				}
			}
		default:
			// Operations outside the vector subset are ignored.
		}
	}
	return dst
}
