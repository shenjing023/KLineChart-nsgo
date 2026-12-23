package klinechart

import (
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

const legendRowHeight = 15.0

type legendToken struct {
	text        string
	ink         core.Color
	placeholder string
}
type legendRow struct {
	tokens [12]legendToken
	count  int
}

func (r *legendRow) add(text string, ink core.Color, precision int) {
	if r.count < len(r.tokens) {
		placeholder, _ := legendSlotPlaceholder(text, precision)
		r.tokens[r.count] = legendToken{text: text, ink: ink, placeholder: placeholder}
		r.count++
	}
}

type legendPaint struct {
	width, height float64
	bg            core.Color
	rows          [2]legendRow
}
type legendGeom struct {
	y, width, height float64
}
type legendDisplay struct {
	y     float64
	paint legendPaint
}

// SetPaneLegendsVisible replaces static legend labels and the floating
// indicator readout with bounded per-pane values. The OHLC tooltip remains.
func (c *Chart) SetPaneLegendsVisible(visible bool) { c.legendsEnabled.Set(visible) }

// PaneLegendsVisible reports whether dynamic per-pane value legends are shown.
func (c *Chart) PaneLegendsVisible() bool { return c.paneLegendsVisible() }

func (c *Chart) makeLegend(slot int, g chartcore.Geometry) legendDisplay {
	if g.Width < 26 {
		return legendDisplay{}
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

	c.appearance.Get()
	c.plotRevision.Get()
	i := c.legendIndex.Get()
	n := c.data.Len()
	if i < 0 || i >= n {
		return legendDisplay{}
	}
	if i == n-1 {
		c.dataRevision.Get()
	}

	t := c.theme
	out := legendDisplay{bounds.Top + 1, legendPaint{height: legendRowHeight, bg: t.Background}}
	first, second := &out.paint.rows[0], &out.paint.rows[1]
	row := first
	bar := c.data.Bar(i)
	fixedTop := pane == PricePane && c.tooltipModeValue() == TooltipFixed
	switch pane {
	case PricePane:
		if fixedTop {
			out.y = fixedTooltipY + fixedTooltipHeight + 2
			out.paint.height = legendRowHeight
			row = first
		} else {
			out.y = 5
			out.paint.height = legendRowHeight * 2
			if g.Width >= 180 {
				first.add("O "+c.price(bar.Open), t.Text, c.precision)
				first.add("H "+c.price(bar.High), t.Text, c.precision)
				first.add("L "+c.price(bar.Low), t.Text, c.precision)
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
			first.add("C "+c.price(bar.Close), ink, c.precision)
			if g.Width >= 180 {
				first.add("VOL "+briefVolume(bar.Volume), t.Text, c.precision)
			}
			row = second
		}
		if !c.hideDefaultAverages {
			for k, value := range c.data.Average(i) {
				label := "—"
				if chartcore.Finite(value) {
					label = c.price(value)
				}
				row.add(averageLabels[k]+" "+label, t.Average[k], c.precision)
			}
		}
		if c.averagePriceLineVisible {
			c.vwap.ensure(&c.data, c.options.Timezone)
			label := "—"
			if v, ok := c.vwap.value(i); ok {
				label = c.price(v)
			}
			row.add("AVG "+label, t.Average[0], c.precision)
		}
	case VolumePane:
		first.add("VOL "+briefVolume(bar.Volume), t.Text, c.precision)
	default:
		for _, p := range c.panes {
			if p.ID == pane {
				first.add(p.Label, t.Text, c.precision)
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
			row.add(plot.Name+" "+label, ink, c.precision)
		}
	}
	if fixedTop {
		if first.count == 0 {
			return legendDisplay{}
		}
		out.paint.height = legendRowHeight
	} else if pane == PricePane && second.count == 0 {
		out.paint.height = legendRowHeight
	}
	// Pick a stable width cap per pane configuration so text updates do not
	// resize the canvas or re-trigger StyleFunc while minimizing raster area.
	maxW := 340.0
	switch pane {
	case PricePane:
		maxW = 380.0
		if (fixedTop && first.count > 3) || first.count > 5 || second.count > 3 {
			maxW = 760.0
		}
	case VolumePane:
		maxW = 120.0
		if first.count > 1 {
			maxW = 440.0
		}
		if first.count > 5 {
			maxW = 760.0
		}
	default:
		if first.count > 4 {
			maxW = 760.0
		}
	}
	// Reserve one stable slot per numeric field so digit-count changes do not
	// move later tokens or resize the canvas between ticks.
	rowReserve := func(row *legendRow) float64 {
		if row.count == 0 {
			return 0
		}
		w := 14.0
		for i := 0; i < row.count; i++ {
			token := row.tokens[i]
			tokenW := estimateTextWidth(token.text)
			if token.placeholder != "" {
				tokenW = max(tokenW, estimateTextWidth(token.placeholder))
			}
			w += tokenW
			if i > 0 {
				w += 9
			}
		}
		return w
	}
	maxW = max(maxW, rowReserve(first), rowReserve(second))
	out.paint.width = min(g.Width, maxW)
	return out
}

var legendSlotPrefixes = [...]string{"O ", "H ", "L ", "C ", "MA5 ", "MA10 ", "MA20 ", "AVG "}

var legendSlotDecimals = func() [13]string {
	var out [13]string
	for i := range out {
		if i > 0 {
			out[i] = "." + strings.Repeat("0", i)
		}
	}
	return out
}()

var legendSlotPricePlaceholders = func() [13][len(legendSlotPrefixes)]string {
	var out [13][len(legendSlotPrefixes)]string
	for precision := range out {
		for i, prefix := range legendSlotPrefixes {
			out[precision][i] = prefix + "-000000" + legendSlotDecimals[precision]
		}
	}
	return out
}()

func legendSlotPlaceholder(text string, precision int) (string, bool) {
	precision = min(max(precision, 0), len(legendSlotDecimals)-1)
	for i, prefix := range legendSlotPrefixes {
		if strings.HasPrefix(text, prefix) {
			return legendSlotPricePlaceholders[precision][i], true
		}
	}
	if strings.HasPrefix(text, "VOL ") {
		return "VOL 1.23e+15", true
	}
	if text == "—" {
		return "", false
	}
	if idx := strings.LastIndexByte(text, ' '); idx > 0 {
		return text[:idx+1] + "-1.234e+56", true
	}
	return "", false
}

func legendSlotWidth(d *core.Drawing, token legendToken, placeholderWidths map[string]float64) float64 {
	w := float64(d.MeasureText(token.text, smallFont))
	if token.placeholder == "" {
		return w
	}
	reserved, ok := placeholderWidths[token.placeholder]
	if !ok {
		reserved = float64(d.MeasureText(token.placeholder, smallFont))
		if placeholderWidths != nil {
			placeholderWidths[token.placeholder] = reserved
		}
	}
	return max(w, reserved)
}

func (c *Chart) legendLayer(id string) core.Node {
	absolute := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Width: core.Pct(100), Height: core.Pct(100)}
	slotCount := core.NewMemo(c.scope, func() int {
		if !c.legendsEnabled.Get() {
			return 0
		}
		c.plotRevision.Get()
		g := c.geometry(c.bounds)
		if g.Width <= 0 {
			return 0
		}
		return len(g.Extra) + 2
	})
	return core.Dynamic(func(sc *core.Scope) core.Node {
		count := slotCount.Get()
		if count == 0 {
			return nil
		}
		geomFrame := core.NewMemoFunc(sc, func() chartcore.Geometry {
			c.plotRevision.Get()
			return c.geometry(c.bounds)
		}, nil)
		children := make([]core.Node, 0, count)
		for slot := range count {
			s := slot
			name := strconv.Itoa(s - 2)
			if s == 0 {
				name = "price"
			} else if s == 1 {
				name = "volume"
			}
			legendWidths := make(map[string]float64)
			m := core.NewMemo(sc, func() legendDisplay {
				return c.makeLegend(s, geomFrame.Get())
			})
			geom := core.NewMemo(sc, func() legendGeom {
				d := m.Get()
				return legendGeom{d.y, d.paint.width, d.paint.height}
			})
			paint := core.NewMemo(sc, func() legendPaint { return m.Get().paint })
			children = append(children, core.Canvas{TestID: id + "-" + name,
				StyleFunc: func() core.Style {
					d := geom.Get()
					return core.Style{PointerEvents: core.PointerEventsNone, Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0),
						Width: core.Pt(core.Points(d.width)), Height: core.Pt(core.Points(d.height)),
						Transform: core.Transform{TranslateY: core.Points(d.y)}}
				},
				Draw: func(d *core.Drawing, _ core.Size) { drawLegend(d, paint.Get(), legendWidths) },
			})
		}
		return core.View{PointerEvents: core.PointerEventsNone, Style: absolute, Children: children}
	})
}

func drawLegend(d *core.Drawing, p legendPaint, placeholderWidths map[string]float64) {
	if p.width <= 0 || p.height <= 0 {
		return
	}
	clip(d, 0, 0, p.width, p.height)
	d.SetTextAlign(core.TextAlignStart).SetTextBaseline(core.BaselineMiddle)
	for y, row := range p.rows {
		if row.count == 0 {
			continue
		}
		var xs [len(row.tokens)]float64
		var drawn int
		ellipsis := false
		x, top := 7.0, float64(y)*legendRowHeight
		endX := x
		for i, seg := range row.tokens[:row.count] {
			w := legendSlotWidth(d, seg, placeholderWidths)
			if x+w+6 > p.width {
				if i == 0 && p.width > 28 {
					xs[0] = x
					drawn = 1
					endX = p.width
				} else if x+13 <= p.width {
					ellipsis = true
					endX = x + 12
				}
				break
			}
			xs[i] = x
			drawn = i + 1
			endX = x + w + 5
			x += w + 9
		}
		if drawn == 0 && !ellipsis {
			continue
		}
		d.SetFillColor(p.bg)
		fill(d, 5, top, endX-5, legendRowHeight)
		midY := top + legendRowHeight/2
		for i := range drawn {
			d.SetFillColor(row.tokens[i].ink)
			text(d, row.tokens[i].text, xs[i], midY)
		}
		if ellipsis {
			d.SetFillColor(row.tokens[drawn].ink)
			text(d, "…", x, midY)
		}
	}
	d.Restore()
}

func (c *Chart) paneLegendsVisible() bool {
	// A renderer-only test/benchmark can construct a Chart without signals.
	return c.legendsEnabled != nil && c.legendsEnabled.Get()
}
