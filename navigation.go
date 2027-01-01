package klinechart

import (
	"sort"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

// MatchMode controls time matching inside loaded history.
type MatchMode uint8

// Supported opening-time match modes.
const (
	MatchExact MatchMode = iota
	MatchFloor
	MatchNearest
)

// CursorTarget specifies a price in the selected pane and axis domain.
type CursorTarget struct {
	Pane  PaneID
	Axis  AxisID
	Value float64
}

// FocusRequest selects a bar by opening time; SpanBars includes the target.
type FocusRequest struct {
	Generation  uint64
	OpenTimeMS  int64
	SpanBars    int
	AnchorRatio float64
	Match       MatchMode
	Cursor      *CursorTarget
}

// FocusResult reports the actual bar and post-clamp viewport. Changed=false is success.
type FocusResult struct {
	OpenTimeMS                            int64
	Index                                 int
	Range                                 Range
	Exact, Clamped, Changed, PriceVisible bool
}

// TimeRangeResult separates requested loaded bars from the actual viewport.
type TimeRangeResult struct {
	Matched, Range   Range
	Clamped, Changed bool
}

type programAnchor struct {
	active bool
	ts     int64
	target CursorTarget
}

func (c *Chart) ready(gen uint64) error {
	if gen == 0 || gen != c.generation {
		return ErrSeries
	}
	f := c.frame.Snapshot()
	if f.Layout == nil || f.Scales == nil || c.vp.Width() <= 0 || c.bounds.Height <= 0 {
		return ErrNotReady
	}
	return nil
}
func (c *Chart) resolveTime(ts int64, m MatchMode) (int, bool, error) {
	if m > MatchNearest {
		return 0, false, ErrNavigation
	}
	n := c.store.Len()
	if n == 0 || ts < c.store.Timestamp(0) || ts > c.store.Timestamp(n-1) {
		return 0, false, ErrRangeNotLoaded
	}
	if i, ok := c.store.Index(ts); ok {
		return i, true, nil
	}
	if m == MatchExact {
		return 0, false, ErrBarNotFound
	}
	i, _ := c.store.FloorIndex(ts)
	// Unsigned differences are exact even for signed timestamps spanning epoch zero.
	if m == MatchNearest && uint64(c.store.Timestamp(i+1))-uint64(ts) < uint64(ts)-uint64(c.store.Timestamp(i)) {
		i++
	}
	return i, false, nil
}
func (c *Chart) makeAnchor(ts int64, t *CursorTarget) (programAnchor, error) {
	if t == nil {
		return programAnchor{}, nil
	}
	a := *t
	if a.Pane == "" {
		a.Pane = PricePane
	}
	if a.Axis == "" {
		a.Axis = DefaultAxis
	}
	if !data.Finite(a.Value) {
		return programAnchor{}, ErrNavigation
	}
	if !c.scene.HasPaneAxis(a.Pane, a.Axis) {
		return programAnchor{}, ErrAxis
	}
	l := c.frame.Snapshot().Layout
	p, ok := l.PaneByID(a.Pane)
	if !ok {
		return programAnchor{}, ErrNotReady
	}
	if top, bot, ok := p.AxisRect(a.Axis); !ok || bot <= top {
		return programAnchor{}, ErrNotReady
	}
	return programAnchor{active: true, ts: ts, target: a}, nil
}
func (c *Chart) projectProgram(l scene.LayoutSnapshot, scales map[scene.AxisKey]scene.PriceScale) render.CursorSnapshot {
	a := c.program
	i, ok := c.store.Index(a.ts)
	if !ok {
		return render.CursorSnapshot{}
	}
	x := l.Time.Center(i)
	if x < 0 || x >= l.PlotWidth {
		return render.CursorSnapshot{}
	}
	p, ok := l.PaneByID(a.target.Pane)
	if !ok {
		return render.CursorSnapshot{}
	}
	top, bot, ok := p.AxisRect(a.target.Axis)
	if !ok || bot <= top {
		return render.CursorSnapshot{}
	}
	key := scene.AxisKey{Pane: p.ID, Axis: a.target.Axis}
	sc, ok := scales[key]
	cur := render.CursorSnapshot{Shown: true, Index: i, X: l.PlotLeft + x, Pane: p.ID, Axis: a.target.Axis, TimeOnly: true}
	if ok && a.target.Value >= sc.Low && a.target.Value <= sc.High {
		y := sc.Y(a.target.Value, top, bot)
		if data.Finite(y) {
			cur.Y = y
			cur.TimeOnly = false
		}
	}
	return cur
}
func (c *Chart) publishFocus(v scene.Viewport, a programAnchor, syncRange bool) bool {
	moved := v != c.vp
	changed := moved || c.program != a || c.sync.hasSyncedTS || (!a.active && c.cursor.Shown)
	c.scope.Batch(func() {
		if changed {
			mask := gfx.DirtyCursor
			if moved {
				c.vp = v
				c.clearPanSlab()
				mask |= gfx.DirtyViewport | gfx.DirtyScale
			}
			c.clearSyncedCursor()
			c.program = a
			if !a.active {
				c.cursor = render.CursorSnapshot{}
			}
			c.commit(mask)
		}
		if syncRange {
			c.broadcastTimeRange()
		}
		c.broadcastCursor()
	})
	return changed
}

// FocusBar validates the complete request before atomically publishing the view,
// cursor and linked charts. Missing pages are the host's responsibility.
func (c *Chart) FocusBar(r FocusRequest) (FocusResult, error) {
	if err := c.ready(r.Generation); err != nil {
		return FocusResult{}, err
	}
	if r.SpanBars <= 0 || !data.Finite(r.AnchorRatio) || r.AnchorRatio < 0 || r.AnchorRatio > 1 {
		return FocusResult{}, ErrNavigation
	}
	i, exact, e := c.resolveTime(r.OpenTimeMS, r.Match)
	if e != nil {
		return FocusResult{}, e
	}
	ts := c.store.Timestamp(i)
	a, e := c.makeAnchor(ts, r.Cursor)
	if e != nil {
		return FocusResult{}, e
	}
	v := c.vp
	clamped, ok := v.FocusBar(i, r.SpanBars, r.AnchorRatio)
	if !ok {
		return FocusResult{}, ErrRangeNotLoaded
	}
	changed := c.publishFocus(v, a, true)
	return FocusResult{ts, i, v.Projection(v.Width()).Visible(), exact, clamped, changed, a.active && c.cursor.Shown && !c.cursor.TimeOnly}, nil
}

// SetCrosshair sets an exact visible bar's cursor without scrolling or changing zoom.
func (c *Chart) SetCrosshair(gen uint64, ts int64, t CursorTarget) (bool, error) {
	if e := c.ready(gen); e != nil {
		return false, e
	}
	i, _, e := c.resolveTime(ts, MatchExact)
	if e != nil {
		return false, e
	}
	p := c.vp.Projection(c.vp.Width())
	x := p.Center(i)
	if x < 0 || x >= p.Width() {
		return false, ErrRangeNotLoaded
	}
	a, e := c.makeAnchor(ts, &t)
	if e != nil {
		return false, e
	}
	c.publishFocus(c.vp, a, false)
	return c.cursor.Shown && !c.cursor.TimeOnly, nil
}

// ClearCrosshair clears local and linked cursors without emitting a click.
func (c *Chart) ClearCrosshair() { c.publishFocus(c.vp, programAnchor{}, false) }

// SetVisibleTimeRange selects bar openings in [from,to), never an inclusive right endpoint.
func (c *Chart) SetVisibleTimeRange(gen uint64, from, to int64) (TimeRangeResult, error) {
	if e := c.ready(gen); e != nil {
		return TimeRangeResult{}, e
	}
	if from >= to {
		return TimeRangeResult{}, ErrNavigation
	}
	n := c.store.Len()
	lower := func(ts int64) int { return sort.Search(n, func(i int) bool { return c.store.Timestamp(i) >= ts }) }
	lo, hi := lower(from), lower(to)
	if lo >= hi {
		return TimeRangeResult{}, ErrRangeNotLoaded
	}
	v := c.vp
	clamp := from < c.store.Timestamp(0) || to > c.barIntervalEnd(n-1)
	if hi-lo == 1 {
		v.CenterHistorical(lo)
	} else {
		v.FocusRange(lo, hi-1)
	}
	vis := v.Projection(v.Width()).Visible()
	changed := c.vp != v
	c.scope.Batch(func() {
		if changed {
			c.vp = v
			c.clearPanSlab()
			c.commit(gfx.DirtyViewport | gfx.DirtyScale)
		}
		c.broadcastTimeRange()
	})
	return TimeRangeResult{Range{From: lo, To: hi}, vis, clamp || vis.From > lo || vis.To < hi, changed}, nil
}
