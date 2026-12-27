// Command market-grid is a multi-symbol, multi-timeframe desktop host using the public API.
package main

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

var (
	zone      = time.FixedZone("Asia/Shanghai", 8*3600)
	symbols   = []string{"科创模拟", "成长模拟", "指数模拟"}
	intervals = []string{"15m", "1h", "1d"}
	initial   = [4]chart.Series{
		{Symbol: "科创模拟", Interval: "15m"},
		{Symbol: "科创模拟", Interval: "1h"},
		{Symbol: "成长模拟", Interval: "15m"},
		{Symbol: "指数模拟", Interval: "1d"},
	}
)

const windowW, windowH = 1360, 920

// fixtures deliberately contain lunch/weekend gaps and one symbol's missing
// sessions. They model a host-owned historical dataset, not real quotes.
func fixture(meta chart.Series) []chart.Bar {
	y := 0
	for i, symbol := range symbols {
		if symbol == meta.Symbol {
			y = i
			break
		}
	}
	start := time.Date(2026, 6, 1, 9, 30, 0, 0, zone)
	end := time.Date(2026, 12, 25, 9, 30, 0, 0, zone)
	raw := make([]chart.Bar, 0, 2300)
	for d, day := 0, start; !day.After(end); d, day = d+1, day.AddDate(0, 0, 1) {
		if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday || (y == 1 && d%17 == 0) {
			continue
		}
		for _, session := range []time.Duration{0, 210 * time.Minute} {
			for n := range 8 {
				offset := session + time.Duration(n)*15*time.Minute
				ts := day.Add(offset)
				x := float64(d) + float64(offset)/float64(24*time.Hour)
				base := 45.0 + float64(y)*65 + 0.18*x + 4*math.Sin(x*0.24+float64(y)) + 2*math.Cos(x*0.82)
				o := base + math.Sin(x*12+float64(y))*.8
				c := base + math.Cos(x*9+float64(y))*.9
				raw = append(raw, chart.Bar{Timestamp: ts.UnixMilli(), Open: o, Close: c, High: max(o, c) + .7, Low: min(o, c) - .7, Volume: 11000 + 50000*math.Abs(math.Sin(x*3.1))})
			}
		}
	}
	// The host aggregates a common underlying 15m dataset. Complete sessions
	// contain 8 bars, and complete days 16, so groups never bridge the lunch
	// break or combine unrelated trading days.
	size := groupSize(meta.Interval)
	if size == 1 {
		return raw
	}
	out := make([]chart.Bar, 0, len(raw)/size)
	for i := 0; i < len(raw); i += size {
		out = append(out, combine(raw[i:min(i+size, len(raw))]))
	}
	return out
}

func groupSize(interval string) int {
	switch interval {
	case "1h":
		return 4
	case "1d":
		return 16
	default:
		return 1
	}
}

func combine(bars []chart.Bar) chart.Bar {
	b := bars[0]
	for _, next := range bars[1:] {
		b.High, b.Low = max(b.High, next.High), min(b.Low, next.Low)
		b.Close, b.Volume = next.Close, b.Volume+next.Volume
	}
	return b
}

// partialBar never reads a component whose timestamp is after the replay
// clock; a daily or hourly candle thus evolves at the same clock as 15m.
func partialBar(raw []chart.Bar, interval string, start, clock int64) chart.Bar {
	from := sort.Search(len(raw), func(i int) bool { return raw[i].Timestamp >= start })
	to := sort.Search(len(raw), func(i int) bool { return raw[i].Timestamp > clock })
	return combine(raw[from:min(from+groupSize(interval), to)])
}

type panel struct {
	c         *chart.Chart
	scope     *core.Scope
	slot      int
	meta      chart.Series
	bars      []chart.Bar
	head, end int
	epoch     uint64
	failNext  bool
	state     *core.Signal[string]
}

type dashboard struct {
	cx                                      *core.Scope
	group                                   *chart.SyncGroup
	panels                                  [4]*panel
	selection                               [4]chart.Series
	cache                                   map[chart.Series][]chart.Bar
	timeline                                []chart.Bar
	clock                                   int
	height                                  float64
	showFour, running, crosshair, timeRange *core.Signal[bool]
	status                                  *core.Signal[string]
	cancel                                  func() bool
	staleHistory, staleTicks, failures      int
}

func main()                         { nsgo.Run(Root, nsgo.WindowSize(windowW, windowH)) }
func Root(cx *core.Scope) core.Node { _, node := newDashboard(cx); return node }

func newDashboard(cx *core.Scope) (*dashboard, core.Node) {
	d := &dashboard{
		cx: cx, group: chart.NewSyncGroup(chart.SyncOptions{Crosshair: true}),
		cache:  make(map[chart.Series][]chart.Bar),
		height: windowH, showFour: core.NewSignal(cx, true), running: core.NewSignal(cx, false),
		crosshair: core.NewSignal(cx, true), timeRange: core.NewSignal(cx, false),
		status: core.NewSignal(cx, "就绪 / 模拟数据"),
	}
	d.selection = initial
	d.timeline = d.data(initial[0])
	d.clock = len(d.timeline) - 48
	cx.Cleanup(d.pause)
	first := d.mount(cx, 0)
	second := d.mount(cx, 1)
	control := row(
		core.Text{Content: "联动行情台 / 多标的多周期", Style: core.Style{Color: core.RGB(0xe8effa), FontSize: 19, FontWeight: 600}},
		btn("step", "推进 15 分钟", d.step),
		toggle("play", d.running, "播放", "暂停", d.togglePlayback),
		toggle("four", d.showFour, "显示四图", "收起下方两图", func() { d.showFour.Set(!d.showFour.Get()); d.reflow() }),
		toggle("crosshair", d.crosshair, "十字线联动：关", "十字线联动：开", func() { b := !d.crosshair.Get(); d.crosshair.Set(b); d.group.SetSyncCrosshair(b) }),
		toggle("range", d.timeRange, "时间范围：关", "时间范围：开", func() { b := !d.timeRange.Get(); d.timeRange.Set(b); d.group.SetSyncTimeRange(b) }),
		btn("all-latest", "全部回最新", func() {
			for _, p := range d.panels {
				if p != nil {
					p.c.ScrollToLatest()
				}
			}
		}),
	)
	bottom := core.Dynamic(func(sc *core.Scope) core.Node {
		if !d.showFour.Get() {
			return nil
		}
		return core.Untracked(sc, func() core.Node {
			return row(d.mount(sc, 2), d.mount(sc, 3))
		})
	})
	return d, core.View{
		Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: core.RGB(0x0b111b), Padding: core.All(8), Gap: 5, Overflow: core.Hidden},
		OnLayout: func(b core.Bounds) {
			h := float64(b.Size.Height)
			if h > 0 && h != d.height {
				d.height = h
				d.reflow()
			}
		},
		Children: []core.Node{control, core.Text{TestID: "grid-state", ContentFunc: d.status.Get, Style: core.Style{Color: core.RGB(0x95a8c1), FontSize: 12}}, row(first, second), bottom},
	}
}

func row(nodes ...core.Node) core.Node {
	return core.View{Style: core.Style{Direction: core.Row, Width: core.Pct(100), Gap: 6, AlignItems: core.AlignCenter}, Children: nodes}
}
func btn(id, label string, f func()) core.Node {
	return ui.Button{TestID: id, Text: label, Size: ui.SizeSmall, OnPress: f}
}
func toggle(id string, sig *core.Signal[bool], off, on string, f func()) core.Node {
	return ui.Button{TestID: id, Size: ui.SizeSmall, TextFunc: func() string {
		if sig.Get() {
			return on
		}
		return off
	}, OnPress: f}
}
func (d *dashboard) data(meta chart.Series) []chart.Bar {
	if bars, ok := d.cache[meta]; ok {
		return bars
	}
	bars := fixture(meta)
	d.cache[meta] = bars
	return bars
}
func (d *dashboard) chartHeight() float64 {
	rows := 1.0
	if d.showFour.GetUntracked() {
		rows = 2
	}
	return max(140, (d.height-83)/rows-62)
}
func (d *dashboard) reflow() {
	for _, p := range d.panels {
		if p != nil {
			p.c.SetHeight(d.chartHeight())
		}
	}
}

func (d *dashboard) mount(sc *core.Scope, i int) core.Node {
	c := chart.New(sc, chart.Options{Height: core.Points(d.chartHeight()), TestID: fmt.Sprintf("grid-%d", i), Timezone: zone})
	p := &panel{c: c, scope: sc, slot: i, state: core.NewSignal(sc, "")}
	d.panels[i] = p
	sc.Cleanup(func() {
		if d.panels[i] == p {
			d.panels[i] = nil
		}
	})
	c.SetRightOffsetBars(4)
	c.SetLastPriceLineVisible(true)
	c.SetCursorAxisBadgesVisible(true)
	must(c.SetTooltipMode(chart.TooltipFixed))
	if i%2 == 1 {
		must(c.AddPane(chart.PaneOptions{ID: "momentum", Label: "RSI Wilder", Weight: .6}))
		must(c.AddIndicator("rsi", "RSI-WILDER", "momentum"))
	}
	d.load(p, d.selection[i])
	must(d.group.Add(c))
	// Delayed completion simulates a real async provider, but is scoped and
	// deterministic, so headless tests do not race wall-clock goroutines.
	c.SetHistoryHandler(0, func(req chart.HistoryRequest) { d.request(p, req) })
	id := func(s string) string { return fmt.Sprintf("p%d-%s", i, s) }
	return core.View{
		Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Background: core.RGB(0x111c2b), BorderWidth: 1, BorderColor: core.RGB(0x2b3a50), CornerRadius: 6, Padding: core.All(3)},
		Children: []core.Node{
			row(btn(id("symbol"), "切换标的", func() { d.switchSeries(p, true) }),
				btn(id("period"), "切换周期", func() { d.switchSeries(p, false) }),
				btn(id("history"), "请求历史", func() {
					if !p.c.RequestHistory() {
						d.report("请求已进行或无更多历史")
					}
				}),
				btn(id("fail"), "历史失败", func() {
					p.failNext = true
					if !p.c.RequestHistory() {
						p.failNext = false
					}
				}),
				btn(id("older"), "向左", func() { p.c.PanBars(-20) }),
				btn(id("latest"), "最新", p.c.ScrollToLatest)),
			core.Text{TestID: id("state"), ContentFunc: p.state.Get, Style: core.Style{FontSize: 12, Color: core.RGB(0xd8e2f1)}},
			c.View(),
		},
	}
}
func must(err error) {
	if err != nil {
		panic(err)
	}
}
func (d *dashboard) load(p *panel, meta chart.Series) {
	bars := d.data(meta)
	end := sort.Search(len(bars), func(i int) bool { return bars[i].Timestamp > d.timeline[d.clock].Timestamp })
	head := max(0, end-120)
	loaded := append([]chart.Bar(nil), bars[head:end]...)
	if end > 0 {
		loaded[len(loaded)-1] = d.currentBar(meta, bars[end-1])
	}
	epoch, err := p.c.SetSeries(meta, loaded)
	if err != nil {
		d.report("加载失败: " + err.Error())
		return
	}
	p.bars, p.head, p.end, p.epoch, p.meta = bars, head, end, epoch, meta
	p.failNext = false
	d.selection[p.slot] = meta
	d.refresh(p)
}
func (d *dashboard) currentBar(meta chart.Series, full chart.Bar) chart.Bar {
	raw := d.data(chart.Series{Symbol: meta.Symbol, Interval: "15m"})
	return partialBar(raw, meta.Interval, full.Timestamp, d.timeline[d.clock].Timestamp)
}
func (d *dashboard) report(msg string) {
	d.status.Set(fmt.Sprintf("%s | 过期历史 %d · 旧订阅 %d · 历史失败 %d", msg, d.staleHistory, d.staleTicks, d.failures))
}
func (d *dashboard) refresh(p *panel) {
	p.state.Set(fmt.Sprintf("%s · %s · 已加载 %d 根 · 代次 %d", p.meta.Symbol, p.meta.Interval, p.end-p.head, p.epoch))
}
func nextOption(options []string, s string) string {
	for i, v := range options {
		if v == s {
			return options[(i+1)%len(options)]
		}
	}
	return options[0]
}
func (d *dashboard) switchSeries(p *panel, symbol bool) {
	oldEpoch, oldBar := p.epoch, p.bars[p.end-1]
	meta := p.meta
	if symbol {
		meta.Symbol = nextOption(symbols, meta.Symbol)
	} else {
		meta.Interval = nextOption(intervals, meta.Interval)
	}
	d.load(p, meta)
	// A final queued message belonging to a replaced subscription must not
	// mutate the new series. Deliberately keep the captured old epoch here.
	p.scope.AfterFunc(250*time.Millisecond, func() {
		if err := p.c.UpdateSeries(oldEpoch, oldBar); errors.Is(err, chart.ErrSeries) {
			d.staleTicks++
			d.report(fmt.Sprintf("已拒绝旧订阅 %d 次", d.staleTicks))
		} else if err != nil {
			d.report("实时错误: " + err.Error())
		}
	})
}
func (d *dashboard) request(p *panel, req chart.HistoryRequest) {
	from, to := max(0, p.head-60), p.head
	batch := p.bars[from:to]
	fail := p.failNext
	p.failNext = false
	p.scope.AfterFunc(300*time.Millisecond, func() {
		var err error
		if fail {
			err = p.c.FailHistory(req.RequestID)
		} else {
			err = p.c.ApplyHistoryPage(req.RequestID, batch, from > 0)
		}
		switch {
		case errors.Is(err, chart.ErrHistoryRequest):
			d.staleHistory++
			d.report(fmt.Sprintf("已丢弃过期历史响应 %d 次", d.staleHistory))
		case err != nil:
			_ = p.c.FailHistory(req.RequestID)
			d.report("历史加载失败: " + err.Error())
		case fail:
			d.failures++
			d.report("模拟历史失败，可重试")
		default:
			p.head = from
			d.refresh(p)
			d.report(fmt.Sprintf("历史前插 %d 根", to-from))
		}
	})
}
func (d *dashboard) step() {
	if d.clock+1 >= len(d.timeline) {
		d.pause()
		d.report("模拟行情已结束")
		return
	}
	d.clock++
	ts := d.timeline[d.clock].Timestamp
	d.cx.Batch(func() {
		for _, p := range d.panels {
			if p == nil {
				continue
			}
			for p.end < len(p.bars) && p.bars[p.end].Timestamp <= ts {
				// Restore the settled last candle before adding the next one.
				if err := p.c.UpdateSeries(p.epoch, p.bars[p.end-1]); err != nil {
					d.report(err.Error())
					return
				}
				if err := p.c.UpdateSeries(p.epoch, d.currentBar(p.meta, p.bars[p.end])); err != nil {
					d.report(err.Error())
					return
				}
				p.end++
			}
			// A coarse candle is reconstructed from the known 15m bars. It
			// keeps its timestamp and grows its OHLCV until the next candle.
			if p.end > 0 {
				b := d.currentBar(p.meta, p.bars[p.end-1])
				if err := p.c.UpdateSeries(p.epoch, b); err != nil {
					d.report(err.Error())
					return
				}
			}

			d.refresh(p)
		}
		d.report("模拟时间 " + time.UnixMilli(ts).In(zone).Format("01-02 15:04"))
	})
}
func (d *dashboard) pause() {
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	d.running.Set(false)
}
func (d *dashboard) togglePlayback() {
	if d.running.Get() {
		d.pause()
		return
	}
	d.running.Set(true)
	d.cancel = d.cx.AfterFunc(160*time.Millisecond, d.tick)
}
func (d *dashboard) tick() {
	d.cancel = nil
	d.step()
	if d.running.Get() {
		d.cancel = d.cx.AfterFunc(160*time.Millisecond, d.tick)
	}
}
