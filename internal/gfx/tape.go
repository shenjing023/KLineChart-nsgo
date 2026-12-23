package gfx

// OpKind identifies one recorded command inside a Tape.
type OpKind uint8

// Tape operation kinds matching gfx.Painter methods.
const (
	OpSave OpKind = iota
	OpRestore
	OpTranslate
	OpClipRect
	OpFillRects
	OpStrokeSegments
	OpStrokePolyline
	OpFillPolygon
	OpRoundRectPanel
	OpDrawText
)

// TapeOp is a compact, value-typed command referencing flat backing slices in Tape.
type TapeOp struct {
	Kind        OpKind
	Color       Color
	StrokeColor Color
	Width       float64
	Radius      float64
	X           float64
	Y           float64
	Rect        Rect
	Font        FontSpec
	Align       TextAlign
	Baseline    TextBaseline
	Join        LineJoin
	DataStart   uint32
	DataLen     uint32
	DashStart   uint32
	DashLen     uint32
	TextIndex   uint32
}

// Tape records batched Painter commands into flat, caller-independent slices.
// After recording finishes on the engine thread, a Tape is read-only and safe
// to replay concurrently on background goroutines (e.g., PreparePNG).
type Tape struct {
	Ops    []TapeOp
	Rects  []Rect
	Segs   []Segment
	Pts    []Point
	Dashes []float64
	Texts  []string
}

// Reset clears recorded operations while retaining backing slice capacity.
func (t *Tape) Reset() {
	t.Ops = t.Ops[:0]
	t.Rects = t.Rects[:0]
	t.Segs = t.Segs[:0]
	t.Pts = t.Pts[:0]
	t.Dashes = t.Dashes[:0]
	t.Texts = t.Texts[:0]
}

// Len returns the number of recorded batch operations.
func (t *Tape) Len() int { return len(t.Ops) }

// Save pushes the current transform and clip state.
func (t *Tape) Save() {
	t.Ops = append(t.Ops, TapeOp{Kind: OpSave})
}

// Restore pops the most recently saved state.
func (t *Tape) Restore() {
	t.Ops = append(t.Ops, TapeOp{Kind: OpRestore})
}

// Translate shifts subsequent coordinates by (dx, dy).
func (t *Tape) Translate(dx, dy float64) {
	t.Ops = append(t.Ops, TapeOp{Kind: OpTranslate, X: dx, Y: dy})
}

// ClipRect intersects the active clip region with axis-aligned rect r.
func (t *Tape) ClipRect(r Rect) {
	t.Ops = append(t.Ops, TapeOp{Kind: OpClipRect, Rect: r})
}

func (t *Tape) appendDash(dash []float64) (start, count uint32) {
	if len(dash) == 0 {
		return 0, 0
	}
	start = uint32(len(t.Dashes))
	t.Dashes = append(t.Dashes, dash...)
	return start, uint32(len(dash))
}

// FillRects records a batch of filled axis-aligned rectangles.
func (t *Tape) FillRects(color Color, rects []Rect) {
	if color.Alpha() == 0 || len(rects) == 0 {
		return
	}
	start := uint32(len(t.Rects))
	t.Rects = append(t.Rects, rects...)
	t.Ops = append(t.Ops, TapeOp{
		Kind:      OpFillRects,
		Color:     color,
		DataStart: start,
		DataLen:   uint32(len(rects)),
	})
}

// StrokeSegments records a batch of independent line segments.
func (t *Tape) StrokeSegments(color Color, width float64, dash []float64, segs []Segment) {
	if color.Alpha() == 0 || width <= 0 || len(segs) == 0 {
		return
	}
	start := uint32(len(t.Segs))
	t.Segs = append(t.Segs, segs...)
	ds, dl := t.appendDash(dash)
	t.Ops = append(t.Ops, TapeOp{
		Kind:      OpStrokeSegments,
		Color:     color,
		Width:     width,
		DataStart: start,
		DataLen:   uint32(len(segs)),
		DashStart: ds,
		DashLen:   dl,
	})
}

// StrokePolyline records a connected polyline stroke with explicit line join.
func (t *Tape) StrokePolyline(color Color, width float64, dash []float64, join LineJoin, pts []Point) {
	if color.Alpha() == 0 || width <= 0 || len(pts) < 2 {
		return
	}
	start := uint32(len(t.Pts))
	t.Pts = append(t.Pts, pts...)
	ds, dl := t.appendDash(dash)
	t.Ops = append(t.Ops, TapeOp{
		Kind:      OpStrokePolyline,
		Color:     color,
		Width:     width,
		Join:      join,
		DataStart: start,
		DataLen:   uint32(len(pts)),
		DashStart: ds,
		DashLen:   dl,
	})
}

// FillPolygon records a closed filled polygon.
func (t *Tape) FillPolygon(color Color, pts []Point) {
	if color.Alpha() == 0 || len(pts) < 3 {
		return
	}
	start := uint32(len(t.Pts))
	t.Pts = append(t.Pts, pts...)
	t.Ops = append(t.Ops, TapeOp{
		Kind:      OpFillPolygon,
		Color:     color,
		DataStart: start,
		DataLen:   uint32(len(pts)),
	})
}

// RoundRectPanel records an optional filled and/or stroked rounded rectangle.
func (t *Tape) RoundRectPanel(rect Rect, radius float64, fill Color, stroke Color, strokeWidth float64) {
	if rect.Empty() || (fill.Alpha() == 0 && (stroke.Alpha() == 0 || strokeWidth <= 0)) {
		return
	}
	t.Ops = append(t.Ops, TapeOp{
		Kind:        OpRoundRectPanel,
		Rect:        rect,
		Radius:      radius,
		Color:       fill,
		StrokeColor: stroke,
		Width:       strokeWidth,
	})
}

// DrawText records a single-line text draw command.
func (t *Tape) DrawText(text string, pos Point, font FontSpec, color Color, align TextAlign, baseline TextBaseline) {
	if text == "" || color.Alpha() == 0 {
		return
	}
	idx := uint32(len(t.Texts))
	t.Texts = append(t.Texts, text)
	t.Ops = append(t.Ops, TapeOp{
		Kind:      OpDrawText,
		X:         pos.X,
		Y:         pos.Y,
		Font:      font,
		Color:     color,
		Align:     align,
		Baseline:  baseline,
		TextIndex: idx,
	})
}

// Replay feeds every recorded command in t to dst in original order.
func (t *Tape) Replay(dst Painter) {
	if t == nil || dst == nil {
		return
	}
	for i := range t.Ops {
		op := &t.Ops[i]
		switch op.Kind {
		case OpSave:
			dst.Save()
		case OpRestore:
			dst.Restore()
		case OpTranslate:
			dst.Translate(op.X, op.Y)
		case OpClipRect:
			dst.ClipRect(op.Rect)
		case OpFillRects:
			dst.FillRects(op.Color, t.Rects[op.DataStart:op.DataStart+op.DataLen])
		case OpStrokeSegments:
			var dash []float64
			if op.DashLen > 0 {
				dash = t.Dashes[op.DashStart : op.DashStart+op.DashLen]
			}
			dst.StrokeSegments(op.Color, op.Width, dash, t.Segs[op.DataStart:op.DataStart+op.DataLen])
		case OpStrokePolyline:
			var dash []float64
			if op.DashLen > 0 {
				dash = t.Dashes[op.DashStart : op.DashStart+op.DashLen]
			}
			dst.StrokePolyline(op.Color, op.Width, dash, op.Join, t.Pts[op.DataStart:op.DataStart+op.DataLen])
		case OpFillPolygon:
			dst.FillPolygon(op.Color, t.Pts[op.DataStart:op.DataStart+op.DataLen])
		case OpRoundRectPanel:
			dst.RoundRectPanel(op.Rect, op.Radius, op.Color, op.StrokeColor, op.Width)
		case OpDrawText:
			dst.DrawText(t.Texts[op.TextIndex], Point{X: op.X, Y: op.Y}, op.Font, op.Color, op.Align, op.Baseline)
		}
	}
}
