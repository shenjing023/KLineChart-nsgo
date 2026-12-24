package klinechart

import (
	"bytes"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/shenjing023/KLineChart-nsgo/model"
)

func TestAuditFixesExportNarrowAndTailClipZero(t *testing.T) {
	bars := makeTestBars(300)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{TestID: "af", Height: 600})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1280, 600))
	app.Settle()

	// 1. Narrow dual-axis export with zero plot width returns ErrExport.
	app.Post(func() {
		if err := c.AddAxis(PricePane, AxisOptions{ID: "left", Side: AxisLeft, Mode: ScaleLinear}); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := c.ExportPNG(&buf, ExportOptions{Width: 136, Height: 140, PixelRatio: 1}); !errors.Is(err, ErrExport) {
			t.Fatalf("narrow dual-axis export err = %v, want ErrExport", err)
		}
		if err := c.RemoveAxis(PricePane, "left"); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()

	// 2. When right offset pushes the latest bar onto tile.Left == 0, base stays clipped
	// (no bar-299 candle rects in -plot) and tail update does not re-record base plot.
	app.Post(func() {
		c.SetDefaultAveragesVisible(false)
		c.SetRightOffsetBars(200)
	})
	app.Settle()
	baseBefore := app.Find("id:af-plot").Drawing
	for _, op := range baseBefore.Ops {
		if op.X > 0 && op.X < 10 && op.W > 0 && op.W < 10 {
			t.Fatalf("latest candle unexpectedly drawn into base plot at tile.Left==0: %+v", op)
		}
	}
	tailBefore := app.Find("id:af-tail").Drawing
	app.Post(func() {
		b := bars[len(bars)-1]
		b.Open = b.Close + 0.1
		if err := c.UpdateBar(b); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	if app.Find("id:af-plot").Drawing != baseBefore {
		t.Fatal("tail update unexpectedly re-recorded base plot")
	}
	if app.Find("id:af-tail").Drawing == tailBefore {
		t.Fatal("tail update did not re-record tail canvas")
	}
}

func TestAuditFixesFocusDeletePinchScreenToDataAndPaneGuard(t *testing.T) {
	bars := makeTestBars(300)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{TestID: "af2", Height: 600})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1000, 600), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
	app.Settle()

	// Click draws overlay AND transfers focus so Delete removes it without explicit Focus().
	app.Post(func() { c.SetTool(ToolDrawing, OverlayHorizontalLine) })
	app.Settle()
	app.MouseDownAt("id:af2", core.Point{X: 400, Y: 160}, core.MouseButtonLeft)
	app.MouseUpAt("id:af2", core.Point{X: 400, Y: 160}, core.MouseButtonLeft)
	app.Settle()
	app.Key("Delete")
	app.Settle()
	app.Post(func() {
		if len(c.SnapshotOverlays().Overlays) != 0 {
			t.Fatalf("Delete after click did not remove overlay: %+v", c.SnapshotOverlays().Overlays)
		}
	})
	app.Settle()

	// ScreenToData rejects off-plot X and ScreenToDataOnAxis resolves secondary axis.
	app.Post(func() {
		if _, ok := c.ScreenToData(PlotPoint{X: -10, Y: 150}); ok {
			t.Fatal("ScreenToData accepted negative X")
		}
		if err := c.AddAxis(PricePane, AxisOptions{ID: "left", Side: AxisLeft, Mode: ScaleLinear}); err != nil {
			t.Fatal(err)
		}
		if err := c.SetAxisManualScale(PricePane, "left", &Bounds{Low: 2000, High: 4000}); err != nil {
			t.Fatal(err)
		}
		pt, ok := c.DataToScreen(DataPoint{Pane: PricePane, Axis: "left", Timestamp: bars[260].Timestamp, Value: 3000})
		if !ok {
			t.Fatal("DataToScreen left axis failed")
		}
		back, ok := c.ScreenToDataOnAxis(pt, "left")
		if !ok || back.Axis != "left" || math.Abs(back.Value-3000) > 5 {
			t.Fatalf("ScreenToDataOnAxis = %+v, %v; want ~3000 on left", back, ok)
		}
		// Removing an axis cascade-prunes overlays and clears selection on that axis.
		if err := c.AddOverlay(Overlay{
			ID:     "left-ov",
			Kind:   OverlayHorizontalLine,
			Pane:   PricePane,
			Axis:   "left",
			Points: []Anchor{{Timestamp: bars[260].Timestamp, Value: 3000}},
		}); err != nil {
			t.Fatal(err)
		}
		c.SelectOverlay("left-ov")
		if err := c.RemoveAxis(PricePane, "left"); err != nil {
			t.Fatalf("RemoveAxis cascade prune err = %v", err)
		}
		if c.SelectedOverlay() != "" || len(c.SnapshotOverlays().Overlays) != 0 {
			t.Fatalf("RemoveAxis did not cascade-prune overlay/selection: sel=%q ovs=%+v", c.SelectedOverlay(), c.SnapshotOverlays().Overlays)
		}
		// Built-in series prefix reserved with descriptive ErrSeries wrapping.
		err := c.AddCompareSeries("__builtin_vwap", PricePane, DefaultAxis, AlignExact, core.RGBA(0x3366ff, 1), "bad", bars)
		if !errors.Is(err, ErrSeries) || strings.Contains(err.Error(), "stale") {
			t.Fatalf("reserved compare ID err = %v, want wrapped ErrSeries without stale wording", err)
		}
		c.SetTool(ToolMeasure, "")
	})
	app.Settle()
}

func TestAuditFixesSyncIdempotentDetachIntervalCapAndSameBarSignal(t *testing.T) {
	fine := makeTestBars(120)
	coarse := make([]Bar, 20)
	for i := range coarse {
		start := i * 6
		coarse[i] = Bar{
			Timestamp: fine[start].Timestamp,
			Open:      fine[start].Open,
			High:      fine[start].High + 5,
			Low:       fine[start].Low - 5,
			Close:     fine[start+5].Close,
			Volume:    1000,
		}
	}
	var c1, c2 *Chart
	var sg, sgOther *SyncGroup
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c1 = New(cx, Options{TestID: "s1", Height: 300})
		c2 = New(cx, Options{TestID: "s2", Height: 300})
		_, _ = c1.SetSeries(Series{Symbol: "TEST", Interval: "1m"}, fine)
		_, _ = c2.SetSeries(Series{Symbol: "TEST", Interval: "6m"}, coarse)
		sg = NewSyncGroup(SyncOptions{Crosshair: true})
		sgOther = NewSyncGroup(SyncOptions{Crosshair: true})
		if err := sg.Add(c1); err != nil {
			t.Fatal(err)
		}
		if err := sg.Add(c2); err != nil {
			t.Fatal(err)
		}
		// Same-group Add is idempotent; cross-group Add returns ErrSync.
		if err := sg.Add(c1); err != nil || len(sg.Charts()) != 2 {
			t.Fatalf("same-group SyncGroup.Add err=%v len=%d, want nil & 2", err, len(sg.Charts()))
		}
		if err := sgOther.Add(c1); !errors.Is(err, ErrSync) {
			t.Fatalf("cross-group SyncGroup.Add err = %v, want ErrSync", err)
		}
		return core.View{Children: []core.Node{c1.View(), c2.View()}}
	}, nsgotest.Size(1000, 600))
	app.Settle()

	// Interval cap: daily bar on Friday must not leak into Saturday even when next bar is Monday.
	app.Post(func() {
		fri := time.Date(2026, time.January, 2, 0, 0, 0, 0, time.UTC)
		mon := fri.AddDate(0, 0, 3)
		c2Copy := c2
		_, _ = c2Copy.SetSeries(Series{Symbol: "GAP", Interval: "1d"}, []Bar{
			{Timestamp: fri.UnixMilli(), Open: 100, High: 105, Low: 95, Close: 102, Volume: 1000},
			{Timestamp: mon.UnixMilli(), Open: 103, High: 108, Low: 99, Close: 106, Volume: 1000},
		})
		sat := fri.AddDate(0, 0, 1).Add(10 * time.Hour)
		if idx := c2Copy.resolveSyncedBar(sat.UnixMilli(), sat.Add(time.Hour).UnixMilli()); idx != -1 {
			t.Fatalf("Saturday timestamp leaked into Friday daily bar: idx=%d", idx)
		}
		// Restore coarse series for live hover test below.
		_, _ = c2Copy.SetSeries(Series{Symbol: "TEST", Interval: "6m"}, coarse)
	})
	app.Settle()

	// Hover two distinct fine bars inside the same coarse interval: c2 cursorRev must bump without re-recording plot.
	var p1, p2 PlotPoint
	app.Post(func() {
		p1, _ = c1.DataToScreen(DataPoint{Pane: PricePane, Timestamp: fine[60].Timestamp, Value: fine[60].Close})
		p2, _ = c1.DataToScreen(DataPoint{Pane: PricePane, Timestamp: fine[62].Timestamp, Value: fine[62].Close})
	})
	app.Settle()
	app.HoverAt("id:s1", core.Point{X: core.Points(p1.X), Y: core.Points(p1.Y)})
	app.Settle()
	baseBefore := app.Find("id:s2-plot").Drawing
	var revBefore uint64
	app.Post(func() { revBefore = c2.cursorRev.Get() })
	app.Settle()

	app.HoverAt("id:s1", core.Point{X: core.Points(p2.X), Y: core.Points(p2.Y)})
	app.Settle()
	app.Post(func() {
		if c2.cursorRev.Get() == revBefore {
			t.Fatal("same-bar remote timestamp change did not bump peer cursorRev")
		}
	})
	app.Settle()
	if app.Find("id:s2-plot").Drawing != baseBefore {
		t.Fatal("synced crosshair movement re-recorded peer base plot")
	}

	// Removing source chart clears remote cursor on peer.
	app.Post(func() {
		sg.Remove(c1)
		if _, ok := c2.SyncedTimestamp(); ok {
			t.Fatal("SyncGroup.Remove left stale remote cursor on peer")
		}
	})
	app.Settle()
}

func TestR3ModelAliasSignalsAndIndicatorContracts(t *testing.T) {
	if reflect.TypeOf(Bar{}) != reflect.TypeOf(model.Bar{}) {
		t.Fatalf("Bar type %v != model.Bar %v", reflect.TypeOf(Bar{}), reflect.TypeOf(model.Bar{}))
	}

	// wrapInternalSpec preserves Inputs and Outputs on built-in factories.
	ma, err := NewMA(5, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(ma.Inputs) != 1 || len(ma.Outputs) != 2 {
		t.Fatalf("NewMA(5,10) Inputs=%d Outputs=%d, want 1 and 2", len(ma.Inputs), len(ma.Outputs))
	}
	vwap := NewVWAP()
	if len(vwap.Outputs) != 1 {
		t.Fatalf("NewVWAP() Outputs=%d, want 1", len(vwap.Outputs))
	}

	bars := makeTestBars(120)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{TestID: "r3", Height: 500})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1000, 500))
	app.Settle()

	// 1. SetLastPriceLineVisible isolates lastPriceRev without bumping tailRev or baseRev.
	var baseBefore, tailBefore, lpBefore uint64
	app.Post(func() {
		baseBefore = c.baseRev.Get()
		tailBefore = c.tailRev.Get()
		lpBefore = c.lastPriceRev.Get()
		c.SetLastPriceLineVisible(true)
	})
	app.Settle()
	app.Post(func() {
		if c.baseRev.Get() != baseBefore {
			t.Fatal("SetLastPriceLineVisible bumped baseRev")
		}
		if c.tailRev.Get() != tailBefore {
			t.Fatal("SetLastPriceLineVisible bumped tailRev")
		}
		if c.lastPriceRev.Get() == lpBefore {
			t.Fatal("SetLastPriceLineVisible did not bump lastPriceRev")
		}
	})
	app.Settle()

	// 2. SetAveragePriceLineVisible(false) removes __builtin_vwap series style (B8).
	app.Post(func() {
		c.SetAveragePriceLineVisible(true)
		if _, ok := c.seriesStyles["__builtin_vwap"]; !ok {
			t.Fatal("expected __builtin_vwap style when VWAP enabled")
		}
		c.SetAveragePriceLineVisible(false)
		if _, ok := c.seriesStyles["__builtin_vwap"]; ok {
			t.Fatal("stale __builtin_vwap style remained after disabling VWAP")
		}
	})
	app.Settle()

	// 3. Fixed-input spec rejects WithInput on RegisterIndicator.
	app.Post(func() {
		kdj, err := NewKDJ(9, 3, 3)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.RegisterIndicator("bad_kdj", kdj.WithInput(NodeOutput("ma", 0))); !errors.Is(err, ErrIndicator) {
			t.Fatalf("RegisterIndicator(KDJ.WithInput) err = %v, want ErrIndicator", err)
		}
	})
	app.Settle()

	// 4. Hovering the right Y axis does not mount -interact canvas (B9).
	var rightAxisX, midY float64
	app.Post(func() {
		snap := c.frame.Snapshot()
		rightAxisX = snap.Layout.PlotRight() + 10
		midY = (snap.Layout.Panes[0].Top + snap.Layout.Panes[0].Bottom) / 2
	})
	app.Settle()
	app.HoverAt("id:r3", core.Point{X: core.Points(rightAxisX), Y: core.Points(midY)})
	app.Settle()
	app.Post(func() {
		if c.interactMount.Get() {
			t.Fatal("hovering Y axis unexpectedly mounted -interact canvas")
		}
	})
	app.Settle()
}
