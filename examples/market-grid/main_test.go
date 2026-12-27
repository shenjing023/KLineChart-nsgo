package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

func start(t testing.TB) (*nsgotest.App, *dashboard) {
	t.Helper()
	var d *dashboard
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node { var n core.Node; d, n = newDashboard(cx); return n }, nsgotest.Size(windowW, windowH))
	app.Settle()
	return app, d
}

func TestFixturesRepresentSessionsAndMissingData(t *testing.T) {
	for _, meta := range initial {
		bars := fixture(meta)
		if len(bars) < 100 {
			t.Fatalf("short fixture %v", meta)
		}
		if err := chart.ValidateData(bars); err != nil {
			t.Fatal(err)
		}
		for _, b := range bars {
			ts := time.UnixMilli(b.Timestamp).In(zone)
			if ts.Weekday() == time.Saturday || ts.Weekday() == time.Sunday {
				t.Fatal("weekend bar")
			}
			if ts.Hour() == 12 || ts.Hour() == 11 && ts.Minute() >= 30 {
				t.Fatal("lunch gap violated")
			}
		}
	}
	raw := fixture(initial[0])
	hour := fixture(initial[1])
	daily := fixture(chart.Series{Symbol: initial[0].Symbol, Interval: "1d"})
	if hour[0] != combine(raw[:4]) || daily[0] != combine(raw[:16]) {
		t.Fatal("higher intervals not aggregated from the source bars")
	}
	if got := partialBar(raw, "1d", raw[0].Timestamp, raw[1].Timestamp); got != combine(raw[:2]) {
		t.Fatal("partial bar uses future data")
	}
	if len(fixture(initial[2])) >= len(fixture(initial[0])) {
		t.Fatal("missing sessions not represented")
	}
}

func TestGridRejectsDelayedResponsesAndRetries(t *testing.T) {
	app, d := start(t)
	p := d.panels[0]
	app.Press("id:p0-history")
	app.Press("id:p0-period")
	app.Advance(350 * time.Millisecond)
	if d.staleHistory != 1 || d.staleTicks != 1 {
		t.Fatalf("late results: history=%d ticks=%d", d.staleHistory, d.staleTicks)
	}
	if p.c.Series().Interval != "1h" || p.c.Len() != p.end-p.head {
		t.Fatal("late result corrupted replacement")
	}
	before := p.c.Len()
	app.Press("id:p0-fail")
	app.Advance(350 * time.Millisecond)
	if p.c.Len() != before || d.failures != 1 {
		t.Fatal("failed history changed series")
	}
	app.Press("id:p0-history")
	app.Advance(350 * time.Millisecond)
	if p.c.Len() <= before || p.c.Len() != p.end-p.head {
		t.Fatal("history retry did not prepend")
	}
}
func TestGridLinkedCursorDynamicLayoutAndClock(t *testing.T) {
	app, d := start(t)
	if len(d.group.Charts()) != 4 {
		t.Fatal("four members expected")
	}
	p0, p1, p2 := d.panels[0], d.panels[1], d.panels[2]
	before := app.Find("id:grid-1-plot").Drawing
	app.HoverAt("id:grid-0", core.Point{X: 350, Y: 125})
	if _, ok := p1.c.SyncedTimestamp(); !ok {
		t.Fatal("cross-timeframe cursor not delivered")
	}
	if app.Find("id:grid-1-plot").Drawing != before {
		t.Fatal("peer plot re-recorded on hover")
	}
	app.Press("id:crosshair")
	if _, ok := p1.c.SyncedTimestamp(); ok {
		t.Fatal("cursor not cleared when unlinked")
	}
	app.Press("id:p2-symbol")
	selected := p2.meta
	app.Press("id:four")
	if len(d.group.Charts()) != 2 || d.panels[2] != nil || len(app.Query("id:grid-2")) != 0 {
		t.Fatal("dynamic charts were not disposed")
	}
	app.Press("id:four")
	if len(d.group.Charts()) != 4 || d.panels[2] == p2 || d.panels[0] != p0 || d.panels[2].meta != selected {
		t.Fatal("invalid remount lifecycle")
	}
	clock := d.clock
	app.Press("id:play")
	app.Advance(500 * time.Millisecond)
	if d.clock <= clock {
		t.Fatal("mock feed did not advance")
	}
	app.Press("id:play")
	clock = d.clock
	app.Advance(500 * time.Millisecond)
	if d.clock != clock {
		t.Fatal("paused feed continued")
	}
}

// BenchmarkLinkedHover measures headless linked cursor updates and drawing
// recording, excluding native window presentation.
func BenchmarkLinkedHover(b *testing.B) {
	app, _ := start(b)
	b.ReportAllocs()
	x := core.Points(225)
	for b.Loop() {
		x = 550 - x
		app.HoverAt("id:grid-0", core.Point{X: x, Y: 125})
	}
}

func TestGridTimeRangeAndHistoryRequestDeduplication(t *testing.T) {
	app, d := start(t)
	p := d.panels[0]
	peer := d.panels[1]
	before := peer.c.VisibleRange()
	app.Press("id:range")
	app.Press("id:p0-older")
	if !d.group.SyncTimeRange() || peer.c.VisibleRange() == before {
		t.Fatal("horizontal range did not propagate across intervals")
	}
	n := p.c.Len()
	app.Press("id:p0-history")
	app.Press("id:p0-history")
	app.Advance(350 * time.Millisecond)
	if p.c.Len() != n+60 {
		t.Fatalf("duplicate request: %d → %d", n, p.c.Len())
	}
}
