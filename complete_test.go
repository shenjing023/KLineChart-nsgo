package klinechart

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func withChart(t *testing.T, bars []Bar) (*nsgotest.App, *Chart) {
	t.Helper()
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 575})
		if err := c.SetData(bars); err != nil {
			t.Error(err)
		}
		return c.View()
	}, nsgotest.Size(1180, 620))
	app.Settle()
	return app, c
}

func TestFullRebuildMatchesPrependAndTailForAllIndicators(t *testing.T) {
	bars := historyBars(240)
	for i := range bars {
		x := 15 + 7*math.Sin(float64(i)/7) + float64(i)*.07
		bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close = x, x+.5, x-.8, x+.25
	}
	app, c := withChart(t, bars[48:239])
	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "test", Label: "Test"}); err != nil {
			t.Error(err)
		}
		ids := c.RegisteredIndicators()
		if !slices.Equal(ids, []string{"ATR", "BOLL", "CCI", "DMI", "EMA", "KDJ", "MACD", "OBV", "RSI", "RSI-WILDER", "SAR", "VOL-MA", "WR"}) {
			t.Errorf("definitions: %v", ids)
		}
		calls := 0
		def := IndicatorDefinition{Name: "Custom", Lookback: 5, Plots: []IndicatorPlot{{Name: "C", Kind: PlotLine, Color: core.RGBA(0x123456, 1)}}, Calculate: func(in IndicatorInput, value, _ []float64) {
			calls++
			if in.Len() == 5 {
				value[0] = in.Current().Close - in.Bar(0).Close
			}
		}}
		if err := c.RegisterIndicator("CUSTOM", def); err != nil {
			t.Error(err)
		}
		def.Plots[0].Name = "caller mutated"
		ids = append(ids, "CUSTOM")
		for _, id := range ids {
			if err := c.AddIndicator(id, id, "test"); err != nil {
				t.Error(err)
			}
		}
		if c.indicator("CUSTOM").def.Plots[0].Name != "C" {
			t.Error("definition plot aliases caller")
		}
		calls = 0
		if err := c.PrependHistory(bars[:48]); err != nil {
			t.Error(err)
		}
		if calls != 52 {
			t.Errorf("finite lookback did not reuse suffix: %d", calls)
		}
		calls = 0
		if err := c.UpdateBar(bars[239]); err != nil {
			t.Error(err)
		}
		last := bars[239]
		last.Close += .15
		if err := c.UpdateBar(last); err != nil {
			t.Error(err)
		}
		if calls != 2 {
			t.Errorf("tail callbacks called %d times, want 2", calls)
		}
		type result struct {
			V  float64
			OK bool
		}
		capture := func() []result {
			var all []result
			for _, id := range ids {
				for _, b := range bars {
					for o := range c.indicator(id).def.Plots {
						v, ok := c.IndicatorValue(id, b.Timestamp, o)
						all = append(all, result{v, ok})
					}
				}
			}
			return all
		}
		before := capture()
		bars[239] = last
		if err := c.SetData(bars); err != nil {
			t.Error(err)
		}
		if !slices.Equal(before, capture()) {
			t.Error("prepend+update differs from full rebuild")
		}
		if _, ok := c.IndicatorValue("BOLL", bars[18].Timestamp, 0); ok {
			t.Error("BOLL emitted during warmup")
		}
		if _, ok := c.IndicatorValue("MACD", bars[32].Timestamp, 2); ok {
			t.Error("MACD histogram emitted during warmup")
		}
		if v, ok := c.IndicatorValue("BOLL", bars[19].Timestamp, 0); !ok || v <= 0 {
			t.Errorf("missing BOLL: %g %v", v, ok)
		}
		if err := c.RemovePane("test"); !errors.Is(err, ErrPane) {
			t.Errorf("occupied pane removal: %v", err)
		}
		for _, id := range ids {
			if !c.RemoveIndicator(id) {
				t.Errorf("did not remove %s", id)
			}
		}
		if err := c.RemovePane("test"); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
}

func TestPaneScalesAndCursorAreIndependent(t *testing.T) {
	bars := historyBars(140)
	app, c := withChart(t, bars)
	var px, py float64
	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "extra", Label: "Extra"}); err != nil {
			t.Error(err)
		}
		err := c.RegisterIndicator("BIG", IndicatorDefinition{Name: "Big", Lookback: 1, Plots: []IndicatorPlot{{Name: "BIG", Kind: PlotHistogram}}, Calculate: func(in IndicatorInput, value, _ []float64) { value[0] = in.Current().Close * 1e7 }})
		if err != nil {
			t.Error(err)
		}
		if err := c.AddIndicator("big", "BIG", "extra"); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	app.Post(func() {
		last := bars[len(bars)-3]
		a, ok := c.DataToScreen(DataPoint{Pane: PricePane, Timestamp: last.Timestamp, Value: last.Close})
		b, ok2 := c.DataToScreen(DataPoint{Pane: "extra", Timestamp: last.Timestamp, Value: last.Close * 1e7})
		if !ok || !ok2 || a.X != b.X || a.Y >= b.Y {
			t.Errorf("independent axes: %v %v %v %v", a, b, ok, ok2)
		}
		p, ok := c.ScreenToData(b)
		if !ok || p.Pane != "extra" || math.Abs(p.Value-last.Close*1e7) > .01 {
			t.Errorf("inverse pane: %#v %v", p, ok)
		}
		if _, ok := c.DataToScreen(DataPoint{Pane: "extra", Timestamp: last.Timestamp + 1, Value: 42}); ok {
			t.Error("missing timestamp was snapped")
		}
		g := c.geometry(c.bounds)
		pane, _ := g.Bounds("extra")
		px, py = b.X, (pane.Top+pane.Bottom)/2
	})
	app.Settle()
	base := app.Find("id:klinechart-plot").Drawing
	app.HoverAt("id:klinechart", core.Point{X: core.Points(px), Y: core.Points(py)})
	cross := app.Find("id:klinechart-cursor-indicators").Drawing
	if cross == nil || !slices.ContainsFunc(cross.Ops, func(op core.DrawOp) bool { return strings.Contains(op.Text, "BIG") }) {
		t.Fatal("indicator pane tooltip missing")
	}
	if app.Find("id:klinechart-plot").Drawing != base {
		t.Fatal("crosshair invalidated base")
	}
	app.Post(func() {
		if h, ok := c.Crosshair(); !ok || h.Pane != "extra" {
			t.Errorf("crosshair state %#v %v", h, ok)
		}
	})
	app.Settle()
}

func TestDrawingLifecycleAndAnchorsThroughApp(t *testing.T) {
	bars := historyBars(250)
	app, c := withChart(t, bars[24:240])
	app.Post(func() {
		if err := c.BeginDrawing(TrendLine); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	app.PressAt("id:klinechart", core.Point{X: 260, Y: 140})
	app.PressAt("id:klinechart", core.Point{X: 520, Y: 210})
	var doc DrawingDocument
	app.Post(func() {
		doc = c.SnapshotDrawings()
		if len(doc.Drawings) != 1 || doc.Drawings[0].End == nil || c.SelectedDrawing() == "" {
			t.Errorf("created: %#v", doc)
			return
		}
		start := doc.Drawings[0].Start
		a, _ := c.DataToScreen(start)
		if err := c.PrependHistory(bars[12:24]); err != nil {
			t.Error(err)
		}
		if err := c.PrependHistory(bars[:12]); err != nil {
			t.Error(err)
		}
		b, _ := c.DataToScreen(start)
		if a.X != b.X {
			t.Errorf("prepend changed drawing anchor X: %v %v", a, b)
		}
		if err := c.UpdateBar(bars[240]); err != nil {
			t.Error(err)
		}
		c.ZoomAt(80, .5)
		if c.SnapshotDrawings().Drawings[0].Start != start {
			t.Error("zoom changed the anchor")
		}
		doc.Drawings[0].End.Value += .125
		if c.SnapshotDrawings().Drawings[0].End.Value == doc.Drawings[0].End.Value {
			t.Error("snapshot aliases live state")
		}
		jsonBytes, err := json.Marshal(doc)
		if err != nil {
			t.Error(err)
		}
		var saved DrawingDocument
		if err := json.Unmarshal(jsonBytes, &saved); err != nil {
			t.Error(err)
		}
		if err := c.RestoreDrawings(saved); err != nil {
			t.Error(err)
		}
		saved.Drawings = append(saved.Drawings, saved.Drawings[0])
		if err := c.RestoreDrawings(saved); !errors.Is(err, ErrDrawing) || len(c.SnapshotDrawings().Drawings) != 1 {
			t.Errorf("non-atomic restore: %v", err)
		}
	})
	app.Settle()
	app.Resize(1100, 660)
	app.Post(func() {
		if len(c.SnapshotDrawings().Drawings) != 1 {
			t.Error("resize lost drawings")
		}
		if err := c.BeginDrawing(HorizontalLine); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	app.PressAt("id:klinechart", core.Point{X: 420, Y: 166})
	app.Post(func() {
		initial := c.SnapshotDrawings()
		if len(initial.Drawings) != 2 || initial.Drawings[1].Kind != HorizontalLine {
			t.Errorf("missing level: %#v", initial)
		}
	})
	app.Settle()
	app.DragAt("id:klinechart", core.Point{X: 425, Y: 166}, core.Point{Y: -12}, core.Point{Y: -36})
	app.Post(func() {
		after := c.SnapshotDrawings()
		if len(after.Drawings) != 2 || c.SelectedDrawing() == "" {
			t.Errorf("drag lost selection: %#v", after)
			return
		}
		level := after.Drawings[1]
		at, ok := c.DataToScreen(level.Start)
		if !ok || at.Y >= 155 {
			t.Errorf("drag did not move drawing: %v %v", at, ok)
		}
		if !c.DeleteSelectedDrawing() || len(c.SnapshotDrawings().Drawings) != 1 {
			t.Error("delete selected failed")
		}
	})
	app.Settle()
}

func TestSeriesGenerationDrawingResetAndStyle(t *testing.T) {
	bars := historyBars(80)
	app, c := withChart(t, bars[:79])
	app.Post(func() {
		a, err := c.SetSeries(Series{"AAA", "1m"}, bars[:79])
		if err != nil {
			t.Error(err)
		}
		if err := c.AddDrawing(Drawing{ID: "level", Kind: HorizontalLine, Start: DataPoint{Pane: PricePane, Timestamp: bars[12].Timestamp, Value: 13}}); err != nil {
			t.Error(err)
		}
		doc := c.SnapshotDrawings()
		b, err := c.SetSeries(Series{"BBB", "1h"}, bars[:79])
		if err != nil || b == a {
			t.Errorf("epoch: %d %d %v", a, b, err)
		}
		if len(c.SnapshotDrawings().Drawings) != 0 {
			t.Error("series switch kept drawings")
		}
		if err := c.RestoreDrawings(doc); !errors.Is(err, ErrDrawing) {
			t.Errorf("cross-series restore: %v", err)
		}
		if err := c.UpdateSeries(a, bars[79]); !errors.Is(err, ErrSeries) {
			t.Errorf("stale update: %v", err)
		}
		if err := c.UpdateSeries(b, bars[79]); err != nil {
			t.Errorf("valid update: %v", err)
		}
		c.SetHeight(530)
		c.SetPriceDecimals(4)
		c.SetTheme(LightTheme())
	})
	app.Settle()
	if got := app.Find("id:klinechart").Bounds().Size.Height; got != 530 {
		t.Errorf("height: %g", got)
	}
}

func TestPortableIndicatorNumericalFixtures(t *testing.T) {
	bars := make([]Bar, 64)
	for i := range bars {
		x := float64(i + 1)
		bars[i] = Bar{Timestamp: int64(100 + i*60), Open: x, High: x + 1, Low: x - 1, Close: x, Volume: 100}
	}
	app, c := withChart(t, bars)
	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "verification", Label: "Numerical fixture"}); err != nil {
			t.Error(err)
		}
		for _, kind := range []string{"EMA", "BOLL", "MACD", "KDJ", "RSI"} {
			if err := c.AddIndicator(kind, kind, "verification"); err != nil {
				t.Error(err)
			}
		}
		check := func(id string, row, plot int, want float64) {
			got, ok := c.IndicatorValue(id, bars[row].Timestamp, plot)
			if !ok || math.Abs(got-want) > 1e-8 {
				t.Errorf("%s row %d plot %d: %.10f (%t) want %.10f", id, row, plot, got, ok, want)
			}
		}
		check("BOLL", 19, 0, 10.5)
		check("BOLL", 19, 1, 10.5+2*math.Sqrt(33.25))
		check("BOLL", 19, 2, 10.5-2*math.Sqrt(33.25))
		check("RSI", 6, 0, 100)
		check("RSI", 24, 2, 100)
		ema6 := 6 - 2.5 + 2.5*math.Pow(5.0/7, 5)
		check("EMA", 5, 0, ema6)
		k := 50 + (90.0-50)/3
		d := 50 + (k-50)/3
		check("KDJ", 8, 0, k)
		check("KDJ", 8, 1, d)
		check("KDJ", 8, 2, 3*k-2*d)
		// Closed-form EMA of an arithmetic progression seeded with x=1.
		row := 33
		fast := float64(row+1) - 5.5 + 5.5*math.Pow(11.0/13, float64(row))
		slow := float64(row+1) - 12.5 + 12.5*math.Pow(25.0/27, float64(row))
		check("MACD", row, 0, fast-slow)
		for i := range bars {
			bars[i].Open = 10
			bars[i].Close = 10
			bars[i].High = 10
			bars[i].Low = 10
		}
		if err := c.SetData(bars); err != nil {
			t.Error(err)
		}
		check("MACD", 33, 2, 0)
		check("RSI", 24, 2, 50)
		check("KDJ", 8, 2, 50)
	})
	app.Settle()
}
