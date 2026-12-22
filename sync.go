package klinechart

import (
	"errors"
	"math"
	"slices"

	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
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
	opts    SyncOptions
	charts  []*Chart
	syncing bool
}

// NewSyncGroup creates a new synchronization group with the given options.
func NewSyncGroup(opts SyncOptions) *SyncGroup {
	return &SyncGroup{opts: opts}
}

// Add binds c to g (up to 8 distinct charts). A chart can belong to at most
// one SyncGroup. When c's Scope is disposed, c is automatically removed.
func (g *SyncGroup) Add(c *Chart) error {
	if g == nil || c == nil || c.syncGroup != nil || len(g.charts) >= maxSyncCharts {
		return ErrSync
	}
	if slices.Contains(g.charts, c) {
		return ErrSync
	}
	g.charts = append(g.charts, c)
	c.syncGroup = g
	if c.scope != nil {
		c.scope.Cleanup(func() { g.Remove(c) })
	}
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
	if c.syncedCursor != nil {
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

// SyncedTimestamp returns the remote synchronized timestamp currently shown on c.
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

func (c *Chart) resolveSyncedIndex(sc syncedCursor) (int, bool) {
	if !sc.shown || c.data.Len() == 0 {
		return 0, false
	}
	n := c.data.Len()
	firstTS := c.data.Bar(0).Timestamp
	lastTS := c.data.Bar(n - 1).Timestamp
	if sc.ts < firstTS {
		if sc.hasNext && firstTS < sc.nextTS {
			return 0, true
		}
		return 0, false
	}
	if interval := c.typicalBarInterval(); interval > 0 && sc.ts > lastTS+interval {
		return 0, false
	}
	idx, ok := c.data.FloorIndex(sc.ts)
	if !ok {
		return 0, false
	}
	// When mapping a coarser bar (e.g. daily 00:00) into a finer series (e.g.
	// intraday 09:30), prefer the first finer bar inside [ts, nextTS).
	if sc.hasNext && idx+1 < n {
		nextBarTS := c.data.Bar(idx + 1).Timestamp
		if c.data.Bar(idx).Timestamp < sc.ts && nextBarTS >= sc.ts && nextBarTS < sc.nextTS {
			return idx + 1, true
		}
	}
	return idx, true
}

func (c *Chart) broadcastCursor() {
	g := c.syncGroup
	if g == nil || !g.opts.Crosshair || g.syncing {
		return
	}
	var payload syncedCursor
	if cur := c.cursor.Get(); cur.shown && c.data.Len() > 0 {
		geo := c.geometry(c.bounds)
		if idx, ok := geo.Time.Pick(cur.x); ok && geo.Pane(cur.y) != "" {
			payload.shown = true
			payload.ts = c.data.Bar(idx).Timestamp
			if idx+1 < c.data.Len() {
				payload.nextTS = c.data.Bar(idx + 1).Timestamp
				payload.hasNext = true
			}
		}
	}
	g.syncing = true
	defer func() { g.syncing = false }()
	for _, peer := range g.charts {
		if peer == c || peer.syncedCursor == nil {
			continue
		}
		if peer.syncedCursor.Get() != payload {
			peer.syncedCursor.Set(payload)
		}
	}
}

func (c *Chart) broadcastTimeRange() {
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
			targetSpace := w / spanBars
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
		if math.Abs(targetSpace-clamped) < 1e-6 && c.window.FocusRange(fromIdx, toIdx) {
			c.invalidate()
			return
		}
	}
	centerIdx, okCenter := c.data.FloorIndex(tr.centerTS)
	if !okCenter {
		centerIdx = 0
	}
	proj := c.window.Projection(w)
	curCenter := proj.U(w / 2)
	delta := float64(centerIdx) - curCenter
	if !chartcore.Finite(delta) {
		return
	}
	if c.window.Pan(delta) {
		c.invalidate()
	}
}
