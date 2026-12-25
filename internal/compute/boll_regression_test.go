package compute

import (
	"fmt"
	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"math"
	"math/big"
	"testing"
	"time"
)

func TestClosureReviewBOLLPaths(t *testing.T) {
	cases := []struct {
		name   string
		vals   []float64
		period int
		expect [3]float64
	}{
		{"after-outlier-flat", []float64{1e18, 10, 10}, 2, [3]float64{10, 10, 10}},
		{"after-outlier-narrow", []float64{1e18, 10, 11}, 2, [3]float64{10.5, 11.5, 9.5}},
		{"after-outlier-narrow-1e12", []float64{1e12, 10, 11}, 2, [3]float64{10.5, 11.5, 9.5}},
		{"signed-cancellation", []float64{1e18, 1, -1e18}, 3, [3]float64{1. / 3, 0, 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bars := make([]data.Bar, len(tc.vals))
			for i, v := range tc.vals {
				bars[i] = data.Bar{Timestamp: int64(1000 + i), Open: v, High: v, Low: v, Close: v, Volume: 1}
			}
			spec, err := NewBOLL("boll", InputRef{Kind: InputClose}, tc.period, 2)
			if err != nil {
				t.Fatal(err)
			}
			makeEngine := func(b []data.Bar) (*Engine, *data.Store) {
				var st data.Store
				if err := st.Replace(b); err != nil {
					t.Fatal(err)
				}
				e := NewEngine(time.UTC)
				if err := e.AddNode(spec); err != nil {
					t.Fatal(err)
				}
				e.Reset(&st)
				return e, &st
			}
			end := len(bars) - 1
			vec := func(e *Engine) [3]float64 {
				return [3]float64{e.Output("boll").Value(end, 0), e.Output("boll").Value(end, 1), e.Output("boll").Value(end, 2)}
			}
			full, st := makeEngine(bars)
			f := vec(full)
			full.UpdateTail(st, false)
			replace := vec(full)
			appendE, appendSt := makeEngine(bars[:end])
			appended, changed, err := appendSt.Update(bars[end])
			if err != nil || !appended || !changed {
				t.Fatal("append fixture", appended, changed, err)
			}
			appendE.UpdateTail(appendSt, true)
			a := vec(appendE)
			prependE, prependSt := makeEngine(bars[1:])
			if err := prependSt.Prepend(bars[:1]); err != nil {
				t.Fatal(err)
			}
			prependE.Prepend(prependSt, 1)
			p := vec(prependE)
			t.Logf("expected %v | full %v replace %v append %v prepend %v", tc.expect, f, replace, a, p)
			for name, v := range map[string][3]float64{"full": f, "replace": replace, "append": a, "prepend": p} {
				limit := 3
				if tc.name == "signed-cancellation" {
					limit = 1
				}
				for i := range limit {
					if math.IsNaN(v[i]) || math.Abs(v[i]-tc.expect[i]) > 1e-9 {
						t.Errorf("%s[%d]=%.17g want %.17g", name, i, v[i], tc.expect[i])
					}
				}
			}
		})
	}
}

// Exact rational population variance oracle, independent of rolling algorithm.
func bollOracle(values []float64) (float64, float64) {
	var sum, sq, x, tmp, den, mean, bigVariance big.Rat
	den.SetInt64(int64(len(values)))
	for _, v := range values {
		if !data.Finite(v) {
			return math.NaN(), math.NaN()
		}
		x.SetFloat64(v)
		sum.Add(&sum, &x)
		tmp.Mul(&x, &x)
		sq.Add(&sq, &tmp)
	}
	mean.Quo(&sum, &den)
	bigVariance.Quo(&sq, &den)
	tmp.Mul(&mean, &mean)
	bigVariance.Sub(&bigVariance, &tmp)
	avg, _ := mean.Float64()
	f := new(big.Float).SetPrec(256).SetRat(&bigVariance)
	f.Sqrt(f)
	std, _ := f.Float64()
	return avg, std
}

func TestBOLLOracleRollingAndTail(t *testing.T) {
	for _, p := range []int{2, 3, 20, 200, 2000} {
		t.Run(fmt.Sprint(p), func(t *testing.T) {
			const n = 8500
			values := make([]float64, n)
			for i := range values {
				values[i] = 100000 + float64(i%17)*0.001
			}
			values[2100] = 1e18
			values[4200] = 1e12
			values[6200] = math.NaN()
			copy(values[6300:], []float64{1e18, 1, -1e18, 10, 11})
			src := NewOutputStore(1)
			src.Reset(n)
			for i, v := range values {
				src.Set(i, 0, v)
			}
			inputs := []SeriesView{{kind: InputNodeOutput, out: src}}
			out := NewOutputStore(3)
			out.Reset(n)
			k := &bollKernel{period: p, mult: 2}
			k.ComputeRange(Context{}, nil, inputs, out, 0, n, true)
			r := newRingWelford(p)
			for i, v := range values {
				avg, std, ok := r.push(v)
				if i+1 < p {
					continue
				}
				// Include each outlier exit, reset boundary, and periodic rebuild.
				if i%199 != 0 && i != 2100+p && i != 4200+p && i != 6302 && i != 6200+p && i != 4096 && i != 8192 {
					continue
				}
				wa, ws := bollOracle(values[i+1-p : i+1])
				if math.IsNaN(wa) {
					if ok || !math.IsNaN(out.Value(i, 0)) {
						t.Fatalf("gap row=%d", i)
					}
					continue
				}
				closeEnough := func(g, w float64) bool { return g == w || math.Abs(g-w) <= math.Abs(w)*1e-8 }
				if !ok || !closeEnough(avg, wa) || !closeEnough(std, ws) {
					t.Fatalf("row=%d mean=%g want=%g std=%g want=%g", i, avg, wa, std, ws)
				}
				partial := NewOutputStore(3)
				partial.Reset(i + 1)
				partialSrc := NewOutputStore(1)
				partialSrc.Reset(i + 1)
				for j, x := range values[:i+1] {
					partialSrc.Set(j, 0, x)
				}
				k.UpdateTail(Context{}, nil, []SeriesView{{kind: InputNodeOutput, out: partialSrc}}, partial, false)
				for j, w := range []float64{wa, wa + 2*ws, wa - 2*ws} {
					if !closeEnough(partial.Value(i, j), w) || !closeEnough(out.Value(i, j), w) {
						t.Fatalf("row=%d plot=%d full=%g tail=%g want=%g", i, j, out.Value(i, j), partial.Value(i, j), w)
					}
				}
			}
		})
	}
}

func BenchmarkBOLLClosure(b *testing.B) {
	for _, p := range []int{20, 2000} {
		for _, adverse := range []bool{false, true} {
			b.Run(fmt.Sprintf("p%d/adverse=%v", p, adverse), func(b *testing.B) {
				const n = 100000
				src := NewOutputStore(1)
				src.Reset(n)
				for i := range n {
					v := 100 + float64(i%101)*0.01
					if adverse && i%(p+1) == 0 {
						v = 1e18
					}
					src.Set(i, 0, v)
				}
				inputs := []SeriesView{{kind: InputNodeOutput, out: src}}
				out := NewOutputStore(3)
				out.Reset(n)
				k := &bollKernel{period: p, mult: 2}
				b.Run("reset", func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						k.ComputeRange(Context{}, nil, inputs, out, 0, n, true)
					}
				})
				b.Run("tail", func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						k.UpdateTail(Context{}, nil, inputs, out, false)
					}
				})
				b.Run("prepend", func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						k.ComputeRange(Context{}, nil, inputs, out, 0, p+200, false)
					}
				})
			})
		}
	}
}

func TestBOLLExtremeCustomOutputMoments(t *testing.T) {
	for _, values := range [][]float64{
		{1e-300, 2e-300, -1e-300, math.SmallestNonzeroFloat64},
		{1e300, -1e300, 1, 10, 11},
		{1e18, 1, -1e18, 0, 0},
	} {
		for _, p := range []int{2, 3} {
			r := newRingWelford(p)
			for i, v := range values {
				m, s, ok := r.push(v)
				if i+1 < p {
					continue
				}
				wm, ws := bollOracle(values[i+1-p : i+1])
				equal := func(a, b float64) bool {
					return a == b || math.Abs(a-b) <= max(math.SmallestNonzeroFloat64, math.Abs(b)*1e-8)
				}
				if !ok || !equal(m, wm) || !equal(s, ws) {
					t.Fatalf("%v period=%d row=%d got %g,%g want %g,%g", values, p, i, m, s, wm, ws)
				}
			}
		}
	}
}

func BenchmarkBOLLClosureSigned(b *testing.B) {
	for _, p := range []int{20, 2000} {
		b.Run(fmt.Sprint(p), func(b *testing.B) {
			const n = 100000
			src := NewOutputStore(1)
			src.Reset(n)
			for i := range n {
				src.Set(i, 0, float64(i%20-10)+0.5)
			}
			inputs := []SeriesView{{kind: InputNodeOutput, out: src}}
			out := NewOutputStore(3)
			out.Reset(n)
			k := &bollKernel{period: p, mult: 2}
			b.ReportAllocs()
			for b.Loop() {
				k.ComputeRange(Context{}, nil, inputs, out, 0, n, true)
			}
		})
	}
}

func TestBOLLCenteredSignedUsesOneSharedRing(t *testing.T) {
	for _, p := range []int{20, 2000} {
		r := newRingWelford(p)
		values := make([]float64, 9000)
		for i := range values {
			values[i] = float64(i%20-10) + 0.5
		}
		for i, v := range values {
			m, s, ok := r.push(v)
			if i+1 < p {
				continue
			}
			if !ok || m != 0 || math.Abs(s-math.Sqrt(33.25)) > 1e-10 {
				t.Fatalf("p=%d row=%d mean=%g std=%g", p, i, m, s)
			}
			if r.exact != nil {
				t.Fatal("well-conditioned signed variance entered exact squares mode")
			}
		}
		if !r.meanActive || &r.meanRing.buf[0] != &r.buf[0] {
			t.Fatal("compensated signed mean must share ring storage")
		}
	}
}
