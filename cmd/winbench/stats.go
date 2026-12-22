package main

import (
	"math"
	"slices"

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
	TargetSamples  int     `json:"target_samples"`
	MatchedSamples int     `json:"matched_samples"`
	MissedSamples  int     `json:"missed_samples"`
	MinMs          float64 `json:"min_ms"`
	P50Ms          float64 `json:"p50_ms"`
	P95Ms          float64 `json:"p95_ms"`
	MaxMs          float64 `json:"max_ms"`
	MeanMs         float64 `json:"mean_ms"`
}

type runReport struct {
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

func summarize(samples []float64, target int) metricSummary {
	out := metricSummary{
		TargetSamples:  target,
		MatchedSamples: len(samples),
		MissedSamples:  max(0, target-len(samples)),
	}
	if len(samples) == 0 {
		return out
	}
	sorted := slices.Clone(samples)
	slices.Sort(sorted)
	sum := 0.0
	for _, v := range sorted {
		sum += v
	}
	out.MinMs = round2(sorted[0])
	out.P50Ms = round2(percentile(sorted, 0.50))
	out.P95Ms = round2(percentile(sorted, 0.95))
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
		float64(m.MatchedSamples)/float64(m.TargetSamples) >= minMatch && m.P95Ms > 0 && m.P95Ms <= 33.3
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
