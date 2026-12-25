package compute

import (
	"math"
	"math/big"
	"math/bits"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
)

const reanchorInterval = 4096

// ringSMA computes rolling simple moving averages in amortized O(1) per step
// during batch scans (ComputeRange). It periodically re-anchors to suppress drift.
type ringSMA struct {
	period     int
	periodF    float64
	buf        []float64
	pos, count int
	sum        windowSum
	exact      *exactWindowSum
	steps      int
}

func newRingSMA(period int) ringSMA {
	return ringSMA{period: period, periodF: float64(period), buf: make([]float64, period)}
}
func (r *ringSMA) reset() {
	r.pos = 0
	r.count = 0
	r.clearSum()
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
		r.sum.add(v)
	} else {
		old := r.buf[r.pos]
		r.buf[r.pos] = v
		r.pos++
		if r.pos == r.period {
			r.pos = 0
		}
		if r.exact != nil {
			r.exact.add(-old)
			r.exact.add(v)
		} else {
			// Both differencing and addition residuals must be preserved.
			// Keep the two-component common path local.
			delta, dr := twoSum(v, -old)
			hi, hr := twoSum(r.sum.hi, delta)
			r.sum.hi = hi
			if hr != 0 {
				lo, lr := twoSum(r.sum.lo, hr)
				r.sum.lo = lo
				if lr != 0 {
					r.sum.addTiny(lr)
				}
			}
			if dr != 0 {
				r.sum.addLow(dr)
			}
		}
		r.steps++
		if r.steps >= reanchorInterval {
			r.steps = 0
			r.reanchor()
		}
	}
	if r.count < r.period {
		return math.NaN(), false
	}
	if r.exact != nil {
		return r.exact.mean(r.period), true
	}
	if r.sum.lost != 0 || !data.Finite(r.sum.hi) {
		if r.sum.uncertain() {
			r.reanchor()
			if r.sum.uncertain() {
				r.exact = new(exactWindowSum)
				for _, x := range r.buf {
					r.exact.add(x)
				}
				return r.exact.mean(r.period), true
			}
		}
	}
	if r.sum.tiny == 0 {
		return (r.sum.hi + r.sum.lo) / r.periodF, true
	}
	return r.sum.value() / r.periodF, true
}
func (r *ringSMA) clearSum() { r.sum = windowSum{}; r.exact = nil }
func (r *ringSMA) reanchor() {
	r.clearSum()
	for _, x := range r.buf {
		r.sum.add(x)
	}
	r.steps = 0
}

// exactWindowSum is a rare fallback when three floating components cannot
// describe the window. Binary64 values are exact integer multiples of 2^-1074;
// maintain that integer incrementally, so even a persistently ill-conditioned
// long window need not rescan all of its values on every step.
type exactWindowSum struct {
	total, term    big.Int
	value, divisor big.Float
}

func (s *exactWindowSum) add(v float64) {
	u := math.Float64bits(v)
	shift := int((u >> 52) & 0x7ff)
	mantissa := u & ((1 << 52) - 1)
	if shift > 0 {
		mantissa |= 1 << 52
		shift--
	}
	s.term.SetUint64(mantissa)
	s.term.Lsh(&s.term, uint(shift))
	if u>>63 != 0 {
		s.term.Neg(&s.term)
	}
	s.total.Add(&s.total, &s.term)
}
func (s *exactWindowSum) mean(period int) float64 {
	// 2098 bits cover binary64 plus window count; 2304 leaves additional room
	// for division and correctly rounded final Float64 conversion.
	s.value.SetPrec(2304).SetInt(&s.total)
	s.value.SetMantExp(&s.value, -1074)
	s.divisor.SetInt64(int64(period))
	s.value.Quo(&s.value, &s.divisor)
	v, _ := s.value.Float64()
	return v
}

// windowSum retains low residuals instead of rounding the outgoing and
// incoming values together. A third limb preserves consecutive cancellations;
// if still insufficient, the discarded-error bound triggers a stable scan.
type windowSum struct{ hi, lo, tiny, lost float64 }

func twoSum(a, b float64) (float64, float64) {
	s := a + b
	z := s - a
	return s, (a - (s - z)) + (b - z)
}
func (s *windowSum) add(x float64) {
	var err float64
	s.hi, err = twoSum(s.hi, x)
	if err != 0 {
		s.addLow(err)
	}
}
func (s *windowSum) addLow(x float64) {
	var err float64
	s.lo, err = twoSum(s.lo, x)
	if err != 0 {
		s.addTiny(err)
	}
}
func (s *windowSum) addTiny(x float64) {
	var err float64
	s.tiny, err = twoSum(s.tiny, x)
	s.lost += math.Abs(err)
}
func (s windowSum) value() float64 {
	if s.tiny == 0 {
		return s.hi + s.lo
	}
	a, b := twoSum(s.hi, s.lo)
	a, c := twoSum(a, s.tiny)
	return a + (b + c)
}
func (s windowSum) uncertain() bool {
	if s.lost == 0 {
		return !data.Finite(s.hi)
	}
	v := s.value()
	return !data.Finite(v) || !data.Finite(s.lost) || s.lost >= math.Abs(v)*0x1p-54
}
func (s windowSum) mean(n int, at func(int) float64) float64 {
	if !s.uncertain() {
		return s.value() / float64(n)
	}
	// Rare ill-conditioned input: compute the mean of actual binary64 values.
	var sum, term big.Rat
	for i := 0; i < n; i++ {
		sum.Add(&sum, term.SetFloat64(at(i)))
	}
	sum.Quo(&sum, term.SetInt64(int64(n)))
	result, _ := sum.Float64()
	return result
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
