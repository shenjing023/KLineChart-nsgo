package compute

import (
	"math"
	"math/bits"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
)

const reanchorInterval = 4096

// ringSMA computes rolling simple moving averages in amortized O(1) per step
// during batch scans (ComputeRange). It periodically re-anchors to suppress drift.
type ringSMA struct {
	period int
	buf    []float64
	pos    int
	count  int
	sum    float64
	steps  int
}

func newRingSMA(period int) ringSMA {
	return ringSMA{period: period, buf: make([]float64, period)}
}

func (r *ringSMA) reset() {
	r.pos = 0
	r.count = 0
	r.sum = 0
	r.steps = 0
}

func (r *ringSMA) push(v float64) (float64, bool) {
	if !data.Finite(v) {
		r.reset()
		return math.NaN(), false
	}
	if r.count < r.period {
		r.buf[r.pos] = v
		r.pos++
		if r.pos == r.period {
			r.pos = 0
		}
		r.count++
		r.sum += v
	} else {
		old := r.buf[r.pos]
		r.buf[r.pos] = v
		r.pos++
		if r.pos == r.period {
			r.pos = 0
		}
		r.sum += v - old
		r.steps++
		if r.steps >= reanchorInterval {
			r.steps = 0
			s := 0.0
			for _, x := range r.buf {
				s += x
			}
			r.sum = s
		}
	}
	if r.count < r.period {
		return math.NaN(), false
	}
	return r.sum / float64(r.period), true
}

// ringWelford computes rolling mean and population variance with shifted
// reference d = x - ref to prevent catastrophic cancellation on high-price
// narrow-range series (e.g. 100000 +/- 0.01). Used strictly in batch ComputeRange.
type ringWelford struct {
	period int
	buf    []float64
	pos    int
	count  int
	ref    float64
	sumD   float64
	sumD2  float64
	steps  int
}

func newRingWelford(period int) ringWelford {
	return ringWelford{period: period, buf: make([]float64, period)}
}

func (r *ringWelford) reset() {
	r.pos = 0
	r.count = 0
	r.ref = 0
	r.sumD = 0
	r.sumD2 = 0
	r.steps = 0
}

func (r *ringWelford) reanchor() {
	if r.count == 0 {
		return
	}
	mean := 0.0
	for i := range r.count {
		mean += r.buf[i]
	}
	mean /= float64(r.count)
	r.ref = mean
	sd, sd2 := 0.0, 0.0
	for i := range r.count {
		d := r.buf[i] - r.ref
		sd += d
		sd2 += d * d
	}
	r.sumD = sd
	r.sumD2 = sd2
	r.steps = 0
}

func (r *ringWelford) push(v float64) (mean, stddev float64, ok bool) {
	if !data.Finite(v) {
		r.reset()
		return math.NaN(), math.NaN(), false
	}
	if r.count == 0 {
		r.ref = v
	}
	if r.count < r.period {
		r.buf[r.pos] = v
		r.pos++
		if r.pos == r.period {
			r.pos = 0
		}
		r.count++
		d := v - r.ref
		r.sumD += d
		r.sumD2 += d * d
	} else {
		old := r.buf[r.pos]
		r.buf[r.pos] = v
		r.pos++
		if r.pos == r.period {
			r.pos = 0
		}
		dOld := old - r.ref
		dNew := v - r.ref
		r.sumD += dNew - dOld
		r.sumD2 += dNew*dNew - dOld*dOld
		r.steps++
		if r.steps >= reanchorInterval || r.sumD2 < 0 {
			r.reanchor()
		}
	}
	if r.count < r.period {
		return math.NaN(), math.NaN(), false
	}
	pf := float64(r.period)
	avgD := r.sumD / pf
	mean = r.ref + avgD
	variance := r.sumD2/pf - avgD*avgD
	if variance < 0 {
		// Re-anchor and compute exact two-pass variance when rounding dips below zero.
		r.reanchor()
		avgD = r.sumD / pf
		mean = r.ref + avgD
		variance = max(0, r.sumD2/pf-avgD*avgD)
	}
	return mean, math.Sqrt(variance), true
}

type dequeItem struct {
	idx int
	val float64
}

// monotonicDeque maintains a sliding-window max or min in amortized O(1)
// during batch scans (ComputeRange). Never used across in-place tail replacements.
type monotonicDeque struct {
	isMax             bool
	items             []dequeItem
	head, count, mask int
}

func newMonotonicDeque(isMax bool, capHint int) monotonicDeque {
	capacity := 1 << bits.Len(uint(max(1, capHint)-1))
	return monotonicDeque{isMax: isMax, items: make([]dequeItem, capacity), mask: capacity - 1}
}
func (q *monotonicDeque) reset() { q.head, q.count = 0, 0 }
func (q *monotonicDeque) push(idx int, val float64, windowStart int) float64 {
	for q.count > 0 && q.items[q.head].idx < windowStart {
		q.head = (q.head + 1) & q.mask
		q.count--
	}
	for q.count > 0 {
		tail := (q.head + q.count - 1) & q.mask
		old := q.items[tail].val
		if (q.isMax && old > val) || (!q.isMax && old < val) {
			break
		}
		q.count--
	}
	// Each caller sizes the ring for its maximum window. Guard malformed
	// internal hints with a preserving growth path rather than overwriting.
	if q.count == len(q.items) {
		next := make([]dequeItem, len(q.items)*2)
		for i := 0; i < q.count; i++ {
			next[i] = q.items[(q.head+i)&q.mask]
		}
		q.items = next
		q.head = 0
		q.mask = len(next) - 1
	}
	q.items[(q.head+q.count)&q.mask] = dequeItem{idx, val}
	q.count++
	return q.items[q.head].val
}
