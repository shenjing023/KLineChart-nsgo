// Package gfx provides stdlib-only drawing value types, pixel alignment, and dirty masks.
package gfx

import "github.com/shenjing023/KLineChart-nsgo/model"

// Color packs 8-bit RGBA channels in 0xRRGGBBAA order.
type Color uint32

// RGB constructs an opaque color.
func RGB(r, g, b uint8) Color {
	return RGBA(r, g, b, 0xff)
}

// RGBA constructs a color with explicit alpha.
func RGBA(r, g, b, a uint8) Color {
	return Color(uint32(r)<<24 | uint32(g)<<16 | uint32(b)<<8 | uint32(a))
}

// WithAlpha returns c with its alpha channel replaced by a.
func (c Color) WithAlpha(a uint8) Color {
	return (c & 0xffffff00) | Color(a)
}

// WithAlphaFrac multiplies the color alpha by frac in [0, 1].
func (c Color) WithAlphaFrac(frac float64) Color {
	if frac <= 0 {
		return c & 0xffffff00
	}
	if frac >= 1 {
		return c
	}
	a := float64(c&0xff) * frac
	return (c & 0xffffff00) | Color(uint8(a+0.5))
}

// RGBA8 unpacks the 8-bit channels.
func (c Color) RGBA8() (r, g, b, a uint8) {
	return uint8(c >> 24), uint8(c >> 16), uint8(c >> 8), uint8(c)
}

// Alpha returns the 8-bit alpha channel of c.
func (c Color) Alpha() uint8 { return uint8(c) }

// LineJoin controls how consecutive polyline segments connect.
type LineJoin uint8

const (
	// JoinMiter extends outer edges until they meet (falling back to bevel past miter limit).
	JoinMiter LineJoin = iota
	// JoinRound connects outer edges with a circular arc.
	JoinRound
	// JoinBevel connects outer edges with a straight chamfer.
	JoinBevel
)

// Point is a logical-point 2D coordinate.
type Point = model.Point

// Rect is an axis-aligned rectangle in logical points.
type Rect = model.Rect

// Segment is a line segment in logical points.
type Segment = model.Segment

// FontWeight describes typography weight in CSS 100..900 scale.
type FontWeight uint16

const (
	// WeightNormal is regular 400 weight.
	WeightNormal FontWeight = 400
	// WeightMedium is medium 500 weight.
	WeightMedium FontWeight = 500
	// WeightSemiBold is semi-bold 600 weight.
	WeightSemiBold FontWeight = 600
	// WeightBold is bold 700 weight.
	WeightBold FontWeight = 700
)

// FontSpec identifies a logical font size and weight.
type FontSpec struct {
	Size      float64
	Weight    FontWeight
	Monospace bool
}

// TextAlign controls horizontal text alignment.
type TextAlign uint8

const (
	// AlignLeft aligns text start at anchor X.
	AlignLeft TextAlign = iota
	// AlignCenter centers text horizontally around anchor X.
	AlignCenter
	// AlignRight aligns text end at anchor X.
	AlignRight
)

// TextBaseline controls vertical text baseline alignment.
type TextBaseline uint8

const (
	// BaselineTop aligns top of glyph box at anchor Y.
	BaselineTop TextBaseline = iota
	// BaselineMiddle centers glyph box vertically around anchor Y.
	BaselineMiddle
	// BaselineBottom aligns bottom of glyph box at anchor Y.
	BaselineBottom
	// BaselineAlphabetic aligns alphabetic baseline at anchor Y.
	BaselineAlphabetic
)

// TextMetrics holds measured text dimensions in logical points.
type TextMetrics struct {
	Width   float64
	Height  float64
	Ascent  float64
	Descent float64
}

// TextMeasurer measures text bounds without depending on a specific backend.
type TextMeasurer interface {
	MeasureText(text string, font FontSpec) TextMetrics
}

// MarkerGlyph identifies a bar marker shape.
type MarkerGlyph = model.MarkerGlyph

const (
	// MarkerArrowUp draws an upward triangle marker.
	MarkerArrowUp = model.MarkerArrowUp
	// MarkerArrowDown draws a downward triangle marker.
	MarkerArrowDown = model.MarkerArrowDown
	// MarkerCircle draws a circular marker.
	MarkerCircle = model.MarkerCircle
	// MarkerSquare draws a square marker.
	MarkerSquare = model.MarkerSquare
	// MarkerText draws a text-only marker.
	MarkerText = model.MarkerText
)

// DirtyMask marks which logical chart layers need re-evaluation.
type DirtyMask uint32

const (
	// DirtyData indicates series replacement, prepend, or bar append.
	DirtyData DirtyMask = 1 << iota
	// DirtyTail indicates an in-place update of the latest bar.
	DirtyTail
	// DirtyLastPrice indicates toggling or updating the last-price readout without dirtying -tail.
	DirtyLastPrice
	// DirtyViewport indicates horizontal pan, zoom, or FitAll change.
	DirtyViewport
	// DirtyScale indicates vertical axis range or scale mode change.
	DirtyScale
	// DirtyLayout indicates container resize or pane layout change.
	DirtyLayout
	// DirtyTheme indicates color palette or typography change.
	DirtyTheme
	// DirtyDrawings indicates persistent overlay changes.
	DirtyDrawings
	// DirtyMarkers indicates bar marker changes.
	DirtyMarkers
	// DirtyHover indicates idle pointer hover target changes.
	DirtyHover
	// DirtyMeasure indicates measure ruler state changes.
	DirtyMeasure
	// DirtyOverlayUI indicates transient box-zoom, divider guide, or magnet UI changes.
	DirtyOverlayUI
	// DirtyCursor indicates local or synced crosshair movement.
	DirtyCursor

	// DirtyAll invalidates every tracked layer.
	DirtyAll DirtyMask = DirtyData | DirtyTail | DirtyLastPrice | DirtyViewport | DirtyScale | DirtyLayout |
		DirtyTheme | DirtyDrawings | DirtyMarkers | DirtyHover | DirtyMeasure | DirtyOverlayUI | DirtyCursor
)

// Has reports whether m shares any bit with flag.
func (m DirtyMask) Has(flag DirtyMask) bool {
	return m&flag != 0
}
