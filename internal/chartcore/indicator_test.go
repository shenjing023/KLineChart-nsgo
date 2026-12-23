package chartcore

import (
	"fmt"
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

func TestStatefulIndicatorMemoryAndTailCheckpoint(t *testing.T) {
	const plots, state = 2, 3
	calc := func(in IndicatorInput, values, nextState []float64) {
		a, b, c := in.PreviousState(0), in.PreviousState(1), in.PreviousState(2)
		if math.IsNaN(a) {
			a = 0
		}
		if math.IsNaN(b) {
			b = 0
		}
		if math.IsNaN(c) {
			c = 0
		}
		cur := in.Current()
		values[0] = a + cur.Close
		values[1] = b + cur.Volume/100
		nextState[0] = values[0]
		nextState[1] = values[1]
		nextState[2] = c + 1
	}
	bars := fixture(24)
	var store Store
	if err := store.Replace(bars[10:22]); err != nil {
		t.Fatal(err)
	}
	series := NewIndicatorSeries(plots, state, 1, calc)
	series.Reset(&store)
	check := func(label string) {
		t.Helper()
		if len(series.points) != store.Len()*plots {
			t.Fatalf("%s: points len = %d, want %d", label, len(series.points), store.Len()*plots)
		}
		fresh := NewIndicatorSeries(plots, state, 1, calc)
		fresh.Reset(&store)
		for row := 0; row < store.Len(); row++ {
			for p := range plots {
				got, want := series.Value(row, p), fresh.Value(row, p)
				if got != want && !(math.IsNaN(got) && math.IsNaN(want)) {
					t.Fatalf("%s: row %d plot %d = %v, want %v", label, row, p, got, want)
				}
			}
		}
	}
	check("initial")

	last := bars[21]
	for i := 1; i <= 3; i++ {
		last.Close++
		last.High = last.Close + 1
		last.Volume += float64(100 * i)
		changed, appended, err := store.Update(last)
		if err != nil || !changed || appended {
			t.Fatalf("replace %d: changed=%v appended=%v err=%v", i, changed, appended, err)
		}
		series.Update(&store)
		check(fmt.Sprintf("replace %d", i))
	}

	next := bars[22]
	changed, appended, err := store.Update(next)
	if err != nil || !changed || !appended {
		t.Fatalf("append: changed=%v appended=%v err=%v", changed, appended, err)
	}
	series.Update(&store)
	check("append")

	next.Close += 5
	next.High = next.Close + 1
	changed, appended, err = store.Update(next)
	if err != nil || !changed || appended {
		t.Fatalf("append replace: changed=%v appended=%v err=%v", changed, appended, err)
	}
	series.Update(&store)
	check("append replace")

	if err := store.Prepend(bars[4:10]); err != nil {
		t.Fatal(err)
	}
	series.Prepend(&store, 6)
	check("prepend")

	if err := store.Replace(nil); err != nil {
		t.Fatal(err)
	}
	series.Reset(&store)
	if series.points != nil || series.rows != 0 {
		t.Fatalf("cleared series retained state: points=%d rows=%d", len(series.points), series.rows)
	}
}
