package klinechart

import (
	"strconv"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

const legendRowHeight = 15.0

type legendToken struct {
	text string
	ink  core.Color
}
type legendRow struct {
	tokens [12]legendToken
	count  int
}

func (r *legendRow) add(text string, ink core.Color) {
	if r.count < len(r.tokens) {
		r.tokens[r.count] = legendToken{text, ink}
		r.count++
	}
}

type legendPaint struct {
	width, height float64
	bg            core.Color
	rows          [2]legendRow
}
type legendDisplay struct {
	y     float64
	paint legendPaint
}

// SetPaneLegendsVisible replaces static legend labels and the floating
// indicator readout with bounded per-pane values. The OHLC tooltip remains.
func (c *Chart) SetPaneLegendsVisible(visible bool) { c.legendsEnabled.Set(visible) }

func (c *Chart) makeLegend(slot int, g chartcore.Geometry) legendDisplay {
	c.appearance.Get()
	c.plotRevision.Get()
	i := c.legendIndex.Get()
	n := c.data.Len()
	if i < 0 || i >= n || g.Width < 26 {
		return legendDisplay{}
	}
	if i == n-1 {
		c.dataRevision.Get()
	}

	pane := PricePane
	if slot == 1 {
		pane = VolumePane
	}
	if slot >= 2 {
		if slot-2 >= len(g.Extra) {
			return legendDisplay{}
		}
		pane = PaneID(g.Extra[slot-2].ID)
	}
	bounds, ok := g.Bounds(string(pane))
	if !ok || bounds.Bottom-bounds.Top < legendRowHeight {
		return legendDisplay{}
	}

	t := c.theme
	out := legendDisplay{bounds.Top + 1, legendPaint{width: min(g.Width, 760), height: legendRowHeight, bg: t.Background}}
	first, second := &out.paint.rows[0], &out.paint.rows[1]
	row := first
	bar := c.data.Bar(i)
	switch pane {
	case PricePane:
		out.y = 5
		out.paint.height = legendRowHeight * 2
		if g.Width >= 180 {
			first.add("O "+c.price(bar.Open), t.Text)
			first.add("H "+c.price(bar.High), t.Text)
			first.add("L "+c.price(bar.Low), t.Text)
		}
		ink := t.Unchanged
		if i > 0 {
			prev := c.data.Bar(i - 1).Close
			if bar.Close > prev {
				ink = t.Rising
			} else if bar.Close < prev {
				ink = t.Falling
			}
		}
		first.add("C "+c.price(bar.Close), ink)
		if g.Width >= 180 {
			first.add("VOL "+briefVolume(bar.Volume), t.Text)
		}
		if !c.hideDefaultAverages {
			for k, value := range c.data.Average(i) {
				label := "—"
				if chartcore.Finite(value) {
					label = c.price(value)
				}
				second.add(averageLabels[k]+" "+label, t.Average[k])
			}
		}
		row = second
	case VolumePane:
		first.add("VOL "+briefVolume(bar.Volume), t.Text)
	default:
		for _, p := range c.panes {
			if p.ID == pane {
				first.add(p.Label, t.Text)
				break
			}
		}
	}
	for _, in := range c.indicators {
		if in.pane != pane {
			continue
		}
		for k, plot := range in.def.Plots {
			if row.count >= len(row.tokens) {
				break
			}
			label := "—"
			v := in.series.Value(i, k)
			if chartcore.Finite(v) {
				label = shortNumber(v)
			}
			ink := plot.Color
			if v < 0 && plot.NegativeColor != 0 {
				ink = plot.NegativeColor
			}
			if ink == 0 {
				ink = t.Text
			}
			row.add(plot.Name+" "+label, ink)
		}
	}
	if pane == PricePane && second.count == 0 {
		out.paint.height = legendRowHeight
	}
	return out
}

func (c *Chart) legendLayer(id string) core.Node {
	children := make([]core.Node, 0, 10)
	for slot := range 10 {
		name := strconv.Itoa(slot - 2)
		if slot == 0 {
			name = "price"
		} else if slot == 1 {
			name = "volume"
		}
		m := core.NewMemo(c.scope, func() legendDisplay {
			if !c.legendsEnabled.Get() {
				return legendDisplay{}
			}
			g := c.displayFrame().geometry
			// The retained strip has extra guard columns; use the real plot width.
			g.Width = c.window.Width()
			return c.makeLegend(slot, g)
		})
		paint := core.NewMemo(c.scope, func() legendPaint { return m.Get().paint })
		children = append(children, core.Canvas{TestID: id + "-" + name,
			StyleFunc: func() core.Style {
				d := m.Get()
				return core.Style{PointerEvents: core.PointerEventsNone, Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0),
					Width: core.Pt(core.Points(d.paint.width)), Height: core.Pt(core.Points(d.paint.height)),
					Transform: core.Transform{TranslateY: core.Points(d.y)}}
			},
			Draw: func(d *core.Drawing, _ core.Size) { drawLegend(d, paint.Get()) },
		})
	}
	return core.View{PointerEvents: core.PointerEventsNone, Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Width: core.Pct(100), Height: core.Pct(100)}, Children: children}
}

func drawLegend(d *core.Drawing, p legendPaint) {
	if p.width <= 0 || p.height <= 0 {
		return
	}
	clip(d, 0, 0, p.width, p.height)
	d.SetTextAlign(core.TextAlignStart).SetTextBaseline(core.BaselineMiddle)
	for y, row := range p.rows {
		x, top := 7.0, float64(y)*legendRowHeight
		for i, seg := range row.tokens[:row.count] {
			w := float64(d.MeasureText(seg.text, smallFont))
			if x+w+6 > p.width {
				if i == 0 && p.width > 28 {
					// A long title cannot leak into the axis gutter.
					d.SetFillColor(p.bg)
					fill(d, x-2, top, p.width-x, legendRowHeight)
					d.SetFillColor(seg.ink)
					text(d, seg.text, x, top+legendRowHeight/2)
				} else if x+13 <= p.width {
					d.SetFillColor(p.bg)
					fill(d, x-2, top, 14, legendRowHeight)
					d.SetFillColor(seg.ink)
					text(d, "…", x, top+legendRowHeight/2)
				}
				break
			}
			d.SetFillColor(p.bg)
			fill(d, x-2, top, w+7, legendRowHeight)
			d.SetFillColor(seg.ink)
			text(d, seg.text, x, top+legendRowHeight/2)
			x += w + 9
		}
	}
	d.Restore()
}

func (c *Chart) paneLegendsVisible() bool {
	// A renderer-only test/benchmark can construct a Chart without signals.
	return c.legendsEnabled != nil && c.legendsEnabled.Get()
}
