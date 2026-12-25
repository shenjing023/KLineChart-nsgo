package compute

import (
	"errors"
	"math"
	"math/big"
	"math/rand/v2"
	"runtime"
	"testing"
	"time"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
)

func testBars(startTS int64, n int, step int64, seed uint64) []data.Bar {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	out := make([]data.Bar, n)
	price := 100.0
	for i := range n {
		move := (rng.Float64() - 0.49) * 3.0
		open := price
		cl := max(1.0, open+move)
		hi := max(open, cl) + rng.Float64()*2.0
		lo := max(0.5, min(open, cl)-rng.Float64()*2.0)
		vol := rng.Float64() * 5000
		if i%23 == 0 {
			vol = 0
		}
		out[i] = data.Bar{
			Timestamp: startTS + int64(i)*step,
			Open:      open,
			High:      hi,
			Low:       lo,
			Close:     cl,
			Volume:    vol,
		}
		price = cl
	}
	return out
}

func closeSlice(bars []data.Bar) []float64 {
	out := make([]float64, len(bars))
	for i, b := range bars {
		out[i] = b.Close
	}
	return out
}

func assertNear(t *testing.T, label string, row, col int, got, want, tol float64) {
	t.Helper()
	gNaN := !data.Finite(got)
	wNaN := !data.Finite(want)
	if gNaN && wNaN {
		return
	}
	if gNaN != wNaN {
		t.Fatalf("%s[%d,%d]: NaN mismatch got=%v want=%v", label, row, col, got, want)
	}
	scale := max(1.0, math.Abs(want))
	if math.Abs(got-want) > tol*scale {
		t.Fatalf("%s[%d,%d]: got=%.12g want=%.12g diff=%.3e (tol=%.3e)", label, row, col, got, want, math.Abs(got-want), tol*scale)
	}
}

func TestOutputStorePyramidDifferential(t *testing.T) {
	out := NewOutputStore(2)
	out.Reset(5000)
	ref0 := make([]float64, 5000)
	ref1 := make([]float64, 5000)
	rng := rand.New(rand.NewPCG(7, 13))
	for i := range 5000 {
		if i < 20 || i%97 == 0 {
			ref0[i] = math.NaN()
		} else {
			ref0[i] = math.Sin(float64(i)/17)*50 + rng.Float64()*5
		}
		ref1[i] = float64(i%11) * 2.5
		out.Set(i, 0, ref0[i])
		out.Set(i, 1, ref1[i])
	}
	out.RebuildAllAgg()

	// Prepend 4097 rows and fill them.
	out.PrependGrow(4097)
	prefix0 := make([]float64, 4097, 4097+len(ref0))
	prefix1 := make([]float64, 4097, 4097+len(ref1))
	for i := range 4097 {
		if i%31 == 0 {
			prefix0[i] = math.NaN()
		} else {
			prefix0[i] = -30 + float64(i%100)*0.7
		}
		prefix1[i] = float64(i % 7)
		out.Set(i, 0, prefix0[i])
		out.Set(i, 1, prefix1[i])
	}
	out.RebuildAggRange(0, 4097)
	ref0 = append(prefix0, ref0...)
	ref1 = append(prefix1, ref1...)

	// Append 3 rows and update tail.
	for k := range 3 {
		out.AppendRow()
		v0, v1 := 100.0+float64(k), -5.0-float64(k)
		out.Set(out.Len()-1, 0, v0)
		out.Set(out.Len()-1, 1, v1)
		out.RebuildAggAt(out.Len() - 1)
		ref0 = append(ref0, v0)
		ref1 = append(ref1, v1)
	}

	checkRange := func(plot int, ref []float64, from, to int) {
		got := out.RangeAgg(plot, from, to)
		var want OutputSummary
		for i := from; i < to; i++ {
			v := ref[i]
			if !data.Finite(v) {
				want.HasNaN = true
				continue
			}
			if !want.Valid {
				want.Min, want.Max = v, v
				want.MinIndex, want.MaxIndex = i, i
				want.Valid = true
				continue
			}
			if v < want.Min {
				want.Min = v
				want.MinIndex = i
			}
			if v > want.Max {
				want.Max = v
				want.MaxIndex = i
			}
		}
		if got.Valid != want.Valid || got.HasNaN != want.HasNaN {
			t.Fatalf("plot %d [%d,%d) flags got=(%v,%v) want=(%v,%v)", plot, from, to, got.Valid, got.HasNaN, want.Valid, want.HasNaN)
		}
		if want.Valid {
			if got.Min != want.Min || got.Max != want.Max ||
				got.MinIndex != want.MinIndex || got.MaxIndex != want.MaxIndex {
				t.Fatalf("plot %d [%d,%d) mismatch:\ngot  %+v\nwant %+v", plot, from, to, got, want)
			}
		}
	}

	for range 200 {
		a := rng.IntN(len(ref0))
		b := a + 1 + rng.IntN(len(ref0)-a)
		checkRange(0, ref0, a, b)
		checkRange(1, ref1, a, b)
	}

	buckets := out.QueryM4Into(0, 0, out.Len(), 200, nil)
	if len(buckets) != 200 || buckets[0].From != 0 || buckets[len(buckets)-1].To != out.Len() {
		t.Fatalf("QueryM4Into bounds invalid: len=%d", len(buckets))
	}
}

func TestDAGCompositePrependCounterexample(t *testing.T) {
	// Exact counterexample: closes [2, 3] prepended with [1] -> MA2(MA2(Close))
	// must output [NaN, NaN, 2.0].
	var store data.Store
	b2 := data.Bar{Timestamp: 2000, Open: 2, High: 2, Low: 2, Close: 2, Volume: 10}
	b3 := data.Bar{Timestamp: 3000, Open: 3, High: 3, Low: 3, Close: 3, Volume: 10}
	b1 := data.Bar{Timestamp: 1000, Open: 1, High: 1, Low: 1, Close: 1, Volume: 10}
	if err := store.Replace([]data.Bar{b2, b3}); err != nil {
		t.Fatal(err)
	}

	eng := NewEngine(time.UTC)
	ma1, err := NewMA("ma1", InputRef{Kind: InputClose}, 2)
	if err != nil {
		t.Fatal(err)
	}
	ma2, err := NewMA("ma2", InputRef{Kind: InputNodeOutput, Node: "ma1", Output: 0}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.AddNode(ma1); err != nil {
		t.Fatal(err)
	}
	if err := eng.AddNode(ma2); err != nil {
		t.Fatal(err)
	}
	eng.Reset(&store)

	if _, ok := eng.Value("ma2", 1, 0); ok {
		t.Fatal("ma2[1] should be NaN before prepend")
	}

	if err := store.Prepend([]data.Bar{b1}); err != nil {
		t.Fatal(err)
	}
	eng.Prepend(&store, 1)

	if _, ok := eng.Value("ma2", 0, 0); ok {
		t.Fatal("ma2[0] should be NaN after prepend")
	}
	if _, ok := eng.Value("ma2", 1, 0); ok {
		t.Fatal("ma2[1] should be NaN after prepend")
	}
	got, ok := eng.Value("ma2", 2, 0)
	if !ok || math.Abs(got-2.0) > 1e-12 {
		t.Fatalf("ma2[2] = (%v,%v), want (2.0,true)", got, ok)
	}

	// Verify EMA(RSI(14), 9) across Reset, Prepend, tail replacement, and append.
	full := testBars(1_700_000_000_000, 180, 60_000, 101)
	var sInc, sFull data.Store
	if err := sInc.Replace(full[60:160]); err != nil {
		t.Fatal(err)
	}
	eInc := NewEngine(time.UTC)
	eFull := NewEngine(time.UTC)
	rsiSpec, _ := NewRSIWilder("rsi14", InputRef{Kind: InputClose}, 14)
	emaSpec, _ := NewEMA("ema_rsi", InputRef{Kind: InputNodeOutput, Node: "rsi14", Output: 0}, 9)
	for _, e := range []*Engine{eInc, eFull} {
		if err := e.AddNode(rsiSpec); err != nil {
			t.Fatal(err)
		}
		if err := e.AddNode(emaSpec); err != nil {
			t.Fatal(err)
		}
	}
	eInc.Reset(&sInc)
	if err := sInc.Prepend(full[:60]); err != nil {
		t.Fatal(err)
	}
	eInc.Prepend(&sInc, 60)
	// Repeatedly mutate tail then append remaining 20 bars.
	for i := 160; i < 180; i++ {
		if i > 160 {
			mod := full[i-1]
			mod.Close += 1.5
			mod.High = max(mod.High, mod.Close)
			app, ch, err := sInc.Update(mod)
			if err != nil {
				t.Fatal(err)
			}
			if ch {
				eInc.UpdateTail(&sInc, app)
			}
			// Restore original bar.
			app, ch, err = sInc.Update(full[i-1])
			if err != nil {
				t.Fatal(err)
			}
			if ch {
				eInc.UpdateTail(&sInc, app)
			}
		}
		app, ch, err := sInc.Update(full[i])
		if err != nil {
			t.Fatal(err)
		}
		if ch {
			eInc.UpdateTail(&sInc, app)
		}
	}
	if err := sFull.Replace(full); err != nil {
		t.Fatal(err)
	}
	eFull.Reset(&sFull)
	for i := range full {
		assertNear(t, "EMA(RSI14,9)", i, 0, eInc.Output("ema_rsi").Value(i, 0), eFull.Output("ema_rsi").Value(i, 0), 1e-9)
	}
}

func TestDAGLifecycleAndErrors(t *testing.T) {
	var store data.Store
	bars := testBars(1_700_000_000_000, 80, 3_600_000, 55)
	if err := store.Replace(bars); err != nil {
		t.Fatal(err)
	}

	eng := NewEngine(time.UTC)
	maA, _ := NewMA("a", InputRef{Kind: InputClose}, 5)
	maB, _ := NewMA("b", InputRef{Kind: InputNodeOutput, Node: "a", Output: 0}, 3)
	vwap := NewVWAP("vwap")
	vwapMA, _ := NewMA("vwap_ma", InputRef{Kind: InputNodeOutput, Node: "vwap", Output: 0}, 3)

	if err := eng.AddNode(maA); err != nil {
		t.Fatal(err)
	}
	if err := eng.AddNode(maB); err != nil {
		t.Fatal(err)
	}
	if err := eng.AddNode(vwap); err != nil {
		t.Fatal(err)
	}
	if err := eng.AddNode(vwapMA); err != nil {
		t.Fatal(err)
	}
	eng.Reset(&store)

	// Self cycle & cross cycle via UpdateNode rejected atomically.
	badSelf, _ := NewMA("a", InputRef{Kind: InputNodeOutput, Node: "a", Output: 0}, 5)
	if err := eng.UpdateNode(badSelf); !errors.Is(err, ErrCycle) {
		t.Fatalf("self cycle err = %v, want ErrCycle", err)
	}
	badCross, _ := NewMA("a", InputRef{Kind: InputNodeOutput, Node: "b", Output: 0}, 5)
	if err := eng.UpdateNode(badCross); !errors.Is(err, ErrCycle) {
		t.Fatalf("cross cycle err = %v, want ErrCycle", err)
	}

	// Removing referenced node fails.
	if err := eng.RemoveNode("a"); !errors.Is(err, ErrNodeInUse) {
		t.Fatalf("RemoveNode(a) err = %v, want ErrNodeInUse", err)
	}

	// Releasing both direct refs puts node dormant and frees OutputStore.
	if err := eng.Release("b"); err != nil {
		t.Fatal(err)
	}
	if err := eng.Release("a"); err != nil {
		t.Fatal(err)
	}
	if eng.Active("a") || eng.Output("a") != nil {
		t.Fatal("node a should be dormant after releasing all subscribers")
	}
	// Waking b transitively wakes a and computes exact values.
	if err := eng.Acquire("b"); err != nil {
		t.Fatal(err)
	}
	if !eng.Active("a") || !eng.Active("b") {
		t.Fatal("waking b must transitively wake a")
	}
	if _, ok := eng.Value("b", 79, 0); !ok {
		t.Fatal("woken node b should have computed tail value")
	}

	// Timezone switch recomputes VWAP and downstream vwap_ma.
	beforeVWAP, _ := eng.Value("vwap", 79, 0)
	shanghai := time.FixedZone("Asia/Shanghai", 8*3600)
	eng.SetTimezone(&store, shanghai)
	afterVWAP, _ := eng.Value("vwap", 79, 0)
	if beforeVWAP == afterVWAP {
		t.Log("note: tail VWAP happened to match UTC/Shanghai on this seed")
	}
	// Verify against fresh engine in Shanghai timezone.
	fresh := NewEngine(shanghai)
	_ = fresh.AddNode(vwap)
	_ = fresh.AddNode(vwapMA)
	fresh.Reset(&store)
	for i := range bars {
		assertNear(t, "vwap_tz", i, 0, eng.Output("vwap").Value(i, 0), fresh.Output("vwap").Value(i, 0), 1e-12)
		assertNear(t, "vwap_ma_tz", i, 0, eng.Output("vwap_ma").Value(i, 0), fresh.Output("vwap_ma").Value(i, 0), 1e-12)
	}
}

func TestBOLLHighPriceNarrowRange(t *testing.T) {
	const n = 5000
	bars := make([]data.Bar, n)
	rng := rand.New(rand.NewPCG(888, 999))
	for i := range n {
		cl := 100_000.0 + (rng.Float64()-0.5)*0.02
		bars[i] = data.Bar{
			Timestamp: 1_700_000_000_000 + int64(i)*60_000,
			Open:      cl,
			High:      cl + 0.005,
			Low:       cl - 0.005,
			Close:     cl,
			Volume:    100,
		}
	}
	var store data.Store
	if err := store.Replace(bars); err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(time.UTC)
	spec, _ := NewBOLL("boll", InputRef{Kind: InputClose}, 20, 2)
	if err := eng.AddNode(spec); err != nil {
		t.Fatal(err)
	}
	eng.Reset(&store)
	out := eng.Output("boll")
	closes := closeSlice(bars)
	for i := 19; i < n; i++ {
		sum := 0.0
		for j := i - 19; j <= i; j++ {
			sum += closes[j]
		}
		avg := sum / 20.0
		dev := 0.0
		for j := i - 19; j <= i; j++ {
			d := closes[j] - avg
			dev += d * d
		}
		band := 2.0 * math.Sqrt(dev/20.0)
		assertNear(t, "boll_narrow", i, 0, out.Value(i, 0), avg, 1e-9)
		assertNear(t, "boll_narrow", i, 1, out.Value(i, 1), avg+band, 1e-9)
		assertNear(t, "boll_narrow", i, 2, out.Value(i, 2), avg-band, 1e-9)
	}
}

// naiveReference computes all 13 built-ins + MA + VWAP from scratch on bars for
// differential verification against the incremental DAG engine.
func naiveReference(bars []data.Bar, tz *time.Location) map[NodeID][][]float64 {
	n := len(bars)
	alloc := func(cols int) [][]float64 {
		m := make([][]float64, cols)
		for c := range cols {
			m[c] = make([]float64, n)
			fillNaN(m[c])
		}
		return m
	}
	res := make(map[NodeID][][]float64)

	// MA(5, 10, 20)
	ma := alloc(3)
	for i := range n {
		for c, p := range []int{5, 10, 20} {
			if i+1 < p {
				continue
			}
			s := 0.0
			for j := i - p + 1; j <= i; j++ {
				s += bars[j].Close
			}
			ma[c][i] = s / float64(p)
		}
	}
	res["MA"] = ma

	// VOL-MA(5, 10)
	vma := alloc(2)
	for i := range n {
		for c, p := range []int{5, 10} {
			if i+1 < p {
				continue
			}
			s := 0.0
			for j := i - p + 1; j <= i; j++ {
				s += bars[j].Volume
			}
			vma[c][i] = s / float64(p)
		}
	}
	res["VOL-MA"] = vma

	// EMA(6, 12, 20)
	ema := alloc(3)
	var emaState [3]float64
	for i := range n {
		p := bars[i].Close
		for c, per := range []int{6, 12, 20} {
			if i == 0 {
				emaState[c] = p
			}
			emaState[c] += (p - emaState[c]) * 2.0 / float64(per+1)
			if i+1 >= per {
				ema[c][i] = emaState[c]
			}
		}
	}
	res["EMA"] = ema

	// MACD(12, 26, 9)
	macd := alloc(3)
	var mf, ms, sig float64
	for i := range n {
		p := bars[i].Close
		if i == 0 {
			mf, ms, sig = p, p, 0
		}
		mf += (p - mf) * (2.0 / 13.0)
		ms += (p - ms) * (2.0 / 27.0)
		diff := mf - ms
		sig += (diff - sig) * (2.0 / 10.0)
		if i >= 25 {
			macd[0][i] = diff
		}
		if i >= 33 {
			macd[1][i] = sig
			macd[2][i] = 2 * (diff - sig)
		}
	}
	res["MACD"] = macd

	// BOLL(20, 2)
	boll := alloc(3)
	for i := 19; i < n; i++ {
		s := 0.0
		for j := i - 19; j <= i; j++ {
			s += bars[j].Close
		}
		avg := s / 20.0
		dev := 0.0
		for j := i - 19; j <= i; j++ {
			d := bars[j].Close - avg
			dev += d * d
		}
		band := 2.0 * math.Sqrt(dev/20.0)
		boll[0][i], boll[1][i], boll[2][i] = avg, avg+band, avg-band
	}
	res["BOLL"] = boll

	// RSI(6, 12, 24)
	rsi := alloc(3)
	for i := range n {
		for c, per := range []int{6, 12, 24} {
			if i < per {
				continue
			}
			g, tot := 0.0, 0.0
			for j := i - per + 1; j <= i; j++ {
				m := bars[j].Close - bars[j-1].Close
				g += max(0.0, m)
				tot += math.Abs(m)
			}
			if tot > 0 {
				rsi[c][i] = 100 * (g / tot)
			} else {
				rsi[c][i] = 50
			}
		}
	}
	res["RSI"] = rsi

	// RSI-WILDER(6, 12, 24)
	wrsi := alloc(3)
	var up, dn [3]float64
	for i := 1; i < n; i++ {
		d := bars[i].Close - bars[i-1].Close
		g, l := max(0.0, d), max(0.0, -d)
		for c, per := range []int{6, 12, 24} {
			pf := float64(per)
			if i <= per {
				up[c] += g
				dn[c] += l
				if i == per {
					up[c] /= pf
					dn[c] /= pf
				}
			} else {
				up[c] += (g - up[c]) / pf
				dn[c] += (l - dn[c]) / pf
			}
			if i >= per {
				if dn[c] > 0 {
					wrsi[c][i] = 100 * (up[c] / (up[c] + dn[c]))
				} else {
					wrsi[c][i] = 100
				}
			}
		}
	}
	res["RSI-WILDER"] = wrsi

	// KDJ(9, 3, 3)
	kdj := alloc(3)
	kv, dv := 50.0, 50.0
	for i := 8; i < n; i++ {
		hi, lo := bars[i-8].High, bars[i-8].Low
		for j := i - 7; j <= i; j++ {
			hi = max(hi, bars[j].High)
			lo = min(lo, bars[j].Low)
		}
		rsv := 50.0
		if hi != lo {
			rsv = 100 * ((bars[i].Close - lo) / (hi - lo))
		}
		kv += (rsv - kv) / 3.0
		dv += (kv - dv) / 3.0
		kdj[0][i], kdj[1][i], kdj[2][i] = kv, dv, 3*kv-2*dv
	}
	res["KDJ"] = kdj

	// CCI(14)
	cci := alloc(1)
	for i := 13; i < n; i++ {
		s := 0.0
		for j := i - 13; j <= i; j++ {
			s += (bars[j].High + bars[j].Low + bars[j].Close) / 3
		}
		avg := s / 14.0
		md := 0.0
		for j := i - 13; j <= i; j++ {
			tp := (bars[j].High + bars[j].Low + bars[j].Close) / 3
			md += math.Abs(tp - avg)
		}
		md /= 14.0
		if md == 0 {
			cci[0][i] = 0
		} else {
			curTP := (bars[i].High + bars[i].Low + bars[i].Close) / 3
			cci[0][i] = (curTP - avg) / (0.015 * md)
		}
	}
	res["CCI"] = cci

	// WR(6, 10)
	wr := alloc(2)
	for i := range n {
		for c, per := range []int{6, 10} {
			if i+1 < per {
				continue
			}
			hi, lo := bars[i-per+1].High, bars[i-per+1].Low
			for j := i - per + 2; j <= i; j++ {
				hi = max(hi, bars[j].High)
				lo = min(lo, bars[j].Low)
			}
			if hi == lo {
				wr[c][i] = -50
			} else {
				wr[c][i] = -100 * ((hi - bars[i].Close) / (hi - lo))
			}
		}
	}
	res["WR"] = wr

	// OBV(6)
	obv := alloc(2)
	var obvVal, obvEMA float64
	for i := range n {
		if i == 0 {
			obv[0][0] = 0
			continue
		}
		if bars[i].Close > bars[i-1].Close {
			obvVal += bars[i].Volume
		} else if bars[i].Close < bars[i-1].Close {
			obvVal -= bars[i].Volume
		}
		obv[0][i] = obvVal
		obvEMA += (obvVal - obvEMA) * (2.0 / 7.0)
		if i+1 >= 6 {
			obv[1][i] = obvEMA
		}
	}
	res["OBV"] = obv

	// ATR(14)
	atr := alloc(1)
	var atrVal float64
	for i := range n {
		var tr float64
		if i == 0 {
			tr = bars[0].High - bars[0].Low
		} else {
			pc := bars[i-1].Close
			tr = max(bars[i].High-bars[i].Low, max(math.Abs(bars[i].High-pc), math.Abs(bars[i].Low-pc)))
		}
		if i+1 <= 14 {
			atrVal += tr
			if i+1 == 14 {
				atrVal /= 14.0
				atr[0][i] = atrVal
			}
		} else {
			atrVal += (tr - atrVal) / 14.0
			atr[0][i] = atrVal
		}
	}
	res["ATR"] = atr

	// VWAP
	vwap := alloc(1)
	var vSt vwapCheckpoint
	for i := range n {
		vwap[0][i] = vwapStep(&vSt, bars[i], tz)
	}
	res["VWAP"] = vwap

	return res
}

func registerAllBuiltins(t *testing.T, eng *Engine) {
	t.Helper()
	must := func(spec NodeSpec, err error) NodeSpec {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return spec
	}
	specs := []NodeSpec{
		must(NewMA("MA", InputRef{Kind: InputClose}, 5, 10, 20)),
		must(NewVOLMA("VOL-MA", 5, 10)),
		must(NewEMA("EMA", InputRef{Kind: InputClose}, 6, 12, 20)),
		must(NewMACD("MACD", InputRef{Kind: InputClose}, 12, 26, 9)),
		must(NewBOLL("BOLL", InputRef{Kind: InputClose}, 20, 2)),
		must(NewRSI("RSI", InputRef{Kind: InputClose}, 6, 12, 24)),
		must(NewRSIWilder("RSI-WILDER", InputRef{Kind: InputClose}, 6, 12, 24)),
		must(NewKDJ("KDJ", 9, 3, 3)),
		must(NewSAR("SAR", 0.02, 0.20)),
		must(NewOBV("OBV", 6)),
		must(NewCCI("CCI", 14)),
		must(NewWR("WR", 6, 10)),
		must(NewATR("ATR", 14)),
		must(NewDMI("DMI", 14, 14)),
		NewVWAP("VWAP"),
	}
	for _, s := range specs {
		if err := eng.AddNode(s); err != nil {
			t.Fatalf("AddNode(%s): %v", s.ID, err)
		}
	}
}

func TestAllBuiltins5000StepRandomizedDifferential(t *testing.T) {
	const stepMs = int64(300_000) // 5m bars so VWAP crosses calendar days
	rng := rand.New(rand.NewPCG(20261224, 5000))
	tzs := []*time.Location{
		time.UTC,
		time.FixedZone("Asia/Shanghai", 8*3600),
		time.FixedZone("America/New_York", -5*3600),
	}
	curTZ := tzs[0]

	var store data.Store
	var ref []data.Bar
	eng := NewEngine(curTZ)
	registerAllBuiltins(t, eng)

	// Start with 120 bars.
	ref = testBars(1_700_000_000_000, 120, stepMs, 1)
	if err := store.Replace(ref); err != nil {
		t.Fatal(err)
	}
	eng.Reset(&store)

	for step := range 5000 {
		switch op := rng.IntN(100); {
		case op < 5: // Replace
			n := 40 + rng.IntN(260)
			ref = testBars(1_700_000_000_000, n, stepMs, uint64(step+2))
			if err := store.Replace(ref); err != nil {
				t.Fatal(err)
			}
			eng.Reset(&store)
		case op < 15: // Prepend
			k := 1 + rng.IntN(60)
			baseTS := int64(1_700_000_000_000)
			if len(ref) > 0 {
				baseTS = ref[0].Timestamp
			}
			page := testBars(baseTS-int64(k)*stepMs, k, stepMs, uint64(step+1000))
			if err := store.Prepend(page); err != nil {
				t.Fatal(err)
			}
			eng.Prepend(&store, k)
			ref = append(page, ref...)
		case op < 55: // Replace tail in place
			if len(ref) == 0 {
				continue
			}
			b := ref[len(ref)-1]
			b.Close = max(1.0, b.Open+(rng.Float64()-0.5)*4.0)
			b.High = max(b.Open, b.Close) + rng.Float64()*2.0
			b.Low = max(0.5, min(b.Open, b.Close)-rng.Float64()*2.0)
			b.Volume = rng.Float64() * 8000
			app, ch, err := store.Update(b)
			if err != nil {
				t.Fatal(err)
			}
			if ch {
				eng.UpdateTail(&store, app)
			}
			ref[len(ref)-1] = b
		case op < 90: // Append new bar
			ts := int64(1_700_000_000_000)
			if len(ref) > 0 {
				ts = ref[len(ref)-1].Timestamp + stepMs
			}
			b := testBars(ts, 1, stepMs, uint64(step+5000))[0]
			app, ch, err := store.Update(b)
			if err != nil {
				t.Fatal(err)
			}
			if ch {
				eng.UpdateTail(&store, app)
			}
			ref = append(ref, b)
		case op < 95: // Reject invalid batch (must not alter state)
			_ = store.Replace([]data.Bar{{Timestamp: 1, Open: 1, High: 0.5, Low: 2, Close: 1, Volume: 1}})
		default: // Timezone switch
			curTZ = tzs[rng.IntN(len(tzs))]
			eng.SetTimezone(&store, curTZ)
		}

		if len(ref) > 600 {
			ref = append([]data.Bar(nil), ref[len(ref)-200:]...)
			if err := store.Replace(ref); err != nil {
				t.Fatal(err)
			}
			eng.Reset(&store)
		}

		// Periodically cross-check against fresh full-reset engine and independent naive reference.
		if step%250 == 249 || step == 4999 {
			fresh := NewEngine(curTZ)
			registerAllBuiltins(t, fresh)
			fresh.Reset(&store)
			for _, id := range eng.Nodes() {
				gOut := eng.Output(id)
				fOut := fresh.Output(id)
				for i := range ref {
					for p := range gOut.Plots() {
						assertNear(t, string(id)+"_vs_fresh", i, p, gOut.Value(i, p), fOut.Value(i, p), 1e-9)
					}
				}
			}
			naive := naiveReference(ref, curTZ)
			for id, cols := range naive {
				gOut := eng.Output(id)
				for c, col := range cols {
					for i := range ref {
						assertNear(t, string(id)+"_vs_naive", i, c, gOut.Value(i, c), col[i], 1e-9)
					}
				}
			}
		}
	}
}

func TestRSIWilder8Period100KMemoryBudget(t *testing.T) {
	var store data.Store
	bars := testBars(1_700_000_000_000, 100_000, 60_000, 77)
	if err := store.Replace(bars); err != nil {
		t.Fatal(err)
	}

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	eng := NewEngine(time.UTC)
	spec, err := NewRSIWilder("rsi8", InputRef{Kind: InputClose}, 6, 9, 12, 14, 18, 21, 24, 30)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.AddNode(spec); err != nil {
		t.Fatal(err)
	}
	eng.Reset(&store)

	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(eng)
	runtime.KeepAlive(&store)

	if after.HeapAlloc > before.HeapAlloc {
		deltaMiB := float64(after.HeapAlloc-before.HeapAlloc) / (1024 * 1024)
		t.Logf("8-period RSI-WILDER (100k bars) retained heap delta = %.2f MiB (budget < 7.00 MiB)", deltaMiB)
		if deltaMiB >= 7.0 {
			t.Fatalf("8-period RSI-WILDER memory %.2f MiB >= 7.00 MiB gate", deltaMiB)
		}
	}
	if _, ok := eng.Value("rsi8", 99_999, 7); !ok {
		t.Fatal("tail RSI-WILDER value should be finite")
	}
}

type benchmarkSpread struct{}

func (benchmarkSpread) ComputeRange(_ Context, _ *data.Store, inputs []SeriesView, out *OutputStore, from, to int, _ bool) {
	for i := from; i < to; i++ {
		out.Set(i, 0, inputs[0].At(i)-inputs[1].At(i))
	}
}

func (s benchmarkSpread) UpdateTail(ctx Context, src *data.Store, inputs []SeriesView, out *OutputStore, _ bool) {
	s.ComputeRange(ctx, src, inputs, out, out.Len()-1, out.Len(), false)
}

func benchmarkDAGSpecs(b *testing.B) (wide, chain []NodeSpec) {
	must := func(s NodeSpec, err error) NodeSpec {
		if err != nil {
			b.Fatal(err)
		}
		return s
	}
	closePrice := InputRef{Kind: InputClose}
	wide = []NodeSpec{
		must(NewMA("ma", closePrice, 5, 10, 20)),
		must(NewEMA("ema", closePrice, 6, 12, 20)),
		must(NewBOLL("boll", closePrice, 20, 2)),
		must(NewMACD("macd", closePrice, 12, 26, 9)),
		must(NewRSIWilder("rsi", closePrice, 6, 12, 24)),
		must(NewKDJ("kdj", 9, 3, 3)),
		NewVWAP("vwap"),
	}
	ma := InputRef{Kind: InputNodeOutput, Node: "chain_ma"}
	ema := InputRef{Kind: InputNodeOutput, Node: "chain_ema"}
	chain = []NodeSpec{
		must(NewMA(ma.Node, closePrice, 20)),
		must(NewEMA(ema.Node, ma, 9)),
		{
			ID: "spread", Inputs: []InputRef{ma, ema}, Outputs: lineOutputs("spread"),
			Lookback: 1, IncrementalPrepend: true, Factory: func() Kernel { return benchmarkSpread{} },
		},
		must(NewMA("smooth", InputRef{Kind: InputNodeOutput, Node: "spread"}, 5)),
	}
	return wide, chain
}

func BenchmarkHeavyDAG100K(b *testing.B) {
	wide, _ := benchmarkDAGSpecs(b)
	benchmarkDAG100K(b, wide, false)
	b.Run("single_core", func(b *testing.B) { benchmarkDAG100K(b, wide, true) })
}

func BenchmarkDAGTopology100K(b *testing.B) {
	wide, chain := benchmarkDAGSpecs(b)
	for _, tc := range []struct {
		name  string
		specs []NodeSpec
	}{
		{"chain", chain},
		{"mixed", append(wide, chain...)},
	} {
		b.Run(tc.name+"/default", func(b *testing.B) { benchmarkDAG100K(b, tc.specs, false) })
		b.Run(tc.name+"/single_core", func(b *testing.B) { benchmarkDAG100K(b, tc.specs, true) })
	}
}

func benchmarkDAG100K(b *testing.B, specs []NodeSpec, singleCore bool) {
	const stepMs = int64(60_000)
	base := testBars(1_700_000_000_000, 100_000, stepMs, 2026)
	page := testBars(base[0].Timestamp-200*stepMs, 200, stepMs, 2027)

	build := func(b *testing.B) *Engine {
		if singleCore {
			previous := runtime.GOMAXPROCS(1)
			b.Cleanup(func() { runtime.GOMAXPROCS(previous) })
		}
		eng := NewEngine(time.UTC)
		for _, s := range specs {
			if err := eng.AddNode(s); err != nil {
				b.Fatal(err)
			}
		}
		return eng
	}
	check := func(b *testing.B, eng *Engine, n int) {
		b.ReportMetric(float64(runtime.GOMAXPROCS(0)), "gomaxprocs")
		for _, spec := range specs {
			if _, ok := eng.Value(spec.ID, n-1, 0); !ok || eng.Output(spec.ID).Len() != n {
				b.Fatalf("%s missing output at row %d", spec.ID, n-1)
			}
		}
		if spread := eng.Output("spread"); spread != nil {
			ma, _ := eng.Value("chain_ma", n-1, 0)
			ema, _ := eng.Value("chain_ema", n-1, 0)
			if got := spread.Value(n-1, 0); got != ma-ema {
				b.Fatalf("spread at row %d = %v, want %v", n-1, got, ma-ema)
			}
		}
	}

	b.Run("reset_100k", func(b *testing.B) {
		var store data.Store
		if err := store.Replace(base); err != nil {
			b.Fatal(err)
		}
		eng := build(b)
		b.ReportAllocs()
		for b.Loop() {
			eng.Reset(&store)
		}
		check(b, eng, len(base))
	})

	b.Run("update_tail_replace", func(b *testing.B) {
		var store data.Store
		if err := store.Replace(base); err != nil {
			b.Fatal(err)
		}
		eng := build(b)
		eng.Reset(&store)
		tail := base[len(base)-1]
		b.ReportAllocs()
		for b.Loop() {
			tail.Close += 0.01
			tail.High = max(tail.High, tail.Close)
			app, ch, err := store.Update(tail)
			if err != nil {
				b.Fatal(err)
			}
			if ch {
				eng.UpdateTail(&store, app)
			}
		}
		check(b, eng, len(base))
	})

	b.Run("prepend_200", func(b *testing.B) {
		var store data.Store
		eng := build(b)
		b.ReportAllocs()
		for b.Loop() {
			b.StopTimer()
			if err := store.Replace(base); err != nil {
				b.Fatal(err)
			}
			eng.Reset(&store)
			b.StartTimer()
			if err := store.Prepend(page); err != nil {
				b.Fatal(err)
			}
			eng.Prepend(&store, len(page))
		}
		check(b, eng, len(base)+len(page))
	})
}

func TestComputeEmptyResetCancellationRewireAndValidation(t *testing.T) {
	// 1. Empty-series reset must clear stateful kernel state before subsequent bars.
	eng := NewEngine(time.UTC)
	emaSpec, err := NewEMA("ema", InputRef{Kind: InputClose}, 6)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.AddNode(emaSpec); err != nil {
		t.Fatal(err)
	}
	var st data.Store
	first := testBars(1_700_000_000_000, 30, 60_000, 11)
	if err := st.Replace(first); err != nil {
		t.Fatal(err)
	}
	eng.Reset(&st)
	if err := st.Replace(nil); err != nil {
		t.Fatal(err)
	}
	eng.Reset(&st)
	second := testBars(1_700_100_000_000, 20, 60_000, 22)
	for _, b := range second {
		app, ch, err := st.Update(b)
		if err != nil {
			t.Fatal(err)
		}
		if ch {
			eng.UpdateTail(&st, app)
		}
	}
	fresh := NewEngine(time.UTC)
	_ = fresh.AddNode(emaSpec)
	fresh.Reset(&st)
	for i := range second {
		assertNear(t, "ema_after_empty", i, 0, eng.Output("ema").Value(i, 0), fresh.Output("ema").Value(i, 0), 1e-12)
	}

	// 2. Realistic flat-price CCI(14) & RSI(6) match between full reset and incremental tail append.
	flatCCI := make([]data.Bar, 15)
	flatCCI[0] = data.Bar{Timestamp: 1, Open: 10, High: 10, Low: 10, Close: 10, Volume: 100}
	for i := 1; i < len(flatCCI); i++ {
		flatCCI[i] = data.Bar{Timestamp: int64(i + 1), Open: 10.01, High: 10.01, Low: 10.01, Close: 10.01, Volume: 100}
	}
	var cciFullStore, cciIncStore data.Store
	_ = cciFullStore.Replace(flatCCI)
	_ = cciIncStore.Replace(flatCCI[:len(flatCCI)-1])
	cciSpec, _ := NewCCI("cci", 14)
	eCCIFull := NewEngine(time.UTC)
	eCCIInc := NewEngine(time.UTC)
	_ = eCCIFull.AddNode(cciSpec)
	_ = eCCIInc.AddNode(cciSpec)
	eCCIFull.Reset(&cciFullStore)
	eCCIInc.Reset(&cciIncStore)
	if app, ch, err := cciIncStore.Update(flatCCI[len(flatCCI)-1]); err != nil {
		t.Fatal(err)
	} else if ch {
		eCCIInc.UpdateTail(&cciIncStore, app)
	}
	assertNear(t, "flat_cci", 14, 0, eCCIInc.Output("cci").Value(14, 0), eCCIFull.Output("cci").Value(14, 0), 1e-12)
	assertNear(t, "flat_cci_zero", 14, 0, eCCIInc.Output("cci").Value(14, 0), 0, 1e-12)

	flatRSICloses := []float64{0.08, 0.15, 0.09, 0.09, 0.09, 0.09, 0.09, 0.09, 0.09}
	flatRSI := make([]data.Bar, len(flatRSICloses))
	for i, cl := range flatRSICloses {
		flatRSI[i] = data.Bar{Timestamp: int64(i + 1), Open: cl, High: cl, Low: cl, Close: cl, Volume: 100}
	}
	var rsiFullStore, rsiIncStore data.Store
	_ = rsiFullStore.Replace(flatRSI)
	_ = rsiIncStore.Replace(flatRSI[:len(flatRSI)-1])
	rsiSpec, _ := NewRSI("rsi", InputRef{Kind: InputClose}, 6)
	eRSIFull := NewEngine(time.UTC)
	eRSIInc := NewEngine(time.UTC)
	_ = eRSIFull.AddNode(rsiSpec)
	_ = eRSIInc.AddNode(rsiSpec)
	eRSIFull.Reset(&rsiFullStore)
	eRSIInc.Reset(&rsiIncStore)
	if app, ch, err := rsiIncStore.Update(flatRSI[len(flatRSI)-1]); err != nil {
		t.Fatal(err)
	} else if ch {
		eRSIInc.UpdateTail(&rsiIncStore, app)
	}
	lastRSI := len(flatRSI) - 1
	assertNear(t, "flat_rsi", lastRSI, 0, eRSIInc.Output("rsi").Value(lastRSI, 0), eRSIFull.Output("rsi").Value(lastRSI, 0), 1e-12)
	assertNear(t, "flat_rsi_50", lastRSI, 0, eRSIFull.Output("rsi").Value(lastRSI, 0), 50, 1e-12)

	// 3. Rewiring active node B to depend on dormant node A wakes and materializes A.
	eRewire := NewEngine(time.UTC)
	nodeA, _ := NewMA("a", InputRef{Kind: InputClose}, 2)
	nodeB, _ := NewMA("b", InputRef{Kind: InputClose}, 2)
	_ = eRewire.AddNode(nodeA)
	_ = eRewire.AddNode(nodeB)
	eRewire.Reset(&st)
	_ = eRewire.Release("a")
	if eRewire.Active("a") {
		t.Fatal("expected a dormant")
	}
	nodeBRewired, _ := NewMA("b", InputRef{Kind: InputNodeOutput, Node: "a", Output: 0}, 2)
	if err := eRewire.UpdateNode(nodeBRewired); err != nil {
		t.Fatal(err)
	}
	if !eRewire.Active("a") || eRewire.Output("a") == nil || eRewire.Output("a").Len() != st.Len() {
		t.Fatal("dormant upstream a was not materialized on UpdateNode rewire")
	}
	if _, ok := eRewire.Value("b", st.Len()-1, 0); !ok {
		t.Fatal("rewired node b missing tail output")
	}

	// 4. Invalid InputKind rejected by ValidateSpec.
	badSpec := nodeA
	badSpec.ID = "bad"
	badSpec.Inputs = []InputRef{{Kind: InputKind(255)}}
	if err := eRewire.AddNode(badSpec); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("invalid InputKind err = %v, want ErrInvalidSpec", err)
	}
}

func TestParallelBuiltinsResetPrependTailAndHostGaps(t *testing.T) {
	old := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(old)
	tz, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	bars := testBars(time.Date(2024, 3, 10, 5, 0, 0, 0, time.UTC).UnixMilli(), 100000, 60_000, 99)
	page := testBars(bars[0].Timestamp-200*60_000, 200, 60_000, 98)
	var store data.Store
	if err := store.Replace(bars); err != nil {
		t.Fatal(err)
	}
	serial, parallel := NewEngine(tz), NewEngine(tz)
	registerAllBuiltins(t, serial)
	registerAllBuiltins(t, parallel)
	compare := func() {
		for _, id := range serial.Nodes() {
			a, b := serial.Output(id), parallel.Output(id)
			if a.Len() != b.Len() {
				t.Fatal("length mismatch")
			}
			for i := 0; i < a.Len(); i++ {
				for p := 0; p < a.Plots(); p++ {
					x, y := a.Value(i, p), b.Value(i, p)
					if !(math.IsNaN(x) && math.IsNaN(y)) && math.Float64bits(x) != math.Float64bits(y) {
						t.Fatalf("%s row=%d plot=%d serial=%v parallel=%v", id, i, p, x, y)
					}
				}
			}
		}
	}
	reset := func() {
		runtime.GOMAXPROCS(1)
		serial.Reset(&store)
		runtime.GOMAXPROCS(4)
		parallel.Reset(&store)
		compare()
	}
	reset()
	if err := store.Prepend(page); err != nil {
		t.Fatal(err)
	}
	runtime.GOMAXPROCS(1)
	serial.Prepend(&store, len(page))
	runtime.GOMAXPROCS(4)
	parallel.Prepend(&store, len(page))
	compare()
	fresh := NewEngine(tz)
	registerAllBuiltins(t, fresh)
	fresh.Reset(&store)
	for i := 0; i < store.Len(); i++ {
		assertNear(t, "vwap prepend", i, 0, serial.Output("VWAP").Value(i, 0), fresh.Output("VWAP").Value(i, 0), 1e-9)
	}
	last := store.Bar(store.Len() - 1)
	last.Close = last.Low
	app, _, err := store.Update(last)
	if err != nil {
		t.Fatal(err)
	}
	serial.UpdateTail(&store, app)
	parallel.UpdateTail(&store, app)
	compare()
	last.Timestamp += 60_000
	app, _, err = store.Update(last)
	if err != nil {
		t.Fatal(err)
	}
	serial.UpdateTail(&store, app)
	parallel.UpdateTail(&store, app)
	compare()
	if err := store.Replace(bars[:31]); err != nil {
		t.Fatal(err)
	}
	reset()
	if err := store.Replace(bars); err != nil {
		t.Fatal(err)
	}
	reset()
}

func TestMAExtremeFourPaths(t *testing.T) {
	cases := []struct {
		p      int
		values []float64
	}{
		{2, []float64{1e18, 10, 10}},
		{2, []float64{1e18, 1, 1e12}},
		{3, []float64{1e18, 1, -1e18}},
		{3, []float64{1e100, 1e50, 1, 0, 0}},
		{5, []float64{1e100, 1e75, 1e50, 1e25, 1, -1e100, -1e75, -1e50, -1e25}},
	}
	for _, c := range cases {
		bars := make([]data.Bar, len(c.values))
		for i, x := range c.values {
			bars[i] = data.Bar{Timestamp: int64(i+1) * 1000, Open: x, High: x, Low: x, Close: x, Volume: math.Abs(x)}
		}
		reference := func(end int, volume bool) float64 {
			if end+1 < c.p {
				return math.NaN()
			}
			var sum, part big.Rat
			for _, x := range c.values[end+1-c.p : end+1] {
				if volume {
					x = math.Abs(x)
				}
				sum.Add(&sum, part.SetFloat64(x))
			}
			sum.Quo(&sum, part.SetInt64(int64(c.p)))
			v, _ := sum.Float64()
			return v
		}
		for _, mode := range []string{"full", "prepend", "append", "replace"} {
			var store data.Store
			eng := NewEngine(time.UTC)
			ma, _ := NewMA("ma", InputRef{Kind: InputClose}, c.p)
			vol, _ := NewVOLMA("vol", c.p)
			maMulti, _ := NewMA("ma_multi", InputRef{Kind: InputClose}, c.p, c.p+1)
			volMulti, _ := NewVOLMA("vol_multi", c.p, c.p+1)
			for _, spec := range []NodeSpec{ma, vol, maMulti, volMulti} {
				if err := eng.AddNode(spec); err != nil {
					t.Fatal(err)
				}
			}
			load := func(b []data.Bar) {
				if err := store.Replace(b); err != nil {
					t.Fatal(err)
				}
				eng.Reset(&store)
			}
			update := func(b data.Bar) {
				a, ch, err := store.Update(b)
				if err != nil {
					t.Fatal(err)
				}
				if ch {
					eng.UpdateTail(&store, a)
				}
			}
			switch mode {
			case "full":
				load(bars)
			case "prepend":
				load(bars[1:])
				if err := store.Prepend(bars[:1]); err != nil {
					t.Fatal(err)
				}
				eng.Prepend(&store, 1)
			case "append":
				load(bars[:1])
				for _, b := range bars[1:] {
					update(b)
				}
			case "replace":
				initial := append([]data.Bar(nil), bars...)
				last := &initial[len(initial)-1]
				last.Open = 0
				last.High = 0
				last.Low = 0
				last.Close = 0
				last.Volume = 0
				if bars[len(bars)-1].Close == 0 {
					last.Open = 1
					last.High = 1
					last.Low = 1
					last.Close = 1
					last.Volume = 1
				}
				load(initial)
				update(bars[len(bars)-1])
			}
			for i := range bars {
				for _, id := range []NodeID{"ma", "vol", "ma_multi", "vol_multi"} {
					got, ok := eng.Value(id, i, 0)
					want := reference(i, id == "vol" || id == "vol_multi")
					if math.IsNaN(want) {
						if ok {
							t.Errorf("%v %s %s row %d: unexpected %g", c.values, mode, id, i, got)
						}
						continue
					}
					if !ok || got != want {
						t.Errorf("%v %s %s row %d: got %g want %g", c.values, mode, id, i, got, want)
					}
				}
			}
		}
	}
}

func TestRingSMAResetAndReanchorExtreme(t *testing.T) {
	r := newRingSMA(3)
	for i := 0; i < reanchorInterval+2; i++ {
		r.push(10)
	}
	for _, x := range []float64{math.NaN(), math.NaN(), 1e100, 1e50} {
		if v, ok := r.push(x); ok || !math.IsNaN(v) {
			t.Fatalf("warmup: %g %v", v, ok)
		}
	}
	for _, tc := range []struct{ x, want float64 }{{1, 1e100 / 3}, {0, 3.333333333333334e49}, {0, 1.0 / 3}, {0, 0}} {
		v, ok := r.push(tc.x)
		if !ok || v != tc.want {
			t.Fatalf("post reset %g got %g want %g", tc.x, v, tc.want)
		}
	}
}

func TestRingSMAFallbackAvoidsRepeatedRescan(t *testing.T) {
	pattern := []float64{1e100, 1e75, 1e50, 1e25, 1, -1e100, -1e75, -1e50, -1e25, 0}
	r := newRingSMA(20)
	values := make([]float64, 120)
	for i := range values {
		values[i] = pattern[i%len(pattern)]
	}
	exactObserved := false
	for i, x := range values {
		got, ok := r.push(x)
		if i+1 < r.period {
			if ok {
				t.Fatal("invalid warmup")
			}
			continue
		}
		var sum, term big.Rat
		for _, v := range values[i+1-r.period : i+1] {
			sum.Add(&sum, term.SetFloat64(v))
		}
		sum.Quo(&sum, term.SetInt64(int64(r.period)))
		want, _ := sum.Float64()
		if !ok || got != want {
			t.Fatalf("row %d got %.17g want %.17g", i, got, want)
		}
		exactObserved = exactObserved || r.exact != nil
	}
	if !exactObserved || r.steps < 90 {
		t.Fatalf("exact fallback not sustained without re-scan, steps=%d", r.steps)
	}
	r.reset()
	if r.exact != nil {
		t.Fatal("reset retained exact accumulator")
	}
}

func TestSharedMAPrefixNaNGapsPartialAndExtreme(t *testing.T) {
	values := make([]float64, reanchorInterval+40)
	for i := range values {
		values[i] = float64(i%41-20) / 2
	}
	values[3], values[4] = math.NaN(), math.NaN()
	copy(values[reanchorInterval:], []float64{1e100, 1e50, 1, 0, 0, math.NaN(), math.NaN(), 1e18, 1, -1e18})
	src := NewOutputStore(1)
	src.Reset(len(values))
	for i, v := range values {
		src.Set(i, 0, v)
	}
	input := []SeriesView{{kind: InputNodeOutput, out: src}}
	periods := []int{2, 3, 20}
	spec, err := NewMA("prefix", InputRef{Kind: InputClose}, periods...)
	if err != nil {
		t.Fatal(err)
	}
	for _, from := range []int{0, 7, reanchorInterval - 7, reanchorInterval + 8} {
		out := NewOutputStore(len(periods))
		out.Reset(len(values))
		spec.Factory().ComputeRange(Context{}, nil, input, out, from, len(values), true)
		for row := from; row < len(values); row++ {
			for slot, p := range periods {
				want := math.NaN()
				if row+1 >= p {
					var sum, part big.Rat
					valid := true
					for _, x := range values[row+1-p : row+1] {
						if math.IsNaN(x) {
							valid = false
							break
						}
						sum.Add(&sum, part.SetFloat64(x))
					}
					if valid {
						sum.Quo(&sum, part.SetInt64(int64(p)))
						want, _ = sum.Float64()
					}
				}
				got := out.Value(row, slot)
				if got != want && !(math.IsNaN(got) && math.IsNaN(want)) {
					t.Fatalf("from %d row %d period %d: got %.17g want %.17g", from, row, p, got, want)
				}
			}
		}
	}
}

// updateCountingKernel consumes real resolved input columns; reset count measures
// computation, not construction or graph bookkeeping.
type updateCountingKernel struct {
	calls *int
	bias  float64
}

func (k updateCountingKernel) ComputeRange(_ Context, _ *data.Store, in []SeriesView, out *OutputStore, from, to int, full bool) {
	if full {
		*k.calls++
	}
	for i := from; i < to; i++ {
		v := k.bias
		for _, input := range in {
			v += input.At(i)
		}
		for j := 0; j < out.Plots(); j++ {
			out.Set(i, j, v+float64(j))
		}
	}
}
func (k updateCountingKernel) UpdateTail(ctx Context, s *data.Store, in []SeriesView, out *OutputStore, _ bool) {
	k.ComputeRange(ctx, s, in, out, s.Len()-1, s.Len(), false)
}

func countingNode(id NodeID, calls *int, bias float64, inputs ...InputRef) NodeSpec {
	return NodeSpec{ID: id, Lookback: 1, Inputs: inputs, Outputs: lineOutputs("value"), IncrementalPrepend: true, Factory: func() Kernel { return updateCountingKernel{calls, bias} }}
}

func TestUpdateNodeSingleTopologicalPass(t *testing.T) {
	var store data.Store
	bars := testBars(1000, 12, 1000, 42)
	if err := store.Replace(bars); err != nil {
		t.Fatal(err)
	}
	parent := func(id NodeID) InputRef { return InputRef{Kind: InputNodeOutput, Node: id} }
	var wake, a, b, c, d, other, asleep int
	root := countingNode("a", &a, 0, InputRef{Kind: InputClose})
	root.Outputs = lineOutputs("value", "other")
	specs := []NodeSpec{
		countingNode("wake", &wake, 10, InputRef{Kind: InputClose}),
		root,
		countingNode("b", &b, 1, parent("a")),
		countingNode("c", &c, 2, parent("a")),
		countingNode("d", &d, 3, parent("b"), parent("c"), InputRef{Kind: InputNodeOutput, Node: "a", Output: 1}),
		countingNode("other", &other, 0, InputRef{Kind: InputClose}),
		countingNode("asleep", &asleep, 0, parent("a")),
	}
	eng := NewEngine(time.UTC)
	for _, spec := range specs {
		if err := eng.AddNode(spec); err != nil {
			t.Fatal(err)
		}
	}
	eng.Reset(&store)
	for _, id := range []NodeID{"wake", "asleep"} {
		if err := eng.Release(id); err != nil {
			t.Fatal(err)
		}
	}
	wake, a, b, c, d, other, asleep = 0, 0, 0, 0, 0, 0, 0
	root.Inputs = []InputRef{parent("wake")}
	if err := eng.UpdateNode(root); err != nil {
		t.Fatal(err)
	}
	if wake != 1 || a != 1 || b != 1 || c != 1 || d != 1 || other != 0 || asleep != 0 {
		t.Errorf("full callbacks wake=%d a=%d b=%d c=%d d=%d other=%d asleep=%d", wake, a, b, c, d, other, asleep)
	}
	fresh := NewEngine(time.UTC)
	specs[1] = root
	for _, spec := range specs {
		if err := fresh.AddNode(spec); err != nil {
			t.Fatal(err)
		}
	}
	fresh.Reset(&store)
	for _, id := range []NodeID{"wake", "a", "b", "c", "d", "other"} {
		for i := range bars {
			if got, want := eng.Output(id).Value(i, 0), fresh.Output(id).Value(i, 0); got != want {
				t.Fatalf("%s[%d]=%v want %v", id, i, got, want)
			}
		}
	}
	if eng.nodes["asleep"].ready || eng.Output("asleep") != nil {
		t.Fatal("dormant dependent materialized")
	}
	wake, a, b, c, d, other, asleep = 0, 0, 0, 0, 0, 0, 0
	saved := eng.Output("d").Value(11, 0)
	reduced := root
	reduced.Outputs = lineOutputs("value")
	if err := eng.UpdateNode(reduced); !errors.Is(err, ErrNodeInUse) {
		t.Fatalf("reduced outputs: %v", err)
	}
	cyclic := root
	cyclic.Inputs = []InputRef{parent("d")}
	if err := eng.UpdateNode(cyclic); !errors.Is(err, ErrCycle) {
		t.Fatalf("cycle: %v", err)
	}
	if a+b+c+d+wake+other+asleep != 0 || eng.Output("d").Value(11, 0) != saved {
		t.Fatal("invalid replacement changed old outputs")
	}
	eng.Reset(nil)
	wake, a, b, c, d, other, asleep = 0, 0, 0, 0, 0, 0, 0
	if err := eng.UpdateNode(root); err != nil {
		t.Fatal(err)
	}
	if a+b+c+d+wake+other+asleep != 0 || eng.nodes["a"].ready || eng.Output("a").Len() != 0 {
		t.Fatal("empty graph computed output")
	}
}

// Exercise the optimized common two-limb path and the third-residual
// replay path at every requested period, including gaps and partial warmup.
func TestMATailSharedExactPrefixAllSlots(t *testing.T) {
	sequences := [][]float64{
		{10.5, 12.5, 10, 0, 1, 2, 3, 4, math.NaN(), math.NaN(), 1, 2, 3, 4},
		{1e18, 10, 10},
		{1e18, 1, 1e12},
		{1e18, 1, -1e18},
		{1e100, 1e50, 1, 0, 0},
		{1e100, 1e75, 1e50, 1e25, 1, -1e100, -1e75, -1e50, -1e25},
	}
	for _, values := range sequences {
		periods := []int{2, 3, 5}
		spec, err := NewMA("tail_shared", InputRef{Kind: InputClose}, periods...)
		if err != nil {
			t.Fatal(err)
		}
		kernel := spec.Factory().(*maKernel)
		for row := range values {
			src := NewOutputStore(1)
			src.Reset(row + 1)
			for i, x := range values[:row+1] {
				src.Set(i, 0, x)
			}
			input := []SeriesView{{kind: InputNodeOutput, out: src}}
			out := NewOutputStore(len(periods))
			out.Reset(row + 1)
			wantOut := NewOutputStore(len(periods))
			wantOut.Reset(row + 1)
			kernel.UpdateTail(Context{}, nil, input, out, false)
			kernel.updateTailCompensated(Context{}, nil, input, wantOut, false)
			for slot, p := range periods {
				want := wantOut.Value(row, slot)
				got := out.Value(row, slot)
				if got != want && !(math.IsNaN(got) && math.IsNaN(want)) {
					t.Fatalf("%v row=%d period=%d got %.17g reference %.17g", values, row, p, got, want)
				}
			}
		}
	}
}
