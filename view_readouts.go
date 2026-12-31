package klinechart

import (
	"strconv"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

// readoutRequest makes the existing screen request in chart coordinates. A
// cropped canvas translates the painter, not the LayoutSnapshot; all shared
// render geometry, text measurement and pixel alignment remain unchanged.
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

// bandCanvas confines a readout to its ink's local raster surface. NSGo
// currently re-rasterizes the whole canvas when its Drawing changes, so a
// full-chart transparent canvas is disproportionately expensive here.
func (c *Chart) bandCanvas(id string, rev *core.Signal[uint64], scope render.Scope, m gfx.TextMeasurer,
	bounds func(*render.FrameRequest) gfx.Rect, paint func(gfx.Painter, *render.FrameRequest)) core.Canvas {
	region := func(req *render.FrameRequest) gfx.Rect {
		return render.RasterRegion(bounds(req), req.Layout.Width, req.Layout.Height, c.pixelRatio())
	}
	return core.Canvas{
		TestID: id, ElementsHidden: true,
		StyleFunc: func() core.Style {
			rev.Get()
			req := c.readoutRequest(scope, m)
			return readoutStyle(region(&req))
		},
		Draw: func(d *core.Drawing, _ core.Size) {
			rev.Get()
			req := c.readoutRequest(scope, m)
			r := region(&req)
			if r.Empty() {
				return
			}
			p := c.recordingPainter(d)
			p.Translate(-r.X, -r.Y)
			paint(p, &req)
		},
	}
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
					return legendFrame{legend, render.RasterRegion(render.LegendRegion(&req, paneID, legend), req.Layout.Width, req.Layout.Height, c.pixelRatio())}
				}, nil)
				return core.Canvas{TestID: layerID, ElementsHidden: true,
					StyleFunc: func() core.Style { return readoutStyle(frame.Get().region) },
					Draw: func(d *core.Drawing, _ core.Size) {
						f := frame.Get()
						if f.region.Empty() {
							return
						}
						req := c.readoutRequest(render.ScopeLegends, m)
						p := c.recordingPainter(d)
						p.Translate(-f.region.X, -f.region.Y)
						render.PaintLegendInBand(p, &req, paneID, f.legend)
					},
				}
			}),
		}}
	})
}

func (c *Chart) lastPriceCanvas(id string, abs core.Style, m gfx.TextMeasurer) core.Node {
	return core.Dynamic(func(_ *core.Scope) core.Node {
		if !c.lastPriceMount.Get() {
			return nil
		}
		return core.View{PointerEvents: core.PointerEventsNone, Style: abs, Children: []core.Node{
			c.bandCanvas(id+"-last-price", c.lastPriceRev, render.ScopeLastPrice, m, render.LastPriceRegion,
				func(p gfx.Painter, req *render.FrameRequest) { c.pipeline.Execute(p, render.ScopeLastPrice, req) }),
		}}
	})
}

func (c *Chart) fixedTooltipCanvas(id string, abs core.Style, m gfx.TextMeasurer) core.Node {
	return core.Dynamic(func(_ *core.Scope) core.Node {
		if !c.fixedTipMount.Get() {
			return nil
		}
		return core.View{PointerEvents: core.PointerEventsNone, Style: abs, Children: []core.Node{
			c.bandCanvas(id+"-tooltip-fixed", c.chromeRev, render.ScopeTooltip, m, render.FixedTooltipRegion,
				func(p gfx.Painter, req *render.FrameRequest) { c.pipeline.Execute(p, render.ScopeTooltip, req) }),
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
			children = append(children, core.Canvas{
				TestID: layerID, ElementsHidden: true,
				StyleFunc: func() core.Style {
					return readoutStyle(parts.Get()[i].Bounds)
				},
				Draw: func(d *core.Drawing, _ core.Size) {
					c.cursorRev.Get()
					part := parts.Get()[i]
					if part.Bounds.Empty() {
						return
					}
					req := c.readoutRequest(part.Scope, m)
					p := c.recordingPainter(d)
					p.Translate(-part.Bounds.X, -part.Bounds.Y)
					c.pipeline.Execute(p, part.Scope, &req)
				},
			})
		}
		return core.View{PointerEvents: core.PointerEventsNone, Style: abs, Children: children}
	})
}
