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
