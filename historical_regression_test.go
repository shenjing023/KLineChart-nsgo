package klinechart

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestHistoricalV1SeriesHistoryAndTailFastPath covers v1.0.1 regression scenarios
// for series replacement, off-screen history updates, expand-range tail breakout,
// single-flight pagination deduplication, and empty non-terminal page rejection.
func TestHistoricalV1SeriesHistoryAndTailFastPath(t *testing.T) {
	all := makeTestBars(400)
	var c *Chart
	var histCalls int
	var lastReq HistoryRequest
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 600, TestID: "hist-reg"})
		c.SetHistoryHandler(10, func(req HistoryRequest) {
			histCalls++
			lastReq = req
		})
		_, _ = c.SetSeries(Series{Symbol: "600519.SH", Interval: "1m"}, all[100:350])
		return c.View()
	}, nsgotest.Size(1280, 600))
	app.Settle()

	app.Post(func() {
		// 1. Same-series refresh preserves overlays; symbol switch clears overlays.
		if err := c.AddOverlay(Overlay{
			ID:     "keep-me",
			Kind:   OverlayHorizontalLine,
			Pane:   PricePane,
			Points: []Anchor{{Timestamp: all[200].Timestamp, Value: all[200].Close}},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.SetSeries(Series{Symbol: "600519.SH", Interval: "1m"}, all[100:350]); err != nil {
			t.Fatal(err)
		}
		if len(c.SnapshotOverlays().Overlays) != 1 {
			t.Fatal("same-series SetSeries unexpectedly cleared overlays")
		}

		// 2. Single-flight history pagination: second RequestHistory while pending returns false;
		//    empty page with hasMore=true fails with ErrHistoryPage; valid prepend preserves anchor.
		if !c.RequestHistory() {
			t.Fatal("first RequestHistory returned false")
		}
		if c.RequestHistory() {
			t.Fatal("concurrent RequestHistory while in-flight should return false")
		}
		if err := c.ApplyHistoryPage(lastReq.RequestID, nil, true); !errors.Is(err, ErrHistoryPage) {
			t.Fatalf("empty page with hasMore=true err = %v, want ErrHistoryPage", err)
		}
		if err := c.ApplyHistoryPage(lastReq.RequestID, all[50:100], true); err != nil {
			t.Fatalf("ApplyHistoryPage failed: %v", err)
		}

		// 3. Invalid append leaves VisibleRange unchanged.
		vrBefore := c.VisibleRange()
		bad := all[349]
		bad.Timestamp -= 60_000
		if err := c.UpdateBar(bad); !errors.Is(err, ErrBarOrder) {
			t.Fatalf("out-of-order UpdateBar err = %v, want ErrBarOrder", err)
		}
		if c.VisibleRange() != vrBefore {
			t.Fatal("rejected UpdateBar mutated VisibleRange")
		}
	})
	app.Settle()

	// 4. Off-screen append while browsing history must NOT re-record -plot.
	app.Post(func() { c.PanBars(-100) })
	app.Settle()
	plotHist := app.Find("id:hist-reg-plot").Drawing
	app.Post(func() {
		if err := c.UpdateBar(all[350]); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	if app.Find("id:hist-reg-plot").Drawing != plotHist {
		t.Fatal("off-screen append while browsing history re-recorded -plot")
	}

	// 5. ScrollToLatest resumes following; breakout tail price MUST re-record -plot.
	app.Post(func() { c.ScrollToLatest() })
	app.Settle()
	if !c.FollowingLatest() {
		t.Fatal("ScrollToLatest did not resume following")
	}
	plotLatest := app.Find("id:hist-reg-plot").Drawing
	breakout := all[350]
	breakout.High += 150
	breakout.Close += 140
	app.Post(func() {
		if err := c.UpdateBar(breakout); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	if app.Find("id:hist-reg-plot").Drawing == plotLatest {
		t.Fatal("tail breakout outside auto scale did not re-record -plot")
	}

	// 6. SetSeries symbol switch clears overlays and invalidates in-flight history request.
	app.Post(func() {
		_ = c.RequestHistory()
		staleReq := lastReq.RequestID
		_, _ = c.SetSeries(Series{Symbol: "000858.SZ", Interval: "1m"}, all[100:250])
		if len(c.SnapshotOverlays().Overlays) != 0 {
			t.Fatal("symbol switch did not clear overlays")
		}
		if err := c.ApplyHistoryPage(staleReq, all[50:100], false); !errors.Is(err, ErrHistoryRequest) {
			t.Fatalf("stale request after SetSeries err = %v, want ErrHistoryRequest", err)
		}
	})
	app.Settle()
	if histCalls < 2 {
		t.Fatalf("expected >= 2 history handler calls, got %d", histCalls)
	}
}

// TestHistoricalV1AxisPanSlabAndSyncGuards covers axis manual scale reset on
// SetAxisMode, panSlab invalidation, overlay snapshot defensive copy, and
// SyncGroup capacity/cross-group guards plus peer cursor cleanup.
func TestHistoricalV1AxisPanSlabAndSyncGuards(t *testing.T) {
	bars := makeTestBars(260)
	var c1, c2 *Chart
	var sg1, sg2 *SyncGroup
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c1 = New(cx, Options{Height: 300, TestID: "guard-1"})
		c2 = New(cx, Options{Height: 300, TestID: "guard-2"})
		_, _ = c1.SetSeries(Series{Symbol: "A", Interval: "1m"}, bars)
		_, _ = c2.SetSeries(Series{Symbol: "A", Interval: "1m"}, bars)
		sg1 = NewSyncGroup(SyncOptions{Crosshair: true, TimeRange: true})
		sg2 = NewSyncGroup(SyncOptions{Crosshair: true, TimeRange: true})
		_ = sg1.Add(c1)
		_ = sg1.Add(c2)
		return core.View{
			Style:    core.Style{Width: core.Pct(100), Height: core.Pct(100)},
			Children: []core.Node{c1.View(), c2.View()},
		}
	}, nsgotest.Size(1000, 620))
	app.Settle()

	app.Post(func() {
		// 1. SetAxisMode clears manual scale and switches mode cleanly.
		b := Bounds{Low: 50, High: 150}
		if err := c1.SetAxisManualScale(PricePane, DefaultAxis, &b); err != nil {
			t.Fatal(err)
		}
		if err := c1.SetAxisMode(PricePane, DefaultAxis, ScaleLog); err != nil {
			t.Fatal(err)
		}
		if err := c1.SetAxisMode(PricePane, DefaultAxis, ScaleLinear); err != nil {
			t.Fatal(err)
		}

		// 2. SnapshotOverlays defensive copy isolation (mutating snapshot does not mutate stored overlay).
		if err := c1.AddOverlay(Overlay{
			ID:     "iso-1",
			Kind:   OverlayHorizontalLine,
			Pane:   PricePane,
			Points: []Anchor{{Timestamp: bars[100].Timestamp, Value: 100.0}},
			Props:  json.RawMessage(`{"k":"v"}`),
		}); err != nil {
			t.Fatal(err)
		}
		snap := c1.SnapshotOverlays()
		snap.Overlays[0].Points[0].Value = 999999
		snap.Overlays[0].Props[0] = 'X'
		snap2 := c1.SnapshotOverlays()
		if snap2.Overlays[0].Points[0].Value != 100.0 || string(snap2.Overlays[0].Props) != `{"k":"v"}` {
			t.Fatal("SnapshotOverlays did not defensively copy Points/Props")
		}

		// 3. Cross-group SyncGroup.Add rejected with ErrSync.
		if err := sg2.Add(c1); !errors.Is(err, ErrSync) {
			t.Fatalf("adding chart to second SyncGroup err = %v, want ErrSync", err)
		}

		// 4. PanSlab created during pointerPan is invalidated by theme change and finishPan.
		c1.pointerPan(-0.5)
		if c1.panSlab == nil {
			t.Fatal("expected panSlab during sub-bar pan")
		}
		c1.SetTheme(LightTheme())
		if c1.panSlab != nil {
			t.Fatal("SetTheme did not invalidate active panSlab")
		}
		c1.pointerPan(-0.5)
		c1.finishPan()
		if c1.panSlab != nil {
			t.Fatal("finishPan did not release panSlab")
		}

		// 5. SetTimezone keeps bar index geometry stable while updating VWAP/axis timezone.
		vrBefore := c1.VisibleRange()
		c1.SetTimezone(time.FixedZone("CST", 8*3600))
		if c1.VisibleRange() != vrBefore {
			t.Fatal("SetTimezone shifted visible bar indices")
		}
	})
	app.Settle()

	// 6. Disabling crosshair sync clears peer SyncedTimestamp without re-recording peer -plot.
	app.HoverAt("id:guard-1", core.Point{X: 320, Y: 120})
	if _, ok := c2.SyncedTimestamp(); !ok {
		t.Fatal("expected c2 SyncedTimestamp while hovering c1")
	}
	c2Plot := app.Find("id:guard-2-plot").Drawing
	app.Post(func() { sg1.SetSyncCrosshair(false) })
	app.Settle()
	if _, ok := c2.SyncedTimestamp(); ok {
		t.Fatal("SetSyncCrosshair(false) did not clear c2 SyncedTimestamp")
	}
	if app.Find("id:guard-2-plot").Drawing != c2Plot {
		t.Fatal("clearing remote sync cursor re-recorded c2-plot")
	}
}

func TestTailHandoffOffscreenAppend(t *testing.T) {
	for _, delta := range []int{-20, -21, -100} {
		t.Run(fmt.Sprint(delta), func(t *testing.T) {
			bars := makeTestBars(302)
			var c *Chart
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				c = New(cx, Options{Height: 400, TestID: "handoff"})
				if err := c.SetData(bars[:300]); err != nil {
					t.Fatal(err)
				}
				c.SetRightOffsetBars(20)
				c.SetLastPriceLineVisible(true)
				c.SetPaneLegendsVisible(true)
				_ = c.SetTooltipMode(TooltipFixed)
				c.SetVolumeStyle(func(_ Bar, i int) VolumeStyle {
					if i == 299 {
						return VolumeStyle{Color: core.RGBA(0xCC33FF, 1), Custom: true}
					}
					return VolumeStyle{}
				})
				return c.View()
			}, nsgotest.Size(900, 400))
			app.Settle()
			app.Post(func() { c.PanBars(delta) })
			app.Settle()
			colorCount := func() int {
				count := 0
				for _, layer := range []string{"plot", "tail"} {
					canvases := app.Query("id:handoff-" + layer)
					if len(canvases) == 0 || canvases[0].Drawing == nil {
						continue
					}
					for _, op := range canvases[0].Drawing.Ops {
						if op.Color == core.RGBA(0xCC33FF, 1) {
							count++
						}
					}
				}
				return count
			}
			wantColor := 0
			if delta == -20 {
				wantColor = 1
			}
			if got := colorCount(); got != wantColor {
				t.Fatalf("before append: unique volume color = %d, want %d", got, wantColor)
			}
			before := c.VisibleRange()
			plot := app.Find("id:handoff-plot").Drawing
			app.Post(func() {
				if err := c.UpdateBar(bars[300]); err != nil {
					t.Fatal(err)
				}
			})
			app.Settle()
			got := app.Find("id:handoff-plot").Drawing
			if (got != plot) != (delta == -20) {
				t.Fatalf("delta %d: visible %v -> %v; plot handoff changed = %v", delta, before, c.VisibleRange(), got != plot)
			}
			if before != c.VisibleRange() {
				t.Fatal("append moved historical viewport")
			}
			if count := colorCount(); count != wantColor {
				t.Fatalf("first append: unique volume color = %d, want %d", count, wantColor)
			}
			app.Post(func() {
				if err := c.UpdateBar(bars[301]); err != nil {
					t.Fatal(err)
				}
			})
			app.Settle()
			if app.Find("id:handoff-plot").Drawing != got {
				t.Fatal("second append re-recorded plot")
			}
			if count := colorCount(); count != wantColor {
				t.Fatalf("second append: unique volume color = %d, want %d", count, wantColor)
			}
			app.Post(func() { c.invalidateAll() })
			app.Settle()
			if count := colorCount(); count != wantColor {
				t.Fatalf("full refresh: unique volume color = %d, want %d", count, wantColor)
			}
			app.Post(func() { c.ScrollToLatest() })
			app.Settle()
			if !c.FollowingLatest() {
				t.Fatal("following not restored")
			}
		})
	}
}
