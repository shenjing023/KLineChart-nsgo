package klinechart

import (
	"testing"

	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

func BenchmarkPrepend100K(b *testing.B) {
	const page = 100
	bars := historyBars(100_000 + page)
	def := macdDefinition()
	for _, name := range []string{"store", "MACD"} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				var store chartcore.Store
				if err := store.Replace(bars[page:]); err != nil {
					b.Fatal(err)
				}
				var macd *chartcore.IndicatorSeries
				if name == "MACD" {
					macd = chartcore.NewIndicatorSeries(len(def.Plots), def.StateSize, def.Lookback, def.Calculate)
					macd.Reset(&store)
				}
				b.StartTimer()
				if err := store.Prepend(bars[:page]); err != nil {
					b.Fatal(err)
				}
				if macd != nil {
					macd.Prepend(&store, page)
				}
			}
		})
	}
}
