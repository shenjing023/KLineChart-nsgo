package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

func TestExternalHostPublicAPIRegression(t *testing.T) {
	var h *hostHandle
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		h, node = buildExternalHost(cx)
		return node
	}, nsgotest.Size(1280, 720), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))

	// 1. Both charts mounted in SyncGroup + TooltipFixed active.
	app.Find("id:ext-primary-plot")
	app.Find("id:ext-primary-tooltip-fixed")
	app.Find("id:ext-secondary-plot")
	if got := len(h.syncGroup.Charts()); got != 2 {
		t.Fatalf("SyncGroup chart count = %d, want 2", got)
	}

	// 2. Parameterized indicators compute finite values.
	vrBefore := h.primary.VisibleRange()
	if vrBefore.To <= vrBefore.From {
		t.Fatalf("expected non-empty visible range, got %+v", vrBefore)
	}

	waitHistory := func(label string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			app.Settle()
			select {
			case err := <-h.historyDone:
				if err != nil {
					t.Fatalf("%s failed: %v", label, err)
				}
				app.Settle()
				return
			default:
				time.Sleep(5 * time.Millisecond)
			}
		}
		t.Fatalf("timed out waiting for %s callback", label)
	}

	// 3. Background goroutine async history failure + retry + pagination via Scope.Post.
	h.mu.Lock()
	h.failNext = true
	h.mu.Unlock()
	if !h.primary.RequestHistory() {
		t.Fatal("RequestHistory() returned false before first fetch")
	}
	waitHistory("FailHistory")

	if !h.primary.RequestHistory() {
		t.Fatal("RequestHistory() returned false after FailHistory")
	}
	waitHistory("ApplyHistoryPage")

	// Stale request ID is rejected with ErrHistoryRequest.
	if err := h.primary.ApplyHistoryPage(999999, nil, false); !errors.Is(err, chart.ErrHistoryRequest) {
		t.Fatalf("stale ApplyHistoryPage error = %v, want ErrHistoryRequest", err)
	}

	// 4. Real-time bar update on current generation.
	loc := shanghaiLocation()
	lastDay := time.Date(2026, time.May, 1, 0, 0, 0, 0, loc)
	liveBar := chart.Bar{
		Timestamp: lastDay.UnixMilli(),
		Open:      130.0,
		High:      134.5,
		Low:       128.8,
		Close:     133.2,
		Volume:    185000,
	}
	if err := h.primary.UpdateSeries(h.epoch, liveBar); err != nil {
		t.Fatalf("UpdateSeries live append failed: %v", err)
	}
	if val, ok := h.primary.IndicatorValue("ma-host", liveBar.Timestamp, 0); !ok || math.IsNaN(val) {
		t.Fatalf("expected finite MA-HOST value at live bar, got (%v, %v)", val, ok)
	}
	if val, ok := h.primary.IndicatorValue("rsi-host", liveBar.Timestamp, 0); !ok || math.IsNaN(val) {
		t.Fatalf("expected finite RSI-HOST value at live bar, got (%v, %v)", val, ok)
	}

	// 5. Overlays JSON v2 snapshot -> marshal -> unmarshal -> restore round-trip
	//    and atomic rejection of legacy Version 1 documents.
	if err := h.primary.AddOverlay(chart.Overlay{
		ID:     "ext-hline",
		Kind:   chart.OverlayHorizontalLine,
		Pane:   chart.PricePane,
		Points: []chart.Anchor{{Timestamp: liveBar.Timestamp, Value: 131.5}},
		Style:  &chart.OverlayStyle{Dashed: true, LineWidth: 1.5},
	}); err != nil {
		t.Fatalf("AddOverlay failed: %v", err)
	}
	if err := h.primary.RestoreOverlays(chart.OverlayDocument{Version: 1, Symbol: "600519.SH"}); !errors.Is(err, chart.ErrInvalidDocument) {
		t.Fatalf("RestoreOverlays v1 err = %v, want ErrInvalidDocument", err)
	}
	doc := h.primary.SnapshotOverlays()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("json.Marshal(OverlayDocument) failed: %v", err)
	}
	var decoded chart.OverlayDocument
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(OverlayDocument) failed: %v", err)
	}
	if decoded.Version != chart.OverlayDocumentVersion || len(decoded.Overlays) != 1 || decoded.Overlays[0].ID != "ext-hline" {
		t.Fatalf("unexpected decoded OverlayDocument: %+v", decoded)
	}
	if err := h.primary.RestoreOverlays(decoded); err != nil {
		t.Fatalf("RestoreOverlays failed: %v", err)
	}

	// 6. ExportPNG produces valid decodable PNG with zero side effects on VisibleRange.
	vrExportBefore := h.primary.VisibleRange()
	var buf bytes.Buffer
	if err := h.primary.ExportPNG(&buf, chart.ExportOptions{Width: 900, Height: 540, PixelRatio: 1.5}); err != nil {
		t.Fatalf("ExportPNG failed: %v", err)
	}
	img, err := png.Decode(&buf)
	if err != nil {
		t.Fatalf("png.Decode failed: %v", err)
	}
	if img.Bounds().Dx() != 1350 || img.Bounds().Dy() != 810 {
		t.Fatalf("exported PNG size = %dx%d, want 1350x810", img.Bounds().Dx(), img.Bounds().Dy())
	}
	if vrExportAfter := h.primary.VisibleRange(); vrExportAfter != vrExportBefore {
		t.Fatalf("ExportPNG mutated VisibleRange: %+v -> %+v", vrExportBefore, vrExportAfter)
	}

	// 7. Dual-chart SyncGroup crosshair broadcast + dynamic unmount auto-detach.
	overlapTS := time.Date(2025, time.October, 20, 0, 0, 0, 0, loc).UnixMilli()
	hoverPt, ok := h.primary.DataToScreen(chart.DataPoint{Pane: chart.PricePane, Timestamp: overlapTS, Value: 105})
	if !ok {
		t.Fatal("expected 2025-10-20 daily bar to map onto primary plot")
	}
	app.HoverAt("id:ext-primary", core.Point{X: core.Points(hoverPt.X), Y: core.Points(hoverPt.Y)})
	secCharts := h.syncGroup.Charts()
	if len(secCharts) != 2 {
		t.Fatalf("expected 2 charts in SyncGroup, got %d", len(secCharts))
	}
	if _, ok := secCharts[1].SyncedTimestamp(); !ok {
		t.Fatal("expected secondary chart to receive SyncedTimestamp from primary hover")
	}
	h.showSecond.Set(false)
	app.Settle()
	if got := len(h.syncGroup.Charts()); got != 1 {
		t.Fatalf("SyncGroup chart count after secondary unmount = %d, want 1", got)
	}

	// 8. SetSeries symbol switch increments generation & rejects stale epoch writes.
	oldEpoch := h.epoch
	newBars := generateBars(time.Date(2026, time.January, 5, 0, 0, 0, 0, loc), 80, 0, 50.0)
	newEpoch, err := h.primary.SetSeries(chart.Series{Symbol: "000001.SZ", Interval: "1d"}, newBars)
	if err != nil {
		t.Fatalf("SetSeries switch failed: %v", err)
	}
	if newEpoch <= oldEpoch {
		t.Fatalf("expected generation to advance: %d -> %d", oldEpoch, newEpoch)
	}
	if err := h.primary.UpdateSeries(oldEpoch, newBars[len(newBars)-1]); !errors.Is(err, chart.ErrSeries) {
		t.Fatalf("stale UpdateSeries error = %v, want ErrSeries", err)
	}
	if len(h.primary.SnapshotOverlays().Overlays) != 0 {
		t.Fatal("switching symbol should clear previous series overlays")
	}
}

// riskRewardSpec demonstrates a full external-host custom OverlaySpec plugin
// (2 anchors: entry/stop and target) consuming only the public klinechart API.
type riskRewardSpec struct{}

func (riskRewardSpec) Kind() string        { return "host_risk_reward" }
func (riskRewardSpec) MinPoints() int      { return 2 }
func (riskRewardSpec) MaxPoints() int      { return 2 }
func (riskRewardSpec) UnboundedTime() bool { return false }

func (riskRewardSpec) Paint(p chart.OverlayPainter, ov chart.Overlay, f chart.OverlayFrame, selected, _, _ bool) {
	if len(ov.Points) < 2 {
		return
	}
	p0, ok0 := f.AnchorToScreen(ov.Points[0])
	p1, ok1 := f.AnchorToScreen(ov.Points[1])
	if !ok0 || !ok1 {
		return
	}
	x0, x1 := min(p0.X, p1.X), max(p0.X, p1.X)
	y0, y1 := min(p0.Y, p1.Y), max(p0.Y, p1.Y)
	p.RoundRectPanel(chart.OverlayRect{X: x0, Y: y0, W: max(2, x1-x0), H: max(2, y1-y0)}, 2, core.RGBA(0x38bc95, 0.2), core.RGBA(0x38bc95, 1), 1.5)
	p.DrawText("R:R 2.0", chart.PlotPoint{X: x0 + 4, Y: y0 + 10}, 11, core.RGBA(0xe8effc, 1))
	if selected {
		p.RoundRectPanel(chart.OverlayRect{X: p0.X - 3, Y: p0.Y - 3, W: 6, H: 6}, 3, core.RGBA(0x101722, 1), core.RGBA(0xf4bb67, 1), 1.5)
	}
}

func (riskRewardSpec) HitTest(ov chart.Overlay, f chart.OverlayFrame, pt chart.PlotPoint) (int, bool) {
	if len(ov.Points) < 2 {
		return -1, false
	}
	p0, ok0 := f.AnchorToScreen(ov.Points[0])
	p1, ok1 := f.AnchorToScreen(ov.Points[1])
	if !ok0 || !ok1 {
		return -1, false
	}
	if math.Hypot(pt.X-p0.X, pt.Y-p0.Y) <= 8 {
		return 0, true
	}
	if math.Hypot(pt.X-p1.X, pt.Y-p1.Y) <= 8 {
		return 1, true
	}
	if pt.X >= min(p0.X, p1.X) && pt.X <= max(p0.X, p1.X) && pt.Y >= min(p0.Y, p1.Y) && pt.Y <= max(p0.Y, p1.Y) {
		return -1, true
	}
	return -1, false
}

func (riskRewardSpec) ApplyDrag(ov chart.Overlay, f chart.OverlayFrame, handle int, startOv chart.Overlay, startPt, curPt chart.PlotPoint) (chart.Overlay, chart.SnapResult) {
	out := ov
	out.Points = append([]chart.Anchor(nil), ov.Points...)
	if handle >= 0 && handle < len(out.Points) {
		snap := f.SnapPoint(curPt)
		out.Points[handle] = snap.Anchor
		return out, snap
	}
	for i := range out.Points {
		out.Points[i] = f.ShiftAnchor(startOv.Points[i], f.DeltaBars(startPt, curPt), 1.0)
	}
	return out, chart.SnapResult{}
}

func TestExternalHostCustomOverlayPluginLifecycle(t *testing.T) {
	loc := shanghaiLocation()
	bars := generateBars(time.Date(2026, time.January, 5, 0, 0, 0, 0, loc), 100, 0, 100.0)
	var c *chart.Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = chart.New(cx, chart.Options{Height: 600, TestID: "plugin-chart"})
		_, _ = c.SetSeries(chart.Series{Symbol: "600519.SH", Interval: "1d"}, bars)
		if err := c.RegisterOverlay(riskRewardSpec{}); err != nil {
			t.Fatalf("RegisterOverlay failed: %v", err)
		}
		return c.View()
	}, nsgotest.Size(1000, 600))
	app.Settle()

	var p0, p1 chart.PlotPoint
	app.Post(func() {
		ov := chart.Overlay{
			ID:   "rr-1",
			Kind: "host_risk_reward",
			Pane: chart.PricePane,
			Points: []chart.Anchor{
				{Timestamp: bars[60].Timestamp, Value: bars[60].Low},
				{Timestamp: bars[80].Timestamp, Value: bars[80].High},
			},
			Props: json.RawMessage(`{"ratio":2.0}`),
		}
		if err := c.AddOverlay(ov); err != nil {
			t.Fatalf("AddOverlay custom plugin failed: %v", err)
		}
		p0, _ = c.DataToScreen(chart.DataPoint{Pane: chart.PricePane, Timestamp: bars[60].Timestamp, Value: bars[60].Low})
		p1, _ = c.DataToScreen(chart.DataPoint{Pane: chart.PricePane, Timestamp: bars[80].Timestamp, Value: bars[80].High})
	})
	app.Settle()

	// Verify screen paint recorded custom plugin ops.
	drawings := app.Find("id:plugin-chart-drawings").Drawing
	if drawings == nil || len(drawings.Ops) == 0 {
		t.Fatal("custom overlay plugin did not paint onto -drawings")
	}

	// Hit-test & drag handle 0, then Undo & Redo.
	app.MouseDownAt("id:plugin-chart", core.Point{X: core.Points(p0.X), Y: core.Points(p0.Y)}, core.MouseButtonLeft)
	app.HoverAt("id:plugin-chart", core.Point{X: core.Points(p0.X + 20), Y: core.Points(p0.Y - 12)})
	app.MouseUpAt("id:plugin-chart", core.Point{X: core.Points(p0.X + 20), Y: core.Points(p0.Y - 12)}, core.MouseButtonLeft)
	_ = p1
	app.Post(func() {
		if c.SelectedOverlay() != "rr-1" {
			t.Fatalf("expected custom plugin overlay to be selected after hit/drag, got %q", c.SelectedOverlay())
		}
		if !c.CanUndo() {
			t.Fatal("expected CanUndo() == true after AddOverlay")
		}
		c.Undo()
		c.Redo()

		// JSON Version 2 round-trip preserving custom Props.
		doc := c.SnapshotOverlays()
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var restored chart.OverlayDocument
		if err := json.Unmarshal(raw, &restored); err != nil {
			t.Fatal(err)
		}
		if err := c.RestoreOverlays(restored); err != nil {
			t.Fatalf("RestoreOverlays custom plugin failed: %v", err)
		}

		// PreparePNG export renders custom overlay cleanly.
		enc, err := c.PreparePNG(chart.ExportOptions{Width: 800, Height: 500, PixelRatio: 1.0})
		if err != nil {
			t.Fatalf("PreparePNG failed: %v", err)
		}
		var buf bytes.Buffer
		if err := enc(&buf); err != nil {
			t.Fatalf("PreparePNG encode failed: %v", err)
		}
		if _, err := png.Decode(&buf); err != nil {
			t.Fatalf("png.Decode failed: %v", err)
		}
	})
	app.Settle()
}

func TestPublicOptionsRemainComparableAndDocumentedIndicatorCompiles(t *testing.T) {
	prec := 0
	opts := chart.Options{PriceDecimals: &prec}
	// Preserve real host uses: comparison and map keys on public options.
	if empty := (chart.Options{}); empty == opts || !map[chart.Options]bool{opts: true}[opts] {
		t.Fatal("Options unexpectedly lost value/key semantics")
	}
	var registration error
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c := chart.New(cx, opts)
		registration = c.AddIndicator("vol-ma-host", "VOL-MA", chart.VolumePane)
		return c.View()
	}, nsgotest.Size(640, 350))
	app.Settle()
	if registration != nil {
		t.Fatalf("documented AddIndicator failed: %v", registration)
	}
}

func TestThemeCompatibility(t *testing.T) {
	dark := chart.DarkTheme()
	light := chart.LightTheme()
	if dark != chart.DarkTheme() || light != chart.LightTheme() {
		t.Fatal("built-in themes lost value comparability")
	}
	index := map[chart.Theme]string{dark: "dark", light: "light"}
	if index[dark] != "dark" || index[light] != "light" {
		t.Fatal("Theme is no longer usable as a map key")
	}
	transparent := chart.Theme{
		Background: core.RGBA(0x000000, 0),
		Grid:       core.RGBA(0x000000, 0),
		Text:       core.RGBA(0xffffff, 1),
		Muted:      core.RGBA(0x808080, 1),
		Rising:     core.RGBA(0xf47578, 1),
		Falling:    core.RGBA(0x38bc95, 1),
		Unchanged:  core.RGBA(0x9aaac0, 1),
		Cursor:     core.RGBA(0x000000, 0),
		Tooltip:    core.RGBA(0x000000, 0),
		Average:    [3]core.Color{core.RGBA(0xf4bb67, 1), core.RGBA(0x73b7fa, 1), core.RGBA(0xc9a4f7, 1)},
	}
	same := transparent
	if same != transparent || !map[chart.Theme]bool{transparent: true}[transparent] {
		t.Fatal("a theme with transparent black fields lost comparability")
	}
	var zero core.Color
	if transparent.Background != zero || transparent.Cursor != zero || transparent.Tooltip != zero {
		t.Fatal("transparent black was not preserved as a field value")
	}

	// The positional literal is compiled in its own package so host vet keeps
	// checking production code for non-keyed struct literals.
	bin := filepath.Join(t.TempDir(), "themelayout.exe")
	cmd := exec.Command("go", "build", "-o", bin, "./testdata/themelayout")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("legacy positional Theme literal no longer compiles: %v\n%s", err, out)
	}

	var c *chart.Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = chart.New(cx, chart.Options{Theme: &transparent})
		return c.View()
	}, nsgotest.Size(640, 350))
	app.Settle()
	plot := app.Find("id:klinechart-plot").Drawing
	app.Post(func() {
		c.SetTheme(transparent)
		c.SetTheme(dark)
		c.SetTheme(dark)
	})
	app.Settle()
	if app.Find("id:klinechart-plot").Drawing == plot {
		t.Fatal("switching to a different theme did not re-record the plot")
	}
	after := app.Find("id:klinechart-plot").Drawing
	app.Post(func() { c.SetTheme(dark) })
	app.Settle()
	if app.Find("id:klinechart-plot").Drawing != after {
		t.Fatal("setting the same theme twice re-recorded the plot")
	}
}

// boundaryRiskRewardSpec uses only public plugin APIs and deliberately returns
// a different coordinate space after one valid preview.
type boundaryRiskRewardSpec struct {
	riskRewardSpec
	change func(*chart.Overlay)
}

func (*boundaryRiskRewardSpec) Kind() string { return "host_drag_boundary" }
func (s *boundaryRiskRewardSpec) ApplyDrag(ov chart.Overlay, f chart.OverlayFrame, handle int, start chart.Overlay, startPt, curPt chart.PlotPoint) (chart.Overlay, chart.SnapResult) {
	out, snap := s.riskRewardSpec.ApplyDrag(ov, f, handle, start, startPt, curPt)
	if s.change != nil && curPt.X-startPt.X > 10 {
		s.change(&out)
	}
	return out, snap
}
func TestExternalHostPluginDragCannotMigrate(t *testing.T) {
	bars := generateBars(time.Date(2026, time.January, 5, 0, 0, 0, 0, shanghaiLocation()), 100, 0, 100)
	spec := &boundaryRiskRewardSpec{}
	var c *chart.Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = chart.New(cx, chart.Options{Height: 600, TestID: "boundary-plugin"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		if err := c.AddAxis(chart.PricePane, chart.AxisOptions{ID: "left", Side: chart.AxisLeft, Mode: chart.ScaleLinear}); err != nil {
			t.Fatal(err)
		}
		if err := c.RegisterOverlay(spec); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1000, 600))
	app.Settle()
	var p chart.PlotPoint
	var before []byte
	app.Post(func() {
		ov := chart.Overlay{ID: "one", Kind: spec.Kind(), Pane: chart.PricePane, Points: []chart.Anchor{{Timestamp: bars[65].Timestamp, Value: bars[65].Low}, {Timestamp: bars[80].Timestamp, Value: bars[80].High}}}
		if err := c.AddOverlay(ov); err != nil {
			t.Fatal(err)
		}
		p, _ = c.DataToScreen(chart.DataPoint{Pane: chart.PricePane, Timestamp: ov.Points[0].Timestamp, Value: ov.Points[0].Value})
		before, _ = json.Marshal(c.SnapshotOverlays())
	})
	app.Settle()
	pt := func(dx float64) core.Point { return core.Point{X: core.Points(p.X + dx), Y: core.Points(p.Y)} }
	for _, tc := range []struct {
		name   string
		change func(*chart.Overlay)
	}{
		{"pane", func(ov *chart.Overlay) { ov.Pane = chart.VolumePane }},
		{"axis", func(ov *chart.Overlay) { ov.Axis = "left" }},
		{"id", func(ov *chart.Overlay) { ov.ID = "illegal" }},
		{"kind", func(ov *chart.Overlay) { ov.Kind = chart.OverlayTrendLine }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app.Post(func() { spec.change = tc.change })
			app.MouseDownAt("id:boundary-plugin", pt(0), core.MouseButtonLeft)
			app.HoverAt("id:boundary-plugin", pt(5))
			app.HoverAt("id:boundary-plugin", pt(20))
			app.Post(func() {
				got, _ := json.Marshal(c.SnapshotOverlays())
				if !bytes.Equal(got, before) {
					t.Fatalf("illegal preview changed document: %s", got)
				}
			})
			app.HoverAt("id:boundary-plugin", pt(8))
			app.MouseUpAt("id:boundary-plugin", pt(20), core.MouseButtonLeft)
			app.Post(func() {
				got, _ := json.Marshal(c.SnapshotOverlays())
				if !bytes.Equal(got, before) {
					t.Fatalf("illegal commit changed document: %s", got)
				}
			})
		})
	}
	app.Post(func() {
		if !c.Undo() || c.CanUndo() || len(c.SnapshotOverlays().Overlays) != 0 {
			t.Fatal("invalid drag recorded history")
		}
		if !c.Redo() {
			t.Fatal("redo add failed")
		}
		spec.change = nil
	})
	app.MouseDownAt("id:boundary-plugin", pt(0), core.MouseButtonLeft)
	app.HoverAt("id:boundary-plugin", pt(30))
	app.MouseUpAt("id:boundary-plugin", pt(30), core.MouseButtonLeft)
	app.Post(func() {
		if !c.Undo() {
			t.Fatal("legal drag not undoable")
		}
		got, _ := json.Marshal(c.SnapshotOverlays())
		if !bytes.Equal(got, before) {
			t.Fatalf("legal drag undo mismatch: %s", got)
		}
		if !c.Redo() {
			t.Fatal("legal drag redo failed")
		}
		doc := c.SnapshotOverlays()
		if len(doc.Overlays) != 1 || doc.Overlays[0].Pane != chart.PricePane || doc.Overlays[0].Axis != chart.DefaultAxis {
			t.Fatal("legal drag migrated")
		}
		if err := c.RestoreOverlays(doc); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
}

func TestExternalHostBodyDragMatchesBuiltinSlots(t *testing.T) {
	bars := generateBars(time.Date(2026, 1, 5, 0, 0, 0, 0, shanghaiLocation()), 100, 0, 100)
	var c *chart.Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = chart.New(cx, chart.Options{Height: 600, TestID: "body-chart"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		if err := c.RegisterOverlay(riskRewardSpec{}); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1000, 600))
	app.Settle()
	var start, end core.Point
	for _, kind := range []string{"host_risk_reward", chart.OverlayRectangle} {
		app.Post(func() {
			c.ClearOverlays()
			c.ZoomAt(60, 1)
			ov := chart.Overlay{ID: "body", Kind: kind, Pane: chart.PricePane, Points: []chart.Anchor{{Timestamp: bars[60].Timestamp, Value: bars[60].Low}, {Timestamp: bars[80].Timestamp, Value: bars[80].High}}}
			if err := c.AddOverlay(ov); err != nil {
				t.Fatal(err)
			}
			p0, ok0 := c.DataToScreen(chart.DataPoint{Pane: chart.PricePane, Timestamp: bars[60].Timestamp, Value: ov.Points[0].Value})
			p1, ok1 := c.DataToScreen(chart.DataPoint{Pane: chart.PricePane, Timestamp: bars[80].Timestamp, Value: ov.Points[1].Value})
			if !ok0 || !ok1 {
				t.Fatal("no points")
			}
			start = core.Point{X: core.Points((p0.X + p1.X) / 2), Y: core.Points((p0.Y + p1.Y) / 2)}
			end = core.Point{X: start.X + core.Points((p1.X-p0.X)*3/20), Y: start.Y}
		})
		app.Settle()
		app.MouseDownAt("id:body-chart", start, core.MouseButtonLeft)
		app.HoverAt("id:body-chart", end)
		app.MouseUpAt("id:body-chart", end, core.MouseButtonLeft)
		app.Post(func() {
			doc := c.SnapshotOverlays()
			pts := doc.Overlays[0].Points
			if pts[0].Timestamp != bars[63].Timestamp || pts[1].Timestamp != bars[83].Timestamp {
				t.Fatalf("%s drag got %v", kind, pts)
			}
			c.Undo()
			pts = c.SnapshotOverlays().Overlays[0].Points
			if pts[0].Timestamp != bars[60].Timestamp || pts[1].Timestamp != bars[80].Timestamp {
				t.Fatalf("%s undo got %v", kind, pts)
			}
			c.Redo()
			pts = c.SnapshotOverlays().Overlays[0].Points
			if pts[0].Timestamp != bars[63].Timestamp || pts[1].Timestamp != bars[83].Timestamp {
				t.Fatalf("%s redo got %v", kind, pts)
			}
		})
		app.Settle()
	}
}

// TestDocumentedHostWorkflow executes the current public guide's loading,
// indicator, dual-axis, tool, custom plugin, persistence, removal and export
// recipes in an independent module with the real NSGo headless driver.
func TestDocumentedHostWorkflow(t *testing.T) {
	bars := generateBars(time.Date(2026, 1, 5, 0, 0, 0, 0, shanghaiLocation()), 120, 0, 100)
	var primary *chart.Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		primary = chart.New(cx, chart.Options{Height: 650, TestID: "docs-flow", Timezone: shanghaiLocation()})
		must := func(err error) {
			if err != nil {
				t.Fatal(err)
			}
		}
		epoch, err := primary.SetSeries(chart.Series{Symbol: "SAMPLE", Interval: "1d"}, bars)
		must(err)
		// Current guide's distinct definition and instance IDs.
		def, err := chart.NewEMA(12, 26)
		must(err)
		must(primary.RegisterIndicator("EMA-HOST", def))
		must(primary.AddPane(chart.PaneOptions{ID: "study", Label: "Study"}))
		must(primary.AddIndicator("ema-host", "EMA-HOST", "study"))
		// Independent Y axis for the comparison series.
		must(primary.AddAxis(chart.PricePane, chart.AxisOptions{ID: "left", Side: chart.AxisLeft, Mode: chart.ScaleLinear}))
		compare := append([]chart.Bar(nil), bars...)
		for i := range compare {
			compare[i].Open *= 40
			compare[i].High *= 40
			compare[i].Low *= 40
			compare[i].Close *= 40
		}
		must(primary.AddCompareSeries("compare", chart.PricePane, "left", chart.AlignExact, core.RGBA(0x38bc95, 1), "Index", compare))
		must(primary.SetAxisMode(chart.PricePane, "left", chart.ScalePercent))
		must(primary.SetAxisManualScale(chart.PricePane, "left", nil))
		must(primary.SetTooltipMode(chart.TooltipNone))
		must(primary.RegisterOverlay(riskRewardSpec{}))
		last := bars[len(bars)-1]
		must(primary.UpdateSeries(epoch, last))
		return primary.View()
	}, nsgotest.Size(1280, 720))
	app.Settle()
	var start, end core.Point
	app.Post(func() {
		primary.ZoomAt(60, 1)
		if _, ok := primary.IndicatorValue("ema-host", bars[119].Timestamp, 0); !ok {
			t.Fatal("indicator missing")
		}
		if err := primary.RemovePane("study"); !errors.Is(err, chart.ErrPane) {
			t.Fatalf("active series deletion should fail, got %v", err)
		}
		if err := primary.RemoveAxis(chart.PricePane, "left"); !errors.Is(err, chart.ErrAxis) {
			t.Fatalf("active compare deletion should fail, got %v", err)
		}
		primary.SetTool(chart.ToolDrawing, chart.OverlayTrendLine)
		if primary.ActiveDrawingKind() != chart.OverlayTrendLine {
			t.Fatal("documented SetTool failed")
		}
		primary.SetTool(chart.ToolIdle, "")
		points := []chart.Anchor{{Timestamp: bars[80].Timestamp, Value: bars[80].Low}, {Timestamp: bars[100].Timestamp, Value: bars[100].High}}
		if err := primary.AddOverlay(chart.Overlay{ID: "rr", Kind: "host_risk_reward", Pane: chart.PricePane, Points: points, Props: json.RawMessage(`{"ratio":2}`)}); err != nil {
			t.Fatal(err)
		}
		if err := primary.AddOverlay(chart.Overlay{ID: "study-line", Kind: chart.OverlayHorizontalLine, Pane: "study", Points: []chart.Anchor{{Timestamp: bars[100].Timestamp, Value: bars[100].Close}}}); err != nil {
			t.Fatal(err)
		}
		p0, ok0 := primary.DataToScreen(chart.DataPoint{Pane: chart.PricePane, Timestamp: points[0].Timestamp, Value: points[0].Value})
		p1, ok1 := primary.DataToScreen(chart.DataPoint{Pane: chart.PricePane, Timestamp: points[1].Timestamp, Value: points[1].Value})
		if !ok0 || !ok1 {
			t.Fatal("missing coordinate")
		}
		start = core.Point{X: core.Points((p0.X + p1.X) / 2), Y: core.Points((p0.Y + p1.Y) / 2)}
		end = core.Point{X: start.X + core.Points((p1.X-p0.X)*3/20), Y: start.Y}
	})
	app.Settle()
	app.MouseDownAt("id:docs-flow", start, core.MouseButtonLeft)
	app.HoverAt("id:docs-flow", end)
	app.MouseUpAt("id:docs-flow", end, core.MouseButtonLeft)
	app.Post(func() {
		doc := primary.SnapshotOverlays()
		if got := doc.Overlays[0].Points[0].Timestamp; got != bars[83].Timestamp {
			t.Fatalf("plugin drag timestamp=%d want %d", got, bars[83].Timestamp)
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		primary.ClearOverlays()
		var restored chart.OverlayDocument
		if err := json.Unmarshal(raw, &restored); err != nil {
			t.Fatal(err)
		}
		if err := primary.RestoreOverlays(restored); err != nil {
			t.Fatal(err)
		}
		legacy := restored
		legacy.Version = 1
		if err := primary.RestoreOverlays(legacy); !errors.Is(err, chart.ErrInvalidDocument) {
			t.Fatalf("version 1: %v", err)
		}
		if err := primary.RestoreOverlays(chart.OverlayDocument{Version: 2}); !errors.Is(err, chart.ErrInvalidDocument) {
			t.Fatalf("missing overlays: %v", err)
		}
		actual, err := json.Marshal(primary.SnapshotOverlays())
		if err != nil || !bytes.Equal(raw, actual) {
			t.Fatal("restore and reject operations did not preserve valid v2 data")
		}
		if !primary.RemoveIndicator("ema-host") {
			t.Fatal("indicator removal failed")
		}
		if err := primary.RemovePane("study"); err != nil {
			t.Fatal(err)
		}
		after := primary.SnapshotOverlays()
		if len(after.Overlays) != 1 || after.Overlays[0].ID != "rr" {
			t.Fatalf("pane removal did not cascade: %+v", after)
		}
		if !primary.RemoveCompareSeries("compare") {
			t.Fatal("compare removal failed")
		}
		if err := primary.RemoveAxis(chart.PricePane, "left"); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := primary.ExportPNG(&out, chart.ExportOptions{Width: 800, Height: 500, PixelRatio: 1.5}); err != nil {
			t.Fatal(err)
		}
		im, err := png.Decode(&out)
		if err != nil {
			t.Fatal(err)
		}
		if im.Bounds().Dx() != 1200 || im.Bounds().Dy() != 750 {
			t.Fatalf("PNG dims=%v", im.Bounds())
		}
	})
	app.Settle()
}

// Compile the actual README snippet rather than a second, potentially stale
// copy. The external module supplies the public dependency via its replace.
func TestReadmeMinimalExampleCompiles(t *testing.T) {
	raw, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	// A native Windows checkout may use CRLF; Markdown fences have the same semantics.
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	_, rest, ok := bytes.Cut(raw, []byte("## 最小可运行示例"))
	if !ok {
		t.Fatal("README minimal example heading missing")
	}
	_, rest, ok = bytes.Cut(rest, []byte("```go\n"))
	if !ok {
		t.Fatal("README example opening fence missing")
	}
	src, _, ok := bytes.Cut(rest, []byte("\n```"))
	if !ok {
		t.Fatal("README example closing fence missing")
	}
	temp := t.TempDir()
	path := filepath.Join(temp, "main.go")
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(temp, "example.exe"), path)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("documented minimal program failed to compile: %v\n%s", err, out)
	}
}
