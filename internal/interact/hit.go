package interact

import (
	"math"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

// HitTest resolves the top-most target at pt in strict priority order:
// Axis > PaneDivider > OverlayHandle > OverlayBody > PlotArea.
// Hit eligibility follows projected geometry, not the visible anchor timestamps.
func (c *Controller) HitTest(ctx FrameContext, pt gfx.Point) HitResult {
	return c.hitTest(ctx, pt, true)
}

func (c *Controller) hitTest(ctx FrameContext, pt gfx.Point, cached bool) HitResult {
	g := ctx.Layout
	if g.PlotWidth <= 0 || len(g.Panes) == 0 {
		return HitResult{}
	}

	// 1. Axis gutters (Right and Left)
	for _, pane := range g.Panes {
		if pt.Y < pane.Top || pt.Y > pane.Bottom {
			continue
		}
		if g.RightAxisW > 0 && pt.X >= g.PlotRight() && pt.X <= g.Width {
			for _, ax := range pane.Axes {
				if ax.Spec.Side == scene.AxisRight {
					return HitResult{Kind: HitAxis, Pane: pane.ID, Axis: ax.Spec.ID}
				}
			}
		}
		if g.LeftAxisW > 0 && pt.X >= 0 && pt.X < g.PlotLeft {
			for _, ax := range pane.Axes {
				if ax.Spec.Side == scene.AxisLeft {
					return HitResult{Kind: HitAxis, Pane: pane.ID, Axis: ax.Spec.ID}
				}
			}
		}
	}

	// 2. Pane dividers (horizontal gaps between adjacent panes)
	if pt.X >= g.PlotLeft && pt.X <= g.PlotRight() {
		for i := 0; i < len(g.Panes)-1; i++ {
			upper := g.Panes[i]
			lower := g.Panes[i+1]
			midY := (upper.Bottom + lower.Top) / 2
			if math.Abs(pt.Y-midY) <= dividerHitTolerance {
				return HitResult{
					Kind:      HitPaneDivider,
					UpperPane: upper.ID,
					LowerPane: lower.ID,
				}
			}
		}
	}

	// 3 & 4. Overlays (reverse draw order; handle > body; hidden skipped; locked stops penetration)
	var bodyHit HitResult
	// One isolated click should not have to allocate/project an entire
	// overlay document. A normal PaintAll already warms the cache; otherwise
	// the second lookup establishes repeated use and amortizes construction.
	// The first raw lookup has exactly the same priorities and plugin path.
	if cached && len(c.store.items) != 0 && len(c.hitCache.entries) == 0 && !c.hitCache.coldLookup {
		c.hitCache.coldLookup = true
		cached = false
	}
	if cached {
		c.hitCache.prepare(c, ctx)
	}
	for i := len(c.store.items) - 1; i >= 0; i-- {
		ov := c.store.items[i]
		if cached {
			entry := &c.hitCache.entries[i]
			if entry.ready && (entry.skip || (entry.bounded && !entry.bounds.Contains(pt))) {
				continue
			}
		}
		if ov.Hidden {
			continue
		}
		spec, ok := c.reg.Get(ov.Kind)
		if !ok {
			continue
		}
		var frame OverlayFrame
		if cached && c.hitCache.entries[i].ready {
			entry := &c.hitCache.entries[i]
			frame, ok = c.hitCache.entryFrame(entry), true
		} else {
			frame, ok = c.frameFor(ctx, ov.Pane, ov.Axis)
		}
		if !ok {
			continue
		}
		if pt.Y < frame.Pane.Top-handleHitRadius || pt.Y > frame.Pane.Bottom+handleHitRadius {
			continue
		}
		handle, hit := spec.HitTest(*ov, frame, pt)
		if !hit {
			continue
		}
		if ov.Locked {
			if bodyHit.Kind == HitNone {
				return HitResult{Kind: HitOverlayBody, Pane: ov.Pane, Axis: ov.Axis, OverlayID: ov.ID, Handle: -1, Locked: true}
			}
			break
		}
		if handle >= 0 {
			return HitResult{Kind: HitOverlayHandle, Pane: ov.Pane, Axis: ov.Axis, OverlayID: ov.ID, Handle: handle}
		}
		if bodyHit.Kind == HitNone {
			bodyHit = HitResult{Kind: HitOverlayBody, Pane: ov.Pane, Axis: ov.Axis, OverlayID: ov.ID, Handle: -1}
		}
	}
	if bodyHit.Kind != HitNone {
		return bodyHit
	}

	// 5. PlotArea
	if pt.X >= g.PlotLeft && pt.X <= g.PlotRight() {
		if pane, ok := g.PaneAt(pt.Y); ok {
			axID := scene.DefaultAxis
			if len(pane.Axes) > 0 {
				axID = pane.Axes[0].Spec.ID
			}
			return HitResult{Kind: HitPlotArea, Pane: pane.ID, Axis: axID}
		}
	}
	return HitResult{}
}

// ComputeMeasureStats computes exact price delta, percentage change, bar count,
// and total volume between m.Start and m.End using data.Store.RangeAgg.
func ComputeMeasureStats(store *data.Store, m MeasureState) (MeasureStats, bool) {
	if !m.Visible || store == nil || store.Len() == 0 {
		return MeasureStats{}, false
	}
	i1, _, ok1 := scene.ResolveAnchor(store, m.Start)
	i2, _, ok2 := scene.ResolveAnchor(store, m.End)
	if !ok1 || !ok2 {
		return MeasureStats{}, false
	}
	lo, hi := min(i1, i2), max(i1, i2)
	delta := m.End.Value - m.Start.Value
	pct := math.NaN()
	hasPct := m.Start.Value != 0
	if hasPct {
		pct = (delta / m.Start.Value) * 100
	}
	clampedLo := max(0, min(store.Len(), lo))
	clampedHi := max(clampedLo, min(store.Len(), hi+1))
	sumVol := 0.0
	if clampedHi > clampedLo {
		sumVol = store.RangeAgg(clampedLo, clampedHi).SumVolume
	}
	return MeasureStats{
		PriceDelta:    delta,
		PercentChange: pct,
		HasPercent:    hasPct,
		BarCount:      hi - lo + 1,
		SumVolume:     sumVol,
	}, true
}

// ClearHover invalidates the last idle pointer target without re-running hit
// testing. Geometry changes and presses may invalidate the target even if the
// overlay collection is unchanged. The next idle move establishes a new hit.
func (c *Controller) ClearHover() gfx.DirtyMask {
	if c.hover.Kind == HitNone {
		return 0
	}
	c.hover = HitResult{}
	return gfx.DirtyHover
}

// NeedsHoverRefresh is checked only when the overlay collection changed;
// ordinary cursor motion and marker updates do not traverse the store again.
func (c *Controller) NeedsHoverRefresh() bool {
	return (c.hover.Kind == HitOverlayBody || c.hover.Kind == HitOverlayHandle) && c.hoverStoreRev != c.store.rev
}

// RefreshHover revalidates the old pointer target on the current immutable
// frame. Return DirtyHover even if identity is unchanged: geometry/style may
// have changed, and the transient canvas must not retain the old command list.
func (c *Controller) RefreshHover(ctx FrameContext) gfx.DirtyMask {
	if !c.NeedsHoverRefresh() {
		return 0
	}
	c.hover = HitResult{}
	if c.tool == ToolIdle && c.gesture == GestureNone && !c.pointerDown {
		next := c.HitTest(ctx, c.lastPt)
		if next.Kind != HitPlotArea {
			c.hover = next
		}
	}
	c.hoverStoreRev = c.store.rev
	return gfx.DirtyHover
}

// PaintHoveredOverlay draws the currently hovered overlay highlight onto the transient
// -interact layer without re-recording -plot or -drawings.
func (c *Controller) PaintHoveredOverlay(p gfx.Painter, ctx FrameContext, offsetX float64) {
	if c.hover.Kind != HitOverlayBody && c.hover.Kind != HitOverlayHandle {
		return
	}
	ov, ok := c.store.Get(c.hover.OverlayID)
	if !ok || ov.Hidden {
		return
	}
	spec, ok := c.reg.Get(ov.Kind)
	if !ok {
		return
	}
	frame, ok := c.frameFor(ctx, ov.Pane, ov.Axis)
	if !ok {
		return
	}
	frame.OffsetX = offsetX
	p.Save()
	p.ClipRect(gfx.Rect{X: ctx.Layout.PlotLeft - offsetX, Y: frame.Pane.Top, W: ctx.Layout.PlotWidth, H: frame.Pane.Bottom - frame.Pane.Top})
	// Built-in persistent handles already live in -drawings. Plugin
	// callbacks retain their original selected/hovered flags.
	selected := ov.ID == c.selectedID
	switch spec.(type) {
	case axisLineSpec, trendLineSpec, rectangleSpec, parallelChannelSpec, fibSpec, textAnnotationSpec:
		selected = false
	}
	spec.Paint(p, ov, frame, selected, true, false)
	p.Restore()
}

// PaintAll paints persistent overlays and any active draft overlay using one ClipRect per pane.
func (c *Controller) PaintAll(p gfx.Painter, ctx FrameContext, offsetX float64, forExport bool) {
	g := ctx.Layout
	if !forExport && offsetX == 0 {
		c.hitCache.prepare(c, ctx)
	}
	for _, pane := range g.Panes {
		if pane.Bottom <= pane.Top {
			continue
		}
		p.Save()
		p.ClipRect(gfx.Rect{X: g.PlotLeft - offsetX, Y: pane.Top, W: g.PlotWidth, H: pane.Bottom - pane.Top})
		var cachedAxis scene.AxisID
		var cachedFrame OverlayFrame
		var frameValid bool
		for i, ov := range c.store.items {
			if ov.Hidden || ov.Pane != pane.ID {
				continue
			}
			spec, ok := c.reg.Get(ov.Kind)
			if !ok {
				continue
			}
			var frame OverlayFrame
			if !forExport && offsetX == 0 && c.hitCache.entries[i].ready {
				entry := &c.hitCache.entries[i]
				if entry.skip {
					continue
				}
				frame, ok = c.hitCache.entryFrame(entry), true
			} else {
				if !frameValid || cachedAxis != ov.Axis {
					cachedFrame, frameValid = c.frameFor(ctx, ov.Pane, ov.Axis)
					cachedAxis = ov.Axis
				}
				frame, ok = cachedFrame, frameValid
			}
			if !ok {
				continue
			}
			frame.OffsetX = offsetX
			selected := !forExport && ov.ID == c.selectedID
			if !selected && c.paintSingleLine(p, spec, *ov, frame) {
				continue
			}
			// Persistent rendering never bakes a transient hover into the
			// recorded frame, even when an unrelated marker is refreshed.
			spec.Paint(p, *ov, frame, selected, false, false)
		}
		if !forExport && c.draft != nil && c.draft.Pane == pane.ID {
			if spec, ok := c.reg.Get(c.draft.Kind); ok {
				if frame, ok := c.frameFor(ctx, c.draft.Pane, c.draft.Axis); ok {
					frame.OffsetX = offsetX
					spec.Paint(p, *c.draft, frame, true, false, true)
				}
			}
		}
		p.Restore()
	}
}

// A single-segment fast path reuses engine-thread scratch; no paths are
// reordered, and overlapping translucent graphics still composite individually.
func (c *Controller) paintSingleLine(p gfx.Painter, spec OverlaySpec, ov Overlay, f OverlayFrame) bool {
	var seg gfx.Segment
	switch s := spec.(type) {
	case axisLineSpec:
		if len(ov.Points) == 0 {
			return true
		}
		switch s.mode {
		case axisLineHorizontal:
			y := f.Pixel.StrokeY(f.Scale.Y(ov.Points[0].Value, f.Axis.Top, f.Axis.Bottom))
			if !data.Finite(y) {
				return true
			}
			seg = gfx.Segment{X1: f.Layout.PlotLeft - f.OffsetX, Y1: y, X2: f.Layout.PlotRight() - f.OffsetX, Y2: y}
		case axisLineVertical:
			pt, ok := f.AnchorToScreen(ov.Points[0])
			if !ok {
				return true
			}
			x := f.Pixel.StrokeX(pt.X)
			seg = gfx.Segment{X1: x, Y1: f.Axis.Top, X2: x, Y2: f.Axis.Bottom}
		case axisLineHorizontalRay:
			pt, ok := f.AnchorToScreen(ov.Points[0])
			if !ok {
				return true
			}
			y := f.Pixel.StrokeY(pt.Y)
			x1 := f.Layout.PlotRight() - f.OffsetX
			if x1 <= pt.X {
				return true
			}
			seg = gfx.Segment{X1: pt.X, Y1: y, X2: x1, Y2: y}
		}
	case trendLineSpec:
		var pts [2]gfx.Point
		if resolvePoints(ov, f, pts[:]) != 2 {
			return true
		}
		a, b, ok := s.endpoints(pts[0], pts[1], f)
		if !ok {
			return true
		}
		seg = gfx.Segment{X1: a.X, Y1: a.Y, X2: b.X, Y2: b.Y}
	default:
		return false
	}
	col, lw, dash, _ := resolveStyle(ov, f, false)
	// Export records into its independently owned Tape but the call is
	// synchronous. The Painter copies/records data before returning.
	c.segBatch = append(c.segBatch[:0], seg)
	p.StrokeSegments(col, lw, dash, c.segBatch)
	return true
}
