package scene

import (
	"errors"
	"maps"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/shenjing023/KLineChart-nsgo/internal/compute"
	"github.com/shenjing023/KLineChart-nsgo/internal/data"
)

func makeSceneBars(startTS int64, n int, step int64, basePrice float64) []data.Bar {
	out := make([]data.Bar, n)
	for i := range n {
		p := basePrice + math.Sin(float64(i)/30)*10
		cl := p + float64(i%3-1)*0.5
		out[i] = data.Bar{
			Timestamp: startTS + int64(i)*step,
			Open:      p,
			High:      max(p, cl) + 1.5,
			Low:       min(p, cl) - 1.5,
			Close:     cl,
			Volume:    1000 + float64(i%500)*10,
		}
	}
	return out
}

func TestFitAll100KWithDualAxes(t *testing.T) {
	const count = 100_000
	const step = int64(60_000)
	var store data.Store
	bars := makeSceneBars(1_700_000_000_000, count, step, 100)
	if err := store.Replace(bars); err != nil {
		t.Fatal(err)
	}

	m := DefaultStockPreset(2)
	if err := m.AddAxis(PricePane, AxisSpec{ID: "left", Side: AxisLeft, Mode: ScaleLinear, Precision: 2}); err != nil {
		t.Fatal(err)
	}

	var vp Viewport
	vp.Reset(count)
	if !vp.SetFitAll(true) {
		t.Fatal("SetFitAll(true) should report changed")
	}

	layout := m.Layout(1280, 720, vp)
	if layout.LeftAxisW <= 0 || layout.RightAxisW <= 0 || layout.PlotWidth <= 0 {
		t.Fatalf("unexpected dual-axis layout widths: %+v", layout)
	}
	if !layout.Time.FitAll() || !layout.Time.LODActive() {
		t.Fatalf("expected FitAll && LODActive, got space=%v", layout.Time.Space())
	}
	vis := layout.Time.Visible()
	if vis != (Range{From: 0, To: count}) {
		t.Fatalf("FitAll visible = %+v, want [0, %d)", vis, count)
	}

	// Verify first/last timestamps and left/right edge Pick hits.
	if store.Timestamp(vis.From) != bars[0].Timestamp || store.Timestamp(vis.To-1) != bars[count-1].Timestamp {
		t.Fatal("first/last visible timestamp mismatch")
	}
	if idx, ok := layout.Time.Pick(0); !ok || idx != 0 {
		t.Fatalf("Pick(0) = (%d,%v), want (0,true)", idx, ok)
	}
	if idx, ok := layout.Time.Pick(layout.PlotWidth - 1e-6); !ok || idx != count-1 {
		t.Fatalf("Pick(right edge) = (%d,%v), want (%d,true)", idx, ok, count-1)
	}
	if _, ok := layout.Time.Pick(-0.1); ok {
		t.Fatal("Pick(-0.1) should miss")
	}
	if _, ok := layout.Time.Pick(layout.PlotWidth); ok {
		t.Fatal("Pick(PlotWidth) should miss")
	}

	// Prepend and Resize preserve FitAll exact visibility.
	prep := makeSceneBars(bars[0].Timestamp-500*step, 500, step, 95)
	if err := store.Prepend(prep); err != nil {
		t.Fatal(err)
	}
	vp.Prepend(len(prep))
	layout2 := m.Layout(1000, 600, vp)
	if vis2 := layout2.Time.Visible(); vis2 != (Range{From: 0, To: count + len(prep)}) {
		t.Fatalf("FitAll after prepend/resize = %+v, want [0,%d)", vis2, count+len(prep))
	}

	// Manual Zoom and Pan exit FitAll.
	vp.Resize(layout2.PlotWidth)
	if !vp.Zoom(8, layout2.PlotWidth/2) || vp.FitAll() {
		t.Fatal("manual Zoom should exit FitAll")
	}
	vp.SetFitAll(true)
	if !vp.Pan(-10) || vp.FitAll() {
		t.Fatal("manual Pan should exit FitAll")
	}
}

func TestDualAxisGlobalAlignmentAndOverlayFraction(t *testing.T) {
	m := DefaultStockPreset(4)
	if err := m.AddAxis(PricePane, AxisSpec{ID: "cmp", Side: AxisLeft, Precision: 3, UnitSuffix: "%"}); err != nil {
		t.Fatal(err)
	}
	if err := m.AddAxis(PricePane, AxisSpec{ID: "vol-overlay", Side: AxisOverlay, PinZero: true, TopMarginFrac: 0.80}); err != nil {
		t.Fatal(err)
	}
	if err := m.AddPane(PaneSpec{ID: "macd", Label: "MACD", Weight: 1.0}); err != nil {
		t.Fatal(err)
	}

	// Invalid mutations rejected.
	if err := m.SetPaneCollapsed(PricePane, true); !errors.Is(err, ErrPane) {
		t.Fatalf("collapsing PricePane err = %v, want ErrPane", err)
	}
	if err := m.RemovePane(PricePane); !errors.Is(err, ErrPane) {
		t.Fatalf("removing PricePane err = %v, want ErrPane", err)
	}
	if err := m.RemoveAxis(PricePane, DefaultAxis); !errors.Is(err, ErrAxis) {
		t.Fatalf("removing DefaultAxis err = %v, want ErrAxis", err)
	}
	if err := m.AddAxis(PricePane, AxisSpec{ID: "bad-ov", Side: AxisOverlay, TopMarginFrac: 0.7, BottomMarginFrac: 0.4}); !errors.Is(err, ErrAxis) {
		t.Fatalf("invalid AxisOverlay fractions err = %v, want ErrAxis", err)
	}

	var vp Viewport
	vp.Reset(500)
	layout := m.Layout(1280, 720, vp)
	if len(layout.Panes) != 3 {
		t.Fatalf("visible panes = %d, want 3", len(layout.Panes))
	}
	// All panes share the same global PlotLeft & PlotWidth.
	if layout.LeftAxisW <= 70 || layout.PlotLeft != layout.LeftAxisW {
		t.Fatalf("left axis width = %v, PlotLeft = %v", layout.LeftAxisW, layout.PlotLeft)
	}
	priceLayout, ok := layout.PaneByID(PricePane)
	if !ok {
		t.Fatal("missing PricePane layout")
	}
	ovTop, ovBot, ok := priceLayout.AxisRect("vol-overlay")
	if !ok {
		t.Fatal("missing vol-overlay axis rect")
	}
	wantTop := priceLayout.Top + (priceLayout.Bottom-priceLayout.Top)*0.80
	if math.Abs(ovTop-wantTop) > 1e-9 || math.Abs(ovBot-priceLayout.Bottom) > 1e-9 {
		t.Fatalf("AxisOverlay rect = [%v,%v], want [%v,%v]", ovTop, ovBot, wantTop, priceLayout.Bottom)
	}
	// Non-overlay axes reserve PaneHeaderReserve at the top of each pane so legends never overlap data.
	defTop, defBot, ok := priceLayout.AxisRect(DefaultAxis)
	if !ok || defTop != priceLayout.Top+PaneHeaderReserve || defBot != priceLayout.Bottom-PaneBottomInset {
		t.Fatalf("default axis rect = [%v,%v], want [%v,%v]", defTop, defBot, priceLayout.Top+PaneHeaderReserve, priceLayout.Bottom-PaneBottomInset)
	}

	// Two-pane continuous weight transition: nudging PriceWeight by +0.01 moves PriceBottom < 1 pt.
	m2 := DefaultStockPreset(2)
	lA := m2.Layout(1280, 620, vp)
	_ = m2.SetPaneWeight(PricePane, DefaultPriceWeight+0.01)
	lB := m2.Layout(1280, 620, vp)
	pA, _ := lA.PaneByID(PricePane)
	pB, _ := lB.PaneByID(PricePane)
	if diff := math.Abs(pB.Bottom - pA.Bottom); diff >= 1.0 {
		t.Fatalf("non-continuous two-pane weight step: diff=%v pt", diff)
	}
}

func TestCrossSymbolAlignNormalAndLOD(t *testing.T) {
	const step = int64(60_000)
	var primary, secondary data.Store
	pBars := makeSceneBars(1_700_000_000_000, 1000, step, 100)
	// Secondary skips every 3rd bar and starts 5 bars later (simulating halts / late listing).
	sBars := make([]data.Bar, 0, 700)
	for i := 5; i < 1000; i++ {
		if i%3 == 0 {
			continue
		}
		b := pBars[i]
		b.Open *= 0.2
		b.High *= 0.2
		b.Low *= 0.2
		b.Close *= 0.2
		sBars = append(sBars, b)
	}
	if err := primary.Replace(pBars); err != nil {
		t.Fatal(err)
	}
	if err := secondary.Replace(sBars); err != nil {
		t.Fatal(err)
	}

	vis := Range{From: 0, To: 30}
	exact := AlignVisibleInto(&primary, &secondary, vis, AlignExact, nil)
	floor := AlignVisibleInto(&primary, &secondary, vis, AlignFloor, nil)
	if len(exact) != 30 || len(floor) != 30 {
		t.Fatalf("aligned len mismatch: exact=%d floor=%d", len(exact), len(floor))
	}
	// Bars 0..4 precede secondary start -> both -1.
	for i := range 5 {
		if exact[i] != -1 || floor[i] != -1 {
			t.Fatalf("bar %d before secondary start: exact=%d floor=%d", i, exact[i], floor[i])
		}
	}
	// Bar 6 is skipped in secondary (6%3==0): exact=-1, floor maps to bar 5 (secondary index 0).
	if exact[6] != -1 {
		t.Fatalf("exact[6] = %d, want -1", exact[6])
	}
	if floor[6] != 0 || secondary.Timestamp(floor[6]) != pBars[5].Timestamp {
		t.Fatalf("floor[6] = %d, want 0 (ts=%d)", floor[6], pBars[5].Timestamp)
	}

	// LOD alignment in FitAll mode + ComputeScales integration.
	m := DefaultStockPreset(2)
	if err := m.AddAxis(PricePane, AxisSpec{ID: "cmp", Side: AxisLeft, Precision: 2}); err != nil {
		t.Fatal(err)
	}
	if err := m.AddSeries(SeriesSpec{
		ID:     "cmp-series",
		Pane:   PricePane,
		Axis:   "cmp",
		Kind:   SeriesLine,
		Source: SeriesSource{Kind: SourceCompareStore, Store: &secondary},
		Align:  AlignFloor,
	}); err != nil {
		t.Fatal(err)
	}

	eng := compute.NewEngine(time.UTC)
	maSpec, _ := compute.NewMA("ma20", compute.InputRef{Kind: compute.InputClose}, 20)
	_ = eng.AddNode(maSpec)
	eng.Reset(&primary)
	_ = m.AddSeries(SeriesSpec{
		ID:     "ma20",
		Pane:   PricePane,
		Axis:   DefaultAxis,
		Kind:   SeriesLine,
		Source: SeriesSource{Kind: SourceComputeNode, Node: "ma20", Output: 0},
	})

	var vp Viewport
	vp.Reset(primary.Len())
	vp.SetFitAll(true)
	layout := m.Layout(400, 300, vp) // 400-140 = 260 plot width -> space=0.26 < 1.5 -> LODActive
	if !layout.Time.LODActive() {
		t.Fatal("expected LODActive")
	}
	scales := m.ComputeScales(&primary, eng, layout, layout.Time.Visible())
	rightScale := scales[AxisKey{Pane: PricePane, Axis: DefaultAxis}]
	leftScale := scales[AxisKey{Pane: PricePane, Axis: "cmp"}]
	if rightScale.High <= rightScale.Low || leftScale.High <= leftScale.Low {
		t.Fatalf("invalid scales: right=%+v left=%+v", rightScale, leftScale)
	}
	// Secondary is 0.2x of primary, so left scale high should be roughly 0.2x right scale high.
	if leftScale.High > rightScale.High*0.35 {
		t.Fatalf("left compare scale did not isolate from right scale: left=%+v right=%+v", leftScale, rightScale)
	}
}

func TestHybridAnchorReadOnlyAndNormalization(t *testing.T) {
	const step = int64(60_000)
	var store data.Store
	bars := makeSceneBars(1_700_000_000_000, 50, step, 100)
	if err := store.Replace(bars); err != nil {
		t.Fatal(err)
	}

	if err := ValidateAnchor(Anchor{Timestamp: 1, OffsetBars: -1, Value: 100}); !errors.Is(err, ErrInvalidAnchor) {
		t.Fatalf("negative OffsetBars err = %v", err)
	}
	if err := ValidateAnchor(Anchor{Timestamp: 1, OffsetBars: MaxOffsetBars + 1, Value: 100}); !errors.Is(err, ErrInvalidAnchor) {
		t.Fatalf("huge OffsetBars err = %v", err)
	}
	if err := ValidateAnchor(Anchor{Timestamp: 1, Value: math.NaN()}); !errors.Is(err, ErrInvalidAnchor) {
		t.Fatalf("NaN Value err = %v", err)
	}

	// Future anchor anchored to last bar + 12 slots.
	future := Anchor{Timestamp: bars[49].Timestamp, OffsetBars: 12, Value: 105.5}
	idx, exact, ok := ResolveAnchor(&store, future)
	if !ok || !exact || idx != 61 {
		t.Fatalf("ResolveAnchor(future) = (%d,%v,%v), want (61,true,true)", idx, exact, ok)
	}
	// Appending new bars does not mutate future anchor; read-only resolution stays anchored to bars[49]+12.
	nb := makeSceneBars(bars[49].Timestamp+step, 1, step, 102)[0]
	if _, _, err := store.Update(nb); err != nil {
		t.Fatal(err)
	}
	idx2, exact2, ok2 := ResolveAnchor(&store, future)
	if !ok2 || !exact2 || idx2 != 61 || future.OffsetBars != 12 {
		t.Fatalf("after append ResolveAnchor = (%d,%v,%v) anchor=%+v", idx2, exact2, ok2, future)
	}

	// Unloaded timestamp before store start rejected.
	if _, _, ok := ResolveAnchor(&store, Anchor{Timestamp: bars[0].Timestamp - step, Value: 100}); ok {
		t.Fatal("unloaded timestamp before start should fail resolution")
	}
	// Mid-gap timestamp with OffsetBars == 0 falls back to FloorIndex; with OffsetBars > 0 rejected.
	gapTS := bars[10].Timestamp + step/2
	if gIdx, gExact, gOK := ResolveAnchor(&store, Anchor{Timestamp: gapTS, Value: 100}); !gOK || gExact || gIdx != 10 {
		t.Fatalf("gap OffsetBars=0 = (%d,%v,%v), want (10,false,true)", gIdx, gExact, gOK)
	}
	if _, _, gOK := ResolveAnchor(&store, Anchor{Timestamp: gapTS, OffsetBars: 3, Value: 100}); gOK {
		t.Fatal("gap OffsetBars>0 should not silently shift")
	}

	// NormalizeAnchor produces OffsetBars=0 on real bar, positive OffsetBars on future slot.
	aReal, ok := NormalizeAnchor(&store, 20, 101.2)
	if !ok || aReal.Timestamp != bars[20].Timestamp || aReal.OffsetBars != 0 {
		t.Fatalf("NormalizeAnchor(real) = %+v,%v", aReal, ok)
	}
	aFut, ok := NormalizeAnchor(&store, store.Len()+5, 108.0)
	if !ok || aFut.Timestamp != store.Timestamp(store.Len()-1) || aFut.OffsetBars != 6 {
		t.Fatalf("NormalizeAnchor(future) = %+v,%v", aFut, ok)
	}
}

func FuzzPriceScaleRoundTrip(f *testing.F) {
	f.Add(10.0, 200.0, 75.5, uint8(ScaleLinear))
	f.Add(0.05, 5000.0, 123.45, uint8(ScaleLog))
	f.Add(90.0, 110.0, 102.3, uint8(ScalePercent))
	f.Add(-50.0, 50.0, 0.0, uint8(ScaleLog))

	f.Fuzz(func(t *testing.T, a, b, v float64, modeRaw uint8) {
		if !data.Finite(a) || !data.Finite(b) || !data.Finite(v) {
			return
		}
		if math.Abs(a) > 1e12 || math.Abs(b) > 1e12 || math.Abs(v) > 1e12 {
			return
		}
		low, high := min(a, b), max(a, b)
		if high-low < 1e-6*max(1.0, math.Abs(low)) {
			return
		}
		mode := ScaleMode(modeRaw % 3)
		ps := PriceScale{Low: low, High: high, Mode: mode, Base: max(1e-6, math.Abs(low))}

		// Clamp v into scale range for round-trip inverse check.
		sample := min(high, max(low, v))
		if ps.IsLog() && sample <= 0 {
			return
		}
		const top, bottom = 43.0, 543.0
		y := ps.Y(sample, top, bottom)
		if !data.Finite(y) {
			t.Fatalf("non-finite Y for %+v sample=%v", ps, sample)
		}
		back := ps.ValueAt(y, top, bottom)
		tol := 1e-9 * max(1.0, high-low, math.Abs(sample))
		if math.Abs(back-sample) > tol {
			t.Fatalf("round-trip error mode=%d: sample=%.12g back=%.12g (tol=%.3e) scale=%+v", mode, sample, back, tol, ps)
		}

		ticks, count := PriceTicks(ps, 5, 0)
		for i := range count {
			if !data.Finite(ticks[i]) || ticks[i] < low-tol || ticks[i] > high+tol {
				t.Fatalf("invalid tick[%d]=%v for %+v", i, ticks[i], ps)
			}
			if i > 0 && ticks[i] <= ticks[i-1] {
				t.Fatalf("non-increasing ticks %v for %+v", ticks[:count], ps)
			}
		}
	})
}

func TestSceneLogDegenerateManualBoundsEnumsAndAlignExactLOD(t *testing.T) {
	m := DefaultStockPreset(2)
	// Invalid axis side, mode, and align mode rejected without mutating prior config.
	if err := m.AddAxis(PricePane, AxisSpec{ID: "badside", Side: AxisSide(99)}); !errors.Is(err, ErrAxis) {
		t.Fatalf("invalid AxisSide err = %v, want ErrAxis", err)
	}
	if err := m.SetAxisManualScale(PricePane, DefaultAxis, &Bounds{Low: 90, High: 110}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetAxisMode(PricePane, DefaultAxis, ScaleMode(99)); !errors.Is(err, ErrAxis) {
		t.Fatalf("invalid ScaleMode err = %v, want ErrAxis", err)
	}
	// Prior manual bounds must be preserved on rejected mode switch.
	if panes := m.Panes(); len(panes) == 0 || panes[0].Axes[0].ManualScale == nil {
		t.Fatal("failed SetAxisMode cleared prior manual scale")
	}
	if err := m.SetAxisMode(PricePane, DefaultAxis, ScaleLog); err != nil {
		t.Fatal(err)
	}
	// Adjacent float64 values whose Log10 collapse must be rejected on Log axis.
	hi := math.Nextafter(100.0, math.Inf(1))
	if err := m.SetAxisManualScale(PricePane, DefaultAxis, &Bounds{Low: 100.0, High: hi}); !errors.Is(err, ErrAxis) {
		t.Fatalf("degenerate log bounds err = %v, want ErrAxis", err)
	}
	if err := m.AddSeries(SeriesSpec{ID: "badalign", Pane: PricePane, Axis: DefaultAxis, Kind: SeriesLine, Align: AlignMode(99)}); !errors.Is(err, ErrSeries) {
		t.Fatalf("invalid AlignMode err = %v, want ErrSeries", err)
	}

	// AlignLODForPrimaryInto with AlignExact must omit non-matching timestamps.
	var primary, secondary data.Store
	_ = primary.Replace(makeSceneBars(1_700_000_000_000, 100, 60_000, 100))
	_ = secondary.Replace(makeSceneBars(1_700_000_030_000, 100, 60_000, 200))
	buckets := primary.QueryLOD(0, 100, 10)
	pts := AlignLODForPrimaryInto(&primary, &secondary, buckets, AlignExact, nil)
	for i, pt := range pts {
		if pt.Valid {
			t.Fatalf("AlignExact LOD bucket[%d] unexpectedly valid for disjoint timestamps: %+v", i, pt)
		}
	}
}

func TestAlignedLODCacheIsolationAndTimeRev(t *testing.T) {
	const step int64 = 60000
	var p, a, b data.Store
	bars := make([]data.Bar, 257)
	for i := range bars {
		bars[i] = data.Bar{Timestamp: 1000000 + int64(i)*step, Open: 1, Close: 2, High: 3, Low: 1, Volume: 2}
	}
	if err := p.Replace(bars); err != nil {
		t.Fatal(err)
	}
	if err := a.Replace(bars); err != nil {
		t.Fatal(err)
	}
	for i := range bars {
		bars[i].Low = 10
		bars[i].High = 30
		bars[i].Open = 20
		bars[i].Close = 25
	}
	if err := b.Replace(bars); err != nil {
		t.Fatal(err)
	}
	buckets := p.QueryLOD(0, p.Len(), 32)
	var caches map[SeriesID]*AlignedLODCache
	check := func(id SeriesID, sec *data.Store, mode AlignMode) {
		got := AlignCached(&caches, id, &p, sec, buckets, mode)
		want := AlignLODForPrimaryInto(&p, sec, buckets, mode, nil)
		if !slices.Equal(got, want) {
			t.Fatalf("id=%s mode=%v got %v want %v", id, mode, got, want)
		}
	}
	check("a", &a, AlignExact)
	check("b", &b, AlignExact)
	check("a", &a, AlignExact)
	last := a.Bar(a.Len() - 1)
	last.Close = last.Low
	if _, _, err := a.Update(last); err != nil {
		t.Fatal(err)
	}
	check("a", &a, AlignExact)
	check("a", &b, AlignExact)
	bars[1].Timestamp += step / 2
	if err := b.Replace(bars); err != nil {
		t.Fatal(err)
	}
	check("b", &b, AlignExact)
	check("b", &b, AlignFloor)
}

func TestPreparedYAndScaleScratchOwnership(t *testing.T) {
	for _, scale := range []PriceScale{{Low: 1, High: 100, Mode: ScaleLog}, {Low: -1, High: 1, Mode: ScaleLog}, {Low: 2, High: 8, Mode: ScaleLinear}, {Low: 5, High: 5, Mode: ScaleLinear}, {Low: 1, High: 10, Mode: ScalePercent, Base: 5}} {
		q := scale.ProjectY(22, 500)
		for _, v := range []float64{-2, 0, 0.5, 2, 4, 8, 100} {
			if x, y := scale.Y(v, 22, 500), q.At(v); x != y {
				t.Fatalf("scale %+v value %v prepared=%v original=%v", scale, v, y, x)
			}
		}
	}
	var store data.Store
	bars := []data.Bar{{Timestamp: 1, Open: 1, High: 3, Low: 1, Close: 2, Volume: 100}}
	if err := store.Replace(bars); err != nil {
		t.Fatal(err)
	}
	m := DefaultStockPreset(2)
	var vp Viewport
	vp.Reset(1)
	vp.Resize(1000)
	l := m.Layout(1100, 600, vp)
	old := m.ComputeScales(&store, nil, l, l.Time.Visible())
	original := maps.Clone(old)
	var scratch map[AxisKey]PriceScale
	scratch = m.ComputeScalesInto(&store, nil, l, l.Time.Visible(), scratch)
	last := bars[0]
	last.High = 30
	if _, _, err := store.Update(last); err != nil {
		t.Fatal(err)
	}
	scratch = m.ComputeScalesInto(&store, nil, l, l.Time.Visible(), scratch)
	if !maps.Equal(old, original) || maps.Equal(old, scratch) {
		t.Fatal("scratch overwrote published scale or failed to widen")
	}
}

func TestRemovedComparisonDoesNotRetainStore(t *testing.T) {
	m := DefaultStockPreset(2)
	var sec data.Store
	if err := m.AddSeries(SeriesSpec{ID: "old", Pane: PricePane, Axis: DefaultAxis, Kind: SeriesLine, Source: SeriesSource{Kind: SourceCompareStore, Store: &sec}, Align: AlignExact}); err != nil {
		t.Fatal(err)
	}
	m.cmpCaches = map[SeriesID]*AlignedLODCache{"old": {secondary: &sec}}
	buf := m.SeriesInto(nil)
	if !m.RemoveSeries("old") {
		t.Fatal("remove failed")
	}
	if len(m.cmpCaches) != 0 {
		t.Fatal("model cache retains removed comparison")
	}
	for _, spec := range m.series[:cap(m.series)] {
		if spec.Source.Store == &sec {
			t.Fatal("model backing slice retains removed comparison")
		}
	}
	short := m.SeriesInto(buf)
	for _, spec := range short[:cap(short)] {
		if spec.Source.Store == &sec {
			t.Fatal("caller scratch retains removed comparison")
		}
	}
}

func TestAlignedBlockCursorMatchesIndependentReference(t *testing.T) {
	const ts = 1_700_000_000_000
	var p, s data.Store
	pbars := makeSceneBars(ts, 10000, 60_000, 100)
	sbars := makeSceneBars(ts-15_000, 13000, 45_000, 200)
	if err := p.Replace(pbars[173:]); err != nil {
		t.Fatal(err)
	}
	if err := p.Prepend(pbars[:173]); err != nil {
		t.Fatal(err)
	}
	if err := s.Replace(sbars[51:]); err != nil {
		t.Fatal(err)
	}
	if err := s.Prepend(sbars[:51]); err != nil {
		t.Fatal(err)
	}
	for _, r := range [][3]int{{0, p.Len(), 600}, {3, 9000, 100}, {4088, 4115, 27}, {9000, p.Len(), 20}} {
		buckets := p.QueryLOD(r[0], r[1], r[2])
		for _, mode := range []AlignMode{AlignExact, AlignFloor} {
			got := AlignLODForPrimaryInto(&p, &s, buckets, mode, nil)
			for i, b := range buckets {
				var want AlignedBucket
				if mode == AlignExact {
					for j := b.From; j < b.To; j++ {
						if k, ok := s.Index(p.Timestamp(j)); ok {
							mergeAlignedBar(&want, s.Bar(k))
						}
					}
				} else {
					lo, hi := s.RangeByTime(b.StartTime, b.EndTime)
					if lo < hi {
						a := s.RangeAgg(lo, hi)
						want = AlignedBucket{Open: a.FirstOpen, High: a.MaxHigh, Low: a.MinLow, Close: a.LastClose, Valid: a.Valid}
					} else if idx, ok := s.FloorIndex(b.EndTime); ok {
						mergeAlignedBar(&want, s.Bar(idx))
					}
				}
				if got[i] != want {
					t.Fatalf("range %v mode=%v index=%d got=%+v want=%+v", r, mode, i, got[i], want)
				}
			}
		}
	}
	// Nonmonotone and overlapping windows must keep the independent reference behavior.
	buckets := p.QueryLOD(0, p.Len(), 2)
	buckets[0], buckets[1] = buckets[1], buckets[0]
	got := AlignLODForPrimaryInto(&p, &s, buckets, AlignFloor, nil)
	for i, b := range buckets {
		lo, hi := s.RangeByTime(b.StartTime, b.EndTime)
		a := s.RangeAgg(lo, hi)
		if got[i] != (AlignedBucket{Open: a.FirstOpen, High: a.MaxHigh, Low: a.MinLow, Close: a.LastClose, Valid: a.Valid}) {
			t.Fatalf("fallback mismatch")
		}
	}
}

func TestSetPaneLegendVisible(t *testing.T) {
	m := DefaultStockPreset(2)
	if err := m.SetPaneLegendVisible("missing", false); !errors.Is(err, ErrPane) {
		t.Fatalf("unknown pane err = %v, want ErrPane", err)
	}
	if err := m.SetPaneLegendVisible(PricePane, false); err != nil {
		t.Fatalf("SetPaneLegendVisible(PricePane, false) failed: %v", err)
	}
	var vp Viewport
	vp.Reset(100)
	snap := m.Layout(800, 600, vp)
	price, ok := snap.PaneByID(PricePane)
	if !ok || !price.HideLegend || price.Label != "Price" {
		t.Fatalf("PricePane layout = %+v (ok=%v), want HideLegend=true Label=Price", price, ok)
	}
	vol, ok := snap.PaneByID(VolumePane)
	if !ok || vol.HideLegend {
		t.Fatalf("VolumePane layout = %+v (ok=%v), want HideLegend=false", vol, ok)
	}
	if err := m.SetMaximizedPane(PricePane); err != nil {
		t.Fatalf("SetMaximizedPane failed: %v", err)
	}
	single := m.Layout(800, 600, vp)
	if len(single.Panes) != 1 || !single.Panes[0].HideLegend {
		t.Fatalf("single-pane layout = %+v, want HideLegend=true", single.Panes)
	}
	if err := m.SetPaneLegendVisible(PricePane, true); err != nil {
		t.Fatalf("SetPaneLegendVisible(PricePane, true) failed: %v", err)
	}
	single = m.Layout(800, 600, vp)
	if len(single.Panes) != 1 || single.Panes[0].HideLegend {
		t.Fatalf("single-pane layout after restore = %+v, want HideLegend=false", single.Panes)
	}
}

func TestFocusBarPreservesAnchorWhenNarrow(t *testing.T) {
	var v Viewport
	v.Reset(300)
	v.Resize(1010)
	clamp, ok := v.FocusBar(150, 101, .5)
	if !ok || clamp || v.Projection(v.Width()).Visible() != (Range{From: 100, To: 201}) {
		t.Fatal(v)
	}
	v.Prepend(60)
	v.Resize(150)
	clamp, ok = v.FocusBar(210, 101, .5)
	p := v.Projection(v.Width())
	if !ok || !clamp || p.Visible() != (Range{From: 173, To: 248}) || p.Center(210) != 75 {
		t.Fatal(clamp, ok, p.Visible(), p.Center(210))
	}
	for _, i := range []int{0, 359} {
		for _, a := range []float64{0, .5, 1} {
			_, ok = v.FocusBar(i, 101, a)
			x := v.Projection(v.Width()).Center(i)
			if !ok || x < 0 || x >= v.Width() {
				t.Fatalf("edge %d %f: %v %f", i, a, ok, x)
			}
		}
	}
}
