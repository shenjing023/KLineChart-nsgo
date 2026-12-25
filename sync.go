package klinechart

import (
	"math"
	"time"

	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
)

const (
	syncPanMinPx       = 4.0
	syncPanMinInterval = 16 * time.Millisecond
	maxSyncGroupCharts = 8
)

// SyncOptions selects which interactions synchronize across charts in a SyncGroup.
type SyncOptions struct {
	Crosshair bool
	TimeRange bool
}

type syncMemberState struct {
	group         *SyncGroup
	disposed      bool
	latestStart   int64
	latestEnd     int64
	syncedTS      int64
	hasSyncedTS   bool
	remoteSource  *Chart
	lastPanX      float64
	lastPanSentAt time.Time
}

// SyncGroup synchronizes crosshair timestamps and/or time ranges across mounted Charts.
type SyncGroup struct {
	opts      SyncOptions
	charts    []*Chart
	broadcast bool
}

// NewSyncGroup constructs a new chart synchronization group.
func NewSyncGroup(opts SyncOptions) *SyncGroup {
	return &SyncGroup{opts: opts}
}

// Add registers c in g. Re-adding c to its current group is idempotent; adding to a different group returns ErrSync.
func (g *SyncGroup) Add(c *Chart) error {
	if g == nil || c == nil || c.sync.disposed {
		return ErrSync
	}
	if c.sync.group == g {
		return nil
	}
	if c.sync.group != nil {
		return ErrSync
	}
	if len(g.charts) >= maxSyncGroupCharts {
		return ErrSync
	}
	c.sync.group = g
	g.charts = append(g.charts, c)
	return nil
}

// Remove detaches c from g and clears remote synced cursor state on both c and any peer driven by c.
func (g *SyncGroup) Remove(c *Chart) {
	if g == nil || c == nil || c.sync.group != g {
		return
	}
	for i, member := range g.charts {
		if member == c {
			g.charts = append(g.charts[:i], g.charts[i+1:]...)
			break
		}
	}
	c.sync.group = nil
	c.sync.hasSyncedTS = false
	c.sync.syncedTS = 0
	c.sync.remoteSource = nil
	if c.cursor.Shown && c.cursor.Remote {
		c.cursor = render.CursorSnapshot{}
		if !c.sync.disposed {
			c.commit(gfx.DirtyCursor)
		}
	}
	for _, peer := range g.charts {
		if peer.sync.remoteSource == c {
			peer.applySyncedCursor(nil, false, 0, 0)
		}
	}
}

// SyncCrosshair reports whether crosshair synchronization is enabled.
func (g *SyncGroup) SyncCrosshair() bool { return g != nil && g.opts.Crosshair }

// SetSyncCrosshair toggles crosshair synchronization across member charts.
func (g *SyncGroup) SetSyncCrosshair(enabled bool) {
	if g == nil || g.opts.Crosshair == enabled {
		return
	}
	g.opts.Crosshair = enabled
	if !enabled {
		for _, ch := range g.charts {
			if ch.cursor.Shown && ch.cursor.Remote || ch.sync.hasSyncedTS {
				ch.cursor = render.CursorSnapshot{}
				ch.sync.hasSyncedTS = false
				ch.sync.syncedTS = 0
				ch.sync.remoteSource = nil
				ch.commit(gfx.DirtyCursor)
			}
		}
	}
}

// SyncTimeRange reports whether horizontal time-range synchronization is enabled.
func (g *SyncGroup) SyncTimeRange() bool { return g != nil && g.opts.TimeRange }

// SetSyncTimeRange toggles horizontal time-range synchronization across member charts.
func (g *SyncGroup) SetSyncTimeRange(enabled bool) {
	if g == nil {
		return
	}
	g.opts.TimeRange = enabled
}

// Charts returns a defensive slice of active charts currently in g.
func (g *SyncGroup) Charts() []*Chart {
	if g == nil {
		return nil
	}
	return append([]*Chart(nil), g.charts...)
}

// SetSyncLatestBarEnd configures the explicit end timestamp of the newest bar for
// cross-interval [ts, nextTS) synchronization.
func (c *Chart) SetSyncLatestBarEnd(endTS int64) {
	if c.store.Len() == 0 {
		return
	}
	c.sync.latestStart = c.store.Timestamp(c.store.Len() - 1)
	c.sync.latestEnd = endTS
}

// SyncedTimestamp returns the remote synced timestamp received from this chart's SyncGroup.
func (c *Chart) SyncedTimestamp() (int64, bool) {
	c.cursorRev.Get()
	if !c.sync.hasSyncedTS {
		return 0, false
	}
	return c.sync.syncedTS, true
}

func parseIntervalMs(interval string) (int64, bool) {
	if len(interval) < 2 {
		return 0, false
	}
	unit := interval[len(interval)-1]
	var mult int64
	switch unit {
	case 's', 'S':
		mult = 1_000
	case 'm':
		mult = 60_000
	case 'h', 'H':
		mult = 3_600_000
	case 'd', 'D':
		mult = 86_400_000
	case 'w', 'W':
		mult = 604_800_000
	default:
		return 0, false
	}
	var n int64
	for i := 0; i < len(interval)-1; i++ {
		ch := interval[i]
		if ch < '0' || ch > '9' {
			return 0, false
		}
		n = n*10 + int64(ch-'0')
		if n > 10_000 {
			return 0, false
		}
	}
	if n <= 0 {
		return 0, false
	}
	return n * mult, true
}

func (c *Chart) barIntervalEnd(index int) int64 {
	n := c.store.Len()
	if index < 0 || index >= n {
		return 0
	}
	ts := c.store.Timestamp(index)
	durMs, hasDur := parseIntervalMs(c.series.Interval)
	if index+1 < n {
		nextTS := c.store.Timestamp(index + 1)
		if hasDur && nextTS-ts > durMs {
			// Cap historical interval at nominal bar duration so weekend/lunch gaps do not leak into the prior bar.
			return ts + durMs
		}
		return nextTS
	}
	if c.sync.latestStart == ts && c.sync.latestEnd > ts {
		return c.sync.latestEnd
	}
	if hasDur {
		return ts + durMs
	}
	return ts + 1
}

func (c *Chart) broadcastCursor() {
	g := c.sync.group
	if g == nil || !g.opts.Crosshair || g.broadcast {
		return
	}
	g.broadcast = true
	defer func() { g.broadcast = false }()

	shown := c.cursor.Shown && !c.cursor.Remote && c.cursor.Index >= 0 && c.cursor.Index < c.store.Len()
	var ts, endTS int64
	if shown {
		ts = c.store.Timestamp(c.cursor.Index)
		endTS = c.barIntervalEnd(c.cursor.Index)
	}
	for _, peer := range g.charts {
		if peer == c || peer.sync.disposed {
			continue
		}
		peer.applySyncedCursor(c, shown, ts, endTS)
	}
}

func (c *Chart) applySyncedCursor(src *Chart, shown bool, ts, endTS int64) {
	if !shown || c.store.Len() == 0 {
		changed := c.sync.hasSyncedTS || (c.cursor.Shown && c.cursor.Remote)
		c.sync.hasSyncedTS = false
		c.sync.syncedTS = 0
		c.sync.remoteSource = nil
		if c.cursor.Shown && c.cursor.Remote {
			c.cursor = render.CursorSnapshot{}
		}
		if changed && !c.sync.disposed {
			// Remote cursor touches ONLY DirtyCursor (cursorRev/chromeRev), never baseRev.
			c.commit(gfx.DirtyCursor)
		}
		return
	}
	idx := c.resolveSyncedBar(ts, endTS)
	if idx < 0 {
		changed := c.sync.hasSyncedTS || (c.cursor.Shown && c.cursor.Remote)
		c.sync.hasSyncedTS = false
		c.sync.syncedTS = 0
		c.sync.remoteSource = nil
		if c.cursor.Shown && c.cursor.Remote {
			c.cursor = render.CursorSnapshot{}
		}
		if changed && !c.sync.disposed {
			c.commit(gfx.DirtyCursor)
		}
		return
	}
	tsChanged := !c.sync.hasSyncedTS || c.sync.syncedTS != ts
	c.sync.syncedTS = ts
	c.sync.hasSyncedTS = true
	c.sync.remoteSource = src
	next := render.CursorSnapshot{
		Shown:  true,
		Remote: true,
		Index:  idx,
	}
	if c.cursor != next || tsChanged {
		c.cursor = next
		// Remote cursor NEVER touches baseRev.
		c.commit(gfx.DirtyCursor)
	}
}

func (c *Chart) resolveSyncedBar(ts, endTS int64) int {
	if c.store.Len() == 0 {
		return -1
	}
	if endTS <= ts {
		endTS = ts + 1
	}
	if idx, ok := c.store.Index(ts); ok {
		return idx
	}
	idx, ok := c.store.FloorIndex(ts)
	if !ok {
		// Source interval starts before our earliest bar; match bar 0 only when [ts, endTS) overlaps it.
		if c.store.Timestamp(0) < endTS {
			return 0
		}
		return -1
	}
	peerEnd := c.barIntervalEnd(idx)
	if ts < peerEnd {
		return idx
	}
	if idx+1 < c.store.Len() && c.store.Timestamp(idx+1) < endTS {
		return idx + 1
	}
	return -1
}

func (c *Chart) refreshSyncCursor() {
	if c.sync.hasSyncedTS && c.cursor.Shown && c.cursor.Remote {
		c.applySyncedCursor(c.sync.remoteSource, true, c.sync.syncedTS, c.sync.syncedTS+1)
	}
}

// maybeBroadcastPan throttles pan synchronization by screen pixel displacement (>= 4 pt)
// or wall time (>= 16 ms), preventing per-frame re-records in FitAll or dense views.
func (c *Chart) maybeBroadcastPan() {
	g := c.sync.group
	if g == nil || !g.opts.TimeRange || g.broadcast {
		return
	}
	proj := c.vp.Projection(c.vp.Width())
	curX := proj.X(0)
	now := time.Now()
	if math.Abs(curX-c.sync.lastPanX) < syncPanMinPx && now.Sub(c.sync.lastPanSentAt) < syncPanMinInterval {
		return
	}
	c.sync.lastPanX = curX
	c.sync.lastPanSentAt = now
	c.broadcastTimeRange()
}

func (c *Chart) broadcastTimeRange() {
	g := c.sync.group
	if g == nil || !g.opts.TimeRange || g.broadcast || c.store.Len() == 0 {
		return
	}
	g.broadcast = true
	defer func() { g.broadcast = false }()

	vis := c.vp.Projection(c.vp.Width()).Visible()
	if vis.From >= vis.To {
		return
	}
	startTS := c.store.Timestamp(vis.From)
	endTS := c.store.Timestamp(vis.To - 1)
	midTS := c.store.Timestamp((vis.From + vis.To - 1) / 2)
	srcFitAll := c.vp.FitAll()
	srcInterval := c.series.Interval

	for _, peer := range g.charts {
		if peer == c || peer.sync.disposed || peer.store.Len() == 0 {
			continue
		}
		peer.applySyncedTimeRange(startTS, endTS, midTS, srcFitAll, srcInterval)
	}
}

func (c *Chart) applySyncedTimeRange(startTS, endTS, midTS int64, srcFitAll bool, srcInterval string) {
	if c.store.Len() == 0 {
		return
	}
	sameInterval := srcInterval != "" && srcInterval == c.series.Interval
	if srcFitAll && sameInterval {
		if c.vp.SetFitAll(true) {
			c.clearPanSlab()
			c.commit(gfx.DirtyViewport | gfx.DirtyScale)
		}
		return
	}
	// A completely disjoint time range maps to the nearest history edge at the
	// current normal spacing, rather than manufacturing an all-history range.
	edge := -1
	if endTS < c.store.Timestamp(0) {
		edge = 0
	} else if startTS > c.store.Timestamp(c.store.Len()-1) {
		edge = c.store.Len() - 1
	}
	if edge >= 0 {
		if c.vp.CenterHistorical(edge) {
			c.clearPanSlab()
			c.commit(gfx.DirtyViewport | gfx.DirtyScale)
		}
		return
	}
	fromIdx, ok1 := c.store.FloorIndex(startTS)
	if !ok1 {
		fromIdx = 0
	}
	toIdx, ok2 := c.store.FloorIndex(endTS)
	if !ok2 {
		toIdx = c.store.Len() - 1
	}
	if !sameInterval && c.vp.Width() > 0 {
		// Cross-interval clamp: keep a readable minimum bar spacing and center on midTS
		// so a coarse-interval chart never crushes a fine-interval chart into solid pixels.
		const crossMinSpace = 2.0
		maxReadableBars := max(10, int(c.vp.Width()/crossMinSpace))
		if toIdx-fromIdx+1 > maxReadableBars {
			midIdx, ok := c.store.FloorIndex(midTS)
			if !ok {
				midIdx = (fromIdx + toIdx) / 2
			}
			half := maxReadableBars / 2
			fromIdx = max(0, midIdx-half)
			toIdx = min(c.store.Len()-1, fromIdx+maxReadableBars-1)
		}
	}
	if toIdx <= fromIdx {
		if c.vp.CenterHistorical(fromIdx) {
			c.clearPanSlab()
			c.commit(gfx.DirtyViewport | gfx.DirtyScale)
		}
		return
	}
	if c.vp.FocusRange(fromIdx, toIdx) {
		c.clearPanSlab()
		c.commit(gfx.DirtyViewport | gfx.DirtyScale)
	}
}
