package data

import (
	"errors"
	"math"
	"math/rand/v2"
	"testing"
)

func makeBars(startTS int64, n int, step int64) []Bar {
	out := make([]Bar, n)
	for i := range n {
		base := 100.0 + math.Sin(float64(startTS/step+int64(i))/13.0)*12.0
		delta := float64((i%5)-2) * 0.4
		cl := base + delta
		out[i] = Bar{
			Timestamp: startTS + int64(i)*step,
			Open:      base,
			High:      max(base, cl) + 1.25 + float64(i%3)*0.1,
			Low:       min(base, cl) - 1.25 - float64(i%4)*0.1,
			Close:     cl,
			Volume:    1000 + float64((i*37)%500),
		}
	}
	return out
}

func assertStoreInvariants(t *testing.T, s *Store, want []Bar) {
	t.Helper()
	if s.Len() != len(want) {
		t.Fatalf("Len() = %d, want %d", s.Len(), len(want))
	}
	if len(want) == 0 {
		if len(s.chunks) != 0 || len(s.minTS) != 0 || len(s.maxTS) != 0 {
			t.Fatalf("empty store has stale metadata: chunks=%d minTS=%d maxTS=%d", len(s.chunks), len(s.minTS), len(s.maxTS))
		}
		return
	}
	if len(s.minTS) != len(s.chunks) || len(s.maxTS) != len(s.chunks) {
		t.Fatalf("chunk bounds mismatch: chunks=%d minTS=%d maxTS=%d", len(s.chunks), len(s.minTS), len(s.maxTS))
	}
	if len(s.chunks) == 1 {
		c := s.chunks[0]
		if c.start < 0 || c.start >= c.end || c.end > len(c.timestamps) || len(c.timestamps) > ChunkSize {
			t.Fatalf("single-chunk invariant broken: start=%d end=%d cap=%d", c.start, c.end, len(c.timestamps))
		}
		if c.end-c.start != s.count {
			t.Fatalf("single-chunk count mismatch: %d != %d", c.end-c.start, s.count)
		}
	} else {
		total := 0
		for ci, c := range s.chunks {
			if len(c.timestamps) != ChunkSize {
				t.Fatalf("multi-chunk[%d] len=%d, want %d", ci, len(c.timestamps), ChunkSize)
			}
			switch ci {
			case 0:
				if c.start < 0 || c.start >= ChunkSize || c.end != ChunkSize {
					t.Fatalf("first chunk invariant broken: start=%d end=%d", c.start, c.end)
				}
			case len(s.chunks) - 1:
				if c.start != 0 || c.end <= 0 || c.end > ChunkSize {
					t.Fatalf("last chunk invariant broken: start=%d end=%d", c.start, c.end)
				}
			default:
				if c.start != 0 || c.end != ChunkSize {
					t.Fatalf("middle chunk[%d] not full: start=%d end=%d", ci, c.start, c.end)
				}
			}
			if s.minTS[ci] != c.timestamps[c.start] || s.maxTS[ci] != c.timestamps[c.end-1] {
				t.Fatalf("chunk[%d] min/maxTS mismatch", ci)
			}
			total += c.end - c.start
		}
		if total != s.count {
			t.Fatalf("chunk sum %d != count %d", total, s.count)
		}
	}

	step := max(1, len(want)/128)
	for i := 0; i < len(want); i += step {
		if got := s.Bar(i); got != want[i] {
			t.Fatalf("Bar(%d) = %+v, want %+v", i, got, want[i])
		}
		if idx, ok := s.Index(want[i].Timestamp); !ok || idx != i {
			t.Fatalf("Index(%d) = (%d,%v), want (%d,true)", want[i].Timestamp, idx, ok, i)
		}
		if idx, ok := s.FloorIndex(want[i].Timestamp); !ok || idx != i {
			t.Fatalf("FloorIndex(%d) = (%d,%v), want (%d,true)", want[i].Timestamp, idx, ok, i)
		}
	}
	last := len(want) - 1
	if got := s.Bar(last); got != want[last] {
		t.Fatalf("Bar(last=%d) = %+v, want %+v", last, got, want[last])
	}
	copied := s.CopyBars(0, s.Len(), nil)
	if len(copied) != len(want) {
		t.Fatalf("CopyBars len = %d, want %d", len(copied), len(want))
	}
	for i := range want {
		if copied[i] != want[i] {
			t.Fatalf("CopyBars[%d] = %+v, want %+v", i, copied[i], want[i])
		}
	}
}

func TestStoreBoundarySizes(t *testing.T) {
	sizes := []int{0, 1, 63, 64, 65, 200, 512, 4095, 4096, 4097, 8192, 8193}
	const step = int64(60_000)

	for _, n := range sizes {
		var s Store
		base := makeBars(1_700_000_000_000, n, step)
		if err := s.Replace(base); err != nil {
			t.Fatalf("Replace(%d): %v", n, err)
		}
		assertStoreInvariants(t, &s, base)

		for _, prep := range []int{0, 1, 64, 4095, 4096, 4097} {
			var s2 Store
			if err := s2.Replace(base); err != nil {
				t.Fatalf("Replace(%d): %v", n, err)
			}
			startTS := int64(1_700_000_000_000) - int64(prep)*step
			page := makeBars(startTS, prep, step)
			if err := s2.Prepend(page); err != nil {
				t.Fatalf("Prepend(%d onto %d): %v", prep, n, err)
			}
			want := append(append([]Bar(nil), page...), base...)
			assertStoreInvariants(t, &s2, want)

			// Append two bars across chunk boundary.
			for k := range 2 {
				ts := int64(1_700_000_000_000) + int64(n+k)*step
				nb := makeBars(ts, 1, step)[0]
				appended, changed, err := s2.Update(nb)
				if err != nil || !appended || !changed {
					t.Fatalf("Update append (%d+%d): appended=%v changed=%v err=%v", n, prep, appended, changed, err)
				}
				want = append(want, nb)
			}
			assertStoreInvariants(t, &s2, want)
		}
	}
}

func TestStoreSingleChunkPrependTransitions(t *testing.T) {
	const step = int64(60_000)
	var s Store
	// Start with small single chunk (200 bars, start=0, end=200).
	cur := makeBars(1_700_000_000_000, 200, step)
	if err := s.Replace(cur); err != nil {
		t.Fatal(err)
	}
	assertStoreInvariants(t, &s, cur)

	// 1. Prepend 100 -> promotes to single 4096 chunk with headroom on both sides.
	p1 := makeBars(cur[0].Timestamp-100*step, 100, step)
	if err := s.Prepend(p1); err != nil {
		t.Fatal(err)
	}
	cur = append(append([]Bar(nil), p1...), cur...)
	assertStoreInvariants(t, &s, cur)

	// 2. Prepend 50 -> writes directly into [start-50 : start] in place.
	p2 := makeBars(cur[0].Timestamp-50*step, 50, step)
	if err := s.Prepend(p2); err != nil {
		t.Fatal(err)
	}
	cur = append(append([]Bar(nil), p2...), cur...)
	assertStoreInvariants(t, &s, cur)

	// 3. Append 10 bars into trailing reserve.
	for i := range 10 {
		b := makeBars(cur[len(cur)-1].Timestamp+step+int64(i)*0, 1, step)[0]
		if _, _, err := s.Update(b); err != nil {
			t.Fatal(err)
		}
		cur = append(cur, b)
	}
	assertStoreInvariants(t, &s, cur)

	// 4. Prepend 4500 -> overflows single chunk while start > 0 and end < 4096.
	p3 := makeBars(cur[0].Timestamp-4500*step, 4500, step)
	if err := s.Prepend(p3); err != nil {
		t.Fatal(err)
	}
	cur = append(append([]Bar(nil), p3...), cur...)
	assertStoreInvariants(t, &s, cur)

	// 5. Prepend into right-aligned first chunk's empty prefix.
	p4 := makeBars(cur[0].Timestamp-120*step, 120, step)
	if err := s.Prepend(p4); err != nil {
		t.Fatal(err)
	}
	cur = append(append([]Bar(nil), p4...), cur...)
	assertStoreInvariants(t, &s, cur)
}

func TestStoreValidationAtomicity(t *testing.T) {
	const step = int64(60_000)
	var s Store
	initial := makeBars(1_700_000_000_000, 10, step)
	if err := s.Replace(initial); err != nil {
		t.Fatal(err)
	}
	rev := s.Rev()

	invalidCases := []struct {
		name string
		bars []Bar
		want error
	}{
		{"nan_close", []Bar{{Timestamp: 1, Open: 1, High: 2, Low: 0.5, Close: math.NaN(), Volume: 1}}, ErrInvalidBar},
		{"inf_high", []Bar{{Timestamp: 1, Open: 1, High: math.Inf(1), Low: 0.5, Close: 1, Volume: 1}}, ErrInvalidBar},
		{"huge_mag", []Bar{{Timestamp: 1, Open: 1e101, High: 1e101, Low: 1e101, Close: 1e101, Volume: 1}}, ErrInvalidBar},
		{"neg_volume", []Bar{{Timestamp: 1, Open: 1, High: 2, Low: 0.5, Close: 1, Volume: -1}}, ErrInvalidBar},
		{"high_below_open", []Bar{{Timestamp: 1, Open: 5, High: 4, Low: 1, Close: 2, Volume: 1}}, ErrInvalidBar},
		{"low_above_close", []Bar{{Timestamp: 1, Open: 5, High: 6, Low: 4, Close: 3, Volume: 1}}, ErrInvalidBar},
		{"dup_ts", []Bar{
			{Timestamp: 100, Open: 1, High: 2, Low: 1, Close: 1.5, Volume: 1},
			{Timestamp: 100, Open: 1, High: 2, Low: 1, Close: 1.5, Volume: 1},
		}, ErrBarOrder},
		{"desc_ts", []Bar{
			{Timestamp: 200, Open: 1, High: 2, Low: 1, Close: 1.5, Volume: 1},
			{Timestamp: 100, Open: 1, High: 2, Low: 1, Close: 1.5, Volume: 1},
		}, ErrBarOrder},
	}

	for _, tc := range invalidCases {
		if err := s.Replace(tc.bars); !errors.Is(err, tc.want) {
			t.Errorf("Replace(%s) err = %v, want %v", tc.name, err, tc.want)
		}
		if s.Rev() != rev {
			t.Fatalf("Replace(%s) mutated rev", tc.name)
		}
	}

	// Overlapping prepend rejected.
	overlap := makeBars(initial[0].Timestamp, 3, step)
	if err := s.Prepend(overlap); !errors.Is(err, ErrBarOrder) {
		t.Fatalf("Prepend overlap err = %v, want ErrBarOrder", err)
	}
	// Backward update rejected.
	if _, _, err := s.Update(initial[0]); !errors.Is(err, ErrBarOrder) {
		t.Fatalf("Update backward err = %v, want ErrBarOrder", err)
	}
	if s.Rev() != rev {
		t.Fatalf("rejected mutations changed rev: %d != %d", s.Rev(), rev)
	}
	assertStoreInvariants(t, &s, initial)
}

func TestStoreUpdateIdempotentAndDriftFree(t *testing.T) {
	const step = int64(60_000)
	var s Store
	bars := makeBars(1_700_000_000_000, 130, step)
	if err := s.Replace(bars); err != nil {
		t.Fatal(err)
	}
	rev := s.Rev()

	last := bars[len(bars)-1]
	appended, changed, err := s.Update(last)
	if err != nil || appended || changed || s.Rev() != rev {
		t.Fatalf("idempotent update: appended=%v changed=%v err=%v rev=%d/%d", appended, changed, err, s.Rev(), rev)
	}

	// Repeatedly oscillate last bar volume across huge and tiny values to verify
	// fresh segment recomputation prevents floating-point subtraction drift.
	for i := range 1000 {
		mod := last
		if i%2 == 0 {
			mod.Volume = 1e15 + float64(i)
		} else {
			mod.Volume = 0.25
		}
		appended, changed, err := s.Update(mod)
		if err != nil || appended || !changed {
			t.Fatalf("step %d update failed: %v %v %v", i, appended, changed, err)
		}
	}
	bars[len(bars)-1].Volume = 0.25
	got := s.RangeAgg(0, s.Len())
	var wantSum float64
	for _, b := range bars {
		wantSum += b.Volume
	}
	if math.Abs(got.SumVolume-wantSum) > 1e-6 {
		t.Fatalf("SumVolume drifted: got %.10f want %.10f", got.SumVolume, wantSum)
	}
}

func TestStoreIndexFloorAndRangeByTime(t *testing.T) {
	const step = int64(60_000)
	var s Store
	bars := makeBars(1_000_000, 5000, step)
	if err := s.Replace(bars); err != nil {
		t.Fatal(err)
	}

	if idx, ok := s.Index(bars[0].Timestamp - 1); ok || idx != -1 {
		t.Fatalf("Index before start = (%d,%v)", idx, ok)
	}
	if idx, ok := s.FloorIndex(bars[0].Timestamp - 1); ok || idx != -1 {
		t.Fatalf("FloorIndex before start = (%d,%v)", idx, ok)
	}
	if idx, ok := s.FloorIndex(bars[len(bars)-1].Timestamp + 99999); !ok || idx != len(bars)-1 {
		t.Fatalf("FloorIndex after end = (%d,%v)", idx, ok)
	}
	// Midpoint between bar 4095 and 4096 (cross-chunk gap).
	mid := bars[4095].Timestamp + step/2
	if idx, ok := s.Index(mid); ok || idx != -1 {
		t.Fatalf("Index gap = (%d,%v)", idx, ok)
	}
	if idx, ok := s.FloorIndex(mid); !ok || idx != 4095 {
		t.Fatalf("FloorIndex cross-chunk gap = (%d,%v), want 4095", idx, ok)
	}
	from, to := s.RangeByTime(bars[10].Timestamp+1, bars[4100].Timestamp-1)
	if from != 11 || to != 4100 {
		t.Fatalf("RangeByTime = [%d,%d), want [11,4100)", from, to)
	}
	if f2, t2 := s.RangeByTime(bars[10].Timestamp+1, bars[10].Timestamp+2); f2 != 0 || t2 != 0 {
		t.Fatalf("empty RangeByTime = [%d,%d)", f2, t2)
	}
}

func FuzzStoreOps(f *testing.F) {
	f.Add(uint64(1), uint64(42))
	f.Add(uint64(99), uint64(123456))
	f.Add(uint64(4096), uint64(777))

	f.Fuzz(func(t *testing.T, seed1, seed2 uint64) {
		rng := rand.New(rand.NewPCG(seed1, seed2))
		var s Store
		var ref []Bar
		const step = int64(60_000)

		for range 40 {
			op := rng.IntN(5)
			switch op {
			case 0: // Replace
				n := rng.IntN(4200)
				if rng.IntN(3) == 0 {
					n = rng.IntN(30)
				}
				bars := makeBars(1_700_000_000_000, n, step)
				if err := s.Replace(bars); err != nil {
					t.Fatal(err)
				}
				ref = bars
			case 1: // Prepend
				k := rng.IntN(4200)
				if rng.IntN(2) == 0 {
					k = rng.IntN(150)
				}
				baseTS := int64(1_700_000_000_000)
				if len(ref) > 0 {
					baseTS = ref[0].Timestamp
				}
				page := makeBars(baseTS-int64(k)*step, k, step)
				if err := s.Prepend(page); err != nil {
					t.Fatal(err)
				}
				ref = append(append([]Bar(nil), page...), ref...)
			case 2: // Append
				ts := int64(1_700_000_000_000)
				if len(ref) > 0 {
					ts = ref[len(ref)-1].Timestamp + step
				}
				b := makeBars(ts, 1, step)[0]
				if _, _, err := s.Update(b); err != nil {
					t.Fatal(err)
				}
				ref = append(ref, b)
			case 3: // Replace tail
				if len(ref) == 0 {
					continue
				}
				b := ref[len(ref)-1]
				b.Close = b.Open + float64(rng.IntN(7)-3)*0.25
				b.High = max(b.High, b.Close)
				b.Low = min(b.Low, b.Close)
				b.Volume = float64(rng.IntN(10000))
				if _, _, err := s.Update(b); err != nil {
					t.Fatal(err)
				}
				ref[len(ref)-1] = b
			case 4: // RangeAgg check
				if len(ref) == 0 {
					continue
				}
				a := rng.IntN(len(ref))
				b := a + 1 + rng.IntN(len(ref)-a)
				got := s.RangeAgg(a, b)
				want := naiveRangeAgg(ref, a, b)
				assertRangeSummaryEqual(t, got, want)
			}
			if len(ref) > 18000 {
				ref = ref[len(ref)-5000:]
				if err := s.Replace(ref); err != nil {
					t.Fatal(err)
				}
			}
		}
		assertStoreInvariants(t, &s, ref)
	})
}
