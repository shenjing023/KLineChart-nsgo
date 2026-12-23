package klinechart

import (
	"math"
	"time"

	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

type vwapAccum struct {
	dayKey   int
	cumPV    float64
	cumV     float64
	cumClose float64
	dayCount int
}

// vwapState lazily maintains intraday volume-weighted average prices segmented
// by natural calendar day in the chart's active timezone. When disabled, values
// stays nil so zero memory is allocated.
type vwapState struct {
	values                []float64
	tz                    *time.Location
	cur                   vwapAccum
	prev                  vwapAccum
	extent                Range
	extentValid           bool
	extentLow, extentHigh float64
}

func (v *vwapState) reset() {
	v.extentValid = false
	v.values = nil
	v.tz = nil
	v.cur = vwapAccum{}
	v.prev = vwapAccum{}
}

func vwapStep(acc *vwapAccum, b Bar, tz *time.Location) float64 {
	t := time.UnixMilli(b.Timestamp).In(tz)
	dk := t.Year()*10000 + int(t.Month())*100 + t.Day()
	if dk != acc.dayKey {
		*acc = vwapAccum{dayKey: dk}
	}
	typical := (b.High + b.Low + b.Close) / 3
	acc.cumPV += typical * b.Volume
	acc.cumV += b.Volume
	acc.cumClose += b.Close
	acc.dayCount++
	if acc.cumV > 0 {
		return acc.cumPV / acc.cumV
	}
	return acc.cumClose / float64(acc.dayCount)
}

func (v *vwapState) ensure(store *chartcore.Store, tz *time.Location) {
	if tz == nil {
		tz = time.UTC
	}
	n := store.Len()
	if len(v.values) == n && v.tz == tz {
		return
	}
	v.extentValid = false
	v.values = make([]float64, n)
	v.tz = tz
	v.cur = vwapAccum{}
	v.prev = vwapAccum{}
	for i := range n {
		if i == n-1 {
			v.prev = v.cur
		}
		v.values[i] = vwapStep(&v.cur, store.Bar(i), tz)
	}
}

func (v *vwapState) updateLast(store *chartcore.Store, tz *time.Location, appended bool) {
	if len(v.values) == 0 {
		return
	}
	if tz == nil {
		tz = time.UTC
	}
	n := store.Len()
	if n-1 < v.extent.To && n-1 >= v.extent.From {
		v.extentValid = false
	}
	if v.tz != tz || n == 0 {
		v.reset()
		return
	}
	if appended {
		if len(v.values) != n-1 {
			v.reset()
			return
		}
		v.prev = v.cur
		v.values = append(v.values, vwapStep(&v.cur, store.Bar(n-1), tz))
		return
	}
	if len(v.values) != n {
		v.reset()
		return
	}
	acc := v.prev
	v.values[n-1] = vwapStep(&acc, store.Bar(n-1), tz)
	v.cur = acc
}

func (v *vwapState) value(i int) (float64, bool) {
	if i < 0 || i >= len(v.values) {
		return 0, false
	}
	val := v.values[i]
	return val, chartcore.Finite(val)
}

// visibleExtents includes only actual visible bars and caches the most recent
// range. Repeated coordinate queries during cursor interaction never rescan
// unchanged VWAP values; a same-bar edit only invalidates a range it touches.
func (v *vwapState) visibleExtents(r Range) (float64, float64) {
	if v.extentValid && v.extent == r {
		return v.extentLow, v.extentHigh
	}
	low, high := math.Inf(1), math.Inf(-1)
	for i := max(0, r.From); i < min(len(v.values), r.To); i++ {
		if value, ok := v.value(i); ok {
			low, high = min(low, value), max(high, value)
		}
	}
	v.extent, v.extentLow, v.extentHigh, v.extentValid = r, low, high, true
	return low, high
}

// AveragePriceLineVisible reports whether the intraday VWAP line is shown.
func (c *Chart) AveragePriceLineVisible() bool {
	c.revision.Get()
	return c.averagePriceLineVisible
}

// SetAveragePriceLineVisible toggles the intraday VWAP line. When disabled,
// the lazy VWAP buffer is released to keep idle memory at zero.
func (c *Chart) SetAveragePriceLineVisible(visible bool) {
	if c.averagePriceLineVisible == visible {
		return
	}
	c.averagePriceLineVisible = visible
	if !visible {
		c.vwap.reset()
	}
	c.invalidate()
}
