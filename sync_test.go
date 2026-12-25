package klinechart

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestSyncGroupZeroBaseRerecordAndCrossIntervalClamp(t *testing.T) {
	daily := makeTestBars(120)
	// Build finer 10s bars spanning the same period to test cross-interval clamping.
	fine := make([]Bar, 600)
	start := time.UnixMilli(daily[0].Timestamp)
	for i := range fine {
		fine[i] = Bar{
			Timestamp: start.Add(time.Duration(i) * 10 * time.Second).UnixMilli(),
			Open:      100, High: 102, Low: 98, Close: 101, Volume: 1000,
		}
	}

	var c1, c2 *Chart
	var sg *SyncGroup
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c1 = New(cx, Options{Height: 300, TestID: "s1"})
		c2 = New(cx, Options{Height: 300, TestID: "s2"})
		_, _ = c1.SetSeries(Series{Symbol: "TEST", Interval: "1m"}, daily)
		_, _ = c2.SetSeries(Series{Symbol: "TEST", Interval: "10s"}, fine)
		sg = NewSyncGroup(SyncOptions{Crosshair: true, TimeRange: true})
		_ = sg.Add(c1)
		_ = sg.Add(c2)
		return core.View{
			Style:    core.Style{Width: core.Pct(100), Height: core.Pct(100)},
			Children: []core.Node{c1.View(), c2.View()},
		}
	}, nsgotest.Size(900, 620))
	app.Settle()

	// 1. Remote cursor hover on c1 MUST NOT re-record c2-plot!
	c2PlotBefore := app.Find("id:s2-plot").Drawing
	app.HoverAt("id:s1", core.Point{X: 300, Y: 120})
	if _, ok := c2.SyncedTimestamp(); !ok {
		t.Fatal("c2 did not receive synced timestamp from c1")
	}
	if app.Find("id:s2-plot").Drawing != c2PlotBefore {
		t.Fatal("synced remote cursor re-recorded c2-plot")
	}

	// 2. FitAll on coarse chart c1 must NOT put cross-interval fine chart c2 into FitAll (clamps space instead).
	app.Post(func() { c1.SetFitAll(true) })
	app.Settle()
	if !c1.FitAll() {
		t.Fatal("c1 failed to enter FitAll")
	}
	if c2.FitAll() {
		t.Fatal("cross-interval chart c2 should clamp rather than entering FitAll")
	}
}

func TestSyncRangeOutsideTargetHistory(t *testing.T) {
	bars := makeTestBars(300)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 400, TestID: "sync-edge"})
		if _, err := c.SetSeries(Series{Symbol: "TEST", Interval: "1m"}, bars); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(900, 400))
	app.Settle()
	first, last := bars[0].Timestamp, bars[299].Timestamp
	count := c.VisibleRange().To - c.VisibleRange().From
	for _, interval := range []string{"1m", "1d"} {
		for _, edge := range []struct {
			start, end int64
			left       bool
		}{{first - 120000, first - 60000, true}, {last + 60000, last + 120000, false}, {first - 60000, first, true}, {last, last + 60000, false}} {
			app.Post(func() { c.applySyncedTimeRange(edge.start, edge.end, edge.start, false, interval) })
			app.Settle()
			got := c.VisibleRange()
			if edge.left && got.From != 0 || !edge.left && got.To != len(bars) || absInt(got.To-got.From-count) > 1 || c.FitAll() {
				t.Fatalf("%s [%d,%d]: got %v, want edge with %d bars", interval, edge.start, edge.end, got, count)
			}
			plot := app.Find("id:sync-edge-plot").Drawing
			app.Post(func() { c.applySyncedTimeRange(edge.start, edge.end, edge.start, false, interval) })
			app.Settle()
			if app.Find("id:sync-edge-plot").Drawing != plot {
				t.Fatal("identical range re-recorded base")
			}
		}
	}
	app.Post(func() { c.applySyncedTimeRange(first-60000, bars[40].Timestamp, first, false, "1m") })
	app.Settle()
	if got := c.VisibleRange(); got.From != 0 || got.To < 40 || got.To > 42 {
		t.Fatalf("partial overlap got %v", got)
	}
	app.Post(func() { c.applySyncedTimeRange(first-60000, last+60000, first, true, "1m") })
	app.Settle()
	if !c.FitAll() {
		t.Fatal("same interval FitAll not preserved")
	}
	app.Post(func() { _ = c.SetData(nil); c.applySyncedTimeRange(first, last, first, false, "1m") })
	app.Settle()
}
func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
