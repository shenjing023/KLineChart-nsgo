package klinechart

import (
	"runtime"
	"strconv"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

func (c *Chart) readoutRequest(scope render.Scope, measurer gfx.TextMeasurer) render.FrameRequest {
	snap := c.frame.Snapshot()
	if snap.Layout == nil {
		return render.FrameRequest{}
	}
	return c.makeFrameRequest(scope, *snap.Layout, c.activeScales(snap), gfx.NewPixelAlign(c.pixelRatio(), 0), measurer, false)
}

func readoutStyle(r gfx.Rect) core.Style {
	return core.Style{
		Position: core.Absolute,
		Left:     core.Pt(0), Top: core.Pt(0),
		Width: core.Pt(core.Points(r.W)), Height: core.Pt(core.Points(r.H)),
		// Moving ink stays a compositor translation rather than changing
		// the view's layout frame on every tick or pointer movement.
		Transform: core.Transform{TranslateX: core.Points(r.X), TranslateY: core.Points(r.Y)},
	}
}

func (c *Chart) readoutCanvas(id string, region func() gfx.Rect, paint func(gfx.Painter)) core.Node {
	canvas := core.Canvas{
		TestID: id, ElementsHidden: true,
		Draw: func(d *core.Drawing, _ core.Size) {
			r := region()
			if r.Empty() {
				return
			}
			p := c.recordingPainter(d)
			if runtime.GOOS != "windows" {
				p.Translate(-r.X, -r.Y)
			}
			paint(p)
		},
	}
	if runtime.GOOS != "windows" {
		canvas.StyleFunc = func() core.Style { return readoutStyle(region()) }
		return canvas
	}
	// DirectWrite snaps glyphs when Direct2D records the command list. Keep
	// drawing coordinates unchanged and move only the clipping window.
	canvas.StyleFunc = func() core.Style {
		r := region()
		if r.Empty() {
			return readoutStyle(gfx.Rect{})
		}
		c.baseRev.Get() // A resize can leave the visible band unchanged.
		return readoutStyle(gfx.Rect{X: -r.X, Y: -r.Y, W: float64(c.bounds.Width), H: float64(c.bounds.Height)})
	}
	return core.View{PointerEvents: core.PointerEventsNone, StyleFunc: func() core.Style {
		s := readoutStyle(region())
		s.Overflow = core.Hidden
		return s
	}, Children: []core.Node{canvas}}
}

func (c *Chart) bandCanvas(sc *core.Scope, id string, rev *core.Signal[uint64], scope render.Scope, m gfx.TextMeasurer,
	bounds func(*render.FrameRequest) gfx.Rect) core.Node {
	region := core.NewMemo(sc, func() gfx.Rect {
		rev.Get()
		req := c.readoutRequest(scope, m)
		return render.RasterRegion(bounds(&req), req.Layout.Width, req.Layout.Height, req.Pixel.Ratio)
	})
	return c.readoutCanvas(id, region.Get, func(p gfx.Painter) {
		rev.Get()
		req := c.readoutRequest(scope, m)
		c.pipeline.Execute(p, scope, &req)
	})
}

func (c *Chart) legendCanvases(id string, abs core.Style, m gfx.TextMeasurer) core.Node {
	return core.Dynamic(func(_ *core.Scope) core.Node {
		if !c.legendsMount.Get() {
			return nil
		}
		return core.View{PointerEvents: core.PointerEventsNone, Style: abs, Children: []core.Node{
			core.Each(func() []scene.PaneID {
				c.baseRev.Get()
				snap := c.frame.Snapshot()
				if snap.Layout == nil {
					return nil
				}
				ids := make([]scene.PaneID, 0, len(snap.Layout.Panes))
				for _, pane := range snap.Layout.Panes {
					if !pane.HideLegend && pane.Bottom > pane.Top+14 {
						ids = append(ids, pane.ID)
					}
				}
				return ids
			}, func(id scene.PaneID) scene.PaneID { return id }, func(sc *core.Scope, pane func() scene.PaneID, _ func() int) core.Node {
				paneID := core.Untracked(sc, pane)
				layerID := id + "-chrome"
				if paneID != scene.PricePane {
					layerID += "-" + string(paneID)
				}
				type legendFrame struct {
					legend render.LegendPaint
					region gfx.Rect
				}
				frame := core.NewMemoFunc(sc, func() legendFrame {
					c.chromeRev.Get()
					req := c.readoutRequest(render.ScopeLegends, m)
					legend, ok := c.pipeline.PaneLegend(&req, paneID)
					if !ok {
						return legendFrame{}
					}
					return legendFrame{legend, render.RasterRegion(render.LegendRegion(&req, paneID, legend), req.Layout.Width, req.Layout.Height, req.Pixel.Ratio)}
				}, nil)
				return c.readoutCanvas(layerID, func() gfx.Rect { return frame.Get().region }, func(p gfx.Painter) {
					req := c.readoutRequest(render.ScopeLegends, m)
					render.PaintLegendInBand(p, &req, paneID, frame.Get().legend)
				})
			}),
		}}
	})
}

func (c *Chart) lastPriceCanvas(id string, abs core.Style, m gfx.TextMeasurer) core.Node {
	return core.Dynamic(func(sc *core.Scope) core.Node {
		if !c.lastPriceMount.Get() {
			return nil
		}
		return core.View{PointerEvents: core.PointerEventsNone, Style: abs, Children: []core.Node{
			c.bandCanvas(sc, id+"-last-price", c.lastPriceRev, render.ScopeLastPrice, m, render.LastPriceRegion),
		}}
	})
}

func (c *Chart) fixedTooltipCanvas(id string, abs core.Style, m gfx.TextMeasurer) core.Node {
	return core.Dynamic(func(sc *core.Scope) core.Node {
		if !c.fixedTipMount.Get() {
			return nil
		}
		return core.View{PointerEvents: core.PointerEventsNone, Style: abs, Children: []core.Node{
			c.bandCanvas(sc, id+"-tooltip-fixed", c.chromeRev, render.ScopeTooltip, m, render.FixedTooltipRegion),
		}}
	})
}

func (c *Chart) cursorCanvases(id string, abs core.Style, m gfx.TextMeasurer) core.Node {
	return core.Dynamic(func(sc *core.Scope) core.Node {
		parts := core.NewMemo(sc, func() [render.CursorRasterPartCount]render.CursorRasterPart {
			c.cursorRev.Get()
			req := c.readoutRequest(render.ScopeCrosshair, m)
			return render.CursorRasterParts(&req)
		})
		children := make([]core.Node, 0, render.CursorRasterPartCount)
		for i := range render.CursorRasterPartCount {
			layerID := id + "-cursor"
			if i != 0 {
				layerID += "-" + strconv.Itoa(i)
			}
			children = append(children, c.readoutCanvas(layerID, func() gfx.Rect { return parts.Get()[i].Bounds }, func(p gfx.Painter) {
				c.cursorRev.Get()
				scope := parts.Get()[i].Scope
				req := c.readoutRequest(scope, m)
				c.pipeline.Execute(p, scope, &req)
			}))
		}
		return core.View{PointerEvents: core.PointerEventsNone, Style: abs, Children: children}
	})
}
