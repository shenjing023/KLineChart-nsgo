package render

import (
	"math"

	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
)

// RasterRegion snaps the crop outward on the same device-pixel grid used by
// the full chart pass. Translating by its origin preserves dash phase,
// fractional text positions and the original antialiasing.
func RasterRegion(gfxRect gfx.Rect, width, height, ratio float64) gfx.Rect {
	if gfxRect.Empty() || width <= 0 || height <= 0 {
		return gfx.Rect{}
	}
	lo := func(v float64) float64 { return math.Floor(v*ratio+1e-7) / ratio }
	hi := func(v float64) float64 { return math.Ceil(v*ratio-1e-7) / ratio }
	x := max(0, lo(gfxRect.X))
	y := max(0, lo(gfxRect.Y))
	right := min(hi(width), hi(gfxRect.Right()))
	bottom := min(hi(height), hi(gfxRect.Bottom()))
	if right <= x || bottom <= y {
		return gfx.Rect{}
	}
	return gfx.Rect{X: x, Y: y, W: right - x, H: bottom - y}
}

// CursorRasterPart is one disjoint screen crop of the original cursor pass.
// All overlapping primitives are replayed together inside the same crop,
// preserving premultiplied alpha and a single batched crosshair path even
// for custom translucent cursors. Crops never change the export pass.
type CursorRasterPart struct {
	Bounds gfx.Rect
	Scope  Scope
}

// CursorRasterPartCount bounds the number of disjoint cursor raster crops.
const CursorRasterPartCount = 7

// CursorRasterParts partitions the cursor into at most three wide bands (card,
// horizontal line + value badge, time badge) and the thin vertical-line gaps.
// Horizontal offsets for text remain unchanged to preserve native glyph
// rasterization. Overlapping primitives are painted together in a single crop.
func CursorRasterParts(req *FrameRequest) [CursorRasterPartCount]CursorRasterPart {
	var out [CursorRasterPartCount]CursorRasterPart
	if !hasUI(req) || !req.Cursor.Shown {
		return out
	}
	g, cur := req.Layout, req.Cursor
	cx := 0.0
	validIndex := cur.Index >= 0 && cur.Index < req.Primary.Len()
	crosshair := false
	if validIndex {
		cx = g.PlotLeft + g.Time.Center(cur.Index)
		crosshair = cx >= g.PlotLeft && cx <= g.PlotRight()
	}
	const guard = 4.0
	ratio := req.Pixel.Ratio
	if ratio <= 0 {
		ratio = 1
	}
	band := func(top, bottom float64) gfx.Rect {
		return RasterRegion(gfx.Rect{Y: top, W: g.Width, H: bottom - top}, g.Width, g.Height, ratio)
	}
	var wide [3]gfx.Rect
	var scopes [3]Scope
	n := 0
	add := func(r gfx.Rect, scope Scope) {
		if !r.Empty() {
			wide[n], scopes[n] = r, scope
			n++
		}
	}
	var tooltip gfx.Rect
	if req.TooltipMode == TooltipFloating {
		// BuildOHLCVLines has five rows at 16pt and MeasureTooltip adds 12pt.
		tooltip = band(g.Top()+8-guard, g.Top()+8+5*16+12+guard)
		add(tooltip, ScopeTooltip)
	}
	if validIndex && !cur.Remote && cur.Y >= g.Top() && cur.Y <= g.Bottom() && (crosshair || req.ShowCursorBadges) {
		scope, margin := Scope(0), guard
		if crosshair {
			scope |= ScopeCrosshair
		}
		if req.ShowCursorBadges {
			scope |= ScopeBadges
			// Value badge clamps within its axis but is never farther than
			// its full height from the cursor's Y.
			margin += badgeHeight
		}
		add(band(cur.Y-margin, cur.Y+margin), scope)
	}
	if req.ShowCursorBadges && crosshair {
		add(band(g.Bottom()+3-guard, g.Bottom()+3+badgeHeight+guard), ScopeBadges)
	}
	// Sort and merge (at most three bands). Each pixel belongs to one crop.
	for i := 1; i < n; i++ {
		for j := i; j > 0 && wide[j].Y < wide[j-1].Y; j-- {
			wide[j], wide[j-1] = wide[j-1], wide[j]
			scopes[j], scopes[j-1] = scopes[j-1], scopes[j]
		}
	}
	m := 0
	for i := 0; i < n; i++ {
		if m != 0 && wide[i].Y <= wide[m-1].Bottom()+1e-7 {
			wide[m-1].H = max(wide[m-1].Bottom(), wide[i].Bottom()) - wide[m-1].Y
			scopes[m-1] |= scopes[i]
		} else {
			wide[m], scopes[m] = wide[i], scopes[i]
			m++
		}
	}
	var vertical gfx.Rect
	if crosshair {
		sx := req.Pixel.StrokeX(cx)
		vertical = RasterRegion(gfx.Rect{X: sx - guard, Y: g.Top() - guard, W: 2 * guard, H: g.Bottom() - g.Top() + 2*guard}, g.Width, g.Height, ratio)
	}
	k := 0
	gap := func(top, bottom float64) {
		if !vertical.Empty() && bottom > top+1e-7 {
			out[k] = CursorRasterPart{gfx.Rect{X: vertical.X, Y: top, W: vertical.W, H: bottom - top}, ScopeCrosshair}
			k++
		}
	}
	y := vertical.Y
	for i := 0; i < m; i++ {
		if crosshair {
			gap(y, min(wide[i].Y, vertical.Bottom()))
			y = max(y, wide[i].Bottom())
			scopes[i] |= ScopeCrosshair
		}
		out[k] = CursorRasterPart{wide[i], scopes[i]}
		k++
	}
	if crosshair {
		gap(y, vertical.Bottom())
	}
	// Retain the cursor TestID on the floating-card crop.
	if !tooltip.Empty() {
		for i := range k {
			if out[i].Scope.Has(ScopeTooltip) {
				out[0], out[i] = out[i], out[0]
				break
			}
		}
	}
	// NSGo stores layout sizes as float32 and Linux allocates ceil(size*scale)
	// pixels. Round down solely when float32 would add an unintended final row.
	for i := range k {
		r := &out[i].Bounds
		r.W = rasterExtent(r.W, ratio)
		r.H = rasterExtent(r.H, ratio)
	}
	return out
}

func rasterExtent(size, ratio float64) float64 {
	pixels := math.Round(size * ratio)
	n := float32(pixels / ratio)
	if float64(n)*ratio > pixels {
		n = math.Nextafter32(n, 0)
	}
	return float64(n)
}
