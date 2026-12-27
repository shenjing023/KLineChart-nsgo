// Command stresslab demonstrates a feature-dense chart and bounded workloads.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

const (
	windowW   = 1280
	windowH   = 900
	burstSize = 120
)

var baseTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
var meta = chart.Series{Symbol: "STRESS / SIMULATED", Interval: "1m"}

func barAt(i int) chart.Bar {
	x := float64(i)
	// Include periodic range expansions, flat bars and zero volume, while
	// guaranteeing that prepended pages are identical to full-history data.
	p := 100 + 9*math.Sin(x*.003) + 3*math.Sin(x*.12)
	o, c := p+math.Sin(x*.47)*.5, p+math.Cos(x*.24)*.6
	h, l := max(o, c)+.7, min(o, c)-.7
	v := 1000 + 800*math.Abs(math.Sin(x*.93))
	if i%31 == 0 {
		h += 8
		l -= 6
		v *= 5
	}
	if i%127 == 0 {
		o = p
		c = p
		h = p
		l = p
		v = 0
	}
	return chart.Bar{Timestamp: baseTime + int64(i)*60_000, Open: o, High: h, Low: l, Close: c, Volume: v}
}
func barsBetween(from, to int) []chart.Bar {
	b := make([]chart.Bar, to-from)
	for i := range b {
		b[i] = barAt(from + i)
	}
	return b
}

type lab struct {
	cx                *core.Scope
	c                 *chart.Chart
	head, end         int // loaded half-open absolute fixture range
	epoch             uint64
	events, remaining int
	samples           []time.Duration
	saved             []byte
	status            *core.Signal[string]
	busy, exporting   *core.Signal[bool]
	cancel            func() bool
	mixed             bool
	legendHidden      bool
	outDir            string
}

func main() {
	count := flag.Int("bars", 10000, "initial history count (1000..100000)")
	out := flag.String("export-dir", ".", "directory for PNG snapshots")
	flag.Parse()
	if *count < 1000 || *count > 100000 {
		fmt.Fprintln(os.Stderr, "-bars must be 1000..100000")
		os.Exit(2)
	}
	nsgo.Run(func(cx *core.Scope) core.Node { _, n := newLab(cx, *count, *out); return n }, nsgo.WindowSize(windowW, windowH))
}
func must(err error) {
	if err != nil {
		panic(err)
	}
}
func newLab(cx *core.Scope, count int, outDir string) (*lab, core.Node) {
	c := chart.New(cx, chart.Options{Height: windowH - 135, TestID: "stress-chart"})
	a := &lab{cx: cx, c: c, head: 1000, end: 1000 + count, outDir: outDir, status: core.NewSignal(cx, ""), busy: core.NewSignal(cx, false), exporting: core.NewSignal(cx, false)}
	cx.Cleanup(a.pause)
	c.SetRightOffsetBars(6)
	c.SetLastPriceLineVisible(true)
	c.SetCursorAxisBadgesVisible(true)
	must(c.SetTooltipMode(chart.TooltipFixed))
	must(c.AddIndicator("boll", "BOLL", chart.PricePane))
	must(c.AddIndicator("sar", "SAR", chart.PricePane))
	for _, p := range []struct {
		id          chart.PaneID
		title, name string
		weight      float64
	}{
		{"macd", "MACD", "MACD", .95}, {"rsi", "RSI Wilder", "RSI-WILDER", .8}, {"dmi", "DMI", "DMI", .8},
	} {
		must(c.AddPane(chart.PaneOptions{ID: p.id, Label: p.title, Weight: p.weight}))
		must(c.AddIndicator(string(p.id), p.name, p.id))
	}
	must(c.AddAxis(chart.PricePane, chart.AxisOptions{ID: "reference", Side: chart.AxisLeft, Mode: chart.ScalePercent, Precision: 1, UnitSuffix: "%"}))
	epoch, err := c.SetSeries(meta, barsBetween(a.head, a.end))
	must(err)
	a.epoch = epoch
	// Sparse reference data: an exactly-aligned chart would show gaps;
	// AlignFloor is intentional to demonstrate lower-frequency comparison.
	compare := make([]chart.Bar, 0, count/5)
	for i := a.head; i < a.end; i += 5 {
		b := barAt(i)
		b.Open *= 1.7
		b.High *= 1.7
		b.Low *= 1.7
		b.Close *= 1.7
		compare = append(compare, b)
	}
	must(c.AddCompareSeries("ref", chart.PricePane, "reference", chart.AlignFloor, core.RGB(0x57cbd0), "低频参考", compare))
	c.SetVolumeStyle(func(b chart.Bar, _ int) chart.VolumeStyle {
		if b.Volume > 5000 {
			return chart.VolumeStyle{Custom: true, Color: core.RGB(0xeab85a), Hollow: true}
		}
		return chart.VolumeStyle{}
	})
	// Marker clusters within the visible range, as well as sparse events
	// outside it to exercise visibility filtering.
	markers := make([]chart.BarMarker, 0, 1100)
	for i := a.head; i < a.end; i += max(10, count/1000) {
		markers = append(markers, chart.BarMarker{Timestamp: barAt(i).Timestamp, Position: chart.MarkerAboveBar, Shape: chart.MarkerCircle, Color: core.RGB(0x57cbd0)})
	}
	for i := a.end - 80; i < a.end; i += 10 {
		for j := range 3 {
			markers = append(markers, chart.BarMarker{Timestamp: barAt(i).Timestamp, Position: chart.MarkerBelowBar, Shape: chart.MarkerText, Text: fmt.Sprint(j + 1), Color: core.RGB(0xeab85a)})
		}
	}
	c.SetMarkers(markers)
	for i := range 12 {
		b := barAt(a.end - 8 - i*5)
		must(c.AddOverlay(chart.Overlay{ID: fmt.Sprintf("level-%02d", i), Kind: chart.OverlayHorizontalLine, Pane: chart.PricePane, Points: []chart.Anchor{{Timestamp: b.Timestamp, Value: b.Close + float64(i)*.12}}, Locked: i%3 == 0}))
	}
	p, q := barAt(a.end-70), barAt(a.end-25)
	must(c.AddOverlay(chart.Overlay{ID: "range-box", Kind: chart.OverlayRectangle, Pane: chart.PricePane, Points: []chart.Anchor{{Timestamp: p.Timestamp, Value: p.Low}, {Timestamp: q.Timestamp, Value: q.High}}}))
	must(c.AddOverlay(chart.Overlay{ID: "trend", Kind: chart.OverlayTrendLine, Pane: chart.PricePane, Points: []chart.Anchor{{Timestamp: p.Timestamp, Value: p.Close}, {Timestamp: q.Timestamp, Value: q.Close}}}))
	must(c.AddOverlay(chart.Overlay{ID: "retracement", Kind: chart.OverlayFibonacciRetracement, Pane: chart.PricePane, Points: []chart.Anchor{{Timestamp: p.Timestamp, Value: p.Low}, {Timestamp: q.Timestamp, Value: q.High}}}))
	must(c.AddOverlay(chart.Overlay{ID: "rsi-midline", Kind: chart.OverlayHorizontalLine, Pane: "rsi", Points: []chart.Anchor{{Timestamp: q.Timestamp, Value: 50}}}))

	a.report("就绪 / 全部合成数据")
	button := func(id, label string, f func()) core.Node {
		return ui.Button{TestID: id, Text: label, Size: ui.SizeSmall, OnPress: f}
	}
	row := func(nodes ...core.Node) core.Node {
		return core.View{Style: core.Style{Direction: core.Row, Gap: 6, Wrap: core.Wrap, AlignItems: core.AlignCenter}, Children: nodes}
	}
	return a, core.View{
		Style:    core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: core.RGB(0x0b111b), Padding: core.All(10), Gap: 6},
		OnLayout: func(b core.Bounds) { c.SetHeight(max(140, float64(b.Size.Height)-135)) },
		Children: []core.Node{
			core.Text{Content: "复杂功能与性能实验室 / Stress Lab", Style: core.Style{Color: core.RGB(0xe8effc), FontSize: 21, FontWeight: 600}},
			row(button("tail", "单次更新", func() {
				if !a.busy.Get() {
					a.event(false)
				}
			}),
				button("burst", "120 次尾部/追加", func() { a.start(false) }),
				button("mixed", "120 次混合场景", func() { a.start(true) }),
				button("stop", "停止", a.pause), button("older", "向左 100 根", func() { c.PanBars(-100) }),
				button("prepend", "前插 256 根", a.prepend), button("latest", "最新", c.ScrollToLatest),
				button("fit", "全景 FitAll", func() { c.SetFitAll(!c.FitAll()) })),
			row(button("collapse", "折叠/展开 RSI", func() { a.check(c.SetPaneCollapsed("rsi", !c.PaneCollapsed("rsi"))) }),
				button("max", "MACD 最大化", func() {
					if c.MaximizedPane() == "macd" {
						a.check(c.SetMaximizedPane(""))
					} else {
						a.check(c.SetMaximizedPane("macd"))
					}
				}),
				button("legend", "切换 RSI 图例", a.toggleLegend), button("save", "保存画线 JSON", a.save), button("restore", "恢复画线", a.restore),
				button("clear", "清空画线", c.ClearOverlays), button("export", "异步导出 PNG", a.export),
				button("theme", "切换主题", func() {
					if c.Theme() == chart.DarkTheme() {
						c.SetTheme(chart.LightTheme())
					} else {
						c.SetTheme(chart.DarkTheme())
					}
				})),
			core.Text{TestID: "stress-state", ContentFunc: a.status.Get, Style: core.Style{Color: core.RGB(0x95a8c1), FontSize: 12}},
			c.View(),
		},
	}
}
func (a *lab) check(err error) {
	if err != nil {
		a.report("错误: " + err.Error())
	}
}
func (a *lab) report(msg string) {
	var p95, maxTime time.Duration
	if len(a.samples) > 0 {
		cp := slices.Clone(a.samples)
		slices.Sort(cp)
		p95 = cp[(len(cp)*95+99)/100-1]
		maxTime = cp[len(cp)-1]
	}
	a.status.Set(fmt.Sprintf("%s | 历史 %d 根 | 事件 %d | 本轮 %d | API P95 %.2f ms / max %.2f ms（不含窗口呈现）", msg, a.c.Len(), a.events, len(a.samples), float64(p95)/float64(time.Millisecond), float64(maxTime)/float64(time.Millisecond)))
}
func (a *lab) update() error {
	n := a.end - 1
	b := barAt(n)
	// Every tenth event settles the provisional last candle and appends a new
	// timestamp; all other events replace that exact same timestamp.
	if (a.events+1)%10 == 0 {
		if err := a.c.UpdateSeries(a.epoch, b); err != nil {
			return err
		}
		if err := a.c.UpdateSeries(a.epoch, barAt(a.end)); err != nil {
			return err
		}
		a.end++
	} else {
		b.Close = b.Low + (b.High-b.Low)*(.2+.06*float64(a.events%9))
		if err := a.c.UpdateSeries(a.epoch, b); err != nil {
			return err
		}
	}
	return nil
}
func (a *lab) event(mixed bool) {
	start := time.Now()
	if err := a.update(); err != nil {
		a.pause()
		a.report("更新失败: " + err.Error())
		return
	}
	a.events++
	if mixed {
		switch a.events % 12 {
		case 1:
			a.c.PanBars(-65)
		case 3:
			a.c.ZoomAt(120, .5)
		case 5:
			a.c.ScrollToLatest()
		case 7:
			a.c.SetFitAll(true)
		case 8:
			a.c.SetFitAll(false)
		case 10:
			a.c.ZoomAt(210, .8)
		}
	}
	// One sample measures only synchronous public API work. The frame is
	// presented later by NSGo; this is not an FPS/end-to-end latency claim.
	if len(a.samples) == burstSize {
		a.samples = a.samples[:0]
	}
	a.samples = append(a.samples, time.Since(start))
	a.report("模拟更新")
}
func (a *lab) prepend() {
	from := max(0, a.head-256)
	if err := a.c.PrependSeries(a.epoch, barsBetween(from, a.head)); err != nil {
		a.check(err)
		return
	}
	a.head = from
	a.report("历史已前插")
}
func (a *lab) start(mixed bool) {
	if a.busy.Get() {
		return
	}
	a.samples = a.samples[:0]
	a.remaining = burstSize
	a.mixed = mixed
	a.busy.Set(true)
	a.cancel = a.cx.AfterFunc(20*time.Millisecond, a.tick)
}
func (a *lab) tick() {
	a.cancel = nil
	if !a.busy.Get() {
		return
	}
	a.event(a.mixed)
	if !a.busy.Get() {
		return
	}
	a.remaining--
	if a.remaining == 0 {
		a.busy.Set(false)
		a.report("本轮完成")
		return
	}
	// Schedule only after completion: no queues of overdue frames.
	a.cancel = a.cx.AfterFunc(20*time.Millisecond, a.tick)
}
func (a *lab) pause() {
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	if a.busy.Get() {
		a.busy.Set(false)
		a.report("已停止")
	}
}
func (a *lab) toggleLegend() {
	next := !a.legendHidden
	if err := a.c.SetPaneLegendVisible("rsi", !next); err != nil {
		a.check(err)
		return
	}
	a.legendHidden = next
}
func (a *lab) save() {
	raw, err := json.Marshal(a.c.SnapshotOverlays())
	if err != nil {
		a.check(err)
		return
	}
	a.saved = raw
	a.report(fmt.Sprintf("画线 JSON 已暂存 %d bytes", len(raw)))
}
func (a *lab) restore() {
	if len(a.saved) == 0 {
		a.report("请先保存画线")
		return
	}
	var doc chart.OverlayDocument
	if err := json.Unmarshal(a.saved, &doc); err != nil {
		a.check(err)
		return
	}
	if err := a.c.RestoreOverlays(doc); err != nil {
		a.check(err)
		return
	}
	a.report("画线已恢复")
}
func (a *lab) export() {
	if a.exporting.Get() {
		return
	}
	encode, err := a.c.PreparePNG(chart.ExportOptions{Width: 1280, Height: 760, PixelRatio: 1})
	if err != nil {
		a.check(err)
		return
	}
	a.exporting.Set(true)
	a.report("导出快照中")
	// PreparePNG captures the tape on the engine thread. Encoding and file
	// I/O happen off-thread; only the completion message returns via Post.
	go func() {
		f, err := os.CreateTemp(a.outDir, "stresslab-*.png")
		var path string
		if err == nil {
			path = f.Name()
			err = encode(f)
			if closeErr := f.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				_ = os.Remove(path)
			}
		}
		a.cx.Post(func() {
			a.exporting.Set(false)
			if err != nil {
				a.check(err)
				return
			}
			a.report("已导出 " + filepath.Base(path))
		})
	}()
}
