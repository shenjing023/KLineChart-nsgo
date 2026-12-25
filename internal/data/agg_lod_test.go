package data

import (
	"math"
	"math/rand/v2"
	"testing"
)

func naiveRangeAgg(bars []Bar, from, to int) RangeSummary {
	if from < 0 {
		from = 0
	}
	if to > len(bars) {
		to = len(bars)
	}
	if from >= to {
		return RangeSummary{}
	}
	out := RangeSummary{
		MinLow:    bars[from].Low,
		MaxHigh:   bars[from].High,
		MaxVolume: bars[from].Volume,
		SumVolume: bars[from].Volume,
		FirstOpen: bars[from].Open,
		LastClose: bars[to-1].Close,
		MinClose:  bars[from].Close, MaxClose: bars[from].Close, MinCloseIndex: from, MaxCloseIndex: from,
		MinIndex: from,
		MaxIndex: from,
		Valid:    true,
	}
	for i := from + 1; i < to; i++ {
		if bars[i].Low < out.MinLow {
			out.MinLow = bars[i].Low
			out.MinIndex = i
		}
		if bars[i].High > out.MaxHigh {
			out.MaxHigh = bars[i].High
			out.MaxIndex = i
		}
		if bars[i].Close < out.MinClose {
			out.MinClose = bars[i].Close
			out.MinCloseIndex = i
		}
		if bars[i].Close > out.MaxClose {
			out.MaxClose = bars[i].Close
			out.MaxCloseIndex = i
		}
		if bars[i].Volume > out.MaxVolume {
			out.MaxVolume = bars[i].Volume
		}
		out.SumVolume += bars[i].Volume
	}
	return out
}

func assertRangeSummaryEqual(t *testing.T, got, want RangeSummary) {
	t.Helper()
	if got.Valid != want.Valid ||
		got.MinIndex != want.MinIndex || got.MaxIndex != want.MaxIndex ||
		got.MinClose != want.MinClose || got.MaxClose != want.MaxClose || got.MinCloseIndex != want.MinCloseIndex || got.MaxCloseIndex != want.MaxCloseIndex ||
		got.MinLow != want.MinLow || got.MaxHigh != want.MaxHigh ||
		got.MaxVolume != want.MaxVolume || got.FirstOpen != want.FirstOpen ||
		got.LastClose != want.LastClose {
		t.Fatalf("RangeSummary mismatch:\ngot  %+v\nwant %+v", got, want)
	}
	tol := max(1e-6, math.Abs(want.SumVolume)*1e-11)
	if math.Abs(got.SumVolume-want.SumVolume) > tol {
		t.Fatalf("SumVolume mismatch: got %.10f want %.10f", got.SumVolume, want.SumVolume)
	}
}

func TestRangeAggDifferential(t *testing.T) {
	const step = int64(60_000)
	var s Store
	// Build a multi-chunk store with non-zero chunks[0].start via Replace + Prepend + Update.
	initial := makeBars(1_700_000_000_000, 5000, step)
	// Inject flat tie regions to verify earliest-index tie-breaking.
	for i := 100; i < 180; i++ {
		initial[i].Low = 50.0
		initial[i].High = 200.0
	}
	if err := s.Replace(initial); err != nil {
		t.Fatal(err)
	}
	prep := makeBars(initial[0].Timestamp-4500*step, 4500, step)
	if err := s.Prepend(prep); err != nil {
		t.Fatal(err)
	}
	ref := append(append([]Bar(nil), prep...), initial...)

	// Append 350 bars and mutate tail several times.
	for i := range 350 {
		nb := makeBars(ref[len(ref)-1].Timestamp+step, 1, step)[0]
		if i == 100 {
			nb.Low = 10.0
			nb.High = 300.0
		}
		if _, _, err := s.Update(nb); err != nil {
			t.Fatal(err)
		}
		ref = append(ref, nb)
	}

	// Deterministic boundary ranges + 300 random ranges.
	ranges := make([][2]int, 0, 310)
	ranges = append(ranges,
		[2]int{0, 0},
		[2]int{0, 1},
		[2]int{len(ref) - 1, len(ref)},
		[2]int{0, len(ref)},
		[2]int{0, 64},
		[2]int{63, 65},
		[2]int{511, 513},
		[2]int{4095, 4097},
		[2]int{4490, 4700},
		[2]int{4096, 8192},
	)
	rng := rand.New(rand.NewPCG(2026, 1224))
	for range 300 {
		a := rng.IntN(len(ref))
		b := a + 1 + rng.IntN(len(ref)-a)
		ranges = append(ranges, [2]int{a, b})
	}
	for _, rg := range ranges {
		got := s.RangeAgg(rg[0], rg[1])
		want := naiveRangeAgg(ref, rg[0], rg[1])
		assertRangeSummaryEqual(t, got, want)
	}
}

func TestQueryLODDifferentialAndReuse(t *testing.T) {
	const step = int64(60_000)
	var s Store
	bars := makeBars(1_700_000_000_000, 10_000, step)
	if err := s.Replace(bars); err != nil {
		t.Fatal(err)
	}

	// 1. maxBuckets > count returns 1 bar per bucket.
	small := s.QueryLOD(100, 125, 200)
	if len(small) != 25 {
		t.Fatalf("len(small) = %d, want 25", len(small))
	}
	for i, b := range small {
		want := bars[100+i]
		if b.From != 100+i || b.To != 101+i || b.Open != want.Open || b.Close != want.Close {
			t.Fatalf("small[%d] mismatch: %+v vs %+v", i, b, want)
		}
	}

	// 2. Panoramic compression preserves exact OHLCV and min/max ordering.
	buckets := s.QueryLOD(0, len(bars), 300)
	if len(buckets) != 300 {
		t.Fatalf("len(buckets) = %d, want 300", len(buckets))
	}
	if buckets[0].From != 0 || buckets[len(buckets)-1].To != len(bars) {
		t.Fatalf("buckets range = [%d,%d), want [0,%d)", buckets[0].From, buckets[len(buckets)-1].To, len(bars))
	}
	for i, bk := range buckets {
		if i > 0 && bk.From != buckets[i-1].To {
			t.Fatalf("gap between bucket %d and %d", i-1, i)
		}
		want := naiveRangeAgg(bars, bk.From, bk.To)
		if bk.Open != want.FirstOpen || bk.Close != want.LastClose ||
			bk.High != want.MaxHigh || bk.Low != want.MinLow ||
			bk.MaxVolume != want.MaxVolume ||
			bk.StartTime != bars[bk.From].Timestamp || bk.EndTime != bars[bk.To-1].Timestamp {
			t.Fatalf("bucket[%d] mismatch: got %+v want %+v", i, bk, want)
		}
	}

	// 3. QueryLODInto reuses buffer with zero allocations.
	buf := make([]OHLCVBucket, 0, 300)
	allocs := testing.AllocsPerRun(20, func() {
		buf = s.QueryLODInto(0, len(bars), 300, buf)
	})
	if allocs != 0 {
		t.Fatalf("QueryLODInto allocs = %v, want 0", allocs)
	}
}

func BenchmarkStoreReplace100K(b *testing.B) {
	const step = int64(60_000)
	first := makeBars(1_700_000_000_000, 100_000, step)
	second := makeBars(first[0].Timestamp+step, len(first), step)

	b.Run("cold", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var s Store
			if err := s.Replace(first); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("switch_series", func(b *testing.B) {
		var s Store
		if err := s.Replace(first); err != nil {
			b.Fatal(err)
		}
		pages := [2][]Bar{second, first}
		b.ReportAllocs()
		for i := 0; b.Loop(); i++ {
			if err := s.Replace(pages[i%2]); err != nil {
				b.Fatal(err)
			}
		}
		want := pages[(b.N-1)%2]
		if s.Len() != len(want) || s.Bar(0) != want[0] || s.Bar(s.Len()-1) != want[len(want)-1] {
			b.Fatal("replacement left stale bars")
		}
	})
}

func BenchmarkStorePrepend100K(b *testing.B) {
	const step = int64(60_000)
	base := makeBars(1_700_000_000_000, 100_000, step)
	page := makeBars(base[0].Timestamp-100*step, 100, step)
	var s Store
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		if err := s.Replace(base); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		if err := s.Prepend(page); err != nil {
			b.Fatal(err)
		}
	}
}

var benchSummarySink RangeSummary

func BenchmarkStoreRangeAgg50K(b *testing.B) {
	const step = int64(60_000)
	var s Store
	if err := s.Replace(makeBars(1_700_000_000_000, 100_000, step)); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		benchSummarySink = s.RangeAgg(25_017, 75_017)
	}
}

var benchLODSink []OHLCVBucket

func BenchmarkStoreQueryLOD100K(b *testing.B) {
	const step = int64(60_000)
	var s Store
	if err := s.Replace(makeBars(1_700_000_000_000, 100_000, step)); err != nil {
		b.Fatal(err)
	}
	buf := make([]OHLCVBucket, 0, 300)
	b.ReportAllocs()
	for b.Loop() {
		buf = s.QueryLODInto(0, 100_000, 300, buf)
		benchLODSink = buf
	}
}

func TestExactLODBucketEdgesAndCloseOrder(t *testing.T) {
	const step = 60_000
	bars := makeBars(1_700_000_000_000, 10000, step)
	var s Store
	if err := s.Replace(bars[300:]); err != nil {
		t.Fatal(err)
	}
	if err := s.Prepend(bars[:300]); err != nil {
		t.Fatal(err)
	}
	for _, w := range []int{63, 64, 65} {
		from, to := 3, 3+w*100
		got := s.QueryLOD(from, to, 100)
		if len(got) != 100 {
			t.Fatalf("width=%d len=%d", w, len(got))
		}
		for i, b := range got {
			if b.From != from+i*w || b.To != from+(i+1)*w {
				t.Fatalf("width=%d bucket=%+v", w, b)
			}
			want := naiveRangeAgg(bars, b.From, b.To)
			if b.MinClose != want.MinClose || b.MaxClose != want.MaxClose || b.MinCloseIndex != want.MinCloseIndex || b.MaxCloseIndex != want.MaxCloseIndex || b.StartTime != bars[b.From].Timestamp || b.EndTime != bars[b.To-1].Timestamp {
				t.Fatalf("wrong close/time extrema: %+v %+v", b, want)
			}
			if math.Abs(b.SumVolume-want.SumVolume) > 1e-6 {
				t.Fatal("wrong volume")
			}
		}
	}
}

func TestReplaceReuseAtomicTimeline(t *testing.T) {
	bars := makeBars(1_700_000_000_000, 20000, 60_000)
	var s Store
	if err := s.Replace(bars); err != nil {
		t.Fatal(err)
	}
	oldChunk := s.chunks[0]
	oldRev, oldTime := s.Rev(), s.TimeRev()
	bad := append([]Bar(nil), bars...)
	bad[len(bad)-1].Close = math.NaN()
	if err := s.Replace(bad); err == nil {
		t.Fatal("invalid replace accepted")
	}
	if s.chunks[0] != oldChunk || s.Rev() != oldRev || s.TimeRev() != oldTime || s.Bar(0) != bars[0] || s.Bar(len(bars)-1) != bars[len(bars)-1] {
		t.Fatal("invalid replace mutated store")
	}
	if err := s.Replace(bars); err != nil {
		t.Fatal(err)
	}
	if s.chunks[0] != oldChunk {
		t.Fatal("chunk not reused")
	}
	last := s.Bar(s.Len() - 1)
	last.Volume++
	oldTime = s.TimeRev()
	if _, _, err := s.Update(last); err != nil {
		t.Fatal(err)
	}
	if s.TimeRev() != oldTime {
		t.Fatal("same timestamp changed time revision")
	}
	if err := s.Replace(bars[:11]); err != nil {
		t.Fatal(err)
	}
	if s.Len() != 11 || s.Bar(10) != bars[10] {
		t.Fatal("short replace wrong")
	}
	if err := s.Replace(bars); err != nil {
		t.Fatal(err)
	}
	if s.Len() != len(bars) || s.Bar(len(bars)-1) != bars[len(bars)-1] {
		t.Fatal("long replace wrong")
	}
}

func TestLODBucketMatchesRangeAggregationBits(t *testing.T) {
	bars := makeBars(1_700_000_000_000, 12000, 60_000)
	// Use noninteger volumes to exercise the exact floating-point grouping
	// and signed zeros, as well as close ties near chunk boundaries.
	for i := range bars {
		bars[i].Volume = float64(i%101) / 7
		if i%13 == 0 {
			bars[i].Volume = math.Copysign(0, -1)
		}
	}
	var s Store
	if err := s.Replace(bars[173:]); err != nil {
		t.Fatal(err)
	}
	if err := s.Prepend(bars[:173]); err != nil {
		t.Fatal(err)
	}
	for _, r := range [][3]int{{0, 10000, 300}, {3, 6503, 100}, {173, 173 + 65*100, 100}, {4094, 4098, 4}, {4113, 8129, 101}, {11990, 12000, 100}, {0, 12000, 1}, {0, 12000, 12000}} {
		for _, b := range s.QueryLOD(r[0], r[1], r[2]) {
			q := s.RangeAgg(b.From, b.To)
			got := []float64{b.Low, b.High, b.MaxVolume, b.SumVolume, b.Open, b.Close, b.MinClose, b.MaxClose}
			want := []float64{q.MinLow, q.MaxHigh, q.MaxVolume, q.SumVolume, q.FirstOpen, q.LastClose, q.MinClose, q.MaxClose}
			for i, v := range got {
				if math.Float64bits(v) != math.Float64bits(want[i]) {
					t.Fatalf("range=%v bucket=%d:%d field=%d got=%g want=%g", r, b.From, b.To, i, v, want[i])
				}
			}
			if b.MinCloseIndex != q.MinCloseIndex || b.MaxCloseIndex != q.MaxCloseIndex || b.StartTime != s.Timestamp(b.From) || b.EndTime != s.Timestamp(b.To-1) {
				t.Fatalf("index/timestamp discrepancy: %+v vs %+v", b, q)
			}
		}
	}
}

func TestFusedReplaceBuildMatchesSeparateScan(t *testing.T) {
	bars := makeBars(1_700_000_000_000, 100000, 60_000)
	for i := range bars {
		bars[i].Volume = float64(i%103) / 13
		if i%17 == 0 {
			bars[i].Volume = math.Copysign(0, -1)
		}
	}
	var s Store
	for _, n := range []int{1, 63, 64, 65, 4095, 4096, 4097, 100000, 65, 12000, 100000} {
		if err := s.Replace(bars[:n]); err != nil {
			t.Fatal(err)
		}
		for ci, c := range s.chunks {
			for o := c.start; o < c.end; o++ {
				if got, want := c.barAt(o), bars[(ci<<ChunkShift)+o]; got != want || math.Float64bits(got.Volume) != math.Float64bits(want.Volume) {
					t.Fatalf("transpose mismatch n=%d ci=%d off=%d", n, ci, o)
				}
			}
			for g, node := range c.l0 {
				lo, hi := g<<AggL0Shift, min(c.end, (g+1)<<AggL0Shift)
				want := scanChunkAgg(c, lo, hi)
				if node != want || math.Float64bits(node.SumVolume) != math.Float64bits(want.SumVolume) {
					t.Fatalf("L0 n=%d chunk=%d group=%d got=%+v want=%+v", n, ci, g, node, want)
				}
			}
			before := c.l2
			c.rebuildAllAgg()
			if c.l2 != before || math.Float64bits(c.l2.SumVolume) != math.Float64bits(before.SumVolume) {
				t.Fatalf("L2 mismatch n=%d chunk=%d", n, ci)
			}
		}
	}
}

func TestRangeOHLCMatchesFullAggregation(t *testing.T) {
	bars := makeBars(1_700_000_000_000, 12000, 60_000)
	var s Store
	if err := s.Replace(bars[173:]); err != nil {
		t.Fatal(err)
	}
	if err := s.Prepend(bars[:173]); err != nil {
		t.Fatal(err)
	}
	for from := 0; from < 12000; from += 59 {
		for _, width := range []int{1, 17, 63, 64, 65, 511, 512, 513, 4097, 12000} {
			to := min(s.Len(), from+width)
			q, a := s.RangeOHLC(from, to), s.RangeAgg(from, to)
			if q != (OHLCSummary{MinLow: a.MinLow, MaxHigh: a.MaxHigh, FirstOpen: a.FirstOpen, LastClose: a.LastClose, Valid: a.Valid}) {
				t.Fatalf("OHLC [%d,%d) %+v vs %+v", from, to, q, a)
			}
		}
	}
}

func TestPrimaryLODCacheExactInvalidationAndRelease(t *testing.T) {
	bars := makeBars(1_700_000_000_000, 10000, 60_000)
	var a, b Store
	if err := a.Replace(bars[100:]); err != nil {
		t.Fatal(err)
	}
	if err := b.Replace(bars); err != nil {
		t.Fatal(err)
	}
	var cache LODCache
	check := func(s *Store, from, to, count int) []OHLCVBucket {
		got, want := cache.Query(s, from, to, count), s.QueryLOD(from, to, count)
		if len(got) != len(want) {
			t.Fatal("cached length mismatch")
		}
		for i, v := range got {
			if v != want[i] {
				t.Fatalf("bucket %d cache=%+v reference=%+v", i, v, want[i])
			}
		}
		return got
	}
	p := check(&a, 0, a.Len(), 300)
	if q := check(&a, 0, a.Len(), 300); &p[0] != &q[0] {
		t.Fatal("same generation did not reuse buffer")
	}
	last := a.Bar(a.Len() - 1)
	last.Volume += 123
	if _, _, err := a.Update(last); err != nil {
		t.Fatal(err)
	}
	check(&a, 0, a.Len(), 300)
	if err := a.Prepend(bars[:100]); err != nil {
		t.Fatal(err)
	}
	check(&a, 0, a.Len(), 300)
	check(&a, 10, a.Len()-5, 199)
	check(&b, 0, b.Len(), 300)
	bars[17].Volume += 100
	if err := b.Replace(bars); err != nil {
		t.Fatal(err)
	}
	check(&b, 0, b.Len(), 300)
	cache.Clear()
	if cache.store != nil || cache.valid || len(cache.buckets) != 0 {
		t.Fatal("cache retained stale store")
	}
}
