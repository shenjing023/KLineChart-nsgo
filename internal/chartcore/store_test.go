package chartcore

import (
	"errors"
	"math"
	"reflect"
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
	if !reflect.DeepEqual(full.bars, partial.bars) {
		t.Fatal("prepend changed bars")
	}
	for i := range bars {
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
