package klinechart

import (
	"strconv"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

func shortNumber(v float64) string { return strconv.FormatFloat(v, 'g', 4, 64) }

func volumeScale(volume float64, scales map[PaneID]chartcore.PriceScale) chartcore.PriceScale {
	if custom, ok := scales[VolumePane]; ok {
		return custom
	}
	if volume == 0 {
		volume = 1
	}
	return chartcore.PriceScale{Low: 0, High: volume}
}
func scaleForPane(pane PaneID, price chartcore.PriceScale, volume float64, scales map[PaneID]chartcore.PriceScale) chartcore.PriceScale {
	switch pane {
	case PricePane:
		return price
	case VolumePane:
		return volumeScale(volume, scales)
	default:
		if result, ok := scales[pane]; ok {
			return result
		}
		return chartcore.PriceScale{Low: 0, High: 1}
	}
}

func (c *Chart) drawPaneLabels(d *core.Drawing, g chartcore.Geometry) {
	for _, pane := range g.Extra {
		for _, p := range c.panes {
			if string(p.ID) != pane.ID {
				continue
			}
			clip(d, 0, pane.Top, g.Width, pane.Bottom-pane.Top)
			d.SetTextAlign(core.TextAlignStart).SetFillColor(c.theme.Muted)
			text(d, p.Label, 8, pane.Top+9)
			d.Restore()
			break
		}
	}
}

func plotLineWidth(w float64) float64 {
	if w > 0 {
		return w
	}
	return 1.3
}

func plotDotSize(space, lineWidth float64) float64 {
	base := min(5.5, max(2.5, candleWidth(space)*0.45))
	if lineWidth > 0 {
		return min(12, max(1.5, base*(lineWidth/1.3)))
	}
	return base
}

func (c *Chart) drawIndicators(d *core.Drawing, g chartcore.Geometry, r Range, price chartcore.PriceScale, volume float64, scales map[PaneID]chartcore.PriceScale) {
	space := g.Time.Space()
	body := candleWidth(space)
	for _, in := range c.indicators {
		pane, ok := g.Bounds(string(in.pane))
		if !ok {
			continue
		}
		p := scaleForPane(in.pane, price, volume, scales)
		py := func(v float64) float64 { return p.Y(v, pane.Top, pane.Bottom) }
		clip(d, 0, pane.Top, g.Width, pane.Bottom-pane.Top)
		for k, plot := range in.def.Plots {
			switch plot.Kind {
			case PlotHistogram:
				zero := py(0)
				for _, negative := range []bool{false, true} {
					color := plot.Color
					if negative && plot.NegativeColor != core.Color(0) {
						color = plot.NegativeColor
					}
					d.SetFillColor(color).BeginPath()
					for i := r.From; i < r.To; i++ {
						v := in.series.Value(i, k)
						if !chartcore.Finite(v) || (v < 0) != negative || v == 0 {
							continue
						}
						y := py(v)
						d.Rect(float32(g.Time.Center(i)-body/2), float32(min(y, zero)), float32(body), float32(max(y, zero)-min(y, zero)))
					}
					d.Fill()
				}
			case PlotDot:
				sz := plotDotSize(space, plot.LineWidth)
				half := sz / 2
				d.SetFillColor(plot.Color).BeginPath()
				for i := r.From; i < r.To; i++ {
					v := in.series.Value(i, k)
					if !chartcore.Finite(v) {
						continue
					}
					d.Rect(float32(g.Time.Center(i)-half), float32(py(v)-half), float32(sz), float32(sz))
				}
				d.Fill()
			default:
				d.SetStrokeColor(plot.Color).SetLineWidth(float32(plotLineWidth(plot.LineWidth)))
				if plot.Dashed {
					d.SetLineDash(5, 3)
				}
				d.BeginPath()
				started := false
				for i := r.From; i < r.To; i++ {
					v := in.series.Value(i, k)
					if !chartcore.Finite(v) {
						started = false
						continue
					}
					x, y := float32(g.Time.Center(i)), float32(py(v))
					if started {
						d.LineTo(x, y)
					} else {
						d.MoveTo(x, y)
						started = true
					}
				}
				d.Stroke()
				if plot.Dashed {
					d.SetLineDash()
				}
			}
		}
		d.Restore()
	}
}

const (
	maxReadoutRows   = 4
	readoutMargin    = 6.0
	readoutRowHeight = 16.0
)

type indicatorReadout struct {
	labels         [maxReadoutRows]indicatorReadoutRow
	count, omitted int
	width, height  float64
}
type indicatorReadoutRow struct {
	name, value string
}

func (c *Chart) cursorIndicators(pane PaneID, index, available int, width float64) indicatorReadout {
	var result indicatorReadout
	if available <= 0 {
		return result
	}
	for _, in := range c.indicators {
		if pane != in.pane {
			continue
		}
		for k, plot := range in.def.Plots {
			v := in.series.Value(index, k)
			if !chartcore.Finite(v) {
				continue
			}
			if result.count < available {
				result.labels[result.count] = indicatorReadoutRow{plot.Name, shortNumber(v)}
				result.count++
			} else {
				result.omitted++
			}
		}
	}
	if result.omitted > 0 && result.count > 1 {
		result.count--
		result.labels[result.count] = indicatorReadoutRow{}
		result.omitted++
	}
	if result.count > 0 {
		result.width = width
		rows := result.count
		if result.omitted > 0 && available > 1 {
			rows++
		}
		result.height = readoutMargin + readoutRowHeight*float64(rows)
	}
	return result
}

func (c *Chart) drawTailIndicators(d *core.Drawing, g chartcore.Geometry, r Range, tile tailRegion, price chartcore.PriceScale, volume float64, scales map[PaneID]chartcore.PriceScale) {
	i := r.To - 1
	space := g.Time.Space()
	body := candleWidth(space)
	for _, in := range c.indicators {
		pane, ok := g.Bounds(string(in.pane))
		if !ok {
			continue
		}
		p := scaleForPane(in.pane, price, volume, scales)
		x := g.Time.Center(i) - tile.left
		clip(d, 0, pane.Top, tile.width, pane.Bottom-pane.Top)
		for k, plot := range in.def.Plots {
			v := in.series.Value(i, k)
			if !chartcore.Finite(v) {
				continue
			}
			y := p.Y(v, pane.Top, pane.Bottom)
			switch plot.Kind {
			case PlotHistogram:
				if v == 0 {
					continue
				}
				zero := p.Y(0, pane.Top, pane.Bottom)
				color := plot.Color
				if v < 0 && plot.NegativeColor != 0 {
					color = plot.NegativeColor
				}
				d.SetFillColor(color)
				fill(d, x-body/2, min(y, zero), body, max(y, zero)-min(y, zero))
			case PlotDot:
				sz := plotDotSize(space, plot.LineWidth)
				d.SetFillColor(plot.Color)
				fill(d, x-sz/2, y-sz/2, sz, sz)
			default:
				if i > r.From {
					prev := in.series.Value(i-1, k)
					if chartcore.Finite(prev) {
						d.SetStrokeColor(plot.Color).SetLineWidth(float32(plotLineWidth(plot.LineWidth)))
						if plot.Dashed {
							d.SetLineDash(5, 3)
						}
						line(d, g.Time.Center(i-1)-tile.left, p.Y(prev, pane.Top, pane.Bottom), x, y)
						if plot.Dashed {
							d.SetLineDash()
						}
					}
				}
			}
		}
		d.Restore()
	}
}
