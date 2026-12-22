package klinechart

import (
	"math"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
)

type boxZoomFrame struct {
	shown           bool
	left, top, w, h float64
}

type boxZoomDragState struct {
	startX, curX float64
	top, bottom  float64
	active       bool
}

// BeginBoxZoom arms one-shot box zoom selection on the next drag gesture.
func (c *Chart) BeginBoxZoom() {
	c.CancelMeasure()
	if c.drawing.tool != "" || c.drawing.start != nil || c.drawing.draft != nil {
		c.drawing.tool, c.drawing.start, c.drawing.draft = "", nil, nil
		c.drawing.touch()
	}
	c.boxZoomArmed = true
	c.boxZoomActive.Set(true)
}

// CancelBoxZoom disarms box zoom and cancels any in-progress selection box.
func (c *Chart) CancelBoxZoom() bool {
	if !c.boxZoomArmed && c.boxZoomDrag == nil {
		return false
	}
	c.boxZoomArmed = false
	c.boxZoomDrag = nil
	c.boxZoomOverlay.Set(boxZoomFrame{})
	c.boxZoomActive.Set(false)
	return true
}

// BoxZoomActive reports whether box zoom mode is armed or currently dragging.
func (c *Chart) BoxZoomActive() bool {
	return c.boxZoomActive.Get()
}

func isShiftKey(key string) bool {
	return strings.HasPrefix(strings.ToLower(key), "shift")
}

func (c *Chart) prepareBoxZoom(p PlotPoint) bool {
	c.boxZoomDrag = nil
	if !c.boxZoomArmed && !c.shiftHeld {
		return false
	}
	g := c.geometry(c.bounds)
	if g.Width <= 0 || p.X < 0 || p.X >= g.Width || p.Y < g.Top() || p.Y > g.Bottom() {
		return false
	}
	c.boxZoomDrag = &boxZoomDragState{
		startX: p.X,
		curX:   p.X,
		top:    g.Top(),
		bottom: g.Bottom(),
	}
	return true
}

func (c *Chart) dragBoxZoom(e core.PanEvent) bool {
	p := plotPoint(e.Position)
	if e.Phase == core.GestureBegan && c.boxZoomDrag == nil && (c.boxZoomArmed || c.shiftHeld) {
		c.prepareBoxZoom(PlotPoint{p.X - float64(e.Translation.X), p.Y - float64(e.Translation.Y)})
	}
	d := c.boxZoomDrag
	if d == nil {
		return false
	}
	g := c.geometry(c.bounds)
	switch e.Phase {
	case core.GestureBegan:
		d.active = true
		c.boxZoomActive.Set(true)
	case core.GestureCancelled:
		c.CancelBoxZoom()
		return true
	case core.GestureEnded:
		leftX := min(d.startX, min(g.Width, max(0, p.X)))
		rightX := max(d.startX, min(g.Width, max(0, p.X)))
		c.boxZoomDrag = nil
		c.boxZoomArmed = false
		c.boxZoomOverlay.Set(boxZoomFrame{})
		c.boxZoomActive.Set(false)
		if rightX-leftX >= 12 && g.Width > 0 && c.data.Len() > 1 {
			from := max(0, int(math.Floor(g.Time.U(leftX))))
			to := min(c.data.Len()-1, int(math.Floor(g.Time.U(rightX))))
			if to-from+1 >= 2 && c.window.FocusRange(from, to) {
				c.invalidate()
				c.broadcastTimeRange()
			}
		}
		return true
	}
	if !d.active {
		return false
	}
	d.curX = min(g.Width, max(0, p.X))
	leftX := min(d.startX, d.curX)
	rightX := max(d.startX, d.curX)
	c.boxZoomOverlay.Set(boxZoomFrame{
		shown: true,
		left:  leftX,
		top:   d.top,
		w:     max(1, rightX-leftX),
		h:     max(0, d.bottom-d.top),
	})
	return true
}
