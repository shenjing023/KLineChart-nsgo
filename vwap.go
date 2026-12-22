package klinechart

import (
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
	values []float64
	tz     *time.Location
	cur    vwapAccum
	prev   vwapAccum
}

func (v *vwapState) reset() {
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
