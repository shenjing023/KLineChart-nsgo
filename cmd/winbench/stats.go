package main

import (
	"math"
	"slices"
	"time"

	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

const (
	benchBarCount     = 100_000
	benchVisibleBars  = 250
	benchWindowWidth  = 1280
	benchWindowHeight = 720
	tailVolumeCeiling = 360_000.0
)

type metricSummary struct {
	TargetSamples  int       `json:"target_samples"`
	MatchedSamples int       `json:"matched_samples"`
	MissedSamples  int       `json:"missed_samples"`
	OnTimeSamples  int       `json:"on_time_samples"`
	RawP95Ms       float64   `json:"raw_p95_ms"`
	SamplesMs      []float64 `json:"matched_samples_ms"`
	MinMs          float64   `json:"min_ms"`
	P50Ms          float64   `json:"p50_ms"`
	P95Ms          float64   `json:"p95_ms"`
	MaxMs          float64   `json:"max_ms"`
	MeanMs         float64   `json:"mean_ms"`
}

type runReport struct {
	LiveEvents       []liveEvent   `json:"live_events"`
	MonitorDevice    string        `json:"monitor_device"`
	MonitorRefreshHz int           `json:"monitor_refresh_hz"`
	Profile          string        `json:"profile"`
	OfficialFixture  bool          `json:"official_fixture"`
	RightOffsetBars  int           `json:"right_offset_bars"`
	DragStartBars    int           `json:"drag_start_bars"`
	LiveStartBars    int           `json:"live_start_bars"`
	TailProbeX       float64       `json:"tail_probe_x"`
	PassFixture      bool          `json:"pass_fixture"`
	RunIndex         int           `json:"run_index"`
	Timestamp        string        `json:"timestamp"`
	BarCount         int           `json:"bar_count"`
	VisibleBars      int           `json:"visible_bars"`
	WindowLogicalW   int           `json:"window_logical_w"`
	WindowLogicalH   int           `json:"window_logical_h"`
	ClientPhysicalW  int           `json:"client_physical_w"`
	ClientPhysicalH  int           `json:"client_physical_h"`
	DPI              int           `json:"dpi"`
	ScalePercent     int           `json:"scale_percent"`
	ProbeBitBltMs    float64       `json:"probe_bitblt_ms"`
	FirstFrameMs     float64       `json:"first_frame_ms"`
	DragDurationSec  float64       `json:"drag_duration_sec"`
	Drag             metricSummary `json:"drag"`
	Hover            metricSummary `json:"hover"`
	DragAndHover     metricSummary `json:"drag_and_hover"`
	Live10Hz         metricSummary `json:"live_10hz"`
	WorkingSetMB     float64       `json:"working_set_mb"`
	PeakWorkingSetMB float64       `json:"peak_working_set_mb"`
	GoHeapAllocMB    float64       `json:"go_heap_alloc_mb"`
	GoHeapRetainedMB float64       `json:"go_heap_retained_mb"`
	PassHeap         bool          `json:"pass_heap"`
	PassFirstFrame   bool          `json:"pass_first_frame"`
	PassDragAndHover bool          `json:"pass_drag_and_hover"`
	PassLive10Hz     bool          `json:"pass_live_10hz"`
	PassAll          bool          `json:"pass_all"`
}

// makeBenchBars generates deterministic OHLCV data matching the repository's
// 100,000-bar fixture while keeping a fixed volume ceiling inside the visible
// tail so 10 Hz updates test the same-scale fast path with 8 distinct heights.
func makeBenchBars(n int) []klinechart.Bar {
	bars := make([]klinechart.Bar, n)
	const startTs int64 = 1_790_000_000_000
	for i := range bars {
		p := 125.0 + math.Sin(float64(i)/20.0)*8.0
		cl := p + float64(i%3-1)*0.5
		bars[i] = klinechart.Bar{
			Timestamp: startTs + int64(i)*60_000,
			Open:      p,
			High:      max(p, cl) + 0.8,
			Low:       min(p, cl) - 0.8,
			Close:     cl,
			Volume:    100_000 + float64(i%17)*250,
		}
	}
	if n >= 20 {
		// Pin the visible volume scale ceiling without distorting price scale.
		bars[n-15].Volume = tailVolumeCeiling
	}
	if n >= 1 {
		last := &bars[n-1]
		last.Open = 125.0
		last.High = 127.0
		last.Low = 123.0
		last.Close = 125.0
		last.Volume = 160_000
	}
	return bars
}

// tailTickBar returns the k-th 10 Hz update for the final bar. It cycles
// through 8 distinct volume heights and close positions inside [Low, High]
// so every tick visibly repaints the tail without rescaling either axis.
func tailTickBar(base klinechart.Bar, step int) klinechart.Bar {
	level := step % 8
	base.Open = 125.0
	base.High = 127.0
	base.Low = 123.0
	base.Close = 124.0 + float64(level)*0.28
	base.Volume = float64(level+1) * 40_000
	return base
}

// liveWakeGuard keeps the final millisecond of the 100 ms feed slot out of
// the Windows sleep/timer rounding window. At 10 Hz this consumes at most
// ~1% of a core in steady state. Neither schedule nor deadline is moved;
// if the OS still wakes late, that lateness remains part of the score.
const liveWakeGuard = time.Millisecond

func waitLiveSlot(deadline time.Time, now func() time.Time, sleep func(time.Duration)) {
	for {
		remaining := deadline.Sub(now())
		if remaining <= 0 {
			return
		}
		if remaining > liveWakeGuard {
			sleep(remaining - liveWakeGuard)
		}
	}
}

const latencyBudgetMs = 33.3

// All times use a common monotonic origin at the start of the live fixture.
// Wake, capture and engine timestamps split scheduling delay from rendering;
// PlannedMs, SubmittedMs, ObservedMs and the 33.3 ms deadline remain the
// scoring basis. BeforeCaptureStartMs/BeforeCaptureEndMs record the fresh
// previous-state capture prepared after the preceding event (or before the
// clock for the first event), so the precondition check stays outside the
// scheduled-to-submission window.
type liveEvent struct {
	Index                int      `json:"index"`
	ExpectedLevel        int      `json:"expected_level"`
	PlannedMs            float64  `json:"planned_ms"`
	WakeMs               *float64 `json:"wake_ms"`
	BeforeCaptureStartMs *float64 `json:"before_capture_start_ms"`
	BeforeCaptureEndMs   *float64 `json:"before_capture_end_ms"`
	SubmittedMs          *float64 `json:"submitted_ms"`
	EngineReceivedMs     *float64 `json:"engine_received_ms"`
	UpdateDoneMs         *float64 `json:"update_done_ms"`
	ObservedMs           *float64 `json:"observed_ms"`
	PreviousStateOK      bool     `json:"previous_state_ok"`
	Status               string   `json:"status"`
}

// stateMatches classifies each interior probe pixel by comparing it to
// same-frame always-filled and always-empty reference pixels. This tolerates
// bull/bear color changes but rejects inverse, unrelated or partial transitions.
func stateMatches(column []byte, filledRow, emptyRow int, rows []int, expected []bool) bool {
	return stateMatchesBand(column, filledRow, emptyRow, rows, expected, false)
}

// Three-pixel bands avoid turning a single grid line or rasterized boundary
// into a permanent miss. At least two adjacent measurements must agree.
func stateMatchesBand(column []byte, filledRow, emptyRow int, rows []int, expected []bool, band bool) bool {
	n := len(column) / 4
	if len(rows) != len(expected) || len(rows) == 0 || filledRow < 0 || filledRow >= n || emptyRow < 0 || emptyRow >= n {
		return false
	}
	pixel := func(row int) []byte {
		at := func(i int) []byte { return column[i*4 : i*4+4] }
		if !band {
			return at(row)
		}
		a, b, c := at(max(0, row-1)), at(row), at(min(n-1, row+1))
		ab, bc, ac := colorDistance(a, b), colorDistance(b, c), colorDistance(a, c)
		if min(ab, bc, ac) > 9 {
			return nil
		}
		if min(ab, bc) <= ac {
			return b
		}
		return a
	}
	fg, bg := pixel(filledRow), pixel(emptyRow)
	if fg == nil || bg == nil || colorDistance(fg, bg) < 30 {
		return false
	}
	for i, row := range rows {
		if row < 0 || row >= n {
			return false
		}
		sample := pixel(row)
		if sample == nil {
			return false
		}
		a, b := colorDistance(sample, fg), colorDistance(sample, bg)
		if expected[i] {
			if a > 9 || b < 20 {
				return false
			}
		} else {
			if b > 9 || a < 20 {
				return false
			}
		}
	}
	return true
}

func colorDistance(a, b []byte) int {
	return absDiff(a[0], b[0]) + absDiff(a[1], b[1]) + absDiff(a[2], b[2])
}

// matchingLevel returns the fixture volume level shown by b, excluding the
// target level of the next update. The live loop uses it to recover the
// previous-state check after a missed or late frame while still rejecting
// partial, inverse or unrelated pixels.
func matchingLevel(b []byte, isLevel func([]byte, int) bool, current int) (int, bool) {
	for level := 1; level <= 8; level++ {
		if level != current && isLevel(b, level) {
			return level, true
		}
	}
	return 0, false
}

// scoreLiveDeadline counts only observed, correctly paired events measured
// against the intended cadence, not the postponed actual submission.
func scoreLiveDeadline(events []liveEvent) int {
	n := 0
	for _, e := range events {
		if e.SubmittedMs != nil && e.ObservedMs != nil && e.PreviousStateOK &&
			*e.SubmittedMs >= e.PlannedMs && *e.ObservedMs >= *e.SubmittedMs &&
			*e.ObservedMs-e.PlannedMs <= latencyBudgetMs {
			n++
		}
	}
	return n
}

func summarize(samples []float64, target int) metricSummary {
	out := metricSummary{
		TargetSamples:  target,
		MatchedSamples: len(samples),
		MissedSamples:  max(0, target-len(samples)),
	}
	if len(samples) == 0 {
		return out
	}
	out.SamplesMs = slices.Clone(samples)
	for _, sample := range samples {
		if sample >= 0 && sample <= latencyBudgetMs {
			out.OnTimeSamples++
		}
	}
	sorted := slices.Clone(samples)
	slices.Sort(sorted)
	sum := 0.0
	for _, v := range sorted {
		sum += v
	}
	out.MinMs = round2(sorted[0])
	out.P50Ms = round2(percentile(sorted, 0.50))
	out.RawP95Ms = percentile(sorted, 0.95)
	out.P95Ms = round2(out.RawP95Ms)
	out.MaxMs = round2(sorted[len(sorted)-1])
	out.MeanMs = round2(sum / float64(len(sorted)))
	return out
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	idx := p * float64(len(sorted)-1)
	lo := int(math.Floor(idx))
	hi := int(math.Ceil(idx))
	if lo == hi {
		return sorted[lo]
	}
	frac := idx - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// drag starts away from the right edge, where the whole slot span is data.
// When following, include the explicit blank columns in the requested span.
func visibleSpan(following bool, rightOffset int) int {
	if following {
		return benchVisibleBars + rightOffset
	}
	return benchVisibleBars
}

func metricPass(m metricSummary, minMatch float64) bool {
	return m.TargetSamples > 0 && m.MatchedSamples > 0 &&
		m.MatchedSamples <= m.TargetSamples &&
		float64(m.MatchedSamples)/float64(m.TargetSamples) >= minMatch &&
		float64(m.OnTimeSamples)/float64(m.TargetSamples) >= .95 &&
		m.RawP95Ms > 0 && m.RawP95Ms <= latencyBudgetMs
}

func (r *runReport) score() {
	r.PassFixture = r.VisibleBars == benchVisibleBars && r.DragStartBars == benchVisibleBars && r.LiveStartBars == benchVisibleBars
	r.PassFirstFrame = r.FirstFrameMs > 0 && r.FirstFrameMs <= 2000
	r.PassDragAndHover = metricPass(r.DragAndHover, .90) && metricPass(r.Drag, .90) && metricPass(r.Hover, .90)
	r.PassLive10Hz = metricPass(r.Live10Hz, .95)
	r.PassHeap = r.GoHeapRetainedMB > 0 && r.GoHeapRetainedMB <= 35
	r.PassAll = r.PassFixture && r.PassFirstFrame && r.PassDragAndHover && r.PassLive10Hz && r.PassHeap
}

// Count actual spans of changed rows, not a single thin overlay across the
// window. In the first-frame/drag ROI, candle glyphs change many pixels in
// many rows; a horizontal latest-price line is not proof of a candle frame.
func changedRows(a, b []byte, width int, minPixels int) int {
	if width <= 0 {
		return 0
	}
	count, step := 0, width*4
	for i := 0; i+step <= min(len(a), len(b)); i += step {
		if changedPixels(a[i:i+step], b[i:i+step], 1) >= minPixels {
			count++
		}
	}
	return count
}

func changedPixels(a, b []byte, stridePixels int) int {
	step := max(1, stridePixels) * 4
	count := 0
	for i := 0; i+2 < len(a) && i+2 < len(b); i += step {
		db := absDiff(a[i], b[i])
		dg := absDiff(a[i+1], b[i+1])
		dr := absDiff(a[i+2], b[i+2])
		if db+dg+dr > 9 {
			count++
		}
	}
	return count
}

func absDiff(a, b byte) int {
	return max(int(a)-int(b), int(b)-int(a))
}
