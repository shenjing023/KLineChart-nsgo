package scene

import (
	"math"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/model"
)

// ScaleMode selects vertical value projection.
type ScaleMode = model.ScaleMode

const (
	// ScaleLinear maps values linearly.
	ScaleLinear = model.ScaleLinear
	// ScaleLog maps positive values logarithmically, falling back to linear when Low <= 0.
	ScaleLog = model.ScaleLog
	// ScalePercent displays percentage change relative to Base.
	ScalePercent = model.ScalePercent
)

// Bounds holds an explicit vertical interval [Low, High].
type Bounds = model.Bounds

// PriceScale maps domain values to pane Y coordinates and back.
type PriceScale struct {
	Low  float64
	High float64
	Mode ScaleMode
	Base float64
}

// IsLog reports whether logarithmic projection is active for this scale.
func (p PriceScale) IsLog() bool {
	return p.Mode == ScaleLog && p.Low > 0 && p.High > p.Low && data.Finite(p.Low) && data.Finite(p.High) && math.Log10(p.High) > math.Log10(p.Low)
}

// IsPercent reports whether percentage tick formatting is active for this scale.
func (p PriceScale) IsPercent() bool {
	return p.Mode == ScalePercent && p.Base > 0 && data.Finite(p.Base)
}

// Y maps value v onto [top, bottom].
func (p PriceScale) Y(v, top, bottom float64) float64 {
	if p.High == p.Low {
		return (top + bottom) / 2
	}
	if p.IsLog() {
		if v <= 0 {
			v = p.Low * 1e-6
			if v <= 0 {
				v = math.SmallestNonzeroFloat64
			}
		}
		logLow, logHigh := math.Log10(p.Low), math.Log10(p.High)
		return top + ((logHigh-math.Log10(v))/(logHigh-logLow))*(bottom-top)
	}
	return top + ((p.High-v)/(p.High-p.Low))*(bottom-top)
}

// YProjector precomputes log mode/bounds for one render loop. It is a
// value snapshot, so PanSlab or a subsequent scale change cannot mutate it.
// Keep the original division order to preserve pixel rounding.
type YProjector struct {
	low, high, span, top, bottom, logHigh, logSpan float64
	log                                            bool
}

// ProjectY prepares immutable projection constants for a pane-local render loop.
func (p PriceScale) ProjectY(top, bottom float64) YProjector {
	q := YProjector{low: p.Low, high: p.High, span: p.High - p.Low, top: top, bottom: bottom}
	if p.Mode == ScaleLog && p.Low > 0 && p.High > p.Low && data.Finite(p.Low) && data.Finite(p.High) {
		q.logHigh = math.Log10(p.High)
		q.logSpan = q.logHigh - math.Log10(p.Low)
		q.log = q.logSpan > 0
	}
	return q
}

// At projects one domain value to logical Y with the original arithmetic order.
func (q YProjector) At(v float64) float64 {
	if q.high == q.low {
		return (q.top + q.bottom) / 2
	}
	if q.log {
		if v <= 0 {
			v = q.low * 1e-6
			if v <= 0 {
				v = math.SmallestNonzeroFloat64
			}
		}
		return q.top + ((q.logHigh-math.Log10(v))/q.logSpan)*(q.bottom-q.top)
	}
	return q.top + ((q.high-v)/q.span)*(q.bottom-q.top)
}

// ValueAt maps logical Y coordinate y on [top, bottom] back to a domain value.
func (p PriceScale) ValueAt(y, top, bottom float64) float64 {
	if bottom == top {
		return p.High
	}
	if p.IsLog() {
		logLow, logHigh := math.Log10(p.Low), math.Log10(p.High)
		logV := logHigh - ((y-top)/(bottom-top))*(logHigh-logLow)
		return math.Pow(10, logV)
	}
	return p.High - ((y-top)/(bottom-top))*(p.High-p.Low)
}

// PadBounds applies standard vertical padding around [low, high].
func PadBounds(low, high float64, pinZero bool, precision int) (float64, float64) {
	if !data.Finite(low) || !data.Finite(high) || low > high {
		return 0, 1
	}
	if pinZero {
		if low > 0 {
			low = 0
		}
		if high < 0 {
			high = 0
		}
		span := high - low
		pad := span * 0.08
		if pad == 0 {
			pad = max(1.0, math.Pow10(-max(0, min(12, precision))))
		}
		if low == 0 {
			return 0, high + pad
		}
		if high == 0 {
			return low - pad, 0
		}
		return low - pad, high + pad
	}
	pad := (high - low) * 0.08
	if pad == 0 {
		pad = max(math.Abs(low)*0.01, math.Pow10(-max(0, min(12, precision))))
	}
	return low - pad, high + pad
}

// PriceTicks returns at most limit readable ticks in [scale.Low, scale.High] without heap allocation.
func PriceTicks(scale PriceScale, limit int, minStep float64) (ticks [5]float64, count int) {
	low, high := scale.Low, scale.High
	if limit <= 0 || !data.Finite(low) || !data.Finite(high) || low > high {
		return
	}
	if scale.IsLog() {
		return logPriceTicks(low, high, min(limit, len(ticks)), minStep)
	}
	if scale.IsPercent() {
		return percentPriceTicks(low, high, scale.Base, min(limit, len(ticks)))
	}
	return linearPriceTicks(low, high, limit, minStep)
}

func logPriceTicks(low, high float64, limit int, minStep float64) (ticks [5]float64, count int) {
	if limit == 1 || low == high {
		ticks[0] = math.Pow(10, (math.Log10(low)+math.Log10(high))/2)
		return ticks, 1
	}
	logLow, logHigh := math.Log10(low), math.Log10(high)
	span := logHigh - logLow
	if span < 0.6 {
		return linearPriceTicks(low, high, limit, minStep)
	}
	minExp := int(math.Floor(logLow))
	maxExp := int(math.Ceil(logHigh))
	multipliers := []float64{1, 2, 5}
	if span > 2.5 {
		multipliers = []float64{1}
	}
	var cands [64]float64
	nCand := 0
	for exp := minExp; exp <= maxExp && nCand < len(cands); exp++ {
		decade := math.Pow10(exp)
		for _, m := range multipliers {
			if nCand >= len(cands) {
				break
			}
			v := m * decade
			if v >= low && v <= high && data.Finite(v) {
				cands[nCand] = v
				nCand++
			}
		}
	}
	if nCand >= 2 {
		if nCand <= limit {
			for i := range nCand {
				ticks[count] = cands[i]
				count++
			}
			return
		}
		for i := range limit {
			idx := i * (nCand - 1) / (limit - 1)
			v := cands[idx]
			if count == 0 || v > ticks[count-1] {
				ticks[count] = v
				count++
			}
		}
		return
	}
	for i := range limit {
		frac := float64(i+1) / float64(limit+1)
		v := math.Pow(10, logLow+span*frac)
		if data.Finite(v) && v >= low && v <= high {
			ticks[count] = v
			count++
		}
	}
	if count == 0 {
		ticks[0] = math.Pow(10, (logLow+logHigh)/2)
		return ticks, 1
	}
	return
}

func percentPriceTicks(low, high, base float64, limit int) (ticks [5]float64, count int) {
	pLow := (low/base - 1) * 100
	pHigh := (high/base - 1) * 100
	if !data.Finite(pLow) || !data.Finite(pHigh) || pLow > pHigh {
		return linearPriceTicks(low, high, limit, 0)
	}
	pTicks, n := linearPriceTicks(pLow, pHigh, limit, 0)
	for i := range n {
		v := base * (1 + pTicks[i]/100)
		if data.Finite(v) {
			v = min(high, max(low, v))
			if count == 0 || v > ticks[count-1] {
				ticks[count] = v
				count++
			}
		}
	}
	if count == 0 {
		ticks[0] = min(high, max(low, base))
		return ticks, 1
	}
	return
}

func linearPriceTicks(low, high float64, limit int, minStep float64) (ticks [5]float64, count int) {
	center := 0 + min(high, max(low, low/2+high/2))
	if limit == 1 || low == high {
		ticks[0] = center
		return ticks, 1
	}
	limit = min(limit, len(ticks))
	target := (high - low) / float64(limit)
	if data.Finite(minStep) {
		target = max(target, minStep)
	} else {
		minStep = 0
	}
	if target > 0 && data.Finite(target) {
		base := math.Pow10(int(math.Floor(math.Log10(target))))
		if base > 0 && data.Finite(base) {
			unit := target / base
			lower, step := 0.5*base, 10*base
			for _, nice := range [...]float64{1, 2, 2.5, 5} {
				if unit <= nice {
					step = nice * base
					break
				}
				lower = nice * base
			}
			ticks, count = priceGrid(low, high, step, limit)
			if count < 2 && lower >= minStep && lower < step {
				if dense, n := priceGrid(low, high, lower, limit); n > count {
					ticks, count = dense, n
				}
			}
		}
	}
	if count == 0 {
		ticks[0] = center
		return ticks, 1
	}
	return
}

func priceGrid(low, high, step float64, limit int) (ticks [5]float64, count int) {
	if step <= 0 || !data.Finite(step) {
		return
	}
	first, last := math.Ceil(low/step), math.Floor(high/step)
	if !data.Finite(first) || !data.Finite(last) || first > last {
		return
	}
	if extra := last - first + 1 - float64(limit); data.Finite(extra) && extra > 0 {
		first += math.Floor(extra / 2)
	}
	for i := range limit {
		v := (first + float64(i)) * step
		if !data.Finite(v) || v > high || (count > 0 && v <= ticks[count-1]) {
			break
		}
		if v >= low {
			ticks[count] = 0 + v
			count++
		}
	}
	return
}
