package compute

import (
	"math"
	"testing"
	"time"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
)

var hotspotAggSink OutputAggNode

func BenchmarkOutputAggregateBlock(b *testing.B) {
	for _, gaps := range []bool{false, true} {
		name := "finite"
		if gaps {
			name = "with_gaps"
		}
		b.Run(name, func(b *testing.B) {
			vals := make([]float64, outChunkSize)
			for i := range vals {
				vals[i] = math.Sin(float64(i)/15)*100 + float64(i%17)
				if gaps && (i < 17 || i%97 == 0) {
					vals[i] = math.NaN()
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				for g := 0; g < outAggL0Count; g++ {
					hotspotAggSink = scanOutAgg(vals, g*outAggL0Size, (g+1)*outAggL0Size)
				}
			}
		})
	}
}

func BenchmarkBuiltinBlock100K(b *testing.B) {
	var store data.Store
	if err := store.Replace(testBars(1_700_000_000_000, 100_000, 60_000, 2026)); err != nil {
		b.Fatal(err)
	}
	kdj, _ := NewKDJ("kdj", 9, 3, 3)
	wr, _ := NewWR("wr", 14, 28)
	cci, _ := NewCCI("cci", 14)
	for _, spec := range []NodeSpec{kdj, wr, cci, NewVWAP("vwap")} {
		b.Run(string(spec.ID), func(b *testing.B) {
			eng := NewEngine(time.UTC)
			if err := eng.AddNode(spec); err != nil {
				b.Fatal(err)
			}
			eng.Reset(&store)
			b.ReportAllocs()
			for b.Loop() {
				eng.Reset(&store)
			}
			if eng.Output(spec.ID).Len() != store.Len() {
				b.Fatal("invalid output length")
			}
		})
	}
}

func TestScanOutputAggExactNonfiniteAndFirstTie(t *testing.T) {
	vals := []float64{math.Inf(-1), math.NaN(), math.Copysign(0, -1), 0, 5, 5, math.Inf(1), -3, -3, math.NaN()}
	for from := 0; from < len(vals); from++ {
		for to := from; to <= len(vals); to++ {
			var want OutputAggNode
			for i := from; i < to; i++ {
				v := vals[i]
				if !data.Finite(v) {
					want.HasNaN = true
					continue
				}
				if !want.Valid {
					want.Valid = true
					want.Min, want.Max = v, v
					want.MinPos, want.MaxPos = uint16(i), uint16(i)
					continue
				}
				if v < want.Min {
					want.Min, want.MinPos = v, uint16(i)
				}
				if v > want.Max {
					want.Max, want.MaxPos = v, uint16(i)
				}
			}
			got := scanOutAgg(vals, from, to)
			if got != want || math.Float64bits(got.Min) != math.Float64bits(want.Min) || math.Float64bits(got.Max) != math.Float64bits(want.Max) {
				t.Fatalf("[%d,%d) got=%+v want=%+v", from, to, got, want)
			}
		}
	}
}

var ringMeanSink float64

func BenchmarkRingSMA2000(b *testing.B) {
	for _, tc := range []struct {
		name    string
		pattern []float64
	}{
		{"ordinary", []float64{99.125, 101.25, 104.75, 97.875, 99.5}},
		{"cancellation", []float64{1e100, 1e75, 1e50, 1e25, 1, -1e100, -1e75, -1e50, -1e25, 0}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			r := newRingSMA(2000)
			for i := range r.period {
				r.push(tc.pattern[i%len(tc.pattern)])
			}
			b.ReportAllocs()
			count, reanchors := 0, 0
			for b.Loop() {
				before := r.steps
				ringMeanSink, _ = r.push(tc.pattern[count%len(tc.pattern)])
				if before+1 != r.steps {
					reanchors++
				}
				count++
			}
			b.ReportMetric(float64(reanchors)/float64(b.N), "reanchors/op")
		})
	}
}

func BenchmarkUpdateNode100K(b *testing.B) {
	var store data.Store
	if err := store.Replace(testBars(1_700_000_000_000, 100_000, 60_000, 2026)); err != nil {
		b.Fatal(err)
	}
	var rootCalls, childCalls int
	root := countingNode("root", &rootCalls, 0, InputRef{Kind: InputClose})
	child := countingNode("child", &childCalls, 0, InputRef{Kind: InputNodeOutput, Node: "root"})
	eng := NewEngine(time.UTC)
	for _, s := range []NodeSpec{root, child} {
		if err := eng.AddNode(s); err != nil {
			b.Fatal(err)
		}
	}
	eng.Reset(&store)
	rootCalls, childCalls = 0, 0
	b.ReportAllocs()
	for b.Loop() {
		if err := eng.UpdateNode(root); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(rootCalls)/float64(b.N), "root_calls/op")
	b.ReportMetric(float64(childCalls)/float64(b.N), "child_calls/op")
}
