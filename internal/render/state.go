package render

import (
	"math"

	"github.com/shenjing023/KLineChart-nsgo/internal/compute"
	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

const (
	panSlabGuard    = 200.0
	maxPanSlabPx    = 8_000_000.0
	maxPanSlabW     = 1750.0
	maxPanSlabH     = 950.0
	badgeHeight     = 18.0
	fixedTooltipY   = 2.0
	fixedTooltipH   = 20.0
	legendTopOffset = 2.0
)

// ScaleSnapshot caches computed axis scales for the visible bar range.
type ScaleSnapshot struct {
	Visible   scene.Range
	LODActive bool
	Scales    map[scene.AxisKey]scene.PriceScale
}

// Equal reports whether two ScaleSnapshots have identical axis bounds and modes.
func (s *ScaleSnapshot) Equal(other *ScaleSnapshot) bool {
	if s == other {
		return true
	}
	if s == nil || other == nil || len(s.Scales) != len(other.Scales) || s.LODActive != other.LODActive {
		return false
	}
	for k, v := range s.Scales {
		ov, ok := other.Scales[k]
		if !ok || ov != v {
			return false
		}
	}
	return true
}

// CursorSnapshot describes the active local or synced crosshair state.
type CursorSnapshot struct {
	Shown    bool
	Remote   bool
	TimeOnly bool // keep the time line without a horizontal line or value badge
	Index    int
	X        float64 // Chart-local logical X (includes PlotLeft)
	Y        float64 // Chart-local logical Y
	Pane     scene.PaneID
	Axis     scene.AxisID
}

// FrameSnapshot holds lazily updated immutable sub-snapshots for one frame.
// Pure cursor/hover updates preserve Layout and Scales pointers without recomputing them.
type FrameSnapshot struct {
	Layout *scene.LayoutSnapshot
	Scales *ScaleSnapshot
	Cursor *CursorSnapshot
}

// CommitInput supplies the read-only model inputs used by FrameState.Commit.
type CommitInput struct {
	Width   float64
	Height  float64
	Model   *scene.Model
	VP      scene.Viewport
	Primary *data.Store
	Compute *compute.Engine
	Cursor  CursorSnapshot
}

// FrameState maintains cached sub-snapshots and updates only the layers marked in DirtyMask.
type FrameState struct {
	layout *scene.LayoutSnapshot
	scales *ScaleSnapshot
	cursor *CursorSnapshot
}

// Commit refreshes invalidated sub-snapshots according to mask and returns the active FrameSnapshot.
func (fs *FrameState) Commit(mask gfx.DirtyMask, in CommitInput) FrameSnapshot {
	needLayout := fs.layout == nil || mask.Has(gfx.DirtyLayout|gfx.DirtyViewport|gfx.DirtyData)
	if needLayout && in.Model != nil {
		if fs.layout == nil || mask.Has(gfx.DirtyLayout) || fs.layout.Width != in.Width || fs.layout.Height != in.Height {
			l := in.Model.Layout(in.Width, in.Height, in.VP)
			fs.layout = &l
		} else {
			l := *fs.layout
			l.Time = in.VP.Projection(l.PlotWidth)
			fs.layout = &l
		}
	}
	needScales := fs.scales == nil || needLayout || mask.Has(gfx.DirtyScale)
	if needScales && in.Model != nil && fs.layout != nil {
		vis := fs.layout.Time.Visible()
		scales := in.Model.ComputeScales(in.Primary, in.Compute, *fs.layout, vis)
		fs.scales = &ScaleSnapshot{
			Visible:   vis,
			LODActive: fs.layout.Time.LODActive(),
			Scales:    scales,
		}
	}
	needCursor := fs.cursor == nil || mask.Has(gfx.DirtyCursor|gfx.DirtyLayout|gfx.DirtyViewport|gfx.DirtyData|gfx.DirtyTail)
	// A tail quote often leaves the cursor state identical. Retain the
	// immutable snapshot rather than allocate one on every live update.
	if needCursor && (fs.cursor == nil || *fs.cursor != in.Cursor) {
		c := in.Cursor
		fs.cursor = &c
	}
	return FrameSnapshot{
		Layout: fs.layout,
		Scales: fs.scales,
		Cursor: fs.cursor,
	}
}

// Snapshot returns the last committed snapshot without recomputing.
func (fs *FrameState) Snapshot() FrameSnapshot {
	return FrameSnapshot{
		Layout: fs.layout,
		Scales: fs.scales,
		Cursor: fs.cursor,
	}
}

// TailRegion is the narrow plot-local horizontal band [Left, Left+Width] covering
// the newest bar and its connector from the prior bar.
type TailRegion struct {
	Left  float64
	Width float64
	Valid bool
}

// TailContext controls narrow tail rendering and base-layer tail clipping.
type TailContext struct {
	Active             bool
	BarRange           scene.Range // Discrete bars/candles/volume/histogram/dots: [last, last+1)
	ConnectRange       scene.Range // Continuous lines/area: [last-1, last+1)
	OffsetX            float64     // Plot-local X of the tail canvas origin (tile.Left)
	BaseTailClipX      float64     // When BaseTailClipActive on base pass, clips continuous area/line at this plot-local X
	BaseTailClipActive bool        // Explicitly enables tail clipping even when BaseTailClipX == 0
}

// CandleWidth returns logical candle body width for bar spacing.
func CandleWidth(space float64) float64 {
	return min(18, space*0.69)
}

// ComputeTailRegion resolves the narrow tail tile for the rightmost bar in layout.
func ComputeTailRegion(g scene.LayoutSnapshot, barCount int) TailRegion {
	r := g.Time.Visible()
	if g.PlotWidth <= 0 || r.From == r.To || r.To != barCount || g.Time.LODActive() {
		return TailRegion{}
	}
	last := g.Time.Center(barCount - 1)
	half := max(0.5, CandleWidth(g.Time.Space())/2)
	start := last - half
	if barCount-2 >= r.From {
		start = min(start, g.Time.Center(barCount-2))
	}
	left := max(0, math.Floor(start-2))
	right := min(g.PlotWidth, math.Ceil(last+half+2))
	if right <= left {
		return TailRegion{}
	}
	return TailRegion{Left: left, Width: right - left, Valid: true}
}

// PanSlab retains a wider horizontal strip of the plot area across drag gestures
// covering every active axis (right, left, and overlay) in every visible pane.
type PanSlab struct {
	Layout scene.LayoutSnapshot
	FirstU float64
	EndU   float64
	Scales map[scene.AxisKey]scene.PriceScale
}

func containsScale(old, cur scene.PriceScale) bool {
	// Linear and Log axes do not depend on Base; Percent locks the slab's Base during continuous drag.
	return old.Mode == cur.Mode && cur.Low >= old.Low && cur.High <= old.High
}

func unionScale(cur, old scene.PriceScale) scene.PriceScale {
	if cur.Mode != old.Mode {
		return cur
	}
	out := cur
	out.Low = min(cur.Low, old.Low)
	out.High = max(cur.High, old.High)
	if out.Mode == scene.ScalePercent && old.Base > 0 {
		out.Base = old.Base
	}
	if out.Mode == scene.ScaleLog && out.Low <= 0 {
		if cur.Low > 0 {
			return cur
		}
		out.Mode = scene.ScaleLinear
	}
	return out
}

// Covers reports whether slab spans the visible horizontal coordinates of g at the same zoom.
func (s *PanSlab) Covers(g scene.LayoutSnapshot) bool {
	if s == nil || g.Time.FitAll() || g.Time.LODActive() {
		return false
	}
	return g.Time.Space() == s.Layout.Time.Space() &&
		g.PlotLeft == s.Layout.PlotLeft &&
		g.Time.U(0) >= s.FirstU &&
		g.Time.U(g.PlotWidth) <= s.EndU
}

// Reusable reports whether slab covers g and encloses every active axis scale in next.
func (s *PanSlab) Reusable(g scene.LayoutSnapshot, next map[scene.AxisKey]scene.PriceScale) bool {
	if !s.Covers(g) || len(next) != len(s.Scales) {
		return false
	}
	for k, cur := range next {
		old, ok := s.Scales[k]
		if !ok || !containsScale(old, cur) {
			return false
		}
	}
	return true
}

// BuildOrReusePanSlab reuses prev when possible or constructs a monotonically widened PanSlab.
// Returns (slab, changed, ok). When ok is false, the caller should fall back to normal redraw.
func BuildOrReusePanSlab(
	prev *PanSlab,
	cur scene.LayoutSnapshot,
	beforeScales, curScales map[scene.AxisKey]scene.PriceScale,
	pixelRatio float64,
) (slab *PanSlab, changed bool, ok bool) {
	vis := cur.Time.Visible()
	if vis.From >= vis.To || cur.Time.FitAll() || cur.Time.LODActive() {
		return nil, prev != nil, false
	}
	scale := max(1.0, pixelRatio)
	area := (cur.PlotWidth + 2*panSlabGuard) * cur.Height * scale * scale
	if cur.PlotWidth > maxPanSlabW || cur.Height > maxPanSlabH || area > maxPanSlabPx {
		return nil, prev != nil, false
	}
	if prev != nil && prev.Reusable(cur, curScales) {
		return prev, false, true
	}

	merged := make(map[scene.AxisKey]scene.PriceScale, len(curScales))
	for k, v := range curScales {
		merged[k] = v
	}
	if prev == nil {
		for k, old := range beforeScales {
			if curV, exists := merged[k]; exists {
				merged[k] = unionScale(curV, old)
			}
		}
	} else if prev.Covers(cur) {
		for k, old := range prev.Scales {
			if curV, exists := merged[k]; exists {
				merged[k] = unionScale(curV, old)
			}
		}
	}

	origin := cur.Time.U(-panSlabGuard)
	end := cur.Time.U(cur.PlotWidth + panSlabGuard)
	slabLayout := cur
	slabLayout.PlotWidth = cur.PlotWidth + 2*panSlabGuard
	slabLayout.Time = cur.Time.Slice(origin, slabLayout.PlotWidth)
	return &PanSlab{
		Layout: slabLayout,
		FirstU: origin,
		EndU:   end,
		Scales: merged,
	}, true, true
}
