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

// shiftedMoments keeps a local reference. The accumulated magnitudes bound
// rounding error even after an outlier has left the window: the bound accounts
// for every addition/removal since rebuilding, not just the current sum.
type shiftedMoments struct {
	ref, sum, squares, magSquares float64
}

func (m *shiftedMoments) add(v, sign float64) {
	d := v - m.ref
	q := d * d
	m.sum += sign * d
	m.squares += sign * q
	m.magSquares += q
	if q == 0 && d != 0 {
		m.magSquares = math.Inf(1)
	}
}

func (m *shiftedMoments) replace(old, v float64) {
	a, b := old-m.ref, v-m.ref
	aa, bb := a*a, b*b
	m.sum += b - a
	m.squares += bb - aa
	m.magSquares += aa + bb
	if (aa == 0 && a != 0) || (bb == 0 && b != 0) {
		m.magSquares = math.Inf(1)
	}
}

func (m shiftedMoments) result(n int) (float64, float64, bool) {
	f := float64(n)
	d := m.sum / f
	mean := m.ref + d
	q := m.squares / f
	variance := q - d*d
	history := m.magSquares / f
	// At most 2*4096+2000 shifted operations between rebuilds.
	// Their squared magnitudes bound the variance error (including
	// cancellation when a past extreme is removed). Cauchy-Schwarz
	// similarly bounds the absolute error of the shifted sum by the
	// root of the accumulated squared magnitudes. These conservative
	// fixed guards avoid computing an expensive error estimate per row.
	if !(variance >= history*1e-3 && variance <= math.MaxFloat64 &&
		mean*mean >= history*1e-6 && math.Abs(mean) <= math.MaxFloat64) {
		return 0, 0, false
	}
	if variance < 0x1p-1022 && (m.sum != 0 || m.magSquares != 0) {
		return 0, 0, false
	}
	return mean, math.Sqrt(variance), true
}

// exactMoments is a bounded, incremental fallback for ill-conditioned windows.
// Binary64 values are integer multiples of 2^-1074. Both sum and sum of
// squares are exact; n*sumSquares-sum² forms population variance without
// cancellation before the floating-point square root. No per-window rescan.
type exactMoments struct {
	sum, squares, term, square, n, numerator big.Int
	v, divisor                               big.Float
}

func (m *exactMoments) add(v float64, sign int) {
	u := math.Float64bits(v)
	shift := int((u >> 52) & 0x7ff)
	mantissa := u & ((1 << 52) - 1)
	if shift > 0 {
		mantissa |= 1 << 52
		shift--
	}
	m.term.SetUint64(mantissa)
	m.term.Lsh(&m.term, uint(shift))
	m.square.Mul(&m.term, &m.term)
	if (u>>63 != 0) != (sign < 0) {
		m.term.Neg(&m.term)
	}
	m.sum.Add(&m.sum, &m.term)
	if sign < 0 {
		m.squares.Sub(&m.squares, &m.square)
	} else {
		m.squares.Add(&m.squares, &m.square)
	}
}

func (m *exactMoments) result(n int) (float64, float64) {
	// 2304 bits cover the complete scaled binary64 mean plus division.
	m.divisor.SetPrec(2304).SetInt64(int64(n))
	m.v.SetPrec(2304).SetInt(&m.sum)
	m.v.SetMantExp(&m.v, -1074)
	m.v.Quo(&m.v, &m.divisor)
	mean, _ := m.v.Float64()

	m.n.SetInt64(int64(n))
	m.numerator.Mul(&m.squares, &m.n)
	m.square.Mul(&m.sum, &m.sum)
	m.numerator.Sub(&m.numerator, &m.square)
	m.v.SetPrec(256).SetInt(&m.numerator)
	m.v.Sqrt(&m.v)
	m.v.SetMantExp(&m.v, -1074)
	m.v.Quo(&m.v, &m.divisor)
	std, _ := m.v.Float64()
	return mean, std
}

// ringWelford maintains bounded rolling work. A periodic rebuild suppresses
// ordinary drift. One early recovery per period is allowed; repeated or
// intrinsically ill-conditioned windows switch to exact rolling moments.
type ringWelford struct {
	period, pos, count, steps, sinceRecovery int
	buf                                      []float64
	m                                        shiftedMoments
	exact                                    *exactMoments
}

func newRingWelford(period int) ringWelford {
	return ringWelford{period: period, buf: make([]float64, period), sinceRecovery: period}
}
func (r *ringWelford) reset() {
	r.pos, r.count, r.steps = 0, 0, 0
	r.sinceRecovery = r.period
	r.m = shiftedMoments{}
	r.exact = nil
}
func (r *ringWelford) rebuild() {
	r.m = shiftedMoments{ref: r.buf[0]}
	for _, v := range r.buf[:r.count] {
		r.m.add(v, 1)
	}
	r.steps = 0
}
func (r *ringWelford) push(v float64) (float64, float64, bool) {
	if !data.Finite(v) {
		r.reset()
		return math.NaN(), math.NaN(), false
	}
	if r.count == 0 {
		r.m.ref = v
	}
	full := r.count == r.period
	if full {
		old := r.buf[r.pos]
		if r.exact != nil {
			r.exact.add(old, -1)
		} else {
			r.m.replace(old, v)
		}
	} else {
		r.count++
	}
	r.buf[r.pos] = v
	r.pos++
	if r.pos == r.period {
		r.pos = 0
	}
	if r.exact != nil {
		r.exact.add(v, 1)
		r.steps++
		// Inspect at most once per completed window. A transient outlier must
		// not make an otherwise normal remaining series permanently expensive.
		if r.steps >= r.period {
			r.rebuild()
			if mean, std, ok := r.m.result(r.period); ok {
				r.exact = nil
				r.sinceRecovery = r.period
				return mean, std, true
			}
		}
		mean, std := r.exact.result(r.period)
		return mean, std, true
	}
	if !full {
		r.m.add(v, 1)
	}
	if r.count < r.period {
		return math.NaN(), math.NaN(), false
	}
	r.steps++
	if r.sinceRecovery < r.period {
		r.sinceRecovery++
	}
	if r.steps >= reanchorInterval {
		r.rebuild()
	}
	if mean, std, ok := r.m.result(r.period); ok {
		return mean, std, true
	}
	if r.sinceRecovery >= r.period {
		r.rebuild()
		r.sinceRecovery = 0
		if mean, std, ok := r.m.result(r.period); ok {
			return mean, std, true
		}
	}
	r.steps = 0
	r.exact = new(exactMoments)
	for _, x := range r.buf {
		r.exact.add(x, 1)
	}
	mean, std := r.exact.result(r.period)
	return mean, std, true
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
