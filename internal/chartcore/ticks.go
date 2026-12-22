package chartcore

import "math"

// PriceTicks returns at most limit in-range ticks on a human-readable grid.
// Integer-indexed candidates bound work even when a tick is smaller than
// one ULP at the axis magnitude; the fallback requires no continuation.
func PriceTicks(scale PriceScale, limit int, minStep float64) (ticks [5]float64, count int) {
	low, high := scale.Low, scale.High
	if limit <= 0 || !Finite(low) || !Finite(high) || low > high {
		return
	}
	if scale.isLog() {
		return logPriceTicks(low, high, min(limit, len(ticks)), minStep)
	}
	if scale.isPercent() {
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
	// Choose nice multipliers based on decade span so ticks fit comfortably.
	multipliers := []float64{1, 2, 5}
	if span > 2.5 {
		multipliers = []float64{1}
	}
	var cands []float64
	for exp := minExp; exp <= maxExp && len(cands) < 64; exp++ {
		decade := math.Pow10(exp)
		for _, m := range multipliers {
			v := m * decade
			if v >= low && v <= high && Finite(v) {
				cands = append(cands, v)
			}
		}
	}
	if len(cands) >= 2 {
		if len(cands) <= limit {
			for _, v := range cands {
				ticks[count] = v
				count++
			}
			return
		}
		for i := range limit {
			idx := i * (len(cands) - 1) / (limit - 1)
			v := cands[idx]
			if count == 0 || v > ticks[count-1] {
				ticks[count] = v
				count++
			}
		}
		return
	}
	// Fallback: evenly spaced in log10 space.
	for i := range limit {
		frac := float64(i+1) / float64(limit+1)
		v := math.Pow(10, logLow+span*frac)
		if Finite(v) && v >= low && v <= high {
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
	if !Finite(pLow) || !Finite(pHigh) || pLow > pHigh {
		return linearPriceTicks(low, high, limit, 0)
	}
	pTicks, n := linearPriceTicks(pLow, pHigh, limit, 0)
	for i := range n {
		v := base * (1 + pTicks[i]/100)
		if Finite(v) {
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
	if Finite(minStep) {
		target = max(target, minStep)
	} else {
		minStep = 0
	}
	if target > 0 && Finite(target) {
		base := math.Pow(10, math.Floor(math.Log10(target)))
		if base > 0 && Finite(base) {
			// Divide by the label budget, not one fewer: the grid is
			// clipped to the domain, so neither edge is necessarily a tick.
			unit := target / base
			lower, step := .5*base, 10*base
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
	if step <= 0 || !Finite(step) {
		return
	}
	first, last := math.Ceil(low/step), math.Floor(high/step)
	if !Finite(first) || !Finite(last) || first > last {
		return
	}
	// In an aligned interval there can be one extra candidate, or more
	// when using the smaller fallback step. Center the bounded selection
	// instead of dropping every extra tick from the upper edge.
	if extra := last - first + 1 - float64(limit); Finite(extra) && extra > 0 {
		first += math.Floor(extra / 2)
	}
	for i := 0; i < limit; i++ {
		v := (first + float64(i)) * step
		if !Finite(v) || v > high || (count > 0 && v <= ticks[count-1]) {
			break
		}
		if v >= low {
			ticks[count] = 0 + v
			count++
		}
	}
	return
}
