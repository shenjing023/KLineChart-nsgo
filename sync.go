package klinechart

import (
	"errors"
	"math"
	"slices"
)

const maxSyncCharts = 8

// ErrSync is returned when adding a nil chart, a duplicate chart, a chart
// already bound to another SyncGroup, or when the group reaches maxSyncCharts.
var ErrSync = errors.New("invalid or duplicate sync chart")

// SyncOptions configures which interactions are synchronized across a SyncGroup.
type SyncOptions struct {
	Crosshair bool // Sync vertical crosshair line, time badge, legends, and fixed tooltip by timestamp
	TimeRange bool // Sync horizontal viewport by visible time center and span
}

type syncedCursor struct {
	ts      int64
	nextTS  int64
	hasNext bool
	step    int64
	shown   bool
}

type syncedTimeRange struct {
	following bool
	fromTS    int64
	toTS      int64
	centerTS  int64
}

// SyncGroup coordinates crosshair timestamps and/or visible time ranges across
// multiple Chart instances running on the same NSGo engine thread.
type SyncGroup struct {
	opts         SyncOptions
	charts       []*Chart
	syncing      bool
	cursorSource *Chart
}

// NewSyncGroup creates a new synchronization group with the given options.
func NewSyncGroup(opts SyncOptions) *SyncGroup {
	return &SyncGroup{opts: opts}
}

// Add binds c to g (up to 8 distinct charts). A chart can belong to at most
// one SyncGroup. When c's Scope is disposed, c is automatically removed.
func (g *SyncGroup) Add(c *Chart) error {
	if g == nil || c == nil || c.syncDisposed || c.syncGroup != nil || len(g.charts) >= maxSyncCharts {
		return ErrSync
	}
	if slices.Contains(g.charts, c) {
		return ErrSync
	}
	g.charts = append(g.charts, c)
	c.syncGroup = g
	return nil
}

// Remove detaches c from g and clears any remote synced cursor state on c.
func (g *SyncGroup) Remove(c *Chart) bool {
	if g == nil || c == nil {
		return false
	}
	idx := slices.Index(g.charts, c)
	if idx < 0 {
		return false
	}
	g.charts = slices.Delete(g.charts, idx, idx+1)
	if c.syncGroup == g {
		c.syncGroup = nil
	}
	if g.cursorSource == c {
		g.cursorSource = nil
		for _, peer := range g.charts {
			peer.syncedCursor.Set(syncedCursor{})
		}
	}
	if c.syncedCursor != nil && !c.syncDisposed {
		c.syncedCursor.Set(syncedCursor{})
	}
	return true
}

// Charts returns a snapshot copy of charts currently in g.
func (g *SyncGroup) Charts() []*Chart {
	if g == nil || len(g.charts) == 0 {
		return nil
	}
	out := make([]*Chart, len(g.charts))
	copy(out, g.charts)
	return out
}

// SetSyncCrosshair enables or disables crosshair timestamp synchronization.
func (g *SyncGroup) SetSyncCrosshair(enabled bool) {
	if g == nil || g.opts.Crosshair == enabled {
		return
	}
	g.opts.Crosshair = enabled
	if !enabled {
		g.cursorSource = nil
		for _, c := range g.charts {
			if c.syncedCursor != nil {
				c.syncedCursor.Set(syncedCursor{})
			}
		}
	}
}

// SyncCrosshair reports whether crosshair synchronization is enabled.
func (g *SyncGroup) SyncCrosshair() bool { return g != nil && g.opts.Crosshair }

// SetSyncTimeRange enables or disables horizontal time-range synchronization.
func (g *SyncGroup) SetSyncTimeRange(enabled bool) {
	if g == nil {
		return
	}
	g.opts.TimeRange = enabled
}

// SyncTimeRange reports whether horizontal time-range synchronization is enabled.
func (g *SyncGroup) SyncTimeRange() bool { return g != nil && g.opts.TimeRange }

// SyncedTimestamp returns the source time of the remote cursor payload.
// It can remain available when the destination has no unambiguous visible match.
// Local pointer hover is still reported exclusively by Crosshair().
func (c *Chart) SyncedTimestamp() (int64, bool) {
	if c.syncedCursor == nil {
		return 0, false
	}
	sc := c.syncedCursor.Get()
	if !sc.shown {
		return 0, false
	}
	return sc.ts, true
}

func (c *Chart) typicalBarInterval() int64 {
	n := c.data.Len()
	if n < 2 {
		return 0
	}
	start := max(0, n-32)
	var minDelta int64
	for i := start + 1; i < n; i++ {
		d := c.data.Bar(i).Timestamp - c.data.Bar(i-1).Timestamp
		if d > 0 && (minDelta == 0 || d < minDelta) {
			minDelta = d
		}
	}
	return minDelta
}

// SetSyncLatestBarEnd declares the exclusive end of the currently loaded
// last bar for cursor synchronization. The host supplies an actual session or
// aggregation bound; no interval string or exchange calendar is inferred.
// The declaration expires when that bar is replaced as history or a new bar
// is appended. Pass end == 0 to clear it. Returns false for invalid bounds.
func (c *Chart) SetSyncLatestBarEnd(end int64) bool {
	if end != 0 && (c.data.Len() == 0 || end <= c.data.Bar(c.data.Len()-1).Timestamp) {
		return false
	}
	c.syncLatestEnd = end
	c.syncLatestStart = 0
	if c.data.Len() > 0 {
		c.syncLatestStart = c.data.Bar(c.data.Len() - 1).Timestamp
	}
	c.refreshSyncCursor()
	return true
}

func (c *Chart) resolveSyncedIndex(sc syncedCursor) (int, bool) {
	if !sc.shown || c.data.Len() == 0 {
		return 0, false
	}
	n := c.data.Len()
	idx, floor := c.data.FloorIndex(sc.ts)
	if floor && c.data.Bar(idx).Timestamp == sc.ts {
		return idx, true
	}
	targetStep := c.typicalBarInterval()
	sourceStep := sc.step
	if sourceStep <= 0 && sc.hasNext {
		sourceStep = sc.nextTS - sc.ts
	}
	// A source interval containing finer bars maps forward only inside
	// its known bounds. In particular, never floor the latest daily
	// midnight to a prior trading session when its end is unknown.
	if sc.hasNext && (targetStep <= 0 || sourceStep <= 0 || sourceStep > targetStep) {
		next := 0
		if floor {
			next = idx + 1
		}
		if next < n && c.data.Bar(next).Timestamp < sc.nextTS {
			return next, true
		}
		return 0, false
	}
	if sourceStep <= 0 || targetStep <= 0 || sourceStep > targetStep || !floor {
		return 0, false
	}
	// For a finer point in a coarser bar, use the destination cadence to
	// avoid mapping a gap into the preceding session.
	if sc.ts-c.data.Bar(idx).Timestamp >= targetStep {
		return 0, false
	}
	return idx, true
}

func (c *Chart) broadcastCursor() {
	g := c.syncGroup
	if g == nil || !g.opts.Crosshair || g.syncing {
		return
	}
	var payload syncedCursor
	cur := c.cursor.GetUntracked()
	if cur.shown && c.data.Len() > 0 {
		geo := c.geometry(c.bounds)
		if idx, ok := geo.Time.Pick(cur.x); ok && geo.Pane(cur.y) != "" {
			payload.shown = true
			payload.ts = c.data.Bar(idx).Timestamp
			payload.step = c.typicalBarInterval()
			if idx+1 < c.data.Len() {
				payload.nextTS = c.data.Bar(idx + 1).Timestamp
				payload.hasNext = true
			} else if payload.ts == c.syncLatestStart && c.syncLatestEnd > payload.ts {
				payload.nextTS = c.syncLatestEnd
				payload.hasNext = true
			}
		}
	}
	if !cur.shown && g.cursorSource != c {
		return
	}
	g.cursorSource = nil
	if cur.shown {
		g.cursorSource = c
	}
	g.syncing = true
	defer func() { g.syncing = false }()
	for _, peer := range g.charts {
		if peer == c {
			peer.syncedCursor.Set(syncedCursor{})
			continue
		}
		if peer.syncedCursor == nil {
			continue
		}
		if peer.syncedCursor.GetUntracked() != payload {
			peer.syncedCursor.Set(payload)
		}
	}
}

func (c *Chart) refreshSyncCursor() {
	if c.syncGroup != nil && c.syncGroup.cursorSource == c {
		c.broadcastCursor()
	}
}

func (c *Chart) broadcastTimeRange() {
	defer c.refreshSyncCursor()
	g := c.syncGroup
	if g == nil || !g.opts.TimeRange || g.syncing {
		return
	}
	n := c.data.Len()
	if n == 0 || c.window.Width() <= 0 {
		return
	}
	vr := c.window.Projection(c.window.Width()).Visible()
	if vr.From >= vr.To {
		return
	}
	fromIdx := max(0, min(n-1, vr.From))
	toIdx := max(fromIdx, min(n-1, vr.To-1))
	fromTS := c.data.Bar(fromIdx).Timestamp
	toTS := c.data.Bar(toIdx).Timestamp
	midIdx := (fromIdx + toIdx) / 2
	centerTS := c.data.Bar(midIdx).Timestamp
	payload := syncedTimeRange{
		following: c.window.Following(),
		fromTS:    fromTS,
		toTS:      toTS,
		centerTS:  centerTS,
	}
	g.syncing = true
	defer func() { g.syncing = false }()
	for _, peer := range g.charts {
		if peer == c {
			continue
		}
		peer.applySyncedTimeRange(payload)
	}
}

func (c *Chart) applySyncedTimeRange(tr syncedTimeRange) {
	n := c.data.Len()
	w := c.window.Width()
	if n == 0 || w <= 0 {
		return
	}
	fromIdx, okFrom := c.data.FloorIndex(tr.fromTS)
	if !okFrom {
		fromIdx = 0
	}
	toIdx, okTo := c.data.FloorIndex(tr.toTS)
	if !okTo {
		toIdx = 0
	}
	if toIdx < fromIdx {
		toIdx = fromIdx
	}
	spanBars := float64(toIdx - fromIdx + 1)

	changed := false
	if tr.following {
		if c.window.Latest() {
			changed = true
		}
		if spanBars >= 2 {
			targetSpace := w / (spanBars + c.window.RightOffset())
			if targetSpace >= 2.0 && targetSpace <= 36.0 && c.window.Zoom(targetSpace, w) {
				changed = true
			}
		}
		if changed {
			c.invalidate()
		}
		return
	}

	// Historical mode: fit [fromTS, toTS] when span is sane; otherwise keep a
	// reasonable bar spacing and align the visible center to centerTS.
	if toIdx-fromIdx+1 >= 2 {
		targetSpace := w / spanBars
		clamped := min(36.0, max(2.0, targetSpace))
		if math.Abs(targetSpace-clamped) < 1e-6 {
			if c.window.FocusRange(fromIdx, toIdx) {
				c.invalidate()
			}
			return
		}
	}
	centerIdx, okCenter := c.data.FloorIndex(tr.centerTS)
	if !okCenter {
		centerIdx = 0
	}
	if c.window.CenterHistorical(centerIdx) {
		c.invalidate()
	}
}
