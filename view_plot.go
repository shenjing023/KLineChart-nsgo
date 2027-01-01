package klinechart

import (
	"math"
	"runtime"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
)

func (c *Chart) plotCanvas(id string, style core.Style, m gfx.TextMeasurer) core.Node {
	canvas := core.Canvas{Style: style, TestID: id, Label: c.options.Label}
	if runtime.GOOS != "windows" {
		canvas.Draw = c.plotDraw(m, nil)
		return canvas
	}
	enabled := core.NewMemo(c.scope, func() bool {
		c.baseRev.Get()
		g := c.frame.Snapshot().Layout
		if g == nil || c.panSlab != nil || !c.env.CanRenderDrawings() || c.volumeStyleFn != nil {
			return false
		}
		vis := g.Time.Visible()
		return vis.From < vis.To && !g.Time.LODActive() && !g.Time.FitAll() &&
			(vis.To < c.store.Len() || c.showLegends && c.showLastPrice)
	})
	return core.Dynamic(func(sc *core.Scope) core.Node {
		var cache *plotCache
		if enabled.Get() {
			cache = c.newPlotCache(sc, render.ScopeBasePlot)
		}
		canvas.Draw = c.plotDraw(m, cache)
		return canvas
	})
}

type plotCache struct {
	image *core.OffscreenImage
	frame render.FrameRequest
}

func (c *Chart) newPlotCache(sc *core.Scope, scope render.Scope) *plotCache {
	cache := &plotCache{}
	cache.image = sc.NewOffscreenImage(core.Size{}, 0, func(d *core.Drawing) {
		c.pipeline.Execute(c.recordingPainter(d), scope, &cache.frame)
	})
	return cache
}

func (cache *plotCache) draw(d *core.Drawing, size core.Size, req *render.FrameRequest) bool {
	cache.frame = *req
	cache.image.Resize(size, req.Pixel.Ratio)
	cache.image.Invalidate()
	source := cache.image.Source()
	cache.frame = render.FrameRequest{}
	if source.Offscreen == nil {
		return false
	}
	d.DrawImage(source, 0, 0)
	return true
}

func (c *Chart) plotDraw(m gfx.TextMeasurer, cache *plotCache) func(*core.Drawing, core.Size) {
	return func(d *core.Drawing, size core.Size) {
		c.baseRev.Get()
		snap := c.frame.Snapshot()
		if snap.Layout == nil {
			snap = c.frame.Commit(gfx.DirtyAll, c.commitInput())
		}
		if snap.Layout == nil {
			return
		}
		px := gfx.NewPixelAlign(c.pixelRatio(), 0)
		scope := render.ScopeBasePlot
		if c.panSlab != nil {
			scope = render.ScopeBasePlotPanning
		}
		req := c.makeFrameRequest(scope, *snap.Layout, c.activeScales(snap), px, m, false)
		if c.panSlab == nil {
			if tile := render.ComputeTailRegion(*snap.Layout, c.store.Len()); tile.Valid {
				req.Tail.BaseTailClipActive = true
				req.Tail.BaseTailClipX = tile.Left
			}
		}
		if cache != nil && c.panSlab == nil && (req.Tail.BaseTailClipActive || snap.Layout.Time.Visible().To < c.store.Len()) &&
			req.Theme.Background.Alpha() == 255 && c.cacheablePlot(size, px.Ratio) && cache.draw(d, size, &req) {
			return
		}
		c.pipeline.Execute(c.recordingPainter(d), scope, &req)
	}
}

func (c *Chart) panCanvas(id string, m gfx.TextMeasurer) core.Node {
	active := core.NewMemo(c.scope, func() bool {
		c.panSlabRev.Get()
		return c.panSlab != nil
	})
	return core.Dynamic(func(sc *core.Scope) core.Node {
		if !active.Get() {
			return nil
		}
		var cache *plotCache
		if runtime.GOOS == "windows" && c.env.CanRenderDrawings() {
			cache = c.newPlotCache(sc, render.ScopePanSlab)
		}
		// A pure translation only changes style. Re-record when crossing
		// between pixel-aligned bitmap and fractional vector playback.
		aligned := core.NewMemo(sc, func() bool {
			c.panTransformRev.Get()
			c.panSlabRev.Get()
			slab, g := c.panSlab, c.frame.Snapshot().Layout
			if slab == nil || g == nil {
				return false
			}
			ratio := c.pixelRatio()
			x := (g.PlotLeft + float64(core.Points(g.Time.X(slab.FirstU)))) * ratio
			return math.Abs(x-math.Round(x)) < 1e-4 && c.cacheablePlot(c.bounds, ratio)
		})
		return core.Canvas{TestID: id, StyleFunc: func() core.Style {
			c.panTransformRev.Get()
			c.panSlabRev.Get()
			s := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Height: core.Pct(100), Width: core.Pt(0)}
			if slab, g := c.panSlab, c.frame.Snapshot().Layout; slab != nil && g != nil {
				s.Width = core.Pt(core.Points(slab.Layout.PlotWidth))
				s.Transform = core.Transform{TranslateX: core.Points(g.Time.X(slab.FirstU))}
			}
			return s
		}, Draw: func(d *core.Drawing, size core.Size) {
			c.panSlabRev.Get()
			c.overlayRev.Get()
			slab := c.panSlab
			if slab == nil {
				return
			}
			layout := slab.Layout
			layout.PlotLeft = 0
			px := gfx.NewPixelAlign(c.pixelRatio(), slab.Layout.PlotLeft)
			req := c.makeFrameRequest(render.ScopePanSlab, layout, slab.Scales, px, m, false)
			_, draft := c.interact.Draft()
			if cache != nil && req.VolumeStyleFn == nil && !draft && c.interact.Store().Len() == 0 &&
				len(req.Markers) == 0 && req.Measure == nil && aligned.Get() && bitmapFits(size, px.Ratio) &&
				cache.draw(d, size, &req) {
				return
			}
			c.pipeline.Execute(c.recordingPainter(d), render.ScopePanSlab, &req)
		}}
	})
}

func (c *Chart) cacheablePlot(size core.Size, ratio float64) bool {
	if !bitmapFits(size, ratio) {
		return false
	}
	b, ok := c.viewRef.Bounds()
	x, y := float64(b.Origin.X)*ratio, float64(b.Origin.Y)*ratio
	return ok && b.Size == size && x == math.Round(x) && y == math.Round(y)
}

func bitmapFits(size core.Size, ratio float64) bool {
	w, h := float64(size.Width)*ratio, float64(size.Height)*ratio
	return w > 0 && h > 0 && w*h <= 8_000_000 && w <= 8192 && h <= 8192 &&
		math.Abs(w-math.Round(w)) < 1e-3 && math.Abs(h-math.Round(h)) < 1e-3
}
