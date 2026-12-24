// Package model defines pure, zero-dependency value types and enumerations shared
// between the public klinechart facade and pure-Go chart kernel packages.
package model

// Bar is one OHLCV row. Timestamp is the opening time in Unix milliseconds.
type Bar struct {
	Timestamp                      int64
	Open, High, Low, Close, Volume float64
}

// Range is a zero-based half-open bar index interval [From, To).
type Range struct {
	From int
	To   int
}

// Bounds holds an explicit vertical scale interval [Low, High].
type Bounds struct {
	Low  float64
	High float64
}

// Anchor persists a hybrid data coordinate supporting future whitespace via OffsetBars >= 0.
type Anchor struct {
	Timestamp  int64   `json:"timestamp"`
	OffsetBars int     `json:"offsetBars,omitempty"`
	Value      float64 `json:"value"`
}

// Point is a 2D logical coordinate in points.
type Point struct {
	X float64
	Y float64
}

// Rect is an axis-aligned rectangle in logical points.
type Rect struct {
	X float64
	Y float64
	W float64
	H float64
}

// Right returns the right edge X coordinate.
func (r Rect) Right() float64 { return r.X + r.W }

// Bottom returns the bottom edge Y coordinate.
func (r Rect) Bottom() float64 { return r.Y + r.H }

// Empty reports whether r has zero or negative area.
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// Contains reports whether p lies inside r (half-open on right/bottom).
func (r Rect) Contains(p Point) bool {
	return !r.Empty() && p.X >= r.X && p.X < r.X+r.W && p.Y >= r.Y && p.Y < r.Y+r.H
}

// Intersect returns the overlapping rectangle of r and o.
func (r Rect) Intersect(o Rect) Rect {
	x0 := max(r.X, o.X)
	y0 := max(r.Y, o.Y)
	x1 := min(r.Right(), o.Right())
	y1 := min(r.Bottom(), o.Bottom())
	if x1 <= x0 || y1 <= y0 {
		return Rect{}
	}
	return Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// Segment is a single line segment in logical points.
type Segment struct {
	X1 float64
	Y1 float64
	X2 float64
	Y2 float64
}

// PaneID identifies a chart pane.
type PaneID string

// AxisID identifies a Y axis within a pane.
type AxisID string

// SeriesID identifies a rendered series attached to a pane and axis.
type SeriesID string

// Built-in pane and axis identifiers.
const (
	PricePane   PaneID = "price"
	VolumePane  PaneID = "volume"
	DefaultAxis AxisID = "default"
)

// AxisSide selects where an axis renders its tick gutter.
type AxisSide uint8

const (
	// AxisRight places the Y axis on the right gutter.
	AxisRight AxisSide = iota
	// AxisLeft places the Y axis on the left gutter.
	AxisLeft
	// AxisOverlay shares a pane with an independent vertical fraction and no gutter.
	AxisOverlay
)

// ScaleMode selects vertical value projection.
type ScaleMode uint8

const (
	// ScaleLinear maps values linearly.
	ScaleLinear ScaleMode = iota
	// ScaleLog maps positive values logarithmically, falling back to linear when Low <= 0.
	ScaleLog
	// ScalePercent displays percentage change relative to Base.
	ScalePercent
)

// AlignMode selects how a comparison symbol maps timestamps onto the primary timeline.
type AlignMode uint8

const (
	// AlignExact draws only exact timestamp matches; gaps break the line.
	AlignExact AlignMode = iota
	// AlignFloor selects the latest comparison bar with timestamp <= primary timestamp.
	AlignFloor
)

// MagnetMode controls OHLC magnetic snapping while placing or dragging anchors.
type MagnetMode uint8

const (
	// MagnetOff disables OHLC snapping.
	MagnetOff MagnetMode = iota
	// MagnetWeak snaps within 16 logical points of an OHLC price.
	MagnetWeak
	// MagnetStrong always snaps to the nearest OHLC price on the hovered bar.
	MagnetStrong
)

// ToolMode selects the active interactive chart tool.
type ToolMode uint8

const (
	// ToolIdle browses, hovers, selects, and drags overlays or viewport.
	ToolIdle ToolMode = iota
	// ToolDrawing places anchors for a registered OverlaySpec kind.
	ToolDrawing
	// ToolMeasure places a 2-anchor measurement ruler.
	ToolMeasure
	// ToolBoxZoom drags a horizontal zoom box.
	ToolBoxZoom
)

// InputKind identifies a scalar input stream for a compute node.
type InputKind uint8

const (
	// InputClose reads Bar.Close from the primary store.
	InputClose InputKind = iota
	// InputOpen reads Bar.Open from the primary store.
	InputOpen
	// InputHigh reads Bar.High from the primary store.
	InputHigh
	// InputLow reads Bar.Low from the primary store.
	InputLow
	// InputVolume reads Bar.Volume from the primary store.
	InputVolume
	// InputTypicalPrice reads (High + Low + Close) / 3 from the primary store.
	InputTypicalPrice
	// InputNodeOutput reads an upstream compute node's output column.
	InputNodeOutput
)

// MarkerPosition places a BarMarker above or below a candle.
type MarkerPosition uint8

const (
	// MarkerAboveBar places the marker above Bar.High.
	MarkerAboveBar MarkerPosition = iota
	// MarkerBelowBar places the marker below Bar.Low.
	MarkerBelowBar
)

// MarkerGlyph identifies a bar marker shape.
type MarkerGlyph uint8

const (
	// MarkerArrowUp draws an upward triangle marker.
	MarkerArrowUp MarkerGlyph = iota
	// MarkerArrowDown draws a downward triangle marker.
	MarkerArrowDown
	// MarkerCircle draws a circular dot marker.
	MarkerCircle
	// MarkerSquare draws a square marker.
	MarkerSquare
	// MarkerText draws a text-only marker.
	MarkerText
)
