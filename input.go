package klinechart

import (
	"math"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// inputTool is the modal gesture tool derived from armed state holders.
type inputTool uint8

const (
	toolIdle inputTool = iota
	toolDrawing
	toolMeasure
	toolBoxZoom
)

// activeTool derives the armed modal tool from the existing state holders, so
// there is no second copy of the active tool that could drift out of sync.
// Temporary Shift box zoom, an active drawing drag, a finalized ruler and the
// drawing selection are not modal tools.
func (c *Chart) activeTool() inputTool {
	switch {
	case c.boxZoomArmed:
		return toolBoxZoom
	case c.measure.armed:
		return toolMeasure
	case c.drawing.tool != "":
		return toolDrawing
	default:
		return toolIdle
	}
}

// beginTool cancels the other modal tools and any drawing draft, then arms
// tool. Callers validate kind and text first so a rejected start keeps state.
func (c *Chart) beginTool(tool inputTool, kind DrawingKind, text string) {
	if tool != toolBoxZoom {
		c.CancelBoxZoom()
	}
	if tool != toolMeasure {
		c.CancelMeasure()
	}
	cleared := c.cancelDrawingEdit()
	switch tool {
	case toolBoxZoom:
		if cleared {
			c.drawing.touch()
		}
		c.boxZoomArmed = true
		c.boxZoomActive.Set(true)
	case toolMeasure:
		c.measure.historical = measureAggregate{}
		c.measure.armed = true
		c.measure.dragging = false
		c.measure.pendingStart = nil
		c.measure.start = nil
		c.measure.end = nil
		c.measure.active.Set(true)
		c.touchMeasure()
	case toolDrawing:
		c.drawing.selected = ""
		c.drawing.tool = kind
		c.drawing.pendingText = text
		c.drawing.touch()
	default:
		// toolIdle never arms a tool.
	}
}

// pressDown claims the pointer for the first matching handler: right axis,
// divider, box zoom, measure, then drawing. Pan activates once the pointer
// moves beyond the view's activation threshold.
func (c *Chart) pressDown(p PlotPoint) {
	if c.prepareAxisDrag(p) || c.prepareDividerDrag(p) || c.prepareBoxZoom(p) || c.prepareMeasureDrag(p) {
		return
	}
	c.prepareDrawingDrag(p)
}

type gestureOwner uint8

const (
	gestureNone gestureOwner = iota
	gestureAxis
	gestureDivider
	gestureBoxZoom
	gestureMeasure
	gestureDrawing
	gesturePan
)

// dragOwner resolves the first matching gesture handler: right axis, divider,
// box zoom, measure, then drawing. The caller routes later phases to the owner
// chosen at GestureBegan so a mid-gesture tool switch cannot turn into a pan.
func (c *Chart) dragOwner(e core.PanEvent) gestureOwner {
	switch {
	case c.dragAxis(e):
		return gestureAxis
	case c.dragDivider(e):
		return gestureDivider
	case c.dragBoxZoom(e):
		return gestureBoxZoom
	case c.dragMeasure(e):
		return gestureMeasure
	case c.dragDrawing(e):
		return gestureDrawing
	}
	return gestureNone
}

func (c *Chart) dragOwned(e core.PanEvent, owner gestureOwner) {
	switch owner {
	case gestureAxis:
		c.dragAxis(e)
	case gestureDivider:
		c.dragDivider(e)
	case gestureBoxZoom:
		c.dragBoxZoom(e)
	case gestureMeasure:
		c.dragMeasure(e)
	case gestureDrawing:
		c.dragDrawing(e)
	default:
		// gestureNone and gesturePan have no dedicated handler.
	}
}

// bindInput installs the pointer, gesture and keyboard callbacks on one mount.
// Pan accumulation, pinch anchoring, post-drag click suppression and pagination
// dedup live in this closure, so every mount starts with independent state.
func (c *Chart) bindInput(v *core.View) {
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
	var owner gestureOwner
	v.OnMouseMove = func(e core.MouseEvent) {
		if e.PressedButton == core.MouseButtonNone {
			point(e.Position)
			c.previewOverlay(plotPoint(e.Position))
		}
	}
	v.OnMouseLeave = func(core.MouseEvent) {
		c.shiftHeld = false
		c.ctrlHeld = false
		c.pressing.Set(false)
		c.clearMagnetSnap()
		hide()
	}
	v.OnPress = func(e core.PressEvent) {
		c.pressing.Set(false)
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
	}
	v.OnPressUp = func(core.PressEvent) {
		c.pressing.Set(false)
	}
	v.OnKeyDown = func(e core.KeyEvent) bool {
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
	}
	v.OnKeyUp = func(e core.KeyEvent) {
		if isShiftKey(e.Key) || !e.Modifiers.Shift {
			c.shiftHeld = false
		}
		if isControlKey(e.Key) || !e.Modifiers.Control {
			c.ctrlHeld = false
		}
	}
	v.OnPressDown = func(e core.PressEvent) {
		if !e.Keyboard {
			suppressPanPress = false
			owner = gestureNone
			c.pressing.Set(true)
			c.pressDown(plotPoint(e.Position))
		}
	}
	v.PanActivation = core.PanActivation{ActiveOffsetX: 6, ActiveOffsetY: 6}
	v.OnPan = func(e core.PanEvent) {
		c.scope.Batch(func() {
			if e.Phase == core.GestureBegan {
				panLast = 0
				requestedDuringPan = false
				// GTK can report drag-end before the click recognizer
				// sees the same release. Only a new down re-arms press.
				suppressPanPress = true
				owner = gestureNone
				hide()
			}
			if owner == gestureNone {
				owner = c.dragOwner(e)
				if owner == gestureNone {
					owner = gesturePan
				} else {
					if e.Phase == core.GestureEnded || e.Phase == core.GestureCancelled {
						owner = gestureNone
						c.pressing.Set(false)
					}
					return
				}
			} else if owner != gesturePan {
				c.dragOwned(e, owner)
				if e.Phase == core.GestureEnded || e.Phase == core.GestureCancelled {
					owner = gestureNone
					c.pressing.Set(false)
				}
				return
			}
			x := float64(e.Translation.X)
			if e.Phase == core.GestureCancelled {
				owner = gestureNone
				c.pressing.Set(false)
				c.finishPan()
				return
			}
			delta := (panLast - x) / c.window.Space()
			panLast = x
			if e.Phase == core.GestureEnded {
				owner = gestureNone
				c.pressing.Set(false)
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
	}
	v.OnPinch = func(e core.GestureEvent) {
		if e.Phase == core.GestureBegan || pinchSpace == 0 {
			pinchSpace = c.window.Space()
			hide()
		}
		if e.Phase == core.GestureChanged && e.Value > 0 {
			c.zoom(pinchSpace*float64(e.Value), float64(e.Position.X))
		}
	}
	v.OnWheel = func(e core.WheelEvent) {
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
	}
}
