package klinechart

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestV06SyncSameTimeframeLayerMatrixAndZeroBaseRepaint(t *testing.T) {
	bars := historyBars(120)
	var c1, c2 *Chart
	var group *SyncGroup
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c1 = New(cx, Options{Height: 320, TestID: "c1"})
		c2 = New(cx, Options{Height: 320, TestID: "c2"})
		if err := c1.SetData(bars); err != nil {
			t.Error(err)
		}
		if err := c2.SetData(bars); err != nil {
			t.Error(err)
		}
		c2.SetCursorAxisBadgesVisible(true)
		c2.SetPaneLegendsVisible(true)
		_ = c2.SetTooltipMode(TooltipFixed)
		group = NewSyncGroup(SyncOptions{Crosshair: true, TimeRange: false})
		if err := group.Add(c1); err != nil {
			t.Error(err)
		}
		if err := group.Add(c2); err != nil {
			t.Error(err)
		}
		return core.View{
			Style:    core.Style{Width: core.Pt(1180), Height: core.Pt(640)},
			Children: []core.Node{c1.View(), c2.View()},
		}
	}, nsgotest.Size(1180, 640))
	app.Settle()

	base2 := app.Find("id:c2-plot").Drawing
	targetIdx := len(bars) - 15
	targetX := core.Points(c1.geometry(c1.bounds).Time.Center(targetIdx))
	app.HoverAt("id:c1", core.Point{X: targetX, Y: 100})

	// Base plot on target chart MUST NOT re-record during crosshair sync.
	if app.Find("id:c2-plot").Drawing != base2 {
		t.Fatal("target base plot re-recorded during crosshair sync")
	}
	// Remote state: SyncedTimestamp set, Crosshair() remains false.
	if _, local := c2.Crosshair(); local {
		t.Fatal("remote sync must not report local Crosshair() = true")
	}
	if ts, ok := c2.SyncedTimestamp(); !ok || ts != bars[targetIdx].Timestamp {
		t.Fatalf("SyncedTimestamp = (%d, %v), want (%d, true)", ts, ok, bars[targetIdx].Timestamp)
	}
	// Remote layer matrix: vertical line + time badge + legend + fixed tooltip shown;
	// horizontal line + right-axis price badge + floating tooltip hidden.
	if len(app.Query("id:c2-crosshair-x")) == 0 {
		t.Fatal("expected synced vertical crosshair line on c2")
	}
	if len(app.Query("id:c2-cursor-time")) == 0 {
		t.Fatal("expected synced bottom time badge on c2")
	}
	if len(app.Query("id:c2-crosshair-y")) != 0 {
		t.Fatal("horizontal crosshair line should be hidden in remote sync state")
	}
	if len(app.Query("id:c2-cursor-price")) != 0 {
		t.Fatal("right-axis price badge should be hidden in remote sync state")
	}
	if len(app.Query("id:c2-cursor")) != 0 {
		t.Fatal("floating tooltip should be hidden in remote sync state")
	}
	wantClose := fmt.Sprintf("C %.2f", bars[targetIdx].Close)
	if !hasDrawText(app.Find("id:c2-tooltip-fixed").Drawing, func(s string) bool { return s == wantClose }) {
		t.Fatalf("c2 fixed tooltip did not update to %s", wantClose)
	}

	// Disabling crosshair sync clears remote cursor state.
	app.Post(func() { group.SetSyncCrosshair(false) })
	app.Settle()
	if _, ok := c2.SyncedTimestamp(); ok {
		t.Fatal("expected remote synced timestamp cleared when SyncCrosshair disabled")
	}
	if len(app.Query("id:c2-crosshair-x")) != 0 {
		t.Fatal("expected synced vertical crosshair hidden when SyncCrosshair disabled")
	}
}

func TestV06SyncCrossTimeframeAndTimeRange(t *testing.T) {
	baseDay := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	var daily, hourly []Bar
	for d := 0; d < 40; d++ {
		day := baseDay.AddDate(0, 0, d)
		p := 100.0 + float64(d)
		daily = append(daily, Bar{Timestamp: day.UnixMilli(), Open: p, High: p + 3, Low: p - 1, Close: p + 2, Volume: 1000})
		// Intraday bars start at 09:30 instead of 00:00 to verify [ts, nextTS) alignment.
		for h := 0; h < 4; h++ {
			ts := day.Add(9*time.Hour + 30*time.Minute + time.Duration(h)*time.Hour).UnixMilli()
			hourly = append(hourly, Bar{Timestamp: ts, Open: p, High: p + 2, Low: p - 1, Close: p + 1 + float64(h)*0.1, Volume: 200})
		}
	}

	var cDaily, cHourly *Chart
	var group *SyncGroup
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cDaily = New(cx, Options{Height: 300, TestID: "daily"})
		cHourly = New(cx, Options{Height: 300, TestID: "hourly"})
		_, _ = cDaily.SetSeries(Series{Symbol: "TEST", Interval: "1d"}, daily)
		_, _ = cHourly.SetSeries(Series{Symbol: "TEST", Interval: "1h"}, hourly)
		group = NewSyncGroup(SyncOptions{Crosshair: true, TimeRange: true})
		_ = group.Add(cDaily)
		_ = group.Add(cHourly)
		return core.View{
			Style:    core.Style{Width: core.Pt(1000), Height: core.Pt(600)},
			Children: []core.Node{cDaily.View(), cHourly.View()},
		}
	}, nsgotest.Size(1000, 600))
	app.Settle()

	// Hover daily bar at index 30 (00:00): should align to hourly bar at 09:30 of the SAME day, not previous day.
	dayIdx := 30
	targetDay := time.UnixMilli(daily[dayIdx].Timestamp).UTC().Format("2006-01-02")
	var x core.Points
	app.Post(func() { x = core.Points(cDaily.geometry(cDaily.bounds).Time.Center(dayIdx)) })
	app.Settle()
	app.HoverAt("id:daily", core.Point{X: x, Y: 100})

	sc := cHourly.syncedCursor.Get()
	gotIdx, ok := cHourly.resolveSyncedIndex(sc)
	if !ok {
		t.Fatal("expected hourly bar to resolve for daily 00:00 timestamp")
	}
	gotDay := time.UnixMilli(hourly[gotIdx].Timestamp).UTC().Format("2006-01-02")
	if gotDay != targetDay {
		t.Fatalf("cross-timeframe alignment hit %s, want same day %s", gotDay, targetDay)
	}

	// Timestamp well past last bar hides synced vertical line instead of pinning edge bar.
	if _, ok := cHourly.resolveSyncedIndex(syncedCursor{shown: true, ts: hourly[len(hourly)-1].Timestamp + 48*time.Hour.Milliseconds()}); ok {
		t.Fatal("expected out-of-range future timestamp to hide synced cursor")
	}

	// TimeRange sync while following: zooming on source keeps target following and adjusts its span.
	app.Post(func() { cHourly.ZoomAt(40, 1) })
	app.Settle()
	if !cDaily.FollowingLatest() {
		t.Fatal("expected daily chart to remain following after zoomed sync")
	}

	// Historical pan on source must sync target without recursion loop.
	app.Post(func() { cDaily.PanBars(-15) })
	app.Settle()
	if cHourly.FollowingLatest() {
		t.Fatal("expected hourly chart to exit following after historical pan sync")
	}
	_ = strings.Contains
}

func TestV06SyncLifecycleAndAutoCleanup(t *testing.T) {
	showChild := true
	var showSig *core.Signal[bool]
	var cMain, cChild *Chart
	group := NewSyncGroup(SyncOptions{Crosshair: true, TimeRange: true})
	other := NewSyncGroup(SyncOptions{Crosshair: true})

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		showSig = core.NewSignal(cx, showChild)
		cMain = New(cx, Options{Height: 200, TestID: "main"})
		_ = cMain.SetData(historyBars(40))
		if err := group.Add(cMain); err != nil {
			t.Error(err)
		}
		// Duplicate add and joining a second group must return ErrSync.
		if err := group.Add(cMain); !errors.Is(err, ErrSync) {
			t.Errorf("duplicate Add = %v, want ErrSync", err)
		}
		if err := other.Add(cMain); !errors.Is(err, ErrSync) {
			t.Errorf("second group Add = %v, want ErrSync", err)
		}
		return core.View{
			Style: core.Style{Width: core.Pt(800), Height: core.Pt(400)},
			Children: []core.Node{
				cMain.View(),
				core.Dynamic(func(sc *core.Scope) core.Node {
					if !showSig.Get() {
						return nil
					}
					cChild = New(sc, Options{Height: 200, TestID: "child"})
					_ = cChild.SetData(historyBars(40))
					if err := group.Add(cChild); err != nil {
						t.Error(err)
					}
					return cChild.View()
				}),
			},
		}
	}, nsgotest.Size(800, 400))
	app.Settle()

	if len(group.Charts()) != 2 {
		t.Fatalf("expected 2 charts in group, got %d", len(group.Charts()))
	}

	// Unmounting the dynamic child scope must auto-remove cChild from SyncGroup.
	app.Post(func() { showSig.Set(false) })
	app.Settle()
	if len(group.Charts()) != 1 || group.Charts()[0] != cMain {
		t.Fatalf("expected child auto-removed on unmount, remaining=%d", len(group.Charts()))
	}

	// Broadcasting after child removal must not panic.
	app.Post(func() { cMain.PanBars(-5) })
	app.Settle()
}
