package klinechart

import (
	"fmt"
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

func TestSyncRemoteIntervalSurvivesRefresh(t *testing.T) {
	start := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC).UnixMilli()
	day := int64(24 * time.Hour / time.Millisecond)
	hour := day / 24
	daily := makeTestBars(2)
	for i := range daily {
		daily[i].Timestamp = start + int64(i)*day
	}
	fine := makeTestBars(5)
	for i := range fine {
		fine[i].Timestamp = start + 9*hour + hour/2 + int64(i)*hour
	}
	var source, target *Chart
	var g *SyncGroup
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		source = New(cx, Options{Height: 250, TestID: "src"})
		target = New(cx, Options{Height: 250, TestID: "dst"})
		_, _ = source.SetSeries(Series{Symbol: "A", Interval: "1d"}, daily[:1])
		_, _ = target.SetSeries(Series{Symbol: "A", Interval: "1h"}, fine[1:3])
		g = NewSyncGroup(SyncOptions{Crosshair: true})
		_ = g.Add(source)
		_ = g.Add(target)
		return core.View{Children: []core.Node{source.View(), target.View()}}
	}, nsgotest.Size(900, 520))
	app.Settle()
	check := func(want int64) {
		t.Helper()
		if ts, ok := target.SyncedTimestamp(); !ok || ts != start || !target.cursor.Shown || !target.cursor.Remote || target.store.Timestamp(target.cursor.Index) != want {
			t.Fatalf("remote timestamp %d %v, cursor %+v; want target bar %d", ts, ok, target.cursor, want)
		}
	}
	app.Post(func() { target.applySyncedCursor(source, true, start, start+day) })
	app.Settle()
	check(fine[1].Timestamp)
	app.Post(func() {
		if err := target.UpdateBar(fine[3]); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	check(fine[1].Timestamp)
	app.Post(func() {
		if err := target.PrependHistory(fine[:1]); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	check(fine[0].Timestamp)
	app.Post(func() { target.SetHeight(300) })
	app.Settle()
	check(fine[0].Timestamp)
	app.Post(func() {
		target.applySyncedCursor(source, true, start, fine[0].Timestamp+1)
		target.refreshSyncCursor()
	})
	app.Settle()
	check(fine[0].Timestamp)
	app.Post(func() { target.applySyncedCursor(source, true, start, fine[0].Timestamp) })
	app.Settle()
	if _, ok := target.SyncedTimestamp(); ok {
		t.Fatal("right-open boundary incorrectly matched")
	}
	app.Post(func() { target.applySyncedCursor(source, true, start, start+day); g.Remove(source) })
	app.Settle()
	if _, ok := target.SyncedTimestamp(); ok {
		t.Fatal("source removal did not clear synced cursor")
	}
	app.Post(func() {
		_ = g.Add(source)
		target.applySyncedCursor(source, true, start, start+day)
		g.SetSyncCrosshair(false)
	})
	app.Settle()
	if _, ok := target.SyncedTimestamp(); ok {
		t.Fatal("disable did not clear synced cursor")
	}
}

func TestEightChartCursorBroadcastDoesNotRerecordBase(t *testing.T) {
	bars := makeTestBars(300)
	charts := make([]*Chart, 8)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		group := NewSyncGroup(SyncOptions{Crosshair: true})
		children := make([]core.Node, 0, len(charts))
		for i := range charts {
			c := New(cx, Options{Height: 200, TestID: fmt.Sprintf("eight-%d", i)})
			if err := c.SetData(bars); err != nil {
				t.Fatal(err)
			}
			if err := group.Add(c); err != nil {
				t.Fatal(err)
			}
			charts[i] = c
			children = append(children, c.View())
		}
		return core.View{Children: children}
	}, nsgotest.Size(900, 1600))
	app.Settle()
	base := make([]any, len(charts))
	for i := range charts {
		base[i] = app.Find(fmt.Sprintf("id:eight-%d-plot", i)).Drawing
	}
	for _, x := range []float32{300, 350, 400} {
		app.HoverAt("id:eight-0", core.Point{X: core.Points(x), Y: 80})
		for i := 1; i < len(charts); i++ {
			if _, ok := charts[i].SyncedTimestamp(); !ok {
				t.Fatalf("chart %d missing synced cursor", i)
			}
			if app.Find(fmt.Sprintf("id:eight-%d-plot", i)).Drawing != base[i] {
				t.Fatalf("chart %d rerecorded base on remote hover", i)
			}
		}
	}
}

func TestProgramFocusSyncSwitches(t *testing.T) {
	for _, tc := range []SyncOptions{{}, {TimeRange: true}, {Crosshair: true}, {TimeRange: true, Crosshair: true}} {
		t.Run(fmt.Sprint(tc), func(t *testing.T) {
			var a, b *Chart
			bars := makeTestBars(300)
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				a, b = New(cx, Options{TestID: "src", Height: 280}), New(cx, Options{TestID: "dst", Height: 280})
				g := NewSyncGroup(tc)
				for _, c := range []*Chart{a, b} {
					if _, e := c.SetSeries(Series{Symbol: "x", Interval: "1m"}, bars); e != nil {
						t.Fatal(e)
					}
					if e := g.Add(c); e != nil {
						t.Fatal(e)
					}
				}
				return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, Children: []core.Node{a.View(), b.View()}}
			}, nsgotest.Size(900, 640))
			app.Settle()
			app.Post(func() {
				old := b.VisibleRange()
				r, e := a.FocusBar(FocusRequest{Generation: a.Generation(), OpenTimeMS: bars[100].Timestamp, SpanBars: 61, AnchorRatio: .5, Cursor: &CursorTarget{PricePane, DefaultAxis, bars[100].Close}})
				if e != nil {
					t.Fatal(e)
				}
				if (old != b.VisibleRange()) != tc.TimeRange {
					t.Fatal("range", b.VisibleRange(), r)
				}
				ts, ok := b.SyncedTimestamp()
				if ok != tc.Crosshair || ok && ts != bars[100].Timestamp {
					t.Fatal("linked time", ts, ok)
				}
				if s, ok := b.Crosshair(); ok != (tc.TimeRange && tc.Crosshair) || ok && (s.Source != CursorLinked || s.ValueValid) {
					t.Fatal("linked value", s, ok)
				}
				a.ClearCrosshair()
				if _, ok := b.SyncedTimestamp(); ok {
					t.Fatal("linked cursor survived clear")
				}
			})
			app.Settle()
		})
	}
}
