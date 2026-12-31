package main

import (
	"math"
	"testing"
	"time"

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
	// Exact unrounded values above limits must fail without pre-rounding.
	over := r
	over.FirstFrameMs = 2000.004
	over.score()
	if over.PassFirstFrame || over.PassAll {
		t.Fatal("first frame slightly above 2000 ms passed")
	}
	overHeap := r
	overHeap.GoHeapRetainedMB = 35.004
	overHeap.score()
	if overHeap.PassHeap || overHeap.PassAll {
		t.Fatal("retained heap slightly above 35 MB passed")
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

func TestMetricRejectsMissingTargetsAndRawRounding(t *testing.T) {
	samples := make([]float64, 285)
	for i := range samples {
		samples[i] = 17
		if i >= 271 {
			samples[i] = 80
		}
	}
	m := summarize(samples, 300)
	if m.P95Ms != 17 || m.OnTimeSamples != 271 || metricPass(m, .95) {
		t.Fatalf("bad acceptance: %+v", m)
	}
	if metricPass(summarize([]float64{33.304}, 1), .95) {
		t.Fatal("rounded latency passed")
	}
	for i := range samples {
		samples[i] = 33.3
	}
	if !metricPass(summarize(samples, 300), .95) {
		t.Fatal("exact boundary failed")
	}
}

func TestVolumeProbePolarityAndIdentity(t *testing.T) {
	rows := []int{1, 2, 3, 4, 5, 6, 7}
	b := make([]byte, 9*4)
	for i := 4; i < 9; i++ {
		b[4*i] = 120
	}
	match := func(expected []bool) bool { return stateMatches(b, 8, 0, rows, expected) }
	if !match([]bool{false, false, false, true, true, true, true}) {
		t.Fatal("expected level not recognized")
	}
	if match([]bool{true, true, true, false, false, false, false}) {
		t.Fatal("inverse transition passed")
	}
	if match([]bool{false, false, true, true, true, true, true}) {
		t.Fatal("different level passed")
	}
	b[4*5] = 60
	if match([]bool{false, false, false, true, true, true, true}) {
		t.Fatal("ambiguous color passed")
	}
}

func TestLiveDeadlineDoesNotForgiveScheduleSlip(t *testing.T) {
	submit, obs := 110.0, 125.0
	lateSubmit, lateObs := 230.0, 240.0
	events := []liveEvent{
		{PlannedMs: 100, SubmittedMs: &submit, ObservedMs: &obs, PreviousStateOK: true},
		{PlannedMs: 200, SubmittedMs: &lateSubmit, ObservedMs: &lateObs, PreviousStateOK: true},
		{PlannedMs: 300, Status: "expired_slot"},
		{PlannedMs: 100, SubmittedMs: &submit, ObservedMs: &obs}, // previous state not confirmed
	}
	if count := scoreLiveDeadline(events); count != 1 {
		t.Fatalf("count=%d want 1", count)
	}
}

func TestVolumeProbeIgnoresSingleGridPixel(t *testing.T) {
	b := make([]byte, 35*4)
	for i := 18; i < 35; i++ {
		b[i*4] = 120
	}
	rows := []int{6, 10, 14, 20, 24, 28}
	exp := []bool{false, false, false, true, true, true}
	b[20*4] = 65
	if !stateMatchesBand(b, 33, 1, rows, exp, true) {
		t.Fatal("single grid pixel rejected actual level")
	}
	b[19*4] = 0
	b[21*4] = 30
	if stateMatchesBand(b, 33, 1, rows, exp, true) {
		t.Fatal("inconsistent state accepted")
	}
}

func TestMatchingLevelExcludesTargetAndRejectsUnknown(t *testing.T) {
	isLevel := func(b []byte, level int) bool { return len(b) == 1 && int(b[0]) == level }
	if level, ok := matchingLevel([]byte{3}, isLevel, 5); !ok || level != 3 {
		t.Fatalf("matchingLevel = %d, %v; want 3, true", level, ok)
	}
	if level, ok := matchingLevel([]byte{5}, isLevel, 5); ok {
		t.Fatalf("matchingLevel accepted the target level: %d, true", level)
	}
	if _, ok := matchingLevel([]byte{9}, isLevel, 5); ok {
		t.Fatal("matchingLevel accepted an unknown pixel state")
	}
}

// The fake clock advances 100µs for each monotonic observation. A timer
// that wakes late is not compensated by submitting before the deadline.
func TestWaitLiveSlotNeverEarly(t *testing.T) {
	for _, overrun := range []time.Duration{0, 500 * time.Microsecond, 2 * time.Millisecond} {
		start := time.Unix(0, 0)
		clock := start
		deadline := start.Add(100 * time.Millisecond)
		var sleeps int
		waitLiveSlot(deadline, func() time.Time {
			clock = clock.Add(100 * time.Microsecond)
			return clock
		}, func(d time.Duration) {
			if d <= 0 || d > 100*time.Millisecond-liveWakeGuard {
				t.Fatalf("out-of-slot sleep %v", d)
			}
			sleeps++
			clock = clock.Add(d + overrun)
		})
		if clock.Before(deadline) || sleeps != 1 {
			t.Fatalf("clock=%v deadline=%v sleeps=%d", clock, deadline, sleeps)
		}
		if overrun > liveWakeGuard && !clock.After(deadline) {
			t.Fatal("late wake was incorrectly erased")
		}
	}
}
