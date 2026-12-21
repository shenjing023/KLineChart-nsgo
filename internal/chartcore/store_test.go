package chartcore

import (
	"errors"
	"math"
	"testing"
)

func fixture(n int) []Bar {
	out := make([]Bar, n)
	for i := range out {
		p := float64(i + 1)
		out[i] = Bar{Timestamp: int64(i) * 60_000, Open: p - .25, High: p + 1, Low: p - 1, Close: p, Volume: 100 * p}
	}
	return out
}

func TestPrependMatchesFreshLoad(t *testing.T) {
	bars := fixture(78)
	var partial, full Store
	if err := partial.Replace(bars[27:]); err != nil {
		t.Fatal(err)
	}
	for _, page := range [][]Bar{bars[14:27], bars[:14]} {
		if err := partial.Prepend(page); err != nil {
			t.Fatal(err)
		}
	}
	if err := full.Replace(bars); err != nil {
		t.Fatal(err)
	}
	if full.Len() != partial.Len() {
		t.Fatal("prepend changed row count")
	}
	for i := range bars {
		if full.Bar(i) != partial.Bar(i) {
			t.Fatalf("row %d changed", i)
		}
		for j, want := range full.Average(i) {
			got := partial.Average(i)[j]
			if want != got && !(math.IsNaN(want) && math.IsNaN(got)) {
				t.Fatalf("average[%d,%d]=%g want %g", i, j, got, want)
			}
		}
	}
	bars[0].Close = 999
	if partial.Bar(0).Close != 1 {
		t.Fatal("history page aliases caller's slice")
	}
}

func TestRejectedBatchLeavesHistoryAndIndicatorsUnchanged(t *testing.T) {
	bars := fixture(46)
	var s Store
	if err := s.Replace(bars[20:]); err != nil {
		t.Fatal(err)
	}
	before := s.Bar(0)
	lastIndex := s.Len() - 1
	beforeMA := s.Average(lastIndex)
	bad := [][]Bar{
		{bars[4], bars[3]},
		{bars[4], bars[4]},
		{bars[19], bars[20]},
		{{Timestamp: 0, High: math.NaN()}},
		{{Timestamp: 0, Open: math.Inf(1)}},
		{{Timestamp: 0, Volume: -1}},
		{{Timestamp: 0, Open: 1, High: 0}},
	}
	want := []error{ErrBarOrder, ErrBarOrder, ErrBarOrder, ErrInvalidBar, ErrInvalidBar, ErrInvalidBar, ErrInvalidBar}
	for i, b := range bad {
		if err := s.Prepend(b); !errors.Is(err, want[i]) {
			t.Fatalf("bad page %d: %v want %v", i, err, want[i])
		}
		if s.Len() != 26 || s.Bar(0) != before || s.Average(lastIndex) != beforeMA {
			t.Fatalf("bad page %d mutated old store", i)
		}
	}
	if err := s.Replace(bad[0]); !errors.Is(err, ErrBarOrder) || s.Len() != 26 {
		t.Fatal("invalid reset mutated store")
	}
	if err := s.Prepend(nil); err != nil || s.Len() != 26 {
		t.Fatal("empty prepend is not a no-op")
	}
}

func TestAverageWarmupAndIdempotentTailUpdate(t *testing.T) {
	bars := fixture(25)
	var s Store
	if err := s.Replace(bars); err != nil {
		t.Fatal(err)
	}
	for j, p := range AveragePeriods() {
		if !math.IsNaN(s.Average(p - 2)[j]) || math.IsNaN(s.Average(p - 1)[j]) {
			t.Fatalf("MA%d warmup", p)
		}
	}
	if got := s.Average(24); got != [3]float64{23, 20.5, 15.5} {
		t.Fatalf("last MA before edit = %v", got)
	}
	b := bars[24]
	b.Close, b.High = 30, 30
	changed, appended, err := s.Update(b)
	if err != nil || !changed || appended || s.Len() != 25 {
		t.Fatalf("replacement = %v %v %v", changed, appended, err)
	}
	if got := s.Average(24); got != [3]float64{24, 21, 15.75} {
		t.Fatalf("last MA after edit = %v", got)
	}
	if changed, appended, err := s.Update(b); err != nil || changed || appended {
		t.Fatalf("identical update = %v %v %v", changed, appended, err)
	}
	if changed, appended, err := s.Update(bars[12]); !errors.Is(err, ErrBarOrder) || changed || appended {
		t.Fatalf("old update = %v %v %v", changed, appended, err)
	}
	b.Timestamp++
	if changed, appended, err := s.Update(b); err != nil || !changed || !appended || s.Len() != 26 {
		t.Fatalf("new update = %v %v %v", changed, appended, err)
	}
}

func BenchmarkVisibleScale100K(b *testing.B) {
	var s Store
	if err := s.Replace(fixture(100_000)); err != nil {
		b.Fatal(err)
	}
	r := Range{99_750, 100_000}
	b.ReportAllocs()
	for b.Loop() {
		ScaleFor(&s, r, 2)
	}
}

func TestHistoryReserveGrowthWithAppendReplaceAndTimestampIndex(t *testing.T) {
	bars := fixture(820)
	var got, want Store
	if err := got.Replace(bars[610:800]); err != nil {
		t.Fatal(err)
	}
	originalBacking := &got.bars[0]
	if err := got.Prepend(bars[420:610]); err != nil {
		t.Fatal(err)
	}
	if &got.bars[0] != originalBacking {
		t.Fatal("first page displaced the reserved store")
	}
	if idx, ok := got.Index(bars[419].Timestamp); ok || idx != 0 {
		t.Error("unused headroom leaked into timestamp index")
	}
	if err := got.Prepend(bars[:420]); err != nil {
		t.Fatal(err)
	}
	if &got.bars[0] == originalBacking {
		t.Fatal("expected page to exhaust the reserve")
	}
	for _, b := range bars[800:] {
		if _, created, err := got.Update(b); err != nil || !created {
			t.Fatalf("append: %v %v", created, err)
		}
	}
	tail := &bars[len(bars)-1]
	tail.Close, tail.High = tail.Close+2, tail.Close+2
	if _, created, err := got.Update(*tail); err != nil || created {
		t.Fatalf("replace tail: %v %v", created, err)
	}
	if err := want.Replace(bars); err != nil {
		t.Fatal(err)
	}
	for i, b := range bars {
		if j, ok := got.Index(b.Timestamp); !ok || i != j || got.Bar(i) != want.Bar(i) {
			t.Fatalf("row/index %d -> %d, %v", i, j, ok)
		}
		for j, a := range got.Average(i) {
			w := want.Average(i)[j]
			if a != w && !(math.IsNaN(a) && math.IsNaN(w)) {
				t.Fatalf("MA[%d][%d] = %g want %g", i, j, a, w)
			}
		}
	}
	if err := got.Replace(nil); err != nil || got.Len() != 0 || got.head != 0 {
		t.Fatalf("clear retained data: %d %v", got.Len(), err)
	}
	if err := got.Prepend(bars[:1]); err != nil || got.Bar(0) != bars[0] {
		t.Fatalf("prepend into cleared store: %v", err)
	}
}
