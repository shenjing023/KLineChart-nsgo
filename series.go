package klinechart

import (
	"errors"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// ErrSeries reports an invalid series or a stale generation token.
var ErrSeries = errors.New("invalid series or stale generation")

// Series identifies the host's current market symbol and interval. Interval
// specifies metadata: gaps are neither filled nor aggregated by the chart.
type Series struct {
	Symbol   string `json:"symbol"`
	Interval string `json:"interval"`
}

// SetSeries atomically validates and replaces data, returning a new feed
// generation. Host callbacks use that value to reject stale feed updates.
func (c *Chart) SetSeries(meta Series, bars []Bar) (uint64, error) {
	if !validLabel(meta.Symbol) || !validLabel(meta.Interval) {
		return c.generation, ErrSeries
	}
	if err := c.replaceData(meta, bars); err != nil {
		return c.generation, err
	}
	return c.generation, nil
}

// CurrentSeries returns the series identity and current feed generation.
func (c *Chart) CurrentSeries() (Series, uint64) {
	c.revision.Get()
	return c.series, c.generation
}

// UpdateSeries applies a live bar only to the specified generation.
func (c *Chart) UpdateSeries(generation uint64, b Bar) error {
	if generation == 0 || generation != c.generation {
		return ErrSeries
	}
	return c.UpdateBar(b)
}

// PrependSeries inserts a history page only for the specified generation.
func (c *Chart) PrependSeries(generation uint64, bars []Bar) error {
	if generation == 0 || generation != c.generation {
		return ErrSeries
	}
	return c.PrependHistory(bars)
}

// SetTheme replaces the visual theme without altering coordinates or data.
func (c *Chart) SetTheme(theme Theme) {
	if c.theme == theme {
		return
	}
	c.theme = theme
	c.cursorInk.Set(theme.Cursor)
	c.appearance.Update(func(x uint64) uint64 { return x + 1 })
	c.invalidate()
}

// SetTimezone changes time-axis labels and the VWAP daily boundary. A nil
// timezone means UTC. Changing it resets the VWAP cache and may change the
// automatic price range while the average price line is visible.
func (c *Chart) SetTimezone(tz *time.Location) {
	if tz == nil {
		tz = time.UTC
	}
	if c.options.Timezone != tz {
		c.options.Timezone = tz
		c.vwap.reset()
		c.appearance.Update(func(x uint64) uint64 { return x + 1 })
		c.invalidate()
	}
}

// SetPriceDecimals changes labels and, if necessary, the gutter and flat-price range.
func (c *Chart) SetPriceDecimals(decimals int) {
	decimals = min(12, max(0, decimals))
	if c.precision == decimals {
		return
	}
	c.precision = decimals
	c.appearance.Update(func(x uint64) uint64 { return x + 1 })
	c.window.Resize(chartcore.PlotWidth(float64(c.bounds.Width), float64(c.bounds.Height), decimals))
	c.invalidate()
}

// LightTheme returns a light palette with red up and green down.
func LightTheme() Theme {
	c := func(hex uint32) core.Color { return core.RGBA(hex, 1) }
	return Theme{
		Background: c(0xfcfdff),
		Grid:       c(0xdde4ee),
		Text:       c(0x182536),
		Muted:      c(0x52637b),
		Rising:     c(0xb92f40),
		Falling:    c(0x107f5e),
		Unchanged:  c(0x5c6981),
		Cursor:     c(0x415775),
		Tooltip:    c(0xe7edf7),
		Average:    [3]core.Color{c(0x986000), c(0x0558b1), c(0x7932ab)},
	}
}

// ValidateData checks sorted, finite OHLCV rows without modifying a chart.
func ValidateData(bars []Bar) error { return chartcore.Validate(bars) }
