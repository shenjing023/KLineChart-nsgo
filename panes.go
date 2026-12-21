package klinechart

import (
	"errors"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// PaneID identifies a pane independently of its screen position.
type PaneID string

const (
	PricePane  PaneID = "price"
	VolumePane PaneID = "volume"
)

var ErrPane = errors.New("invalid, duplicate, reserved, occupied, or unknown pane")

// PaneOptions describes a pane appended under the built-in price and volume panes.
type PaneOptions struct {
	ID     PaneID
	Label  string
	Weight float64 // Zero defaults to one.
}

func (c *Chart) hasPane(id PaneID) bool {
	return id == PricePane || id == VolumePane || slices.ContainsFunc(c.panes, func(p PaneOptions) bool { return p.ID == id })
}

// AddPane appends an independent indicator pane. A layout must have at least
// 43 points per added pane beyond a base height of 144 points to display them all.
func (c *Chart) AddPane(options PaneOptions) error {
	if options.Weight == 0 {
		options.Weight = 1
	}
	if !validID(string(options.ID)) || !validLabel(options.Label) || c.hasPane(options.ID) ||
		!chartcore.Finite(options.Weight) || options.Weight < .1 || options.Weight > 10 || len(c.panes) >= 8 {
		return ErrPane
	}
	c.panes = append(c.panes, options)
	c.invalidate()
	return nil
}

// RemovePane removes an empty custom pane, preserving all other pane IDs.
func (c *Chart) RemovePane(id PaneID) error {
	if slices.ContainsFunc(c.indicators, func(in indicatorInstance) bool { return in.pane == id }) || c.overlayUsesPane(id) {
		return ErrPane
	}
	for i, p := range c.panes {
		if p.ID == id {
			c.panes = slices.Delete(c.panes, i, i+1)
			c.invalidate()
			return nil
		}
	}
	return ErrPane
}

// Panes lists the configured panes in top-to-bottom order. The returned
// slice belongs to the caller, including built-in panes.
func (c *Chart) Panes() []PaneOptions {
	c.revision.Get()
	return append([]PaneOptions{{ID: PricePane, Label: "Price"}, {ID: VolumePane, Label: "Volume"}}, c.panes...)
}

// SetHeight resizes the mounted component in logical points, preserving its X
// viewport under the same rules as a native window resize.
func (c *Chart) SetHeight(height float64) bool {
	if !chartcore.Finite(height) || height < 140 || height > 32768 || float64(c.options.Height) == height {
		return false
	}
	c.options.Height = core.Points(height)
	c.layoutRevision.Update(func(i uint64) uint64 { return i + 1 })
	return true
}

func paddedRange(low, high, precision float64) chartcore.PriceScale {
	if !chartcore.Finite(low) || !chartcore.Finite(high) {
		return chartcore.PriceScale{Low: 0, High: 1}
	}
	padding := (high - low) * .08
	if padding == 0 {
		padding = max(math.Abs(low)*.01, precision)
	}
	return chartcore.PriceScale{Low: low - padding, High: high + padding}
}

func (c *Chart) paneScales(g chartcore.Geometry, r Range) (chartcore.PriceScale, float64, map[PaneID]chartcore.PriceScale) {
	base, volume := chartcore.VisibleScales(&c.data, r, !c.hideDefaultAverages)
	precision := math.Pow10(-c.precision)
	if len(c.indicators) == 0 {
		return paddedRange(base.Low, base.High, precision), volume, nil
	}
	raw := make(map[PaneID]chartcore.PriceScale)
	for _, in := range c.indicators {
		if _, ok := g.Bounds(string(in.pane)); !ok {
			continue
		}
		cur, ok := raw[in.pane]
		if !ok {
			cur = chartcore.PriceScale{Low: math.Inf(1), High: math.Inf(-1)}
		}
		for k, plot := range in.def.Plots {
			if plot.Kind == PlotHistogram {
				cur.Low = min(0, cur.Low)
				cur.High = max(0, cur.High)
			}
			for i := r.From; i < r.To; i++ {
				if v := in.series.Value(i, k); chartcore.Finite(v) {
					cur.Low = min(cur.Low, v)
					cur.High = max(cur.High, v)
				}
			}
		}
		raw[in.pane] = cur
	}
	if cur, ok := raw[PricePane]; ok {
		base = chartcore.PriceScale{Low: min(cur.Low, base.Low), High: max(cur.High, base.High)}
	}
	for _, p := range c.panes {
		if cur, ok := raw[p.ID]; ok {
			raw[p.ID] = paddedRange(cur.Low, cur.High, 1e-6)
		}
	}
	if cur, ok := raw[VolumePane]; ok {
		if cur.Low >= 0 {
			volume = max(volume, cur.High)
		} else {
			raw[VolumePane] = paddedRange(cur.Low, max(volume, cur.High), 1e-6)
		}
	}
	return paddedRange(base.Low, base.High, precision), volume, raw
}
