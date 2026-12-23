package gfx

// Painter is the backend-neutral, vector-friendly batched 2D drawing interface
// shared by screen (NSGo), offscreen raster (PNG), and future vector (SVG) targets.
// Every paint call carries an explicit Color with alpha so no global alpha state
// leaks across operations, and clips are strictly axis-aligned rectangles.
type Painter interface {
	Save()
	Restore()
	Translate(dx, dy float64)
	ClipRect(r Rect)
	FillRects(color Color, rects []Rect)
	StrokeSegments(color Color, width float64, dash []float64, segs []Segment)
	StrokePolyline(color Color, width float64, dash []float64, join LineJoin, pts []Point)
	FillPolygon(color Color, pts []Point)
	RoundRectPanel(rect Rect, radius float64, fill Color, stroke Color, strokeWidth float64)
	DrawText(text string, pos Point, font FontSpec, color Color, align TextAlign, baseline TextBaseline)
}
