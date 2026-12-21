package chartcore

import (
	"math"
	"testing"
)

func TestStatelessIndicatorReserveGrowthAndCleanRebuild(t *testing.T) {
	const lookback = 5
	var calls int
	calc := func(in IndicatorInput, v, _ []float64) {
		calls++
		if in.Len() != lookback {
			return
		}
		sum := 0.0
		for i := 0; i < in.Len(); i++ {
			sum += in.Bar(i).Close
		}
		v[1] = sum
		v[0] = in.Current().Close - in.Bar(0).Close
	}
	bars := fixture(1020)
	newSeries := func() *IndicatorSeries { return NewIndicatorSeries(2, 0, lookback, calc) }
	cached := newSeries()
	var s Store
	if err := s.Replace(bars[650:998]); err != nil {
		t.Fatal(err)
	}
	cached.Reset(&s)
	original := &cached.points[0]

	check := func() {
		t.Helper()
		fresh := newSeries()
		fresh.Reset(&s)
		if len(cached.active()) != s.Len()*2 {
			t.Fatalf("exposed reserved space: %d active floats, %d rows", len(cached.active()), s.Len())
		}
		for row := 0; row < s.Len(); row++ {
			for p := range 2 {
				got, want := cached.Value(row, p), fresh.Value(row, p)
				if got != want && !(math.IsNaN(got) && math.IsNaN(want)) {
					t.Fatalf("row %d plot %d: got %v want %v", row, p, got, want)
				}
			}
		}
	}
	prepend := func(page []Bar) {
		t.Helper()
		if err := s.Prepend(page); err != nil {
			t.Fatal(err)
		}
		calls = 0
		cached.Prepend(&s, len(page))
		if calls != min(s.Len(), len(page)+lookback-1) {
			t.Fatalf("recomputed %d rows for page %d", calls, len(page))
		}
		check()
	}
	update := func(bar Bar, expectAppend bool) {
		t.Helper()
		changed, appended, err := s.Update(bar)
		if err != nil || !changed || appended != expectAppend {
			t.Fatalf("update: %v %v %v", changed, appended, err)
		}
		calls = 0
		cached.Update(&s)
		if calls != 1 {
			t.Fatalf("tail recalculation count: %d", calls)
		}
		check()
	}

	prepend(bars[550:650])
	if &cached.points[0] != original || cached.head == 0 || !math.IsNaN(cached.Value(0, 0)) {
		t.Fatal("first page did not reuse the preallocated prefix or leaked a prior row")
	}
	update(bars[998], true)
	edited := bars[998]
	edited.Close, edited.High = edited.Close+2, edited.Close+2
	update(edited, false)
	beforeGrowth := &cached.points[0]
	prepend(bars[240:550])
	if &cached.points[0] == beforeGrowth {
		t.Fatal("fixture did not exhaust the remaining headroom")
	}
	prepend(bars[:240])
	update(bars[999], true)
	editedAgain := bars[999]
	editedAgain.Close, editedAgain.Low = editedAgain.Close-2, editedAgain.Close-2
	update(editedAgain, false)

	if err := s.Replace(nil); err != nil {
		t.Fatal(err)
	}
	cached.Reset(&s)
	if cached.points != nil || cached.head != 0 {
		t.Fatal("cleared series retained its prior prefix")
	}
	prepend(bars[:8])
	update(bars[8], true)
}
