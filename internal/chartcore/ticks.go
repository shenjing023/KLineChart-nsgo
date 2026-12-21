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
	center := min(high, max(low, low/2+high/2))
	if limit == 1 || low == high {
		ticks[0] = center
		return ticks, 1
	}
	limit = min(limit, len(ticks))
	target := (high - low) / float64(limit-1)
	if Finite(minStep) {
		target = max(target, minStep)
	}
	if target > 0 && Finite(target) {
		base := math.Pow(10, math.Floor(math.Log10(target)))
		if base > 0 && Finite(base) {
			unit := target / base
			step := 10 * base
			for _, nice := range [...]float64{1, 2, 2.5, 5} {
				if unit <= nice {
					step = nice * base
					break
				}
			}
			if step > 0 && Finite(step) {
				first := math.Ceil(low / step)
				for i := 0; i < limit; i++ {
					v := (first + float64(i)) * step
					if !Finite(v) || v > high || (count > 0 && v <= ticks[count-1]) {
						break
					}
					if v >= low {
						ticks[count] = 0 + v // avoid "-0" on the axis
						count++
					}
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
