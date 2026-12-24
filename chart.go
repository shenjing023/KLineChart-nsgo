package klinechart

import (
	"fmt"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/compute"
	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/interact"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

const (
	defaultMANodeID   compute.NodeID = "__builtin_default_ma"
	defaultVWAPNodeID compute.NodeID = "__builtin_default_vwap"
)

type hoverMemoKey struct {
	kind      interact.HitKind
	overlayID string
	handle    int
	pane      scene.PaneID
	axis      scene.AxisID
}

type overlayUIMemoKey struct {
	boxActive  bool
	boxStartX  float64
	boxCurX    float64
	divY       float64
	magSnapped bool
	magX       float64
	magY       float64
}

type indicatorRegistration struct {
	spec ComputeNodeSpec
}

type indicatorAttachment struct {
	id      string
	nodeID  compute.NodeID
	pane    scene.PaneID
	axis    scene.AxisID
	series  []scene.SeriesID
	outputs int
}

// Chart is the thin NSGo facade coordinating data, compute DAG, multi-axis scene,
// orthogonal interaction HSM, single-track render pipeline, and 6+2 revision signals.
// All methods must be called on the NSGo engine thread (use Scope.Post from background I/O).
type Chart struct {
	scope   *core.Scope
	env     *core.Env
	options Options
	theme   Theme
	bounds  core.Size

	store    data.Store
	compute  *compute.Engine
	scene    *scene.Model
	vp       scene.Viewport
	interact *interact.Controller
	frame    render.FrameState
	pipeline render.Pipeline

	// Visual & series metadata.
	precision           int
	wheelSensitivity    float64
	priceStyle          PriceStyle
	tooltipMode         TooltipMode
	showLastPrice       bool
	showLegends         bool
	showCursorBadges    bool
	hideDefaultAverages bool
	showVWAP            bool
	seriesStyles        map[scene.SeriesID]render.SeriesStyle
	volumeStyleFn       render.VolumeStyleFunc
	markers             []render.MarkerItem
	compareStores       map[SeriesID]*data.Store
	indicatorRegistry   map[string]indicatorRegistration
	indicators          map[string]*indicatorAttachment

	// Live transient state.
	viewRef        core.Ref
	pinchLastScale float64
	panSlab        *render.PanSlab
	cursor         render.CursorSnapshot
	lastLegendBar  int
	measureVer     uint64
	series         Series
	generation     uint64
	history        historyState
	sync           syncMemberState

	// 6 canvas revision signals + 2 low-frequency metadata signals + internal pan strip signals.
	baseRev         *core.Signal[uint64]
	tailRev         *core.Signal[uint64]
	chromeRev       *core.Signal[uint64]
	overlayRev      *core.Signal[uint64]
	interactRev     *core.Signal[uint64]
	cursorRev       *core.Signal[uint64]
	panSlabRev      *core.Signal[uint64]
	panTransformRev *core.Signal[uint64]
	toolRev         *core.Signal[uint64]
	overlayMetaRev  *core.Signal[uint64]

	// Comparable downstream Memos isolating hover / measure / transient UI & Dynamic mount gates.
	hoverMemo       *core.Memo[hoverMemoKey]
	measureMemo     *core.Memo[uint64]
	measureMounted  *core.Memo[bool]
	drawingsMounted *core.Memo[bool]
	overlayUIMemo   *core.Memo[overlayUIMemoKey]
	interactMounted *core.Memo[bool]
	lastPriceMount  *core.Signal[bool]
	legendsMount    *core.Signal[bool]
	fixedTipMount   *core.Signal[bool]
}

// New creates a Chart bound to the supplied NSGo scope.
func New(cx *core.Scope, options Options) *Chart {
	if !data.Finite(float64(options.Height)) || options.Height <= 0 || options.Height > 32768 {
		options.Height = 380
	}
	if options.TestID == "" {
		options.TestID = "klinechart"
	}
	if options.Label == "" {
		options.Label = "Candlestick and volume chart"
	}
	if options.Timezone == nil {
		options.Timezone = time.UTC
	}
	theme := DarkTheme()
	if options.Theme != nil {
		theme = *options.Theme
	}
	precision := 2
	if options.PriceDecimals != nil {
		precision = min(12, max(0, *options.PriceDecimals))
	}

	c := &Chart{
		scope:             cx,
		env:               cx.Env(),
		options:           options,
		theme:             theme,
		precision:         precision,
		wheelSensitivity:  1.0,
		priceStyle:        PriceCandles,
		tooltipMode:       TooltipFloating,
		lastLegendBar:     -1,
		compute:           compute.NewEngine(options.Timezone),
		scene:             scene.DefaultStockPreset(precision),
		interact:          interact.NewController(nil, nil),
		seriesStyles:      make(map[scene.SeriesID]render.SeriesStyle),
		compareStores:     make(map[SeriesID]*data.Store),
		indicatorRegistry: make(map[string]indicatorRegistration),
		indicators:        make(map[string]*indicatorAttachment),
		baseRev:           core.NewSignal(cx, uint64(0)),
		tailRev:           core.NewSignal(cx, uint64(0)),
		chromeRev:         core.NewSignal(cx, uint64(0)),
		overlayRev:        core.NewSignal(cx, uint64(0)),
		interactRev:       core.NewSignal(cx, uint64(0)),
		cursorRev:         core.NewSignal(cx, uint64(0)),
		panSlabRev:        core.NewSignal(cx, uint64(0)),
		panTransformRev:   core.NewSignal(cx, uint64(0)),
		toolRev:           core.NewSignal(cx, uint64(0)),
		overlayMetaRev:    core.NewSignal(cx, uint64(0)),
		lastPriceMount:    core.NewSignal(cx, false),
		legendsMount:      core.NewSignal(cx, false),
		fixedTipMount:     core.NewSignal(cx, false),
	}
	c.vp.Reset(0)
	c.registerBuiltinIndicators()
	c.attachDefaultAverages()

	c.hoverMemo = core.NewMemo(cx, func() hoverMemoKey {
		c.interactRev.Get()
		h := c.interact.Hover()
		return hoverMemoKey{kind: h.Kind, overlayID: h.OverlayID, handle: h.Handle, pane: h.Pane, axis: h.Axis}
	})
	c.measureMemo = core.NewMemo(cx, func() uint64 {
		c.interactRev.Get()
		return c.measureVer
	})
	c.measureMounted = core.NewMemo(cx, func() bool {
		c.measureMemo.Get()
		return c.interact.Measure().Visible
	})
	c.drawingsMounted = core.NewMemo(cx, func() bool {
		c.overlayRev.Get()
		_, hasDraft := c.interact.Draft()
		return c.interact.Store().Len() > 0 || len(c.markers) > 0 || hasDraft
	})
	c.overlayUIMemo = core.NewMemo(cx, func() overlayUIMemoKey {
		c.interactRev.Get()
		bz := c.interact.BoxZoom()
		key := overlayUIMemoKey{
			boxActive: bz.Active,
			boxStartX: bz.StartX,
			boxCurX:   bz.CurX,
			divY:      c.interact.DividerGuideY(),
		}
		if mag := c.interact.MagnetSnap(); mag != nil && mag.Snapped {
			key.magSnapped = true
			key.magX = mag.Screen.X
			key.magY = mag.Screen.Y
		}
		return key
	})
	c.interactMounted = core.NewMemo(cx, func() bool {
		ui := c.overlayUIMemo.Get()
		hv := c.hoverMemo.Get()
		return ui.boxActive || ui.divY > 0 || ui.magSnapped || hv.kind != interact.HitNone
	})

	// Watch window/app lifecycle so Alt+Tab clears modifiers and rolls back drags even when unfocused.
	if c.env != nil {
		cx.Effect(func() {
			if c.env.Lifecycle() != core.LifecycleActive {
				c.handleBlur()
			}
		})
	}
	cx.Cleanup(func() {
		c.sync.disposed = true
		if c.sync.group != nil {
			c.sync.group.Remove(c)
		}
	})
	return c
}

func bump(sig *core.Signal[uint64]) {
	sig.Update(func(v uint64) uint64 { return v + 1 })
}

func (c *Chart) pixelRatio() float64 {
	if c.env == nil {
		return 1.0
	}
	r := float64(c.env.PixelRatio())
	if !data.Finite(r) || r <= 0 {
		return 1.0
	}
	return r
}

func (c *Chart) commitInput() render.CommitInput {
	return render.CommitInput{
		Width:   float64(c.bounds.Width),
		Height:  float64(c.bounds.Height),
		Model:   c.scene,
		VP:      c.vp,
		Primary: &c.store,
		Compute: c.compute,
		Cursor:  c.cursor,
	}
}

func (c *Chart) hasPaneAxis(pane scene.PaneID, axis scene.AxisID) bool {
	if axis == "" {
		axis = scene.DefaultAxis
	}
	for _, p := range c.scene.Panes() {
		if p.ID != pane {
			continue
		}
		for _, a := range p.Axes {
			if a.ID == axis {
				return true
			}
		}
	}
	return false
}

// commit applies mask to FrameState and fans out revisions across the 6 canvas signals
// inside a single NSGo Batch, enforcing the 5 DirtyTail synchronized readout paths.
func (c *Chart) commit(mask gfx.DirtyMask) {
	if mask == 0 {
		return
	}
	c.frame.Commit(mask, c.commitInput())
	c.scope.Batch(func() {
		// 1. Base plot (never touched by DirtyCursor, DirtyHover, DirtyMeasure, DirtyDrawings, or same-range DirtyTail).
		if mask.Has(gfx.DirtyData | gfx.DirtyViewport | gfx.DirtyScale | gfx.DirtyLayout | gfx.DirtyTheme) {
			bump(c.baseRev)
		}

		// 2. Narrow tail + LastPrice.
		if mask.Has(gfx.DirtyTail | gfx.DirtyScale | gfx.DirtyLayout | gfx.DirtyTheme) {
			bump(c.tailRev)
		}

		// 3. Chrome (legends & fixed OHLCV bar; skip same-bar cursor moves when legend bar is unchanged).
		chromeDirty := mask.Has(gfx.DirtyScale | gfx.DirtyLayout | gfx.DirtyTheme)
		if mask.Has(gfx.DirtyCursor) && (c.showLegends || c.tooltipMode == TooltipFixed) {
			legendBar := c.store.Len() - 1
			if c.cursor.Shown && c.cursor.Index >= 0 && c.cursor.Index < c.store.Len() {
				legendBar = c.cursor.Index
			}
			if legendBar != c.lastLegendBar {
				c.lastLegendBar = legendBar
				chromeDirty = true
			}
		}

		// 4. Overlays + markers.
		overlayDirty := mask.Has(gfx.DirtyDrawings | gfx.DirtyMarkers | gfx.DirtyViewport | gfx.DirtyScale | gfx.DirtyLayout | gfx.DirtyTheme)

		// 5. Interaction (hover, measure, box zoom, divider guide, magnet).
		interactDirty := mask.Has(gfx.DirtyHover | gfx.DirtyMeasure | gfx.DirtyOverlayUI | gfx.DirtyViewport | gfx.DirtyScale | gfx.DirtyLayout | gfx.DirtyTheme)
		if mask.Has(gfx.DirtyMeasure | gfx.DirtyViewport | gfx.DirtyScale | gfx.DirtyLayout | gfx.DirtyTheme) {
			c.measureVer++
		}

		// 6. Crosshair, floating tooltip, cursor badges.
		cursorDirty := mask.Has(gfx.DirtyCursor | gfx.DirtyScale | gfx.DirtyLayout | gfx.DirtyTheme | gfx.DirtyViewport)

		// Enforce the 5 DirtyTail synchronized readout contracts:
		if mask.Has(gfx.DirtyTail) && c.store.Len() > 0 {
			lastIdx := c.store.Len() - 1
			lastTS := c.store.Timestamp(lastIdx)
			// (a) Cursor or legends/fixed bar reading latest bar.
			if c.showLegends || c.tooltipMode == TooltipFixed || (c.cursor.Shown && c.cursor.Index == lastIdx) {
				chromeDirty = true
			}
			if c.cursor.Shown && c.cursor.Index == lastIdx {
				cursorDirty = true
			}
			// (b) Visible measure ruler covering the latest bar.
			if m := c.interact.Measure(); m.Visible {
				i1, _, ok1 := scene.ResolveAnchor(&c.store, m.Start)
				i2, _, ok2 := scene.ResolveAnchor(&c.store, m.End)
				if ok1 && ok2 && max(i1, i2) >= lastIdx {
					c.measureVer++
					interactDirty = true
				}
			}
			// (c) Visible marker attached to the latest bar.
			for _, mk := range c.markers {
				if mk.Timestamp == lastTS {
					overlayDirty = true
					break
				}
			}
			// (d) FitAll panoramic final bucket + connector.
			if c.vp.FitAll() {
				bump(c.baseRev)
			}
		}

		if chromeDirty {
			legendBar := c.store.Len() - 1
			if c.cursor.Shown && c.cursor.Index >= 0 && c.cursor.Index < c.store.Len() {
				legendBar = c.cursor.Index
			}
			c.lastLegendBar = legendBar
			bump(c.chromeRev)
		}
		if overlayDirty {
			bump(c.overlayRev)
		}
		if interactDirty {
			bump(c.interactRev)
		}
		if cursorDirty {
			bump(c.cursorRev)
		}
	})
}

func (c *Chart) clearPanSlab() bool {
	if c.panSlab == nil {
		return false
	}
	c.panSlab = nil
	bump(c.panSlabRev)
	return true
}

func (c *Chart) syncViewportWidth() {
	if c.bounds.Width <= 0 || c.bounds.Height <= 0 {
		return
	}
	layout := c.scene.Layout(float64(c.bounds.Width), float64(c.bounds.Height), c.vp)
	if layout.PlotWidth > 0 {
		c.vp.Resize(layout.PlotWidth)
	}
}

type reconcileFlags uint8

const (
	reconcileViewportWidth reconcileFlags = 1 << iota
	reconcileClearPanSlab
	reconcileSyncCursor
	reconcileSelection
	reconcileOverlayMeta
)

// reconcile centralizes derived-state synchronization before committing dirty masks.
func (c *Chart) reconcile(dirty gfx.DirtyMask, flags reconcileFlags) {
	if flags&reconcileViewportWidth != 0 {
		c.syncViewportWidth()
	}
	if flags&reconcileClearPanSlab != 0 {
		c.clearPanSlab()
	}
	if flags&reconcileSyncCursor != 0 {
		c.refreshSyncCursor()
	}
	if flags&reconcileSelection != 0 {
		c.interact.SyncSelection()
	}
	if flags&reconcileOverlayMeta != 0 {
		bump(c.overlayMetaRev)
	}
	if dirty != 0 {
		c.commit(dirty)
	}
}

func (c *Chart) invalidateAll() {
	c.reconcile(gfx.DirtyAll, reconcileClearPanSlab)
}

// ValidateData checks that bars satisfy OHLCV finiteness, bounds, and strictly ascending timestamps.
func ValidateData(bars []Bar) error {
	var st data.Store
	return st.Replace(toDataBars(bars))
}

// SetData atomically replaces history, resets viewport, and follows the latest bar.
func (c *Chart) SetData(bars []Bar) error {
	return c.replaceData(c.series, bars)
}

func (c *Chart) replaceData(meta Series, bars []Bar) error {
	if err := c.store.Replace(toDataBars(bars)); err != nil {
		return err
	}
	c.scope.Batch(func() {
		changedSeries := meta != c.series
		c.series = meta
		c.generation++
		c.sync.latestStart, c.sync.latestEnd = 0, 0
		c.resetHistory()
		c.compute.Reset(&c.store)
		c.vp.Reset(c.store.Len())
		c.clearAllManualScales()
		c.clearPanSlab()
		res := c.interact.OnSeriesReset(changedSeries)
		if changedSeries {
			c.markers = nil
		}
		c.cursor = render.CursorSnapshot{}
		c.sync.hasSyncedTS = false
		c.sync.syncedTS = 0
		c.sync.remoteSource = nil
		c.broadcastCursor()
		if res.MetaChanged {
			bump(c.overlayMetaRev)
		}
		c.commit(gfx.DirtyAll)
	})
	return nil
}

// PrependHistory atomically prepends an older page while preserving viewport time anchor.
func (c *Chart) PrependHistory(bars []Bar) error {
	if len(bars) == 0 {
		return nil
	}
	var cursorTS int64
	hasLocalCursor := c.cursor.Shown && !c.cursor.Remote && c.cursor.Index >= 0 && c.cursor.Index < c.store.Len()
	if hasLocalCursor {
		cursorTS = c.store.Timestamp(c.cursor.Index)
	}
	if err := c.store.Prepend(toDataBars(bars)); err != nil {
		return err
	}
	c.scope.Batch(func() {
		c.compute.Prepend(&c.store, len(bars))
		c.vp.Prepend(len(bars))
		c.resetHistory()
		c.clearPanSlab()
		dirty := gfx.DirtyData | gfx.DirtyViewport | gfx.DirtyScale
		if hasLocalCursor {
			if idx, ok := c.store.Index(cursorTS); ok {
				c.cursor.Index = idx
			} else {
				c.cursor.Index += len(bars)
			}
			dirty |= gfx.DirtyCursor
		} else if c.sync.hasSyncedTS && c.cursor.Shown && c.cursor.Remote {
			c.refreshSyncCursor()
			dirty |= gfx.DirtyCursor
		}
		c.commit(dirty)
	})
	return nil
}

// UpdateBar replaces the newest bar or appends a newer bar using the narrow tail fast path
// whenever the effective axis scales remain unchanged.
func (c *Chart) UpdateBar(b Bar) error {
	nBefore := c.store.Len()
	beforeSnap := c.frame.Snapshot()
	var beforeScales *render.ScaleSnapshot
	var canTailPatch bool
	if c.panSlab == nil && !c.vp.FitAll() && nBefore > 0 && beforeSnap.Layout != nil && beforeSnap.Scales != nil {
		vis := beforeSnap.Layout.Time.Visible()
		if vis.To == nBefore && b.Timestamp == c.store.Timestamp(nBefore-1) && b != fromDataBar(c.store.Bar(nBefore-1)) {
			if render.ComputeTailRegion(*beforeSnap.Layout, nBefore).Valid {
				canTailPatch = true
				beforeScales = beforeSnap.Scales
			}
		}
	}

	appended, changed, err := c.store.Update(toDataBar(b))
	if err != nil || !changed {
		return err
	}
	c.compute.UpdateTail(&c.store, appended)

	if appended {
		c.sync.latestStart, c.sync.latestEnd = 0, 0
		c.vp.Append()
		c.refreshSyncCursor()
	}

	if c.panSlab != nil && (appended && c.vp.Following() || c.panSlab.Layout.Time.Visible().To >= c.store.Len()-1) {
		c.clearPanSlab()
		c.commit(gfx.DirtyData | gfx.DirtyViewport | gfx.DirtyScale)
		return nil
	}

	if !appended && canTailPatch && beforeScales != nil {
		afterScales := &render.ScaleSnapshot{
			Visible:   beforeScales.Visible,
			LODActive: beforeScales.LODActive,
			Scales:    c.scene.ComputeScales(&c.store, c.compute, *beforeSnap.Layout, beforeScales.Visible),
		}
		if beforeScales.Equal(afterScales) {
			// Same-range tail fast path: baseRev stays untouched!
			c.commit(gfx.DirtyTail)
			return nil
		}
	}

	if !c.vp.Following() && !c.vp.FitAll() && beforeSnap.Layout != nil {
		afterVis := c.vp.Projection(beforeSnap.Layout.PlotWidth).Visible()
		if afterVis.From < afterVis.To && c.store.Len()-1 >= afterVis.To {
			// Off-screen append or replacement while browsing history leaves the visible plot untouched,
			// while still synchronizing latest-bar readouts (last price, legends, fixed tooltip).
			if c.showLastPrice || c.showLegends || c.tooltipMode == TooltipFixed {
				c.commit(gfx.DirtyTail)
			}
			return nil
		}
	}

	c.clearPanSlab()
	c.commit(gfx.DirtyData | gfx.DirtyViewport | gfx.DirtyScale)
	return nil
}

func fromDataBar(b data.Bar) Bar {
	return Bar{Timestamp: b.Timestamp, Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume}
}

// Len returns the number of loaded primary bars.
func (c *Chart) Len() int { return c.store.Len() }

// VisibleRange returns the half-open visible bar index range [From, To).
func (c *Chart) VisibleRange() Range {
	c.baseRev.Get()
	r := c.vp.Projection(c.vp.Width()).Visible()
	return Range{From: r.From, To: r.To}
}

// FollowingLatest reports whether new bars keep the viewport pinned to the right edge.
func (c *Chart) FollowingLatest() bool {
	c.baseRev.Get()
	return c.vp.Following()
}

// FitAll reports whether panoramic FitAll mode is active.
func (c *Chart) FitAll() bool {
	c.baseRev.Get()
	return c.vp.FitAll()
}

// SetFitAll toggles panoramic FitAll mode showing all [0, count) bars inside the plot width.
func (c *Chart) SetFitAll(enabled bool) {
	if c.vp.SetFitAll(enabled) {
		c.clearPanSlab()
		c.commit(gfx.DirtyViewport | gfx.DirtyScale)
		c.broadcastTimeRange(true)
	}
}

// PanBars pans horizontally by delta bars (positive toward newer, negative toward older).
func (c *Chart) PanBars(delta int) {
	if c.vp.Pan(float64(delta)) {
		c.clearPanSlab()
		c.commit(gfx.DirtyViewport | gfx.DirtyScale)
		c.broadcastTimeRange(true)
		c.maybeRequestHistory()
	}
}

// ZoomAt zooms to show approximately bars candles anchored at fraction [0, 1] of plot width.
func (c *Chart) ZoomAt(bars int, anchor float64) {
	if !data.Finite(anchor) {
		return
	}
	w := c.vp.Width()
	if w <= 0 {
		return
	}
	space := w / float64(max(1, bars))
	x := w * min(1, max(0, anchor))
	if c.vp.Zoom(space, x) {
		c.clearPanSlab()
		c.commit(gfx.DirtyViewport | gfx.DirtyScale)
		c.broadcastTimeRange(true)
	}
}

// ScrollToLatest jumps back to the latest bar, resumes following, and exits FitAll.
func (c *Chart) ScrollToLatest() {
	if c.vp.Latest() {
		c.clearPanSlab()
		c.commit(gfx.DirtyViewport | gfx.DirtyScale)
		c.broadcastTimeRange(true)
	}
}

// RightOffsetBars returns configured trailing blank bar slots.
func (c *Chart) RightOffsetBars() float64 {
	c.baseRev.Get()
	return c.vp.RightOffset()
}

// SetRightOffsetBars configures trailing blank bar slots clamped to [0, 200].
func (c *Chart) SetRightOffsetBars(bars float64) {
	if c.vp.SetRightOffset(bars) {
		c.clearPanSlab()
		c.commit(gfx.DirtyViewport | gfx.DirtyScale)
		c.broadcastTimeRange(true)
	}
}

// WheelZoomSensitivity returns the mouse wheel zoom multiplier.
func (c *Chart) WheelZoomSensitivity() float64 {
	if c.wheelSensitivity <= 0 {
		return 1.0
	}
	return c.wheelSensitivity
}

// SetWheelZoomSensitivity sets the wheel zoom multiplier clamped to [0.25, 4.0].
func (c *Chart) SetWheelZoomSensitivity(factor float64) {
	if !data.Finite(factor) {
		return
	}
	c.wheelSensitivity = min(4.0, max(0.25, factor))
}

// SetHeight updates the mounted view height in logical points.
func (c *Chart) SetHeight(h float64) {
	if !data.Finite(h) || h < 140 || h > 32768 {
		return
	}
	pts := core.Points(h)
	if c.options.Height == pts {
		return
	}
	c.options.Height = pts
	c.clearPanSlab()
	c.commit(gfx.DirtyLayout)
}

// SetTheme switches the active chart color theme (no-op when identical).
func (c *Chart) SetTheme(t Theme) {
	if c.theme == t {
		return
	}
	c.theme = t
	c.refreshDefaultAverageColors()
	c.clearPanSlab()
	c.commit(gfx.DirtyTheme)
}

// Theme returns the current chart Theme.
func (c *Chart) Theme() Theme { return c.theme }

// SetTimezone updates the display and VWAP timezone.
func (c *Chart) SetTimezone(loc *time.Location) {
	if loc == nil {
		loc = time.UTC
	}
	if c.options.Timezone == loc {
		return
	}
	c.options.Timezone = loc
	c.compute.SetTimezone(&c.store, loc)
	c.clearPanSlab()
	c.commit(gfx.DirtyTheme | gfx.DirtyScale)
}

// PriceStyle returns the active primary price rendering style.
func (c *Chart) PriceStyle() PriceStyle { return c.priceStyle }

// SetPriceStyle changes the primary price series visual style.
func (c *Chart) SetPriceStyle(style PriceStyle) error {
	switch style {
	case PriceCandles, PriceHollow, PriceOHLC, PriceLine, PriceArea:
	default:
		return fmt.Errorf("%w: unknown price style %q", ErrSeries, style)
	}
	if c.priceStyle == style {
		return nil
	}
	c.priceStyle = style
	c.clearPanSlab()
	c.commit(gfx.DirtyTheme)
	return nil
}

// TooltipMode returns the active OHLCV tooltip mode.
func (c *Chart) TooltipMode() TooltipMode { return c.tooltipMode }

// SetTooltipMode changes how the OHLCV tooltip is displayed.
func (c *Chart) SetTooltipMode(mode TooltipMode) error {
	switch mode {
	case TooltipFloating, TooltipFixed, TooltipNone:
	default:
		return fmt.Errorf("%w: unknown tooltip mode %q", ErrSeries, mode)
	}
	if c.tooltipMode == mode {
		return nil
	}
	c.tooltipMode = mode
	c.fixedTipMount.Set(mode == TooltipFixed)
	c.commit(gfx.DirtyTheme | gfx.DirtyCursor)
	return nil
}

// LastPriceLineVisible reports whether the latest price line and badge are enabled.
func (c *Chart) LastPriceLineVisible() bool { return c.showLastPrice }

// SetLastPriceLineVisible toggles the latest price horizontal dashed line and badge.
func (c *Chart) SetLastPriceLineVisible(visible bool) {
	if c.showLastPrice == visible {
		return
	}
	c.showLastPrice = visible
	c.lastPriceMount.Set(visible)
	c.commit(gfx.DirtyTail)
}

// PaneLegendsVisible reports whether dynamic pane legends are enabled.
func (c *Chart) PaneLegendsVisible() bool { return c.showLegends }

// SetPaneLegendsVisible toggles dynamic per-pane indicator/value legends.
func (c *Chart) SetPaneLegendsVisible(visible bool) {
	if c.showLegends == visible {
		return
	}
	c.showLegends = visible
	c.legendsMount.Set(visible)
	c.commit(gfx.DirtyTheme)
}

// CursorAxisBadgesVisible reports whether cursor price/time axis badges are enabled.
func (c *Chart) CursorAxisBadgesVisible() bool { return c.showCursorBadges }

// SetCursorAxisBadgesVisible toggles cursor price & time axis badges.
func (c *Chart) SetCursorAxisBadgesVisible(visible bool) {
	if c.showCursorBadges == visible {
		return
	}
	c.showCursorBadges = visible
	c.commit(gfx.DirtyCursor)
}

// SetVolumeStyle sets an optional custom volume bar styler.
func (c *Chart) SetVolumeStyle(fn VolumeStyleFunc) {
	if fn == nil {
		c.volumeStyleFn = nil
	} else {
		c.volumeStyleFn = func(b data.Bar, idx int) (gfx.Color, bool, bool) {
			st := fn(fromDataBar(b), idx)
			return gfx.Color(st.Color), st.Hollow, st.Custom
		}
	}
	c.clearPanSlab()
	c.commit(gfx.DirtyTheme)
}

// DefaultAveragesVisible reports whether built-in MA5/10/20 lines are shown.
func (c *Chart) DefaultAveragesVisible() bool { return !c.hideDefaultAverages }

// AveragePriceLineVisible reports whether the intraday VWAP line is shown.
func (c *Chart) AveragePriceLineVisible() bool { return c.showVWAP }

// SetMarkers replaces all bar markers on the chart (up to 4096 items).
func (c *Chart) SetMarkers(items []BarMarker) {
	if len(items) > 4096 {
		items = items[:4096]
	}
	out := make([]render.MarkerItem, len(items))
	for i, m := range items {
		pane := scene.PaneID(m.Pane)
		if pane == "" {
			pane = scene.PricePane
		}
		axis := scene.AxisID(m.Axis)
		if axis == "" {
			axis = scene.DefaultAxis
		}
		out[i] = render.MarkerItem{
			Pane:      pane,
			Axis:      axis,
			Timestamp: m.Timestamp,
			Above:     m.Position == MarkerAboveBar,
			Glyph:     gfx.MarkerGlyph(m.Shape),
			Color:     gfx.Color(m.Color),
			Text:      m.Text,
		}
	}
	c.markers = out
	c.commit(gfx.DirtyMarkers)
}

// pointerPan slides the viewport during an active pointer drag using RetainedPanSlab
// whenever within pixel/axis bounds; increments chromeRev on slab creation/widening.
func (c *Chart) pointerPan(delta float64) {
	beforeSnap := c.frame.Snapshot()
	var beforeScales map[scene.AxisKey]scene.PriceScale
	if beforeSnap.Scales != nil {
		beforeScales = beforeSnap.Scales.Scales
	}
	if !c.vp.Pan(delta) {
		return
	}
	c.maybeBroadcastPan()
	c.maybeRequestHistory()

	afterSnap := c.frame.Commit(gfx.DirtyViewport|gfx.DirtyScale, c.commitInput())
	if afterSnap.Layout == nil || afterSnap.Scales == nil {
		c.clearPanSlab()
		c.commit(gfx.DirtyViewport | gfx.DirtyScale)
		return
	}
	slab, changed, ok := render.BuildOrReusePanSlab(
		c.panSlab,
		*afterSnap.Layout,
		beforeScales,
		afterSnap.Scales.Scales,
		c.pixelRatio(),
	)
	if !ok {
		c.clearPanSlab()
		c.commit(gfx.DirtyViewport | gfx.DirtyScale)
		return
	}
	prevSlab := c.panSlab
	c.panSlab = slab
	c.scope.Batch(func() {
		if changed {
			priceKey := scene.AxisKey{Pane: scene.PricePane, Axis: scene.DefaultAxis}
			prevScale, hadPrev := beforeScales[priceKey]
			if prevSlab != nil {
				prevScale, hadPrev = prevSlab.Scales[priceKey]
			}
			nextScale, hasNext := slab.Scales[priceKey]
			if c.showLastPrice && hasNext && (!hadPrev || prevScale.Low != nextScale.Low || prevScale.High != nextScale.High || prevScale.Mode != nextScale.Mode) {
				bump(c.tailRev)
			}
			bump(c.baseRev)
			bump(c.panSlabRev)
		}
		// Pure GPU Transform shift on -pan without re-recording -plot, -cursor, or -legends.
		bump(c.panTransformRev)
	})
}

func (c *Chart) finishPan() {
	if c.clearPanSlab() {
		c.commit(gfx.DirtyViewport | gfx.DirtyScale)
	}
	c.broadcastTimeRange(true)
}

func (c *Chart) handleBlur() {
	res := c.interact.OnBlur()
	if res.PanFinished {
		c.finishPan()
	}
	if res.Dirty != 0 {
		c.commit(res.Dirty)
	}
}
