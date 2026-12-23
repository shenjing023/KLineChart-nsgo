package klinechart

import (
	"errors"
	"fmt"
	"math"

	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// PriceScaleMode controls how the price pane maps prices to vertical coordinates.
type PriceScaleMode string

// Price axis scale modes.
const (
	ScaleLinear  PriceScaleMode = "linear"
	ScaleLog     PriceScaleMode = "log"
	ScalePercent PriceScaleMode = "percent"
)

// ErrScaleMode reports an unsupported PriceScaleMode.
var ErrScaleMode = errors.New("invalid price scale mode")

// Valid reports whether m is a supported price axis scale mode.
func (m PriceScaleMode) Valid() bool {
	return m == ScaleLinear || m == ScaleLog || m == ScalePercent
}

// PriceScaleMode returns the active price pane vertical scale mode.
func (c *Chart) PriceScaleMode() PriceScaleMode {
	c.revision.Get()
	if c.priceScaleMode == "" {
		return ScaleLinear
	}
	return c.priceScaleMode
}

// SetPriceScaleMode switches the price pane between linear, logarithmic, and
// percentage axis modes without mutating stored OHLCV or drawing coordinates.
func (c *Chart) SetPriceScaleMode(mode PriceScaleMode) error {
	if !mode.Valid() {
		return ErrScaleMode
	}
	if c.PriceScaleMode() == mode {
		return nil
	}
	c.priceScaleMode = mode
	c.clearManualScale(PricePane)
	c.invalidate()
	return nil
}

func paddedPriceRange(low, high, precision float64, mode PriceScaleMode, percentBase float64) chartcore.PriceScale {
	if !chartcore.Finite(low) || !chartcore.Finite(high) {
		return chartcore.PriceScale{Low: 0, High: 1}
	}
	if mode == ScaleLog && low > 0 && high > 0 {
		logLow, logHigh := math.Log10(low), math.Log10(high)
		pad := (logHigh - logLow) * .08
		if pad == 0 {
			pad = .01
		}
		lo, hi := math.Pow(10, logLow-pad), math.Pow(10, logHigh+pad)
		if lo > 0 && hi > lo && chartcore.Finite(lo) && chartcore.Finite(hi) {
			return chartcore.PriceScale{Low: lo, High: hi, Mode: chartcore.ScaleModeLog}
		}
	}
	s := paddedRange(low, high, precision)
	if mode == ScalePercent && percentBase > 0 && chartcore.Finite(percentBase) {
		s.Mode = chartcore.ScaleModePercent
		s.Base = percentBase
	}
	return s
}

func (c *Chart) axisPriceLabel(scale chartcore.PriceScale, value float64) string {
	if scale.Mode == chartcore.ScaleModePercent && scale.Base > 0 && chartcore.Finite(scale.Base) {
		pct := (value/scale.Base - 1) * 100
		if !chartcore.Finite(pct) {
			return "—"
		}
		if math.Abs(pct) < 0.005 {
			return "0.00%"
		}
		return fmt.Sprintf("%+.2f%%", pct)
	}
	return c.price(value)
}
