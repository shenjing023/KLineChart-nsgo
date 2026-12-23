package klinechart

import (
	"errors"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// Feed the mounted chart through its public interface, using timestamps to
// check that changing the underlying indices cannot silently move history.
func TestMountedChartKeepsVisibleBarsAfterTwoHistoryPages(t *testing.T) {
	data := historyBars(300)
	var chart *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		chart = New(cx, Options{})
		if err := chart.SetData(data[60:]); err != nil {
			t.Error(err)
		}
		return chart.View()
	}, nsgotest.Size(860, 400))
	app.Settle()
	var before, afterFirst, afterSecond, afterRejected Range
	var errs [3]error
	app.Post(func() {
		chart.PanBars(-22)
		before = chart.VisibleRange()
		errs[0] = chart.PrependHistory(data[30:60])
		afterFirst = chart.VisibleRange()
		errs[1] = chart.PrependHistory(data[:30])
		afterSecond = chart.VisibleRange()
		errs[2] = chart.PrependHistory(data[:1])
		afterRejected = chart.VisibleRange()
	})
	app.Settle()
	if errs[0] != nil || errs[1] != nil || !errors.Is(errs[2], ErrBarOrder) {
		t.Fatalf("prepend errors = %v", errs)
	}
	shift := func(r Range, n int) Range { return Range{From: r.From + n, To: r.To + n} }
	if before.To <= before.From || afterFirst != shift(before, 30) ||
		afterSecond != shift(before, 60) || afterRejected != afterSecond {
		t.Fatalf("visible bars moved across pages: %v → %v → %v (rejected: %v)", before, afterFirst, afterSecond, afterRejected)
	}
}

func TestMountedChartKeepsHistoryButResumesTailOnRequest(t *testing.T) {
	data := historyBars(183)
	var chart *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		chart = New(cx, Options{})
		if err := chart.SetData(data[:180]); err != nil {
			t.Error(err)
		}
		return chart.View()
	}, nsgotest.Size(860, 400))
	app.Settle()
	var history, after, latest Range
	var errs [3]error
	app.Post(func() {
		chart.PanBars(-24)
		history = chart.VisibleRange()
		for i := 180; i < 182; i++ {
			errs[i-180] = chart.UpdateBar(data[i])
		}
		after = chart.VisibleRange()
		chart.ScrollToLatest()
		errs[2] = chart.UpdateBar(data[182])
		latest = chart.VisibleRange()
	})
	app.Settle()
	if errs != [3]error{} || history.To != 156 || after != history || latest.To != len(data) {
		t.Fatalf("live/history regression: %v → %v → %v, errors: %v", history, after, latest, errs)
	}
}

func historyBars(n int) []Bar {
	bars := make([]Bar, n)
	for i := range bars {
		v := float64(i + 1)
		bars[i] = Bar{Timestamp: int64(i) * 60_000, Open: v, High: v + 1, Low: v - 1, Close: v, Volume: 100 * v}
	}
	return bars
}

func TestIgnoredOffscreenTicksDoNotRecordTheNativePriceLayer(t *testing.T) {
	data := historyBars(185)
	var chart *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		chart = New(cx, Options{})
		if err := chart.SetData(data[:180]); err != nil {
			t.Error(err)
		}
		return chart.View()
	}, nsgotest.Size(860, 400))
	app.Post(func() { chart.PanBars(-30) })
	app.Settle()
	initial := app.Find("id:klinechart-plot").Drawing
	var hadErr bool
	app.Post(func() {
		b := data[179]
		b.Close += .4
		hadErr = chart.UpdateBar(b) != nil || chart.UpdateBar(data[180]) != nil
	})
	app.Settle()
	after := app.Find("id:klinechart-plot").Drawing
	if hadErr || after != initial {
		t.Fatal("offscreen tail changes unnecessarily re-recorded the plot")
	}
	app.Post(func() { chart.ScrollToLatest() })
	app.Settle()
	if now := app.Find("id:klinechart-plot").Drawing; now == initial {
		t.Fatal("returning to latest failed to record the plot")
	}
	var count int
	app.Post(func() { count = chart.VisibleRange().To })
	app.Settle()
	if count != 181 {
		t.Fatalf("latest range does not include the offscreen append: %d", count)
	}
}

func TestStableLastBarRepaintsOnlyTailAndSelectedTooltip(t *testing.T) {
	data := historyBars(150)
	var chart *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		chart = New(cx, Options{})
		if err := chart.SetData(data); err != nil {
			t.Error(err)
		}
		return chart.View()
	}, nsgotest.Size(900, 400))
	app.HoverAt("id:klinechart", core.Point{X: 825, Y: 110})

	base := app.Find("id:klinechart-plot").Drawing
	tail := app.Find("id:klinechart-tail").Drawing
	tooltip := app.Find("id:klinechart-cursor").Drawing
	if base == nil || tail == nil || tooltip == nil {
		t.Fatal("expected base, tail, and cursor recordings to start mounted")
	}
	b := data[len(data)-1]
	b.Close += .4 // Same high, low, volume and axis range.
	app.Post(func() {
		if err := chart.UpdateBar(b); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if got := app.Find("id:klinechart-plot").Drawing; got != base {
		t.Fatal("a same-scale tick redrew the static price and volume layers")
	}
	if now := app.Find("id:klinechart-tail").Drawing; now == tail {
		t.Fatal("a visible tick failed to record the tail")
	}
	if now := app.Find("id:klinechart-cursor").Drawing; now == tooltip {
		t.Fatal("selected latest candle failed to refresh its details")
	}
	app.Post(func() {
		b.High += 100 // Price scale must change throughout the chart.
		if err := chart.UpdateBar(b); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if now := app.Find("id:klinechart-plot").Drawing; now == base {
		t.Fatal("a new high failed to refresh the whole chart scale")
	}
}

type effectiveFrameSnapshot struct {
	price  chartcore.PriceScale
	volume float64
	scales paneScaleSet
}

func (s effectiveFrameSnapshot) equal(other effectiveFrameSnapshot) bool {
	return s.price == other.price && s.volume == other.volume && s.scales == other.scales
}

func snapshotEffectiveFrame(t *testing.T, app *nsgotest.App, c *Chart) effectiveFrameSnapshot {
	t.Helper()
	var snap effectiveFrameSnapshot
	app.Post(func() {
		f := c.displayFrame()
		snap = effectiveFrameSnapshot{price: f.price, volume: f.volume, scales: f.scales}
	})
	app.Settle()
	return snap
}

type tailCase struct {
	app     *nsgotest.App
	chart   *Chart
	current Bar
}

func newTailCase(t *testing.T, setup func(*Chart) error) *tailCase {
	t.Helper()
	data := historyBars(150)
	app, c := withChart(t, data)
	if setup != nil {
		var err error
		app.Post(func() { err = setup(c) })
		app.Settle()
		if err != nil {
			t.Fatal(err)
		}
	}
	return &tailCase{app: app, chart: c, current: data[len(data)-1]}
}

func (tc *tailCase) hoverLatest(t *testing.T) {
	t.Helper()
	var p PlotPoint
	tc.app.Post(func() {
		p, _ = tc.chart.DataToScreen(DataPoint{Pane: PricePane, Timestamp: tc.current.Timestamp, Value: tc.current.Close})
	})
	tc.app.Settle()
	tc.app.HoverAt("id:klinechart", core.Point{X: core.Points(p.X), Y: core.Points(p.Y)})
}

func (tc *tailCase) update(t *testing.T, mutate func(*Bar)) {
	t.Helper()
	var err error
	tc.app.Post(func() {
		mutate(&tc.current)
		err = tc.chart.UpdateBar(tc.current)
	})
	tc.app.Settle()
	if err != nil {
		t.Fatal(err)
	}
}

func assertSameRangeTailUpdate(t *testing.T, tc *tailCase) {
	t.Helper()
	tc.hoverLatest(t)
	plot := tc.app.Find("id:klinechart-plot").Drawing
	tail := tc.app.Find("id:klinechart-tail").Drawing
	tip := tc.app.Find("id:klinechart-cursor").Drawing
	if plot == nil || tail == nil || tip == nil {
		t.Fatal("expected plot, tail, and cursor recordings after mounting")
	}
	before := snapshotEffectiveFrame(t, tc.app, tc.chart)
	tc.update(t, func(b *Bar) { b.Close = 150.4 })
	if got := tc.app.Find("id:klinechart-plot").Drawing; got != plot {
		t.Fatal("same-range close update re-recorded the base plot")
	}
	if got := tc.app.Find("id:klinechart-tail").Drawing; got == tail {
		t.Fatal("same-range close update did not record the tail")
	}
	if got := tc.app.Find("id:klinechart-cursor").Drawing; got == tip {
		t.Fatal("selected latest candle tooltip did not refresh")
	}
	if after := snapshotEffectiveFrame(t, tc.app, tc.chart); !after.equal(before) {
		t.Fatalf("same-range update changed effective scales: %+v → %+v", before, after)
	}
}

func TestTailUpdateUsesEffectivePaneScales(t *testing.T) {
	t.Run("no indicator", func(t *testing.T) {
		tc := newTailCase(t, nil)
		assertSameRangeTailUpdate(t, tc)
		before := snapshotEffectiveFrame(t, tc.app, tc.chart)
		plot := tc.app.Find("id:klinechart-plot").Drawing
		tc.update(t, func(b *Bar) { b.High += 100 })
		if got := tc.app.Find("id:klinechart-plot").Drawing; got == plot {
			t.Fatal("expanded high did not re-record the base plot")
		}
		if after := snapshotEffectiveFrame(t, tc.app, tc.chart); after.price.High <= before.price.High {
			t.Fatalf("expanded high did not widen the price axis: %+v", after.price)
		}
	})

	t.Run("main MA(1)", func(t *testing.T) {
		tc := newTailCase(t, func(c *Chart) error {
			if err := c.RegisterIndicator("MA1", mustDef(NewMA(1))); err != nil {
				return err
			}
			return c.AddIndicator("MA1", "MA1", PricePane)
		})
		assertSameRangeTailUpdate(t, tc)
		before := snapshotEffectiveFrame(t, tc.app, tc.chart)
		plot := tc.app.Find("id:klinechart-plot").Drawing
		tc.update(t, func(b *Bar) { b.High += 100 })
		if got := tc.app.Find("id:klinechart-plot").Drawing; got == plot {
			t.Fatal("expanded high did not re-record the base plot with a main indicator")
		}
		if after := snapshotEffectiveFrame(t, tc.app, tc.chart); after.price.High <= before.price.High {
			t.Fatalf("main indicator update did not widen the price axis: %+v", after.price)
		}
	})

	t.Run("main indicator crosses auto axis", func(t *testing.T) {
		tc := newTailCase(t, func(c *Chart) error {
			def := IndicatorDefinition{
				Name:     "Spike",
				Lookback: 1,
				Plots:    []IndicatorPlot{{Name: "S", Kind: PlotLine, Color: core.RGBA(0xffffff, 1)}},
				Calculate: func(in IndicatorInput, values, _ []float64) {
					v := in.Current().Close
					if v > 150.2 {
						v = 10_000
					}
					values[0] = v
				},
			}
			if err := c.RegisterIndicator("SPIKE", def); err != nil {
				return err
			}
			return c.AddIndicator("SPIKE", "SPIKE", PricePane)
		})
		before := snapshotEffectiveFrame(t, tc.app, tc.chart)
		plot := tc.app.Find("id:klinechart-plot").Drawing
		tc.update(t, func(b *Bar) { b.Close = 150.4 })
		if got := tc.app.Find("id:klinechart-plot").Drawing; got == plot {
			t.Fatal("main indicator crossing the auto axis did not re-record the base plot")
		}
		if after := snapshotEffectiveFrame(t, tc.app, tc.chart); after.price.High < 10_000 {
			t.Fatalf("main indicator value did not widen the price axis: %+v", after.price)
		} else if after.price == before.price {
			t.Fatal("price axis did not change when the main indicator exceeded it")
		}
	})

	t.Run("MACD sub-pane scale change", func(t *testing.T) {
		tc := newTailCase(t, func(c *Chart) error {
			if err := c.AddPane(PaneOptions{ID: "macd", Label: "MACD"}); err != nil {
				return err
			}
			return c.AddIndicator("MACD", "MACD", "macd")
		})
		tc.hoverLatest(t)
		plot := tc.app.Find("id:klinechart-plot").Drawing
		tail := tc.app.Find("id:klinechart-tail").Drawing
		before := snapshotEffectiveFrame(t, tc.app, tc.chart)
		tc.update(t, func(b *Bar) { b.Close = 150.4 })
		if got := tc.app.Find("id:klinechart-plot").Drawing; got == plot {
			t.Fatal("MACD sub-pane range change did not re-record the base plot")
		}
		if got := tc.app.Find("id:klinechart-tail").Drawing; got == tail {
			t.Fatal("MACD sub-pane range change did not record the tail")
		}
		after := snapshotEffectiveFrame(t, tc.app, tc.chart)
		beforeMacd, _ := before.scales.get("macd")
		afterMacd, _ := after.scales.get("macd")
		if beforeMacd == afterMacd {
			t.Fatalf("MACD sub-pane scale did not change: %+v", afterMacd)
		}
	})

	t.Run("collapsed sub-pane", func(t *testing.T) {
		tc := newTailCase(t, func(c *Chart) error {
			if err := c.AddPane(PaneOptions{ID: "macd", Label: "MACD"}); err != nil {
				return err
			}
			if err := c.AddIndicator("MACD", "MACD", "macd"); err != nil {
				return err
			}
			return c.SetPaneCollapsed("macd", true)
		})
		assertSameRangeTailUpdate(t, tc)
		if scales := snapshotEffectiveFrame(t, tc.app, tc.chart).scales; scales.n != 0 {
			t.Fatalf("collapsed sub-pane scale still participates: %+v", scales)
		}
	})

	t.Run("maximized price pane", func(t *testing.T) {
		tc := newTailCase(t, func(c *Chart) error {
			if err := c.AddPane(PaneOptions{ID: "macd", Label: "MACD"}); err != nil {
				return err
			}
			if err := c.AddIndicator("MACD", "MACD", "macd"); err != nil {
				return err
			}
			return c.SetMaximizedPane(PricePane)
		})
		assertSameRangeTailUpdate(t, tc)
		if scales := snapshotEffectiveFrame(t, tc.app, tc.chart).scales; scales.n != 0 {
			t.Fatalf("hidden sub-pane scale still participates: %+v", scales)
		}
	})

	t.Run("manual price axis", func(t *testing.T) {
		tc := newTailCase(t, func(c *Chart) error {
			if err := c.RegisterIndicator("MA1", mustDef(NewMA(1))); err != nil {
				return err
			}
			if err := c.AddIndicator("MA1", "MA1", PricePane); err != nil {
				return err
			}
			f := c.displayFrame()
			g := f.geometry
			x, y := g.Width+12, (g.PriceTop+g.PriceBottom)/2
			c.dragAxis(core.PanEvent{Phase: core.GestureBegan, Position: core.Point{X: core.Points(x), Y: core.Points(y)}})
			c.dragAxis(core.PanEvent{Phase: core.GestureChanged, Position: core.Point{X: core.Points(x), Y: core.Points(y + 40)}, Translation: core.Point{Y: core.Points(40)}})
			c.dragAxis(core.PanEvent{Phase: core.GestureEnded, Position: core.Point{X: core.Points(x), Y: core.Points(y + 40)}, Translation: core.Point{Y: core.Points(40)}})
			if c.PaneAutoScale(PricePane) {
				return errors.New("price axis did not lock")
			}
			return nil
		})
		locked := snapshotEffectiveFrame(t, tc.app, tc.chart)
		assertSameRangeTailUpdate(t, tc)
		if after := snapshotEffectiveFrame(t, tc.app, tc.chart); after.price != locked.price {
			t.Fatalf("manual price axis changed on update: %+v → %+v", locked.price, after.price)
		}
	})

	t.Run("signed volume within range", func(t *testing.T) {
		tc := newTailCase(t, func(c *Chart) error {
			def := IndicatorDefinition{
				Name:     "Signed Volume",
				Lookback: 1,
				Plots:    []IndicatorPlot{{Name: "S", Kind: PlotLine, Color: core.RGBA(0xffffff, 1)}},
				Calculate: func(in IndicatorInput, values, _ []float64) {
					values[0] = in.Current().Close - 100
				},
			}
			if err := c.RegisterIndicator("SVOL", def); err != nil {
				return err
			}
			return c.AddIndicator("SVOL", "SVOL", VolumePane)
		})
		assertSameRangeTailUpdate(t, tc)
	})

	t.Run("signed volume scale change", func(t *testing.T) {
		tc := newTailCase(t, func(c *Chart) error {
			def := IndicatorDefinition{
				Name:     "Large Signed Volume",
				Lookback: 1,
				Plots:    []IndicatorPlot{{Name: "S", Kind: PlotLine, Color: core.RGBA(0xffffff, 1)}},
				Calculate: func(in IndicatorInput, values, _ []float64) {
					values[0] = (in.Current().Close - 100) * 1000
				},
			}
			if err := c.RegisterIndicator("LSVOL", def); err != nil {
				return err
			}
			return c.AddIndicator("LSVOL", "LSVOL", VolumePane)
		})
		tc.hoverLatest(t)
		plot := tc.app.Find("id:klinechart-plot").Drawing
		before := snapshotEffectiveFrame(t, tc.app, tc.chart)
		beforeVolume, ok := before.scales.get(VolumePane)
		if !ok || beforeVolume.Low >= 0 {
			t.Fatalf("signed volume scale should cross zero: %+v", beforeVolume)
		}
		tc.update(t, func(b *Bar) { b.Close = 150.4 })
		if got := tc.app.Find("id:klinechart-plot").Drawing; got == plot {
			t.Fatal("signed volume scale change did not re-record the base plot")
		}
		after := snapshotEffectiveFrame(t, tc.app, tc.chart)
		afterVolume, _ := after.scales.get(VolumePane)
		if afterVolume == beforeVolume {
			t.Fatalf("signed volume scale did not change: %+v", afterVolume)
		}
	})

	t.Run("offscreen latest update", func(t *testing.T) {
		tc := newTailCase(t, func(c *Chart) error {
			if err := c.RegisterIndicator("MA1", mustDef(NewMA(1))); err != nil {
				return err
			}
			return c.AddIndicator("MA1", "MA1", PricePane)
		})
		var before Range
		tc.app.Post(func() {
			tc.chart.PanBars(-30)
			before = tc.chart.VisibleRange()
		})
		tc.app.Settle()
		plot := tc.app.Find("id:klinechart-plot").Drawing
		tc.update(t, func(b *Bar) { b.Close = 150.4 })
		if got := tc.app.Find("id:klinechart-plot").Drawing; got != plot {
			t.Fatal("offscreen latest update re-recorded the base plot")
		}
		var after Range
		tc.app.Post(func() { after = tc.chart.VisibleRange() })
		tc.app.Settle()
		if after != before {
			t.Fatalf("history viewport anchor moved: %v → %v", before, after)
		}
	})
}

func TestTailUpdateIgnoresHiddenAxisChanges(t *testing.T) {
	data := historyBars(150)
	app, c := withChart(t, data)
	app.Post(func() {
		if err := c.SetTooltipMode(TooltipFixed); err != nil {
			t.Error(err)
		}
		if err := c.SetPaneCollapsed(VolumePane, true); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	plot := app.Find("id:klinechart-plot").Drawing
	var updated Bar
	app.Post(func() {
		updated = data[len(data)-1]
		updated.Volume = 15010
		if err := c.UpdateBar(updated); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if got := app.Find("id:klinechart-plot").Drawing; got != plot {
		t.Fatal("hidden volume axis change re-recorded the base plot")
	}
	var latest float64
	app.Post(func() { latest = c.data.Bar(c.data.Len() - 1).Volume })
	app.Settle()
	if latest != 15010 {
		t.Fatalf("latest volume = %v, want 15010", latest)
	}
	app.Post(func() {
		if err := c.SetPaneCollapsed(VolumePane, false); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if got := app.Find("id:klinechart-plot").Drawing; got == plot {
		t.Fatal("restoring the volume pane did not repaint the base plot")
	}
	var high float64
	app.Post(func() {
		f := c.displayFrame()
		high = volumeScale(f.volume, f.scales).High
	})
	app.Settle()
	if high != 15010 {
		t.Fatalf("restored volume axis high = %v, want 15010", high)
	}
	var x float64
	app.Post(func() { x = c.geometry(c.bounds).Time.Center(len(data) - 1) })
	app.Settle()
	app.HoverAt("id:klinechart", core.Point{X: core.Points(x), Y: 140})
	fixed := app.Find("id:klinechart-tooltip-fixed")
	if !hasDrawText(fixed.Drawing, func(s string) bool { return strings.Contains(s, "VOL 15.0K") }) {
		t.Fatal("fixed top bar did not read the latest volume after restoring the pane")
	}
}

func TestMaximizedPaneIgnoresHiddenPriceScale(t *testing.T) {
	data := historyBars(150)
	app, c := withChart(t, data)
	app.Post(func() {
		if err := c.SetMaximizedPane(VolumePane); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	plot := app.Find("id:klinechart-plot").Drawing
	app.Post(func() {
		b := data[len(data)-1]
		b.High += 100
		b.Close += 90
		if err := c.UpdateBar(b); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if got := app.Find("id:klinechart-plot").Drawing; got != plot {
		t.Fatal("hidden price scale change re-recorded the maximized volume pane")
	}
}
