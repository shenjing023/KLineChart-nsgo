package chartcore

import "math"

const (
	defaultSpace = 10.0
	minSpace     = 2.0
	maxSpace     = 36.0
)

// Range uses zero-based indices with To excluded.
type Range struct{ From, To int }

// Viewport stores continuous series coordinates. Bars are equal-width
// ordinal units even when sessions have gaps. Following is explicit: a
// clamp caused by resizing does not turn historical inspection into follow.
type Viewport struct {
	count                           int
	width, left, space, rightOffset float64
	follow                          bool
}

// Reset initializes the viewport to follow count bars at default spacing.
func (v *Viewport) Reset(count int) {
	v.count, v.space, v.follow = count, defaultSpace, true
	v.clamp()
}

// SetRightOffset configures blank ordinal slots to the right of the series.
func (v *Viewport) SetRightOffset(bars float64) bool {
	if !Finite(bars) {
		return false
	}
	bars = min(200, max(0, bars))
	if v.rightOffset == bars {
		return false
	}
	v.rightOffset = bars
	v.clamp()
	return true
}

// RightOffset returns the configured trailing blank slots.
func (v Viewport) RightOffset() float64 { return v.rightOffset }

// Latest pins the viewport to the newest bar and resumes following.
func (v *Viewport) Latest() bool {
	old := *v
	v.follow = true
	v.clamp()
	return *v != old
}

// Prepend shifts history anchors after older bars are inserted.
func (v *Viewport) Prepend(added int) {
	if added <= 0 {
		return
	}
	if v.count == 0 {
		v.Reset(added)
		return
	}
	v.count += added
	v.left += float64(added)
	v.clamp()
}

// Append extends the series by one bar.
func (v *Viewport) Append() {
	if v.count == 0 {
		v.Reset(1)
		return
	}
	v.count++
	v.clamp()
}

// Resize updates the plot width while preserving the center.
func (v *Viewport) Resize(width float64) bool {
	if !Finite(width) || width < 0 {
		return false
	}
	if width == v.width {
		return false
	}
	if v.space <= 0 {
		v.space = defaultSpace
	}
	mid := v.left + (v.width/v.space)/2
	v.width = width
	v.left = mid - (width/v.space)/2
	v.clamp()
	return true
}

// Pan moves the viewport by bars and updates following state.
func (v *Viewport) Pan(bars float64) bool {
	if !Finite(bars) || bars == 0 || v.count == 0 || v.width <= 0 {
		return false
	}
	lo, hi := v.limits()
	next := min(hi, max(lo, v.left+bars))
	if next == v.left && !(bars > 0 && next == hi && !v.follow) {
		return false
	}
	v.left, v.follow = next, bars > 0 && next == hi
	return true
}

// Zoom sets bar spacing anchored at logical x.
func (v *Viewport) Zoom(space, x float64) bool {
	if v.width <= 0 || v.count == 0 || !Finite(space) || !Finite(x) {
		return false
	}
	space = min(maxSpace, max(minSpace, space))
	if space == v.space {
		return false
	}
	x = min(v.width, max(0, x))
	anchor := v.left + x/v.space
	v.space = space
	lo, hi := v.limits()
	if v.follow && (x == v.width || snapIndex(anchor) >= float64(v.count)) {
		// Whitespace has no real time anchor. Stick to the newest bar
		// when zooming at the edge or within the trailing blank slots.
		v.left = hi
		return true
	}
	v.left = anchor - x/space
	// Reaching the edge due solely to zoom does not opt a historical
	// view back into following. An anchored zoom away from the edge
	// does stop following so the cursor target remains stable.
	v.left = min(hi, max(lo, v.left))
	v.follow = v.follow && v.left == hi
	return true
}

// FocusRange zooms to display bars [from, to] inclusive and exits follow mode.
func (v *Viewport) FocusRange(from, to int) bool {
	if v.width <= 0 || v.count == 0 || from < 0 || to >= v.count || to <= from {
		return false
	}
	old := *v
	span := float64(to - from + 1)
	v.space = min(maxSpace, max(minSpace, v.width/span))
	v.left = float64(from)
	v.follow = false
	v.clamp()
	return *v != old
}

// CenterHistorical aligns the center without treating a right-edge clamp
// as a user's explicit request to resume following.
func (v *Viewport) CenterHistorical(index int) bool {
	if index < 0 || index >= v.count || v.width <= 0 {
		return false
	}
	old := *v
	v.follow = false
	v.left = float64(index) + .5 - (v.width/v.space)/2
	v.clamp()
	return *v != old
}

func (v Viewport) limits() (lo, hi float64) {
	if v.count == 0 || v.space <= 0 {
		return 0, 0
	}
	span := v.width / v.space
	effectiveGap := min(v.rightOffset, max(0, span-1))
	hi = float64(v.count) + effectiveGap - span
	return min(0, hi), hi
}

func (v *Viewport) clamp() {
	lo, hi := v.limits()
	if v.follow {
		v.left = hi
	} else {
		v.left = min(hi, max(lo, v.left))
	}
}

// Following reports whether new bars stay pinned to the right edge.
func (v Viewport) Following() bool { return v.follow }

// Space returns the logical points per bar.
func (v Viewport) Space() float64 { return v.space }

// Width returns the plot width.
func (v Viewport) Width() float64 { return v.width }

// Projection returns a read-only projection for width.
func (v Viewport) Projection(width float64) Projection {
	v.Resize(width)
	return Projection{left: v.left, space: v.space, width: v.width, count: v.count}
}

// Projection is the shared X transform for the candle, volume, and cursor
// layers. Indices denote centers. Screen positions use logical points.
type Projection struct {
	left, space, width float64
	count              int
}

// Space returns the bar spacing.
func (p Projection) Space() float64 { return p.space }

// Center returns the logical x of bar index center.
func (p Projection) Center(index int) float64 { return p.X(float64(index) + .5) }

// X maps a continuous series coordinate to logical x.
func (p Projection) X(u float64) float64 { return (u - p.left) * p.space }

// U maps logical x to a continuous series coordinate.
func (p Projection) U(x float64) float64 { return p.left + x/p.space }

// Visible returns the full and partial bars intersecting the plot.
func (p Projection) Visible() Range {
	if p.width <= 0 || p.space <= 0 || p.count == 0 {
		return Range{}
	}
	start := max(0, min(p.count, int(math.Floor(snapIndex(p.left)))))
	end := max(start, min(p.count, int(math.Ceil(snapIndex(p.U(p.width))))))
	return Range{start, end}
}

// Pick returns the bar index under logical x.
func (p Projection) Pick(x float64) (int, bool) {
	if !Finite(x) || p.space <= 0 || x < 0 || x >= p.width {
		return 0, false
	}
	i := int(math.Floor(snapIndex(p.U(x))))
	if i < 0 || i >= p.count {
		return 0, false
	}
	return i, true
}

func snapIndex(value float64) float64 {
	integer := math.Round(value)
	if math.Abs(value-integer) < 1e-10 {
		return integer
	}
	return value
}

// Slice translates a chart's horizontal projection into a retained drawing
// whose origin can be placed independently under the clipped viewport.
func (p Projection) Slice(left, width float64) Projection {
	p.left, p.width = left, width
	return p
}
