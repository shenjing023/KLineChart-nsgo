package render

import (
	"image/png"
	"io"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/compute"
	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/raster"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
	"golang.org/x/image/font/gofont/gomono"
)

func makeRenderBars(n int, startTS int64, stepMs int64, base float64) []data.Bar {
	bars := make([]data.Bar, n)
	for i := range bars {
		p := base + math.Sin(float64(i)/20)*8
		cl := p + float64(i%3-1)
		bars[i] = data.Bar{
			Timestamp: startTS + int64(i)*stepMs,
			Open:      p,
			High:      max(p, cl) + 0.8,
			Low:       min(p, cl) - 0.8,
			Close:     cl,
			Volume:    100_000 + float64(i%17)*250,
		}
	}
	return bars
}

func setupFixture(t testing.TB, count int, dualAxis, fitAll, withIndicators bool, markerCount int) (*data.Store, *compute.Engine, *scene.Model, scene.Viewport, map[scene.SeriesID]SeriesStyle, []MarkerItem) {
	t.Helper()
	var store data.Store
	if err := store.Replace(makeRenderBars(count, 1_790_000_000_000, 60_000, 125)); err != nil {
		t.Fatal(err)
	}
	eng := compute.NewEngine(time.UTC)
	eng.Reset(&store)
	model := scene.DefaultStockPreset(2)
	styles := make(map[scene.SeriesID]SeriesStyle)

	if dualAxis {
		if err := model.AddAxis(scene.PricePane, scene.AxisSpec{
			ID:        "left",
			Side:      scene.AxisLeft,
			Mode:      scene.ScaleLinear,
			Precision: 2,
		}); err != nil {
			t.Fatal(err)
		}
		var cmp data.Store
		if err := cmp.Replace(makeRenderBars(count, 1_790_000_000_000, 60_000, 3200)); err != nil {
			t.Fatal(err)
		}
		if err := model.AddSeries(scene.SeriesSpec{
			ID:     "cmp-index",
			Pane:   scene.PricePane,
			Axis:   "left",
			Kind:   scene.SeriesLine,
			Source: scene.SeriesSource{Kind: scene.SourceCompareStore, Store: &cmp},
			Align:  scene.AlignExact,
			ZIndex: 2,
		}); err != nil {
			t.Fatal(err)
		}
		styles["cmp-index"] = SeriesStyle{Color: gfx.RGB(0x38, 0xbd, 0xf8), LineWidth: 1.3, Label: "IDX"}
	}

	if withIndicators {
		maSpec, err := compute.NewMA("ma-def", compute.InputRef{}, 5, 10, 20)
		if err != nil {
			t.Fatal(err)
		}
		if err := eng.AddNode(maSpec); err != nil {
			t.Fatal(err)
		}
		maNode := maSpec.ID
		theme := DarkTheme()
		for i, lbl := range []string{"MA5", "MA10", "MA20"} {
			sid := scene.SeriesID("ma-" + lbl)
			if err := model.AddSeries(scene.SeriesSpec{
				ID:     sid,
				Pane:   scene.PricePane,
				Axis:   scene.DefaultAxis,
				Kind:   scene.SeriesLine,
				Source: scene.SeriesSource{Kind: scene.SourceComputeNode, Node: maNode, Output: i},
				ZIndex: 1,
			}); err != nil {
				t.Fatal(err)
			}
			styles[sid] = SeriesStyle{Color: theme.Average[i], LineWidth: 1.3, Label: lbl}
		}

		bollSpec, err := compute.NewBOLL("boll", compute.InputRef{}, 20, 2)
		if err != nil {
			t.Fatal(err)
		}
		if err := eng.AddNode(bollSpec); err != nil {
			t.Fatal(err)
		}
		bollNode := bollSpec.ID
		for i, lbl := range []string{"BOLL-M", "BOLL-U", "BOLL-L"} {
			sid := scene.SeriesID("boll-" + lbl)
			if err := model.AddSeries(scene.SeriesSpec{
				ID:     sid,
				Pane:   scene.PricePane,
				Axis:   scene.DefaultAxis,
				Kind:   scene.SeriesLine,
				Source: scene.SeriesSource{Kind: scene.SourceComputeNode, Node: bollNode, Output: i},
				ZIndex: 1,
			}); err != nil {
				t.Fatal(err)
			}
			styles[sid] = SeriesStyle{Color: DefaultSeriesPalette[i], LineWidth: 1.2, Label: lbl}
		}

		if err := model.AddPane(scene.PaneSpec{ID: "macd", Label: "MACD", Weight: 1.0}); err != nil {
			t.Fatal(err)
		}
		macdSpec, err := compute.NewMACD("macd", compute.InputRef{}, 12, 26, 9)
		if err != nil {
			t.Fatal(err)
		}
		if err := eng.AddNode(macdSpec); err != nil {
			t.Fatal(err)
		}
		macdNode := macdSpec.ID
		macdSpecs := []struct {
			id   scene.SeriesID
			kind scene.SeriesKind
			out  int
			col  gfx.Color
			lbl  string
		}{
			{"macd-dif", scene.SeriesLine, 0, DefaultSeriesPalette[0], "DIF"},
			{"macd-dea", scene.SeriesLine, 1, DefaultSeriesPalette[1], "DEA"},
			{"macd-hist", scene.SeriesHistogram, 2, DarkTheme().Rising, "MACD"},
		}
		for _, ms := range macdSpecs {
			if err := model.AddSeries(scene.SeriesSpec{
				ID:     ms.id,
				Pane:   "macd",
				Axis:   scene.DefaultAxis,
				Kind:   ms.kind,
				Source: scene.SeriesSource{Kind: scene.SourceComputeNode, Node: macdNode, Output: ms.out},
			}); err != nil {
				t.Fatal(err)
			}
			styles[ms.id] = SeriesStyle{Color: ms.col, FallingColor: DarkTheme().Falling, Label: ms.lbl}
		}
	}

	var vp scene.Viewport
	vp.Reset(count)
	if fitAll {
		vp.Resize(1140)
		vp.SetFitAll(true)
	} else {
		plotW := 1280.0 - 70.0
		vp.Resize(plotW)
		vp.Zoom(plotW/250.0, plotW)
	}

	var markers []MarkerItem
	if markerCount > 0 {
		markers = make([]MarkerItem, markerCount)
		for i := range markers {
			idx := i * max(1, count/markerCount)
			if idx >= count {
				idx = count - 1
			}
			markers[i] = MarkerItem{
				Pane:      scene.PricePane,
				Axis:      scene.DefaultAxis,
				Timestamp: store.Timestamp(idx),
				Above:     i%2 == 0,
				Glyph:     gfx.MarkerArrowDown,
				Text:      "9",
			}
		}
	}
	return &store, eng, model, vp, styles, markers
}

func TestFrameStateLazySubSnapshotReuse(t *testing.T) {
	store, eng, model, vp, _, _ := setupFixture(t, 500, true, false, false, 0)
	var fs FrameState
	s1 := fs.Commit(gfx.DirtyAll, CommitInput{
		Width: 1280, Height: 720, Model: model, VP: vp, Primary: store, Compute: eng,
		Cursor: CursorSnapshot{Shown: true, Index: 100, X: 300, Y: 200, Pane: scene.PricePane},
	})
	s2 := fs.Commit(gfx.DirtyCursor|gfx.DirtyHover, CommitInput{
		Width: 1280, Height: 720, Model: model, VP: vp, Primary: store, Compute: eng,
		Cursor: CursorSnapshot{Shown: true, Index: 120, X: 350, Y: 220, Pane: scene.PricePane},
	})
	if s2.Layout != s1.Layout {
		t.Fatal("DirtyCursor/DirtyHover unnecessarily recomputed LayoutSnapshot")
	}
	if s2.Scales != s1.Scales {
		t.Fatal("DirtyCursor/DirtyHover unnecessarily recomputed ScaleSnapshot")
	}
	if s2.Cursor == s1.Cursor || s2.Cursor.Index != 120 {
		t.Fatal("DirtyCursor did not refresh CursorSnapshot")
	}
	s3 := fs.Commit(gfx.DirtyTail, CommitInput{Cursor: *s2.Cursor})
	if s3.Cursor != s2.Cursor {
		t.Fatal("unchanged cursor allocated a snapshot on tail update")
	}
}

func TestNormal250BarsCommandBudget(t *testing.T) {
	store, eng, model, vp, styles, _ := setupFixture(t, 100_000, false, false, false, 0)
	// Add default MA5/10/20 to match M0 BenchmarkRecordPlot250 fixture.
	maSpec, err := compute.NewMA("ma-def", compute.InputRef{}, 5, 10, 20)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.AddNode(maSpec); err != nil {
		t.Fatal(err)
	}
	maNode := maSpec.ID
	for i, lbl := range []string{"MA5", "MA10", "MA20"} {
		sid := scene.SeriesID("ma-" + lbl)
		_ = model.AddSeries(scene.SeriesSpec{
			ID: sid, Pane: scene.PricePane, Axis: scene.DefaultAxis, Kind: scene.SeriesLine,
			Source: scene.SeriesSource{Kind: scene.SourceComputeNode, Node: maNode, Output: i},
		})
		styles[sid] = SeriesStyle{Color: DarkTheme().Average[i], LineWidth: 1.3, Label: lbl}
	}

	var fs FrameState
	snap := fs.Commit(gfx.DirtyAll, CommitInput{Width: 1280, Height: 640, Model: model, VP: vp, Primary: store, Compute: eng})
	vis := snap.Layout.Time.Visible()
	if vis.To-vis.From != 250 {
		t.Fatalf("visible = %d, want 250", vis.To-vis.From)
	}
	var pl Pipeline
	d := core.NewDrawing(nil)
	np := NewNSGoPainter(d)
	req := FrameRequest{
		Layout:       *snap.Layout,
		Scales:       snap.Scales.Scales,
		Model:        model,
		Primary:      store,
		Compute:      eng,
		Theme:        DarkTheme(),
		Pixel:        gfx.NewPixelAlign(1, 0),
		SeriesStyles: styles,
		Timezone:     time.UTC,
		Precision:    2,
	}
	pl.Execute(np, ScopeBasePlot, &req)
	if len(d.Ops) > 2000 {
		t.Fatalf("250-bar normal core.Drawing.Ops = %d, exceeds 2000 budget", len(d.Ops))
	}
	// Verify all 3 MA lines actually recorded stroke polylines (not silently NaN from swapped row/plot indices).
	var tape gfx.Tape
	pl.Execute(&tape, ScopeBasePlot|ScopeLegends, &req)
	polylines := 0
	for _, op := range tape.Ops {
		if op.Kind == gfx.OpStrokePolyline {
			polylines++
		}
	}
	if polylines < 3 {
		t.Fatalf("expected >= 3 indicator StrokePolyline batches in normal mode, got %d", polylines)
	}
	t.Logf("250-bar normal core.Drawing.Ops = %d (budget <= 2000), polylines = %d", len(d.Ops), polylines)
}

func TestFitAll100KDualAxisPanoramicBudget(t *testing.T) {
	store, eng, model, vp, styles, markers := setupFixture(t, 100_000, true, true, true, 2000)
	var fs FrameState
	snap := fs.Commit(gfx.DirtyAll, CommitInput{Width: 1280, Height: 720, Model: model, VP: vp, Primary: store, Compute: eng})
	vis := snap.Layout.Time.Visible()
	if vis.From != 0 || vis.To != 100_000 {
		t.Fatalf("FitAll visible = [%d, %d), want [0, 100000)", vis.From, vis.To)
	}
	if i0, ok0 := snap.Layout.Time.Pick(0); !ok0 || i0 != 0 {
		t.Fatalf("left edge Pick(0) = (%d, %v), want (0, true)", i0, ok0)
	}
	if iN, okN := snap.Layout.Time.Pick(snap.Layout.PlotWidth - 0.01); !okN || iN != 99_999 {
		t.Fatalf("right edge Pick = (%d, %v), want (99999, true)", iN, okN)
	}

	var pl Pipeline
	req := FrameRequest{
		Layout:        *snap.Layout,
		Scales:        snap.Scales.Scales,
		Model:         model,
		Primary:       store,
		Compute:       eng,
		Theme:         DarkTheme(),
		Pixel:         gfx.NewPixelAlign(1.5, 0),
		SeriesStyles:  styles,
		Markers:       markers,
		ShowLastPrice: true,
		ShowLegends:   true,
		Timezone:      time.UTC,
		Precision:     2,
	}

	var tape gfx.Tape
	pl.Execute(&tape, ScopeBasePlot|ScopeMarkers|ScopeLastPrice|ScopeLegends, &req)
	if tape.Len() > 120 {
		t.Fatalf("100k FitAll gfx.Tape batch calls = %d, exceeds 120 budget", tape.Len())
	}

	d := core.NewDrawing(nil)
	np := NewNSGoPainter(d)
	// Warm scratch buffers then measure steady-state record time & Ops count.
	pl.Execute(np, ScopeBasePlot|ScopeMarkers|ScopeLastPrice|ScopeLegends, &req)
	d.Reset()
	np.Reset(d)
	start := time.Now()
	pl.Execute(np, ScopeBasePlot|ScopeMarkers|ScopeLastPrice|ScopeLegends, &req)
	elapsed := time.Since(start)
	if len(d.Ops) > 8000 {
		t.Fatalf("100k FitAll core.Drawing.Ops = %d, exceeds 8000 budget", len(d.Ops))
	}
	t.Logf("100k FitAll dual-axis + MA + BOLL + MACD + 2000 markers: Tape=%d (<=120), Drawing.Ops=%d (<=8000), record=%v (<1ms target)",
		tape.Len(), len(d.Ops), elapsed)
}

func TestPanSlabDualAxisAndOverlayWidening(t *testing.T) {
	store, eng, model, vp, _, _ := setupFixture(t, 1000, true, false, false, 0)
	if err := model.AddAxis(scene.PricePane, scene.AxisSpec{
		ID: "overlay", Side: scene.AxisOverlay, Mode: scene.ScaleLinear, TopMarginFrac: 0.75,
	}); err != nil {
		t.Fatal(err)
	}
	var fs FrameState
	s1 := fs.Commit(gfx.DirtyAll, CommitInput{Width: 1280, Height: 720, Model: model, VP: vp, Primary: store, Compute: eng})
	vp.Pan(-10)
	s2 := fs.Commit(gfx.DirtyViewport, CommitInput{Width: 1280, Height: 720, Model: model, VP: vp, Primary: store, Compute: eng})

	slab, changed, ok := BuildOrReusePanSlab(nil, *s2.Layout, s1.Scales.Scales, s2.Scales.Scales, 1.5)
	if !ok || !changed || slab == nil {
		t.Fatalf("initial BuildOrReusePanSlab = (%v, %v, %v), want (non-nil, true, true)", slab, changed, ok)
	}
	// Verify all active axes (right, left, overlay, volume) are present in slab.Scales.
	for _, key := range []scene.AxisKey{
		{Pane: scene.PricePane, Axis: scene.DefaultAxis},
		{Pane: scene.PricePane, Axis: "left"},
		{Pane: scene.PricePane, Axis: "overlay"},
		{Pane: scene.VolumePane, Axis: scene.DefaultAxis},
	} {
		if _, exists := slab.Scales[key]; !exists {
			t.Fatalf("PanSlab missing active axis %+v", key)
		}
	}
	// Small pan inside guard with unchanged/narrower scales must reuse slab (changed == false).
	vp.Pan(-0.2)
	s3 := fs.Commit(gfx.DirtyViewport, CommitInput{Width: 1280, Height: 720, Model: model, VP: vp, Primary: store, Compute: eng})
	slab2, changed2, ok2 := BuildOrReusePanSlab(slab, *s3.Layout, s2.Scales.Scales, s3.Scales.Scales, 1.5)
	if !ok2 || changed2 || slab2 != slab {
		t.Fatalf("expected slab reuse on sub-bar pan, got changed=%v same=%v", changed2, slab2 == slab)
	}
}

func BenchmarkPipelineExport1080p(b *testing.B) {
	store, eng, model, vp, styles, _ := setupFixture(b, 100_000, false, false, true, 0)
	var fs FrameState
	snap := fs.Commit(gfx.DirtyAll, CommitInput{Width: 1920, Height: 1080, Model: model, VP: vp, Primary: store, Compute: eng})
	fonts := raster.NewFontEngine(gomono.TTF)
	req := FrameRequest{
		Layout:        *snap.Layout,
		Scales:        snap.Scales.Scales,
		Model:         model,
		Primary:       store,
		Compute:       eng,
		Theme:         DarkTheme(),
		Pixel:         gfx.NewPixelAlign(1.0, 0),
		Measurer:      fonts,
		SeriesStyles:  styles,
		ShowLastPrice: true,
		ShowLegends:   true,
		Timezone:      time.UTC,
		Precision:     2,
		ForExport:     true,
	}

	var pl Pipeline
	var sample gfx.Tape
	pl.Execute(&sample, ScopeFullExport, &req)

	b.Run("record_tape", func(b *testing.B) {
		var tape gfx.Tape
		b.ReportAllocs()
		for b.Loop() {
			tape.Reset()
			pl.Execute(&tape, ScopeFullExport, &req)
		}
		b.ReportMetric(float64(sample.Len()), "batches/op")
	})

	b.Run("raster", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = raster.Rasterize(&sample, 1920, 1080, 1.0, fonts)
		}
	})

	img := raster.Rasterize(&sample, 1920, 1080, 1.0, fonts)
	b.Run("png_encode", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := png.Encode(io.Discard, img); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkFitAll100KDualAxis(b *testing.B) {
	store, eng, model, vp, styles, markers := setupFixture(b, 100_000, true, true, true, 2000)
	var fs FrameState
	snap := fs.Commit(gfx.DirtyAll, CommitInput{Width: 1280, Height: 720, Model: model, VP: vp, Primary: store, Compute: eng})
	req := FrameRequest{
		Layout:        *snap.Layout,
		Scales:        snap.Scales.Scales,
		Model:         model,
		Primary:       store,
		Compute:       eng,
		Theme:         DarkTheme(),
		Pixel:         gfx.NewPixelAlign(1.5, 0),
		SeriesStyles:  styles,
		Markers:       markers,
		ShowLastPrice: true,
		ShowLegends:   true,
		Timezone:      time.UTC,
		Precision:     2,
	}
	var pl Pipeline
	d := core.NewDrawing(nil)
	np := NewNSGoPainter(d)
	b.ReportAllocs()
	for b.Loop() {
		d.Reset()
		np.Reset(d)
		pl.Execute(np, ScopeBasePlot|ScopeMarkers|ScopeLastPrice|ScopeLegends, &req)
	}
}

func TestPipelineForgetComparisonReleasesCache(t *testing.T) {
	var pl Pipeline
	var st data.Store
	pl.cmpCaches = map[scene.SeriesID]*scene.AlignedLODCache{"removed": {}}
	pl.seriesBuf = []scene.SeriesSpec{{ID: "removed", Source: scene.SeriesSource{Kind: scene.SourceCompareStore, Store: &st}}}
	pl.ForgetComparison("removed")
	if len(pl.cmpCaches) != 0 || len(pl.seriesBuf) != 0 || pl.seriesBuf[:cap(pl.seriesBuf)][0].Source.Store != nil {
		t.Fatal("pipeline retains detached comparison")
	}
}

func TestBoundedLabelCacheMatchesCanonical(t *testing.T) {
	var c labelCache
	for i := 0; i < 65; i++ {
		scale := scene.PriceScale{Low: float64(i) - 20, High: float64(i) + 30, Base: 40, Mode: scene.ScaleLinear}
		switch i % 3 {
		case 1:
			scale.Low, scale.Mode = 1, scene.ScaleLog
		case 2:
			scale.Mode = scene.ScalePercent
		}
		limit, precision := 2+i%4, i%5
		suffix := ""
		if i%2 == 0 {
			suffix = "USD"
		}
		vals, n := scene.PriceTicks(scale, limit, math.Pow10(-precision))
		want := make([]formattedTick, 0, n)
		last := ""
		for _, v := range vals[:n] {
			lbl := FormatAxisValue(scale, v, precision, suffix)
			if lbl != last {
				want = append(want, formattedTick{value: v, label: lbl})
				last = lbl
			}
		}
		for range 2 {
			got := c.axis(scale, limit, precision, suffix)
			if len(got) != len(want) {
				t.Fatalf("tick cardinality mismatch")
			}
			for j, g := range got {
				if g != want[j] {
					t.Fatalf("tick cache mismatch: %+v vs %+v", g, want[j])
				}
			}
		}
	}
	ts := int64(1_790_000_000_000)
	locs := []*time.Location{nil, time.FixedZone("Shanghai", 8*3600), time.FixedZone("New York", -5*3600)}
	for i := 0; i < 70; i++ {
		for _, loc := range locs {
			v := ts + int64(i)*60_000
			for _, f := range []string{"15:04", "2006-01-02 15:04", "01-02", "2006-01"} {
				if got, want := c.date(v, loc, f), FormatDate(v, loc, f); got != want {
					t.Fatalf("date cache mismatch %q vs %q", got, want)
				}
			}
		}
	}
}

func TestHollowStrokeBatchGuard(t *testing.T) {
	safe := []gfx.Rect{{X: 2, Y: 2, W: 3, H: 10}, {X: 8, Y: 3, W: 3, H: 7}}
	if !disjointStrokeRects(safe, 1) {
		t.Fatal("disjoint opaque stroke geometry should allow batching")
	}
	near := []gfx.Rect{{X: 2, Y: 2, W: 3, H: 10}, {X: 5.5, Y: 3, W: 3, H: 7}}
	if disjointStrokeRects(near, 1) {
		t.Fatal("overlapping antialias coverage must not batch")
	}
	a, b := core.NewDrawing(nil), core.NewDrawing(nil)
	pa, pb := NewNSGoPainter(a), NewNSGoPainter(b)
	for _, r := range safe {
		pa.RoundRectPanel(r, 0, 0, gfx.RGB(1, 2, 3), 1)
	}
	pb.strokeRects(gfx.RGB(1, 2, 3), 1, safe)
	if len(b.Ops) >= len(a.Ops) {
		t.Fatalf("batch did not reduce commands: %d vs %d", len(b.Ops), len(a.Ops))
	}
}

func BenchmarkHollowRectRecording(b *testing.B) {
	rects := make([]gfx.Rect, 128)
	for i := range rects {
		rects[i] = gfx.Rect{X: float64(8 * i), Y: 10 + float64(i%5), W: 3, H: 15}
	}
	if !disjointStrokeRects(rects, 1) {
		b.Fatal("invalid disjoint fixture")
	}
	for _, batch := range []bool{false, true} {
		name := "individual"
		if batch {
			name = "batch"
		}
		b.Run(name, func(b *testing.B) {
			d := core.NewDrawing(nil)
			p := NewNSGoPainter(d)
			col := gfx.RGB(255, 90, 20)
			b.ReportAllocs()
			for b.Loop() {
				d.Reset()
				p.Reset(d)
				if batch {
					p.strokeRects(col, 1, rects)
				} else {
					for _, r := range rects {
						p.RoundRectPanel(r, 0, 0, col, 1)
					}
				}
			}
			b.ReportMetric(float64(len(d.Ops)), "commands/op")
		})
	}
}

func TestMarkersUseTargetAxisAndNonoverlappingStack(t *testing.T) {
	store, eng, model, vp, _, _ := setupFixture(t, 300, true, false, true, 0)
	var fs FrameState
	snap := fs.Commit(gfx.DirtyAll, CommitInput{Width: 1280, Height: 720, Model: model, VP: vp, Primary: store, Compute: eng})
	ts := store.Timestamp(299)
	req := FrameRequest{Layout: *snap.Layout, Scales: snap.Scales.Scales, Model: model, Primary: store, Compute: eng, Theme: DarkTheme(), Pixel: gfx.NewPixelAlign(1, 0)}
	for _, pane := range req.Layout.Panes {
		axis := scene.DefaultAxis
		if pane.ID == scene.PricePane {
			axis = "left"
		}
		top, bottom, ok := pane.AxisRect(axis)
		if !ok || bottom-top < 28 {
			continue
		}
		req.Markers = nil
		for i := 0; i < 3; i++ {
			req.Markers = append(req.Markers, MarkerItem{Pane: pane.ID, Axis: axis, Timestamp: ts, Above: true, Glyph: gfx.MarkerSquare, Text: "M"})
		}
		var tape gfx.Tape
		var pl Pipeline
		pl.Execute(&tape, ScopeMarkers, &req)
		if len(tape.Rects) == 0 {
			t.Fatalf("%s: missing markers", pane.ID)
		}
		for i, rect := range tape.Rects {
			if rect.Y < top || rect.Y+rect.H > bottom {
				t.Fatalf("%s#%d: glyph outside axis %v [%g,%g]", pane.ID, i, rect, top, bottom)
			}
			for _, prev := range tape.Rects[:i] {
				if math.Abs(rect.Y-prev.Y) < rect.H {
					t.Fatalf("%s: overlapping stack %v and %v", pane.ID, prev, rect)
				}
			}
		}
		for _, op := range tape.Ops {
			if op.Kind == gfx.OpDrawText && (op.Y-6 < top || op.Y+6 > bottom) {
				t.Fatalf("%s: text outside axis: %g [%g,%g]", pane.ID, op.Y, top, bottom)
			}
		}
	}
}

func TestHollowCandleStrokeAlignsToPixelCenters(t *testing.T) {
	store, eng, model, vp, _, _ := setupFixture(t, 300, false, false, false, 0)
	var fs FrameState
	snap := fs.Commit(gfx.DirtyAll, CommitInput{Width: 1280, Height: 720, Model: model, VP: vp, Primary: store, Compute: eng})
	idx := 299 // rising
	if store.Close(idx) <= store.Open(idx) {
		t.Fatal("fixture needs rising candle")
	}
	r := scene.Range{From: idx, To: idx + 1}
	for _, dpi := range []float64{1, 1.25, 1.5} {
		px := gfx.NewPixelAlign(dpi, 0)
		req := FrameRequest{Layout: *snap.Layout, Primary: store, Theme: DarkTheme(), Pixel: px, PriceStyle: PriceHollow}
		var pl Pipeline
		var tape gfx.Tape
		scale := scene.PriceScale{Low: store.Open(idx) - 1, High: store.Close(idx) + 1}
		pl.drawPrimaryOHLC(&tape, &req, 100, 200, scale, r, r, 0)
		x := req.Layout.Time.Center(idx)
		lx, w := px.SpanX(x-CandleWidth(req.Layout.Time.Space())/2, CandleWidth(req.Layout.Time.Space()))
		ty, h := px.SpanY(scale.Y(store.Open(idx), 100, 200), scale.Y(store.Close(idx), 100, 200))
		if w <= 2*px.Width() || h <= 2*px.Width() {
			t.Fatal("fixture needs wide tall candle")
		}
		img := raster.Rasterize(&tape, int(1280*dpi), int(720*dpi), dpi, nil)
		left := int(math.Round(lx * dpi))
		row := int(math.Round((ty + h/2) * dpi))
		if got := img.RGBAAt(left, row).A; got < 250 {
			t.Fatalf("dpi=%g inner column alpha=%d", dpi, got)
		}
		if got := img.RGBAAt(left-1, row).A; got != 0 {
			t.Fatalf("dpi=%g outer column alpha=%d", dpi, got)
		}
	}
}

func TestCustomHollowVolumeStrokeAndNarrowFill(t *testing.T) {
	store, eng, model, vp, _, _ := setupFixture(t, 300, false, false, false, 0)
	var fs FrameState
	snap := fs.Commit(gfx.DirtyAll, CommitInput{Width: 1280, Height: 720, Model: model, VP: vp, Primary: store, Compute: eng})
	idx := 299
	r := scene.Range{From: idx, To: idx + 1}
	for _, dpi := range []float64{1, 1.25, 1.5} {
		px := gfx.NewPixelAlign(dpi, 20/dpi)
		req := FrameRequest{Layout: *snap.Layout, Primary: store, Theme: DarkTheme(), Pixel: px, VolumeStyleFn: func(data.Bar, int) (gfx.Color, bool, bool) { return gfx.RGB(255, 80, 40), true, true }}
		var pl Pipeline
		var tape gfx.Tape
		scale := scene.PriceScale{Low: 0, High: store.Volume(idx) * 2}
		origin := -20 / dpi
		pl.drawPrimaryVolume(&tape, &req, 100, 200, scale, r, origin)
		x := origin + req.Layout.Time.Center(idx)
		lx, w := px.SpanX(x-CandleWidth(req.Layout.Time.Space())/2, CandleWidth(req.Layout.Time.Space()))
		ty, h := px.SpanY(scale.Y(store.Volume(idx), 100, 200), 200)
		if w <= 2*px.Width() || h <= 2*px.Width() {
			t.Fatal("fixture needs wide tall volume pillar")
		}
		img := raster.Rasterize(&tape, int(1280*dpi), int(720*dpi), dpi, nil)
		left := int(math.Round(lx * dpi))
		row := int(math.Round((ty + h/2) * dpi))
		if got := img.RGBAAt(left, row).A; got < 250 {
			t.Fatalf("dpi=%g inner column alpha=%d", dpi, got)
		}
		if got := img.RGBAAt(left-1, row).A; got != 0 {
			t.Fatalf("dpi=%g outer column alpha=%d", dpi, got)
		}
		tape.Reset()
		pl.drawPrimaryVolume(&tape, &req, 100, 100+px.Width(), scale, r, origin)
		if len(tape.Rects) != 1 || tape.Ops[0].Kind != gfx.OpFillRects {
			t.Fatal("narrow hollow pillar not filled")
		}
	}
}

func legendFixture(t testing.TB) FrameRequest {
	store, eng, model, vp, styles, _ := setupFixture(t, 300, true, false, true, 0)
	var fs FrameState
	snap := fs.Commit(gfx.DirtyAll, CommitInput{Width: 1280, Height: 720, Model: model, VP: vp, Primary: store, Compute: eng})
	return FrameRequest{Layout: *snap.Layout, Scales: snap.Scales.Scales, Model: model, Primary: store, Compute: eng, SeriesStyles: styles, Theme: DarkTheme(), Pixel: gfx.NewPixelAlign(1, 0), Timezone: time.UTC, ShowLegends: true}
}
func TestLegendsRefreshModelOrderAndReleaseRemovedSeries(t *testing.T) {
	req := legendFixture(t)
	var pl Pipeline
	var direct, after, base gfx.Tape
	pl.Execute(&direct, ScopeLegends, &req)
	pl.Execute(&base, ScopeBasePlot, &req)
	pl.Execute(&after, ScopeLegends, &req)
	if !reflect.DeepEqual(direct, after) {
		t.Fatal("legend order/color/content changed after base recording")
	}
	if !reflect.DeepEqual(pl.seriesBuf, req.Model.Series()) {
		t.Fatal("legend scratch order not restored to model order")
	}
	if !req.Model.RemoveSeries("cmp-index") {
		t.Fatal("missing compare series")
	}
	after.Reset()
	pl.Execute(&after, ScopeLegends, &req)
	for _, s := range pl.seriesBuf[:cap(pl.seriesBuf)] {
		if s.ID == "cmp-index" || s.Source.Store != nil {
			t.Fatal("retained removed compare reference")
		}
	}
}
func BenchmarkLegends(b *testing.B) {
	req := legendFixture(b)
	var tape gfx.Tape
	var pl Pipeline
	pl.Execute(&tape, ScopeLegends, &req)
	b.ReportAllocs()
	for b.Loop() {
		tape.Reset()
		pl.Execute(&tape, ScopeLegends, &req)
	}
}
