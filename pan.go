package klinechart

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
	"math"
	"time"
)

// panSlab retains real price, volume, and indicator glyphs at the original
// zoom and native DPI. The same snapshot is clipped and translated by NSGo,
// not regenerated for every pointer event. No cache spans a zoom, resize,
// data/style revision affecting the slab, or end of the gesture.
type panSlab struct {
	geometry   chartcore.Geometry
	first, end float64
	price      chartcore.PriceScale
	volume     float64
	panes      paneScaleSet
}

func containsScale(old, current chartcore.PriceScale) bool {
	return old.Mode == current.Mode && old.Base == current.Base && current.Low >= old.Low && current.High <= old.High
}

func (t *panSlab) covers(g chartcore.Geometry) bool {
	return g.Time.Space() == t.geometry.Time.Space() && g.Time.U(0) >= t.first && g.Time.U(g.Width) <= t.end
}

func (t *panSlab) reusable(g chartcore.Geometry, price chartcore.PriceScale, volume float64, panes paneScaleSet) bool {
	if !t.covers(g) || !containsScale(t.price, price) || volume > t.volume || panes.n != t.panes.n {
		return false
	}
	for i := 0; i < panes.n; i++ {
		current := panes.items[i]
		old, ok := t.panes.get(current.id)
		if !ok || !containsScale(old, current.scale) {
			return false
		}
	}
	return true
}

func (c *Chart) pointerPan(delta float64) {
	tile := c.slide.Get()
	var before chartcore.Geometry
	if tile == nil {
		before = c.geometry(c.bounds)
	}
	if !c.window.Pan(delta) {
		return
	}
	if c.syncGroup != nil && c.syncGroup.opts.TimeRange {
		c.panSyncAccum += math.Abs(delta)
		if c.panSyncAccum >= 1.0 {
			c.panSyncAccum = 0
			c.broadcastTimeRange()
		}
	}
	g := c.geometry(c.bounds)
	current := g.Time.Visible()
	// Keep a hard bound for the transient raster at high DPI. The normal
	// vector playback path is always correct beyond this budget.
	const guard = 200.0
	const maxSlabPixels = 8_000_000
	scale := max(1, float64(c.env.PixelRatio()))
	area := (g.Width + 2*guard) * float64(c.bounds.Height) * scale * scale
	if current.From == current.To || g.Width > 1750 || float64(c.bounds.Height) > 950 || area > maxSlabPixels {
		c.invalidate()
		return
	}
	p, v, axes := c.paneScales(g, current)
	if tile == nil || !tile.reusable(g, p, v, axes) {
		union := func(a, b chartcore.PriceScale) chartcore.PriceScale {
			if a.Mode != b.Mode {
				return a
			}
			out := a
			out.Low = min(a.Low, b.Low)
			out.High = max(a.High, b.High)
			if out.Mode == chartcore.ScaleModeLog && out.Low <= 0 {
				if a.Low > 0 {
					return a
				}
				out.Mode = chartcore.ScaleModeLinear
			}
			return out
		}
		merge := func(next, old paneScaleSet) paneScaleSet {
			out := next
			for i := 0; i < old.n; i++ {
				entry := old.items[i]
				if cur, ok := out.get(entry.id); ok {
					out.set(entry.id, union(cur, entry.scale))
				}
			}
			return out
		}
		// Start with the dimensions just displayed; expand to admit entering
		// extrema without oscillating between two ranges in the same strip.
		// A refill after long travel and gesture release fit the new view.
		if tile == nil {
			oldP, oldV, oldAxes := c.paneScales(before, before.Time.Visible())
			p, v = union(p, oldP), max(v, oldV)
			axes = merge(axes, oldAxes)
		} else if tile.covers(g) {
			p, v = union(p, tile.price), max(v, tile.volume)
			axes = merge(axes, tile.panes)
		}
		origin := g.Time.U(-guard)
		end := g.Time.U(g.Width + guard)
		slab := g
		slab.Width = g.Width + 2*guard
		slab.Time = g.Time.Slice(origin, slab.Width)
		c.slide.Set(&panSlab{slab, origin, end, p, v, axes})
	}
	c.invalidateFrame()
}

func (c *Chart) finishPan() {
	if c.slide.Get() != nil {
		c.invalidate()
	}
	if c.syncGroup != nil && c.syncGroup.opts.TimeRange {
		c.panSyncAccum = 0
		c.broadcastTimeRange()
	}
}

func (c *Chart) panLayer(id string) core.Node {
	return core.View{PointerEvents: core.PointerEventsNone,
		StyleFunc: func() core.Style {
			c.revision.Get()
			s := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Height: core.Pct(100), Overflow: core.Hidden, Width: core.Pt(0)}
			if c.slide.Get() != nil {
				s.Width = core.Pt(core.Points(c.window.Width()))
			}
			return s
		},
		Children: []core.Node{core.Canvas{TestID: id,
			StyleFunc: func() core.Style {
				c.revision.Get()
				s := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Height: core.Pct(100), Width: core.Pt(0)}
				if slab := c.slide.Get(); slab != nil {
					g := c.window.Projection(c.window.Width())
					s.Width = core.Pt(core.Points(slab.geometry.Width))
					x := g.X(slab.first)
					if chartcore.Finite(x) {
						s.Transform = core.Transform{TranslateX: core.Points(x)}
					}
				}
				return s
			},
			Draw: func(d *core.Drawing, _ core.Size) {
				tile := c.slide.Get()
				if tile == nil {
					return
				}
				g := tile.geometry
				r := g.Time.Visible()
				px := newPixelAlign(c.pixelRatio(), c.window.Projection(c.window.Width()).X(tile.first))
				c.recordPriceAndVolume(d, g, r, tile.price, tile.volume, tile.panes, px)
				c.slabTimeAxis(d, g, r, px)
				c.drawing.revision.Get()
				frame := coordinateFrame{g, tile.price, tile.volume, tile.panes}
				c.paintDrawings(d, frame)
				c.paintMeasure(d, frame, true, px)
				c.markers.revision.Get()
				c.paintMarkers(d, frame)
			},
		}},
	}
}

// Project the time ruler with the cached strip: ticks are periodic in bar
// space instead of chosen from each screen's endpoints, and move with the
// candles. A native texture translation now updates all pan geometry.
func (c *Chart) slabTimeAxis(d *core.Drawing, g chartcore.Geometry, r Range, px pixelAlign) {
	if r.From >= r.To {
		return
	}
	at := g.Bottom()
	f := "01-02"
	if float64(c.data.Bar(r.To-1).Timestamp)-float64(c.data.Bar(r.From).Timestamp) < float64((60 * time.Hour).Milliseconds()) {
		f = "01-02 15:04"
	}
	step := max(1, int(math.Ceil(104/g.Time.Space())))
	d.SetTextBaseline(core.BaselineMiddle).SetStrokeColor(c.theme.Grid).SetLineWidth(float32(px.width())).SetFillColor(c.theme.Muted).SetTextAlign(core.TextAlignCenter)
	for i := r.From + (step-r.From%step)%step; i < r.To; i += step {
		x := g.Time.Center(i)
		tx := px.strokeX(x)
		line(d, tx, at, tx, at+4)
		text(d, c.date(c.data.Bar(i).Timestamp, f), x, at+14)
	}
}
