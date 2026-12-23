package klinechart

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestDrawingsValidationAndV1JSONCompat(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars[40:])

	app.Post(func() {
		// 1. Legacy v1 JSON restores cleanly and marshals back without new empty fields.
		legacyJSON := `{"version":1,"series":{"symbol":"TEST","interval":"1D"},"drawings":[{"id":"h1","kind":"horizontal-line","start":{"pane":"price","timestamp":0,"value":100}},{"id":"t1","kind":"trend-line","start":{"pane":"price","timestamp":` +
			jsonInt64(bars[60].Timestamp) + `,"value":95},"end":{"pane":"price","timestamp":` +
			jsonInt64(bars[80].Timestamp) + `,"value":105}}]}`
		var doc DrawingDocument
		if err := json.Unmarshal([]byte(legacyJSON), &doc); err != nil {
			t.Fatalf("unmarshal legacy v1 JSON: %v", err)
		}
		if _, err := c.SetSeries(Series{Symbol: "TEST", Interval: "1D"}, bars[40:]); err != nil {
			t.Fatal(err)
		}
		if err := c.RestoreDrawings(doc); err != nil {
			t.Fatalf("RestoreDrawings legacy v1 failed: %v", err)
		}
		snap := c.SnapshotDrawings()
		raw, err := json.Marshal(snap)
		if err != nil {
			t.Fatal(err)
		}
		s := string(raw)
		if strings.Contains(s, `"third"`) || strings.Contains(s, `"text"`) || strings.Contains(s, `"style"`) {
			t.Fatalf("plain v1 drawings should not emit empty third/text/style fields: %s", s)
		}

		// 2. Deep copy isolation on SnapshotDrawings (End, Third, Style).
		p1 := DataPoint{Pane: PricePane, Timestamp: bars[65].Timestamp, Value: bars[65].Low}
		p2 := DataPoint{Pane: PricePane, Timestamp: bars[85].Timestamp, Value: bars[85].High}
		p3 := DataPoint{Pane: PricePane, Timestamp: bars[75].Timestamp, Value: bars[75].High + 4}
		ch := Drawing{
			ID:    "ch1",
			Kind:  ParallelChannel,
			Start: p1,
			End:   &p2,
			Third: &p3,
			Style: &DrawingStyle{Color: core.RGB(0x38BDF8), LineWidth: 2, FillAlpha: 0.2},
		}
		if err := c.AddDrawing(ch); err != nil {
			t.Fatalf("AddDrawing ParallelChannel failed: %v", err)
		}
		snap2 := c.SnapshotDrawings()
		var got Drawing
		for _, d := range snap2.Drawings {
			if d.ID == "ch1" {
				got = d
				break
			}
		}
		got.End.Value = 999999
		got.Third.Value = 888888
		got.Style.LineWidth = 9
		snap3 := c.SnapshotDrawings()
		for _, d := range snap3.Drawings {
			if d.ID == "ch1" {
				if d.End.Value == 999999 || d.Third.Value == 888888 || d.Style.LineWidth == 9 {
					t.Fatal("SnapshotDrawings leaked mutable pointers for End/Third/Style")
				}
			}
		}

		// 3. Strict validation edge cases.
		badDrawings := []Drawing{
			{ID: "b1", Kind: HorizontalRay, Start: p1, End: &p2},                                                      // 1-point with End
			{ID: "b2", Kind: TextAnnotation, Start: p1, Third: &p3},                                                   // 1-point with Third
			{ID: "b3", Kind: TrendLine, Start: p1, End: &p2, Third: &p3},                                              // 2-point with Third
			{ID: "b4", Kind: ParallelChannel, Start: p1, End: &p2},                                                    // 3-point missing Third
			{ID: "b5", Kind: ParallelChannel, Start: p1, End: &p2, Third: &DataPoint{Pane: VolumePane, Value: 10}},    // cross-pane Third
			{ID: "b6", Kind: TrendLine, Start: p1, End: &p2, Text: "nope"},                                            // non-text with Text
			{ID: "b7", Kind: TextAnnotation, Start: p1, Text: strings.Repeat("a", 121)},                               // >120 runes
			{ID: "b8", Kind: TextAnnotation, Start: p1, Text: "line1\nline2"},                                         // control rune
			{ID: "b9", Kind: HorizontalLine, Start: p1, Style: &DrawingStyle{LineWidth: 13}},                          // LineWidth > 12
			{ID: "b10", Kind: HorizontalLine, Start: p1, Style: &DrawingStyle{LineWidth: -1}},                         // LineWidth < 0
			{ID: "b11", Kind: HorizontalLine, Start: p1, Style: &DrawingStyle{FillAlpha: 1.2}},                        // FillAlpha > 1
			{ID: "b12", Kind: HorizontalLine, Start: p1, Style: &DrawingStyle{FillAlpha: math.NaN(), LineWidth: 1.5}}, // NaN FillAlpha
		}
		for _, bd := range badDrawings {
			if err := c.AddDrawing(bd); err == nil {
				t.Fatalf("expected ErrDrawing for invalid drawing %s (%s)", bd.ID, bd.Kind)
			}
		}
	})
}

func jsonInt64(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestNewToolsHorizontalRayParallelChannelText(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars[40:])

	app.Post(func() {
		// 1. HorizontalRay placement, handle 1 drag (time+price), body drag (price only).
		if err := c.BeginDrawing(HorizontalRay); err != nil {
			t.Fatal(err)
		}
		f := c.coordinateFrameFor(c.bounds)
		pRay, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[70].Timestamp, Value: bars[70].Close})
		c.pressOverlay(pRay)
		rayID := c.SelectedDrawing()
		if rayID == "" {
			t.Fatal("HorizontalRay should be selected after click placement")
		}
		// Hit handle 1 at start, hit body to the right.
		idx, h := c.hitDrawing(pRay)
		if idx < 0 || h != 1 {
			t.Fatalf("expected HorizontalRay handle 1 hit, got idx=%d h=%d", idx, h)
		}
		idx2, h2 := c.hitDrawing(PlotPoint{X: pRay.X + 40, Y: pRay.Y})
		if idx2 != idx || h2 != 0 {
			t.Fatalf("expected HorizontalRay body hit, got idx=%d h=%d", idx2, h2)
		}
		// Body drag shifts value vertically while keeping timestamp intact.
		origTS := c.drawing.items[idx].Start.Timestamp
		origVal := c.drawing.items[idx].Start.Value
		bodyStart := PlotPoint{X: pRay.X + 40, Y: pRay.Y}
		c.prepareDrawingDrag(bodyStart)
		c.dragDrawing(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(bodyStart.X), Y: core.Points(bodyStart.Y)}})
		c.dragDrawing(core.PanEvent{Phase: core.GestureChanged, Position: core.Point{X: core.Points(bodyStart.X + 20), Y: core.Points(bodyStart.Y - 15)}})
		c.dragDrawing(core.PanEvent{Phase: core.GestureEnded, Position: core.Point{X: core.Points(bodyStart.X + 20), Y: core.Points(bodyStart.Y - 15)}})
		if c.drawing.items[idx].Start.Timestamp != origTS {
			t.Fatalf("HorizontalRay body drag should preserve timestamp: got %d want %d", c.drawing.items[idx].Start.Timestamp, origTS)
		}
		if c.drawing.items[idx].Start.Value <= origVal {
			t.Fatalf("HorizontalRay upward body drag should increase price: orig=%v new=%v", origVal, c.drawing.items[idx].Start.Value)
		}

		// 2. ParallelChannel 3-click placement with pan between clicks + log-scale whole drag.
		if err := c.BeginDrawing(ParallelChannel); err != nil {
			t.Fatal(err)
		}
		f = c.coordinateFrameFor(c.bounds)
		p1, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[75].Timestamp, Value: bars[75].Low})
		c.pressOverlay(p1)
		if c.drawing.start == nil || c.drawing.second != nil {
			t.Fatal("ParallelChannel 1st click should set start only")
		}
		// Pan between 1st and 2nd click must preserve start.
		c.dragDrawing(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(p1.X), Y: core.Points(p1.Y)}})
		c.pointerPan(-3)
		c.finishPan()
		if c.drawing.start == nil {
			t.Fatal("ParallelChannel start lost after pan")
		}
		f = c.coordinateFrameFor(c.bounds)
		p2, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[95].Timestamp, Value: bars[95].High})
		c.previewOverlay(p2)
		c.pressOverlay(p2)
		if c.drawing.second == nil {
			t.Fatal("ParallelChannel 2nd click should set second")
		}
		// Pan between 2nd and 3rd click must preserve start and second.
		c.dragDrawing(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(p2.X), Y: core.Points(p2.Y)}})
		c.pointerPan(2)
		c.finishPan()
		if c.drawing.start == nil || c.drawing.second == nil {
			t.Fatal("ParallelChannel anchors lost after second pan")
		}
		f = c.coordinateFrameFor(c.bounds)
		p3, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[85].Timestamp, Value: bars[85].High + 6})
		c.previewOverlay(p3)
		c.pressOverlay(p3)
		chID := c.SelectedDrawing()
		chIdx := c.drawingIndex(chID)
		if chIdx < 0 || c.drawing.items[chIdx].Kind != ParallelChannel || c.drawing.items[chIdx].Third == nil {
			t.Fatalf("ParallelChannel not committed properly: id=%s", chID)
		}

		// Verify whole-channel drag under ScaleLog preserves screen-space pixel height (no distortion).
		if err := c.SetPriceScaleMode(ScaleLog); err != nil {
			t.Fatal(err)
		}
		f = c.coordinateFrameFor(c.bounds)
		chBefore, ok := c.drawingChannel(f, c.drawing.items[chIdx])
		if !ok {
			t.Fatal("drawingChannel failed under ScaleLog")
		}
		heightBefore := chBefore.c.Y - chBefore.a.Y
		midBase := PlotPoint{X: (chBefore.a.X + chBefore.b.X) / 2, Y: (chBefore.a.Y + chBefore.b.Y) / 2}
		c.prepareDrawingDrag(midBase)
		c.dragDrawing(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(midBase.X), Y: core.Points(midBase.Y)}})
		c.dragDrawing(core.PanEvent{Phase: core.GestureChanged, Position: core.Point{X: core.Points(midBase.X), Y: core.Points(midBase.Y - 24)}})
		c.dragDrawing(core.PanEvent{Phase: core.GestureEnded, Position: core.Point{X: core.Points(midBase.X), Y: core.Points(midBase.Y - 24)}})
		f = c.coordinateFrameFor(c.bounds)
		chAfter, ok := c.drawingChannel(f, c.drawing.items[chIdx])
		if !ok {
			t.Fatal("drawingChannel failed after ScaleLog drag")
		}
		heightAfter := chAfter.c.Y - chAfter.a.Y
		if math.Abs(heightAfter-heightBefore) > 1.5 {
			t.Fatalf("ScaleLog whole-channel drag distorted channel height: before=%v after=%v", heightBefore, heightAfter)
		}

		// Vertical baseline (x1 == x2) must not produce NaN.
		vertCh := Drawing{
			ID:    "ch-vert",
			Kind:  ParallelChannel,
			Start: DataPoint{Pane: PricePane, Timestamp: bars[80].Timestamp, Value: bars[80].Low},
			End:   &DataPoint{Pane: PricePane, Timestamp: bars[80].Timestamp, Value: bars[80].High},
			Third: &DataPoint{Pane: PricePane, Timestamp: bars[85].Timestamp, Value: bars[85].Close},
		}
		if err := c.AddDrawing(vertCh); err != nil {
			t.Fatal(err)
		}
		if vch, ok := c.drawingChannel(f, vertCh); !ok || math.IsNaN(vch.c.X) || math.IsNaN(vch.c.Y) {
			t.Fatalf("vertical baseline ParallelChannel produced invalid geometry: ok=%v ch=%+v", ok, vch)
		}

		// 3. TextAnnotation: BeginDrawing(TextAnnotation) == BeginTextDrawing(""), Chinese text + paint cache + hit + update.
		if err := c.BeginDrawing(TextAnnotation); err != nil {
			t.Fatal(err)
		}
		pTxt, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[90].Timestamp, Value: bars[90].Close})
		c.pressOverlay(pTxt)
		txtEmptyID := c.SelectedDrawing()
		if idx := c.drawingIndex(txtEmptyID); idx < 0 || c.drawing.items[idx].Text != "" {
			t.Fatalf("BeginDrawing(TextAnnotation) should create empty-text price annotation")
		}
		if err := c.BeginTextDrawing("突破前高"); err != nil {
			t.Fatal(err)
		}
		pTxt2, _ := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[100].Timestamp, Value: bars[100].High})
		c.pressOverlay(pTxt2)
		txtCNID := c.SelectedDrawing()
		// Paint once to populate textBoxes cache.
		var canvas core.Drawing
		c.paintDrawings(&canvas, f)
		if _, cached := c.drawing.textBoxes[txtCNID]; !cached {
			t.Fatal("paintDrawings should cache measured textBox for TextAnnotation")
		}
		// Hit inside the text box.
		hitIdx, hitHandle := c.hitDrawing(PlotPoint{X: pTxt2.X + 8, Y: pTxt2.Y})
		if hitIdx < 0 || c.drawing.items[hitIdx].ID != txtCNID || hitHandle != 0 {
			t.Fatalf("TextAnnotation hit failed: idx=%d handle=%d", hitIdx, hitHandle)
		}
		if err := c.UpdateDrawingText(txtCNID, "回踩确认"); err != nil {
			t.Fatalf("UpdateDrawingText failed: %v", err)
		}
		if err := c.UpdateDrawingText(rayID, "invalid-kind"); err == nil {
			t.Fatal("UpdateDrawingText on non-TextAnnotation should return ErrDrawing")
		}
	})
}

func TestStyleLockedHiddenAndVisualClipping(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars[40:])

	app.Post(func() {
		p1 := DataPoint{Pane: PricePane, Timestamp: bars[70].Timestamp, Value: bars[70].Low}
		p2 := DataPoint{Pane: PricePane, Timestamp: bars[100].Timestamp, Value: bars[100].High}

		// Add Rectangle and FibonacciRetracement.
		if err := c.AddDrawing(Drawing{
			ID: "rect1", Kind: Rectangle, Start: p1, End: &p2,
			Style: &DrawingStyle{Color: core.RGB(0x22C55E), FillAlpha: 0.18, LineWidth: 2, Dashed: true},
		}); err != nil {
			t.Fatal(err)
		}
		if err := c.AddDrawing(Drawing{ID: "fib1", Kind: FibonacciRetracement, Start: p1, End: &p2}); err != nil {
			t.Fatal(err)
		}

		// Verify Fibonacci log-scale geometric midpoint vs linear midpoint.
		linMid := fibLevelValue(10, 1000, 0.5, false)
		logMid := fibLevelValue(10, 1000, 0.5, true)
		if math.Abs(linMid-505) > 1e-6 {
			t.Fatalf("linear fib 50%% mismatch: got %v want 505", linMid)
		}
		if math.Abs(logMid-100) > 1e-6 {
			t.Fatalf("log fib 50%% mismatch: got %v want 100", logMid)
		}

		// Verify Sutherland-Hodgman polygon clipping stays strictly inside bounds for huge offscreen coords.
		poly, n := clipPolygonToRect([4]PlotPoint{
			{-1e12, -1e12}, {1e12, -1e12}, {1e12, 1e12}, {-1e12, 1e12},
		}, 800, 10, 400)
		if n != 4 {
			t.Fatalf("expected 4 clipped corners, got %d", n)
		}
		for i := 0; i < n; i++ {
			if poly[i].X < 0 || poly[i].X > 800 || poly[i].Y < 10 || poly[i].Y > 400 {
				t.Fatalf("clipped vertex out of bounds: %+v", poly[i])
			}
		}

		// Paint both under ScaleLinear and ScaleLog without panics.
		for _, mode := range []PriceScaleMode{ScaleLinear, ScaleLog, ScalePercent} {
			if err := c.SetPriceScaleMode(mode); err != nil {
				t.Fatal(err)
			}
			f := c.coordinateFrameFor(c.bounds)
			var canvas core.Drawing
			c.paintDrawings(&canvas, f)
		}
		_ = c.SetPriceScaleMode(ScaleLinear)

		// Test Locked semantics: selectable, blocks drag & delete, allows unlock & RestoreDrawings.
		if !c.SetDrawingLocked("rect1", true) {
			t.Fatal("SetDrawingLocked should succeed")
		}
		f := c.coordinateFrameFor(c.bounds)
		seg, ok := c.drawingSegment(f, c.drawing.items[c.drawingIndex("rect1")])
		if !ok {
			t.Fatal("rect1 segment missing")
		}
		edgeMid := PlotPoint{X: (seg.a.X + seg.b.X) / 2, Y: seg.a.Y}
		c.pressOverlay(edgeMid)
		if c.SelectedDrawing() != "rect1" {
			t.Fatalf("locked drawing should still be selectable, got %q", c.SelectedDrawing())
		}
		// Drag attempt on locked drawing must not start drag.
		c.prepareDrawingDrag(edgeMid)
		if c.drawing.drag != nil {
			t.Fatal("locked drawing must not be draggable")
		}
		// Delete attempt must fail while locked.
		if c.DeleteSelectedDrawing() || c.RemoveDrawing("rect1") {
			t.Fatal("locked drawing must not be deletable")
		}

		// Test Hidden semantics: clears selection, skipped by hitDrawing.
		if !c.SetDrawingHidden("rect1", true) {
			t.Fatal("SetDrawingHidden should succeed")
		}
		if c.SelectedDrawing() != "" {
			t.Fatalf("hiding selected drawing must clear selection, got %q", c.SelectedDrawing())
		}
		if idx, _ := c.hitDrawing(edgeMid); idx >= 0 && c.drawing.items[idx].ID == "rect1" {
			t.Fatal("hidden drawing must not be hit-testable")
		}
		// Unhide via UpdateDrawingStyle and verify UpdateDrawingStyle(Hidden:true) also clears selection.
		if err := c.UpdateDrawingStyle("rect1", &DrawingStyle{Locked: true, Hidden: false}); err != nil {
			t.Fatal(err)
		}
		c.pressOverlay(edgeMid)
		if c.SelectedDrawing() != "rect1" {
			t.Fatal("unhidden drawing should be selectable again")
		}
		if err := c.UpdateDrawingStyle("rect1", &DrawingStyle{Locked: true, Hidden: true}); err != nil {
			t.Fatal(err)
		}
		if c.SelectedDrawing() != "" {
			t.Fatal("UpdateDrawingStyle setting Hidden=true must clear selection")
		}

		// RestoreDrawings is allowed to replace even locked drawings.
		if err := c.RestoreDrawings(DrawingDocument{Version: 1, Series: c.series}); err != nil {
			t.Fatalf("RestoreDrawings should replace locked drawings: %v", err)
		}
		if len(c.SnapshotDrawings().Drawings) != 0 {
			t.Fatal("RestoreDrawings did not clear drawings")
		}
	})
}

func TestToolSwitchReleasesDraftPane(t *testing.T) {
	bars := historyBars(120)
	setup := func(t *testing.T) (*nsgotest.App, *Chart) {
		t.Helper()
		app, c := withChart(t, bars)
		app.Post(func() {
			if err := c.AddPane(PaneOptions{ID: "osc", Label: "OSC"}); err != nil {
				t.Error(err)
			}
		})
		app.Settle()
		app.Post(func() {
			if err := c.BeginDrawing(ParallelChannel); err != nil {
				t.Error(err)
			}
		})
		app.Settle()
		var p1, p2 PlotPoint
		var ok1, ok2 bool
		app.Post(func() {
			p1, ok1 = c.DataToScreen(DataPoint{Pane: "osc", Timestamp: bars[75].Timestamp, Value: 0.3})
			p2, ok2 = c.DataToScreen(DataPoint{Pane: "osc", Timestamp: bars[95].Timestamp, Value: 0.7})
		})
		app.Settle()
		if !ok1 || !ok2 {
			t.Fatal("channel anchors are not convertible to screen")
		}
		app.PressAt("id:klinechart", core.Point{X: core.Points(p1.X), Y: core.Points(p1.Y)})
		app.PressAt("id:klinechart", core.Point{X: core.Points(p2.X), Y: core.Points(p2.Y)})
		app.Post(func() {
			if c.drawing.start == nil || c.drawing.second == nil || c.drawing.tool != ParallelChannel {
				t.Error("two presses did not place both channel anchors on the empty pane")
			}
		})
		app.Settle()
		return app, c
	}

	for _, group := range []struct {
		name  string
		leave func(*Chart) bool
	}{
		{"direct cancel", func(c *Chart) bool { return c.CancelDrawing() }},
		{"measure", func(c *Chart) bool {
			c.BeginMeasure()
			return c.CancelMeasure()
		}},
		{"box zoom", func(c *Chart) bool {
			c.BeginBoxZoom()
			return c.CancelBoxZoom()
		}},
	} {
		t.Run(group.name, func(t *testing.T) {
			app, c := setup(t)
			var leaveOK, cancelAgain bool
			var removeErr error
			app.Post(func() {
				leaveOK = group.leave(c)
				removeErr = c.RemovePane("osc")
				cancelAgain = c.CancelDrawing()
			})
			app.Settle()
			if !leaveOK {
				t.Fatal("leaving the parallel channel draft did not report a change")
			}
			if removeErr != nil {
				t.Fatalf("RemovePane after %s: %v", group.name, removeErr)
			}
			if cancelAgain {
				t.Fatal("CancelDrawing reported work after the draft was released")
			}
		})
	}

	t.Run("completed drawing keeps pane occupied", func(t *testing.T) {
		app, c := setup(t)
		var p3 PlotPoint
		app.Post(func() {
			p3, _ = c.DataToScreen(DataPoint{Pane: "osc", Timestamp: bars[85].Timestamp, Value: 0.5})
		})
		app.Settle()
		app.PressAt("id:klinechart", core.Point{X: core.Points(p3.X), Y: core.Points(p3.Y)})
		var removeErr error
		var id string
		app.Post(func() {
			id = c.SelectedDrawing()
			removeErr = c.RemovePane("osc")
		})
		app.Settle()
		if removeErr == nil {
			t.Fatal("completed drawing did not keep the empty pane occupied")
		}
		if id == "" {
			t.Fatal("completed channel was not selected")
		}
		app.Post(func() {
			if !c.RemoveDrawing(id) {
				t.Error("RemoveDrawing failed")
			}
			if err := c.RemovePane("osc"); err != nil {
				t.Errorf("RemovePane after removing the completed drawing: %v", err)
			}
		})
		app.Settle()
	})

	for _, next := range []struct {
		name   string
		start  func(*Chart)
		cancel func(*Chart) bool
	}{
		{"measure", func(c *Chart) { c.BeginMeasure() }, func(c *Chart) bool { return c.CancelMeasure() }},
		{"box zoom", func(c *Chart) { c.BeginBoxZoom() }, func(c *Chart) bool { return c.CancelBoxZoom() }},
	} {
		t.Run("switch clears pending text and magnet to "+next.name, func(t *testing.T) {
			app, c := withChart(t, bars)
			var p PlotPoint
			app.Post(func() {
				if err := c.SetMagnetMode(MagnetStrong); err != nil {
					t.Error(err)
				}
				if err := c.BeginTextDrawing("pending"); err != nil {
					t.Error(err)
				}
				p, _ = c.DataToScreen(DataPoint{Pane: PricePane, Timestamp: bars[100].Timestamp, Value: bars[100].Close})
				c.previewOverlay(p)
			})
			app.Settle()
			var beforePending bool
			var beforeMagnet bool
			app.Post(func() {
				beforePending = c.drawing.pendingText == "pending"
				beforeMagnet = c.magnetSnap != nil
				next.start(c)
			})
			app.Settle()
			if !beforePending || !beforeMagnet {
				t.Fatalf("expected pending text and magnet snap before switching: text=%v magnet=%v", beforePending, beforeMagnet)
			}
			var pending, tool, draft string
			var magnet, start, second, drag bool
			app.Post(func() {
				pending = c.drawing.pendingText
				tool = string(c.drawing.tool)
				draft = ""
				if c.drawing.draft != nil {
					draft = "set"
				}
				magnet = c.magnetSnap != nil
				start = c.drawing.start != nil
				second = c.drawing.second != nil
				drag = c.drawing.drag != nil
				if !next.cancel(c) {
					t.Error("cancelling the switched tool did not report a change")
				}
				if c.CancelDrawing() {
					t.Error("CancelDrawing reported work after the text draft was released")
				}
			})
			app.Settle()
			if pending != "" || tool != "" || draft != "" || magnet || start || second || drag {
				t.Fatalf("switching to %s left a drawing draft: pending=%q tool=%q draft=%q magnet=%v start=%v second=%v drag=%v",
					next.name, pending, tool, draft, magnet, start, second, drag)
			}
		})
	}
}

func TestActiveDrawingToolTracksStateAndReacts(t *testing.T) {
	bars := historyBars(120)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 575, TestID: "chart"})
		if err := c.SetData(bars); err != nil {
			t.Error(err)
		}
		return core.View{
			Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
			Children: []core.Node{
				c.View(),
				core.Text{TestID: "tool", ContentFunc: func() string { return string(c.ActiveDrawingTool()) }},
			},
		}
	}, nsgotest.Size(1180, 620))
	app.Settle()
	check := func(want DrawingKind) {
		t.Helper()
		if got := app.Find("id:tool").Text; got != string(want) {
			t.Fatalf("reactive ActiveDrawingTool = %q, want %q", got, want)
		}
	}
	check("")

	var p1, p2 core.Point
	app.Post(func() {
		if got := c.ActiveDrawingTool(); got != "" {
			t.Fatalf("initial ActiveDrawingTool = %q", got)
		}
		if err := c.BeginDrawing(TrendLine); err != nil {
			t.Fatal(err)
		}
		if got := c.ActiveDrawingTool(); got != TrendLine {
			t.Fatalf("after BeginDrawing = %q", got)
		}
		vr := c.VisibleRange()
		f := c.coordinateFrameFor(c.bounds)
		a, ok1 := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[vr.From+5].Timestamp, Value: bars[vr.From+5].Close})
		b, ok2 := c.screenAt(f, DataPoint{Pane: PricePane, Timestamp: bars[vr.From+10].Timestamp, Value: bars[vr.From+10].Close})
		if !ok1 || !ok2 {
			t.Fatal("drawing anchor points are not convertible")
		}
		p1 = core.Point{X: core.Points(a.X), Y: core.Points(a.Y)}
		p2 = core.Point{X: core.Points(b.X), Y: core.Points(b.Y)}
	})
	app.Settle()
	check(TrendLine)

	app.PressAt("id:chart", p1)
	app.PressAt("id:chart", p2)
	app.Settle()
	check("")

	app.Post(func() {
		if err := c.BeginTextDrawing("note"); err != nil {
			t.Fatal(err)
		}
		if got := c.ActiveDrawingTool(); got != TextAnnotation {
			t.Fatalf("after BeginTextDrawing = %q", got)
		}
	})
	app.Settle()
	check(TextAnnotation)
	app.Post(func() {
		if !c.CancelDrawing() {
			t.Fatal("CancelDrawing reported no change")
		}
		if got := c.ActiveDrawingTool(); got != "" {
			t.Fatalf("after CancelDrawing = %q", got)
		}
	})
	app.Settle()
	check("")

	app.Post(func() {
		if err := c.BeginDrawing(HorizontalLine); err != nil {
			t.Fatal(err)
		}
		c.BeginMeasure()
		if got := c.ActiveDrawingTool(); got != "" || !c.MeasureActive() {
			t.Fatalf("after BeginMeasure: tool=%q measure=%v", got, c.MeasureActive())
		}
		if err := c.BeginDrawing(VerticalLine); err != nil {
			t.Fatal(err)
		}
		c.BeginBoxZoom()
		if got := c.ActiveDrawingTool(); got != "" || !c.BoxZoomActive() {
			t.Fatalf("after BeginBoxZoom: tool=%q box=%v", got, c.BoxZoomActive())
		}
	})
	app.Settle()
	check("")
}
