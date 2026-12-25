package compute

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
)

var defaultPlotColors = [8]uint32{
	0xf4bb67ff,
	0x73b7faff,
	0xc9a4f7ff,
	0x52c41aff,
	0xff7875ff,
	0x36cfc9ff,
	0xffa940ff,
	0xf759abff,
}

func lineOutputs(names ...string) []OutputSpec {
	out := make([]OutputSpec, len(names))
	for i, name := range names {
		out[i] = OutputSpec{
			Name:         name,
			Kind:         PlotLine,
			DefaultColor: defaultPlotColors[i%len(defaultPlotColors)],
			LineWidth:    1,
		}
	}
	return out
}

func formatLabel(prefix string, periods ...int) string {
	var b strings.Builder
	b.WriteString(prefix)
	b.WriteString(" (")
	for i, p := range periods {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(p))
	}
	b.WriteByte(')')
	return b.String()
}

func validatePeriods(periods []int) ([]int, int, error) {
	if len(periods) == 0 || len(periods) > 8 {
		return nil, 0, ErrInvalidSpec
	}
	out := make([]int, len(periods))
	maxP := 0
	for i, p := range periods {
		if p < 1 || p > 2000 {
			return nil, 0, ErrInvalidSpec
		}
		for j := range i {
			if out[j] == p {
				return nil, 0, ErrInvalidSpec
			}
		}
		out[i] = p
		if p > maxP {
			maxP = p
		}
	}
	return out, maxP, nil
}

func periodNames(prefix string, periods []int) []string {
	names := make([]string, len(periods))
	for i, p := range periods {
		names[i] = prefix + strconv.Itoa(p)
	}
	return names
}

type periodSlot struct {
	period int
	slot   int
}

func sortedSlots(periods []int) []periodSlot {
	slots := make([]periodSlot, len(periods))
	for i, p := range periods {
		slots[i] = periodSlot{period: p, slot: i}
	}
	slices.SortFunc(slots, func(a, b periodSlot) int { return a.period - b.period })
	return slots
}

func wilderSmooth(acc, val float64, count, period int) float64 {
	if count <= period {
		acc += val
		if count == period {
			acc /= float64(period)
		}
		return acc
	}
	return acc + (val-acc)/float64(period)
}

// statefulKernel hosts 2-row checkpoint rollback/advance for pure-value-struct stateful indicators.
type statefulKernel[S any] struct {
	minLen int
	useSrc bool
	step   func(st *S, ctx Context, src *data.Store, inputs []SeriesView, out *OutputStore, row int)
	prev   S
	cur    S
}

func (k *statefulKernel[S]) seriesLen(src *data.Store, inputs []SeriesView) int {
	if k.useSrc {
		return src.Len()
	}
	return inputs[0].Len()
}

func (k *statefulKernel[S]) ComputeRange(ctx Context, src *data.Store, inputs []SeriesView, out *OutputStore, from, to int, _ bool) {
	n := k.seriesLen(src, inputs)
	if n == 0 || from >= to {
		return
	}
	var zero S
	k.prev = zero
	k.cur = zero
	for i := range n {
		if i == n-1 {
			k.prev = k.cur
		}
		k.step(&k.cur, ctx, src, inputs, out, i)
	}
}

func (k *statefulKernel[S]) UpdateTail(ctx Context, src *data.Store, inputs []SeriesView, out *OutputStore, appended bool) {
	n := k.seriesLen(src, inputs)
	if n < max(1, k.minLen) {
		return
	}
	if appended {
		k.prev = k.cur
	} else {
		k.cur = k.prev
	}
	k.step(&k.cur, ctx, src, inputs, out, n-1)
}

type maKernel struct {
	periods []int
	slots   []periodSlot
	maxP    int
}

// ComputeRange shares a compensated prefix for multiple periods of the
// same source. Each snapshot carries both limbs of the exact prefix; output
// uses their difference. If a prefix requires more than two limbs, leave
// the optional fast path and use independently anchored rings.
func (k *maKernel) ComputeRange(ctx Context, src *data.Store, inputs []SeriesView, out *OutputStore, from, to int, fresh bool) {
	if len(k.periods) < 2 {
		k.computeRingRange(ctx, src, inputs, out, from, to, fresh)
		return
	}
	in := inputs[0]
	from = max(0, from)
	to = min(in.Len(), to)
	if from >= to {
		return
	}
	type prefix struct{ hi, lo float64 }
	hist := make([]prefix, k.maxP+1)
	var sumHi, sumLo float64
	count, pos := 0, 0
	cursor := in.cursor()
	nan := math.NaN()
	for i := max(0, from-k.maxP+1); i < to; i++ {
		x := cursor.at(i)
		if !data.Finite(x) {
			sumHi, sumLo = 0, 0
			count, pos = 0, 0
			hist[0] = prefix{}
			if i >= from {
				for pIdx := range k.periods {
					out.Set(i, pIdx, nan)
				}
			}
			continue
		}
		var highResidual, lowResidual float64
		sumHi, highResidual = twoSum(sumHi, x)
		sumLo, lowResidual = twoSum(sumLo, highResidual)
		if lowResidual != 0 || !data.Finite(sumHi) {
			k.computeRingRange(ctx, src, inputs, out, max(i, from), to, fresh)
			return
		}
		count++
		pos++
		if pos == len(hist) {
			pos = 0
		}
		hist[pos] = prefix{sumHi, sumLo}
		if i < from {
			continue
		}
		for idx, p := range k.periods {
			if count < p {
				out.Set(i, idx, nan)
				continue
			}
			prev := pos - p
			if prev < 0 {
				prev += len(hist)
			}
			old := hist[prev]
			hi, hr := twoSum(sumHi, -old.hi)
			lo, lr := twoSum(sumLo, -old.lo)
			if hr != 0 || lr != 0 {
				var d windowSum
				d.add(hi)
				d.add(lo)
				d.add(hr)
				d.add(lr)
				out.Set(i, idx, d.mean(p, func(j int) float64 { return in.At(i - p + 1 + j) }))
			} else {
				out.Set(i, idx, (hi+lo)/float64(p))
			}
		}
	}
}

func (k *maKernel) computeRingRange(_ Context, _ *data.Store, inputs []SeriesView, out *OutputStore, from, to int, _ bool) {
	in := inputs[0]
	cursor := in.cursor()
	n := in.Len()
	if from < 0 {
		from = 0
	}
	if to > n {
		to = n
	}
	if from >= to {
		return
	}
	rings := make([]ringSMA, len(k.periods))
	for pIdx, p := range k.periods {
		rings[pIdx] = newRingSMA(p)
	}
	scanStart := max(0, from-k.maxP+1)
	nan := math.NaN()
	for i := scanStart; i < to; i++ {
		x := cursor.at(i)
		if i < from {
			for pIdx := range rings {
				_, _ = rings[pIdx].push(x)
			}
			continue
		}
		for pIdx := range rings {
			v, ok := rings[pIdx].push(x)
			if ok {
				out.Set(i, pIdx, v)
			} else {
				out.Set(i, pIdx, nan)
			}
		}
	}
}

// UpdateTail uses the same two-limb exact-prefix criterion as the batch
// scan. An unrepresentable low residual restarts the unchanged compensated
// scan; it does not discard low bits or adjust the precision standard.
func (k *maKernel) UpdateTail(ctx Context, src *data.Store, inputs []SeriesView, out *OutputStore, appended bool) {
	in := inputs[0]
	n := in.Len()
	if n == 0 {
		return
	}
	limit := min(n, k.maxP)
	var hi, lo float64
	j := 0
	for step := 1; step <= limit && j < len(k.slots); step++ {
		x := in.At(n - step)
		if !data.Finite(x) {
			return
		}
		var hr, lr float64
		hi, hr = twoSum(hi, x)
		lo, lr = twoSum(lo, hr)
		if lr != 0 || !data.Finite(hi) {
			k.updateTailCompensated(ctx, src, inputs, out, appended)
			return
		}
		if k.slots[j].period == step {
			out.Set(n-1, k.slots[j].slot, (hi+lo)/float64(step))
			j++
		}
	}
}

func (k *maKernel) updateTailCompensated(_ Context, _ *data.Store, inputs []SeriesView, out *OutputStore, _ bool) {
	in := inputs[0]
	n := in.Len()
	if n == 0 {
		return
	}
	limit := min(n, k.maxP)
	var sum windowSum
	j := 0
	for step := 1; step <= limit && j < len(k.slots); step++ {
		x := in.At(n - step)
		if !data.Finite(x) {
			return
		}
		sum.add(x)
		if k.slots[j].period == step {
			out.Set(n-1, k.slots[j].slot, sum.mean(step, func(i int) float64 { return in.At(n - 1 - i) }))
			j++
		}
	}
}

// NewMA constructs a multi-period simple moving average node on input (default InputClose).
func NewMA(id NodeID, input InputRef, periods ...int) (NodeSpec, error) {
	ps, maxP, err := validatePeriods(periods)
	if err != nil {
		return NodeSpec{}, err
	}
	slots := sortedSlots(ps)
	return NodeSpec{
		ID:                 id,
		Label:              formatLabel("MA", ps...),
		Inputs:             []InputRef{input},
		Outputs:            lineOutputs(periodNames("MA", ps)...),
		Lookback:           maxP,
		Stateful:           false,
		IncrementalPrepend: true,
		Factory: func() Kernel {
			return &maKernel{periods: ps, slots: slots, maxP: maxP}
		},
	}, nil
}

// NewVOLMA constructs a multi-period volume moving average node.
func NewVOLMA(id NodeID, periods ...int) (NodeSpec, error) {
	ps, maxP, err := validatePeriods(periods)
	if err != nil {
		return NodeSpec{}, err
	}
	slots := sortedSlots(ps)
	return NodeSpec{
		ID:                 id,
		Label:              formatLabel("VOL-MA", ps...),
		Inputs:             []InputRef{{Kind: InputVolume}},
		Outputs:            lineOutputs(periodNames("VOLMA", ps)...),
		Lookback:           maxP,
		Stateful:           false,
		IncrementalPrepend: true,
		Factory: func() Kernel {
			return &maKernel{periods: ps, slots: slots, maxP: maxP}
		},
	}, nil
}

type emaCheckpoint struct {
	emas  []float64
	count int
}

func (c *emaCheckpoint) copyFrom(src *emaCheckpoint) {
	copy(c.emas, src.emas)
	c.count = src.count
}

type emaKernel struct {
	periods []int
	alphas  []float64
	prev    emaCheckpoint
	cur     emaCheckpoint
}

func (k *emaKernel) step(st *emaCheckpoint, price float64, out *OutputStore, row int) {
	if !data.Finite(price) {
		return
	}
	n := st.count
	for i, p := range k.periods {
		ema := st.emas[i]
		if n == 0 {
			ema = price
		}
		ema += (price - ema) * k.alphas[i]
		st.emas[i] = ema
		if n+1 >= p {
			out.Set(row, i, ema)
		}
	}
	st.count = n + 1
}

func (k *emaKernel) ComputeRange(_ Context, _ *data.Store, inputs []SeriesView, out *OutputStore, from, to int, _ bool) {
	in := inputs[0]
	cursor := in.cursor()
	n := in.Len()
	if n == 0 || from >= to {
		return
	}
	k.cur.count = 0
	k.prev.count = 0
	for i := range n {
		if i == n-1 {
			k.prev.copyFrom(&k.cur)
		}
		k.step(&k.cur, cursor.at(i), out, i)
	}
}

func (k *emaKernel) UpdateTail(_ Context, _ *data.Store, inputs []SeriesView, out *OutputStore, appended bool) {
	in := inputs[0]
	n := in.Len()
	if n == 0 {
		return
	}
	if appended {
		k.prev.copyFrom(&k.cur)
	} else {
		k.cur.copyFrom(&k.prev)
	}
	k.step(&k.cur, in.At(n-1), out, n-1)
}

// NewEMA constructs a multi-period exponential moving average node on input.
func NewEMA(id NodeID, input InputRef, periods ...int) (NodeSpec, error) {
	ps, _, err := validatePeriods(periods)
	if err != nil {
		return NodeSpec{}, err
	}
	alphas := make([]float64, len(ps))
	for i, p := range ps {
		alphas[i] = 2.0 / float64(p+1)
	}
	return NodeSpec{
		ID:       id,
		Label:    formatLabel("EMA", ps...),
		Inputs:   []InputRef{input},
		Outputs:  lineOutputs(periodNames("EMA", ps)...),
		Lookback: 1,
		Stateful: true,
		Factory: func() Kernel {
			return &emaKernel{
				periods: ps,
				alphas:  alphas,
				prev:    emaCheckpoint{emas: make([]float64, len(ps))},
				cur:     emaCheckpoint{emas: make([]float64, len(ps))},
			}
		},
	}, nil
}

type macdCheckpoint struct {
	fast  float64
	slow  float64
	sig   float64
	count int
}

// NewMACD constructs a parameterized MACD node on input.
func NewMACD(id NodeID, input InputRef, fast, slow, signal int) (NodeSpec, error) {
	if fast < 1 || slow <= fast || slow > 500 || signal < 1 || signal > 500 {
		return NodeSpec{}, ErrInvalidSpec
	}
	fastAlpha := 2.0 / float64(fast+1)
	slowAlpha := 2.0 / float64(slow+1)
	sigAlpha := 2.0 / float64(signal+1)
	diffWarm := slow - 1
	sigWarm := slow + signal - 2
	return NodeSpec{
		ID:       id,
		Label:    formatLabel("MACD", fast, slow, signal),
		Inputs:   []InputRef{input},
		Lookback: 1,
		Stateful: true,
		Outputs: []OutputSpec{
			{Name: "DIF", Kind: PlotLine, DefaultColor: 0xf4bb67ff, LineWidth: 1},
			{Name: "DEA", Kind: PlotLine, DefaultColor: 0x73b7faff, LineWidth: 1},
			{Name: "MACD", Kind: PlotHistogram, DefaultColor: 0xf47578cc, NegativeColor: 0x38bc95cc, LineWidth: 1},
		},
		Factory: func() Kernel {
			return &statefulKernel[macdCheckpoint]{
				step: func(st *macdCheckpoint, _ Context, _ *data.Store, inputs []SeriesView, out *OutputStore, row int) {
					price := inputs[0].At(row)
					if !data.Finite(price) {
						return
					}
					f, sl, sig, count := st.fast, st.slow, st.sig, st.count
					if count == 0 {
						f, sl, sig = price, price, 0
					}
					f += (price - f) * fastAlpha
					sl += (price - sl) * slowAlpha
					diff := f - sl
					sig += (diff - sig) * sigAlpha
					st.fast, st.slow, st.sig, st.count = f, sl, sig, count+1
					if count >= diffWarm {
						out.Set(row, 0, diff)
					}
					if count >= sigWarm {
						out.Set(row, 1, sig)
						out.Set(row, 2, 2*(diff-sig))
					}
				},
			}
		},
	}, nil
}

type bollKernel struct {
	period int
	mult   float64
}

func (k *bollKernel) ComputeRange(_ Context, _ *data.Store, inputs []SeriesView, out *OutputStore, from, to int, _ bool) {
	in := inputs[0]
	cursor := in.cursor()
	n := in.Len()
	if from < 0 {
		from = 0
	}
	if to > n {
		to = n
	}
	if from >= to {
		return
	}
	rw := newRingWelford(k.period)
	scanStart := max(0, from-k.period+1)
	nan := math.NaN()
	for i := scanStart; i < to; i++ {
		avg, std, ok := rw.push(cursor.at(i))
		if i < from {
			continue
		}
		if ok {
			band := k.mult * std
			out.Set(i, 0, avg)
			out.Set(i, 1, avg+band)
			out.Set(i, 2, avg-band)
		} else {
			out.Set(i, 0, nan)
			out.Set(i, 1, nan)
			out.Set(i, 2, nan)
		}
	}
}

func (k *bollKernel) UpdateTail(_ Context, _ *data.Store, inputs []SeriesView, out *OutputStore, _ bool) {
	in := inputs[0]
	n := in.Len()
	if n < k.period {
		return
	}
	start := n - k.period
	m := shiftedMoments{ref: in.At(start)}
	for i := start; i < n; i++ {
		x := in.At(i)
		if !data.Finite(x) {
			return
		}
		m.add(x, 1)
	}
	avg, std, ok, meanOK := m.result(k.period)
	if !ok {
		var exact exactMoments
		for i := start; i < n; i++ {
			exact.add(in.At(i), 1)
		}
		avg, std = exact.result(k.period)
	} else if !meanOK {
		var sum windowSum
		for i := start; i < n; i++ {
			sum.add(in.At(i))
		}
		avg = sum.mean(k.period, func(i int) float64 { return in.At(start + i) })
	}
	band := k.mult * std
	out.Set(n-1, 0, avg)
	out.Set(n-1, 1, avg+band)
	out.Set(n-1, 2, avg-band)
}

// NewBOLL constructs a Bollinger Bands node with population standard deviation.
func NewBOLL(id NodeID, input InputRef, period int, multiplier float64) (NodeSpec, error) {
	if period < 2 || period > 2000 || !data.Finite(multiplier) || multiplier <= 0 || multiplier > 100 {
		return NodeSpec{}, ErrInvalidSpec
	}
	return NodeSpec{
		ID:                 id,
		Label:              fmt.Sprintf("BOLL (%d,%g)", period, multiplier),
		Inputs:             []InputRef{input},
		Outputs:            lineOutputs("MID", "UP", "DN"),
		Lookback:           period,
		Stateful:           false,
		IncrementalPrepend: true,
		Factory: func() Kernel {
			return &bollKernel{period: period, mult: multiplier}
		},
	}, nil
}

type rsiKernel struct {
	periods []int
	slots   []periodSlot
	maxP    int
}

func (k *rsiKernel) ComputeRange(_ Context, _ *data.Store, inputs []SeriesView, out *OutputStore, from, to int, _ bool) {
	in := inputs[0]
	cursor := in.cursor()
	n := in.Len()
	if from < 0 {
		from = 0
	}
	if to > n {
		to = n
	}
	if from >= to {
		return
	}
	type rsiRing struct {
		gain  ringSMA
		total ringSMA
	}
	rings := make([]rsiRing, len(k.periods))
	for i, p := range k.periods {
		rings[i] = rsiRing{gain: newRingSMA(p), total: newRingSMA(p)}
	}
	scanStart := max(0, from-k.maxP)
	nan := math.NaN()
	prev := nan
	zeroRun := 0
	for i := scanStart; i < to; i++ {
		cur := cursor.at(i)
		if !data.Finite(cur) {
			prev = nan
			zeroRun = 0
			for rIdx := range rings {
				rings[rIdx].gain.reset()
				rings[rIdx].total.reset()
				if i >= from {
					out.Set(i, rIdx, nan)
				}
			}
			continue
		}
		if !data.Finite(prev) {
			prev = cur
			zeroRun = 0
			if i >= from {
				for rIdx := range rings {
					out.Set(i, rIdx, nan)
				}
			}
			continue
		}
		m := cur - prev
		prev = cur
		if m == 0 {
			zeroRun++
		} else {
			zeroRun = 0
		}
		g := max(0.0, m)
		tot := math.Abs(m)
		for rIdx := range rings {
			avgG, okG := rings[rIdx].gain.push(g)
			avgT, okT := rings[rIdx].total.push(tot)
			if zeroRun >= k.periods[rIdx] {
				// All deltas in the window are exact zeros; clear floating-point subtraction residual in O(1).
				rings[rIdx].gain.clearSum()
				rings[rIdx].total.clearSum()
				avgG, avgT = 0, 0
			}
			if i < from {
				continue
			}
			if !okG || !okT {
				out.Set(i, rIdx, nan)
				continue
			}
			if avgT > 0 {
				out.Set(i, rIdx, 100*(avgG/avgT))
			} else {
				out.Set(i, rIdx, 50)
			}
		}
	}
}

func (k *rsiKernel) UpdateTail(_ Context, _ *data.Store, inputs []SeriesView, out *OutputStore, _ bool) {
	in := inputs[0]
	n := in.Len()
	if n < 2 {
		return
	}
	cur := in.At(n - 1)
	if !data.Finite(cur) {
		return
	}
	limit := min(n-1, k.maxP)
	var gain, total windowSum
	j := 0
	for step := 1; step <= limit && j < len(k.slots); step++ {
		prev := in.At(n - 1 - step)
		if !data.Finite(prev) {
			return
		}
		m := cur - prev
		gain.add(max(0.0, m))
		total.add(math.Abs(m))
		cur = prev
		if k.slots[j].period == step {
			if total.value() > 0 {
				out.Set(n-1, k.slots[j].slot, 100*(gain.value()/total.value()))
			} else {
				out.Set(n-1, k.slots[j].slot, 50)
			}
			j++
		}
	}
}

// NewRSI constructs a stateless rolling-window RSI node matching v1.0.x semantics.
func NewRSI(id NodeID, input InputRef, periods ...int) (NodeSpec, error) {
	ps, maxP, err := validatePeriods(periods)
	if err != nil {
		return NodeSpec{}, err
	}
	slots := sortedSlots(ps)
	return NodeSpec{
		ID:                 id,
		Label:              formatLabel("RSI", ps...),
		Inputs:             []InputRef{input},
		Outputs:            lineOutputs(periodNames("RSI", ps)...),
		Lookback:           maxP + 1,
		Stateful:           false,
		IncrementalPrepend: true,
		Factory: func() Kernel {
			return &rsiKernel{periods: ps, slots: slots, maxP: maxP}
		},
	}, nil
}

type wilderRSICheckpoint struct {
	up        []float64
	down      []float64
	count     int
	prevClose float64
	hasPrev   bool
}

func (c *wilderRSICheckpoint) copyFrom(src *wilderRSICheckpoint) {
	copy(c.up, src.up)
	copy(c.down, src.down)
	c.count = src.count
	c.prevClose = src.prevClose
	c.hasPrev = src.hasPrev
}

type wilderRSIKernel struct {
	periods []int
	prev    wilderRSICheckpoint
	cur     wilderRSICheckpoint
}

func (k *wilderRSIKernel) step(st *wilderRSICheckpoint, price float64, out *OutputStore, row int) {
	if !data.Finite(price) {
		return
	}
	if !st.hasPrev {
		st.prevClose = price
		st.hasPrev = true
		return
	}
	delta := price - st.prevClose
	st.prevClose = price
	st.count++
	gain, loss := max(0.0, delta), max(0.0, -delta)
	for i, period := range k.periods {
		up := wilderSmooth(st.up[i], gain, st.count, period)
		down := wilderSmooth(st.down[i], loss, st.count, period)
		st.up[i], st.down[i] = up, down
		if st.count >= period {
			if down > 0 {
				out.Set(row, i, 100*(up/(up+down)))
			} else {
				out.Set(row, i, 100)
			}
		}
	}
}

func (k *wilderRSIKernel) ComputeRange(_ Context, _ *data.Store, inputs []SeriesView, out *OutputStore, from, to int, _ bool) {
	in := inputs[0]
	cursor := in.cursor()
	n := in.Len()
	if n == 0 || from >= to {
		return
	}
	clear(k.cur.up)
	clear(k.cur.down)
	k.cur.count = 0
	k.cur.hasPrev = false
	k.prev.copyFrom(&k.cur)
	for i := range n {
		if i == n-1 {
			k.prev.copyFrom(&k.cur)
		}
		k.step(&k.cur, cursor.at(i), out, i)
	}
}

func (k *wilderRSIKernel) UpdateTail(_ Context, _ *data.Store, inputs []SeriesView, out *OutputStore, appended bool) {
	in := inputs[0]
	n := in.Len()
	if n == 0 {
		return
	}
	if appended {
		k.prev.copyFrom(&k.cur)
	} else {
		k.cur.copyFrom(&k.prev)
	}
	k.step(&k.cur, in.At(n-1), out, n-1)
}

// NewRSIWilder constructs a Wilder-smoothed RSI node with 2-row checkpoints.
func NewRSIWilder(id NodeID, input InputRef, periods ...int) (NodeSpec, error) {
	ps, _, err := validatePeriods(periods)
	if err != nil {
		return NodeSpec{}, err
	}
	return NodeSpec{
		ID:       id,
		Label:    formatLabel("Wilder RSI", ps...),
		Inputs:   []InputRef{input},
		Outputs:  lineOutputs(periodNames("RSI", ps)...),
		Lookback: 2,
		Stateful: true,
		Factory: func() Kernel {
			return &wilderRSIKernel{
				periods: ps,
				prev:    wilderRSICheckpoint{up: make([]float64, len(ps)), down: make([]float64, len(ps))},
				cur:     wilderRSICheckpoint{up: make([]float64, len(ps)), down: make([]float64, len(ps))},
			}
		},
	}, nil
}

type kdjCheckpoint struct {
	k      float64
	d      float64
	seeded bool
}

type kdjKernel struct {
	period  int
	kSmooth float64
	dSmooth float64
	prev    kdjCheckpoint
	cur     kdjCheckpoint
}

func (k *kdjKernel) step(st *kdjCheckpoint, closePrice, hi, lo float64, out *OutputStore, row int) {
	kv, dv := st.k, st.d
	if !st.seeded {
		kv, dv = 50, 50
		st.seeded = true
	}
	rsv := 50.0
	if hi != lo {
		rsv = 100 * ((closePrice - lo) / (hi - lo))
	}
	kv += (rsv - kv) / k.kSmooth
	dv += (kv - dv) / k.dSmooth
	st.k, st.d = kv, dv
	out.Set(row, 0, kv)
	out.Set(row, 1, dv)
	out.Set(row, 2, 3*kv-2*dv)
}

func (k *kdjKernel) ComputeRange(_ Context, src *data.Store, _ []SeriesView, out *OutputStore, from, to int, _ bool) {
	n := src.Len()
	if n == 0 || from >= to {
		return
	}
	k.prev = kdjCheckpoint{}
	k.cur = kdjCheckpoint{}
	maxQ := newMonotonicDeque(true, min(n, k.period))
	minQ := newMonotonicDeque(false, min(n, k.period))
	for base := 0; base < n; {
		block := src.ReadBlock(base)
		for j, closePrice := range block.Close {
			i := base + j
			winStart := i - k.period + 1
			hi := maxQ.push(i, block.High[j], winStart)
			lo := minQ.push(i, block.Low[j], winStart)
			if i == n-1 {
				k.prev = k.cur
			}
			if i+1 < k.period {
				continue
			}
			k.step(&k.cur, closePrice, hi, lo, out, i)
		}
		base += len(block.Close)
	}
}

func (k *kdjKernel) UpdateTail(_ Context, src *data.Store, _ []SeriesView, out *OutputStore, appended bool) {
	n := src.Len()
	if n < k.period {
		return
	}
	if appended {
		k.prev = k.cur
	} else {
		k.cur = k.prev
	}
	// Lossless direct window scan on tail bar avoids monotonic deque rollback.
	start := n - k.period
	hi, lo := src.High(start), src.Low(start)
	for i := start + 1; i < n; i++ {
		hi = max(hi, src.High(i))
		lo = min(lo, src.Low(i))
	}
	k.step(&k.cur, src.Close(n-1), hi, lo, out, n-1)
}

// NewKDJ constructs a parameterized KDJ stochastic node.
func NewKDJ(id NodeID, period, kSmooth, dSmooth int) (NodeSpec, error) {
	if period < 1 || period > 2000 || kSmooth < 1 || kSmooth > 500 || dSmooth < 1 || dSmooth > 500 {
		return NodeSpec{}, ErrInvalidSpec
	}
	return NodeSpec{
		ID:       id,
		Label:    formatLabel("KDJ", period, kSmooth, dSmooth),
		Outputs:  lineOutputs("K", "D", "J"),
		Lookback: period,
		Stateful: true,
		Factory: func() Kernel {
			return &kdjKernel{
				period:  period,
				kSmooth: float64(kSmooth),
				dSmooth: float64(dSmooth),
			}
		},
	}, nil
}
