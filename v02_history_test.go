package klinechart_test

import (
	"errors"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

func TestV02HostPaginationRejectsLateSameGenerationAndAnchorsTwoPages(t *testing.T) {
	bars := make([]chart.Bar, 360)
	for i := range bars {
		bars[i] = chart.Bar{Timestamp: int64(i+1) * 60000, Open: 100, High: 104, Low: 97, Close: 101, Volume: 8000}
	}
	var c *chart.Chart
	var epoch uint64
	var requests []chart.HistoryRequest
	var firstWhere float64
	anchor := chart.DataPoint{Pane: chart.PricePane, Timestamp: bars[160].Timestamp, Value: 101}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = chart.New(cx, chart.Options{Height: 480})
		c.SetRightOffsetBars(8)
		var err error
		epoch, err = c.SetSeries(chart.Series{Symbol: "EXTERNAL", Interval: "1m"}, bars[100:310])
		if err != nil {
			t.Error(err)
		}
		c.SetHistoryHandler(30, func(req chart.HistoryRequest) { requests = append(requests, req) })
		return c.View()
	}, nsgotest.Size(930, 510))
	app.Settle()
	if len(requests) != 0 {
		t.Fatal("mount requested history without a gesture")
	}
	app.Post(func() { c.PanBars(-1000); c.ZoomAt(80, 0) })
	app.Resize(960, 520)
	app.Settle()
	if len(requests) != 0 {
		t.Fatal("layout, zoom, or programmatic pan requested a page")
	}
	drag := func() {
		app.DragAt("id:klinechart", core.Point{X: 240, Y: 145}, core.Point{X: 30}, core.Point{X: 70}, core.Point{X: 130})
		app.Settle()
	}
	drag()
	if len(requests) != 1 || requests[0].EarliestTime != bars[100].Timestamp {
		t.Fatalf("left-edge gesture did not queue the right page: %+v", requests)
	}
	drag()
	if len(requests) != 1 {
		t.Fatal("overlapping automatic history requests")
	}
	a := requests[0]
	app.Post(func() {
		if c.RequestHistory() || !c.FailHistory(a.RequestID) {
			t.Error("pending request not single-flight")
		}
		if p, ok := c.DataToScreen(anchor); !ok {
			t.Error("anchor missing")
		} else {
			firstWhere = p.X
		}
		if !c.RequestHistory() {
			t.Error("manual retry did not queue")
		}
	})
	app.Settle()
	b := requests[1]
	app.Post(func() {
		if a.Generation != b.Generation || a.RequestID == b.RequestID {
			t.Error("retry did not change the request token")
		}
		if err := c.ApplyHistoryPage(a.RequestID, bars[:30], true); !errors.Is(err, chart.ErrHistoryRequest) {
			t.Errorf("older same-generation page accepted: %v", err)
		}
		if _, ok := c.DataToScreen(chart.DataPoint{Pane: chart.PricePane, Timestamp: bars[29].Timestamp, Value: 101}); ok {
			t.Error("stale page mutated the public series")
		}
		if err := c.ApplyHistoryPage(b.RequestID, bars[60:100], true); err != nil {
			t.Error(err)
		}
		if !c.RequestHistory() {
			t.Error("second page not allowed")
		}
	})
	app.Settle()
	page2 := requests[2]
	app.Post(func() {
		if err := c.ApplyHistoryPage(page2.RequestID, bars[20:60], true); err != nil {
			t.Error(err)
		}
		if anchorPos, ok := c.DataToScreen(anchor); !ok || math.Abs(anchorPos.X-firstWhere) > 1 {
			t.Errorf("two prepends moved timestamp anchor %v to %v (convertible %v)", firstWhere, anchorPos.X, ok)
		}
		if !c.RequestHistory() {
			t.Error("third page not allowed")
		}
	})
	app.Settle()
	pending := requests[3]
	app.Post(func() {
		_, err := c.SetSeries(chart.Series{Symbol: "EXTERNAL", Interval: "5m"}, bars[230:])
		if err != nil {
			t.Error(err)
		}
		if err = c.ApplyHistoryPage(pending.RequestID, bars[:20], false); !errors.Is(err, chart.ErrHistoryRequest) {
			t.Error("old series page was not rejected", err)
		}
		if epoch == 0 || !c.RequestHistory() {
			t.Error("new series was not rearmed")
		}
	})
	app.Settle()
	pending = requests[4]
	app.Post(func() {
		if err := c.ApplyHistoryPage(pending.RequestID, nil, false); err != nil || c.RequestHistory() {
			t.Error("empty final page failed to mark exhaustion", err)
		}
	})
	app.Settle()
}

func TestV02ManualPrependInvalidatesQueuedRequestAndInvalidPagesDoNotMuteProvider(t *testing.T) {
	bars := make([]chart.Bar, 100)
	for i := range bars {
		bars[i] = chart.Bar{Timestamp: int64(i+1) * 60000, Open: 4, High: 9, Low: 1, Close: 6, Volume: 50}
	}
	var c *chart.Chart
	var generation uint64
	var seen []chart.HistoryRequest
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = chart.New(cx, chart.Options{})
		var err error
		generation, err = c.SetSeries(chart.Series{Symbol: "EXT", Interval: "1m"}, bars[45:])
		if err != nil {
			t.Error(err)
		}
		c.SetHistoryHandler(0, func(req chart.HistoryRequest) { seen = append(seen, req) })
		return c.View()
	}, nsgotest.Size(800, 430))
	app.Post(func() {
		if !c.RequestHistory() {
			t.Error("manual only handler did not queue")
		}
		if err := c.PrependSeries(generation, bars[30:45]); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if len(seen) != 0 {
		t.Fatalf("cancelled queued request called provider: %v", seen)
	}
	app.Post(func() {
		if !c.RequestHistory() {
			t.Error("manual next page did not queue")
		}
	})
	app.Settle()
	app.Post(func() {
		if err := c.ApplyHistoryPage(seen[0].RequestID, nil, true); !errors.Is(err, chart.ErrHistoryPage) {
			t.Error("empty nonterminal page accepted", err)
		}
		if !c.RequestHistory() {
			t.Error("invalid page stopped retry")
		}
	})
	app.Settle()
	app.Post(func() {
		if err := c.ApplyHistoryPage(seen[1].RequestID, bars[25:34], true); !errors.Is(err, chart.ErrBarOrder) {
			t.Error("overlap did not fail", err)
		}
		if !c.RequestHistory() {
			t.Error("overlap stopped retry")
		}
	})
	app.Settle()
}
