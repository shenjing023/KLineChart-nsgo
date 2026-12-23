// Package klinechart is a native NSGo candlestick chart. It requires no WebView.
package klinechart

import (
	"maps"
	"math"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// Bar is one OHLCV row. Timestamp is the opening time in Unix milliseconds.
type Bar = chartcore.Bar

// Range uses zero-based indices, with To excluded.
type Range = chartcore.Range

var (
	ErrInvalidBar = chartcore.ErrInvalidBar
	ErrBarOrder   = chartcore.ErrBarOrder
)

// Options customizes a chart. Height defaults to 380 logical points,
// Timezone to UTC, and Theme to a dark palette. A nil PriceDecimals uses two.
type Options struct {
	Height        core.Points
	TestID        string
	Label         string
	Timezone      *time.Location
	PriceDecimals *int
	Theme         *Theme
}

// Theme contains chart colors, including separate rising and falling bars.
type Theme struct {
	Background, Grid, Text, Muted, Rising, Falling, Unchanged, Cursor, Tooltip core.Color
	Average                                                                    [3]core.Color
}

// DarkTheme returns the default dark palette with red up and green down.
func DarkTheme() Theme {
	c := func(hex uint32) core.Color { return core.RGBA(hex, 1) }
	return Theme{c(0x101722), c(0x283345), c(0xe8effc), c(0xa5b3c8),
		c(0xf47578), c(0x38bc95), c(0x9aaac0), c(0xa5b3c8), c(0x27364b),
		[3]core.Color{c(0xf4bb67), c(0x73b7fa), c(0xc9a4f7)}}
}

type cursor struct {
	x, y  float64
	shown bool
}

// Chart owns its data and viewport. Create one Chart per mounted View.
// Call its methods on the NSGo engine thread (Scope.Post for background feeds).
// A host that changes symbol or period must stop or discard the old feed.
type Chart struct {
	history                           historyState
	legendsEnabled                    *core.Signal[bool]
	legendIndex                       *core.Memo[int]
	lastPriceEnabled                  *core.Signal[bool]
	lastPrice                         *core.Memo[lastPriceFrame]
	lastPriceBadge                    *core.Memo[displayBadge]
	baseDisplay                       *core.Memo[coordinateFrame]
	cursorBadges                      *core.Signal[bool]
	cursorValueBadge, cursorTimeBadge *core.Memo[displayBadge]
	scope                             *core.Scope
	options                           Options
	priceStyle                        PriceStyle
	priceScaleMode                    PriceScaleMode
	theme                             Theme
	precision                         int
	hideDefaultAverages               bool
	averagePriceLineVisible           bool
	vwap                              vwapState
	wheelSensitivity                  float64
	data                              chartcore.Store
	window                            chartcore.Viewport
	revision                          *core.Signal[uint64]
	plotRevision                      *core.Signal[uint64]
	tailRevision                      *core.Signal[uint64]
	tooltipMode                       *core.Signal[TooltipMode]
	cursor                            *core.Signal[cursor]
	cursorFrame                       *core.Memo[cursorFrame]
	cursorDetails                     *core.Memo[cursorContent]
	cursorReadout                     *core.Memo[indicatorReadout]
	cursorInk                         *core.Signal[core.Color]
	appearance                        *core.Signal[uint64]
	slide                             *core.Signal[*panSlab]
	env                               *core.Env
	bounds                            core.Size
	layoutRevision                    *core.Signal[uint64]
	dataRevision                      *core.Signal[uint64]
	registry                          map[string]IndicatorDefinition
	indicators                        []indicatorInstance
	panes                             []PaneOptions
	priceWeight, volumeWeight         float64
	collapsed                         map[PaneID]bool
	maximized                         PaneID
	manualScales                      map[PaneID]chartcore.PriceScale
	axisDrag                          *axisDragState
	axisClick                         axisClickState
	dividerDrag                       *dividerDragState
	dividerGuide                      *core.Signal[dividerGuideFrame]
	shiftHeld                         bool
	ctrlHeld                          bool
	magnetMode                        MagnetMode
	magnetSnap                        *DataPoint
	boxZoomArmed                      bool
	boxZoomDrag                       *boxZoomDragState
	boxZoomActive                     *core.Signal[bool]
	boxZoomOverlay                    *core.Signal[boxZoomFrame]
	measure                           measureState
	volumeStyleFn                     VolumeStyleFunc
	markers                           markerState
	drawing                           drawingState
	syncGroup                         *SyncGroup
	syncDisposed                      bool
	syncLatestStart, syncLatestEnd    int64
	syncedCursor                      *core.Signal[syncedCursor]
	panSyncAccum                      float64
	series                            Series
	generation                        uint64
}

// New creates a chart tied to the supplied NSGo scope.
func New(cx *core.Scope, options Options) *Chart {
	if !chartcore.Finite(float64(options.Height)) || options.Height <= 0 || options.Height > 32768 {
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
	c := &Chart{scope: cx, options: options, theme: theme, precision: precision,
		priceWeight: chartcore.DefaultPriceWeight, volumeWeight: chartcore.DefaultVolumeWeight,
		revision: core.NewSignal(cx, uint64(0)), tailRevision: core.NewSignal(cx, uint64(0)), cursor: core.NewSignal(cx, cursor{})}
	c.plotRevision = core.NewSignal(cx, uint64(0))
	c.layoutRevision = core.NewSignal(cx, uint64(0))
	c.dataRevision = core.NewSignal(cx, uint64(0))
	c.markers.revision = core.NewSignal(cx, uint64(0))
	c.drawing.revision = core.NewSignal(cx, uint64(0))
	c.dividerGuide = core.NewSignal(cx, dividerGuideFrame{})
	c.boxZoomActive = core.NewSignal(cx, false)
	c.boxZoomOverlay = core.NewSignal(cx, boxZoomFrame{})
	c.measure.active = core.NewSignal(cx, false)
	c.measure.revision = core.NewSignal(cx, uint64(0))
	c.measure.visible = core.NewSignal(cx, false)
	c.slide = core.NewSignal[*panSlab](cx, nil)
	c.env = cx.Env()
	c.tooltipMode = core.NewSignal(cx, TooltipFloating)
	c.syncedCursor = core.NewSignal(cx, syncedCursor{})
	c.cursorInk = core.NewSignal(cx, c.theme.Cursor)
	c.appearance = core.NewSignal(cx, uint64(0))
	c.baseDisplay = core.NewMemoFunc(cx, func() coordinateFrame {
		c.plotRevision.Get()
		return c.normalDisplayFrame(c.bounds)
	}, nil)
	c.cursorFrame = core.NewMemo(cx, c.makeCursorFrame)
	c.cursorBadges = core.NewSignal(cx, false)
	c.cursorValueBadge = core.NewMemo(cx, c.makeCursorValueBadge)
	c.cursorTimeBadge = core.NewMemo(cx, c.makeCursorTimeBadge)
	c.lastPriceEnabled = core.NewSignal(cx, false)
	c.lastPrice = core.NewMemo(cx, c.makeLastPrice)
	c.lastPriceBadge = core.NewMemo(cx, c.makeLastPriceBadge)
	c.legendsEnabled = core.NewSignal(cx, false)
	c.legendIndex = core.NewMemo(cx, func() int {
		f := c.cursorFrame.Get()
		if f.shown {
			return f.index
		}
		c.dataRevision.Get()
		return c.data.Len() - 1
	})
	c.cursorDetails = core.NewMemo(cx, func() cursorContent { return c.cursorFrame.Get().content })
	c.cursorReadout = core.NewMemo(cx, func() indicatorReadout { return c.cursorFrame.Get().readout })
	c.registry = make(map[string]IndicatorDefinition)
	c.registerBuiltins()
	c.window.Reset(0)
	// Attach membership cleanup to the chart creation owner, not an Add caller.
	cx.Cleanup(func() {
		c.syncDisposed = true
		if c.syncGroup != nil {
			c.syncGroup.Remove(c)
		}
	})
	return c
}

func (c *Chart) dataChanged() { c.dataRevision.Update(func(n uint64) uint64 { return n + 1 }) }

func (c *Chart) invalidateFrame() { c.revision.Update(func(n uint64) uint64 { return n + 1 }) }

func (c *Chart) invalidate() {
	c.scope.Batch(func() {
		c.slide.Set(nil)
		c.plotRevision.Update(func(n uint64) uint64 { return n + 1 })
		c.invalidateFrame()
	})
}

// SetData atomically replaces history, clears the cursor and follows the
// latest bar at the default candle spacing. Input must already be ordered.
func (c *Chart) SetData(bars []Bar) error {
	return c.replaceData(c.series, bars)
}

func (c *Chart) replaceData(meta Series, bars []Bar) error {
	if err := c.data.Replace(bars); err != nil {
		return err
	}
	// No subscriber may see the new store with the old viewport, drawings
	// or series identity, even if the host didn't batch its own callback.
	c.scope.Batch(func() {
		for _, in := range c.indicators {
			in.series.Reset(&c.data)
		}
		changedSeries := meta != c.series
		c.series = meta
		c.window.Reset(c.data.Len())
		c.generation++
		c.syncLatestStart, c.syncLatestEnd = 0, 0
		c.resetHistory()
		c.vwap.reset()
		c.clearAllManualScales()
		c.CancelMeasure()
		if changedSeries {
			c.drawing.replace(nil)
			c.clearDrawingHistory()
			c.markers.clear()
		} else {
			c.drawing.cancel()
		}
		c.cursor.Set(cursor{})
		c.broadcastCursor()
		c.dataChanged()
		c.invalidate()
	})
	return nil
}

// PrependHistory inserts an older, non-overlapping page while preserving
// the existing view's time anchor. The chart does not fetch history itself.
func (c *Chart) PrependHistory(bars []Bar) error {
	if len(bars) == 0 {
		return nil
	}
	if err := c.data.Prepend(bars); err != nil {
		return err
	}
	c.scope.Batch(func() {
		for _, in := range c.indicators {
			in.series.Prepend(&c.data, len(bars))
		}
		c.vwap.reset()
		c.window.Prepend(len(bars))
		c.resetHistory()
		c.dataChanged()
		c.invalidate()
	})
	return nil
}

// UpdateBar replaces the last timestamp or appends a newer one.
func (c *Chart) UpdateBar(b Bar) error {
	before := c.window.Projection(c.window.Width())
	r := before.Visible()
	n := c.data.Len()
	var patchGeo chartcore.Geometry
	var limits chartcore.PriceScale
	var volume float64
	var scales map[PaneID]chartcore.PriceScale
	var patchTail bool
	if c.slide.Get() == nil && n > 0 && r.To == n && b.Timestamp == c.data.Bar(n-1).Timestamp && b != c.data.Bar(n-1) {
		// Same-period ticks that don't change either axis can repaint only
		// the narrow retained Canvas for the newest bar and its MA edge.
		f := c.baseDisplay.Get()
		if _, ok := tailRegionFor(f.geometry, n); ok {
			patchTail = true
			patchGeo = f.geometry
			limits, volume, scales = f.price, f.volume, f.scales
		}
	}
	changed, appended, err := c.data.Update(b)
	if err != nil || !changed {
		return err
	}
	for _, in := range c.indicators {
		in.series.Update(&c.data)
	}
	if c.averagePriceLineVisible {
		c.vwap.updateLast(&c.data, c.options.Timezone, appended)
	}
	if appended {
		c.syncLatestStart, c.syncLatestEnd = 0, 0
		c.window.Append()
		c.refreshSyncCursor()
	}
	after := c.window.Projection(c.window.Width())
	if tile := c.slide.Get(); tile != nil && (appended && c.window.Following() || tile.geometry.Time.Visible().To >= c.data.Len()-1) {
		c.scope.Batch(func() {
			c.dataChanged()
			c.invalidate()
		})
		return nil
	}
	// A tick outside the displayed interval cannot change candle geometry,
	// visible indicators or the hovered tooltip. Keep recording the same
	// frame if appending also left the viewport unchanged.
	if r.From < r.To && r == after.Visible() && c.data.Len()-1 >= r.To &&
		before.Center(r.From) == after.Center(r.From) {
		c.dataChanged()
		return nil
	}
	if patchTail {
		nextLimits, nextVolume, nextScales := c.paneScales(patchGeo, r)
		if nextLimits == limits && nextVolume == volume && maps.Equal(nextScales, scales) {
			c.scope.Batch(func() {
				c.dataChanged()
				c.tailRevision.Update(func(version uint64) uint64 { return version + 1 })
			})
			return nil
		}
	}
	c.scope.Batch(func() {
		c.dataChanged()
		c.invalidate()
	})
	return nil
}

// VisibleRange returns the indices of all visible bars, including partially
// visible ones. A chart not yet laid out has an empty visible range.
func (c *Chart) VisibleRange() Range {
	c.revision.Get()
	return c.window.Projection(c.window.Width()).Visible()
}

// FollowingLatest reports whether new bars should remain pinned to the right.
func (c *Chart) FollowingLatest() bool { c.revision.Get(); return c.window.Following() }

// PanBars pans toward newer bars with positive deltas, older with negative.
func (c *Chart) PanBars(delta int) { c.pan(float64(delta)) }
func (c *Chart) pan(delta float64) {
	if c.window.Pan(delta) {
		c.invalidate()
		c.broadcastTimeRange()
	}
}

// ZoomAt requests a visible span in bars, anchored at a fraction of the
// plot width (0 is left; 1 is right). Layout and spacing bounds may clamp it.
func (c *Chart) ZoomAt(bars int, anchor float64) {
	if !chartcore.Finite(anchor) {
		return
	}
	width := c.window.Width()
	c.zoom(width/float64(max(1, bars)), width*min(1, max(0, anchor)))
}
func (c *Chart) zoom(space, x float64) {
	if c.window.Zoom(space, x) {
		c.invalidate()
		c.broadcastTimeRange()
	}
}

// WheelZoomSensitivity returns the mouse wheel zoom sensitivity multiplier.
func (c *Chart) WheelZoomSensitivity() float64 {
	if c.wheelSensitivity <= 0 {
		return 1.0
	}
	return c.wheelSensitivity
}

// SetWheelZoomSensitivity sets the wheel zoom sensitivity multiplier, clamped to [0.25, 4.0].
func (c *Chart) SetWheelZoomSensitivity(factor float64) {
	if !chartcore.Finite(factor) {
		return
	}
	c.wheelSensitivity = min(4.0, max(0.25, factor))
}

// RightOffsetBars returns the requested trailing space in bar slots.
func (c *Chart) RightOffsetBars() float64 { c.revision.Get(); return c.window.RightOffset() }

// SetRightOffsetBars changes trailing space in bar slots. Finite values are
// clamped to [0,200]; the effective gap is smaller if the viewport is narrow.
// It does not create data or make a historical view start following.
func (c *Chart) SetRightOffsetBars(bars float64) {
	if c.window.SetRightOffset(bars) {
		c.invalidate()
		c.broadcastTimeRange()
	}
}

// ScrollToLatest returns the viewport to the latest bar and resumes following.
func (c *Chart) ScrollToLatest() {
	if c.window.Latest() {
		c.invalidate()
		c.broadcastTimeRange()
	}
}

func (c *Chart) geometry(size core.Size) chartcore.Geometry {
	var panes [8]chartcore.Pane
	n := 0
	for _, p := range c.panes {
		if c.collapsed[p.ID] && c.maximized != p.ID {
			continue
		}
		panes[n] = chartcore.Pane{ID: string(p.ID), Weight: p.Weight}
		n++
	}
	return chartcore.LayoutPanesConfig(float64(size.Width), float64(size.Height), c.precision, c.window, chartcore.LayoutConfig{
		PriceWeight:     c.priceWeight,
		VolumeWeight:    c.volumeWeight,
		VolumeCollapsed: c.collapsed[VolumePane],
		Maximized:       string(c.maximized),
		Extra:           panes[:n],
	})
}

// View returns the native chart node. Mount it once per Chart.
func (c *Chart) View() core.Node {
	id := c.options.TestID
	point := func(p core.Point) {
		c.cursor.Set(cursor{float64(p.X), float64(p.Y), true})
		c.broadcastCursor()
	}
	hide := func() {
		c.cursor.Set(cursor{})
		c.broadcastCursor()
	}
	var panLast, pinchSpace float64
	var suppressPanPress, requestedDuringPan, requestedDuringWheel bool
	var lastWheel time.Time
	absolute := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Width: core.Pct(100), Height: core.Pct(100)}
	canvasSize := core.Style{Width: core.Pct(100), Height: core.Pct(100)}
	return core.View{
		TestID: id,
		StyleFunc: func() core.Style {
			c.layoutRevision.Get()
			return core.Style{Width: core.Pct(100), Height: core.Pt(c.options.Height)}
		},
		OnLayout: func(b core.Bounds) {
			sizeChanged := c.bounds != b.Size
			c.bounds = b.Size
			w := chartcore.PlotWidth(float64(b.Size.Width), float64(b.Size.Height), c.precision)
			if c.window.Resize(w) || sizeChanged {
				c.invalidate()
				c.refreshSyncCursor()
			}
		},
		OnMouseMove: func(e core.MouseEvent) {
			if e.PressedButton == core.MouseButtonNone {
				point(e.Position)
				c.previewOverlay(plotPoint(e.Position))
			}
		},
		OnMouseLeave: func(core.MouseEvent) {
			c.shiftHeld = false
			c.ctrlHeld = false
			c.clearMagnetSnap()
			hide()
		},
		OnPress: func(e core.PressEvent) {
			if !e.Keyboard && !suppressPanPress {
				p := plotPoint(e.Position)
				if c.pressAxis(p, time.Now()) {
					return
				}
				if _, _, _, ok := c.dividerAt(c.geometry(c.bounds), p); ok {
					c.dividerDrag = nil
					return
				}
				if c.boxZoomArmed {
					c.boxZoomDrag = nil
					return
				}
				if c.pressMeasure(p) {
					point(e.Position)
					return
				}
				point(e.Position)
				c.pressOverlay(p)
			}
		},
		OnKeyDown: func(e core.KeyEvent) bool {
			if isShiftKey(e.Key) || e.Modifiers.Shift {
				c.shiftHeld = true
			}
			if isControlKey(e.Key) || e.Modifiers.Control {
				c.ctrlHeld = true
			}
			if (e.Modifiers.Control || e.Modifiers.Platform) && !e.Modifiers.Alt {
				switch strings.ToLower(e.Key) {
				case "z":
					if e.Modifiers.Shift {
						return c.RedoDrawing()
					}
					return c.UndoDrawing()
				case "y":
					return c.RedoDrawing()
				}
			}
			switch e.Key {
			case "Escape", "escape":
				if c.CancelBoxZoom() {
					return true
				}
				if c.CancelMeasure() {
					return true
				}
				return c.CancelDrawing()
			case "Delete", "Backspace":
				return c.DeleteSelectedDrawing()
			case "ArrowLeft":
				c.PanBars(-1)
				return true
			case "ArrowRight":
				c.PanBars(1)
				return true
			case "Home":
				c.ScrollToLatest()
				return true
			}
			return false
		},
		OnKeyUp: func(e core.KeyEvent) {
			if isShiftKey(e.Key) || !e.Modifiers.Shift {
				c.shiftHeld = false
			}
			if isControlKey(e.Key) || !e.Modifiers.Control {
				c.ctrlHeld = false
			}
		},
		OnPressDown: func(e core.PressEvent) {
			if !e.Keyboard {
				suppressPanPress = false
				p := plotPoint(e.Position)
				if c.prepareAxisDrag(p) {
					return
				}
				if c.prepareDividerDrag(p) {
					return
				}
				if c.prepareBoxZoom(p) {
					return
				}
				if c.prepareMeasureDrag(p) {
					return
				}
				c.prepareDrawingDrag(p)
			}
		},
		PanActivation: core.PanActivation{ActiveOffsetX: 6, ActiveOffsetY: 6},
		OnPan: func(e core.PanEvent) {
			c.scope.Batch(func() {
				if e.Phase == core.GestureBegan {
					panLast = 0
					requestedDuringPan = false
					// GTK can report drag-end before the click recognizer
					// sees the same release. Only a new down re-arms press.
					suppressPanPress = true
					hide()
				}
				if c.dragAxis(e) {
					return
				}
				if c.dragDivider(e) {
					return
				}
				if c.dragBoxZoom(e) {
					return
				}
				if c.dragMeasure(e) {
					return
				}
				if c.dragDrawing(e) {
					return
				}
				x := float64(e.Translation.X)
				if e.Phase == core.GestureCancelled {
					c.finishPan()
					return
				}
				delta := (panLast - x) / c.window.Space()
				panLast = x
				if e.Phase == core.GestureEnded {
					if c.window.Pan(delta) {
						c.invalidate()
						if c.syncGroup != nil && c.syncGroup.opts.TimeRange {
							c.panSyncAccum = 0
							c.broadcastTimeRange()
						}
					} else {
						c.finishPan()
					}
				} else {
					c.pointerPan(delta)
				}
				// Check deliberate older motion even when the range is already
				// clamped at the first bar and its numerical delta is zero.
				if delta < 0 && !requestedDuringPan {
					requestedDuringPan = c.requestHistory(true)
				}
			})
		},
		OnPinch: func(e core.GestureEvent) {
			if e.Phase == core.GestureBegan || pinchSpace == 0 {
				pinchSpace = c.window.Space()
				hide()
			}
			if e.Phase == core.GestureChanged && e.Value > 0 {
				c.zoom(pinchSpace*float64(e.Value), float64(e.Position.X))
			}
		},
		OnWheel: func(e core.WheelEvent) {
			g := c.geometry(c.bounds)
			x := float64(e.Position.X)
			if g.Width <= 0 || x < 0 || x >= g.Width {
				return
			}
			if e.Touchpad {
				delta := float64(e.Delta.X) / g.Time.Space()
				c.pan(delta)
				if delta != 0 {
					now := time.Now()
					if now.Sub(lastWheel) > 200*time.Millisecond {
						requestedDuringWheel = false
					}
					lastWheel = now
					if delta < 0 && !requestedDuringWheel {
						requestedDuringWheel = c.requestHistory(true)
					}
				}
				return
			}
			if e.Delta.Y == 0 {
				return
			}
			sens := c.WheelZoomSensitivity()
			factor := math.Exp(min(2, max(-2, -float64(e.Delta.Y)*sens/240)))
			c.zoom(c.window.Space()*factor, x)
		},
		Children: []core.Node{
			core.View{PointerEvents: core.PointerEventsNone, Style: absolute, Children: []core.Node{
				core.Canvas{Style: canvasSize, TestID: id + "-plot", Label: c.options.Label, Draw: c.drawPlot},
			}},
			core.View{PointerEvents: core.PointerEventsNone, StyleFunc: func() core.Style {
				style := absolute
				tile := tailRegion{}
				if c.slide.Get() == nil {
					c.revision.Get()
					tile, _ = c.tailRegion(c.geometry(c.bounds))
				}
				style.Left, style.Width = core.Pt(core.Points(tile.left)), core.Pt(core.Points(tile.width))
				return style
			}, Children: []core.Node{
				core.Canvas{Style: canvasSize, TestID: id + "-tail", Draw: c.drawTail},
			}},
			c.panLayer(id + "-pan"),
			core.Dynamic(func(_ *core.Scope) core.Node {
				if !c.lastPriceEnabled.Get() {
					return nil
				}
				return core.View{PointerEvents: core.PointerEventsNone, Style: absolute, Children: []core.Node{
					c.lastPriceLayer(id + "-last-price"),
					c.badgeLayer(id+"-last-price-value", c.lastPriceBadge),
				}}
			}),
			c.legendLayer(id + "-legends"),
			core.View{PointerEvents: core.PointerEventsNone, Style: absolute, Children: []core.Node{
				core.Canvas{Style: canvasSize, TestID: id + "-drawings", Draw: c.drawOverlays},
			}},
			c.measureLayer(id+"-measure", absolute, canvasSize),
			c.cursorLayer(id+"-crosshair-x", cursorVertical),
			c.cursorLayer(id+"-crosshair-y", cursorHorizontal),
			c.cursorLayer(id+"-cursor", cursorTooltip),
			c.fixedTooltipLayer(id + "-tooltip-fixed"),
			core.Dynamic(func(_ *core.Scope) core.Node {
				if c.legendsEnabled.Get() {
					return nil
				}
				return c.cursorLayer(id+"-cursor-indicators", cursorIndicatorReadout)
			}),
			core.Dynamic(func(_ *core.Scope) core.Node {
				if !c.cursorBadges.Get() {
					return nil
				}
				return core.View{PointerEvents: core.PointerEventsNone, Style: absolute, Children: []core.Node{
					c.badgeLayer(id+"-cursor-price", c.cursorValueBadge),
					c.badgeLayer(id+"-cursor-time", c.cursorTimeBadge),
				}}
			}),
			core.Dynamic(func(_ *core.Scope) core.Node {
				g := c.dividerGuide.Get()
				if !g.shown || g.width <= 0 {
					return nil
				}
				return core.Canvas{
					TestID: id + "-divider-guide",
					Style: core.Style{
						PointerEvents: core.PointerEventsNone,
						Position:      core.Absolute,
						Left:          core.Pt(0),
						Top:           core.Pt(core.Points(g.y - 1)),
						Width:         core.Pt(core.Points(g.width)),
						Height:        core.Pt(2),
					},
					Draw: func(d *core.Drawing, size core.Size) {
						d.SetFillColor(c.theme.Average[1])
						fill(d, 0, 0, float64(size.Width), float64(size.Height))
					},
				}
			}),
			core.Dynamic(func(_ *core.Scope) core.Node {
				b := c.boxZoomOverlay.Get()
				if !b.shown || b.w <= 0 || b.h <= 0 {
					return nil
				}
				return core.Canvas{
					TestID: id + "-box-zoom",
					Style: core.Style{
						PointerEvents: core.PointerEventsNone,
						Position:      core.Absolute,
						Left:          core.Pt(core.Points(b.left)),
						Top:           core.Pt(core.Points(b.top)),
						Width:         core.Pt(core.Points(b.w)),
						Height:        core.Pt(core.Points(b.h)),
					},
					Draw: func(d *core.Drawing, size core.Size) {
						w, h := float64(size.Width), float64(size.Height)
						d.Save().SetFillColor(c.theme.Average[1]).SetAlpha(.16)
						fill(d, 0, 0, w, h)
						d.Restore()
						d.SetStrokeColor(c.theme.Average[1]).SetLineWidth(1).BeginPath().Rect(.5, .5, float32(max(0, w-1)), float32(max(0, h-1))).Stroke()
					},
				}
			}),
		},
	}
}
