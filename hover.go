package klinechart

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

type hoverKind uint8

const (
	hoverNone hoverKind = iota
	hoverDivider
	hoverDrawing
)

// hoverHit is a comparable hover target. Equal values keep the mounted hover
// canvas recording unchanged while the pointer moves inside one target.
type hoverHit struct {
	kind     hoverKind
	index    int
	handle   int
	dividerY float64
}

// hoverDividerY finds a pane divider gap without allocating the visible pane
// slice used by drag hit testing.
func (c *Chart) hoverDividerY(g chartcore.Geometry, p PlotPoint) (float64, bool) {
	if c.maximized != "" || g.Width <= 0 || p.X < 0 || p.X >= g.Width {
		return 0, false
	}
	have := false
	prevBottom := 0.0
	consider := func(top, bottom float64) (float64, bool) {
		if bottom <= top {
			return 0, false
		}
		if have && p.Y >= prevBottom-2 && p.Y <= top+2 {
			return (prevBottom + top) / 2, true
		}
		prevBottom, have = bottom, true
		return 0, false
	}
	if y, ok := consider(g.PriceTop, g.PriceBottom); ok {
		return y, true
	}
	if y, ok := consider(g.VolumeTop, g.VolumeBottom); ok {
		return y, true
	}
	for _, pane := range g.Extra {
		if y, ok := consider(pane.Top, pane.Bottom); ok {
			return y, true
		}
	}
	return 0, false
}

func (c *Chart) makeHover() hoverHit {
	cur := c.cursor.Get()
	if !cur.shown {
		return hoverHit{}
	}
	// Subscribe to every state change that can change the target or geometry.
	c.drawing.revision.Get()
	if c.pressing.Get() || c.boxZoomActive.Get() || c.measure.active.Get() || c.slide.Get() != nil {
		return hoverHit{}
	}
	if c.boxZoomArmed || c.measure.armed || c.drawing.tool != "" || c.drawing.drag != nil {
		return hoverHit{}
	}
	return c.computeHover(c.displayFrame(), PlotPoint{cur.x, cur.y})
}

func (c *Chart) computeHover(f coordinateFrame, p PlotPoint) hoverHit {
	if y, ok := c.hoverDividerY(f.geometry, p); ok {
		return hoverHit{kind: hoverDivider, dividerY: y}
	}
	if index, handle, locked, hit := c.hitDrawingInFrame(f, p); hit && !locked {
		return hoverHit{kind: hoverDrawing, index: index, handle: handle}
	}
	return hoverHit{}
}

func (c *Chart) drawHover(d *core.Drawing, _ core.Size) {
	h := c.hover.Get()
	if h.kind == hoverNone || c.slide.Get() != nil {
		return
	}
	c.plotRevision.Get()
	c.drawing.revision.Get()
	c.appearance.Get()
	f := c.displayFrame()
	ink := c.theme.Average[1]
	switch h.kind {
	case hoverDivider:
		d.SetStrokeColor(ink).SetLineWidth(1)
		line(d, 0, h.dividerY, f.geometry.Width, h.dividerY)
	case hoverDrawing:
		if h.index < 0 || h.index >= len(c.drawing.items) {
			return
		}
		item := c.drawing.items[h.index]
		if item.isHidden() {
			return
		}
		axis, scale, ok := f.axis(item.Start.Pane)
		if !ok || f.geometry.Width <= 0 || axis.Bottom <= axis.Top {
			return
		}
		clip(d, 0, axis.Top, f.geometry.Width, axis.Bottom-axis.Top)
		defer d.Restore()
		drawHandle := func(p PlotPoint) {
			if p.X < 0 || p.X >= f.geometry.Width || p.Y < axis.Top || p.Y >= axis.Bottom {
				return
			}
			d.SetFillColor(ink)
			fill(d, p.X-3, p.Y-3, 6, 6)
		}
		switch item.Kind {
		case TextAnnotation:
			anchor, ok := c.screenAt(f, item.Start)
			if !ok {
				return
			}
			bw, bh := 28.0, 20.0
			if box, cached := c.drawing.textBoxes[item.ID]; cached && box.w > 0 && box.h > 0 {
				bw, bh = box.w, box.h
			} else {
				bw = max(28.0, estimateTextWidth(c.textAnnotationLabel(item, scale))+20)
			}
			bx, by := anchor.X-bw/2, anchor.Y-bh/2
			// Outline only: the hover layer sits above drawings, so a fill
			// would hide the annotation text. Corner handles avoid the body.
			d.SetStrokeColor(ink).SetLineWidth(1.5)
			d.BeginPath()
			d.RoundRect(float32(bx), float32(by), float32(bw), float32(bh), float32(cornerRadius(bw, bh)))
			d.Stroke()
			for _, corner := range [4]PlotPoint{{bx, by}, {bx + bw, by}, {bx, by + bh}, {bx + bw, by + bh}} {
				drawHandle(corner)
			}
		case ParallelChannel:
			ch, ok := c.drawingChannel(f, item)
			if !ok {
				return
			}
			d.SetStrokeColor(ink).SetLineWidth(1.5)
			for _, edge := range [3]segment{{ch.a, ch.b}, {ch.c, ch.d}, {ch.m1, ch.m2}} {
				if piece, ok := trimSegment(edge, f.geometry.Width, axis.Top, axis.Bottom); ok {
					line(d, piece.a.X, piece.a.Y, piece.b.X, piece.b.Y)
				}
			}
			drawHandle(ch.a)
			drawHandle(ch.b)
			drawHandle(ch.third)
		default:
			seg, ok := c.drawingSegment(f, item)
			if !ok {
				return
			}
			d.SetStrokeColor(ink).SetLineWidth(1.5)
			drawingPieces(item.Kind, seg, f.geometry.Width, axis.Top, axis.Bottom, func(piece segment, _ int) {
				if clipped, ok := trimSegment(piece, f.geometry.Width, axis.Top, axis.Bottom); ok {
					line(d, clipped.a.X, clipped.a.Y, clipped.b.X, clipped.b.Y)
				}
			})
			switch {
			case item.Kind.twoPoints():
				drawHandle(seg.a)
				drawHandle(seg.b)
			default:
				drawHandle(seg.a)
			}
		}
	default:
		// hoverNone already returned above.
	}
}
