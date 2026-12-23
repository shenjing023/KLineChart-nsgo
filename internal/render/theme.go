// Package render implements the single-track chart render pipeline, lazy
// FrameState snapshots, retained pan slab management, and thin NSGo adapter.
package render

import (
	"math"
	"strconv"
	"time"

	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

// PriceStyle selects how the primary OHLC series renders.
type PriceStyle uint8

const (
	// PriceCandles renders filled candlesticks.
	PriceCandles PriceStyle = iota
	// PriceHollow renders hollow rising and filled falling candlesticks.
	PriceHollow
	// PriceOHLC renders classic OHLC tick bars.
	PriceOHLC
	// PriceLine renders a continuous close-price line.
	PriceLine
	// PriceArea renders a close-price line with translucent area fill.
	PriceArea
)

// TooltipMode controls cursor OHLCV readout presentation.
type TooltipMode uint8

const (
	// TooltipFloating draws a floating card following the crosshair.
	TooltipFloating TooltipMode = iota
	// TooltipFixed draws a fixed single-line readout bar along the top.
	TooltipFixed
	// TooltipNone hides the OHLCV tooltip.
	TooltipNone
)

// Theme holds all chart colors as explicit RGBA gfx.Color values.
type Theme struct {
	Background gfx.Color
	Grid       gfx.Color
	Text       gfx.Color
	Muted      gfx.Color
	Rising     gfx.Color
	Falling    gfx.Color
	Unchanged  gfx.Color
	Cursor     gfx.Color
	Tooltip    gfx.Color
	Average    [3]gfx.Color
}

// DarkTheme returns the default dark chart palette.
func DarkTheme() Theme {
	rgb := func(hex uint32) gfx.Color {
		return gfx.RGB(uint8(hex>>16), uint8(hex>>8), uint8(hex))
	}
	return Theme{
		Background: rgb(0x101722),
		Grid:       rgb(0x283345),
		Text:       rgb(0xe8effc),
		Muted:      rgb(0xa5b3c8),
		Rising:     rgb(0xf47578),
		Falling:    rgb(0x38bc95),
		Unchanged:  rgb(0x9aaac0),
		Cursor:     rgb(0xa5b3c8),
		Tooltip:    rgb(0x27364b),
		Average:    [3]gfx.Color{rgb(0xf4bb67), rgb(0x73b7fa), rgb(0xc9a4f7)},
	}
}

// LightTheme returns the default light chart palette.
func LightTheme() Theme {
	rgb := func(hex uint32) gfx.Color {
		return gfx.RGB(uint8(hex>>16), uint8(hex>>8), uint8(hex))
	}
	return Theme{
		Background: rgb(0xf8fafc),
		Grid:       rgb(0xdbe3ee),
		Text:       rgb(0x182230),
		Muted:      rgb(0x64748b),
		Rising:     rgb(0xd9383a),
		Falling:    rgb(0x168f63),
		Unchanged:  rgb(0x64748b),
		Cursor:     rgb(0x475569),
		Tooltip:    rgb(0xffffff),
		Average:    [3]gfx.Color{rgb(0xd97706), rgb(0x2563eb), rgb(0x7c3aed)},
	}
}

// DefaultSeriesPalette returns fallback colors for indicator plots and comparison series.
var DefaultSeriesPalette = [8]gfx.Color{
	gfx.RGB(0xf4, 0xbb, 0x67),
	gfx.RGB(0x73, 0xb7, 0xfa),
	gfx.RGB(0xc9, 0xa4, 0xf7),
	gfx.RGB(0x38, 0xbc, 0x95),
	gfx.RGB(0xf4, 0x75, 0x78),
	gfx.RGB(0x38, 0xbd, 0xf8),
	gfx.RGB(0xfb, 0x92, 0x3c),
	gfx.RGB(0xa3, 0xe6, 0x35),
}

// Shared typography specs.
var (
	FontSmall  = gfx.FontSpec{Size: 11, Weight: gfx.WeightNormal}
	FontHeader = gfx.FontSpec{Size: 12, Weight: gfx.WeightSemiBold}
	FontBadge  = gfx.FontSpec{Size: 10.5, Weight: gfx.WeightMedium}
)

// FormatPrice formats a domain price using fixed precision or compact scientific notation.
func FormatPrice(p float64, precision int) string {
	if math.Abs(p) >= 1e8 || (p != 0 && math.Abs(p) < 1e-6) {
		return strconv.FormatFloat(p, 'g', 4, 64)
	}
	return strconv.FormatFloat(p, 'f', max(0, min(12, precision)), 64)
}

// FormatAxisValue formats an axis tick or badge label respecting percent mode and unit suffix.
func FormatAxisValue(scale scene.PriceScale, value float64, precision int, suffix string) string {
	if scale.IsPercent() {
		pct := (value/scale.Base - 1) * 100
		if pct > 0 {
			return "+" + strconv.FormatFloat(pct, 'f', 2, 64) + "%"
		}
		return strconv.FormatFloat(pct, 'f', 2, 64) + "%"
	}
	if suffix != "" {
		return FormatPrice(value, precision) + suffix
	}
	return FormatPrice(value, precision)
}

// FormatVolume formats volume values with K/M/B/T suffixes.
func FormatVolume(v float64) string {
	abs := math.Abs(v)
	for _, unit := range [...]struct {
		value  float64
		suffix string
	}{{1e12, "T"}, {1e9, "B"}, {1e6, "M"}, {1e3, "K"}} {
		if abs >= unit.value && abs < 1e15 {
			return strconv.FormatFloat(v/unit.value, 'f', 1, 64) + unit.suffix
		}
	}
	return strconv.FormatFloat(v, 'g', 4, 64)
}

// FormatShortNumber formats compact indicator values for legends and sub-pane axes.
func FormatShortNumber(v float64) string {
	if math.Abs(v) >= 1e6 || (v != 0 && math.Abs(v) < 1e-4) {
		return strconv.FormatFloat(v, 'g', 4, 64)
	}
	return strconv.FormatFloat(v, 'f', 2, 64)
}

// TimeAxisFormat picks a readable timestamp format based on visible time span in milliseconds.
// Preserves the v1.0.1 48-hour threshold so short multi-day intraday windows retain dates.
func TimeAxisFormat(spanMs float64) string {
	const (
		hour = 3600 * 1000.0
		day  = 24 * hour
	)
	switch {
	case spanMs <= 0:
		return "15:04"
	case spanMs < 48*hour:
		return "01-02 15:04"
	case spanMs < 365*day:
		return "01-02"
	default:
		return "2006-01"
	}
}

// FormatDate formats a Unix millisecond timestamp in loc.
func FormatDate(ts int64, loc *time.Location, format string) string {
	if loc == nil {
		loc = time.UTC
	}
	return time.UnixMilli(ts).In(loc).Format(format)
}

// FormatSignedChange formats a percentage change from prior to current close.
func FormatSignedChange(prior, cur float64) string {
	if prior == 0 || math.IsNaN(prior) || math.IsNaN(cur) {
		return ""
	}
	pct := (cur - prior) / prior * 100
	if pct >= 0 {
		return "+" + strconv.FormatFloat(pct, 'f', 2, 64) + "%"
	}
	return strconv.FormatFloat(pct, 'f', 2, 64) + "%"
}
