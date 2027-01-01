// Standalone external host module consuming only KLineChart-nsgo's public Go API.
package main

import (
	"flag"
	"math"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

type hostHandle struct {
	primary    *chart.Chart
	syncGroup  *chart.SyncGroup
	showSecond *core.Signal[bool]
	epoch      uint64

	mu           sync.Mutex
	historyCalls int
	failNext     bool
	historyPages [][]chart.Bar
	historyDone  chan error
}

func shanghaiLocation() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}

func generateBars(start time.Time, count int, step time.Duration, base float64) []chart.Bar {
	out := make([]chart.Bar, count)
	closePrice := base
	ts := start
	for i := range out {
		if i > 0 {
			if step == 0 {
				for {
					ts = ts.AddDate(0, 0, 1)
					if ts.Weekday() != time.Saturday && ts.Weekday() != time.Sunday {
						break
					}
				}
			} else {
				ts = ts.Add(step)
			}
		}
		f := float64(i)
		openPrice := closePrice + math.Sin(f*1.3)*0.6
		closePrice = openPrice + math.Sin(f*0.4)*1.4 + 0.12
		out[i] = chart.Bar{
			Timestamp: ts.UnixMilli(),
			Open:      openPrice,
			High:      max(openPrice, closePrice) + 0.8,
			Low:       min(openPrice, closePrice) - 0.8,
			Close:     closePrice,
			Volume:    120000 + 25000*math.Abs(math.Sin(f*0.7)),
		}
	}
	return out
}

func buildExternalHost(cx *core.Scope) (*hostHandle, core.Node) {
	loc := shanghaiLocation()
	allDaily := generateBars(time.Date(2025, time.June, 2, 0, 0, 0, 0, loc), 160, 0, 100.0)
	olderPage := allDaily[:40]
	initialDaily := allDaily[40:120]
	hourlyBars := generateBars(time.Date(2025, time.October, 15, 9, 30, 0, 0, loc), 360, time.Hour, 102.0)

	primary := chart.New(cx, chart.Options{
		Height: 680,
		TestID: "ext-primary",
	})
	primary.SetTimezone(loc)
	primary.SetRightOffsetBars(8)
	primary.SetCursorAxisBadgesVisible(true)
	primary.SetLastPriceLineVisible(true)
	primary.SetPaneLegendsVisible(true)
	_ = primary.SetTooltipMode(chart.TooltipFixed)

	maDef, err := chart.NewMA(5, 10, 20, 60)
	if err != nil {
		panic(err)
	}
	if err := primary.RegisterIndicator("MA-HOST", maDef); err != nil {
		panic(err)
	}
	if err := primary.AddIndicator("ma-host", "MA-HOST", chart.PricePane); err != nil {
		panic(err)
	}
	bollDef, err := chart.NewBOLL(20, 2)
	if err != nil {
		panic(err)
	}
	if err := primary.RegisterIndicator("BOLL-HOST", bollDef); err != nil {
		panic(err)
	}
	if err := primary.AddIndicator("boll-host", "BOLL-HOST", chart.PricePane); err != nil {
		panic(err)
	}
	if err := primary.AddPane(chart.PaneOptions{ID: "rsi", Label: "RSI Wilder", Weight: 0.7}); err != nil {
		panic(err)
	}
	rsiDef, err := chart.NewRSIWilder(6, 12, 24)
	if err != nil {
		panic(err)
	}
	if err := primary.RegisterIndicator("RSI-HOST", rsiDef); err != nil {
		panic(err)
	}
	if err := primary.AddIndicator("rsi-host", "RSI-HOST", "rsi"); err != nil {
		panic(err)
	}

	epoch, err := primary.SetSeries(chart.Series{Symbol: "600519.SH", Interval: "1d"}, initialDaily)
	if err != nil {
		panic(err)
	}

	sg := chart.NewSyncGroup(chart.SyncOptions{Crosshair: true, TimeRange: true})
	if err := sg.Add(primary); err != nil {
		panic(err)
	}

	h := &hostHandle{
		primary:      primary,
		syncGroup:    sg,
		showSecond:   core.NewSignal(cx, true),
		epoch:        epoch,
		historyPages: [][]chart.Bar{olderPage},
		historyDone:  make(chan error, 8),
	}

	primary.SetHistoryHandler(10, func(req chart.HistoryRequest) {
		go func() {
			h.mu.Lock()
			h.historyCalls++
			shouldFail := h.failNext
			h.failNext = false
			var page []chart.Bar
			hasMore := false
			if !shouldFail && len(h.historyPages) > 0 {
				page = h.historyPages[0]
				h.historyPages = h.historyPages[1:]
				hasMore = len(h.historyPages) > 0
			}
			h.mu.Unlock()

			cx.Post(func() {
				if shouldFail {
					_ = primary.FailHistory(req.RequestID)
					h.historyDone <- nil
					return
				}
				err := primary.ApplyHistoryPage(req.RequestID, page, hasMore)
				h.historyDone <- err
			})
		}()
	})

	node := core.View{
		Style: core.Style{
			Width:     core.Pct(100),
			Height:    core.Pct(100),
			Direction: core.Row,
		},
		Children: []core.Node{
			core.View{
				Style:    core.Style{Width: core.Pt(700), Height: core.Pt(680)},
				Children: []core.Node{primary.View()},
			},
			core.View{
				Style: core.Style{Width: core.Pt(560), Height: core.Pt(680)},
				Children: []core.Node{core.Dynamic(func(sc *core.Scope) core.Node {
					if !h.showSecond.Get() {
						return nil
					}
					return core.Untracked(sc, func() core.Node {
						sec := chart.New(sc, chart.Options{
							Height: 680,
							TestID: "ext-secondary",
						})
						sec.SetTimezone(loc)
						sec.SetCursorAxisBadgesVisible(true)
						sec.SetPaneLegendsVisible(true)
						_ = sec.SetTooltipMode(chart.TooltipFixed)
						_, _ = sec.SetSeries(chart.Series{Symbol: "600519.SH", Interval: "1h"}, hourlyBars)
						_ = sg.Add(sec)
						return sec.View()
					})
				})},
			},
		},
	}
	return h, node
}

func main() {
	review := flag.Bool("review", false, "open the synthetic 5m/1h trade review workbench")
	trace := flag.Bool("review-log", false, "write review selection-to-chart and detail timing to stdout")
	flag.Parse()
	if *review {
		nsgo.Run(func(cx *core.Scope) core.Node { h, n := buildReview(cx, nil); h.trace = *trace; return n }, nsgo.WindowSize(1280, 720))
		return
	}
	nsgo.Run(func(cx *core.Scope) core.Node {
		_, node := buildExternalHost(cx)
		return node
	}, nsgo.WindowSize(1280, 720))
}
