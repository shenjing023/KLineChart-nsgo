// The host owns exchange sessions, simulated IO, record IDs and pagination.
// The reusable chart receives only bar opening times and axis values.
package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

const five = int64(5 * time.Minute / time.Millisecond)

type reviewTrade struct {
	id, symbol string
	at         int64
	price      float64
}
type reviewSchedule func(kind, id string, completion func())
type reviewIntent struct {
	started              time.Time
	seq, gen             uint64
	trade                reviewTrade
	open                 int64
	focused, waitingPage bool
}
type reviewPage struct {
	seq, gen, request uint64
	series            chart.Series
}
type reviewHost struct {
	trace                                        bool
	cx                                           *core.Scope
	primary, secondary                           *chart.Chart
	group                                        *chart.SyncGroup
	loc                                          *time.Location
	rows                                         []chart.Bar
	trades                                       []reviewTrade
	original                                     []chart.BarMarker
	cutoff                                       int64 // End of last fully arrived five-minute bar.
	selected, detail, displayed, status, matches *core.Signal[string]
	showSecond                                   *core.Signal[bool]
	later                                        reviewSchedule
	seq                                          uint64
	intent                                       *reviewIntent
	pending                                      reviewPage
	closed, failNext                             bool
}

func reviewSlot(ts int64, loc *time.Location) (int64, bool) {
	dt := time.UnixMilli(ts).In(loc)
	m := dt.Hour()*60 + dt.Minute()
	if dt.Weekday() == time.Saturday || dt.Weekday() == time.Sunday || !(m >= 570 && m < 690 || m >= 780 && m < 900) {
		return 0, false
	}
	return time.Date(dt.Year(), dt.Month(), dt.Day(), dt.Hour(), dt.Minute()/5*5, 0, 0, loc).UnixMilli(), true
}
func hourSlot(ts int64, loc *time.Location) int64 {
	dt := time.UnixMilli(ts).In(loc)
	m := dt.Hour()*60 + dt.Minute()
	base := 570
	if m >= 780 {
		base = 780
	}
	m = base + 60*((m-base)/60)
	return time.Date(dt.Year(), dt.Month(), dt.Day(), m/60, m%60, 0, 0, loc).UnixMilli()
}

// Synthetic sessions: weekdays only, deliberately not a production holiday calendar.
func reviewRows(loc *time.Location) []chart.Bar {
	ts := time.Date(2026, 10, 15, 10, 35, 0, 0, loc).UnixMilli()
	t0 := ts
	for i := 0; i < 150; {
		t0 -= five
		if _, ok := reviewSlot(t0, loc); ok {
			i++
		}
	}
	rows := make([]chart.Bar, 0, 300)
	for at := t0; len(rows) < 300; at += five {
		if _, ok := reviewSlot(at, loc); !ok || at == ts+30*60000 {
			continue
		}
		i := float64(len(rows))
		o := 12.5 + math.Sin(i*.13)*.18
		cl := o + .05*math.Sin(i*.37)
		rows = append(rows, chart.Bar{Timestamp: at, Open: o, High: max(o, cl) + .26, Low: min(o, cl) - .26, Close: cl, Volume: 1000 + i})
	}
	return rows
}
func reviewHours(rows []chart.Bar, cutoff int64, loc *time.Location) []chart.Bar {
	out := make([]chart.Bar, 0, len(rows)/12+2)
	for _, b := range rows {
		if b.Timestamp+five > cutoff {
			break
		}
		ts := hourSlot(b.Timestamp, loc)
		n := len(out)
		if n == 0 || out[n-1].Timestamp != ts {
			b.Timestamp = ts
			out = append(out, b)
			continue
		}
		x := &out[n-1]
		x.High = max(x.High, b.High)
		x.Low = min(x.Low, b.Low)
		x.Close = b.Close
		x.Volume += b.Volume
	}
	return out
}
func buildReview(cx *core.Scope, later reviewSchedule) (*reviewHost, core.Node) {
	loc := shanghaiLocation()
	rows := reviewRows(loc)
	at := rows[150].Timestamp
	h := &reviewHost{cx: cx, loc: loc, rows: rows, cutoff: rows[299].Timestamp + five, group: chart.NewSyncGroup(chart.SyncOptions{Crosshair: true, TimeRange: true}),
		selected: core.NewSignal(cx, ""), detail: core.NewSignal(cx, ""), displayed: core.NewSignal(cx, ""), status: core.NewSignal(cx, "点 A 从全景定位到成交"), matches: core.NewSignal(cx, ""), showSecond: core.NewSignal(cx, true), later: later,
		trades: []reviewTrade{{"A", "DEMO", at + 20000, 12.50}, {"B", "DEMO", at + 220000, 12.55}, {"C", "DEMO", rows[4].Timestamp + 1000, rows[4].Close}, {"D", "DEMO", rows[280].Timestamp + 1000, rows[280].Close},
			{"LUNCH", "DEMO", time.Date(2026, 10, 15, 12, 0, 0, 0, loc).UnixMilli(), 12.5}, {"HALT", "DEMO", at + 30*60000 + 1000, 12.5}, {"X", "X", at + 1000, 12.5}, {"Y", "Y", at + 2000, 12.5}},
		original: []chart.BarMarker{{Timestamp: rows[145].Timestamp, Pane: chart.PricePane, Shape: chart.MarkerCircle, Position: chart.MarkerBelowBar, Text: "note"}}}
	if h.later == nil {
		h.later = func(kind, id string, fn func()) {
			delay := 70 * time.Millisecond
			if id == "A" || id == "X" {
				delay = 230 * time.Millisecond
			}
			if kind == "page" {
				delay = 260 * time.Millisecond
			}
			time.AfterFunc(delay, func() { cx.Post(fn) })
		}
	}
	h.primary = h.newChart(cx, "review-main", 360)
	_, err := h.primary.SetSeries(chart.Series{Symbol: "DEMO", Interval: "5m"}, rows[60:240])
	mustReview(err)
	h.primary.SetMarkers(h.original)
	h.primary.SetFitAll(true)
	mustReview(h.group.Add(h.primary))
	h.primary.SetHistoryHandler(0, h.startPage)
	h.primary.OnBarClick(func(e chart.BarClick) {
		cx.Post(func() {
			if !h.closed && h.primary.Generation() == e.Generation {
				h.clickBar(e.OpenTimeMS)
			}
		})
	})
	cx.Cleanup(func() { h.closed = true; h.seq++; h.intent = nil })
	return h, h.view()
}
func mustReview(e error) {
	if e != nil {
		panic(e)
	}
}
func (h *reviewHost) newChart(sc *core.Scope, id string, height core.Points) *chart.Chart {
	c := chart.New(sc, chart.Options{TestID: id, Height: height, Timezone: h.loc})
	c.SetCursorAxisBadgesVisible(true)
	c.SetPaneLegendsVisible(true)
	return c
}
func (h *reviewHost) live(s *reviewIntent) bool {
	return !h.closed && s != nil && h.intent == s && h.seq == s.seq && h.primary.Generation() == s.gen
}
func (h *reviewHost) available() int {
	return sort.Search(len(h.rows), func(i int) bool { return h.rows[i].Timestamp+five > h.cutoff })
}
func (h *reviewHost) row(ts int64) int {
	return sort.Search(len(h.rows), func(i int) bool { return h.rows[i].Timestamp >= ts })
}
func (h *reviewHost) refreshSecond() {
	if h.secondary == nil {
		return
	}
	last, ok := h.primary.BarAt(h.primary.Len() - 1)
	if !ok {
		return
	}
	_, err := h.secondary.SetSeries(chart.Series{Symbol: h.primary.Series().Symbol, Interval: "1h"}, reviewHours(h.rows, min(h.cutoff, last.Timestamp+five), h.loc))
	mustReview(err)
}
func (h *reviewHost) selectID(id string) {
	// The row, marker, both charts and status are one visible user operation.
	h.cx.Batch(func() { h.beginSelection(id) })
}
func (h *reviewHost) beginSelection(id string) {
	if h.closed {
		return
	}
	var r reviewTrade
	for _, x := range h.trades {
		if x.id == id {
			r = x
			break
		}
	}
	if r.id == "" {
		return
	}
	h.seq++
	s := &reviewIntent{seq: h.seq, gen: h.primary.Generation(), trade: r}
	h.intent = s
	if h.trace {
		s.started = time.Now()
	}
	h.selected.Set(id)
	h.detail.Set("")
	h.matches.Set("")
	h.later("detail", id, func() {
		if h.live(s) {
			h.detail.Set(id)
			if h.trace {
				fmt.Printf("detail id=%s seq=%d after=%s\n", id, s.seq, time.Since(s.started))
			}
		}
	})
	ts, ok := reviewSlot(r.at, h.loc)
	if !ok {
		h.status.Set("休市：成交不属于任何交易时段")
		return
	}
	s.open = ts
	if r.at > h.cutoff || ts+five > h.cutoff {
		h.status.Set("尚未到达回放截止时刻")
		return
	}
	i := h.row(ts)
	if i == len(h.rows) || h.rows[i].Timestamp != ts {
		if i > 0 && i < len(h.rows) {
			h.status.Set("停牌：此时段没有成交柱")
		} else {
			h.status.Set("没有可加载历史")
		}
		return
	}
	h.locate(s)
}
func (h *reviewHost) locate(s *reviewIntent) {
	if !h.live(s) || s.focused {
		return
	}
	c := h.primary
	last, _ := c.BarAt(c.Len() - 1)
	first, _ := c.BarAt(0)
	if c.Series().Symbol != s.trade.symbol || s.open > last.Timestamp {
		h.status.Set("正在载入目标品种或更新的窗口")
		h.later("series", s.trade.id, func() {
			if !h.live(s) {
				return
			}
			i := h.row(s.open)
			n := h.available()
			lo := max(0, i-90)
			hi := min(n, i+91)
			if lo >= hi {
				h.status.Set("没有可加载历史")
				return
			}
			// Validate the current intent BEFORE replacing the previously displayed generation.
			h.cx.Batch(func() {
				gen, err := c.SetSeries(chart.Series{Symbol: s.trade.symbol, Interval: "5m"}, h.rows[lo:hi])
				if err != nil {
					h.status.Set(err.Error())
					return
				}
				s.gen = gen
				h.pending = reviewPage{}
				h.refreshSecond()
				h.locate(s)
			})
		})
		return
	}
	if s.open < first.Timestamp {
		s.waitingPage = true
		h.status.Set("正在向前分页")
		if h.pending.request == 0 && !c.RequestHistory() {
			h.status.Set("没有更多历史；可重试")
		}
		return
	}
	r, err := c.FocusBar(chart.FocusRequest{Generation: s.gen, OpenTimeMS: s.open, SpanBars: 101, AnchorRatio: .5, Match: chart.MatchExact, Cursor: &chart.CursorTarget{Pane: chart.PricePane, Axis: chart.DefaultAxis, Value: s.trade.price}})
	if err != nil {
		h.status.Set(err.Error())
		return
	}
	s.focused = true
	s.waitingPage = false
	// Keep other markers and reserve one slot for this selection.
	marks := make([]chart.BarMarker, 0, min(len(h.original), 4095)+1)
	marks = append(marks, h.original[:min(len(h.original), 4095)]...)
	marks = append(marks, chart.BarMarker{Pane: chart.PricePane, Timestamp: r.OpenTimeMS, Shape: chart.MarkerArrowDown, Position: chart.MarkerAboveBar, Text: s.trade.id, Color: core.RGBA(0xf8b460, 1)})
	c.SetMarkers(marks)
	h.displayed.Set(s.trade.id)
	if h.trace {
		fmt.Printf("chart id=%s seq=%d requested=%d actual=%d range=[%d,%d) price=%.2f visible=%t after=%s\n", s.trade.id, s.seq, s.open, r.OpenTimeMS, r.Range.From, r.Range.To, s.trade.price, r.PriceVisible, time.Since(s.started))
	}
	h.status.Set(fmt.Sprintf("已定位 %s · [%d,%d) · 成交价可见 %t", s.trade.id, r.Range.From, r.Range.To, r.PriceVisible))
}
func (h *reviewHost) startPage(req chart.HistoryRequest) {
	s := h.intent
	if !h.live(s) {
		_ = h.primary.FailHistory(req.RequestID)
		return
	}
	key := reviewPage{s.seq, s.gen, req.RequestID, req.Series}
	h.pending = key
	fail := h.failNext
	h.failNext = false
	h.later("page", s.trade.id, func() {
		if h.closed || h.pending != key {
			return
		}
		h.pending = reviewPage{}
		if h.primary.Generation() != key.gen || h.primary.Series() != key.series {
			return
		}
		c := h.primary
		if !h.live(s) {
			_ = c.FailHistory(key.request)
			if h.intent != nil && h.intent.waitingPage && !h.intent.focused {
				h.locate(h.intent)
			}
			return
		}
		if fail {
			_ = c.FailHistory(key.request)
			h.status.Set("模拟分页失败；可重试")
			return
		}
		hi := h.row(req.Before)
		lo := max(0, hi-30)
		more := lo > 0
		if err := c.ApplyHistoryPage(key.request, h.rows[lo:hi], more); err != nil {
			_ = c.FailHistory(key.request)
			h.status.Set(err.Error())
			return
		}
		if !more && s.open < h.rows[lo].Timestamp {
			h.status.Set("已到历史起点")
			return
		}
		h.locate(s)
	})
}
func (h *reviewHost) cancel() {
	h.seq++
	h.intent = nil
	h.selected.Set("")
	h.detail.Set("")
	h.status.Set("已取消；图表保留上次定位")
}
func (h *reviewHost) clickBar(ts int64) {
	var found []reviewTrade
	for _, r := range h.trades {
		if open, ok := reviewSlot(r.at, h.loc); r.symbol == h.primary.Series().Symbol && ok && open == ts {
			found = append(found, r)
		}
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].at == found[j].at {
			return found[i].id < found[j].id
		}
		return found[i].at < found[j].at
	})
	ids := make([]string, 0, len(found))
	keep := false
	for _, r := range found {
		ids = append(ids, r.id)
		keep = keep || h.selected.GetUntracked() == r.id
	}
	if len(found) > 0 && !keep {
		h.selectID(found[0].id)
	}
	h.matches.Set("本柱成交：" + strings.Join(ids, ", "))
}
func (h *reviewHost) view() core.Node {
	text := func(label string) core.Node {
		return core.Text{Content: label, Style: core.Style{FontWeight: 650, Color: core.RGBA(0xd9e7f0, 1)}}
	}
	read := func(id string, fn func() string) core.Node {
		return core.Text{TestID: id, ContentFunc: fn, Style: core.Style{FontSize: 13, Color: core.RGBA(0xb8c9d5, 1)}}
	}
	button := func(id, label string, f func()) core.Node { return ui.Button{TestID: id, Text: label, OnPress: f} }
	left := make([]core.Node, 0, 1+len(h.trades))
	left = append(left, text("成交记录 · 模拟数据"))
	for _, x := range h.trades {
		r := x
		when := time.UnixMilli(r.at).In(h.loc).Format("01-02 15:04")
		left = append(left, button("trade-"+r.id, fmt.Sprintf("%s · %s · %.2f", r.id, when, r.price), func() { h.selectID(r.id) }))
	}
	peer := core.Dynamic(func(sc *core.Scope) core.Node {
		if !h.showSecond.Get() {
			return nil
		}
		return core.Untracked(sc, func() core.Node {
			c := h.newChart(sc, "review-hour", 256)
			h.secondary = c
			h.refreshSecond()
			mustReview(h.group.Add(c))
			sc.Cleanup(func() {
				if h.secondary == c {
					h.secondary = nil
				}
			})
			// A remounted receiver may have missed the last broadcast.
			if s := h.intent; s != nil && s.focused && h.live(s) {
				_, _ = h.primary.FocusBar(chart.FocusRequest{Generation: s.gen, OpenTimeMS: s.open, SpanBars: 101, AnchorRatio: .5, Cursor: &chart.CursorTarget{Pane: chart.PricePane, Axis: chart.DefaultAxis, Value: s.trade.price}})
			}
			return c.View()
		})
	})
	middle := []core.Node{text("5 分钟 · 成交定位"), h.primary.View(), text("1 小时 · 同步时间线"), peer}
	right := []core.Node{text("成交详情"), read("review-selection", func() string { return "列表选中：" + h.selected.Get() + "\n图表定位：" + h.displayed.Get() }), read("review-detail", func() string {
		id := h.detail.Get()
		for _, r := range h.trades {
			if id == r.id {
				return fmt.Sprintf("%s · %s\n%s · %.2f", id, r.symbol, time.UnixMilli(r.at).In(h.loc).Format("01-02 15:04:05"), r.price)
			}
		}
		return "暂无详情"
	}), read("review-status", h.status.Get), read("review-matches", h.matches.Get), text("光标读数"), read("review-cursor", func() string {
		s, ok := h.primary.Crosshair()
		if !ok {
			return "无光标"
		}
		v := "仅时间"
		if s.ValueValid {
			v = fmt.Sprintf("轴值 %.2f", s.Value)
		}
		return fmt.Sprintf("%s · %s\nO %.2f  H %.2f\nL %.2f  C %.2f  V %.0f", time.UnixMilli(s.OpenTimeMS).In(h.loc).Format("01-02 15:04"), v, s.Bar.Open, s.Bar.High, s.Bar.Low, s.Bar.Close, s.Bar.Volume)
	}),
		button("review-retry", "重试", func() { h.selectID(h.selected.GetUntracked()) }), button("review-cancel", "取消", h.cancel), button("review-fail", "模拟下次分页失败", func() { h.failNext = true }), button("review-peer", "开关副图", func() { h.showSecond.Update(func(v bool) bool { return !v }) }), button("review-all", "全景", func() { h.primary.SetFitAll(true) }), button("review-latest", "最新", h.primary.ScrollToLatest)}
	panel := func(w int, children []core.Node) core.Node {
		return core.View{Style: core.Style{Width: core.Pct(float32(w)), Gap: 8, Padding: core.All(6)}, Children: children}
	}
	return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Direction: core.Row, Background: core.RGBA(0x0c1721, 1)}, Children: []core.Node{panel(18, left), panel(62, middle), panel(20, right)}}
}
