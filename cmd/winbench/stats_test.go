package main

import (
	"math"
	"testing"

	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

func TestMakeBenchBarsValidAndStableTailScale(t *testing.T) {
	bars := makeBenchBars(1000)
	if err := klinechart.ValidateData(bars); err != nil {
		t.Fatalf("bench bars invalid: %v", err)
	}
	last := bars[len(bars)-1]
	prevVol := -1.0
	for k := range 16 {
		b := tailTickBar(last, k)
		if err := klinechart.ValidateData([]klinechart.Bar{b}); err != nil {
			t.Fatalf("tick %d invalid: %v", k, err)
		}
		if b.Volume >= tailVolumeCeiling {
			t.Fatalf("tick %d volume %g exceeds ceiling %g", k, b.Volume, tailVolumeCeiling)
		}
		if b.Volume == prevVol {
			t.Fatalf("consecutive ticks %d had identical volume %g", k, b.Volume)
		}
		prevVol = b.Volume
	}
}

func TestSummarizePercentiles(t *testing.T) {
	samples := make([]float64, 100)
	for i := range samples {
		samples[i] = float64(i + 1)
	}
	got := summarize(samples, 100)
	if got.MatchedSamples != 100 || got.MinMs != 1 || got.MaxMs != 100 {
		t.Fatalf("unexpected bounds: %+v", got)
	}
	if math.Abs(got.P50Ms-50.5) > 0.01 || math.Abs(got.P95Ms-95.05) > 0.01 {
		t.Fatalf("unexpected percentiles: %+v", got)
	}
}
