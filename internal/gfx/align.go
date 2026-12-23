package gfx

import "math"

// PixelAlign maps logical coordinates onto a physical device pixel grid.
// When Disabled is true, coordinates pass through unmodified for vector output.
type PixelAlign struct {
	Ratio    float64
	OffsetX  float64
	Disabled bool
}

// NewPixelAlign constructs a device-pixel aligner for the given pixel ratio and X offset.
func NewPixelAlign(ratio, offsetX float64) PixelAlign {
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio <= 0 {
		ratio = 1
	}
	if math.IsNaN(offsetX) || math.IsInf(offsetX, 0) {
		offsetX = 0
	}
	return PixelAlign{Ratio: ratio, OffsetX: offsetX}
}

// DisabledPixelAlign returns a pass-through aligner for vector backends.
func DisabledPixelAlign() PixelAlign {
	return PixelAlign{Ratio: 1, Disabled: true}
}

func (p PixelAlign) ratio() float64 {
	if p.Ratio <= 0 || math.IsNaN(p.Ratio) || math.IsInf(p.Ratio, 0) {
		return 1
	}
	return p.Ratio
}

// Width returns the logical width of one physical device pixel.
func (p PixelAlign) Width() float64 {
	if p.Disabled {
		return 1
	}
	return 1 / p.ratio()
}

// StrokeX aligns a vertical stroke center to a physical pixel center.
func (p PixelAlign) StrokeX(v float64) float64 {
	if p.Disabled {
		return v
	}
	r := p.ratio()
	return (math.Floor((v+p.OffsetX)*r)+0.5)/r - p.OffsetX
}

// StrokeY aligns a horizontal stroke center to a physical pixel center.
func (p PixelAlign) StrokeY(v float64) float64 {
	if p.Disabled {
		return v
	}
	r := p.ratio()
	return (math.Floor(v*r) + 0.5) / r
}

// EdgeX snaps an X edge coordinate to the nearest physical pixel boundary.
func (p PixelAlign) EdgeX(v float64) float64 {
	if p.Disabled {
		return v
	}
	r := p.ratio()
	return math.Round((v+p.OffsetX)*r)/r - p.OffsetX
}

// EdgeY snaps a Y edge coordinate to the nearest physical pixel boundary.
func (p PixelAlign) EdgeY(v float64) float64 {
	if p.Disabled {
		return v
	}
	r := p.ratio()
	return math.Round(v*r) / r
}

// SpanX snaps a horizontal fill span and enforces at least one physical pixel width.
func (p PixelAlign) SpanX(x, w float64) (left, width float64) {
	if p.Disabled {
		if w <= 0 {
			return x, 0
		}
		return x, w
	}
	left = p.EdgeX(x)
	right := p.EdgeX(x + w)
	if right <= left {
		right = left + p.Width()
	}
	return left, right - left
}

// SpanY snaps a vertical fill span and enforces at least one physical pixel height.
func (p PixelAlign) SpanY(y0, y1 float64) (top, height float64) {
	lo := min(y0, y1)
	hi := max(y0, y1)
	if p.Disabled {
		return lo, hi - lo
	}
	top = p.EdgeY(lo)
	bottom := p.EdgeY(hi)
	if bottom <= top {
		bottom = top + p.Width()
	}
	return top, bottom - top
}
