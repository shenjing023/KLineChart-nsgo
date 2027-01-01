package interact

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
	"github.com/shenjing023/KLineChart-nsgo/model"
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
type ToolMode = model.ToolMode

const (
	// ToolIdle browses, hovers, selects, and drags overlays or viewport.
	ToolIdle = model.ToolIdle
	// ToolDrawing places anchors for a registered OverlaySpec kind.
	ToolDrawing = model.ToolDrawing
	// ToolMeasure places a 2-anchor measurement ruler.
	ToolMeasure = model.ToolMeasure
	// ToolBoxZoom drags a horizontal zoom selection box.
	ToolBoxZoom = model.ToolBoxZoom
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
	BarClick          bool // confirmed idle press/release on the same real bar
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

// dragSession holds transient state for whichever single gesture is currently active.
type dragSession struct {
	startOv        Overlay
	overlayMoved   bool
	axisKey        scene.AxisKey
	axisScale      scene.PriceScale
	axisPinZero    bool
	axisHadManual  bool
	axisOrigManual scene.Bounds
	axisMoved      bool
	divUpper       scene.PaneID
	divLower       scene.PaneID
	divStartY      float64
	dividerGuideY  float64
}

// Controller owns orthogonal interaction state (ToolMode x DraftStep x GestureKind),
// overlay store, hit testing, measure ruler, box zoom, and Clock-based debouncers.
type Controller struct {
	reg      *Registry
	store    *OverlayStore
	clock    Clock
	hitCache overlayHitCache
	segBatch []gfx.Segment

	tool        ToolMode
	drawingKind string
	draft       *Overlay
	draftStep   int
	nextID      uint64

	gesture       GestureKind
	pointerDown   bool
	suppressClick bool
	cursorVisible bool
	pressPt       gfx.Point
	lastPt        gfx.Point
	pressHit      HitResult
	pressBarTS    int64
	pressBarValid bool
	drag          dragSession

	selectedID    string
	hover         HitResult
	hoverStoreRev uint64
	measure       MeasureState
	boxZoom       BoxZoomState
	magnet        MagnetMode
	magnetSnap    *SnapResult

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
func (c *Controller) DividerGuideY() float64 { return c.drag.dividerGuideY }

// MagnetMode returns the active OHLC magnet mode.
func (c *Controller) MagnetMode() MagnetMode { return c.magnet }

// SetMagnetMode configures the OHLC magnet mode.
func (c *Controller) SetMagnetMode(m MagnetMode) { c.magnet = m }

// MagnetSnap returns the latest active magnet snap highlight, if any.
func (c *Controller) MagnetSnap() *SnapResult { return c.magnetSnap }

// ShiftHeld reports whether Shift is tracked as held.
func (c *Controller) ShiftHeld() bool { return c.shiftHeld }

// CtrlHeld reports whether Ctrl/Meta is tracked as held.
func (c *Controller) CtrlHeld() bool { return c.ctrlHeld }

// ActiveDrawingKind returns the armed drawing kind when ToolMode == ToolDrawing.
func (c *Controller) ActiveDrawingKind() string {
	if c.tool != ToolDrawing {
		return ""
	}
	return c.drawingKind
}

// Draft returns a copy of the in-progress draft overlay, if any.
func (c *Controller) Draft() (Overlay, bool) {
	if c.draft == nil {
		return Overlay{}, false
	}
	return c.draft.Clone(), true
}

func (c *Controller) setMods(mods Modifiers) {
	c.shiftHeld = mods.Shift
	c.ctrlHeld = mods.Ctrl || mods.Meta
}

func (c *Controller) setMagnetSnap(snap SnapResult, res *EventResult) {
	if snap.Snapped {
		s := snap
		c.magnetSnap = &s
		res.Dirty |= gfx.DirtyOverlayUI
	} else if c.magnetSnap != nil {
		c.magnetSnap = nil
		res.Dirty |= gfx.DirtyOverlayUI
	}
}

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
	switch mode {
	case ToolIdle, ToolDrawing, ToolMeasure, ToolBoxZoom:
	default:
		return res
	}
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
	if changed && c.pointerDown && c.gesture == GestureNone {
		c.gesture = GestureConsumed
		c.suppressClick = true
	}
	if mode != ToolIdle || c.gesture != GestureNone {
		res.Dirty |= c.ClearHover()
	}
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

// RestoreOverlays atomically validates doc before mutating any state. On valid input,
// any in-flight overlay drag is first rolled back to its clean pre-drag state so the
// undo snapshot never captures a mid-drag preview frame, then doc replaces live overlays
// as one undoable step.
func (c *Controller) RestoreOverlays(
	doc OverlayDocument,
	expectedSymbol string,
	hasPaneAxis func(scene.PaneID, scene.AxisID) bool,
) (EventResult, error) {
	validated, err := c.store.validateRestore(doc, expectedSymbol, c.reg, hasPaneAxis)
	if err != nil {
		return EventResult{}, err
	}
	var res EventResult
	if c.gesture == GestureOverlayDrag {
		if c.drag.startOv.ID != "" {
			c.store.PreviewReplace(c.drag.startOv)
		}
		c.drag = dragSession{}
		c.gesture = GestureConsumed
		c.suppressClick = true
	}
	c.store.commitRestore(validated)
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
	return res, nil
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
	c.cursorVisible = false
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

// clearPress discards the matched-down state, so an unrelated or late
// MouseUp cannot be interpreted as a fresh click.
func (c *Controller) clearPress() {
	c.pointerDown = false
	c.pressHit = HitResult{}
	c.pressPt = gfx.Point{}
	c.suppressClick = false
}

// OnBlur handles window focus loss or App lifecycle inactivation (Alt+Tab),
// clearing held modifiers, hover, magnet snap, and rolling back active drags.
func (c *Controller) OnBlur() EventResult {
	var res EventResult
	if c.gesture != GestureNone {
		c.rollbackGestureInto(&res)
		c.gesture = GestureNone
	}
	c.clearPress()
	c.lastAxisClickAt = time.Time{}
	c.cursorVisible = false
	c.shiftHeld = false
	c.ctrlHeld = false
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
		if c.drag.axisMoved {
			key := c.drag.axisKey
			if c.drag.axisHadManual {
				res.SetManualScale = &ManualScaleAction{Key: key, Bounds: c.drag.axisOrigManual}
			} else {
				res.ResetManualScale = &key
			}
			res.Dirty |= gfx.DirtyScale
		}
	case GestureOverlayDrag:
		if c.drag.startOv.ID != "" && c.drag.overlayMoved {
			c.store.PreviewReplace(c.drag.startOv)
			res.Dirty |= gfx.DirtyDrawings
		}
	case GestureBoxZoomDrag:
		c.boxZoom = BoxZoomState{}
		res.Dirty |= gfx.DirtyOverlayUI
	case GestureDividerDrag:
		res.Dirty |= gfx.DirtyOverlayUI
	case GestureNone, GestureConsumed:
	}
	c.drag = dragSession{}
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
	explicit := axisID != ""
	if !explicit {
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
	if !foundAx && !explicit && len(pane.Axes) > 0 {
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

// OnMouseDown handles primary pointer press and initiates the appropriate orthogonal gesture.
func (c *Controller) OnMouseDown(ctx FrameContext, pt gfx.Point, mods Modifiers) EventResult {
	var res EventResult
	res.Dirty |= c.ClearHover()
	// A new physical press supersedes an interrupted session whose release
	// may have been delivered outside this chart.
	if c.gesture != GestureNone {
		c.rollbackGestureInto(&res)
		c.gesture = GestureNone
		c.lastAxisClickAt = time.Time{}
	}
	c.clearPress()
	c.pointerDown = true
	c.setMods(mods)
	c.pressPt = pt
	c.lastPt = pt
	c.suppressClick = false

	hit := c.HitTest(ctx, pt)
	c.pressHit = hit
	c.pressBarValid = false
	if hit.Kind == HitPlotArea && c.tool == ToolIdle && ctx.Primary != nil {
		if i, ok := ctx.Layout.Time.Pick(pt.X - ctx.Layout.PlotLeft); ok && i < ctx.Primary.Len() {
			c.pressBarTS, c.pressBarValid = ctx.Primary.Timestamp(i), true
		}
	}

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
			if sc, ok := ctx.Scales[key]; ok {
				sess := dragSession{axisKey: key, axisScale: sc}
				for _, ax := range pane.Axes {
					if ax.Spec.ID == hit.Axis {
						sess.axisPinZero = ax.Spec.PinZero
						if ax.Spec.ManualScale != nil {
							sess.axisHadManual = true
							sess.axisOrigManual = *ax.Spec.ManualScale
						}
						break
					}
				}
				c.drag = sess
				c.gesture = GestureAxisDrag
			}
		}
		return res

	case HitPaneDivider:
		c.gesture = GestureDividerDrag
		c.drag = dragSession{
			divUpper:      hit.UpperPane,
			divLower:      hit.LowerPane,
			divStartY:     pt.Y,
			dividerGuideY: pt.Y,
		}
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
					c.drag = dragSession{startOv: ov}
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
	c.setMods(mods)

	if c.gesture == GestureConsumed {
		if !buttonDown {
			c.gesture = GestureNone
			c.clearPress()
		}
		return res
	}
	if c.pointerDown && !buttonDown {
		c.rollbackGestureInto(&res)
		c.gesture = GestureNone
		c.clearPress()
		c.lastAxisClickAt = time.Time{}
		return res
	}

	// Start viewport pan once pointer moves >= panActivationPt while button is down
	// (allowed even mid-draft during ToolDrawing or ToolMeasure so user can scroll to find point 2).
	draftPan := (c.tool == ToolDrawing || c.tool == ToolMeasure) && (c.pressHit.Kind == HitOverlayBody || c.pressHit.Kind == HitOverlayHandle)
	if c.pointerDown && buttonDown && c.gesture == GestureNone && (c.pressHit.Kind == HitPlotArea || draftPan) {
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
		if pt.X >= ctx.Layout.PlotLeft && pt.X <= ctx.Layout.PlotRight() {
			if pane, ok := ctx.Layout.PaneAt(pt.Y); ok {
				c.cursorVisible = true
				res.CursorUpdated = true
				res.CursorX = pt.X
				res.CursorY = pt.Y
				res.CursorPane = pane.ID
				if idx, ok := ctx.Layout.Time.Pick(pt.X - ctx.Layout.PlotLeft); ok {
					res.CursorIndex = idx
				}
				res.Dirty |= gfx.DirtyCursor
			}
		} else if c.cursorVisible {
			c.cursorVisible = false
			res.CursorHidden = true
			res.Dirty |= gfx.DirtyCursor
		}
		return res

	case GestureAxisDrag:
		dy := pt.Y - c.pressPt.Y
		if math.Abs(dy) < 2 && !c.drag.axisMoved {
			return res
		}
		c.drag.axisMoved = true
		c.lastAxisDragged = true
		factor := min(8.0, max(0.125, math.Exp(dy*0.008)))
		sc := c.drag.axisScale
		mid := (sc.Low + sc.High) / 2
		half := (sc.High - sc.Low) / 2 * factor
		switch {
		case c.drag.axisPinZero && sc.Low == 0 && sc.High > 0:
			res.SetManualScale = &ManualScaleAction{
				Key:    c.drag.axisKey,
				Bounds: scene.Bounds{Low: 0, High: max(1e-6, sc.High*factor)},
			}
		case sc.IsLog() && sc.Low > 0:
			logMid := (math.Log10(sc.Low) + math.Log10(sc.High)) / 2
			logHalf := (math.Log10(sc.High) - math.Log10(sc.Low)) / 2 * factor
			res.SetManualScale = &ManualScaleAction{
				Key:    c.drag.axisKey,
				Bounds: scene.Bounds{Low: math.Pow(10, logMid-logHalf), High: math.Pow(10, logMid+logHalf)},
			}
		default:
			res.SetManualScale = &ManualScaleAction{
				Key:    c.drag.axisKey,
				Bounds: scene.Bounds{Low: mid - half, High: mid + half},
			}
		}
		res.Dirty |= gfx.DirtyScale
		return res

	case GestureDividerDrag:
		c.drag.dividerGuideY = pt.Y
		res.Dirty |= gfx.DirtyOverlayUI
		return res

	case GestureBoxZoomDrag:
		c.boxZoom.CurX = pt.X
		res.Dirty |= gfx.DirtyOverlayUI
		return res

	case GestureOverlayDrag:
		spec, ok := c.reg.Get(c.drag.startOv.Kind)
		if !ok {
			return res
		}
		frame, ok := c.frameFor(ctx, c.drag.startOv.Pane, c.drag.startOv.Axis)
		if !ok {
			return res
		}
		curOv, ok := c.store.Get(c.drag.startOv.ID)
		if !ok {
			return res
		}
		handle := c.pressHit.Handle
		if c.pressHit.Kind != HitOverlayHandle {
			handle = -1
		}
		updated, snap := spec.ApplyDrag(curOv, frame, handle, c.drag.startOv, c.pressPt, pt)
		clean, err := validateOverlayReplacement(updated, c.drag.startOv, c.reg, ctx.HasPaneAxis)
		if err != nil {
			// An invalid plugin result interrupts the entire drag. In
			// particular, release must not commit the last valid preview.
			c.rollbackGestureInto(&res)
			c.gesture = GestureConsumed
			c.suppressClick = true
			return res
		}
		c.drag.overlayMoved = true
		c.store.PreviewReplace(clean)
		res.Dirty |= gfx.DirtyDrawings
		c.setMagnetSnap(snap, &res)
		return res

	case GestureNone, GestureConsumed:
	}

	// Idle / draft preview updates.
	c.lastPt = pt

	// Update crosshair when inside plot area over a real bar; hide on whitespace/axes/outside.
	cursorHit := false
	if pt.X >= ctx.Layout.PlotLeft && pt.X <= ctx.Layout.PlotRight() {
		if pane, ok := ctx.Layout.PaneAt(pt.Y); ok {
			if idx, ok := ctx.Layout.Time.Pick(pt.X - ctx.Layout.PlotLeft); ok {
				cursorHit = true
				c.cursorVisible = true
				res.CursorUpdated = true
				res.CursorX = pt.X
				res.CursorY = pt.Y
				res.CursorPane = pane.ID
				res.CursorIndex = idx
				res.Dirty |= gfx.DirtyCursor
			}
		}
	}
	if !cursorHit && c.cursorVisible {
		c.cursorVisible = false
		res.CursorHidden = true
		res.Dirty |= gfx.DirtyCursor
	}

	// Live preview of active multi-point drawing draft.
	if c.tool == ToolDrawing && c.draft != nil {
		if frame, ok := c.frameFor(ctx, c.draft.Pane, c.draft.Axis); ok {
			if snap := frame.SnapPoint(pt); snap.Valid {
				if len(c.draft.Points) == c.draftStep {
					c.draft.Points = append(c.draft.Points, snap.Anchor)
				} else if len(c.draft.Points) > c.draftStep {
					c.draft.Points[c.draftStep] = snap.Anchor
				}
				res.Dirty |= gfx.DirtyDrawings
				c.setMagnetSnap(snap, &res)
			}
		}
	}

	// Live preview of unsettled measure ruler.
	if c.tool == ToolMeasure && c.measure.Visible && !c.measure.Settled {
		if frame, ok := c.frameFor(ctx, c.measure.Pane, c.measure.Axis); ok {
			if snap := frame.SnapPoint(pt); snap.Valid {
				c.measure.End = snap.Anchor
				res.Dirty |= gfx.DirtyMeasure
			}
		}
	}

	// Update idle hover target (isolated on DirtyHover). A matched press
	// must not remount stale hover before its gesture starts.
	if c.tool == ToolIdle && !c.pointerDown {
		nextHover := c.HitTest(ctx, pt)
		if nextHover.Kind == HitPlotArea {
			nextHover = HitResult{}
		}
		if nextHover != c.hover {
			c.hover = nextHover
			res.Dirty |= gfx.DirtyHover
		}
		c.hoverStoreRev = c.store.rev
	}
	return res
}

// OnMouseUp finalizes an active drag or processes a clean click (placement/selection).
func (c *Controller) OnMouseUp(ctx FrameContext, pt gfx.Point, mods Modifiers) EventResult {
	var res EventResult
	c.setMods(mods)
	if !c.pointerDown {
		if c.gesture == GestureConsumed {
			c.gesture = GestureNone
		}
		return res
	}
	defer c.clearPress()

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
		c.drag = dragSession{}
		return res

	case GestureDividerDrag:
		deltaY := pt.Y - c.drag.divStartY
		upper, lower := c.drag.divUpper, c.drag.divLower
		c.gesture = GestureNone
		c.drag = dragSession{}
		res.Dirty |= gfx.DirtyOverlayUI
		if math.Abs(deltaY) >= 2 {
			res.ResizePanes = &ResizePanesAction{Upper: upper, Lower: lower, DeltaY: deltaY}
			res.Dirty |= gfx.DirtyLayout
		}
		return res

	case GestureBoxZoomDrag:
		c.gesture = GestureNone
		x0 := max(0, min(c.boxZoom.StartX, pt.X)-ctx.Layout.PlotLeft)
		x1 := min(ctx.Layout.PlotWidth, max(c.boxZoom.StartX, pt.X)-ctx.Layout.PlotLeft)
		c.boxZoom = BoxZoomState{}
		res.Dirty |= gfx.DirtyOverlayUI
		if x1-x0 >= 8 {
			// Intersect the unclamped selected slots with real visible bars.
			// The plot's right edge is open, so pick immediately inside it.
			i0, ok0 := ctx.Layout.Time.PickUnclamped(x0)
			i1, ok1 := ctx.Layout.Time.PickUnclamped(min(math.Nextafter(ctx.Layout.PlotWidth, 0), x1))
			vis := ctx.Layout.Time.Visible()
			i0, i1 = max(i0, vis.From), min(i1, vis.To-1)
			if ok0 && ok1 && i1 > i0 {
				rng := [2]int{i0, i1}
				res.FocusRange = &rng
				res.Dirty |= gfx.DirtyViewport
			}
		}
		if c.tool != ToolIdle {
			c.tool = ToolIdle
			res.ToolChanged = true
		}
		return res

	case GestureOverlayDrag:
		c.gesture = GestureNone
		if c.magnetSnap != nil {
			c.magnetSnap = nil
			res.Dirty |= gfx.DirtyOverlayUI
		}
		startOv := c.drag.startOv
		moved := c.drag.overlayMoved
		c.drag = dragSession{}
		if moved {
			if cur, ok := c.store.Get(startOv.ID); ok {
				if math.Hypot(pt.X-c.pressPt.X, pt.Y-c.pressPt.Y) >= 1 {
					if clean, err := validateOverlayReplacement(cur, startOv, c.reg, ctx.HasPaneAxis); err == nil {
						c.store.CommitDrag(startOv, clean)
						res.MetaChanged = true
					} else {
						c.store.PreviewReplace(startOv)
						res.Dirty |= gfx.DirtyDrawings
					}
				} else {
					c.store.PreviewReplace(startOv)
					res.Dirty |= gfx.DirtyDrawings
				}
			}
		}
		return res

	case GestureNone:
	}

	if c.suppressClick || c.pressHit.Kind == HitNone {
		return res
	}

	return c.handleClick(ctx, pt)
}

func (c *Controller) resolveClickSnap(ctx FrameContext, hit HitResult, lockedPane scene.PaneID, lockedAxis scene.AxisID, pt gfx.Point) (scene.PaneID, scene.AxisID, SnapResult, bool) {
	if hit.Kind != HitPlotArea && hit.Kind != HitOverlayBody && hit.Kind != HitOverlayHandle {
		return "", "", SnapResult{}, false
	}
	paneID, axisID := hit.Pane, hit.Axis
	if lockedPane != "" {
		paneID, axisID = lockedPane, lockedAxis
	}
	frame, ok := c.frameFor(ctx, paneID, axisID)
	if !ok {
		return "", "", SnapResult{}, false
	}
	snap := frame.SnapPoint(pt)
	if !snap.Valid {
		return "", "", SnapResult{}, false
	}
	return paneID, axisID, snap, true
}

func (c *Controller) handleClick(ctx FrameContext, pt gfx.Point) EventResult {
	var res EventResult
	hit := c.HitTest(ctx, pt)

	switch c.tool {
	case ToolDrawing:
		spec, ok := c.reg.Get(c.drawingKind)
		if !ok {
			return res
		}
		var lp scene.PaneID
		var la scene.AxisID
		if c.draft != nil {
			lp, la = c.draft.Pane, c.draft.Axis
		}
		paneID, axisID, snap, ok := c.resolveClickSnap(ctx, hit, lp, la, pt)
		if !ok {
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
		var lp scene.PaneID
		var la scene.AxisID
		if c.measure.Visible && !c.measure.Settled {
			lp, la = c.measure.Pane, c.measure.Axis
		}
		paneID, axisID, snap, ok := c.resolveClickSnap(ctx, hit, lp, la, pt)
		if !ok {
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
		if c.pressBarValid && hit.Kind == HitPlotArea && hit.Pane == c.pressHit.Pane && ctx.Primary != nil && math.Hypot(pt.X-c.pressPt.X, pt.Y-c.pressPt.Y) < panActivationPt {
			if i, ok := ctx.Layout.Time.Pick(pt.X - ctx.Layout.PlotLeft); ok && i < ctx.Primary.Len() && ctx.Primary.Timestamp(i) == c.pressBarTS {
				c.cursorVisible = true
				res.BarClick, res.CursorUpdated = true, true
				res.CursorX, res.CursorY, res.CursorPane, res.CursorIndex = pt.X, pt.Y, hit.Pane, i
				res.Dirty |= gfx.DirtyCursor
			}
		}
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
	if c.gesture == GestureNone && c.cursorVisible {
		c.cursorVisible = false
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
	factor := math.Exp(deltaY * 0.0012 * sensitivity)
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
	c.setMods(mods)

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
		if c.pointerDown && c.gesture == GestureNone {
			c.gesture = GestureConsumed
			c.suppressClick = true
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
