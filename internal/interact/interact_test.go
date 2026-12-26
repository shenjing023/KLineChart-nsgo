package interact

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

type fakeClock struct {
	now time.Time
}

func (f *fakeClock) Now() time.Time          { return f.now }
func (f *fakeClock) Advance(d time.Duration) { f.now = f.now.Add(d) }

func makeInteractFixture(t *testing.T, n int) (*data.Store, *scene.Model, scene.Viewport, FrameContext) {
	t.Helper()
	bars := make([]data.Bar, n)
	for i := range bars {
		p := 100 + math.Sin(float64(i)/10)*5
		bars[i] = data.Bar{
			Timestamp: 1_790_000_000_000 + int64(i)*60_000,
			Open:      p,
			High:      p + 2,
			Low:       p - 2,
			Close:     p + 0.5,
			Volume:    1000 + float64(i)*10,
		}
	}
	var store data.Store
	if err := store.Replace(bars); err != nil {
		t.Fatal(err)
	}
	model := scene.DefaultStockPreset(2)
	var vp scene.Viewport
	vp.Reset(n)
	vp.SetRightOffset(20)
	vp.Resize(1210)
	layout := model.Layout(1280, 720, vp)
	scales := model.ComputeScales(&store, nil, layout, layout.Time.Visible())
	ctx := FrameContext{
		Layout:    layout,
		Scales:    scales,
		Primary:   &store,
		Pixel:     gfx.NewPixelAlign(1, 0),
		Precision: 2,
		Accent:    gfx.RGB(0x73, 0xb7, 0xfa),
		BGColor:   gfx.RGB(0x10, 0x17, 0x22),
		HasPaneAxis: func(pane scene.PaneID, axis scene.AxisID) bool {
			for _, p := range model.Panes() {
				if p.ID != pane {
					continue
				}
				for _, a := range p.Axes {
					if a.ID == axis {
						return true
					}
				}
			}
			return false
		},
	}
	return &store, model, vp, ctx
}

func TestOrthogonalHSMDraftPreservedAcrossViewportPan(t *testing.T) {
	_, _, _, ctx := makeInteractFixture(t, 200)
	clk := &fakeClock{now: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)}
	ctrl := NewController(nil, clk)

	ctrl.SetTool(ToolDrawing, KindTrendLine)
	p1 := gfx.Point{X: 300, Y: 200}
	ctrl.OnMouseDown(ctx, p1, Modifiers{})
	ctrl.OnMouseUp(ctx, p1, Modifiers{})

	if _, ok := ctrl.Draft(); !ok {
		t.Fatal("expected active TrendLine draft after point 1")
	}

	// Drag across viewport (> 6 pt) while in draft step 1 -> must pan WITHOUT losing draft!
	dragStart := gfx.Point{X: 400, Y: 200}
	ctrl.OnMouseDown(ctx, dragStart, Modifiers{})
	rPan := ctrl.OnMouseMove(ctx, gfx.Point{X: 430, Y: 200}, true, Modifiers{})
	if ctrl.Gesture() != GestureViewportPan || rPan.PanDeltaBars == 0 {
		t.Fatalf("expected GestureViewportPan with pan delta, got gesture=%v delta=%v", ctrl.Gesture(), rPan.PanDeltaBars)
	}
	rUp := ctrl.OnMouseUp(ctx, gfx.Point{X: 430, Y: 200}, Modifiers{})
	if !rUp.PanFinished {
		t.Fatal("expected PanFinished on mouse up")
	}
	if _, ok := ctrl.Draft(); !ok || ctrl.ToolMode() != ToolDrawing {
		t.Fatal("viewport pan unexpectedly cancelled TrendLine draft")
	}

	// Now click point 2 to commit the TrendLine.
	p2 := gfx.Point{X: 520, Y: 160}
	ctrl.OnMouseDown(ctx, p2, Modifiers{})
	rCommit := ctrl.OnMouseUp(ctx, p2, Modifiers{})
	if !rCommit.MetaChanged || ctrl.Store().Len() != 1 || ctrl.ToolMode() != ToolIdle {
		t.Fatalf("failed to commit TrendLine after pan: len=%d tool=%v", ctrl.Store().Len(), ctrl.ToolMode())
	}
}

func TestFocusLossAndEscapeGestureConsumed(t *testing.T) {
	_, _, _, ctx := makeInteractFixture(t, 200)
	clk := &fakeClock{now: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)}
	ctrl := NewController(nil, clk)

	// Start box zoom drag then interrupt with Escape -> must enter GestureConsumed.
	ctrl.SetTool(ToolBoxZoom, "")
	ctrl.OnMouseDown(ctx, gfx.Point{X: 200, Y: 200}, Modifiers{Shift: true, Ctrl: true})
	ctrl.OnMouseMove(ctx, gfx.Point{X: 260, Y: 220}, true, Modifiers{Shift: true, Ctrl: true})
	if ctrl.Gesture() != GestureBoxZoomDrag {
		t.Fatalf("gesture = %v, want GestureBoxZoomDrag", ctrl.Gesture())
	}
	ctrl.OnKeyDown("Escape", Modifiers{})
	if ctrl.Gesture() != GestureConsumed || ctrl.BoxZoom().Active {
		t.Fatalf("Escape mid-drag should enter GestureConsumed and cancel box zoom, got gesture=%v box=%+v", ctrl.Gesture(), ctrl.BoxZoom())
	}
	// Subsequent mouse move/up must be swallowed.
	rUp := ctrl.OnMouseUp(ctx, gfx.Point{X: 300, Y: 220}, Modifiers{})
	if rUp.FocusRange != nil || ctrl.Gesture() != GestureNone {
		t.Fatalf("GestureConsumed did not absorb MouseUp cleanly: focus=%v gesture=%v", rUp.FocusRange, ctrl.Gesture())
	}

	// Test Alt+Tab / OnBlur clears stuck Shift/Ctrl and rolls back pan.
	ctrl.OnMouseDown(ctx, gfx.Point{X: 300, Y: 200}, Modifiers{Ctrl: true})
	ctrl.OnMouseMove(ctx, gfx.Point{X: 330, Y: 200}, true, Modifiers{Shift: true, Ctrl: true})
	rBlur := ctrl.OnBlur()
	if !rBlur.PanFinished || ctrl.ShiftHeld() || ctrl.CtrlHeld() || ctrl.Gesture() != GestureNone {
		t.Fatalf("OnBlur failed to clear modifiers/gesture: panFin=%v shift=%v ctrl=%v gesture=%v",
			rBlur.PanFinished, ctrl.ShiftHeld(), ctrl.CtrlHeld(), ctrl.Gesture())
	}
}

func TestClockDeterministicAxisDoubleClickAndWheelDebounce(t *testing.T) {
	_, _, _, ctx := makeInteractFixture(t, 200)
	clk := &fakeClock{now: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)}
	ctrl := NewController(nil, clk)

	// Right axis double-click within 350ms triggers ResetManualScale.
	axisPt := gfx.Point{X: ctx.Layout.PlotRight() + 20, Y: 200}
	r1 := ctrl.OnMouseDown(ctx, axisPt, Modifiers{})
	ctrl.OnMouseUp(ctx, axisPt, Modifiers{})
	if r1.ResetManualScale != nil {
		t.Fatal("first axis click should not reset manual scale")
	}
	clk.Advance(200 * time.Millisecond)
	r2 := ctrl.OnMouseDown(ctx, axisPt, Modifiers{})
	if r2.ResetManualScale == nil {
		t.Fatal("second axis click within 350ms should trigger ResetManualScale")
	}

	// Wheel history-edge debounce (200ms) with zero time.Sleep.
	var vp scene.Viewport
	vp.Reset(200)
	vp.Resize(1210)
	vp.Pan(-200) // scroll to oldest bar (vis.From == 0)
	model := scene.DefaultStockPreset(2)
	ctx.Layout = model.Layout(1280, 720, vp)
	w1 := ctrl.OnWheel(ctx, gfx.Point{X: 300, Y: 200}, -30, 0, 1.0, Modifiers{})
	if !w1.RequestHistory {
		t.Fatal("first wheel at left edge should request history")
	}
	clk.Advance(100 * time.Millisecond)
	w2 := ctrl.OnWheel(ctx, gfx.Point{X: 300, Y: 200}, -30, 0, 1.0, Modifiers{})
	if w2.RequestHistory {
		t.Fatal("wheel within 200ms debounce window should not re-request history")
	}
	clk.Advance(150 * time.Millisecond)
	w3 := ctrl.OnWheel(ctx, gfx.Point{X: 300, Y: 200}, -30, 0, 1.0, Modifiers{})
	if !w3.RequestHistory {
		t.Fatal("wheel after 200ms debounce window should request history again")
	}
}

func TestFutureWhitespaceAnchorHitTestNotFiltered(t *testing.T) {
	store, model, vp, ctx := makeInteractFixture(t, 120)
	// Place a TrendLine anchored at bar 0 with OffsetBars=125 (lands in future whitespace beyond bar 119!),
	// then zoom/pan so bar 0 is scrolled OFF the left edge while the future zone is visible!
	vp.Zoom(12, 1210)
	ctx.Layout = model.Layout(1280, 720, vp)
	ctx.Scales = model.ComputeScales(store, nil, ctx.Layout, ctx.Layout.Time.Visible())

	ctrl := NewController(nil, nil)
	ov := Overlay{
		ID:   "future-line",
		Kind: KindTrendLine,
		Pane: scene.PricePane,
		Axis: scene.DefaultAxis,
		Points: []scene.Anchor{
			{Timestamp: store.Timestamp(0), OffsetBars: 122, Value: 100},
			{Timestamp: store.Timestamp(0), OffsetBars: 128, Value: 101},
		},
	}
	if err := ctrl.Store().Add(ov, ctrl.Registry(), ctx.HasPaneAxis); err != nil {
		t.Fatalf("Add future overlay failed: %v", err)
	}
	frame, ok := ctrl.frameFor(ctx, scene.PricePane, scene.DefaultAxis)
	if !ok {
		t.Fatal("frameFor failed")
	}
	p0, ok := frame.AnchorToScreen(ov.Points[0])
	if !ok {
		t.Fatal("AnchorToScreen failed for future offset anchor")
	}
	hit := ctrl.HitTest(ctx, p0)
	if hit.Kind != HitOverlayHandle || hit.OverlayID != "future-line" || hit.Handle != 0 {
		t.Fatalf("future anchor HitTest was wrongly filtered: got %+v", hit)
	}
}

func TestOverlayDocumentVersion2AtomicRejectAndPrunePaneUndo(t *testing.T) {
	store, model, _, ctx := makeInteractFixture(t, 100)
	if err := model.AddPane(scene.PaneSpec{ID: "macd", Label: "MACD"}); err != nil {
		t.Fatal(err)
	}
	ctrl := NewController(nil, nil)
	validOv := Overlay{
		ID:   "ov-keep",
		Kind: KindHorizontalLine,
		Pane: scene.PricePane,
		Axis: scene.DefaultAxis,
		Points: []scene.Anchor{
			{Timestamp: store.Timestamp(50), Value: 101.5},
		},
		Props: json.RawMessage(`{"tag":"support"}`),
	}
	if err := ctrl.Store().Add(validOv, ctrl.Registry(), ctx.HasPaneAxis); err != nil {
		t.Fatal(err)
	}

	// Version 1 document must be rejected atomically without altering existing overlays.
	v1Doc := OverlayDocument{Version: 1, Symbol: "600519.SH", Overlays: []Overlay{validOv}}
	if err := ctrl.Store().Restore(v1Doc, "600519.SH", ctrl.Registry(), ctx.HasPaneAxis); err != ErrInvalidDocument {
		t.Fatalf("Restore v1 err = %v, want ErrInvalidDocument", err)
	}
	// Cross-symbol mismatch must be rejected atomically.
	crossSym := ctrl.Store().Snapshot("000001.SZ", "1d")
	if err := ctrl.Store().Restore(crossSym, "600519.SH", ctrl.Registry(), ctx.HasPaneAxis); err != ErrInvalidDocument {
		t.Fatalf("Restore cross-symbol err = %v, want ErrInvalidDocument", err)
	}
	// Invalid OffsetBars must be rejected atomically.
	badOffset := OverlayDocument{
		Version: 2,
		Overlays: []Overlay{{
			ID:     "bad",
			Kind:   KindHorizontalLine,
			Pane:   scene.PricePane,
			Points: []scene.Anchor{{Timestamp: store.Timestamp(10), OffsetBars: scene.MaxOffsetBars + 1, Value: 100}},
		}},
	}
	if err := ctrl.Store().Restore(badOffset, "", ctrl.Registry(), ctx.HasPaneAxis); err != ErrInvalidDocument {
		t.Fatalf("Restore bad offset err = %v, want ErrInvalidDocument", err)
	}
	if ctrl.Store().Len() != 1 {
		t.Fatalf("atomic rejection mutated existing overlays: len=%d", ctrl.Store().Len())
	}

	// PrunePane must purge undo history so Ctrl+Z cannot resurrect overlays on removed pane.
	macdOv := Overlay{
		ID:     "ov-macd",
		Kind:   KindHorizontalLine,
		Pane:   "macd",
		Axis:   scene.DefaultAxis,
		Points: []scene.Anchor{{Timestamp: store.Timestamp(20), Value: 0.5}},
	}
	if err := ctrl.Store().Add(macdOv, ctrl.Registry(), ctx.HasPaneAxis); err != nil {
		t.Fatal(err)
	}
	ctrl.Store().PrunePane("macd")
	if ctrl.Store().Len() != 1 {
		t.Fatalf("PrunePane did not remove macd overlay: len=%d", ctrl.Store().Len())
	}
	// Undo should undo validOv (not resurrect macdOv), and Redo should never restore macdOv.
	ctrl.Store().Undo()
	ctrl.Store().Redo()
	if _, exists := ctrl.Store().Get("ov-macd"); exists {
		t.Fatal("Undo/Redo resurrected pruned pane overlay")
	}
}

func TestMeasureStatsUsesStoreRangeAgg(t *testing.T) {
	store, _, _, _ := makeInteractFixture(t, 100)
	m := MeasureState{
		Visible: true,
		Pane:    scene.PricePane,
		Axis:    scene.DefaultAxis,
		Start:   scene.Anchor{Timestamp: store.Timestamp(10), Value: 100},
		End:     scene.Anchor{Timestamp: store.Timestamp(20), Value: 110},
	}
	stats, ok := ComputeMeasureStats(store, m)
	if !ok {
		t.Fatal("ComputeMeasureStats failed")
	}
	wantVol := store.RangeAgg(10, 21).SumVolume
	if stats.BarCount != 11 || stats.PriceDelta != 10 || math.Abs(stats.PercentChange-10) > 1e-9 || stats.SumVolume != wantVol {
		t.Fatalf("unexpected MeasureStats: %+v (want vol=%v)", stats, wantVol)
	}
}

func TestCoWUndoZOrderCrossPaneRejectRestoreUndoAndBudget(t *testing.T) {
	store, model, _, ctx := makeInteractFixture(t, 100)
	if err := model.AddPane(scene.PaneSpec{ID: "sub", Label: "Sub"}); err != nil {
		t.Fatal(err)
	}
	ctrl := NewController(nil, nil)
	mk := func(id string, pane scene.PaneID, val float64) Overlay {
		return Overlay{
			ID:     id,
			Kind:   KindHorizontalLine,
			Pane:   pane,
			Axis:   scene.DefaultAxis,
			Points: []scene.Anchor{{Timestamp: store.Timestamp(20), Value: val}},
		}
	}

	// B1: z-order preserved when Remove(B) is followed by PrunePane("sub") and Undo().
	_ = ctrl.Store().Add(mk("A", "sub", 10), ctrl.Registry(), ctx.HasPaneAxis)
	_ = ctrl.Store().Add(mk("B", scene.PricePane, 100), ctrl.Registry(), ctx.HasPaneAxis)
	_ = ctrl.Store().Add(mk("C", scene.PricePane, 105), ctrl.Registry(), ctx.HasPaneAxis)
	ctrl.Store().Remove("B")
	ctrl.Store().PrunePane("sub")
	if !ctrl.Store().Undo() {
		t.Fatal("expected Undo to restore B")
	}
	items := ctrl.Store().Items()
	if len(items) != 2 || items[0].ID != "B" || items[1].ID != "C" {
		t.Fatalf("z-order inverted after PrunePane+Undo: got %+v, want [B, C]", items)
	}

	// B2 / Decision 3: Update rejects migrating Pane or Axis.
	moved := items[0]
	moved.Pane = "sub"
	if err := ctrl.Store().Update(moved, ctrl.Registry(), ctx.HasPaneAxis); err != ErrOverlay {
		t.Fatalf("cross-pane Update err = %v, want ErrOverlay", err)
	}

	// Decision 2: RestoreOverlays is undoable; mid-drag restore rolls back drag first.
	doc := OverlayDocument{
		Version:  OverlayDocumentVersion,
		Overlays: []Overlay{mk("R1", scene.PricePane, 111)},
	}
	// Simulate an active drag on B before RestoreOverlays.
	ctrl.gesture = GestureOverlayDrag
	ctrl.drag = dragSession{startOv: items[0], overlayMoved: true}
	preview := items[0].Clone()
	preview.Points[0].Value = 999
	ctrl.Store().PreviewReplace(preview)
	if _, err := ctrl.RestoreOverlays(doc, "", ctx.HasPaneAxis); err != nil {
		t.Fatalf("RestoreOverlays failed: %v", err)
	}
	if !ctrl.Store().CanUndo() || ctrl.Store().Len() != 1 {
		t.Fatalf("RestoreOverlays should push 1 undo step: len=%d canUndo=%v", ctrl.Store().Len(), ctrl.Store().CanUndo())
	}
	if !ctrl.Store().Undo() {
		t.Fatal("Undo after RestoreOverlays failed")
	}
	gotB, ok := ctrl.Store().Get("B")
	if !ok || gotB.Points[0].Value != 100 {
		t.Fatalf("Undo after mid-drag RestoreOverlays leaked preview value: got %+v, want 100", gotB)
	}

	// Empty-over-empty Restore is an idempotent no-op.
	emptyCtrl := NewController(nil, nil)
	if _, err := emptyCtrl.RestoreOverlays(OverlayDocument{Version: OverlayDocumentVersion, Overlays: []Overlay{}}, "", ctx.HasPaneAxis); err != nil {
		t.Fatal(err)
	}
	if emptyCtrl.Store().CanUndo() {
		t.Fatal("empty-over-empty RestoreOverlays should not push undo step")
	}

	// 4 MiB byte budget evicts oldest history steps when repeated large restores exceed MaxUndoBytes.
	bigProps := json.RawMessage(`"` + string(make([]byte, 12*1024)) + `"`)
	for i := 1; i < len(bigProps)-1; i++ {
		bigProps[i] = 'a'
	}
	budgetCtrl := NewController(nil, nil)
	for step := range 20 {
		ovs := make([]Overlay, 40)
		for j := range ovs {
			ov := mk(string(rune('A'+j/26))+string(rune('a'+j%26)), scene.PricePane, float64(100+step))
			p := append(json.RawMessage(nil), bigProps...)
			p[1] = byte('a' + (step % 26))
			ov.Props = p
			ovs[j] = ov
		}
		if _, err := budgetCtrl.RestoreOverlays(OverlayDocument{Version: OverlayDocumentVersion, Overlays: ovs}, "", ctx.HasPaneAxis); err != nil {
			t.Fatal(err)
		}
	}
	if got := budgetCtrl.Store().retainedHistoryBytes(); got > MaxUndoBytes {
		t.Fatalf("retainedHistoryBytes = %d exceeds MaxUndoBytes (%d)", got, MaxUndoBytes)
	}
	if !budgetCtrl.Store().CanUndo() {
		t.Fatal("budget eviction must retain at least 1 undo step")
	}
}

func TestInteractFixesPinZeroAxisDragCursorSilenceAndZeroSnap(t *testing.T) {
	store, model, vp, _ := makeInteractFixture(t, 100)
	if err := model.AddPane(scene.PaneSpec{ID: "pin", Label: "PinZero"}); err != nil {
		t.Fatal(err)
	}
	if err := model.AddAxis("pin", scene.AxisSpec{ID: "left", Side: scene.AxisLeft, Mode: scene.ScaleLinear, PinZero: true}); err != nil {
		t.Fatal(err)
	}
	layout := model.Layout(1000, 600, vp)
	scales := model.ComputeScales(store, nil, layout, layout.Time.Visible())
	scales[scene.AxisKey{Pane: "pin", Axis: "left"}] = scene.PriceScale{Low: 0, High: 50, Mode: scene.ScaleLinear}
	ctx := FrameContext{
		Layout:      layout,
		Scales:      scales,
		Primary:     store,
		Pixel:       gfx.NewPixelAlign(1, 0),
		Precision:   2,
		HasPaneAxis: model.HasPaneAxis,
	}
	ctrl := NewController(nil, nil)

	// B5: Moving outside plot while cursor is already hidden must not emit DirtyCursor.
	resOut := ctrl.OnMouseMove(ctx, gfx.Point{X: -5, Y: -5}, false, Modifiers{})
	if resOut.CursorHidden || resOut.Dirty.Has(gfx.DirtyCursor) {
		t.Fatalf("already-hidden cursor emitted redundant DirtyCursor: %+v", resOut)
	}

	// B4: Axis drag on custom PinZero axis keeps Low pinned at 0.
	pinPane, ok := layout.PaneByID("pin")
	if !ok {
		t.Fatal("missing pin pane")
	}
	midY := (pinPane.Top + pinPane.Bottom) / 2
	ctrl.OnMouseDown(ctx, gfx.Point{X: 10, Y: midY}, Modifiers{})
	resDrag := ctrl.OnMouseMove(ctx, gfx.Point{X: 10, Y: midY + 40}, true, Modifiers{})
	if resDrag.SetManualScale == nil || resDrag.SetManualScale.Bounds.Low != 0 {
		t.Fatalf("PinZero axis drag did not keep Low==0: %+v", resDrag.SetManualScale)
	}

	// B3: defaultApplyDrag accepts valid zero-timestamp, zero-value snap.
	zeroStore := &data.Store{}
	_ = zeroStore.Replace([]data.Bar{
		{Timestamp: -60_000, Open: 0, High: 1, Low: 0, Close: 0, Volume: 10},
		{Timestamp: 0, Open: 0, High: 1, Low: 0, Close: 0, Volume: 10},
	})
	var zvp scene.Viewport
	zvp.Reset(2)
	zm := scene.DefaultStockPreset(2)
	zl := zm.Layout(600, 400, zvp)
	zsc := zm.ComputeScales(zeroStore, nil, zl, zl.Time.Visible())
	zp, _ := zl.PaneByID(scene.PricePane)
	frame := OverlayFrame{
		Layout:  zl,
		Pane:    zp,
		Axis:    zp.Axes[0],
		Scale:   zsc[scene.AxisKey{Pane: scene.PricePane, Axis: scene.DefaultAxis}],
		Primary: zeroStore,
		Pixel:   gfx.NewPixelAlign(1, 0),
		Magnet:  MagnetStrong,
	}
	ov := Overlay{
		ID:     "z1",
		Kind:   KindHorizontalLine,
		Pane:   scene.PricePane,
		Axis:   scene.DefaultAxis,
		Points: []scene.Anchor{{Timestamp: -60_000, Value: 1}},
	}
	targetX := zl.PlotLeft + zl.Time.Center(1)
	targetY := frame.Scale.Y(0, frame.Axis.Top, frame.Axis.Bottom)
	updated, snap := (defaultDrag{}).ApplyDrag(ov, frame, 0, ov, gfx.Point{X: targetX, Y: targetY}, gfx.Point{X: targetX, Y: targetY})
	if !snap.Valid || updated.Points[0].Timestamp != 0 || updated.Points[0].Value != 0 {
		t.Fatalf("zero timestamp/value drag failed: snap=%+v updated=%+v", snap, updated.Points[0])
	}
}

func TestCachedHitMatchesBruteForce(t *testing.T) {
	store, m, vp, ctx := makeInteractFixture(t, 400)
	ctrl := NewController(nil, nil)
	kinds := ctrl.Registry().Kinds()
	for i := 0; i < 128; i++ {
		k := kinds[i%len(kinds)]
		spec, _ := ctrl.Registry().Get(k)
		ov := Overlay{ID: fmt.Sprintf("ov-%d", i), Kind: k, Text: "label", Hidden: i%17 == 0, Locked: i%13 == 0}
		for j := 0; j < spec.MinPoints(); j++ {
			idx := 250 + (i*13+j*9)%150
			ov.Points = append(ov.Points, scene.Anchor{Timestamp: store.Timestamp(idx), Value: 96 + float64((i*7+j*3)%13)})
		}
		if err := ctrl.Store().Add(ov, ctrl.Registry(), ctx.HasPaneAxis); err != nil {
			t.Fatal(err)
		}
	}
	for seed := int64(1); seed <= 3; seed++ {
		rng := rand.New(rand.NewSource(seed))
		for i := 0; i < 10000; i++ {
			pt := gfx.Point{X: rng.Float64() * ctx.Layout.Width, Y: rng.Float64() * ctx.Layout.Height}
			a, b := ctrl.HitTest(ctx, pt), ctrl.hitTest(ctx, pt, false)
			if a != b {
				t.Fatalf("seed=%d point=%+v cached=%+v raw=%+v", seed, pt, a, b)
			}
		}
		last := store.Bar(store.Len() - 1)
		last.Volume++
		if _, _, err := store.Update(last); err != nil {
			t.Fatal(err)
		}
		vp.SetRightOffset(float64(seed * 7))
		ctx.Layout = m.Layout(1280, 720, vp)
		ctx.Scales = m.ComputeScales(store, nil, ctx.Layout, ctx.Layout.Time.Visible())
	}
}

func TestUndoBudgetAfterLargeRestoreUndoRedo(t *testing.T) {
	store, _, _, ctx := makeInteractFixture(t, 10)
	ctrl := NewController(nil, nil)
	doc := OverlayDocument{Version: OverlayDocumentVersion, Overlays: make([]Overlay, 300)}
	for i := range doc.Overlays {
		doc.Overlays[i] = Overlay{ID: fmt.Sprint(i), Kind: KindHorizontalLine, Points: []scene.Anchor{{Timestamp: store.Timestamp(0), Value: 100}}, Props: json.RawMessage("\"" + strings.Repeat("x", MaxOverlayPropsBytes-2) + "\"")}
	}
	if err := ctrl.Store().Restore(doc, "", ctrl.Registry(), ctx.HasPaneAxis); err != nil {
		t.Fatal(err)
	}
	if !ctrl.Store().Undo() {
		t.Fatal("restore to empty should still be undoable")
	}
	if n := ctrl.Store().retainedHistoryBytes(); n > MaxUndoBytes {
		t.Fatalf("undo budget: %d", n)
	}
	if ctrl.Store().CanRedo() {
		t.Fatal("oversized inactive snapshot should be discarded")
	}
	if err := ctrl.Store().Restore(doc, "", ctrl.Registry(), ctx.HasPaneAxis); err != nil {
		t.Fatal(err)
	}
	if !ctrl.Store().Clear() {
		t.Fatal("clear failed")
	}
	if n := ctrl.Store().retainedHistoryBytes(); n > MaxUndoBytes {
		t.Fatalf("clear budget: %d", n)
	}
}

func TestHistoryAccountingMatchesExact(t *testing.T) {
	store, _, _, ctx := makeInteractFixture(t, 100)
	ctrl := NewController(nil, nil)
	s := ctrl.Store()
	rng := rand.New(rand.NewSource(91))
	for i := 0; i < 1000; i++ {
		switch rng.Intn(7) {
		case 0:
			_ = s.Add(Overlay{ID: fmt.Sprint(i), Kind: KindHorizontalLine, Points: []scene.Anchor{{Timestamp: store.Timestamp(0), Value: 100}}}, ctrl.Registry(), ctx.HasPaneAxis)
		case 1:
			if s.Len() > 0 {
				ov := s.Items()[0]
				ov.Points[0].Value++
				_ = s.Update(ov, ctrl.Registry(), ctx.HasPaneAxis)
			}
		case 2:
			s.Undo()
		case 3:
			s.Redo()
		case 4:
			if s.Len() > 0 {
				s.Remove(s.Items()[0].ID)
			}
		case 5:
			if s.Len() > 0 {
				ov := s.Items()[0]
				ov.Points[0].Value++
				s.PreviewReplace(ov)
			}
		case 6:
			s.Clear()
		}
		if a, b := s.inactiveBytes(), s.retainedHistoryBytes(); a != b || a > MaxUndoBytes {
			t.Fatalf("step %d accounting=%d exact=%d", i, a, b)
		}
	}
}

func TestOverlayColdLookupAndIndependentGeometryInvalidation(t *testing.T) {
	store, m, vp, ctx := makeInteractFixture(t, 400)
	ctrl := NewController(nil, nil)
	for i := range 8 {
		if err := ctrl.Store().Add(Overlay{ID: fmt.Sprint(i), Kind: KindTrendLine, Points: []scene.Anchor{{Timestamp: store.Timestamp(300 + i), Value: 99}, {Timestamp: store.Timestamp(310 + i), Value: 102}}}, ctrl.Registry(), ctx.HasPaneAxis); err != nil {
			t.Fatal(err)
		}
	}
	pane := ctx.Layout.Panes[0]
	pt := gfx.Point{X: ctx.Layout.PlotLeft + ctx.Layout.PlotWidth/2, Y: (pane.Top + pane.Bottom) / 2}
	raw := ctrl.hitTest(ctx, pt, false)
	if got := ctrl.HitTest(ctx, pt); got != raw || len(ctrl.hitCache.entries) != 0 {
		t.Fatalf("first isolated lookup must remain raw: %+v vs %+v; entries=%d", got, raw, len(ctrl.hitCache.entries))
	}
	if got := ctrl.HitTest(ctx, pt); got != raw || len(ctrl.hitCache.entries) != 8 || len(ctrl.hitCache.frames) != 1 {
		t.Fatalf("second lookup must build shared axis cache: %+v vs %+v; entries=%d frames=%d", got, raw, len(ctrl.hitCache.entries), len(ctrl.hitCache.frames))
	}
	prior := ctrl.hitCache.entries[0].resolved
	vp.SetRightOffset(15)
	ctx.Layout = m.Layout(1280, 720, vp)
	ctx.Scales = m.ComputeScales(store, nil, ctx.Layout, ctx.Layout.Time.Visible())
	if got, want := ctrl.HitTest(ctx, pt), ctrl.hitTest(ctx, pt, false); got != want {
		t.Fatalf("geometry invalidation changed hit: %+v vs %+v", got, want)
	}
	post := ctrl.hitCache.entries[0].resolved
	if prior.indices != post.indices || prior.indexValid != post.indexValid || prior.anchors != post.anchors {
		t.Fatal("viewport change invalidated exact timeline resolution")
	}
	if prior.screen == post.screen {
		t.Fatal("viewport change failed to refresh screen projection")
	}
}

// boundaryDragSpec exercises a registered plugin that can return a legal preview
// followed by an invalid identity/coordinate-space change during the same drag.
type boundaryDragSpec struct{ mutate func(*Overlay) }

func (*boundaryDragSpec) Kind() string                                               { return "test-boundary-drag" }
func (*boundaryDragSpec) MinPoints() int                                             { return 2 }
func (*boundaryDragSpec) MaxPoints() int                                             { return 2 }
func (*boundaryDragSpec) UnboundedTime() bool                                        { return false }
func (*boundaryDragSpec) Paint(gfx.Painter, Overlay, OverlayFrame, bool, bool, bool) {}
func (*boundaryDragSpec) HitTest(ov Overlay, f OverlayFrame, pt gfx.Point) (int, bool) {
	p, ok := f.AnchorToScreen(ov.Points[0])
	return 0, ok && math.Hypot(p.X-pt.X, p.Y-pt.Y) <= 8
}
func (s *boundaryDragSpec) ApplyDrag(_ Overlay, _ OverlayFrame, _ int, start Overlay, startPt, curPt gfx.Point) (Overlay, SnapResult) {
	next := start.Clone()
	next.Points[0].Value++
	if s.mutate != nil && curPt.X-startPt.X > 10 {
		s.mutate(&next)
	}
	return next, SnapResult{}
}
func TestPluginDragBoundaryRollback(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Overlay)
	}{
		{"pane", func(ov *Overlay) { ov.Pane = scene.VolumePane }},
		{"axis", func(ov *Overlay) { ov.Axis = "left" }},
		{"id", func(ov *Overlay) { ov.ID = "other" }},
		{"kind", func(ov *Overlay) { ov.Kind = KindTrendLine }},
		{"point", func(ov *Overlay) { ov.Points[0].Value = math.NaN() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, _, _, ctx := makeInteractFixture(t, 200)
			originalHas := ctx.HasPaneAxis
			ctx.HasPaneAxis = func(pane scene.PaneID, axis scene.AxisID) bool {
				return originalHas(pane, axis) || pane == scene.PricePane && axis == "left"
			}
			ctrl := NewController(nil, nil)
			spec := &boundaryDragSpec{mutate: tc.mutate}
			if err := ctrl.Registry().Register(spec); err != nil {
				t.Fatal(err)
			}
			ov := Overlay{ID: "p", Kind: spec.Kind(), Pane: scene.PricePane, Axis: scene.DefaultAxis, Points: []scene.Anchor{{Timestamp: store.Timestamp(180), Value: 100}, {Timestamp: store.Timestamp(185), Value: 101}}}
			if err := ctrl.Store().Add(ov, ctrl.Registry(), ctx.HasPaneAxis); err != nil {
				t.Fatal(err)
			}
			frame, _ := ctrl.frameFor(ctx, ov.Pane, ov.Axis)
			p, _ := frame.AnchorToScreen(ov.Points[0])
			before, _ := ctrl.Store().Get("p")
			depth := len(ctrl.Store().undoStack)
			ctrl.OnMouseDown(ctx, p, Modifiers{})
			ctrl.OnMouseMove(ctx, gfx.Point{X: p.X + 5, Y: p.Y}, true, Modifiers{})
			if preview, _ := ctrl.Store().Get("p"); preview.Points[0].Value != 101 || len(ctrl.Store().undoStack) != depth {
				t.Fatalf("legal preview not applied without history: %+v", preview)
			}
			ctrl.OnMouseMove(ctx, gfx.Point{X: p.X + 20, Y: p.Y}, true, Modifiers{})
			if got, _ := ctrl.Store().Get("p"); !reflect.DeepEqual(got, before) || ctrl.Gesture() != GestureConsumed {
				t.Fatalf("illegal preview not rolled back: %+v gesture=%v", got, ctrl.Gesture())
			}
			ctrl.OnMouseMove(ctx, gfx.Point{X: p.X + 2, Y: p.Y}, true, Modifiers{})
			ctrl.OnMouseUp(ctx, gfx.Point{X: p.X + 20, Y: p.Y}, Modifiers{})
			if got, _ := ctrl.Store().Get("p"); !reflect.DeepEqual(got, before) || len(ctrl.Store().undoStack) != depth || ctrl.Store().CanRedo() {
				t.Fatalf("invalid drag committed: %+v depth=%d", got, len(ctrl.Store().undoStack))
			}
			spec.mutate = func(ov *Overlay) { ov.Axis = "" }
			ctrl.OnMouseDown(ctx, p, Modifiers{})
			for i := 0; i < 100; i++ {
				ctrl.OnMouseMove(ctx, gfx.Point{X: p.X + 20 + float64(i%2), Y: p.Y}, true, Modifiers{})
			}
			if len(ctrl.Store().undoStack) != depth {
				t.Fatal("preview added history")
			}
			ctrl.OnMouseUp(ctx, gfx.Point{X: p.X + 20, Y: p.Y}, Modifiers{})
			if len(ctrl.Store().undoStack) != depth+1 || !ctrl.Store().Undo() {
				t.Fatal("legal drag did not create one step")
			}
			if got, _ := ctrl.Store().Get("p"); !reflect.DeepEqual(got, before) {
				t.Fatal("undo changed original")
			}
			if !ctrl.Store().Redo() {
				t.Fatal("redo failed")
			}
			if got, _ := ctrl.Store().Get("p"); got.Axis != scene.DefaultAxis || got.Points[0].Value != 101 {
				t.Fatalf("redo=%+v", got)
			}
		})
	}
}
func TestUpdateOverlayRejectsKindChange(t *testing.T) {
	store, _, _, ctx := makeInteractFixture(t, 200)
	ctrl := NewController(nil, nil)
	ov := Overlay{ID: "o", Kind: KindTrendLine, Pane: scene.PricePane, Axis: scene.DefaultAxis, Points: []scene.Anchor{{Timestamp: store.Timestamp(180), Value: 100}, {Timestamp: store.Timestamp(185), Value: 101}}}
	if err := ctrl.Store().Add(ov, ctrl.Registry(), ctx.HasPaneAxis); err != nil {
		t.Fatal(err)
	}
	before, _ := ctrl.Store().Get("o")
	ov.Kind = KindRectangle
	if err := ctrl.Store().Update(ov, ctrl.Registry(), ctx.HasPaneAxis); err != ErrOverlay {
		t.Fatalf("kind change err=%v", err)
	}
	if got, _ := ctrl.Store().Get("o"); !reflect.DeepEqual(got, before) || len(ctrl.Store().undoStack) != 1 {
		t.Fatal("rejected update modified overlay/history")
	}
}

func TestPointerGestureRequiresPairedLeftPress(t *testing.T) {
	_, _, _, ctx := makeInteractFixture(t, 200)
	ctrl := NewController(nil, nil)
	p := gfx.Point{X: 300, Y: 200}
	ctrl.OnMouseDown(ctx, p, Modifiers{})
	ctrl.OnMouseUp(ctx, p, Modifiers{})
	if got := ctrl.OnMouseMove(ctx, gfx.Point{X: 350, Y: 200}, true, Modifiers{}); got.PanDeltaBars != 0 || ctrl.Gesture() != GestureNone {
		t.Fatalf("external press entering chart started pan: %+v", got)
	}
	ctrl.SetTool(ToolDrawing, KindTrendLine)
	ctrl.OnMouseUp(ctx, p, Modifiers{})
	if _, ok := ctrl.Draft(); ok {
		t.Fatal("unpaired release created drawing")
	}
	ctrl.OnMouseDown(ctx, p, Modifiers{})
	ctrl.OnMouseMove(ctx, gfx.Point{X: p.X + 2, Y: p.Y}, false, Modifiers{})
	ctrl.OnMouseUp(ctx, p, Modifiers{})
	if _, ok := ctrl.Draft(); ok {
		t.Fatal("lost button below threshold placed anchor")
	}
	ctrl.OnMouseDown(ctx, p, Modifiers{})
	ctrl.OnMouseUp(ctx, p, Modifiers{})
	if _, ok := ctrl.Draft(); !ok {
		t.Fatal("normal paired click stopped working")
	}
}
func TestLostButtonRollsBackEveryGesture(t *testing.T) {
	for _, kind := range []GestureKind{GestureViewportPan, GestureOverlayDrag, GestureAxisDrag, GestureDividerDrag, GestureBoxZoomDrag} {
		for _, blur := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/blur=%t", kind, blur), func(t *testing.T) {
				store, _, _, ctx := makeInteractFixture(t, 200)
				ctrl := NewController(nil, nil)
				pt := gfx.Point{X: 300, Y: 200}
				var before Overlay
				switch kind {
				case GestureOverlayDrag:
					ov := Overlay{ID: "one", Kind: KindTrendLine, Pane: scene.PricePane, Axis: scene.DefaultAxis, Points: []scene.Anchor{{Timestamp: store.Timestamp(175), Value: 100}, {Timestamp: store.Timestamp(180), Value: 102}}}
					if err := ctrl.Store().Add(ov, ctrl.Registry(), ctx.HasPaneAxis); err != nil {
						t.Fatal(err)
					}
					before, _ = ctrl.Store().Get("one")
					frame, _ := ctrl.frameFor(ctx, ov.Pane, ov.Axis)
					pt, _ = frame.AnchorToScreen(ov.Points[0])
				case GestureAxisDrag:
					pt.X = ctx.Layout.PlotRight() + 12
				case GestureDividerDrag:
					pt.Y = (ctx.Layout.Panes[0].Bottom + ctx.Layout.Panes[1].Top) / 2
				case GestureBoxZoomDrag:
					ctrl.SetTool(ToolBoxZoom, "")
				case GestureViewportPan, GestureNone, GestureConsumed:
				}
				ctrl.OnMouseDown(ctx, pt, Modifiers{})
				moved := gfx.Point{X: pt.X + 40, Y: pt.Y + 25}
				ctrl.OnMouseMove(ctx, moved, true, Modifiers{})
				if ctrl.Gesture() != kind {
					t.Fatalf("fixture gesture=%v want %v", ctrl.Gesture(), kind)
				}
				var dropped EventResult
				if blur {
					dropped = ctrl.OnBlur()
				} else {
					dropped = ctrl.OnMouseMove(ctx, moved, false, Modifiers{})
				}
				if ctrl.Gesture() != GestureNone || ctrl.pointerDown || ctrl.pressHit.Kind != HitNone || ctrl.BoxZoom().Active || ctrl.DividerGuideY() != 0 || ctrl.MagnetSnap() != nil {
					t.Fatalf("lost button left stale gesture %v, result %+v", ctrl.Gesture(), dropped)
				}
				if kind == GestureViewportPan && !dropped.PanFinished {
					t.Fatal("pan did not finish")
				}
				if kind == GestureAxisDrag && dropped.ResetManualScale == nil {
					t.Fatal("manual scale not restored")
				}
				if kind == GestureOverlayDrag {
					got, _ := ctrl.Store().Get("one")
					if !reflect.DeepEqual(got, before) || len(ctrl.Store().undoStack) != 1 {
						t.Fatal("overlay preview not rolled back")
					}
				}
				late := ctrl.OnMouseUp(ctx, moved, Modifiers{})
				if late.PanFinished || late.FocusRange != nil || late.ResizePanes != nil || late.MetaChanged || late.SetManualScale != nil {
					t.Fatalf("late release acted: %+v", late)
				}
				ctrl.SetTool(ToolDrawing, KindTrendLine)
				click := gfx.Point{X: 500, Y: 150}
				ctrl.OnMouseDown(ctx, click, Modifiers{})
				ctrl.OnMouseUp(ctx, click, Modifiers{})
				if _, ok := ctrl.Draft(); !ok {
					t.Fatal("next paired press/release failed")
				}
			})
		}
	}
}

// Hit geometry extends beyond the anchor timestamp range: the text box, a
// handle radius, and a derived channel edge can all overlap the visible plot.
func TestVisibleOverlayGeometryOutsideAnchorRange(t *testing.T) {
	for _, kind := range []string{KindTextAnnotation, KindTrendLine, KindParallelChannel} {
		t.Run(kind, func(t *testing.T) {
			store, m, vp, ctx := makeInteractFixture(t, 1000)
			vp.FocusRange(300, 600)
			refresh := func() {
				ctx.Layout = m.Layout(1280, 720, vp)
				ctx.Scales = m.ComputeScales(store, nil, ctx.Layout, ctx.Layout.Time.Visible())
			}
			refresh()
			ctrl := NewController(nil, nil)
			frame, ok := ctrl.frameFor(ctx, scene.PricePane, scene.DefaultAxis)
			if !ok {
				t.Fatal("missing frame")
			}
			anchor := func(idx int, y float64) scene.Anchor {
				return scene.Anchor{Timestamp: store.Timestamp(idx), Value: frame.Scale.ValueAt(y, frame.Axis.Top, frame.Axis.Bottom)}
			}
			first := ctx.Layout.Time.Visible().From
			ov := Overlay{ID: "edge", Kind: kind, Pane: scene.PricePane, Axis: scene.DefaultAxis, Text: "Visible label beyond the anchor"}
			switch kind {
			case KindTextAnnotation:
				ov.Points = []scene.Anchor{anchor(first-1, 200)}
			case KindTrendLine:
				ov.Points = []scene.Anchor{anchor(first-3, 190), anchor(first-1, 200)}
			case KindParallelChannel:
				ov.Points = []scene.Anchor{anchor(first-5, 210), anchor(first-2, 180), anchor(first-1, 300)}
			}
			if err := ctrl.Store().Add(ov, ctrl.Registry(), ctx.HasPaneAxis); err != nil {
				t.Fatal(err)
			}
			point := func() gfx.Point {
				f, valid := ctrl.frameFor(ctx, scene.PricePane, scene.DefaultAxis)
				if !valid {
					t.Fatal("invalid frame")
				}
				var pts [3]gfx.Point
				for i, a := range ov.Points {
					p, ok := f.AnchorToScreen(a)
					if !ok {
						t.Fatal("missing projected anchor")
					}
					pts[i] = p
				}
				switch kind {
				case KindTextAnnotation:
					return gfx.Point{X: max(ctx.Layout.PlotLeft+1, pts[0].X+20), Y: pts[0].Y}
				case KindTrendLine:
					return gfx.Point{X: max(ctx.Layout.PlotLeft+1, pts[1].X), Y: pts[1].Y}
				default:
					q0, q1 := channelOffsets(pts[0], pts[1], pts[2])
					return gfx.Point{X: (q0.X + q1.X) / 2, Y: (q0.Y + q1.Y) / 2}
				}
			}
			check := func(label string) {
				t.Helper()
				pt := point()
				if pt.X < ctx.Layout.PlotLeft || pt.X >= ctx.Layout.PlotRight() {
					t.Fatalf("%s projected point outside plot: %+v", label, pt)
				}
				wantKind, wantHandle := HitOverlayHandle, 0
				if kind == KindTrendLine {
					wantHandle = 1
				}
				if kind == KindParallelChannel {
					wantKind, wantHandle = HitOverlayBody, -1
				}
				for i := 0; i < 3; i++ {
					got := ctrl.HitTest(ctx, pt)
					if got.Kind != wantKind || got.Handle != wantHandle || got.OverlayID != ov.ID {
						t.Errorf("%s lookup %d: got %+v want %v:%d:%s", label, i, got, wantKind, wantHandle, ov.ID)
					}
				}
				if got := ctrl.HitTest(ctx, gfx.Point{X: ctx.Layout.PlotRight() - 40, Y: 400}); got.Kind != HitPlotArea {
					t.Errorf("%s blank: %+v", label, got)
				}
			}
			check("initial cold and warm")
			vp.Pan(-1)
			refresh()
			check("pan")
			vp.Zoom(6, 0)
			refresh()
			check("zoom")
			page := []data.Bar{store.Bar(0)}
			page[0].Timestamp -= 60_000
			if err := store.Prepend(page); err != nil {
				t.Fatal(err)
			}
			vp.Prepend(1)
			refresh()
			check("prepend")
			locked := ov
			locked.ID = "locked"
			locked.Locked = true
			if err := ctrl.Store().Add(locked, ctrl.Registry(), ctx.HasPaneAxis); err != nil {
				t.Fatal(err)
			}
			if hit := ctrl.HitTest(ctx, point()); hit.OverlayID != "locked" || hit.Kind != HitOverlayBody || !hit.Locked {
				t.Errorf("locked overlap: %+v", hit)
			}
		})
	}
}

func TestPersistentAndTransientOverlayPaintAreSeparate(t *testing.T) {
	for _, kind := range []string{KindRectangle, KindParallelChannel, KindTextAnnotation, KindFibonacciRetracement} {
		t.Run(kind, func(t *testing.T) {
			store, _, _, ctx := makeInteractFixture(t, 200)
			ctrl := NewController(nil, nil)
			ov := Overlay{ID: "hover", Kind: kind, Pane: scene.PricePane, Axis: scene.DefaultAxis, Text: "label", Points: []scene.Anchor{{Timestamp: store.Timestamp(175), Value: 97}, {Timestamp: store.Timestamp(185), Value: 103}}}
			if kind == KindParallelChannel {
				ov.Points = append(ov.Points, scene.Anchor{Timestamp: store.Timestamp(178), Value: 105})
			}
			if kind == KindTextAnnotation {
				ov.Points = ov.Points[:1]
			}
			if err := ctrl.Store().Add(ov, ctrl.Registry(), ctx.HasPaneAxis); err != nil {
				t.Fatal(err)
			}
			f, _ := ctrl.frameFor(ctx, ov.Pane, ov.Axis)
			pt, _ := f.AnchorToScreen(ov.Points[0])
			var base, whileHovered, highlight, after gfx.Tape
			ctrl.PaintAll(&base, ctx, 0, false)
			ctrl.OnMouseMove(ctx, pt, false, Modifiers{})
			if ctrl.Hover().OverlayID != "hover" {
				t.Fatal("fixture did not hover overlay")
			}
			ctrl.PaintAll(&whileHovered, ctx, 0, false)
			if !reflect.DeepEqual(base, whileHovered) {
				t.Fatal("persistent layer contains hover styling")
			}
			ctrl.PaintHoveredOverlay(&highlight, ctx, 0)
			if len(highlight.Ops) == 0 {
				t.Fatal("missing transient highlight")
			}
			for _, op := range highlight.Ops {
				if op.Kind == gfx.OpFillRects || op.Kind == gfx.OpFillPolygon || op.Kind == gfx.OpDrawText || (op.Kind == gfx.OpRoundRectPanel && op.Color.Alpha() > 0) {
					t.Fatalf("hover recomposited fill/text: %+v", op)
				}
			}
			ctrl.OnMouseMove(ctx, gfx.Point{X: ctx.Layout.PlotLeft + 1, Y: ctx.Layout.Panes[0].Top + 1}, false, Modifiers{})
			ctrl.PaintAll(&after, ctx, 0, false)
			if !reflect.DeepEqual(base, after) {
				t.Fatal("persistent layer did not restore exactly")
			}
		})
	}
}

type hoverAuditSpec struct {
	boundaryDragSpec
	flags [][3]bool
}

func (*hoverAuditSpec) Kind() string { return "hover-audit" }
func (s *hoverAuditSpec) Paint(_ gfx.Painter, _ Overlay, _ OverlayFrame, selected, hovered, draft bool) {
	s.flags = append(s.flags, [3]bool{selected, hovered, draft})
}
func TestOverlayPluginHoverCallbacks(t *testing.T) {
	store, _, _, ctx := makeInteractFixture(t, 200)
	ctrl := NewController(nil, nil)
	spec := &hoverAuditSpec{}
	if err := ctrl.Registry().Register(spec); err != nil {
		t.Fatal(err)
	}
	ov := Overlay{ID: "p", Kind: spec.Kind(), Pane: scene.PricePane, Axis: scene.DefaultAxis, Points: []scene.Anchor{{Timestamp: store.Timestamp(175), Value: 100}, {Timestamp: store.Timestamp(185), Value: 103}}}
	if err := ctrl.Store().Add(ov, ctrl.Registry(), ctx.HasPaneAxis); err != nil {
		t.Fatal(err)
	}
	f, _ := ctrl.frameFor(ctx, ov.Pane, ov.Axis)
	pt, _ := f.AnchorToScreen(ov.Points[0])
	ctrl.SelectOverlay(ov.ID)
	ctrl.OnMouseMove(ctx, pt, false, Modifiers{})
	var tape gfx.Tape
	ctrl.PaintAll(&tape, ctx, 0, false)
	ctrl.PaintHoveredOverlay(&tape, ctx, 0)
	ctrl.PaintAll(&tape, ctx, 0, true)
	want := [][3]bool{{true, false, false}, {true, true, false}, {false, false, false}}
	if !reflect.DeepEqual(spec.flags, want) {
		t.Fatalf("plugin paint flags=%v want %v", spec.flags, want)
	}
}

func TestDraftDragOverOverlay(t *testing.T) {
	for _, tool := range []ToolMode{ToolDrawing, ToolMeasure} {
		for _, distance := range []float64{5, 6, 45} {
			for _, handle := range []bool{true, false} {
				t.Run(fmt.Sprintf("%v/%v/handle=%v", tool, distance, handle), func(t *testing.T) {
					store, _, _, ctx := makeInteractFixture(t, 200)
					ctrl := NewController(nil, nil)
					ov := Overlay{ID: "existing", Kind: KindRectangle, Pane: scene.PricePane, Axis: scene.DefaultAxis, Points: []scene.Anchor{{Timestamp: store.Timestamp(145), Value: 98}, {Timestamp: store.Timestamp(155), Value: 102}}}
					if err := ctrl.Store().Add(ov, ctrl.Registry(), ctx.HasPaneAxis); err != nil {
						t.Fatal(err)
					}
					frame, _ := ctrl.frameFor(ctx, ov.Pane, ov.Axis)
					a, _ := frame.AnchorToScreen(ov.Points[0])
					b, _ := frame.AnchorToScreen(ov.Points[1])
					p := a
					want := HitOverlayHandle
					if !handle {
						p = gfx.Point{X: (a.X + b.X) / 2, Y: a.Y}
						want = HitOverlayBody
					}
					if hit := ctrl.HitTest(ctx, p); hit.Kind != want {
						t.Fatalf("fixture hit %+v want %v", hit, want)
					}
					ctrl.SetTool(tool, KindTrendLine)
					click := func(p gfx.Point) { ctrl.OnMouseDown(ctx, p, Modifiers{}); ctrl.OnMouseUp(ctx, p, Modifiers{}) }
					click(gfx.Point{X: 350, Y: 200})
					anchor := func() scene.Anchor {
						if tool == ToolMeasure {
							return ctrl.Measure().Start
						}
						d, ok := ctrl.Draft()
						if !ok {
							t.Fatal("no draft")
						}
						return d.Points[0]
					}
					start := anchor()
					depth := len(ctrl.Store().undoStack)
					ctrl.OnMouseDown(ctx, p, Modifiers{})
					end := gfx.Point{X: p.X + distance, Y: p.Y}
					move := ctrl.OnMouseMove(ctx, end, true, Modifiers{})
					up := ctrl.OnMouseUp(ctx, end, Modifiers{})
					if distance >= 6 {
						if move.PanDeltaBars == 0 || !up.PanFinished || ctrl.Store().Len() != 1 || len(ctrl.Store().undoStack) != depth || ctrl.ToolMode() != tool || anchor() != start {
							t.Fatalf("drag lost draft or placed anchor: move=%+v up=%+v", move, up)
						}
						click(gfx.Point{X: 650, Y: 180})
					} else if move.PanDeltaBars != 0 || up.PanFinished {
						t.Fatal("subthreshold drag panned")
					}
					if tool == ToolDrawing {
						if ctrl.Store().Len() != 2 || ctrl.ToolMode() != ToolIdle || len(ctrl.Store().undoStack) != depth+1 {
							t.Fatal("drawing did not complete exactly once")
						}
						d, _ := ctrl.Store().Get(ctrl.SelectedID())
						if d.Points[0] != start {
							t.Fatal("initial drawing anchor moved")
						}
					} else if !ctrl.Measure().Settled || ctrl.Measure().Start != start || ctrl.Store().Len() != 1 || len(ctrl.Store().undoStack) != depth {
						t.Fatal("measurement not settled correctly")
					}
				})
			}
		}
	}
}

func TestBoxZoomIntersectsVisibleData(t *testing.T) {
	for _, tc := range []struct {
		name       string
		n          int
		fit        bool
		start, end int
		want       *[2]int
		outside    bool
	}{
		{"right blank", 200, false, 180, 204, &[2]int{180, 199}, false},
		{"reverse", 200, false, 204, 180, &[2]int{180, 199}, false},
		{"pure blank", 200, false, 204, 210, nil, false},
		{"single bar", 200, false, 199, 204, nil, false},
		{"short right blank", 20, false, 10, 25, &[2]int{10, 19}, false},
		{"full fit", 200, true, 10, 199, &[2]int{10, 199}, false},
		{"empty", 0, false, 0, 5, nil, false},
		{"release outside", 200, false, 180, 204, &[2]int{180, 199}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, m, vp, ctx := makeInteractFixture(t, tc.n)
			if tc.fit {
				vp.SetFitAll(true)
				ctx.Layout = m.Layout(1280, 720, vp)
				ctx.Scales = m.ComputeScales(store, nil, ctx.Layout, ctx.Layout.Time.Visible())
			}
			ctrl := NewController(nil, nil)
			ctrl.SetTool(ToolBoxZoom, "")
			p := func(i int) gfx.Point { return gfx.Point{X: ctx.Layout.PlotLeft + ctx.Layout.Time.Center(i), Y: 200} }
			start, end := p(tc.start), p(tc.end)
			if tc.outside {
				end.X = ctx.Layout.PlotRight() + 100
			}
			if tc.n == 0 {
				start.X = ctx.Layout.PlotLeft + 20
				end.X = start.X + 50
			}
			ctrl.OnMouseDown(ctx, start, Modifiers{})
			if ctrl.Gesture() != GestureBoxZoomDrag {
				t.Fatalf("fixture did not start box zoom at %+v; hit %+v", start, ctrl.HitTest(ctx, start))
			}
			if move := ctrl.OnMouseMove(ctx, end, true, Modifiers{}); move.FocusRange != nil {
				t.Fatal("move emitted focus range")
			}
			got := ctrl.OnMouseUp(ctx, end, Modifiers{})
			if !reflect.DeepEqual(got.FocusRange, tc.want) {
				t.Fatalf("got %v want %v", got.FocusRange, tc.want)
			}
			if ctrl.BoxZoom().Active || ctrl.ToolMode() != ToolIdle {
				t.Fatal("box zoom did not exit")
			}
			if late := ctrl.OnMouseUp(ctx, end, Modifiers{}); late.FocusRange != nil {
				t.Fatal("late release focused range again")
			}
		})
	}
}

func TestOverlayDeltaBarsUsesProjectionAndFutureSlots(t *testing.T) {
	store, m, vp, ctx := makeInteractFixture(t, 300)
	first := store.Bar(0)
	first.Timestamp -= 60_000
	for _, phase := range []string{"normal", "zoom", "fit", "prepend"} {
		switch phase {
		case "zoom":
			vp.Zoom(19.3, 600)
		case "fit":
			vp.SetFitAll(true)
		case "prepend":
			vp.SetFitAll(false)
			if err := store.Prepend([]data.Bar{first}); err != nil {
				t.Fatal(err)
			}
			vp.Prepend(1)
		}
		ctx.Layout = m.Layout(1280, 720, vp)
		pane, _ := ctx.Layout.PaneByID(scene.PricePane)
		frame := OverlayFrame{Layout: ctx.Layout, Pane: pane, Axis: pane.Axes[0], Scale: scene.PriceScale{Low: 0, High: 200}, Primary: store, OffsetX: 17.25}
		point := func(slot float64) gfx.Point {
			return gfx.Point{X: ctx.Layout.PlotLeft - frame.OffsetX + ctx.Layout.Time.X(slot), Y: 200}
		}
		n := float64(store.Len())
		cases := []struct {
			a, b float64
			want int
		}{{n - 2.05, n - 1.95, 1}, {n - 1.95, n - 2.05, -1}, {n - 1.95, n - 1.1, 0}, {n - 1.5, n + 2.5, 4}}
		for _, tc := range cases {
			a, b := point(tc.a), point(tc.b)
			if got := frame.DeltaBars(a, b); got != tc.want {
				t.Fatalf("%s (%g,%g) got=%d want=%d", phase, tc.a, tc.b, got, tc.want)
			}
			if n := testing.AllocsPerRun(100, func() { _ = frame.DeltaBars(a, b) }); n != 0 {
				t.Fatalf("allocs=%g", n)
			}
			ov := Overlay{ID: "test", Kind: KindRectangle, Pane: scene.PricePane, Axis: scene.DefaultAxis, Points: []scene.Anchor{{Timestamp: store.Timestamp(store.Len() - 4), Value: 100}, {Timestamp: store.Timestamp(store.Len() - 1), Value: 105}}}
			got, _ := (defaultDrag{}).ApplyDrag(ov, frame, -1, ov, a, b)
			for i, p := range ov.Points {
				want := frame.ShiftAnchor(p, tc.want, 0)
				if got.Points[i] != want {
					t.Fatalf("default drag %s got=%+v want=%+v", phase, got.Points[i], want)
				}
			}
		}
		for _, invalid := range []gfx.Point{{X: math.NaN(), Y: 1}, {X: 1, Y: math.Inf(1)}, {X: 1e100, Y: 200}} {
			if got := frame.DeltaBars(point(n-1), invalid); got != 0 {
				t.Fatalf("invalid coordinate returned %d", got)
			}
		}
	}
}

func TestIdleHoverLifecycleDuringPressAndToolActivation(t *testing.T) {
	store, _, _, ctx := makeInteractFixture(t, 200)
	ctrl := NewController(nil, nil)
	ov := Overlay{ID: "hover-lifecycle", Kind: KindRectangle, Pane: scene.PricePane, Axis: scene.DefaultAxis, Points: []scene.Anchor{{Timestamp: store.Timestamp(175), Value: 97}, {Timestamp: store.Timestamp(185), Value: 103}}}
	if err := ctrl.Store().Add(ov, ctrl.Registry(), ctx.HasPaneAxis); err != nil {
		t.Fatal(err)
	}
	frame, _ := ctrl.frameFor(ctx, ov.Pane, ov.Axis)
	pt, _ := frame.AnchorToScreen(ov.Points[0])
	reacquire := func() {
		t.Helper()
		ctrl.OnMouseMove(ctx, pt, false, Modifiers{})
		if ctrl.Hover().OverlayID != ov.ID {
			t.Fatal("idle move did not establish hover")
		}
	}
	reacquire()
	if r := ctrl.SetTool(ToolDrawing, "nonexistent-kind"); ctrl.Hover().OverlayID != ov.ID || r.Dirty != 0 || r.ToolChanged {
		t.Fatal("invalid kind changed hover")
	}
	if r := ctrl.SetTool(ToolMode(255), ""); ctrl.Hover().OverlayID != ov.ID || r.Dirty != 0 || r.ToolChanged {
		t.Fatal("invalid mode changed hover")
	}
	if r := ctrl.OnMouseDown(ctx, pt, Modifiers{Shift: true}); !r.Dirty.Has(gfx.DirtyHover) || !r.Dirty.Has(gfx.DirtyOverlayUI) || ctrl.Hover().Kind != HitNone {
		t.Fatal("Shift box gesture retained idle hover or lost box feedback")
	}
	ctrl.OnMouseMove(ctx, gfx.Point{X: pt.X + 40, Y: pt.Y}, true, Modifiers{Shift: true})
	if ctrl.Hover().Kind != HitNone || !ctrl.BoxZoom().Active {
		t.Fatal("box gesture mounted idle hover")
	}
	ctrl.OnMouseMove(ctx, pt, false, Modifiers{})
	if ctrl.Hover().Kind != HitNone || ctrl.BoxZoom().Active {
		t.Fatal("lost-button rollback retained idle hover or box")
	}
	reacquire()
	if r := ctrl.SetTool(ToolMeasure, ""); !r.Dirty.Has(gfx.DirtyHover) || ctrl.Hover().Kind != HitNone {
		t.Fatal("tool switch failed to dirty hover")
	}
	ctrl.OnMouseMove(ctx, pt, false, Modifiers{})
	if ctrl.Hover().Kind != HitNone {
		t.Fatal("measure pointer move remounted idle hover")
	}
	ctrl.SetTool(ToolIdle, "")
	reacquire()
	if r := ctrl.OnBlur(); !r.Dirty.Has(gfx.DirtyHover) || ctrl.Hover().Kind != HitNone {
		t.Fatal("blur retained hover")
	}
	reacquire()
	if !ctrl.ClearHover().Has(gfx.DirtyHover) || ctrl.ClearHover() != 0 {
		t.Fatal("geometry invalidation is not idempotent")
	}
}
