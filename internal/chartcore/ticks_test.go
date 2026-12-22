package chartcore

import (
	"math"
	"slices"
	"testing"
)

func TestPriceTicksAlignedAndBounded(t *testing.T) {
	got, n := PriceTicks(PriceScale{Low: -3.5, High: 14.3}, 5, .01)
	if !slices.Equal(got[:n], []float64{0, 5, 10}) {
		t.Fatalf("not on the expected grid: %v", got[:n])
	}
	for _, p := range []PriceScale{
		{Low: 1e15, High: math.Nextafter(1e15, math.Inf(1))},
		{Low: 1e100, High: math.Nextafter(1e100, math.Inf(1))},
		{Low: -math.MaxFloat64, High: math.MaxFloat64},
		{Low: 0, High: math.SmallestNonzeroFloat64},
		{Low: 42, High: 42},
		{Low: .004001, High: .004003},
	} {
		values, size := PriceTicks(p, 77, 0)
		if size < 1 || size > 5 {
			t.Fatalf("count %d for %v", size, p)
		}
		for i, tick := range values[:size] {
			if !Finite(tick) || tick < p.Low || tick > p.High || (i > 0 && tick <= values[i-1]) {
				t.Fatalf("invalid ticks for %v: %v", p, values[:size])
			}
		}
	}
	for _, p := range []PriceScale{{Low: math.NaN(), High: 1}, {Low: 2, High: 1}, {Low: 0, High: math.Inf(1)}} {
		if _, count := PriceTicks(p, 5, 0); count != 0 {
			t.Fatalf("invalid scale generated ticks: %v", p)
		}
	}
}

func TestPriceTicksOrdinaryPrecisionAndBoundedFallback(t *testing.T) {
	for _, tc := range []struct {
		low, high, minStep float64
		limit              int
		want               []float64
	}{
		{10.1, 19.9, .01, 4, []float64{12.5, 15, 17.5}},
		{100.2, 109.8, .01, 5, []float64{102, 104, 106, 108}},
		//  The 5-unit grid has only one
		// visible point although a 2.5 grid can yield two.
		{4.2, 9.9, .01, 2, []float64{5, 7.5}},
		{10.001, 10.004, .01, 5, []float64{10.0025}},
		{math.Copysign(0, -1), math.Copysign(0, -1), .01, 4, []float64{0}},
	} {
		ticks, n := PriceTicks(PriceScale{Low: tc.low, High: tc.high}, tc.limit, tc.minStep)
		if !slices.Equal(ticks[:n], tc.want) || (ticks[0] == 0 && math.Signbit(ticks[0])) {
			t.Errorf("[%g,%g] budget %d: got %v, want %v", tc.low, tc.high, tc.limit, ticks[:n], tc.want)
		}
	}
}
