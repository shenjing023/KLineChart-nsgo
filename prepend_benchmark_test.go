package klinechart

import (
	"testing"

	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

func BenchmarkPrepend100K(b *testing.B) {
	const page = 100
	bars := historyBars(100_000 + page)
	for _, name := range []string{"store", "BOLL", "MACD"} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			def := bollDefinition()
			if name == "MACD" {
				def = macdDefinition()
			}
			for b.Loop() {
				b.StopTimer()
				var store chartcore.Store
				if err := store.Replace(bars[page:]); err != nil {
					b.Fatal(err)
				}
				var indicator *chartcore.IndicatorSeries
				if name != "store" {
					indicator = chartcore.NewIndicatorSeries(len(def.Plots), def.StateSize, def.Lookback, def.Calculate)
					indicator.Reset(&store)
				}
				b.StartTimer()
				if err := store.Prepend(bars[:page]); err != nil {
					b.Fatal(err)
				}
				if indicator != nil {
					indicator.Prepend(&store, page)
				}
			}
		})
	}
}
