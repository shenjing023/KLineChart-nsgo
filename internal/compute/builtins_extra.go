package compute

import (
	"fmt"
	"math"
	"time"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
)

type sarCheckpoint struct {
	sar    float64
	ep     float64
	af     float64
	dir    float64
	seeded bool
}

func sarStep(st *sarCheckpoint, src *data.Store, row int, step, maxStep float64, out *OutputStore) {
	if row < 1 {
		return
	}
	cur := src.Bar(row)
	prev1 := src.Bar(row - 1)
	if !st.seeded {
		var sar, ep, dir float64
		if cur.Close >= prev1.Close {
			dir = 1
			sar = min(prev1.Low, cur.Low)
			ep = max(prev1.High, cur.High)
		} else {
			dir = -1
			sar = max(prev1.High, cur.High)
			ep = min(prev1.Low, cur.Low)
		}
		*st = sarCheckpoint{sar: sar, ep: ep, af: step, dir: dir, seeded: true}
		out.Set(row, 0, sar)
		return
	}
	prev2 := prev1
	if row >= 2 {
		prev2 = src.Bar(row - 2)
	}
	sar, ep, af, dir := st.sar, st.ep, st.af, st.dir
	nextSar := sar + af*(ep-sar)
	if dir > 0 {
		nextSar = min(nextSar, min(prev1.Low, prev2.Low))
		if cur.Low < nextSar {
			dir = -1
			nextSar = max(ep, max(prev1.High, prev2.High))
			ep = cur.Low
			af = step
		} else if cur.High > ep {
			ep = cur.High
			af = min(maxStep, af+step)
		}
	} else {
		nextSar = max(nextSar, max(prev1.High, prev2.High))
		if cur.High > nextSar {
			dir = 1
			nextSar = min(ep, min(prev1.Low, prev2.Low))
			ep = cur.High
			af = step
		} else if cur.Low < ep {
			ep = cur.Low
			af = min(maxStep, af+step)
		}
	}
	*st = sarCheckpoint{sar: nextSar, ep: ep, af: af, dir: dir, seeded: true}
	out.Set(row, 0, nextSar)
}

// NewSAR constructs a Parabolic SAR dot node.
func NewSAR(id NodeID, step, maxStep float64) (NodeSpec, error) {
	if !data.Finite(step) || !data.Finite(maxStep) || step <= 0 || step > maxStep || maxStep > 1 {
		return NodeSpec{}, ErrInvalidSpec
	}
	return NodeSpec{
		ID:       id,
		Label:    fmt.Sprintf("SAR (%g,%g)", step, maxStep),
		Lookback: 3,
		Stateful: true,
		Outputs: []OutputSpec{
			{Name: "SAR", Kind: PlotDot, DefaultColor: 0xf4bb67ff, LineWidth: 1},
		},
		Factory: func() Kernel {
			return &statefulKernel[sarCheckpoint]{
				minLen: 2,
				useSrc: true,
				step: func(st *sarCheckpoint, _ Context, src *data.Store, _ []SeriesView, out *OutputStore, row int) {
					sarStep(st, src, row, step, maxStep, out)
				},
			}
		},
	}, nil
}

type obvCheckpoint struct {
	obv   float64
	ema   float64
	count int
}

// NewOBV constructs an On-Balance Volume node with optional EMA smoothing.
func NewOBV(id NodeID, emaPeriod int) (NodeSpec, error) {
	if emaPeriod < 0 || emaPeriod > 500 {
		return NodeSpec{}, ErrInvalidSpec
	}
	label := "OBV"
	outputs := lineOutputs("OBV")
	if emaPeriod > 0 {
		label = formatLabel("OBV", emaPeriod)
		outputs = lineOutputs("OBV", "EMAOBV")
	}
	alpha := 2.0 / float64(emaPeriod+1)
	return NodeSpec{
		ID:       id,
		Label:    label,
		Outputs:  outputs,
		Lookback: 2,
		Stateful: true,
		Factory: func() Kernel {
			return &statefulKernel[obvCheckpoint]{
				useSrc: true,
				step: func(st *obvCheckpoint, _ Context, src *data.Store, _ []SeriesView, out *OutputStore, row int) {
					if row == 0 {
						*st = obvCheckpoint{obv: 0, ema: 0, count: 1}
						out.Set(0, 0, 0)
						if emaPeriod == 1 {
							out.Set(0, 1, 0)
						}
						return
					}
					curClose := src.Close(row)
					prevClose := src.Close(row - 1)
					if curClose > prevClose {
						st.obv += src.Volume(row)
					} else if curClose < prevClose {
						st.obv -= src.Volume(row)
					}
					st.count++
					out.Set(row, 0, st.obv)
					if emaPeriod > 0 {
						st.ema += (st.obv - st.ema) * alpha
						if st.count >= emaPeriod {
							out.Set(row, 1, st.ema)
						}
					}
				},
			}
		},
	}, nil
}

type cciKernel struct {
	period int
}

func cciIsFlat(lo, hi, md, avg float64) bool {
	return lo == hi || md <= 1e-12*max(1.0, math.Abs(avg))
}

func (k *cciKernel) computeAt(src *data.Store, row int) float64 {
	if row+1 < k.period {
		return math.NaN()
	}
	start := row - k.period + 1
	pf := float64(k.period)
	var sum windowSum
	lo, hi := math.Inf(1), math.Inf(-1)
	for i := start; i <= row; i++ {
		tp := (src.High(i) + src.Low(i) + src.Close(i)) / 3
		if !data.Finite(tp) {
			return math.NaN()
		}
		sum.add(tp)
		lo = min(lo, tp)
		hi = max(hi, tp)
	}
	if lo == hi {
		return 0
	}
	avg := sum.mean(k.period, func(i int) float64 { row := start + i; return (src.High(row) + src.Low(row) + src.Close(row)) / 3 })
	md := 0.0
	for i := start; i <= row; i++ {
		tp := (src.High(i) + src.Low(i) + src.Close(i)) / 3
		md += math.Abs(tp - avg)
	}
	md /= pf
	if cciIsFlat(lo, hi, md, avg) {
		return 0
	}
	curTP := (src.High(row) + src.Low(row) + src.Close(row)) / 3
	return (curTP - avg) / (0.015 * md)
}

func (k *cciKernel) ComputeRange(_ Context, src *data.Store, _ []SeriesView, out *OutputStore, from, to int, _ bool) {
	n := src.Len()
	if from < 0 {
		from = 0
	}
	if to > n {
		to = n
	}
	if from >= to {
		return
	}
	pf := float64(k.period)
	ring := newRingSMA(k.period)
	scanStart := max(0, from-k.period+1)
	for i := scanStart; i < to; i++ {
		tp := (src.High(i) + src.Low(i) + src.Close(i)) / 3
		avg, ok := ring.push(tp)
		if i < from {
			continue
		}
		if !ok {
			out.Set(i, 0, math.NaN())
			continue
		}
		first := ring.buf[0]
		allEqual := true
		md := 0.0
		for _, v := range ring.buf {
			allEqual = allEqual && v == first
			md += math.Abs(v - avg)
		}
		md /= pf
		if allEqual || md <= 1e-12*max(1.0, math.Abs(avg)) {
			out.Set(i, 0, 0)
		} else {
			out.Set(i, 0, (tp-avg)/(0.015*md))
		}
	}
}

func (k *cciKernel) UpdateTail(_ Context, src *data.Store, _ []SeriesView, out *OutputStore, _ bool) {
	n := src.Len()
	if n < k.period {
		return
	}
	out.Set(n-1, 0, k.computeAt(src, n-1))
}

// NewCCI constructs a stateless Commodity Channel Index node.
func NewCCI(id NodeID, period int) (NodeSpec, error) {
	if period < 2 || period > 2000 {
		return NodeSpec{}, ErrInvalidSpec
	}
	return NodeSpec{
		ID:                 id,
		Label:              formatLabel("CCI", period),
		Outputs:            lineOutputs("CCI"),
		Lookback:           period,
		Stateful:           false,
		IncrementalPrepend: true,
		Factory: func() Kernel {
			return &cciKernel{period: period}
		},
	}, nil
}

type wrKernel struct {
	periods []int
	slots   []periodSlot
	maxP    int
}

func (k *wrKernel) ComputeRange(_ Context, src *data.Store, _ []SeriesView, out *OutputStore, from, to int, _ bool) {
	n := src.Len()
	if from < 0 {
		from = 0
	}
	if to > n {
		to = n
	}
	if from >= to {
		return
	}
	maxQs := make([]monotonicDeque, len(k.periods))
	minQs := make([]monotonicDeque, len(k.periods))
	for i, p := range k.periods {
		maxQs[i] = newMonotonicDeque(true, min(to-from+p, p))
		minQs[i] = newMonotonicDeque(false, min(to-from+p, p))
	}
	scanStart := max(0, from-k.maxP+1)
	nan := math.NaN()
	for i := scanStart; i < to; i++ {
		h := src.High(i)
		l := src.Low(i)
		cl := src.Close(i)
		for pIdx, p := range k.periods {
			winStart := i - p + 1
			hi := maxQs[pIdx].push(i, h, winStart)
			lo := minQs[pIdx].push(i, l, winStart)
			if i < from {
				continue
			}
			if i+1 < p {
				out.Set(i, pIdx, nan)
				continue
			}
			if hi == lo {
				out.Set(i, pIdx, -50)
			} else {
				out.Set(i, pIdx, -100*((hi-cl)/(hi-lo)))
			}
		}
	}
}

func (k *wrKernel) UpdateTail(_ Context, src *data.Store, _ []SeriesView, out *OutputStore, _ bool) {
	n := src.Len()
	if n == 0 {
		return
	}
	limit := min(n, k.maxP)
	curClose := src.Close(n - 1)
	hi := -math.MaxFloat64
	lo := math.MaxFloat64
	j := 0
	for step := 1; step <= limit && j < len(k.slots); step++ {
		idx := n - step
		hi = max(hi, src.High(idx))
		lo = min(lo, src.Low(idx))
		if k.slots[j].period == step {
			if hi == lo {
				out.Set(n-1, k.slots[j].slot, -50)
			} else {
				out.Set(n-1, k.slots[j].slot, -100*((hi-curClose)/(hi-lo)))
			}
			j++
		}
	}
}

// NewWR constructs a stateless multi-period Williams %R node in [-100, 0].
func NewWR(id NodeID, periods ...int) (NodeSpec, error) {
	ps, maxP, err := validatePeriods(periods)
	if err != nil {
		return NodeSpec{}, err
	}
	slots := sortedSlots(ps)
	return NodeSpec{
		ID:                 id,
		Label:              formatLabel("WR", ps...),
		Outputs:            lineOutputs(periodNames("WR", ps)...),
		Lookback:           maxP,
		Stateful:           false,
		IncrementalPrepend: true,
		Factory: func() Kernel {
			return &wrKernel{periods: ps, slots: slots, maxP: maxP}
		},
	}, nil
}

type atrCheckpoint struct {
	val   float64
	count int
}

// NewATR constructs a Wilder-smoothed Average True Range node.
func NewATR(id NodeID, period int) (NodeSpec, error) {
	if period < 1 || period > 2000 {
		return NodeSpec{}, ErrInvalidSpec
	}
	return NodeSpec{
		ID:       id,
		Label:    formatLabel("ATR", period),
		Outputs:  lineOutputs("ATR"),
		Lookback: 2,
		Stateful: true,
		Factory: func() Kernel {
			return &statefulKernel[atrCheckpoint]{
				useSrc: true,
				step: func(st *atrCheckpoint, _ Context, src *data.Store, _ []SeriesView, out *OutputStore, row int) {
					h, l := src.High(row), src.Low(row)
					tr := h - l
					if row > 0 {
						pc := src.Close(row - 1)
						tr = max(tr, max(math.Abs(h-pc), math.Abs(l-pc)))
					}
					if row == 0 {
						*st = atrCheckpoint{val: tr, count: 1}
					} else {
						st.count++
						st.val = wilderSmooth(st.val, tr, st.count, period)
					}
					if st.count >= period {
						out.Set(row, 0, st.val)
					}
				},
			}
		},
	}, nil
}

type dmiCheckpoint struct {
	trS   float64
	pdmS  float64
	mdmS  float64
	adxS  float64
	count int
}

// NewDMI constructs a Wilder Directional Movement Index node (PDI, MDI, ADX).
func NewDMI(id NodeID, period, adxPeriod int) (NodeSpec, error) {
	if period < 1 || period > 500 || adxPeriod < 1 || adxPeriod > 500 {
		return NodeSpec{}, ErrInvalidSpec
	}
	return NodeSpec{
		ID:       id,
		Label:    formatLabel("DMI", period, adxPeriod),
		Outputs:  lineOutputs("PDI", "MDI", "ADX"),
		Lookback: 2,
		Stateful: true,
		Factory: func() Kernel {
			return &statefulKernel[dmiCheckpoint]{
				useSrc: true,
				step: func(st *dmiCheckpoint, _ Context, src *data.Store, _ []SeriesView, out *OutputStore, row int) {
					if row == 0 {
						*st = dmiCheckpoint{}
						return
					}
					prev := src.Bar(row - 1)
					cur := src.Bar(row)
					upMove := cur.High - prev.High
					downMove := prev.Low - cur.Low
					pdm, mdm := 0.0, 0.0
					if upMove > downMove && upMove > 0 {
						pdm = upMove
					}
					if downMove > upMove && downMove > 0 {
						mdm = downMove
					}
					tr := max(cur.High-cur.Low, max(math.Abs(cur.High-prev.Close), math.Abs(cur.Low-prev.Close)))

					st.count++
					st.trS = wilderSmooth(st.trS, tr, st.count, period)
					st.pdmS = wilderSmooth(st.pdmS, pdm, st.count, period)
					st.mdmS = wilderSmooth(st.mdmS, mdm, st.count, period)
					if st.count >= period {
						pdi, mdi := 0.0, 0.0
						if st.trS > 0 {
							pdi = 100 * (st.pdmS / st.trS)
							mdi = 100 * (st.mdmS / st.trS)
						}
						out.Set(row, 0, pdi)
						out.Set(row, 1, mdi)
						dx := 0.0
						if pdi+mdi > 0 {
							dx = 100 * math.Abs(pdi-mdi) / (pdi + mdi)
						}
						dxCount := st.count - period + 1
						st.adxS = wilderSmooth(st.adxS, dx, dxCount, adxPeriod)
						if dxCount >= adxPeriod {
							out.Set(row, 2, st.adxS)
						}
					}
				},
			}
		},
	}, nil
}

type vwapCheckpoint struct {
	dayKey                int
	startMs, endMs        int64
	cumPV, cumV, cumClose float64
	dayCount              int
}

// Cache only the intersection of local calendar day and the current zone
// interval. DST/offset transitions re-evaluate the date, even if a clock change
// occurs at midnight. Overflow or unusual calendar boundaries disable caching.
func vwapStep(st *vwapCheckpoint, b data.Bar, tz *time.Location) float64 {
	if tz == nil {
		tz = time.UTC
	}
	if st.dayCount == 0 || b.Timestamp < st.startMs || b.Timestamp >= st.endMs {
		t := time.UnixMilli(b.Timestamp).In(tz)
		y, m, d := t.Date()
		dk := y*10000 + int(m)*100 + d
		if st.dayCount == 0 || dk != st.dayKey {
			*st = vwapCheckpoint{dayKey: dk}
		}
		lo := time.Date(y, m, d, 0, 0, 0, 0, tz).UnixMilli()
		hi := time.Date(y, m, d+1, 0, 0, 0, 0, tz).UnixMilli()
		zs, ze := t.ZoneBounds()
		if !zs.IsZero() {
			lo = max(lo, zs.UnixMilli())
		}
		if !ze.IsZero() {
			hi = min(hi, ze.UnixMilli())
		}
		if lo <= b.Timestamp && b.Timestamp < hi {
			st.startMs, st.endMs = lo, hi
		} else {
			st.startMs, st.endMs = b.Timestamp, b.Timestamp
		}
	}
	typical := (b.High + b.Low + b.Close) / 3
	st.cumPV += typical * b.Volume
	st.cumV += b.Volume
	st.cumClose += b.Close
	st.dayCount++
	if st.cumV > 0 {
		return st.cumPV / st.cumV
	}
	return st.cumClose / float64(st.dayCount)
}

type vwapKernel struct{ prev, cur vwapCheckpoint }

func (k *vwapKernel) ComputeRange(ctx Context, src *data.Store, _ []SeriesView, out *OutputStore, _, _ int, _ bool) {
	k.prev, k.cur = vwapCheckpoint{}, vwapCheckpoint{}
	for i := 0; i < src.Len(); i++ {
		if i == src.Len()-1 {
			k.prev = k.cur
		}
		out.Set(i, 0, vwapStep(&k.cur, src.Bar(i), ctx.Timezone))
	}
}
func (k *vwapKernel) UpdateTail(ctx Context, src *data.Store, _ []SeriesView, out *OutputStore, appended bool) {
	if src.Len() == 0 {
		return
	}
	if appended {
		k.prev = k.cur
	} else {
		k.cur = k.prev
	}
	out.Set(src.Len()-1, 0, vwapStep(&k.cur, src.Bar(src.Len()-1), ctx.Timezone))
}
func (k *vwapKernel) prepend(ctx Context, src *data.Store, out *OutputStore, added int) int {
	n := src.Len()
	if added >= n {
		k.ComputeRange(ctx, src, nil, out, 0, n, true)
		return n
	}
	tz := ctx.Timezone
	if tz == nil {
		tz = time.UTC
	}
	y, m, d := time.UnixMilli(src.Timestamp(added)).In(tz).Date()
	end := added + 1
	for end < n {
		ts := time.UnixMilli(src.Timestamp(end)).In(tz)
		yy, mm, dd := ts.Date()
		if yy != y || mm != m || dd != d {
			break
		}
		end++
	}
	// If the recomputed prefix reaches the last two rows, update both
	// recursive checkpoints, not merely the visible output.
	if end >= n-1 {
		k.ComputeRange(ctx, src, nil, out, 0, n, true)
		return n
	}
	var st vwapCheckpoint
	for i := 0; i < end; i++ {
		out.Set(i, 0, vwapStep(&st, src.Bar(i), tz))
	}
	return end
}

// NewVWAP constructs a timezone-aware intraday VWAP node.
func NewVWAP(id NodeID) NodeSpec {
	return NodeSpec{ID: id, Label: "VWAP", Outputs: lineOutputs("VWAP"), Lookback: 1, Stateful: true, TimezoneSensitive: true, Factory: func() Kernel { return &vwapKernel{} }}
}
