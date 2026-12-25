package scene

import (
	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"testing"
)

func BenchmarkAlignHeterogeneous100K(b *testing.B) {
	const ts = 1_700_000_000_000
	var p, s data.Store
	if err := p.Replace(makeSceneBars(ts, 100000, 60_000, 100)); err != nil {
		b.Fatal(err)
	}
	if err := s.Replace(makeSceneBars(ts+15_000, 120000, 45_000, 200)); err != nil {
		b.Fatal(err)
	}
	buckets := p.QueryLOD(0, p.Len(), 600)
	for _, mode := range []AlignMode{AlignExact, AlignFloor} {
		name := "exact"
		if mode == AlignFloor {
			name = "floor"
		}
		b.Run(name, func(b *testing.B) {
			dst := make([]AlignedBucket, 0, len(buckets))
			b.ReportAllocs()
			for b.Loop() {
				dst = AlignLODForPrimaryInto(&p, &s, buckets, mode, dst)
			}
			if len(dst) != len(buckets) {
				b.Fatal("wrong bucket count")
			}
		})
	}
}
