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

func TestRunScoresFixtureAndInteractionIndividually(t *testing.T) {
	pass := summarize([]float64{18, 19}, 2)
	r := runReport{VisibleBars: 250, DragStartBars: 250, LiveStartBars: 250,
		FirstFrameMs: 35, GoHeapRetainedMB: 25, DragAndHover: pass, Drag: pass, Hover: pass, Live10Hz: pass}
	r.score()
	if !r.PassAll || visibleSpan(true, 8) != 258 || visibleSpan(false, 8) != 250 {
		t.Fatal("valid fixture did not pass", r)
	}
	r.LiveStartBars = 242
	r.score()
	if r.PassAll || r.PassFixture {
		t.Fatal("blank slots counted as real bars")
	}
	r.LiveStartBars = 250
	r.Hover = summarize([]float64{18, 19}, 3)
	r.score()
	if r.PassAll || r.PassDragAndHover || r.Hover.MissedSamples != 1 {
		t.Fatal("combined metrics masked a failing hover subgroup")
	}
}

func TestChangedRowsRejectsSingleOverlay(t *testing.T) {
	a, b := make([]byte, 40*20*4), make([]byte, 40*20*4)
	for x := range 40 {
		b[(4*40+x)*4] = 255
	}
	if got := changedRows(a, b, 40, 12); got != 1 {
		t.Fatalf("horizontal overlay matched %d rows; want 1", got)
	}
	for y := 8; y < 19; y++ {
		for x := range 20 {
			b[(y*40+x)*4+1] = 255
		}
	}
	if got := changedRows(a, b, 40, 12); got < 10 {
		t.Fatalf("fixture glyphs matched only %d rows", got)
	}
}
