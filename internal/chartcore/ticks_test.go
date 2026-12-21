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
		{1e15, math.Nextafter(1e15, math.Inf(1))},
		{1e100, math.Nextafter(1e100, math.Inf(1))},
		{-math.MaxFloat64, math.MaxFloat64},
		{0, math.SmallestNonzeroFloat64},
		{42, 42},
		{.004001, .004003},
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
