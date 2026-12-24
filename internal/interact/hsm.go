package interact

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

const (
	panActivationPt      = 6.0
	axisDoubleClickDur   = 350 * time.Millisecond
	axisDoubleClickMaxPt = 8.0
	wheelHistoryDebDur   = 200 * time.Millisecond
	dividerHitTolerance  = 5.0
)

// Clock abstracts time reading so interaction tests run deterministically with zero time.Sleep.
type Clock interface {
	Now() time.Time
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// ToolMode is the orthogonal active user tool.
type ToolMode uint8

const (
	// ToolIdle browses, hovers, selects, and drags overlays or viewport.
	ToolIdle ToolMode = iota
	// ToolDrawing places anchors for a registered OverlaySpec kind.
	ToolDrawing
	// ToolMeasure places a 2-anchor measurement ruler.
	ToolMeasure
	// ToolBoxZoom drags a horizontal zoom selection box.
	ToolBoxZoom
)

// GestureKind tracks the active pointer gesture session orthogonal to ToolMode.
type GestureKind uint8

const (
	// GestureNone indicates no pointer drag is in progress.
	GestureNone GestureKind = iota
	// GestureAxisDrag stretches or compresses a vertical Y axis scale.
	GestureAxisDrag
	// GestureDividerDrag resizes two adjacent panes.
	GestureDividerDrag
	// GestureBoxZoomDrag drags a horizontal box-zoom range.
	GestureBoxZoomDrag
	// GestureMeasureDrag updates the live measure ruler endpoint.
	GestureMeasureDrag
	// GestureOverlayDrag drags an overlay handle or body.
	GestureOverlayDrag
	// GestureViewportPan pans the horizontal timeline.
	GestureViewportPan
	// GestureConsumed absorbs trailing pointer moves/release after mid-gesture interruption.
	GestureConsumed
)

// Modifiers captures keyboard modifier state supplied by input events.
type Modifiers struct {
	Shift bool
	Ctrl  bool
	Meta  bool
}

// HitKind ranks pointer targets in strict priority order.
type HitKind uint8

// HitKind values ordered from highest to lowest interactive priority.
const (
	HitNone HitKind = iota
	HitAxis
	HitPaneDivider
	HitOverlayHandle
	HitOverlayBody
	HitPlotArea
)

// HitResult identifies the top-most interactive target under a pointer coordinate.
type HitResult struct {
	Kind      HitKind
	Pane      scene.PaneID
	Axis      scene.AxisID
	UpperPane scene.PaneID
	LowerPane scene.PaneID
	OverlayID string
	Handle    int
	Locked    bool
}

// MeasureStats holds computed price/volume metrics between two anchors.
type MeasureStats struct {
	PriceDelta    float64
	PercentChange float64
	HasPercent    bool
	BarCount      int
	SumVolume     float64
}

// MeasureState stores an active or settled 2-anchor measurement ruler.
type MeasureState struct {
	Visible bool
	Settled bool
	Pane    scene.PaneID
	Axis    scene.AxisID
	Start   scene.Anchor
	End     scene.Anchor
}

// BoxZoomState stores an active horizontal zoom box in logical chart points.
type BoxZoomState struct {
	Active bool
	StartX float64
	CurX   float64
}

// FrameContext supplies immutable frame geometry and data to Controller methods.
type FrameContext struct {
	Layout      scene.LayoutSnapshot
	Scales      map[scene.AxisKey]scene.PriceScale
	Primary     *data.Store
	Pixel       gfx.PixelAlign
	Measurer    gfx.TextMeasurer
	Precision   int
	Accent      gfx.Color
	TextColor   gfx.Color
	BGColor     gfx.Color
	GridColor   gfx.Color
	HasPaneAxis func(scene.PaneID, scene.AxisID) bool
}

// EventResult describes side effects requested by Controller on the owning Chart.
type EventResult struct {
	Dirty             gfx.DirtyMask
	PanDeltaBars      float64
	WheelPanDeltaBars float64
	PanFinished       bool
	ScrollToLatest    bool
	ZoomSpace         float64
	ZoomX             float64
	FocusRange        *[2]int
	SetManualScale    *ManualScaleAction
	ResetManualScale  *scene.AxisKey
	ResizePanes       *ResizePanesAction
	RequestHistory    bool
	ToolChanged       bool
	MetaChanged       bool
	CursorUpdated     bool
	CursorHidden      bool
	CursorX           float64
	CursorY           float64
	CursorPane        scene.PaneID
	CursorIndex       int
}

// ManualScaleAction instructs the Chart to pin an axis manual scale.
type ManualScaleAction struct {
	Key    scene.AxisKey
	Bounds scene.Bounds
}

// ResizePanesAction instructs the Chart to redistribute weights between two adjacent panes.
type ResizePanesAction struct {
	Upper  scene.PaneID
	Lower  scene.PaneID
	DeltaY float64
}

// Controller owns orthogonal interaction state (ToolMode x DraftStep x GestureKind),
// overlay store, hit testing, measure ruler, box zoom, and Clock-based debouncers.
type Controller struct {
	reg   *Registry
	store *OverlayStore
	clock Clock

	tool        ToolMode
	drawingKind string
	draft       *Overlay
	draftStep   int
	nextID      uint64

	gesture       GestureKind
	pointerDown   bool
	suppressClick bool
	pressPt       gfx.Point
	lastPt        gfx.Point
	pressHit      HitResult

	// Active drag snapshots for rollback and incremental drag updates.
	dragStartOv        Overlay
	dragAxisKey        scene.AxisKey
	dragAxisScale      scene.PriceScale
	dragAxisHadManual  bool
	dragAxisOrigManual scene.Bounds
	dragAxisMoved      bool
	dragAxisTop        float64
	dragAxisBottom     float64
	dragDivUpper       scene.PaneID
	dragDivLower       scene.PaneID
	dragDivStartY      float64
	dividerGuideY      float64

	selectedID string
	hover      HitResult
	measure    MeasureState
	boxZoom    BoxZoomState
	magnet     MagnetMode
	magnetSnap *SnapResult

	shiftHeld bool
	ctrlHeld  bool

	lastAxisClickAt  time.Time
	lastAxisClickKey scene.AxisKey
	lastAxisClickPt  gfx.Point
	lastAxisDragged  bool
	lastWheelHistAt  time.Time
}

// NewController constructs an interaction Controller with reg and clock (defaults to realClock).
func NewController(reg *Registry, clock Clock) *Controller {
	if reg == nil {
		reg = NewRegistry()
	}
	if clock == nil {
		clock = realClock{}
	}
	return &Controller{
		reg:   reg,
		store: &OverlayStore{},
		clock: clock,
	}
}

// Registry returns the overlay spec registry.
func (c *Controller) Registry() *Registry { return c.reg }

// Store returns the persistent overlay store and undo stack.
func (c *Controller) Store() *OverlayStore { return c.store }

// ToolMode returns the active tool mode.
func (c *Controller) ToolMode() ToolMode { return c.tool }

// ActiveDrawingKind returns the armed drawing kind when ToolMode == ToolDrawing.
func (c *Controller) ActiveDrawingKind() string {
	if c.tool != ToolDrawing {
		return ""
	}
	return c.drawingKind
}

// Gesture returns the current active gesture kind.
func (c *Controller) Gesture() GestureKind { return c.gesture }

// SelectedID returns the currently selected overlay ID, or "".
func (c *Controller) SelectedID() string { return c.selectedID }

// Hover returns the current idle pointer hover target.
func (c *Controller) Hover() HitResult { return c.hover }

// Measure returns the current measure ruler state.
func (c *Controller) Measure() MeasureState { return c.measure }

// BoxZoom returns the current box-zoom drag state.
func (c *Controller) BoxZoom() BoxZoomState { return c.boxZoom }

// DividerGuideY returns the active pane-divider drag Y guide (0 when idle).
func (c *Controller) DividerGuideY() float64 { return c.dividerGuideY }

// MagnetMode returns the active OHLC magnet mode.
func (c *Controller) MagnetMode() MagnetMode { return c.magnet }

// SetMagnetMode configures the OHLC magnet mode.
func (c *Controller) SetMagnetMode(m MagnetMode) { c.magnet = m }

// MagnetSnap returns the latest active magnet snap highlight, if any.
func (c *Controller) MagnetSnap() *SnapResult { return c.magnetSnap }

// Draft returns a copy of the in-progress draft overlay, if any.
func (c *Controller) Draft() (Overlay, bool) {
	if c.draft == nil {
		return Overlay{}, false
	}
	return c.draft.Clone(), true
}

// ShiftHeld reports whether Shift is tracked as held.
func (c *Controller) ShiftHeld() bool { return c.shiftHeld }

// CtrlHeld reports whether Ctrl/Meta is tracked as held.
func (c *Controller) CtrlHeld() bool { return c.ctrlHeld }

// SelectOverlay selects id (or clears selection when id == "").
func (c *Controller) SelectOverlay(id string) EventResult {
	if id != "" {
		if _, ok := c.store.Get(id); !ok {
			return EventResult{}
		}
	}
	if c.selectedID == id {
		return EventResult{}
	}
	c.selectedID = id
	return EventResult{Dirty: gfx.DirtyDrawings, MetaChanged: true}
}

// SetTool switches the active ToolMode. Interrupting an in-progress gesture rolls
// back the active gesture and enters GestureConsumed so trailing pointer events
// are cleanly absorbed without triggering stray clicks.
func (c *Controller) SetTool(mode ToolMode, drawingKind string) EventResult {
	var res EventResult
	if mode == ToolDrawing {
		if _, ok := c.reg.Get(drawingKind); !ok {
			return res
		}
	}
	if c.gesture != GestureNone && c.gesture != GestureConsumed {
		c.rollbackGestureInto(&res)
		c.gesture = GestureConsumed
		c.suppressClick = true
	}
	changed := c.tool != mode || (mode == ToolDrawing && c.drawingKind != drawingKind)
	c.tool = mode
	if mode == ToolDrawing {
		c.drawingKind = drawingKind
	} else {
		c.drawingKind = ""
	}
	if c.draft != nil {
		c.draft = nil
		c.draftStep = 0
		res.Dirty |= gfx.DirtyDrawings
	}
	if c.measure.Visible && !c.measure.Settled {
		c.measure = MeasureState{}
		res.Dirty |= gfx.DirtyMeasure
	}
	if mode != ToolBoxZoom && c.boxZoom.Active {
		c.boxZoom = BoxZoomState{}
		res.Dirty |= gfx.DirtyOverlayUI
	}
	if c.magnetSnap != nil {
		c.magnetSnap = nil
		res.Dirty |= gfx.DirtyOverlayUI
	}
	if changed {
		res.ToolChanged = true
	}
	return res
}

// OnRestoreOverlays invalidates any in-flight overlay drag or draft after a successful
// RestoreOverlays without rolling back the newly restored overlays.
func (c *Controller) OnRestoreOverlays() EventResult {
	var res EventResult
	if c.gesture == GestureOverlayDrag {
		c.dragStartOv = Overlay{}
		c.gesture = GestureConsumed
		c.suppressClick = true
	}
	if c.draft != nil {
		c.draft = nil
		c.draftStep = 0
	}
	c.selectedID = ""
	if c.hover.Kind != HitNone {
		c.hover = HitResult{}
		res.Dirty |= gfx.DirtyHover
	}
	if c.magnetSnap != nil {
		c.magnetSnap = nil
		res.Dirty |= gfx.DirtyOverlayUI
	}
	res.Dirty |= gfx.DirtyDrawings
	return res
}

// SyncSelection clears selectedID if it no longer exists in store (e.g. after Undo/Redo).
func (c *Controller) SyncSelection() bool {
	if c.selectedID == "" {
		return false
	}
	if _, ok := c.store.Get(c.selectedID); !ok {
		c.selectedID = ""
		return true
	}
	return false
}

// CancelMeasure clears any visible measure ruler.
func (c *Controller) CancelMeasure() EventResult {
	if !c.measure.Visible {
		return EventResult{}
	}
	c.measure = MeasureState{}
	return EventResult{Dirty: gfx.DirtyMeasure}
}

// OnSeriesReset clears drafts, measure, selection, and overlays on symbol switch.
func (c *Controller) OnSeriesReset(clearOverlays bool) EventResult {
	var res EventResult
	c.rollbackGestureInto(&res)
	if c.pointerDown {
		c.gesture = GestureConsumed
		c.suppressClick = true
	} else {
		c.gesture = GestureNone
	}
	c.draft = nil
	c.draftStep = 0
	c.measure = MeasureState{}
	c.boxZoom = BoxZoomState{}
	c.hover = HitResult{}
	c.magnetSnap = nil
	if clearOverlays {
		c.store.Reset()
		c.selectedID = ""
		res.MetaChanged = true
	}
	res.Dirty |= gfx.DirtyDrawings | gfx.DirtyMeasure | gfx.DirtyHover | gfx.DirtyOverlayUI
	return res
}

// OnBlur handles window focus loss or App lifecycle inactivation (Alt+Tab),
// clearing held modifiers, hover, magnet snap, and rolling back active drags.
func (c *Controller) OnBlur() EventResult {
	var res EventResult
	if c.gesture != GestureNone {
		c.rollbackGestureInto(&res)
		c.gesture = GestureNone
	}
	c.pointerDown = false
	c.shiftHeld = false
	c.ctrlHeld = false
	c.suppressClick = false
	if c.hover.Kind != HitNone {
		c.hover = HitResult{}
		res.Dirty |= gfx.DirtyHover
	}
	if c.magnetSnap != nil {
		c.magnetSnap = nil
		res.Dirty |= gfx.DirtyOverlayUI
	}
	return res
}

func (c *Controller) rollbackGestureInto(res *EventResult) {
	switch c.gesture {
	case GestureViewportPan:
		res.PanFinished = true
	case GestureAxisDrag:
		if c.dragAxisMoved {
			key := c.dragAxisKey
			if c.dragAxisHadManual {
				res.SetManualScale = &ManualScaleAction{Key: key, Bounds: c.dragAxisOrigManual}
			} else {
				res.ResetManualScale = &key
			}
			res.Dirty |= gfx.DirtyScale
		}
		c.dragAxisMoved = false
	case GestureOverlayDrag:
		if c.dragStartOv.ID != "" {
			c.store.PreviewReplace(c.dragStartOv)
			res.Dirty |= gfx.DirtyDrawings
		}
		c.dragStartOv = Overlay{}
	case GestureBoxZoomDrag:
		c.boxZoom = BoxZoomState{}
		res.Dirty |= gfx.DirtyOverlayUI
	case GestureDividerDrag:
		c.dividerGuideY = 0
		res.Dirty |= gfx.DirtyOverlayUI
	case GestureMeasureDrag:
		c.measure = MeasureState{}
		res.Dirty |= gfx.DirtyMeasure
	case GestureNone, GestureConsumed:
	}
	if c.magnetSnap != nil {
		c.magnetSnap = nil
		res.Dirty |= gfx.DirtyOverlayUI
	}
}

func (c *Controller) frameFor(ctx FrameContext, paneID scene.PaneID, axisID scene.AxisID) (OverlayFrame, bool) {
	pane, ok := ctx.Layout.PaneByID(paneID)
	if !ok {
		return OverlayFrame{}, false
	}
	if axisID == "" {
		axisID = scene.DefaultAxis
	}
	var ax scene.AxisLayout
	foundAx := false
	for _, a := range pane.Axes {
		if a.Spec.ID == axisID {
			ax = a
			foundAx = true
			break
		}
	}
	if !foundAx && len(pane.Axes) > 0 {
		ax = pane.Axes[0]
		foundAx = true
	}
	if !foundAx {
		return OverlayFrame{}, false
	}
	scale, ok := ctx.Scales[scene.AxisKey{Pane: pane.ID, Axis: ax.Spec.ID}]
	if !ok {
		return OverlayFrame{}, false
	}
	return OverlayFrame{
		Layout:    ctx.Layout,
		Pane:      pane,
		Axis:      ax,
		Scale:     scale,
		Primary:   ctx.Primary,
		Pixel:     ctx.Pixel,
		Measurer:  ctx.Measurer,
		Precision: ctx.Precision,
		Magnet:    c.effectiveMagnet(),
		Accent:    ctx.Accent,
		TextColor: ctx.TextColor,
		BGColor:   ctx.BGColor,
		GridColor: ctx.GridColor,
	}, true
}

func (c *Controller) effectiveMagnet() MagnetMode {
	if c.ctrlHeld {
		if c.magnet == MagnetOff {
			return MagnetWeak
		}
		return MagnetOff
	}
	return c.magnet
}

// HitTest resolves the top-most target at pt in strict priority order:
// Axis > PaneDivider > OverlayHandle > OverlayBody > PlotArea.
// Skips raw [minTS, maxTS] pre-filtering for overlays with UnboundedTime or future OffsetBars > 0.
func (c *Controller) HitTest(ctx FrameContext, pt gfx.Point) HitResult {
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
	vis := g.Time.Visible()
	var minTS, maxTS int64
	hasVisTS := ctx.Primary != nil && vis.From < vis.To
	if hasVisTS {
		minTS = ctx.Primary.Timestamp(vis.From)
		maxTS = ctx.Primary.Timestamp(vis.To - 1)
	}

	var bodyHit HitResult
	for i := len(c.store.items) - 1; i >= 0; i-- {
		ov := c.store.items[i]
		if ov.Hidden {
			continue
		}
		spec, ok := c.reg.Get(ov.Kind)
		if !ok {
			continue
		}
		// Skip raw timestamp pre-filter for unbounded-time overlays or any overlay
		// carrying a future whitespace anchor (OffsetBars > 0).
		if hasVisTS && !spec.UnboundedTime() && !ov.HasFutureAnchor() && len(ov.Points) > 0 {
			ovMin, ovMax := ov.Points[0].Timestamp, ov.Points[0].Timestamp
			for _, a := range ov.Points[1:] {
				ovMin = min(ovMin, a.Timestamp)
				ovMax = max(ovMax, a.Timestamp)
			}
			if ovMax < minTS || ovMin > maxTS {
				continue
			}
		}
		frame, ok := c.frameFor(ctx, ov.Pane, ov.Axis)
		if !ok {
			continue
		}
		if pt.Y < frame.Pane.Top-handleHitRadius || pt.Y > frame.Pane.Bottom+handleHitRadius {
			continue
		}
		handle, hit := spec.HitTest(ov, frame, pt)
		if !hit {
			continue
		}
		if ov.Locked {
			// Locked overlay stops penetration to overlays underneath.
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

// OnMouseDown handles primary pointer press and initiates the appropriate orthogonal gesture.
func (c *Controller) OnMouseDown(ctx FrameContext, pt gfx.Point, mods Modifiers) EventResult {
	var res EventResult
	c.pointerDown = true
	c.shiftHeld = mods.Shift
	c.ctrlHeld = mods.Ctrl || mods.Meta
	c.pressPt = pt
	c.lastPt = pt
	c.suppressClick = false

	hit := c.HitTest(ctx, pt)
	c.pressHit = hit

	switch hit.Kind {
	case HitAxis:
		key := scene.AxisKey{Pane: hit.Pane, Axis: hit.Axis}
		now := c.clock.Now()
		if key == c.lastAxisClickKey &&
			!c.lastAxisDragged &&
			now.Sub(c.lastAxisClickAt) <= axisDoubleClickDur &&
			math.Hypot(pt.X-c.lastAxisClickPt.X, pt.Y-c.lastAxisClickPt.Y) <= axisDoubleClickMaxPt {
			c.lastAxisClickAt = time.Time{}
			c.gesture = GestureConsumed
			res.ResetManualScale = &key
			res.Dirty |= gfx.DirtyScale
			return res
		}
		c.lastAxisClickAt = now
		c.lastAxisClickKey = key
		c.lastAxisClickPt = pt
		c.lastAxisDragged = false
		if pane, ok := ctx.Layout.PaneByID(hit.Pane); ok {
			if top, bot, ok := pane.AxisRect(hit.Axis); ok {
				if sc, ok := ctx.Scales[key]; ok {
					c.gesture = GestureAxisDrag
					c.dragAxisKey = key
					c.dragAxisScale = sc
					c.dragAxisTop = top
					c.dragAxisBottom = bot
					c.dragAxisMoved = false
					c.dragAxisHadManual = false
					c.dragAxisOrigManual = scene.Bounds{}
					for _, ax := range pane.Axes {
						if ax.Spec.ID == hit.Axis && ax.Spec.ManualScale != nil {
							c.dragAxisHadManual = true
							c.dragAxisOrigManual = *ax.Spec.ManualScale
							break
						}
					}
					return res
				}
			}
		}
		return res

	case HitPaneDivider:
		c.gesture = GestureDividerDrag
		c.dragDivUpper = hit.UpperPane
		c.dragDivLower = hit.LowerPane
		c.dragDivStartY = pt.Y
		c.dividerGuideY = pt.Y
		res.Dirty |= gfx.DirtyOverlayUI
		return res

	case HitOverlayHandle, HitOverlayBody, HitPlotArea:
		if c.tool == ToolBoxZoom || (c.tool == ToolIdle && mods.Shift) {
			c.gesture = GestureBoxZoomDrag
			c.boxZoom = BoxZoomState{Active: true, StartX: pt.X, CurX: pt.X}
			res.Dirty |= gfx.DirtyOverlayUI
			return res
		}
		if (hit.Kind == HitOverlayHandle || hit.Kind == HitOverlayBody) && c.tool == ToolIdle {
			if c.selectedID != hit.OverlayID {
				c.selectedID = hit.OverlayID
				res.Dirty |= gfx.DirtyDrawings
				res.MetaChanged = true
			}
			if !hit.Locked {
				if ov, ok := c.store.Get(hit.OverlayID); ok {
					c.dragStartOv = ov
					c.gesture = GestureOverlayDrag
				}
			}
			return res
		}
	case HitNone:
	}
	return res
}

// OnMouseMove updates active gesture, draft preview, hover target, and crosshair position.
func (c *Controller) OnMouseMove(ctx FrameContext, pt gfx.Point, buttonDown bool, mods Modifiers) EventResult {
	var res EventResult
	c.shiftHeld = mods.Shift
	c.ctrlHeld = mods.Ctrl || mods.Meta

	if c.gesture == GestureConsumed {
		return res
	}

	// Start viewport pan once pointer moves >= panActivationPt while button is down
	// (allowed even mid-draft during ToolDrawing or ToolMeasure so user can scroll to find point 2!).
	if buttonDown && c.gesture == GestureNone && c.pressHit.Kind == HitPlotArea {
		if math.Hypot(pt.X-c.pressPt.X, pt.Y-c.pressPt.Y) >= panActivationPt {
			c.gesture = GestureViewportPan
			c.suppressClick = true
			c.lastPt = c.pressPt
		}
	}

	switch c.gesture {
	case GestureViewportPan:
		dx := pt.X - c.lastPt.X
		c.lastPt = pt
		if ctx.Layout.Time.Space() > 0 && dx != 0 {
			res.PanDeltaBars = -dx / ctx.Layout.Time.Space()
		}
		return res

	case GestureAxisDrag:
		dy := pt.Y - c.pressPt.Y
		if math.Abs(dy) >= 2 {
			c.dragAxisMoved = true
			c.lastAxisDragged = true
		}
		factor := math.Exp(dy * 0.008)
		factor = min(8.0, max(0.125, factor))
		sc := c.dragAxisScale
		mid := (sc.Low + sc.High) / 2
		half := (sc.High - sc.Low) / 2 * factor
		switch {
		case c.dragAxisKey.Pane == scene.VolumePane && sc.Low == 0 && sc.High > 0:
			res.SetManualScale = &ManualScaleAction{
				Key:    c.dragAxisKey,
				Bounds: scene.Bounds{Low: 0, High: max(1e-6, sc.High*factor)},
			}
		case sc.IsLog() && sc.Low > 0:
			logMid := (math.Log10(sc.Low) + math.Log10(sc.High)) / 2
			logHalf := (math.Log10(sc.High) - math.Log10(sc.Low)) / 2 * factor
			res.SetManualScale = &ManualScaleAction{
				Key:    c.dragAxisKey,
				Bounds: scene.Bounds{Low: math.Pow(10, logMid-logHalf), High: math.Pow(10, logMid+logHalf)},
			}
		default:
			res.SetManualScale = &ManualScaleAction{
				Key:    c.dragAxisKey,
				Bounds: scene.Bounds{Low: mid - half, High: mid + half},
			}
		}
		res.Dirty |= gfx.DirtyScale
		return res

	case GestureDividerDrag:
		c.dividerGuideY = pt.Y
		res.Dirty |= gfx.DirtyOverlayUI
		return res

	case GestureBoxZoomDrag:
		c.boxZoom.CurX = pt.X
		res.Dirty |= gfx.DirtyOverlayUI
		return res

	case GestureOverlayDrag:
		spec, ok := c.reg.Get(c.dragStartOv.Kind)
		if !ok {
			return res
		}
		frame, ok := c.frameFor(ctx, c.dragStartOv.Pane, c.dragStartOv.Axis)
		if !ok {
			return res
		}
		curOv, ok := c.store.Get(c.dragStartOv.ID)
		if !ok {
			return res
		}
		handle := c.pressHit.Handle
		if c.pressHit.Kind != HitOverlayHandle {
			handle = -1
		}
		updated, snap := spec.ApplyDrag(curOv, frame, handle, c.dragStartOv, c.pressPt, pt)
		if updated.ID == c.dragStartOv.ID && updated.Kind == c.dragStartOv.Kind {
			if clean, err := ValidateOverlay(updated, c.reg, ctx.HasPaneAxis); err == nil {
				c.store.PreviewReplace(clean)
				res.Dirty |= gfx.DirtyDrawings
				if snap.Snapped {
					s := snap
					c.magnetSnap = &s
					res.Dirty |= gfx.DirtyOverlayUI
				} else if c.magnetSnap != nil {
					c.magnetSnap = nil
					res.Dirty |= gfx.DirtyOverlayUI
				}
			}
		}
		return res

	case GestureMeasureDrag, GestureNone, GestureConsumed:
	}

	// Idle / draft preview updates.
	c.lastPt = pt

	// Update crosshair when inside plot area over a real bar; hide on whitespace/axes/outside.
	cursorHit := false
	if pt.X >= ctx.Layout.PlotLeft && pt.X <= ctx.Layout.PlotRight() {
		if pane, ok := ctx.Layout.PaneAt(pt.Y); ok {
			if idx, ok := ctx.Layout.Time.Pick(pt.X - ctx.Layout.PlotLeft); ok {
				cursorHit = true
				res.CursorUpdated = true
				res.CursorX = pt.X
				res.CursorY = pt.Y
				res.CursorPane = pane.ID
				res.CursorIndex = idx
				res.Dirty |= gfx.DirtyCursor
			}
		}
	}
	if !cursorHit {
		res.CursorHidden = true
		res.Dirty |= gfx.DirtyCursor
	}

	// Live preview of active multi-point drawing draft.
	if c.tool == ToolDrawing && c.draft != nil {
		if frame, ok := c.frameFor(ctx, c.draft.Pane, c.draft.Axis); ok {
			snap := frame.SnapPoint(pt, false)
			if snap.Valid {
				if len(c.draft.Points) == c.draftStep {
					c.draft.Points = append(c.draft.Points, snap.Anchor)
				} else if len(c.draft.Points) > c.draftStep {
					c.draft.Points[c.draftStep] = snap.Anchor
				}
				res.Dirty |= gfx.DirtyDrawings
				if snap.Snapped {
					s := snap
					c.magnetSnap = &s
					res.Dirty |= gfx.DirtyOverlayUI
				} else if c.magnetSnap != nil {
					c.magnetSnap = nil
					res.Dirty |= gfx.DirtyOverlayUI
				}
			}
		}
	}

	// Live preview of unsettled measure ruler.
	if c.tool == ToolMeasure && c.measure.Visible && !c.measure.Settled {
		if frame, ok := c.frameFor(ctx, c.measure.Pane, c.measure.Axis); ok {
			snap := frame.SnapPoint(pt, false)
			if snap.Valid {
				c.measure.End = snap.Anchor
				res.Dirty |= gfx.DirtyMeasure
			}
		}
	}

	// Update idle hover target (isolated on DirtyHover).
	if c.tool == ToolIdle {
		nextHover := c.HitTest(ctx, pt)
		if nextHover.Kind == HitPlotArea {
			nextHover = HitResult{}
		}
		if nextHover != c.hover {
			c.hover = nextHover
			res.Dirty |= gfx.DirtyHover
		}
	}
	return res
}

// OnMouseUp finalizes an active drag or processes a clean click (placement/selection).
func (c *Controller) OnMouseUp(ctx FrameContext, pt gfx.Point, mods Modifiers) EventResult {
	var res EventResult
	c.pointerDown = false
	c.shiftHeld = mods.Shift
	c.ctrlHeld = mods.Ctrl || mods.Meta

	switch c.gesture {
	case GestureConsumed:
		c.gesture = GestureNone
		c.suppressClick = false
		return res

	case GestureViewportPan:
		c.gesture = GestureNone
		c.suppressClick = false
		res.PanFinished = true
		return res

	case GestureAxisDrag:
		c.gesture = GestureNone
		return res

	case GestureDividerDrag:
		deltaY := pt.Y - c.dragDivStartY
		c.gesture = GestureNone
		c.dividerGuideY = 0
		res.Dirty |= gfx.DirtyOverlayUI
		if math.Abs(deltaY) >= 2 {
			res.ResizePanes = &ResizePanesAction{
				Upper:  c.dragDivUpper,
				Lower:  c.dragDivLower,
				DeltaY: deltaY,
			}
			res.Dirty |= gfx.DirtyLayout
		}
		return res

	case GestureBoxZoomDrag:
		c.gesture = GestureNone
		x0 := min(c.boxZoom.StartX, pt.X) - ctx.Layout.PlotLeft
		x1 := max(c.boxZoom.StartX, pt.X) - ctx.Layout.PlotLeft
		c.boxZoom = BoxZoomState{}
		res.Dirty |= gfx.DirtyOverlayUI
		if x1-x0 >= 8 {
			i0, ok0 := ctx.Layout.Time.Pick(max(0, x0))
			i1, ok1 := ctx.Layout.Time.Pick(min(ctx.Layout.PlotWidth-0.01, x1))
			if ok0 && ok1 && i1 > i0 {
				rng := [2]int{i0, i1}
				res.FocusRange = &rng
				res.Dirty |= gfx.DirtyViewport
			}
		}
		c.tool = ToolIdle
		res.ToolChanged = true
		return res

	case GestureOverlayDrag:
		c.gesture = GestureNone
		if c.magnetSnap != nil {
			c.magnetSnap = nil
			res.Dirty |= gfx.DirtyOverlayUI
		}
		if cur, ok := c.store.Get(c.dragStartOv.ID); ok {
			if math.Hypot(pt.X-c.pressPt.X, pt.Y-c.pressPt.Y) >= 1 {
				if clean, err := ValidateOverlay(cur, c.reg, ctx.HasPaneAxis); err == nil {
					c.store.CommitDrag(c.dragStartOv, clean)
					res.MetaChanged = true
				} else {
					c.store.PreviewReplace(c.dragStartOv)
					res.Dirty |= gfx.DirtyDrawings
				}
			} else {
				// Below drag threshold: restore pre-drag snapshot so no silent mutation escapes undo.
				c.store.PreviewReplace(c.dragStartOv)
				res.Dirty |= gfx.DirtyDrawings
			}
		}
		c.dragStartOv = Overlay{}
		return res

	case GestureNone, GestureMeasureDrag:
	}

	if c.suppressClick {
		c.suppressClick = false
		return res
	}

	// Clean click handling.
	return c.handleClick(ctx, pt)
}

func (c *Controller) handleClick(ctx FrameContext, pt gfx.Point) EventResult {
	var res EventResult
	hit := c.HitTest(ctx, pt)

	switch c.tool {
	case ToolDrawing:
		if hit.Kind != HitPlotArea && hit.Kind != HitOverlayBody && hit.Kind != HitOverlayHandle {
			return res
		}
		spec, ok := c.reg.Get(c.drawingKind)
		if !ok {
			return res
		}
		paneID := hit.Pane
		axisID := hit.Axis
		if c.draft != nil {
			paneID = c.draft.Pane
			axisID = c.draft.Axis
		}
		frame, ok := c.frameFor(ctx, paneID, axisID)
		if !ok {
			return res
		}
		snap := frame.SnapPoint(pt, false)
		if !snap.Valid {
			return res
		}
		if c.draft == nil {
			var id string
			for {
				c.nextID++
				id = fmt.Sprintf("ov-%d", c.nextID)
				if _, exists := c.store.Get(id); !exists {
					break
				}
			}
			c.draft = &Overlay{
				ID:     id,
				Kind:   c.drawingKind,
				Pane:   paneID,
				Axis:   axisID,
				Points: []scene.Anchor{snap.Anchor},
			}
			c.draftStep = 1
		} else {
			if len(c.draft.Points) == c.draftStep {
				c.draft.Points = append(c.draft.Points, snap.Anchor)
			} else {
				c.draft.Points[c.draftStep] = snap.Anchor
			}
			c.draftStep++
		}
		if c.draftStep >= spec.MaxPoints() {
			ov := c.draft.Clone()
			c.draft = nil
			c.draftStep = 0
			c.magnetSnap = nil
			if err := c.store.Add(ov, c.reg, ctx.HasPaneAxis); err == nil {
				c.selectedID = ov.ID
				res.MetaChanged = true
			}
			c.tool = ToolIdle
			c.drawingKind = ""
			res.ToolChanged = true
			res.Dirty |= gfx.DirtyDrawings | gfx.DirtyOverlayUI
			return res
		}
		res.Dirty |= gfx.DirtyDrawings
		return res

	case ToolMeasure:
		if hit.Kind != HitPlotArea && hit.Kind != HitOverlayBody && hit.Kind != HitOverlayHandle {
			return res
		}
		paneID, axisID := hit.Pane, hit.Axis
		if c.measure.Visible && !c.measure.Settled {
			paneID, axisID = c.measure.Pane, c.measure.Axis
		}
		frame, ok := c.frameFor(ctx, paneID, axisID)
		if !ok {
			return res
		}
		snap := frame.SnapPoint(pt, false)
		if !snap.Valid {
			return res
		}
		if !c.measure.Visible || c.measure.Settled {
			c.measure = MeasureState{
				Visible: true,
				Settled: false,
				Pane:    paneID,
				Axis:    axisID,
				Start:   snap.Anchor,
				End:     snap.Anchor,
			}
		} else {
			c.measure.End = snap.Anchor
			c.measure.Settled = true
			c.tool = ToolIdle
			res.ToolChanged = true
		}
		res.Dirty |= gfx.DirtyMeasure
		return res

	case ToolIdle:
		if hit.Kind == HitPlotArea && c.selectedID != "" {
			c.selectedID = ""
			res.Dirty |= gfx.DirtyDrawings
			res.MetaChanged = true
		}
	case ToolBoxZoom:
	}
	return res
}

// OnMouseLeave clears idle hover and hides crosshair when not mid-gesture.
func (c *Controller) OnMouseLeave() EventResult {
	var res EventResult
	if c.hover.Kind != HitNone {
		c.hover = HitResult{}
		res.Dirty |= gfx.DirtyHover
	}
	if c.gesture == GestureNone {
		res.CursorHidden = true
		res.Dirty |= gfx.DirtyCursor
	}
	return res
}

// OnWheel handles wheel zoom and horizontal trackpad pan with Clock-based 200ms history debounce.
func (c *Controller) OnWheel(ctx FrameContext, pt gfx.Point, deltaX, deltaY, sensitivity float64, mods Modifiers) EventResult {
	var res EventResult
	if ctx.Layout.PlotWidth <= 0 || ctx.Layout.Time.Space() <= 0 {
		return res
	}
	if sensitivity <= 0 {
		sensitivity = 1.0
	}
	// Horizontal scroll or Shift+wheel pans the viewport cleanly without leaving a dangling PanSlab.
	if math.Abs(deltaX) > math.Abs(deltaY) || (mods.Shift && deltaY != 0) {
		panDelta := deltaX
		if panDelta == 0 {
			panDelta = deltaY
		}
		res.WheelPanDeltaBars = panDelta / max(4.0, ctx.Layout.Time.Space())
		if res.WheelPanDeltaBars < 0 {
			vis := ctx.Layout.Time.Visible()
			if vis.From <= 10 {
				now := c.clock.Now()
				if now.Sub(c.lastWheelHistAt) >= wheelHistoryDebDur {
					c.lastWheelHistAt = now
					res.RequestHistory = true
				}
			}
		}
		return res
	}
	if deltaY == 0 {
		return res
	}
	// Negative deltaY zooms in (larger bar space); positive zooms out.
	factor := math.Exp(-deltaY * 0.0012 * sensitivity)
	res.ZoomSpace = ctx.Layout.Time.Space() * factor
	res.ZoomX = max(0, min(ctx.Layout.PlotWidth, pt.X-ctx.Layout.PlotLeft))
	res.Dirty |= gfx.DirtyViewport
	return res
}

// OnPinch handles trackpad/touch pinch zoom anchored at pt without closure state.
func (c *Controller) OnPinch(ctx FrameContext, pt gfx.Point, scaleFactor float64) EventResult {
	var res EventResult
	if ctx.Layout.PlotWidth <= 0 || ctx.Layout.Time.Space() <= 0 || !data.Finite(scaleFactor) || scaleFactor <= 0 {
		return res
	}
	res.ZoomSpace = ctx.Layout.Time.Space() * scaleFactor
	res.ZoomX = max(0, min(ctx.Layout.PlotWidth, pt.X-ctx.Layout.PlotLeft))
	res.Dirty |= gfx.DirtyViewport
	return res
}

// OnKeyDown handles Escape, Delete/Backspace, Undo/Redo, Home, and Arrow navigation.
func (c *Controller) OnKeyDown(key string, mods Modifiers) EventResult {
	var res EventResult
	c.shiftHeld = mods.Shift
	c.ctrlHeld = mods.Ctrl || mods.Meta

	switch strings.ToLower(key) {
	case "escape", "esc":
		if c.gesture != GestureNone && c.gesture != GestureConsumed {
			c.rollbackGestureInto(&res)
			c.gesture = GestureConsumed
			c.suppressClick = true
			if c.tool == ToolBoxZoom {
				c.tool = ToolIdle
				res.ToolChanged = true
			}
			return res
		}
		if c.draft != nil {
			c.draft = nil
			c.draftStep = 0
			res.Dirty |= gfx.DirtyDrawings
		}
		if c.measure.Visible {
			c.measure = MeasureState{}
			res.Dirty |= gfx.DirtyMeasure
		}
		if c.tool != ToolIdle {
			c.tool = ToolIdle
			c.drawingKind = ""
			res.ToolChanged = true
		}
		if c.selectedID != "" {
			c.selectedID = ""
			res.Dirty |= gfx.DirtyDrawings
			res.MetaChanged = true
		}
		return res

	case "delete", "backspace":
		if c.selectedID != "" {
			if ov, ok := c.store.Get(c.selectedID); ok && !ov.Locked {
				if c.store.Remove(c.selectedID) {
					c.selectedID = ""
					res.Dirty |= gfx.DirtyDrawings
					res.MetaChanged = true
				}
			}
		}
		return res

	case "home":
		res.ScrollToLatest = true
		return res

	case "arrowleft", "left":
		res.WheelPanDeltaBars = -5
		return res

	case "arrowright", "right":
		res.WheelPanDeltaBars = 5
		return res

	case "z":
		if mods.Ctrl || mods.Meta {
			if mods.Shift {
				if c.store.Redo() {
					c.SyncSelection()
					res.Dirty |= gfx.DirtyDrawings
					res.MetaChanged = true
				}
			} else if c.store.Undo() {
				c.SyncSelection()
				res.Dirty |= gfx.DirtyDrawings
				res.MetaChanged = true
			}
		}
		return res

	case "y":
		if mods.Ctrl || mods.Meta {
			if c.store.Redo() {
				c.SyncSelection()
				res.Dirty |= gfx.DirtyDrawings
				res.MetaChanged = true
			}
		}
		return res
	}
	return res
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

// PaintHoveredOverlay draws the currently hovered overlay's highlight & handles
// onto the transient -interact layer without re-recording -plot or -drawings.
func (c *Controller) PaintHoveredOverlay(p gfx.Painter, ctx FrameContext) {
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
	p.Save()
	p.ClipRect(gfx.Rect{X: ctx.Layout.PlotLeft, Y: frame.Pane.Top, W: ctx.Layout.PlotWidth, H: frame.Pane.Bottom - frame.Pane.Top})
	spec.Paint(p, ov, frame, true, true, false)
	p.Restore()
}

// PaintAll paints persistent overlays and any active draft overlay using one ClipRect per pane.
func (c *Controller) PaintAll(p gfx.Painter, ctx FrameContext, offsetX float64, forExport bool) {
	g := ctx.Layout
	for _, pane := range g.Panes {
		if pane.Bottom <= pane.Top {
			continue
		}
		p.Save()
		p.ClipRect(gfx.Rect{X: g.PlotLeft - offsetX, Y: pane.Top, W: g.PlotWidth, H: pane.Bottom - pane.Top})
		for _, ov := range c.store.items {
			if ov.Hidden || ov.Pane != pane.ID {
				continue
			}
			spec, ok := c.reg.Get(ov.Kind)
			if !ok {
				continue
			}
			frame, ok := c.frameFor(ctx, ov.Pane, ov.Axis)
			if !ok {
				continue
			}
			frame.OffsetX = offsetX
			selected := !forExport && ov.ID == c.selectedID
			hovered := !forExport && (c.hover.Kind == HitOverlayBody || c.hover.Kind == HitOverlayHandle) && c.hover.OverlayID == ov.ID
			spec.Paint(p, ov, frame, selected, hovered, false)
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
