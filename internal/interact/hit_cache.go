package interact

import (
	"maps"
	"math"
	"slices"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

type resolvedAnchors struct {
	anchors     [3]scene.Anchor
	indices     [3]int
	indexValid  [3]bool
	screen      [3]gfx.Point
	screenValid [3]bool
	n           int
}

func (r *resolvedAnchors) lookup(a scene.Anchor) (gfx.Point, bool) {
	for i := 0; i < r.n; i++ {
		if r.anchors[i] == a {
			return r.screen[i], r.screenValid[i]
		}
	}
	return gfx.Point{}, false
}

type hitCacheEntry struct {
	ready, skip, bounded bool
	frameIndex           int
	resolved             resolvedAnchors
	bounds               gfx.Rect
}
type cachedOverlayFrame struct {
	key   scene.AxisKey
	frame OverlayFrame
	valid bool
}
type overlayHitCache struct {
	primary             *data.Store
	timeRev, overlayRev uint64
	layout              scene.LayoutSnapshot
	scales              map[scene.AxisKey]scene.PriceScale
	pixel               gfx.PixelAlign
	precision           int
	colors              [4]gfx.Color
	entries             []hitCacheEntry
	frames              []cachedOverlayFrame
	coldLookup          bool
}

func (h *overlayHitCache) entryFrame(e *hitCacheEntry) OverlayFrame {
	f := h.frames[e.frameIndex].frame
	f.resolved = &e.resolved
	return f
}

// A bounded, collision-checked memo for repeated timestamps during an anchor
// cache build. It is only an acceleration: mismatches use exact resolution.
type timeMemoEntry struct {
	timestamp int64
	offset    int
	index     int
	valid     bool
	used      bool
}
type anchorTimeMemo [256]timeMemoEntry

func (m *anchorTimeMemo) resolve(store *data.Store, a scene.Anchor) (int, bool) {
	if scene.ValidateAnchor(a) != nil {
		return -1, false
	}
	ts := uint64(a.Timestamp)
	s := &m[(ts^(ts>>9)^(ts>>21)^uint64(a.OffsetBars)*0x9e3779b9)&255]
	if s.used && s.timestamp == a.Timestamp && s.offset == a.OffsetBars {
		return s.index, s.valid
	}
	i, _, ok := scene.ResolveAnchor(store, a)
	*s = timeMemoEntry{timestamp: a.Timestamp, offset: a.OffsetBars, index: i, valid: ok, used: true}
	return i, ok
}

func sameOverlayLayout(a, b scene.LayoutSnapshot) bool {
	if a.Time != b.Time || a.PlotLeft != b.PlotLeft || a.PlotWidth != b.PlotWidth || a.Width != b.Width || a.Height != b.Height || len(a.Panes) != len(b.Panes) {
		return false
	}
	for i, p := range a.Panes {
		q := b.Panes[i]
		if p.ID != q.ID || p.Top != q.Top || p.Bottom != q.Bottom || !slices.Equal(p.Axes, q.Axes) {
			return false
		}
	}
	return true
}
func (h *overlayHitCache) prepare(c *Controller, ctx FrameContext) {
	var timeRev uint64
	if ctx.Primary != nil {
		timeRev = ctx.Primary.TimeRev()
	}
	colors := [4]gfx.Color{ctx.Accent, ctx.TextColor, ctx.BGColor, ctx.GridColor}
	sameAnchors := h.primary == ctx.Primary && h.timeRev == timeRev && h.overlayRev == c.store.rev && len(h.entries) == len(c.store.items)
	if sameAnchors && h.pixel == ctx.Pixel && h.precision == ctx.Precision && h.colors == colors && sameOverlayLayout(h.layout, ctx.Layout) && maps.Equal(h.scales, ctx.Scales) {
		return
	}
	if len(c.store.items) == 0 {
		h.coldLookup = false
	}
	h.primary, h.timeRev, h.overlayRev = ctx.Primary, timeRev, c.store.rev
	h.layout, h.pixel, h.precision, h.colors = ctx.Layout, ctx.Pixel, ctx.Precision, colors
	// Layout snapshots are immutable; caller scale maps are not assumed so.
	if h.scales == nil {
		h.scales = make(map[scene.AxisKey]scene.PriceScale, len(ctx.Scales))
	}
	clear(h.scales)
	maps.Copy(h.scales, ctx.Scales)
	if !sameAnchors {
		clear(h.entries)
		h.entries = slices.Grow(h.entries[:0], len(c.store.items))[:len(c.store.items)]
		clear(h.entries)
	}
	// Every cached overlay in a pane/axis shares the heavy frame snapshot.
	clear(h.frames)
	h.frames = h.frames[:0]
	var memo anchorTimeMemo
	for i, ov := range c.store.items {
		e := &h.entries[i]
		e.ready, e.skip, e.bounded = false, false, false
		if ov.Hidden {
			e.ready, e.skip = true, true
			continue
		}
		spec, ok := c.reg.Get(ov.Kind)
		if !ok {
			continue
		}
		// Custom specs and text use the original dynamic frame and metrics.
		switch spec.(type) {
		case axisLineSpec, trendLineSpec, rectangleSpec, parallelChannelSpec, fibSpec:
		default:
			continue
		}
		e.ready = true
		key := scene.AxisKey{Pane: ov.Pane, Axis: ov.Axis}
		fi := -1
		for j := range h.frames {
			if h.frames[j].key == key {
				fi = j
				break
			}
		}
		if fi < 0 {
			f, valid := c.frameFor(ctx, ov.Pane, ov.Axis)
			f.Measurer = nil
			fi = len(h.frames)
			h.frames = append(h.frames, cachedOverlayFrame{key: key, frame: f, valid: valid})
		}
		e.frameIndex = fi
		r := &e.resolved
		// L1 depends only on the timeline and the overlay document. Even if
		// an axis is temporarily absent, resolve anchors for later geometry.
		if !sameAnchors {
			r.n = min(3, len(ov.Points))
			for j := 0; j < r.n; j++ {
				a := ov.Points[j]
				r.anchors[j] = a
				r.indices[j], r.indexValid[j] = memo.resolve(ctx.Primary, a)
			}
		}
		if !h.frames[fi].valid {
			e.skip = true
			continue
		}
		// L2 depends on projection. Resolve each anchor to a screen point
		// once per geometry change, not again during bounds/paint/hit work.
		f := &h.frames[fi].frame
		for j := 0; j < r.n; j++ {
			r.screenValid[j] = false
			if r.indexValid[j] {
				r.screen[j], r.screenValid[j] = f.projectAnchor(r.anchors[j], r.indices[j])
			}
		}
		e.bounds, e.bounded = conservativeBounds(spec, *ov, h.entryFrame(e))
	}
}

// Conservative screen bounds include handles and derived geometry regardless of
// whether the anchor timestamps fall in the current viewport. Text and plugin
// specs bypass this geometry cache and use their real hit/measurement paths.
func conservativeBounds(spec OverlaySpec, ov Overlay, f OverlayFrame) (gfx.Rect, bool) {
	var pts [3]gfx.Point
	n := resolvePoints(ov, f, pts[:])
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	add := func(p gfx.Point) {
		minX = min(minX, p.X)
		maxX = max(maxX, p.X)
		minY = min(minY, p.Y)
		maxY = max(maxY, p.Y)
	}
	for _, p := range pts[:n] {
		add(p)
	}
	switch s := spec.(type) {
	case axisLineSpec:
		if len(ov.Points) == 0 {
			return gfx.Rect{}, false
		}
		switch s.mode {
		case axisLineHorizontal:
			y := f.Scale.Y(ov.Points[0].Value, f.Axis.Top, f.Axis.Bottom)
			add(gfx.Point{X: f.Layout.PlotLeft, Y: y})
			add(gfx.Point{X: f.Layout.PlotRight(), Y: y})
		case axisLineVertical:
			if n < 1 {
				return gfx.Rect{}, false
			}
			add(gfx.Point{X: pts[0].X, Y: f.Axis.Top})
			add(gfx.Point{X: pts[0].X, Y: f.Axis.Bottom})
		case axisLineHorizontalRay:
			if n < 1 {
				return gfx.Rect{}, false
			}
			add(gfx.Point{X: f.Layout.PlotRight(), Y: pts[0].Y})
		}
	case trendLineSpec:
		if n < 2 {
			return gfx.Rect{}, false
		}
		if a, b, ok := s.endpoints(pts[0], pts[1], f); ok {
			add(a)
			add(b)
		}
	case rectangleSpec, fibSpec:
		if n < 2 {
			return gfx.Rect{}, false
		}
	case parallelChannelSpec:
		if n < 3 {
			return gfx.Rect{}, false
		}
		a, b := channelOffsets(pts[0], pts[1], pts[2])
		add(a)
		add(b)
	default:
		return gfx.Rect{}, false
	}
	pad := max(handleHitRadius, lineHitRadius) + 1
	// Non-finite/overflow geometry is never culled by the fast path.
	if !data.Finite(minX) || !data.Finite(minY) || !data.Finite(maxX) || !data.Finite(maxY) {
		return gfx.Rect{}, false
	}
	r := gfx.Rect{X: minX - pad, Y: minY - pad, W: maxX - minX + 2*pad, H: maxY - minY + 2*pad}
	if !data.Finite(r.W) || !data.Finite(r.H) {
		return gfx.Rect{}, false
	}
	return r, true
}
