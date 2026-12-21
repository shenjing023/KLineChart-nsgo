package klinechart

import (
	"errors"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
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
