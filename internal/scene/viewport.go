// Package scene provides unified Pane/Axis/Series layout, Viewport with FitAll
// panoramic mode, cross-symbol alignment, price scales/ticks, and hybrid anchors.
package scene

import (
	"math"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/model"
)

const (
	defaultSpace = 10.0
	minSpace     = 2.0
	maxSpace     = 36.0
	lodThreshold = 1.5
)

// Range is a half-open bar index interval [From, To).
type Range = model.Range

// Viewport manages continuous ordinal X coordinates, regular zoom, and FitAll panoramic mode.
type Viewport struct {
	count       int
	width       float64
	left        float64
	space       float64
	rightOffset float64
	follow      bool
	fitAll      bool
}

// Reset initializes the viewport to follow count bars at default spacing (exits FitAll).
func (v *Viewport) Reset(count int) {
	v.count = max(0, count)
	v.space = defaultSpace
	v.follow = true
	v.fitAll = false
	v.clamp()
}

// SetFitAll toggles panoramic FitAll mode, fitting [0, count) exactly inside plot width.
func (v *Viewport) SetFitAll(enabled bool) bool {
	if v.fitAll == enabled {
		return false
	}
	v.fitAll = enabled
	if enabled {
		v.follow = false
		v.applyFitAll()
		return true
	}
	v.space = min(maxSpace, max(minSpace, v.space))
	v.clamp()
	return true
}

// FitAll reports whether panoramic FitAll mode is active.
func (v Viewport) FitAll() bool { return v.fitAll }

func (v *Viewport) applyFitAll() {
	if v.count <= 0 || v.width <= 0 {
		v.left = 0
		return
	}
	v.space = v.width / float64(v.count)
	v.left = 0
}

// SetRightOffset configures blank ordinal slots to the right of the latest bar.
func (v *Viewport) SetRightOffset(bars float64) bool {
	if !data.Finite(bars) {
		return false
	}
	bars = min(200, max(0, bars))
	if v.rightOffset == bars {
		return false
	}
	v.rightOffset = bars
	if !v.fitAll {
		v.clamp()
	}
	return true
}

// RightOffset returns the configured trailing blank slots.
func (v Viewport) RightOffset() float64 { return v.rightOffset }

// Latest pins the viewport to the newest bar, resumes following, and exits FitAll.
func (v *Viewport) Latest() bool {
	old := *v
	v.fitAll = false
	if v.space < minSpace || v.space > maxSpace {
		v.space = defaultSpace
	}
	v.follow = true
	v.clamp()
	return *v != old
}

// Prepend shifts history anchors after older bars are prepended, recalculating FitAll if active.
func (v *Viewport) Prepend(added int) {
	if added <= 0 {
		return
	}
	if v.count == 0 {
		v.Reset(added)
		return
	}
	v.count += added
	if v.fitAll {
		v.applyFitAll()
		return
	}
	v.left += float64(added)
	v.clamp()
}

// Append extends the series by one bar, recalculating FitAll if active.
func (v *Viewport) Append() {
	if v.count == 0 {
		v.Reset(1)
		return
	}
	v.count++
	if v.fitAll {
		v.applyFitAll()
		return
	}
	v.clamp()
}

// Resize updates plot width while preserving center (or recomputing FitAll spacing).
func (v *Viewport) Resize(width float64) bool {
	if !data.Finite(width) || width < 0 || width == v.width {
		return false
	}
	if v.fitAll {
		v.width = width
		v.applyFitAll()
		return true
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

// Pan moves the viewport horizontally by bars and exits FitAll.
func (v *Viewport) Pan(bars float64) bool {
	if !data.Finite(bars) || bars == 0 || v.count == 0 || v.width <= 0 {
		return false
	}
	wasFitAll := v.fitAll
	if v.fitAll {
		v.fitAll = false
		v.space = min(maxSpace, max(minSpace, v.space))
	}
	lo, hi := v.limits()
	next := min(hi, max(lo, v.left+bars))
	if !wasFitAll && next == v.left && !(bars > 0 && next == hi && !v.follow) {
		return false
	}
	v.left = next
	v.follow = bars > 0 && next == hi
	return true
}

// Zoom sets regular bar spacing anchored at logical x and exits FitAll.
func (v *Viewport) Zoom(space, x float64) bool {
	if v.width <= 0 || v.count == 0 || !data.Finite(space) || !data.Finite(x) {
		return false
	}
	wasFitAll := v.fitAll
	v.fitAll = false
	space = min(maxSpace, max(minSpace, space))
	if !wasFitAll && space == v.space {
		return false
	}
	x = min(v.width, max(0, x))
	anchor := v.left + x/v.space
	v.space = space
	lo, hi := v.limits()
	if v.follow && (x == v.width || snapIndex(anchor) >= float64(v.count)) {
		v.left = hi
		return true
	}
	v.left = min(hi, max(lo, anchor-x/space))
	v.follow = v.follow && v.left == hi
	return true
}

// FocusRange zooms to display bars [from, to] inclusive and exits follow and FitAll.
func (v *Viewport) FocusRange(from, to int) bool {
	if v.width <= 0 || v.count == 0 || from < 0 || to >= v.count || to <= from {
		return false
	}
	old := *v
	v.fitAll = false
	span := float64(to - from + 1)
	v.space = min(maxSpace, max(minSpace, v.width/span))
	v.left = float64(from)
	v.follow = false
	v.clamp()
	return *v != old
}

// CenterHistorical centers on index without opting into follow mode and exits FitAll.
func (v *Viewport) CenterHistorical(index int) bool {
	if index < 0 || index >= v.count || v.width <= 0 {
		return false
	}
	old := *v
	v.fitAll = false
	if v.space < minSpace || v.space > maxSpace {
		v.space = defaultSpace
	}
	v.follow = false
	v.left = float64(index) + 0.5 - (v.width/v.space)/2
	v.clamp()
	return *v != old
}

func (v Viewport) limits() (lo, hi float64) {
	if v.count == 0 || v.space <= 0 {
		return 0, 0
	}
	span := v.width / v.space
	effectiveGap := min(v.rightOffset, max(0, span-1))
	hi = max(0, float64(v.count)+effectiveGap-span)
	return 0, hi
}

func (v *Viewport) clamp() {
	if v.fitAll {
		v.applyFitAll()
		return
	}
	lo, hi := v.limits()
	if v.follow {
		v.left = hi
	} else {
		v.left = min(hi, max(lo, v.left))
	}
}

// Following reports whether new bars stay pinned to the right edge.
func (v Viewport) Following() bool { return v.follow }

// Space returns logical points per bar.
func (v Viewport) Space() float64 { return v.space }

// Width returns logical plot width.
func (v Viewport) Width() float64 { return v.width }

// Count returns total bar count tracked by the viewport.
func (v Viewport) Count() int { return v.count }

// LODActive reports whether bar spacing is dense enough to use LOD aggregation.
func (v Viewport) LODActive() bool { return v.count > 0 && v.space > 0 && v.space < lodThreshold }

// Projection returns a read-only projection snapshot for logical plot width.
func (v Viewport) Projection(width float64) Projection {
	v.Resize(width)
	return Projection{
		left:   v.left,
		space:  v.space,
		width:  v.width,
		count:  v.count,
		fitAll: v.fitAll,
	}
}

// Projection is an immutable horizontal coordinate transform shared across panes.
type Projection struct {
	left   float64
	space  float64
	width  float64
	count  int
	fitAll bool
}

// Space returns logical points per bar.
func (p Projection) Space() float64 { return p.space }

// Width returns logical plot width.
func (p Projection) Width() float64 { return p.width }

// FitAll reports whether this projection represents FitAll mode.
func (p Projection) FitAll() bool { return p.fitAll }

// LODActive reports whether LOD sampling should be used for this projection.
func (p Projection) LODActive() bool { return p.count > 0 && p.space > 0 && p.space < lodThreshold }

// X maps a continuous series coordinate u to plot-local logical X.
func (p Projection) X(u float64) float64 { return (u - p.left) * p.space }

// Center returns the plot-local logical X of bar index center.
func (p Projection) Center(index int) float64 { return p.X(float64(index) + 0.5) }

// U maps a plot-local logical X to a continuous series coordinate.
func (p Projection) U(x float64) float64 { return p.left + x/p.space }

// Visible returns the half-open index range [From, To) intersecting the plot.
func (p Projection) Visible() Range {
	if p.width <= 0 || p.space <= 0 || p.count == 0 {
		return Range{}
	}
	if p.fitAll {
		return Range{From: 0, To: p.count}
	}
	start := max(0, min(p.count, int(math.Floor(snapIndex(p.left)))))
	end := max(start, min(p.count, int(math.Ceil(snapIndex(p.U(p.width))))))
	return Range{From: start, To: end}
}

// Pick returns the bar index under plot-local logical x.
func (p Projection) Pick(x float64) (int, bool) {
	if !data.Finite(x) || p.space <= 0 || p.count <= 0 || x < 0 || x >= p.width {
		return 0, false
	}
	u := p.U(x)
	i := int(math.Floor(snapIndex(u)))
	if p.fitAll && i >= p.count {
		i = p.count - 1
	}
	if i < 0 || i >= p.count {
		return 0, false
	}
	return i, true
}

// PickUnclamped returns the continuous bar slot (including future whitespace >= count) under x.
func (p Projection) PickUnclamped(x float64) (int, bool) {
	if !data.Finite(x) || p.space <= 0 || x < 0 || x >= p.width {
		return 0, false
	}
	return int(math.Floor(snapIndex(p.U(x)))), true
}

// SlotAt converts plot-local logical x to a non-negative bar slot using snapIndex
// so crosshair picking, anchor placement, and ScreenToData agree on bar boundaries.
func (p Projection) SlotAt(x float64) (int, bool) {
	if !data.Finite(x) || p.space <= 0 {
		return 0, false
	}
	u := p.U(x)
	if !data.Finite(u) {
		return 0, false
	}
	return max(0, int(math.Floor(snapIndex(u)))), true
}

// Slice returns a projection translated for a retained pan slab.
func (p Projection) Slice(left, width float64) Projection {
	p.left = left
	p.width = width
	p.fitAll = false
	return p
}

func snapIndex(value float64) float64 {
	integer := math.Round(value)
	if math.Abs(value-integer) < 1e-10 {
		return integer
	}
	return value
}

// FocusBar plans a normal fixed-spacing view with the target's center inside
// the half-open plot. Unlike FocusRange it distinguishes success from change.
func (v *Viewport) FocusBar(index, span int, ratio float64) (clamped, ok bool) {
	if v.width <= 0 || index < 0 || index >= v.count || span < 1 || !data.Finite(ratio) || ratio < 0 || ratio > 1 {
		return false, false
	}
	n := *v
	want := n.width / float64(span)
	n.space = min(maxSpace, max(minSpace, want))
	n.fitAll, n.follow = false, false
	inset := min(n.width/2, n.space/2)
	anchor := min(n.width-inset, max(inset, ratio*n.width))
	n.left = float64(index) + 0.5 - anchor/n.space
	left := n.left
	n.clamp()
	x := n.Projection(n.width).Center(index)
	if x < 0 || x >= n.width {
		return false, false
	}
	*v = n
	return math.Abs(want-n.space) > 1e-10 || math.Abs(ratio*n.width-anchor) > 1e-10 || math.Abs(left-n.left) > 1e-10, true
}
