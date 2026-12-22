// The workstation is a host app using only KLineChart's public API.
package main

import (
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

// The launch option and on-chart selector use the same indicator order.
var extraIndicators = [...]string{"", "RSI", "RSI-WILDER", "KDJ", "EMA", "BOLL", "OBV", "CCI", "WR", "ATR", "DMI"}

type tfSpec struct {
	id, label string
	w         float64
}

var allTimeframes = [...]tfSpec{
	{"15m", "15分", 34},
	{"1h", "1时", 30},
	{"4h", "4时", 30},
	{"1d", "日线", 34},
	{"1w", "周线", 34},
}

var compactTimeframes = [...]tfSpec{
	{"15m", "15分", 34},
	{"1h", "1时", 30},
	{"1d", "日线", 34},
	{"1w", "周线", 34},
}

const (
	appWindowTitle = "KLineChart-nsgo"
	defaultWindowW = 1190
	defaultWindowH = 760
)

func main() {
	input := flag.String("csv", "", "CSV 行情路径: timestamp,open,high,low,close,volume (Unix 毫秒)")
	drawingFile := flag.String("drawings", "", "可选画线持久化 JSON 文件路径")
	symbol := flag.String("symbol", "", "可选 CSV 品种代码（默认取文件名）")
	interval := flag.String("interval", "source", "可选 CSV 周期元信息")
	live := flag.Bool("live-stdin", false, "先加载完整 CSV 历史，再从标准输入逐行接收实时 OHLCV")
	styles := flag.String("style", "candle", "主图形态: candle, hollow, ohlc, line 或 area")
	extra := flag.String("indicator", "", "可选附图指标: "+strings.Join(extraIndicators[1:], ", "))
	skinFlag := flag.String("skin", string(skinObsidian), "界面皮肤: obsidian, paper, studio 或 terminal")
	exportDir := flag.String("export-dir", "", "可选 PNG 快照导出目录（默认当前目录）")
	flag.Parse()

	sty := chart.PriceStyle(strings.ToLower(*styles))
	if !sty.Valid() {
		fmt.Fprintln(os.Stderr, "未知的 -style 参数:", *styles)
		os.Exit(2)
	}
	ind := strings.ToUpper(strings.TrimSpace(*extra))
	if !slices.Contains(extraIndicators[:], ind) {
		fmt.Fprintln(os.Stderr, "未知的 -indicator 参数:", *extra)
		os.Exit(2)
	}
	sk, ok := parseSkinID(*skinFlag)
	if !ok {
		fmt.Fprintln(os.Stderr, "未知的 -skin 参数:", *skinFlag)
		os.Exit(2)
	}
	if *live && *input == "" {
		fmt.Fprintln(os.Stderr, "-live-stdin 需要配合 -csv history.csv 使用")
		os.Exit(2)
	}
	var feed io.ReadCloser
	if *live {
		feed = os.Stdin
	}
	bars := demoBars()
	external := false
	if *input != "" {
		external = true
		f, err := os.Open(*input)
		if err == nil {
			bars, err = loadCSV(f)
			_ = f.Close()
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	data := demoDataID
	if *input != "" {
		if *symbol == "" {
			*symbol = filepath.Base(*input)
		}
		data = chart.Series{Symbol: *symbol, Interval: *interval}
	}
	applyWindowBranding(appWindowTitle)
	nsgo.Run(func(cx *core.Scope) core.Node {
		return makeWorkstation(cx, bars, data, *drawingFile, hostOptions{
			feed: feed, style: sty, indicator: ind, skin: sk, externalData: external, exportDir: *exportDir,
		})
	}, nsgo.WindowSize(defaultWindowW, defaultWindowH))
}

func Workstation(cx *core.Scope, bars []chart.Bar) core.Node {
	return workstation(cx, bars, demoDataID, "")
}

func workstation(cx *core.Scope, bars []chart.Bar, meta chart.Series, drawingPath string) core.Node {
	return makeWorkstation(cx, bars, meta, drawingPath, hostOptions{})
}

type hostOptions struct {
	feed         io.ReadCloser
	style        chart.PriceStyle
	indicator    string
	skin         skinID
	externalData bool
	exportDir    string
	syncGroup    *chart.SyncGroup
}

func makeWorkstation(cx *core.Scope, bars []chart.Bar, meta chart.Series, drawingPath string, o hostOptions) core.Node {
	initialSkin := o.skin
	if initialSkin == "" {
		initialSkin = skinObsidian
	}
	initSpec := lookupSkin(initialSkin)
	initTheme := initSpec.theme
	initLayout := computeLayout(initialSkin, defaultWindowW, defaultWindowH, true)

	c := chart.New(cx, chart.Options{
		Height: core.Points(initLayout.chart.h),
		TestID: "work-chart",
		Theme:  &initTheme,
	})
	c.SetRightOffsetBars(8)
	c.SetCursorAxisBadgesVisible(true)
	c.SetLastPriceLineVisible(true)
	c.SetPaneLegendsVisible(true)
	if o.style != "" {
		_ = c.SetPriceStyle(o.style)
	}

	status := core.NewSignal(cx, "就绪")
	hoverHint := core.NewSignal(cx, "")
	skinSig := core.NewSignal(cx, initialSkin)
	inspectorOpen := core.NewSignal(cx, true)
	maVisible := core.NewSignal(cx, c.DefaultAveragesVisible())
	vwapVisible := core.NewSignal(cx, c.AveragePriceLineVisible())
	maPresetExt := core.NewSignal(cx, false)
	sarEnabled := core.NewSignal(cx, false)
	volEnhanced := core.NewSignal(cx, false)
	markersEnabled := core.NewSignal(cx, false)
	extraInd := core.NewSignal(cx, o.indicator)
	replaying := core.NewSignal(cx, false)
	activeTool := core.NewSignal(cx, chart.DrawingKind(""))
	timeframeSig := core.NewSignal(cx, meta.Interval)
	armedCount := 0
	latestQuote := core.NewSignal(cx, quoteSnap{})
	winSize := core.NewSignal(cx, core.Size{Width: defaultWindowW, Height: defaultWindowH})
	lastSize := core.Size{Width: defaultWindowW, Height: defaultWindowH}
	splitEnabled := core.NewSignal(cx, false)
	syncTimeRange := core.NewSignal(cx, false)
	syncGroup := o.syncGroup
	if syncGroup == nil {
		syncGroup = chart.NewSyncGroup(chart.SyncOptions{Crosshair: true, TimeRange: false})
	}
	_ = syncGroup.Add(c)
	var subChart *chart.Chart
	splitVisible := core.NewMemo(cx, func() bool {
		return !o.externalData && o.feed == nil && splitEnabled.Get() && float64(winSize.Get().Width) >= 760
	})

	notify := func(message string, err error) {
		if err != nil {
			status.Set("错误: " + err.Error())
			return
		}
		status.Set(message)
	}
	setup := func(err error) {
		if err != nil {
			panic(err)
		}
	}

	setup(c.AddPane(chart.PaneOptions{ID: "macd", Label: "MACD 12 / 26 / 9"}))
	setup(c.AddIndicator("macd-default", "MACD", "macd"))
	setup(c.AddPane(chart.PaneOptions{ID: "trend", Label: "自定义指标 · 7周期高低中轨", Weight: .8}))
	setup(c.RegisterIndicator("MID7", chart.IndicatorDefinition{
		Name: "7周期高低中轨", Lookback: 7,
		Plots: []chart.IndicatorPlot{{Name: "MID7", Kind: chart.PlotLine, Color: core.RGBA(0xe5a451, 1)}},
		Calculate: func(in chart.IndicatorInput, values, _ []float64) {
			if in.Len() < 7 {
				return
			}
			hi, lo := in.Bar(0).High, in.Bar(0).Low
			for i := 1; i < in.Len(); i++ {
				b := in.Bar(i)
				hi = max(hi, b.High)
				lo = min(lo, b.Low)
			}
			values[0] = (hi + lo) * .5
		},
	}))
	setup(c.AddIndicator("midpoint-host", "MID7", "trend"))
	maExtDef, maExtErr := chart.NewMA(5, 10, 20, 60, 120)
	setup(maExtErr)
	setup(c.RegisterIndicator("MA-EXT", maExtDef))

	curBars := bars
	head, end := len(curBars)/4, max(1, len(curBars)*4/5)
	end = min(end, len(curBars))
	if o.indicator != "" {
		setup(c.AddPane(chart.PaneOptions{ID: "extra", Label: "附图指标"}))
		setup(c.AddIndicator("extra", o.indicator, "extra"))
	}
	if o.feed != nil {
		head, end = 0, len(curBars)
	}
	initialSlice := curBars[head:end]
	epoch, err := c.SetSeries(meta, initialSlice)
	if err != nil {
		return core.Text{Content: "无法加载行情数据: " + err.Error()}
	}
	syncLatestFromSlice := func(sl []chart.Bar) {
		if len(sl) == 0 {
			latestQuote.Set(quoteSnap{})
			return
		}
		q := quoteSnap{bar: sl[len(sl)-1], valid: true}
		if len(sl) > 1 {
			q.prevClose = sl[len(sl)-2].Close
			q.hasPrev = true
		}
		latestQuote.Set(q)
	}
	syncLatestFromSlice(initialSlice)
	loadedCount := core.NewSignal(cx, len(initialSlice))
	totalCount := core.NewSignal(cx, len(curBars))

	pushQuote := func(b chart.Bar) {
		cur := latestQuote.Get()
		if !cur.valid {
			latestQuote.Set(quoteSnap{bar: b, valid: true})
			return
		}
		if b.Timestamp == cur.bar.Timestamp {
			cur.bar = b
			latestQuote.Set(cur)
			return
		}
		latestQuote.Set(quoteSnap{bar: b, prevClose: cur.bar.Close, hasPrev: true, valid: true})
	}

	if o.feed != nil {
		ctx := cx.Context()
		go streamBars(ctx, o.feed, cx.Post, func(b chart.Bar) error {
			if err := c.UpdateSeries(epoch, b); err != nil {
				return err
			}
			pushQuote(b)
			return nil
		}, func(n int, last int64, err error) {
			if err != nil {
				notify("", err)
				return
			}
			loadedCount.Set(len(curBars) + n)
			totalCount.Set(len(curBars) + n)
			status.Set(fmt.Sprintf("已接收实时流 %d 条 · 最新时间戳 %d", n, last))
		})
	}

	var saved chart.DrawingDocument
	var savedOK bool
	if drawingPath != "" {
		doc, err := readDrawings(drawingPath)
		if err == nil {
			if err = c.RestoreDrawings(doc); err == nil {
				saved, savedOK = doc, true
			}
		}
		if err != nil && !os.IsNotExist(err) {
			notify("", err)
		}
	}

	var stopReplay func() bool
	stopActiveReplay := func() {
		if stopReplay != nil {
			stopReplay()
			stopReplay = nil
			replaying.Set(false)
		}
	}

	historyProvider := func(req chart.HistoryRequest) {
		if req.Generation != epoch || head >= end || curBars[head].Timestamp != req.EarliestTime {
			c.FailHistory(req.RequestID)
			return
		}
		if head == 0 {
			if err := c.ApplyHistoryPage(req.RequestID, nil, false); err != nil {
				notify("", err)
			} else {
				status.Set("没有更早的历史数据")
			}
			return
		}
		next := max(0, head-48)
		if err := c.ApplyHistoryPage(req.RequestID, curBars[next:head], next > 0); err != nil {
			notify("", err)
			return
		}
		head = next
		loadedCount.Set(end - head)
		status.Set("已加载历史数据")
	}
	if o.feed == nil {
		trigger := 30
		if o.externalData {
			trigger = 0
		} // CSV browsing stays manual.
		c.SetHistoryHandler(trigger, historyProvider)
	}
	load := func() {
		if head == 0 {
			status.Set("没有更早的历史数据")
			return
		}
		c.RequestHistory()
	}
	update := func() {
		if end >= len(curBars) {
			status.Set("回放已完成")
			return
		}
		nextBar := curBars[end]
		if err := c.UpdateSeries(epoch, nextBar); err != nil {
			notify("", err)
			return
		}
		pushQuote(nextBar)
		end++
		loadedCount.Set(end - head)
		status.Set("已接收新 K 线")
	}
	var replay func()
	replay = func() {
		if end >= len(curBars) {
			stopReplay = nil
			replaying.Set(false)
			status.Set("回放已完成")
			return
		}
		update()
		stopReplay = cx.AfterFunc(100*time.Millisecond, replay)
	}
	toggleReplay := func() {
		if stopReplay != nil {
			stopActiveReplay()
			status.Set("回放已暂停")
			return
		}
		replaying.Set(true)
		stopReplay = cx.AfterFunc(100*time.Millisecond, replay)
	}
	zoomBy := func(ratio float64) {
		r := c.VisibleRange()
		span := max(10, r.To-r.From)
		nextSpan := max(10, min(500, int(math.Round(float64(span)*ratio))))
		if nextSpan == span {
			if ratio < 1 {
				nextSpan = max(10, span-4)
			} else {
				nextSpan = min(500, span+4)
			}
		}
		if c.FollowingLatest() {
			// The toolbar expresses zoom in real bars; ZoomAt uses slots.
			nextSpan += int(math.Ceil(c.RightOffsetBars()))
		}
		c.ZoomAt(nextSpan, 1)
	}
	switchTimeframe := func(tf string) {
		if o.externalData || o.feed != nil || timeframeSig.Get() == tf {
			return
		}
		stopActiveReplay()
		nextBars := demoBarsFor(tf)
		nextHead, nextEnd := len(nextBars)/4, max(1, len(nextBars)*4/5)
		nextEnd = min(nextEnd, len(nextBars))
		nextMeta := chart.Series{Symbol: meta.Symbol, Interval: tf}
		newEpoch, err := c.SetSeries(nextMeta, nextBars[nextHead:nextEnd])
		if err != nil {
			notify("", err)
			return
		}
		cx.Batch(func() {
			curBars = nextBars
			head, end = nextHead, nextEnd
			epoch = newEpoch
			meta = nextMeta
			activeTool.Set("")
			markersEnabled.Set(false)
			timeframeSig.Set(tf)
			syncLatestFromSlice(curBars[head:end])
			loadedCount.Set(end - head)
			totalCount.Set(len(curBars))
			status.Set("周期: " + intervalLabel(tf))
		})
	}
	setExtraIndicator := func(next string) {
		cur := extraInd.Get()
		if cur == next {
			return
		}
		if cur != "" {
			c.RemoveIndicator("extra")
		}
		if next != "" {
			present := false
			for _, p := range c.Panes() {
				if p.ID == "extra" {
					present = true
				}
			}
			if !present {
				if e := c.AddPane(chart.PaneOptions{ID: "extra", Label: "附图指标"}); e != nil {
					notify("", e)
					return
				}
			}
			if e := c.AddIndicator("extra", next, "extra"); e != nil {
				notify("", e)
				return
			}
		} else {
			_ = c.RemovePane("extra")
		}
		extraInd.Set(next)
		if next == "" {
			status.Set("已关闭附图指标")
		} else {
			status.Set("附图指标: " + next)
		}
	}
	cycleIndicator := func() {
		cur := extraInd.Get()
		idx := max(0, slices.Index(extraIndicators[:], cur))
		next := extraIndicators[(idx+1)%len(extraIndicators)]
		setExtraIndicator(next)
	}
	styleNameZH := func(s chart.PriceStyle) string {
		switch s {
		case chart.PriceHollow:
			return "空心"
		case chart.PriceOHLC:
			return "OHLC"
		case chart.PriceLine:
			return "折线"
		case chart.PriceArea:
			return "分时"
		default:
			return "实体"
		}
	}
	setPriceStyle := func(next chart.PriceStyle) {
		notify("主图形态: "+styleNameZH(next), c.SetPriceStyle(next))
	}
	cyclePriceStyle := func() {
		m := map[chart.PriceStyle]chart.PriceStyle{
			chart.PriceCandles: chart.PriceHollow,
			chart.PriceHollow:  chart.PriceOHLC,
			chart.PriceOHLC:    chart.PriceLine,
			chart.PriceLine:    chart.PriceArea,
			chart.PriceArea:    chart.PriceCandles,
		}
		setPriceStyle(m[c.PriceStyle()])
	}
	scaleNameZH := func(m chart.PriceScaleMode) string {
		switch m {
		case chart.ScaleLog:
			return "对数"
		case chart.ScalePercent:
			return "百分"
		default:
			return "线性"
		}
	}
	setScaleMode := func(next chart.PriceScaleMode) {
		notify("价格坐标: "+scaleNameZH(next), c.SetPriceScaleMode(next))
	}
	cycleScaleMode := func() {
		m := map[chart.PriceScaleMode]chart.PriceScaleMode{
			chart.ScaleLinear:  chart.ScaleLog,
			chart.ScaleLog:     chart.ScalePercent,
			chart.ScalePercent: chart.ScaleLinear,
		}
		setScaleMode(m[c.PriceScaleMode()])
	}
	toggleMA := func() {
		next := !c.DefaultAveragesVisible()
		cx.Batch(func() {
			c.SetDefaultAveragesVisible(next)
			maVisible.Set(next)
			if next {
				status.Set("已显示均线")
			} else {
				status.Set("已隐藏均线")
			}
		})
	}
	toggleVWAP := func() {
		next := !c.AveragePriceLineVisible()
		cx.Batch(func() {
			c.SetAveragePriceLineVisible(next)
			vwapVisible.Set(next)
			if next {
				status.Set("已开启分时均价线")
			} else {
				status.Set("已关闭分时均价线")
			}
		})
	}
	toggleBoxZoom := func() {
		if c.BoxZoomActive() {
			c.CancelBoxZoom()
			status.Set("已取消框选放大")
			return
		}
		activeTool.Set("")
		c.BeginBoxZoom()
		status.Set("拖拽框选区间放大 [Esc 取消]")
	}
	toggleMaximizePrice := func() {
		if c.MaximizedPane() != "" {
			notify("已恢复多窗格", c.SetMaximizedPane(""))
			return
		}
		notify("主图已最大化", c.SetMaximizedPane(chart.PricePane))
	}
	resetYScales := func() {
		if c.ResetAllPaneScales() {
			status.Set("已重置全部 Y 轴缩放")
		} else {
			status.Set("所有窗格均为自动 Y 轴")
		}
	}
	toggleMAPreset := func() {
		next := !maPresetExt.Get()
		cx.Batch(func() {
			if next {
				c.SetDefaultAveragesVisible(false)
				maVisible.Set(false)
				if err := c.AddIndicator("ma-ext", "MA-EXT", chart.PricePane); err != nil {
					notify("", err)
					return
				}
				maPresetExt.Set(true)
				status.Set("均线预设: MA5/10/20/60/120")
			} else {
				c.RemoveIndicator("ma-ext")
				c.SetDefaultAveragesVisible(true)
				maVisible.Set(true)
				maPresetExt.Set(false)
				status.Set("均线预设: MA5/10/20")
			}
		})
	}
	toggleSAR := func() {
		next := !sarEnabled.Get()
		cx.Batch(func() {
			if next {
				if err := c.AddIndicator("sar-overlay", "SAR", chart.PricePane); err != nil {
					notify("", err)
					return
				}
				sarEnabled.Set(true)
				status.Set("已叠加 SAR 抛物转向")
			} else {
				c.RemoveIndicator("sar-overlay")
				sarEnabled.Set(false)
				status.Set("已关闭 SAR 抛物转向")
			}
		})
	}
	toggleVolEnhance := func() {
		next := !volEnhanced.Get()
		cx.Batch(func() {
			if next {
				if err := c.AddIndicator("vol-ma", "VOL-MA", chart.VolumePane); err != nil {
					notify("", err)
					return
				}
				c.SetVolumeStyleFunc(func(ctx chart.VolumeBarContext) chart.VolumeBarStyle {
					if ctx.HasPrev && ctx.Bar.Volume >= 1.8*ctx.Prev.Volume {
						return chart.VolumeBarStyle{Color: core.RGBA(0xf59e0b, 0.9)}
					}
					if ctx.Bar.Close > ctx.Bar.Open {
						return chart.VolumeBarStyle{Hollow: true}
					}
					return chart.VolumeBarStyle{}
				})
				volEnhanced.Set(true)
				status.Set("已开启均量线与倍量/空心阳量")
			} else {
				c.RemoveIndicator("vol-ma")
				c.SetVolumeStyleFunc(nil)
				volEnhanced.Set(false)
				status.Set("已关闭均量增强")
			}
		})
	}
	buildDemoMarkers := func(sl []chart.Bar) []chart.BarMarker {
		var out []chart.BarMarker
		upRun, dnRun := 0, 0
		for i := 4; i < len(sl); i++ {
			b := sl[i]
			if b.Close > sl[i-4].Close {
				upRun++
				dnRun = 0
				if upRun <= 9 {
					out = append(out, chart.BarMarker{
						Timestamp: b.Timestamp,
						Position:  chart.MarkerAboveBar,
						Shape:     chart.MarkerText,
						Text:      fmt.Sprintf("%d", upRun),
						Color:     core.RGBA(0xf47578, 1),
					})
				}
				if upRun == 9 {
					out = append(out, chart.BarMarker{
						Timestamp: b.Timestamp,
						Position:  chart.MarkerAboveBar,
						Shape:     chart.MarkerArrowDown,
						Text:      "顶",
						Color:     core.RGBA(0xf47578, 1),
					})
					upRun = 0
				}
			} else if b.Close < sl[i-4].Close {
				dnRun++
				upRun = 0
				if dnRun <= 9 {
					out = append(out, chart.BarMarker{
						Timestamp: b.Timestamp,
						Position:  chart.MarkerBelowBar,
						Shape:     chart.MarkerText,
						Text:      fmt.Sprintf("%d", dnRun),
						Color:     core.RGBA(0x38bc95, 1),
					})
				}
				if dnRun == 9 {
					out = append(out, chart.BarMarker{
						Timestamp: b.Timestamp,
						Position:  chart.MarkerBelowBar,
						Shape:     chart.MarkerArrowUp,
						Text:      "底",
						Color:     core.RGBA(0x38bc95, 1),
					})
					dnRun = 0
				}
			} else {
				upRun, dnRun = 0, 0
			}
		}
		if len(sl) > 12 {
			b := sl[len(sl)-6]
			out = append(out, chart.BarMarker{
				Timestamp: b.Timestamp,
				Position:  chart.MarkerBelowBar,
				Shape:     chart.MarkerArrowUp,
				Text:      "突破",
				Color:     core.RGBA(0xf59e0b, 1),
			})
		}
		return out
	}
	toggleMarkers := func() {
		next := !markersEnabled.Get()
		cx.Batch(func() {
			if next {
				if err := c.SetMarkers(buildDemoMarkers(curBars[head:end])); err != nil {
					notify("", err)
					return
				}
				markersEnabled.Set(true)
				status.Set("已开启九转与信号标记")
			} else {
				c.ClearMarkers()
				markersEnabled.Set(false)
				status.Set("已清除信号标记")
			}
		})
	}
	isToolActive := func(kind chart.DrawingKind) bool {
		if activeTool.Get() != kind {
			return false
		}
		return len(c.SnapshotDrawings().Drawings) == armedCount && c.SelectedDrawing() == ""
	}
	armDrawing := func(kind chart.DrawingKind, msg string) {
		if isToolActive(kind) {
			c.CancelDrawing()
			activeTool.Set("")
			status.Set("已取消画线")
			return
		}
		if err := c.BeginDrawing(kind); err != nil {
			notify("", err)
			return
		}
		armedCount = len(c.SnapshotDrawings().Drawings)
		activeTool.Set(kind)
		status.Set(msg)
	}
	deleteDrawing := func() {
		activeTool.Set("")
		if c.DeleteSelectedDrawing() {
			status.Set("已删除画线")
		}
	}
	clearAllDrawings := func() {
		activeTool.Set("")
		doc := c.SnapshotDrawings()
		if len(doc.Drawings) == 0 {
			return
		}
		doc.Drawings = nil
		if err := c.RestoreDrawings(doc); err != nil {
			notify("", err)
			return
		}
		status.Set("已清空全部画线")
	}
	saveDrawings := func() {
		doc := c.SnapshotDrawings()
		if drawingPath != "" {
			if err := writeDrawings(drawingPath, doc); err != nil {
				notify("", err)
				return
			}
		}
		saved, savedOK = doc, true
		notify("画线已保存", nil)
	}
	restoreDrawings := func() {
		if !savedOK {
			status.Set("暂无已保存画线")
			return
		}
		activeTool.Set("")
		notify("画线已恢复", c.RestoreDrawings(saved))
	}
	toggleMeasure := func() {
		activeTool.Set("")
		if c.MeasureActive() {
			c.CancelMeasure()
			status.Set("已退出波段测距")
			return
		}
		c.BeginMeasure()
		status.Set("波段测距：点击或拖动测量涨跌幅与区间")
	}
	magnetLabelZH := func(m chart.MagnetMode) string {
		switch m {
		case chart.MagnetWeak:
			return "弱磁"
		case chart.MagnetStrong:
			return "强磁"
		default:
			return "磁铁:关"
		}
	}
	cycleMagnet := func() {
		next := chart.MagnetWeak
		switch c.MagnetMode() {
		case chart.MagnetWeak:
			next = chart.MagnetStrong
		case chart.MagnetStrong:
			next = chart.MagnetOff
		}
		if err := c.SetMagnetMode(next); err != nil {
			notify("", err)
			return
		}
		status.Set("磁铁吸附: " + magnetLabelZH(next))
	}
	undoDrawing := func() {
		activeTool.Set("")
		if c.UndoDrawing() {
			status.Set("已撤销画线")
		}
	}
	redoDrawing := func() {
		activeTool.Set("")
		if c.RedoDrawing() {
			status.Set("已重做画线")
		}
	}
	drawingPalette := []core.Color{0, core.RGB(0xF59E0B), core.RGB(0x38BDF8), core.RGB(0x22C55E), core.RGB(0xEF4444)}
	cycleDrawingColor := func(d chart.Drawing) {
		var st chart.DrawingStyle
		if d.Style != nil {
			st = *d.Style
		}
		nextIdx := 1
		for i, col := range drawingPalette {
			if col == st.Color {
				nextIdx = (i + 1) % len(drawingPalette)
				break
			}
		}
		st.Color = drawingPalette[nextIdx]
		if err := c.UpdateDrawingStyle(d.ID, &st); err == nil {
			status.Set("已切换画线颜色")
		}
	}
	toggleDrawingDash := func(d chart.Drawing) {
		var st chart.DrawingStyle
		if d.Style != nil {
			st = *d.Style
		}
		st.Dashed = !st.Dashed
		if err := c.UpdateDrawingStyle(d.ID, &st); err == nil {
			if st.Dashed {
				status.Set("已切换为虚线")
			} else {
				status.Set("已切换为实线")
			}
		}
	}
	syncChartHeight := func(id skinID, sz core.Size, open bool) {
		f := computeLayout(id, float64(sz.Width), float64(sz.Height), open)
		c.SetHeight(f.chart.h)
		if subChart != nil {
			subChart.SetHeight(f.chart.h)
		}
	}
	applySkin := func(next skinID) {
		s := lookupSkin(next)
		cx.Batch(func() {
			skinSig.Set(next)
			c.SetTheme(s.theme)
			if subChart != nil {
				subChart.SetTheme(s.theme)
			}
			syncChartHeight(next, winSize.Get(), inspectorOpen.Get())
			status.Set("皮肤: " + s.name)
		})
	}
	tooltipModeLabelZH := func(m chart.TooltipMode) string {
		switch m {
		case chart.TooltipFixed:
			return "提示:顶栏"
		case chart.TooltipHidden:
			return "提示:隐藏"
		default:
			return "提示:悬浮"
		}
	}
	tooltipModeNameZH := func(m chart.TooltipMode) string {
		switch m {
		case chart.TooltipFixed:
			return "顶栏"
		case chart.TooltipHidden:
			return "隐藏"
		default:
			return "悬浮"
		}
	}
	cycleTooltipMode := func() {
		var next chart.TooltipMode
		switch c.TooltipMode() {
		case chart.TooltipFloating:
			next = chart.TooltipFixed
		case chart.TooltipFixed:
			next = chart.TooltipHidden
		default:
			next = chart.TooltipFloating
		}
		if err := c.SetTooltipMode(next); err != nil {
			notify("", err)
			return
		}
		if subChart != nil {
			_ = subChart.SetTooltipMode(next)
		}
		status.Set("信息框: " + tooltipModeNameZH(next))
	}
	toggleSplit := func() {
		if o.externalData || o.feed != nil {
			return
		}
		next := !splitEnabled.Get()
		splitEnabled.Set(next)
		if next {
			if float64(winSize.Get().Width) < 760 {
				status.Set("窗口宽度不足 760pt，已自动隐藏副图")
			} else {
				status.Set("已开启分屏联动 (主图 + 1时副图)")
			}
		} else {
			status.Set("已关闭分屏联动")
		}
	}
	toggleSyncTime := func() {
		next := !syncTimeRange.Get()
		syncTimeRange.Set(next)
		syncGroup.SetSyncTimeRange(next)
		if next {
			status.Set("已开启多图时间联动")
		} else {
			status.Set("已关闭多图时间联动")
		}
	}
	exportPNG := func() {
		dir := strings.TrimSpace(o.exportDir)
		if dir == "" {
			dir = "."
		}
		clean := func(raw string) string {
			var b strings.Builder
			for _, r := range raw {
				if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
					b.WriteRune(r)
				} else {
					b.WriteByte('_')
				}
			}
			if b.Len() == 0 {
				return "chart"
			}
			return b.String()
		}
		sym := meta.Symbol
		if sym == "" {
			sym = demoDataID.Symbol
		}
		iv := timeframeSig.Get()
		if iv == "" {
			iv = meta.Interval
		}
		if iv == "" {
			iv = "1d"
		}
		if dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				notify("", err)
				return
			}
		}
		name := fmt.Sprintf("%s-%s-%s.png", clean(sym), clean(iv), time.Now().Format("20060102-150405"))
		outPath := filepath.Join(dir, name)
		f, err := os.Create(outPath)
		if err != nil {
			notify("", err)
			return
		}
		err = c.ExportPNG(f, chart.ExportOptions{PixelRatio: 1.5})
		closeErr := f.Close()
		if err != nil {
			_ = os.Remove(outPath)
			notify("", err)
			return
		}
		if closeErr != nil {
			notify("", closeErr)
			return
		}
		status.Set("已导出: " + name)
	}
	toggleInspector := func() {
		next := !inspectorOpen.Get()
		cx.Batch(func() {
			inspectorOpen.Set(next)
			syncChartHeight(skinSig.Get(), winSize.Get(), next)
		})
	}

	feedDisabled := func(id string) func() bool {
		if o.feed != nil && (id == "replay" || id == "live" || id == "history") {
			return func() bool { return true }
		}
		return nil
	}

	actionBtn := func(sc *core.Scope, s skinSpec, v btnVariant, id, label string, w float64, click func()) core.Node {
		return flatButton(sc, btnOpts{
			id: id, label: label, w: w, h: 26, variant: v,
			disabled: feedDisabled(id), onClick: click, skin: s,
		})
	}

	const skinTrackW = 196.0
	skinSwitcher := func(sc *core.Scope, s skinSpec, active skinID) core.Node {
		items := make([]core.Node, 0, len(skinOrder)+1)
		for _, id := range skinOrder {
			spec := lookupSkin(id)
			target := id
			items = append(items, flatButton(sc, btnOpts{
				id: "skin-" + string(id), label: spec.shortName, w: 40, h: 24,
				variant: btnSegment, active: func() bool { return target == active },
				onClick: func() { applySkin(target) }, skin: s,
			}))
		}
		items = append(items, flatButton(sc, btnOpts{
			id: "theme", label: "↻", w: 24, h: 24, variant: btnSegment,
			onClick: func() { applySkin(nextSkin(skinSig.Get())) }, skin: s,
		}))
		return segmentedTrack(s, skinTrackW, 28, items)
	}

	timeframeBar := func(sc *core.Scope, s skinSpec, compact bool) core.Node {
		if o.externalData || o.feed != nil {
			return nil
		}
		list := allTimeframes[:]
		totalW := 172.0
		if compact {
			list = compactTimeframes[:]
			totalW = 142.0
		}
		items := make([]core.Node, 0, len(list))
		for _, tf := range list {
			tSpec := tf
			items = append(items, flatButton(sc, btnOpts{
				id: "tf-" + tSpec.id, label: tSpec.label, w: tSpec.w, h: 24,
				variant: btnSegment,
				active:  func() bool { return timeframeSig.Get() == tSpec.id },
				onClick: func() { switchTimeframe(tSpec.id) },
				skin:    s,
			}))
		}
		return segmentedTrack(s, totalW, 28, items)
	}

	navGroup := func(sc *core.Scope, s skinSpec, v btnVariant) []core.Node {
		return []core.Node{
			actionBtn(sc, s, v, "older", "左移", 36, func() { c.PanBars(-36) }),
			actionBtn(sc, s, v, "history", "前插", 36, load),
			actionBtn(sc, s, v, "live", "新K", 34, update),
			flatButton(sc, btnOpts{
				id: "replay", w: 42, h: 26, variant: v, skin: s,
				disabled: feedDisabled("replay"),
				active:   func() bool { return replaying.Get() },
				labelFunc: func() string {
					if replaying.Get() {
						return "暂停"
					}
					return "回放"
				},
				onClick: toggleReplay,
			}),
			actionBtn(sc, s, v, "latest", "最新", 36, c.ScrollToLatest),
			actionBtn(sc, s, v, "zoom-out", "−", 24, func() { zoomBy(1.33) }),
			actionBtn(sc, s, v, "zoom-in", "+", 24, func() { zoomBy(0.75) }),
		}
	}

	viewGroup := func(sc *core.Scope, s skinSpec, v btnVariant) []core.Node {
		return []core.Node{
			flatButton(sc, btnOpts{
				id: "indicator-select", w: 46, h: 26, variant: v, skin: s,
				active: func() bool { return extraInd.Get() != "" },
				labelFunc: func() string {
					if cur := extraInd.Get(); cur != "" {
						if cur == "RSI-WILDER" {
							return "RSI-W"
						}
						return cur
					}
					return "附图"
				},
				onClick: cycleIndicator,
			}),
			flatButton(sc, btnOpts{
				id: "style", w: 36, h: 26, variant: v, skin: s,
				labelFunc: func() string { return styleNameZH(c.PriceStyle()) },
				onClick:   cyclePriceStyle,
			}),
			flatButton(sc, btnOpts{
				id: "scale-mode", w: 34, h: 26, variant: v, skin: s,
				active:    func() bool { return c.PriceScaleMode() != chart.ScaleLinear },
				labelFunc: func() string { return scaleNameZH(c.PriceScaleMode()) },
				onClick:   cycleScaleMode,
			}),
			flatButton(sc, btnOpts{
				id: "ma-toggle", label: "均线", w: 34, h: 26, variant: v, skin: s,
				active:  func() bool { return maVisible.Get() },
				onClick: toggleMA,
			}),
			flatButton(sc, btnOpts{
				id: "vwap-toggle", label: "均价", w: 34, h: 26, variant: v, skin: s,
				active:  func() bool { return vwapVisible.Get() },
				onClick: toggleVWAP,
			}),
			flatButton(sc, btnOpts{
				id: "box-zoom", label: "框选", w: 34, h: 26, variant: v, skin: s,
				active:  func() bool { return c.BoxZoomActive() },
				onClick: toggleBoxZoom,
			}),
			flatButton(sc, btnOpts{
				id: "pane-max", w: 34, h: 26, variant: v, skin: s,
				active: func() bool { return c.MaximizedPane() != "" },
				labelFunc: func() string {
					if c.MaximizedPane() != "" {
						return "还原"
					}
					return "全屏"
				},
				onClick: toggleMaximizePrice,
			}),
			flatButton(sc, btnOpts{
				id: "reset-y", label: "重置Y", w: 40, h: 26, variant: v, skin: s,
				active:  func() bool { return !c.PaneAutoScale(chart.PricePane) || !c.PaneAutoScale(chart.VolumePane) },
				onClick: resetYScales,
			}),
		}
	}

	v04Group := func(sc *core.Scope, s skinSpec, v btnVariant) []core.Node {
		return []core.Node{
			flatButton(sc, btnOpts{
				id: "ma-preset", w: 54, h: 26, variant: v, skin: s,
				active: func() bool { return maPresetExt.Get() },
				labelFunc: func() string {
					if maPresetExt.Get() {
						return "5均线"
					}
					return "均线组"
				},
				onClick: toggleMAPreset,
			}),
			flatButton(sc, btnOpts{
				id: "sar-toggle", label: "SAR", w: 40, h: 26, variant: v, skin: s,
				active:  func() bool { return sarEnabled.Get() },
				onClick: toggleSAR,
			}),
			flatButton(sc, btnOpts{
				id: "vol-enhance", label: "均量", w: 40, h: 26, variant: v, skin: s,
				active:  func() bool { return volEnhanced.Get() },
				onClick: toggleVolEnhance,
			}),
			flatButton(sc, btnOpts{
				id: "markers-toggle", label: "标记", w: 40, h: 26, variant: v, skin: s,
				active:  func() bool { return markersEnabled.Get() },
				onClick: toggleMarkers,
			}),
		}
	}

	v05Group := func(sc *core.Scope, s skinSpec, v btnVariant) []core.Node {
		return []core.Node{
			flatButton(sc, btnOpts{
				id: "magnet", w: 50, h: 26, variant: v, skin: s,
				active:    func() bool { return c.MagnetMode() != chart.MagnetOff },
				labelFunc: func() string { return magnetLabelZH(c.MagnetMode()) },
				onClick:   cycleMagnet,
			}),
			flatButton(sc, btnOpts{
				id: "undo", label: "撤销", w: 38, h: 26, variant: v, skin: s,
				disabled: func() bool { return !c.CanUndoDrawing() },
				onClick:  undoDrawing,
			}),
			flatButton(sc, btnOpts{
				id: "redo", label: "重做", w: 38, h: 26, variant: v, skin: s,
				disabled: func() bool { return !c.CanRedoDrawing() },
				onClick:  redoDrawing,
			}),
		}
	}

	v06Group := func(sc *core.Scope, s skinSpec, v btnVariant) []core.Node {
		nodes := []core.Node{
			flatButton(sc, btnOpts{
				id: "tooltip-mode", w: 66, h: 26, variant: v, skin: s,
				active:    func() bool { return c.TooltipMode() != chart.TooltipFloating },
				labelFunc: func() string { return tooltipModeLabelZH(c.TooltipMode()) },
				onClick:   cycleTooltipMode,
			}),
		}
		if !o.externalData && o.feed == nil {
			nodes = append(nodes,
				flatButton(sc, btnOpts{
					id: "split-toggle", label: "分屏", w: 42, h: 26, variant: v, skin: s,
					active:  func() bool { return splitEnabled.Get() },
					onClick: toggleSplit,
				}),
				flatButton(sc, btnOpts{
					id: "sync-time", label: "时间联动", w: 60, h: 26, variant: v, skin: s,
					active:  func() bool { return syncTimeRange.Get() },
					onClick: toggleSyncTime,
				}),
			)
		}
		return nodes
	}

	persistGroup := func(sc *core.Scope, s skinSpec, v btnVariant) []core.Node {
		return []core.Node{
			actionBtn(sc, s, v, "save", "保存", 36, saveDrawings),
			actionBtn(sc, s, v, "restore", "恢复", 36, restoreDrawings),
		}
	}

	type toolDef struct {
		id, name, term, hint string
		kind                 chart.DrawingKind
		msg                  string
		w                    float64
	}
	tools := []toolDef{
		{"horizontal", "水平线", "[H]水平", "水平线 [H] · 点击一点画价位线", chart.HorizontalLine, "点击 K 线绘制水平线", 54},
		{"trend", "趋势线", "[T]趋势", "趋势线 [T] · 同窗格点击两点", chart.TrendLine, "在同窗格点击两点绘制趋势线", 54},
		{"vertical", "垂直线", "[V]垂直", "垂直线 [V] · 点击一点标时间", chart.VerticalLine, "点击 K 线标记垂直时间线", 54},
		{"rect", "矩形", "[R]矩形", "矩形 [R] · 点击对角两点", chart.Rectangle, "点击对角两点绘制矩形区域", 54},
		{"fib", "斐波那契", "[F]斐波", "斐波那契 [F] · 点击高低两点", chart.FibonacciRetracement, "点击高低两点绘制斐波那契回撤", 54},
		{"ray", "射线", "[A]射线", "射线 [A] · 点击起点与方向", chart.RayLine, "点击起点与方向绘制射线", 54},
		{"straight", "直线", "[L]直线", "无限直线 [L] · 点击两点", chart.StraightLine, "点击两点绘制无限延伸直线", 54},
		{"channel", "平行通道", "[C]通道", "平行通道 [C] · 依次点击三点", chart.ParallelChannel, "依次点击三点绘制平行通道", 54},
		{"hray", "水平射线", "[E]水射", "水平射线 [E] · 点击起点向右延伸", chart.HorizontalRay, "点击起点绘制水平射线", 54},
		{"note", "标注", "[N]标注", "价格/文字标注 [N] · 点击 K 线添加标注", chart.TextAnnotation, "点击 K 线添加价格标注", 54},
	}

	drawingKindZH := func(k chart.DrawingKind) string {
		switch k {
		case chart.HorizontalLine:
			return "水平线"
		case chart.TrendLine:
			return "趋势线"
		case chart.VerticalLine:
			return "垂直线"
		case chart.Rectangle:
			return "矩形"
		case chart.FibonacciRetracement:
			return "斐波那契"
		case chart.RayLine:
			return "射线"
		case chart.StraightLine:
			return "无限直线"
		case chart.ParallelChannel:
			return "平行通道"
		case chart.HorizontalRay:
			return "水平射线"
		case chart.TextAnnotation:
			return "标注"
		default:
			return string(k)
		}
	}

	iconDrawGroup := func(sc *core.Scope, s skinSpec, size float64, rail bool) []core.Node {
		nodes := make([]core.Node, 0, len(tools)+2)
		for _, td := range tools {
			tdef := td
			nodes = append(nodes, flatButton(sc, btnOpts{
				id: tdef.id, icon: tdef.id, w: size, h: size, variant: btnGhost,
				railAccent: rail,
				active:     func() bool { return isToolActive(tdef.kind) },
				onHover: func(on bool) {
					if on {
						hoverHint.Set(tdef.hint)
					} else if hoverHint.Get() == tdef.hint {
						hoverHint.Set("")
					}
				},
				onClick: func() { armDrawing(tdef.kind, tdef.msg) },
				skin:    s,
			}))
		}
		const measureHint = "波段测距 [M] · 点击或拖动测量涨跌幅与区间"
		nodes = append(nodes, flatButton(sc, btnOpts{
			id: "measure", icon: "measure", w: size, h: size, variant: btnGhost,
			railAccent: rail,
			active:     func() bool { return c.MeasureActive() },
			onHover: func(on bool) {
				if on {
					hoverHint.Set(measureHint)
				} else if hoverHint.Get() == measureHint {
					hoverHint.Set("")
				}
			},
			onClick: toggleMeasure, skin: s,
		}))
		const delHint = "删除选中画线 [Del]"
		nodes = append(nodes, flatButton(sc, btnOpts{
			id: "delete", icon: "delete", w: size, h: size, variant: btnGhost,
			onHover: func(on bool) {
				if on {
					hoverHint.Set(delHint)
				} else if hoverHint.Get() == delHint {
					hoverHint.Set("")
				}
			},
			onClick: deleteDrawing, skin: s,
		}))
		return nodes
	}

	termDrawGroup := func(sc *core.Scope, s skinSpec) []core.Node {
		nodes := make([]core.Node, 0, len(tools)+2)
		for _, td := range tools {
			tdef := td
			nodes = append(nodes, flatButton(sc, btnOpts{
				id: tdef.id, label: tdef.term, w: tdef.w, h: 24, variant: btnCard,
				active:  func() bool { return isToolActive(tdef.kind) },
				onClick: func() { armDrawing(tdef.kind, tdef.msg) },
				skin:    s,
			}))
		}
		nodes = append(nodes, flatButton(sc, btnOpts{
			id: "measure", label: "[M]测距", w: 54, h: 24, variant: btnCard,
			active:  func() bool { return c.MeasureActive() },
			onClick: toggleMeasure, skin: s,
		}))
		nodes = append(nodes, flatButton(sc, btnOpts{
			id: "delete", label: "[Del]", w: 42, h: 24, variant: btnCard,
			onClick: deleteDrawing, skin: s,
		}))
		return nodes
	}

	stateText := func(s skinSpec) core.Node {
		return core.Text{
			TestID: "work-state",
			ContentFunc: func() string {
				r := c.VisibleRange()
				mode := "历史"
				if c.FollowingLatest() {
					mode = "最新"
				}
				return fmt.Sprintf("%s · 可见 [%d,%d) · %s", mode, r.From, r.To, status.Get())
			},
			Style: core.Style{FontSize: 11, Color: s.muted},
		}
	}

	selectionText := func(s skinSpec) core.Node {
		return core.Text{
			TestID: "work-selection",
			ContentFunc: func() string {
				return fmt.Sprintf("画线 %d · 已选 %s", len(c.SnapshotDrawings().Drawings), c.SelectedDrawing())
			},
			Style: core.Style{FontSize: 11, Color: s.muted},
		}
	}

	hintText := func(s skinSpec) core.Node {
		return core.Text{
			ContentFunc: func() string {
				if h := hoverHint.Get(); h != "" {
					return "· " + h
				}
				return ""
			},
			Style: core.Style{FontSize: 11, Color: s.accent},
		}
	}

	return core.View{
		TestID:    "work-root",
		Focusable: func() bool { return true },
		StyleFunc: func() core.Style {
			s := lookupSkin(skinSig.Get())
			return core.Style{
				Width:      core.Pct(100),
				Height:     core.Pct(100),
				Background: s.appBG,
				Overflow:   core.Hidden,
			}
		},
		OnKeyDown: func(e core.KeyEvent) bool {
			if e.Modifiers.Control || e.Modifiers.Platform || e.Modifiers.Alt {
				return false
			}
			switch e.Key {
			case "h", "H":
				armDrawing(chart.HorizontalLine, "点击 K 线绘制水平线")
				return true
			case "t", "T":
				armDrawing(chart.TrendLine, "在同窗格点击两点绘制趋势线")
				return true
			case "v", "V":
				armDrawing(chart.VerticalLine, "点击 K 线标记垂直时间线")
				return true
			case "r", "R":
				armDrawing(chart.Rectangle, "点击对角两点绘制矩形区域")
				return true
			case "f", "F":
				armDrawing(chart.FibonacciRetracement, "点击高低两点绘制斐波那契回撤")
				return true
			case "a", "A":
				armDrawing(chart.RayLine, "点击起点与方向绘制射线")
				return true
			case "l", "L":
				armDrawing(chart.StraightLine, "点击两点绘制无限延伸直线")
				return true
			case "c", "C":
				armDrawing(chart.ParallelChannel, "依次点击三点绘制平行通道")
				return true
			case "e", "E":
				armDrawing(chart.HorizontalRay, "点击起点绘制水平射线")
				return true
			case "n", "N":
				armDrawing(chart.TextAnnotation, "点击 K 线添加价格标注")
				return true
			case "m", "M":
				toggleMeasure()
				return true
			case "g", "G":
				cycleMagnet()
				return true
			case "i", "I":
				cycleTooltipMode()
				return true
			case " ", "Space":
				if o.feed == nil {
					toggleReplay()
					return true
				}
			case "1":
				applySkin(skinObsidian)
				return true
			case "2":
				applySkin(skinPaper)
				return true
			case "3":
				applySkin(skinStudio)
				return true
			case "4":
				applySkin(skinTerminal)
				return true
			case "+", "=":
				zoomBy(0.75)
				return true
			case "-", "_":
				zoomBy(1.33)
				return true
			}
			return false
		},
		OnLayout: func(b core.Bounds) {
			if b.Size.Width <= 0 || b.Size.Height <= 0 || b.Size == lastSize {
				return
			}
			prevW := lastSize.Width
			lastSize = b.Size
			cx.Batch(func() {
				winSize.Set(b.Size)
				syncChartHeight(skinSig.Get(), b.Size, inspectorOpen.Get())
				if splitEnabled.Get() && float64(b.Size.Width) < 760 && float64(prevW) >= 760 {
					status.Set("窗口宽度不足 760pt，已自动隐藏副图")
				}
			})
		},
		Children: []core.Node{
			// Main chart slot stays mounted across all skin switches.
			core.View{
				StyleFunc: func() core.Style {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					mainR, _, _ := splitRects(f.chart, splitVisible.Get())
					return rectStyle(mainR, s.theme.Background)
				},
				Children: []core.Node{c.View()},
			},
			// Vertical divider between split charts.
			core.View{
				PointerEvents: core.PointerEventsNone,
				StyleFunc: func() core.Style {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					_, _, divR := splitRects(f.chart, splitVisible.Get())
					return rectStyle(divR, s.border)
				},
			},
			// Secondary 1h chart mounted in an isolated Dynamic sub-scope for SyncGroup auto-detach.
			core.View{
				StyleFunc: func() core.Style {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					_, subR, _ := splitRects(f.chart, splitVisible.Get())
					return rectStyle(subR, s.theme.Background)
				},
				Children: []core.Node{core.Dynamic(func(sc *core.Scope) core.Node {
					if !splitVisible.Get() {
						return nil
					}
					return core.Untracked(sc, func() core.Node {
						skinNow := skinSig.GetUntracked()
						s := lookupSkin(skinNow)
						th := s.theme
						sz := winSize.GetUntracked()
						f := computeLayout(skinNow, float64(sz.Width), float64(sz.Height), inspectorOpen.GetUntracked())
						sub := chart.New(sc, chart.Options{
							Height: core.Points(f.chart.h),
							TestID: "work-sub-chart",
							Theme:  &th,
						})
						sub.SetRightOffsetBars(8)
						sub.SetCursorAxisBadgesVisible(true)
						sub.SetLastPriceLineVisible(true)
						sub.SetPaneLegendsVisible(true)
						_ = sub.SetTooltipMode(c.TooltipMode())
						subSym := meta.Symbol
						if subSym == "" {
							subSym = demoDataID.Symbol
						}
						_, _ = sub.SetSeries(chart.Series{Symbol: subSym, Interval: "1h"}, demoBarsFor("1h"))
						_ = syncGroup.Add(sub)
						subChart = sub
						sc.Cleanup(func() {
							if subChart == sub {
								subChart = nil
							}
						})
						return sub.View()
					})
				})},
			},

			// Top bar zone.
			core.View{
				StyleFunc: func() core.Style {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					return rectStyle(f.top, s.chromeBG)
				},
				Children: []core.Node{core.Dynamic(func(sc *core.Scope) core.Node {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					w := f.top.w

					var children []core.Node
					switch id {
					case skinPaper:
						tf := timeframeBar(sc, s, false)
						if f.narrow {
							row2 := []core.Node{}
							if tf != nil {
								row2 = append(row2, tf, toolbarSep(28, s.border))
							}
							row2 = append(row2, ohlcvCanvas(c, s, latestQuote, max(200, w-220), 28, false))
							children = append(children,
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(16), Top: core.Pt(8)},
									Children: []core.Node{symbolHeader(c, s, latestQuote, 224, 28)},
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(16, w-skinTrackW-16))), Top: core.Pt(8)},
									Children: []core.Node{skinSwitcher(sc, s, id)},
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(16), Top: core.Pt(44), Direction: core.Row, Gap: 4},
									Children: row2,
								},
							)
						} else {
							left := []core.Node{symbolHeader(c, s, latestQuote, 224, 28)}
							if tf != nil {
								left = append(left, toolbarSep(28, s.border), tf)
							}
							left = append(left, toolbarSep(28, s.border), ohlcvCanvas(c, s, latestQuote, 360, 28, false))
							children = append(children,
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(16), Top: core.Pt(10), Direction: core.Row, Gap: 4},
									Children: left,
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(16, w-skinTrackW-16))), Top: core.Pt(10)},
									Children: []core.Node{skinSwitcher(sc, s, id)},
								},
							)
						}
					case skinStudio:
						panelBtn := flatButton(sc, btnOpts{
							id: "inspector-toggle", w: 50, h: 28, variant: btnCard, skin: s,
							active: func() bool { return inspectorOpen.Get() },
							labelFunc: func() string {
								if inspectorOpen.Get() {
									return "收起"
								}
								return "面板"
							},
							onClick: toggleInspector,
						})
						rightW := skinTrackW + 6 + 50
						tf := timeframeBar(sc, s, false)
						if f.narrow {
							row2 := []core.Node{}
							if tf != nil {
								row2 = append(row2, tf, toolbarSep(28, s.border))
							}
							row2 = append(row2, ohlcvCanvas(c, s, latestQuote, max(200, w-220), 28, false))
							children = append(children,
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(12), Top: core.Pt(8)},
									Children: []core.Node{symbolHeader(c, s, latestQuote, 220, 28)},
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(12, w-rightW-12))), Top: core.Pt(8), Direction: core.Row, Gap: 6},
									Children: []core.Node{skinSwitcher(sc, s, id), panelBtn},
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(12), Top: core.Pt(42), Direction: core.Row, Gap: 4},
									Children: row2,
								},
							)
						} else {
							left := []core.Node{symbolHeader(c, s, latestQuote, 220, 28)}
							if tf != nil {
								left = append(left, toolbarSep(28, s.border), tf)
							}
							left = append(left, toolbarSep(28, s.border), ohlcvCanvas(c, s, latestQuote, 350, 28, false))
							children = append(children,
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(12), Top: core.Pt(8), Direction: core.Row, Gap: 4},
									Children: left,
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(12, w-rightW-12))), Top: core.Pt(8), Direction: core.Row, Gap: 6},
									Children: []core.Node{skinSwitcher(sc, s, id), panelBtn},
								},
							)
						}
					case skinTerminal:
						tf := timeframeBar(sc, s, false)
						row1Left := []core.Node{symbolHeader(c, s, latestQuote, 220, 28)}
						if tf != nil {
							row1Left = append(row1Left, toolbarSep(28, s.border), tf)
						}
						if !f.narrow {
							row1Left = append(row1Left, toolbarSep(28, s.border), ohlcvCanvas(c, s, latestQuote, 350, 28, false))
						}
						row2 := make([]core.Node, 0, 32)
						row2 = append(row2, navGroup(sc, s, btnCard)...)
						row2 = append(row2, toolbarSep(26, s.border))
						row2 = append(row2, termDrawGroup(sc, s)...)
						row2 = append(row2, toolbarSep(26, s.border))
						row2 = append(row2, v05Group(sc, s, btnCard)...)
						row2 = append(row2, toolbarSep(26, s.border))
						row2 = append(row2, viewGroup(sc, s, btnCard)...)
						row2 = append(row2, toolbarSep(26, s.border))
						row2 = append(row2, v04Group(sc, s, btnCard)...)
						row2 = append(row2, toolbarSep(26, s.border))
						row2 = append(row2, v06Group(sc, s, btnCard)...)
						row2 = append(row2, toolbarSep(26, s.border))
						row2 = append(row2, persistGroup(sc, s, btnCard)...)
						row2 = append(row2, actionBtn(sc, s, btnCard, "export-png", "截图", 38, exportPNG))
						children = append(children,
							core.View{
								Style:    core.Style{Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(4), Direction: core.Row, Gap: 4},
								Children: row1Left,
							},
							core.View{
								Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(10, w-skinTrackW-10))), Top: core.Pt(4)},
								Children: []core.Node{skinSwitcher(sc, s, id)},
							},
							dividerH(s.subtleBorder, 35, w),
							core.View{
								Style:    core.Style{Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(41), Width: core.Pt(core.Points(w - 20)), Direction: core.Row, Gap: 3, Wrap: core.Wrap},
								Children: row2,
							},
						)
					default: // skinObsidian
						tf := timeframeBar(sc, s, true)
						actions := make([]core.Node, 0, 20)
						if tf != nil {
							actions = append(actions, tf, toolbarSep(26, s.border))
						}
						actions = append(actions, navGroup(sc, s, btnGhost)...)
						actions = append(actions, toolbarSep(26, s.border))
						actions = append(actions, viewGroup(sc, s, btnGhost)...)
						actions = append(actions, toolbarSep(26, s.border))
						actions = append(actions, persistGroup(sc, s, btnGhost)...)
						if f.narrow {
							children = append(children,
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(8)},
									Children: []core.Node{symbolHeader(c, s, latestQuote, 224, 28)},
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(10, w-skinTrackW-10))), Top: core.Pt(8)},
									Children: []core.Node{skinSwitcher(sc, s, id)},
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(44), Width: core.Pt(core.Points(w - 20)), Direction: core.Row, Gap: 3, Wrap: core.Wrap},
									Children: actions,
								},
							)
						} else {
							left := append([]core.Node{
								symbolHeader(c, s, latestQuote, 212, 28),
								toolbarSep(28, s.border),
							}, actions...)
							children = append(children,
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(8), Direction: core.Row, Gap: 3},
									Children: left,
								},
								core.View{
									Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(10, w-skinTrackW-10))), Top: core.Pt(8)},
									Children: []core.Node{skinSwitcher(sc, s, id)},
								},
							)
						}
					}

					children = append(children, dividerH(s.border, f.top.h-1, w))
					return core.View{
						Style:    core.Style{Width: core.Pct(100), Height: core.Pct(100)},
						Children: children,
					}
				})},
			},

			// Left vertical ghost icon drawing rail (Obsidian & Studio).
			core.View{
				StyleFunc: func() core.Style {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					return rectStyle(f.left, s.chromeBG)
				},
				Children: []core.Node{core.Dynamic(func(sc *core.Scope) core.Node {
					id := skinSig.Get()
					sz := winSize.Get()
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					if f.left.w <= 0 {
						return nil
					}
					s := lookupSkin(id)
					items := iconDrawGroup(sc, s, 32, true)
					return core.View{
						Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
						Children: []core.Node{
							core.Scroll{
								Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
								Children: []core.Node{
									core.View{Style: core.Style{Width: core.Pct(100), Padding: core.All(7), Gap: 4}, Children: items},
								},
							},
							dividerV(s.border, f.left.w-1, f.left.h),
						},
					}
				})},
			},

			// Right collapsible inspector panel (Studio).
			core.View{
				StyleFunc: func() core.Style {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					return rectStyle(f.right, s.chromeBG)
				},
				Children: []core.Node{core.Dynamic(func(sc *core.Scope) core.Node {
					id := skinSig.Get()
					sz := winSize.Get()
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					if !f.showInspector {
						return nil
					}
					s := lookupSkin(id)

					// Card 1: Playback & progress
					summary := quoteSummaryCard(s, latestQuote, func() (int, int) {
						return loadedCount.Get(), totalCount.Get()
					})
					playbackRow := core.View{Style: core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap}, Children: navGroup(sc, s, btnCard)}

					// Card 2: Direct price styles + scale mode + indicators
					styleChoices := []struct {
						id, label string
						style     chart.PriceStyle
					}{
						{"style-candle", "实体", chart.PriceCandles},
						{"style-hollow", "空心", chart.PriceHollow},
						{"style-ohlc", "OHLC", chart.PriceOHLC},
						{"style-line", "折线", chart.PriceLine},
						{"style-area", "分时", chart.PriceArea},
					}
					styleBtns := make([]core.Node, 0, len(styleChoices))
					for _, scItem := range styleChoices {
						item := scItem
						styleBtns = append(styleBtns, flatButton(sc, btnOpts{
							id: item.id, label: item.label, w: 43, h: 24, variant: btnSegment, skin: s,
							active:  func() bool { return c.PriceStyle() == item.style },
							onClick: func() { setPriceStyle(item.style) },
						}))
					}
					styleBar := segmentedTrack(s, 232, 28, styleBtns)

					scaleChoices := []struct {
						id, label string
						mode      chart.PriceScaleMode
					}{
						{"scale-linear", "线性坐标", chart.ScaleLinear},
						{"scale-log", "对数坐标", chart.ScaleLog},
						{"scale-percent", "百分比", chart.ScalePercent},
					}
					scaleBtns := make([]core.Node, 0, len(scaleChoices))
					for _, sm := range scaleChoices {
						item := sm
						scaleBtns = append(scaleBtns, flatButton(sc, btnOpts{
							id: item.id, label: item.label, w: 74, h: 24, variant: btnSegment, skin: s,
							active:  func() bool { return c.PriceScaleMode() == item.mode },
							onClick: func() { setScaleMode(item.mode) },
						}))
					}
					scaleBar := segmentedTrack(s, 232, 28, scaleBtns)

					indGrid := make([]core.Node, 0, len(extraIndicators))
					for _, indID := range extraIndicators {
						tid := indID
						lbl := tid
						btnID := "ind-" + tid
						if tid == "" {
							lbl = "无附图"
							btnID = "ind-none"
						} else if tid == "RSI-WILDER" {
							lbl = "RSI-W"
						}
						indGrid = append(indGrid, flatButton(sc, btnOpts{
							id: btnID, label: lbl, w: 72, h: 24, variant: btnCard, skin: s,
							active:  func() bool { return extraInd.Get() == tid },
							onClick: func() { setExtraIndicator(tid) },
						}))
					}
					quickViewRow := core.View{
						Style:    core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap},
						Children: viewGroup(sc, s, btnCard),
					}
					v04Row := core.View{
						Style:    core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap},
						Children: v04Group(sc, s, btnCard),
					}
					v06Row := core.View{
						Style:    core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap},
						Children: v06Group(sc, s, btnCard),
					}
					indRow := core.View{
						Style:    core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap},
						Children: indGrid,
					}

					// Card 3: Drawings management
					v05Row := core.View{
						Style:    core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap},
						Children: v05Group(sc, s, btnCard),
					}
					persistRow := core.View{
						Style: core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap},
						Children: append(persistGroup(sc, s, btnCard),
							actionBtn(sc, s, btnCard, "clear-drawings", "清空", 44, clearAllDrawings),
							actionBtn(sc, s, btnCard, "export-png", "截图", 44, exportPNG),
						),
					}
					drawingList := core.Dynamic(func(dsc *core.Scope) core.Node {
						doc := c.SnapshotDrawings()
						sel := c.SelectedDrawing()
						if len(doc.Drawings) == 0 {
							return core.Text{Content: "暂无画线，请在左侧选择工具绘制", Style: core.Style{FontSize: 11, Color: s.muted}}
						}
						rows := make([]core.Node, 0, len(doc.Drawings))
						for _, item := range doc.Drawings {
							d := item
							did := d.ID
							locked := d.Style != nil && d.Style.Locked
							hidden := d.Style != nil && d.Style.Hidden
							dashed := d.Style != nil && d.Style.Dashed
							hasColor := d.Style != nil && d.Style.Color != 0
							label := fmt.Sprintf("%s · %.2f", drawingKindZH(d.Kind), d.Start.Value)
							col := s.text
							if hidden {
								col = s.muted
							} else if did == sel {
								col = s.btnActiveText
							}
							rows = append(rows, core.View{
								Style: core.Style{Direction: core.Row, Gap: 3},
								Children: []core.Node{
									inlineLabel(104, 22, core.Font{Size: 11, Weight: 400}, col, core.TextAlignStart, func() string {
										if did == sel {
											return "● " + label
										}
										return label
									}),
									flatButton(dsc, btnOpts{
										id: "lock-" + did, label: "锁", w: 22, h: 22, variant: btnGhost, skin: s,
										active: func() bool { return locked },
										onClick: func() {
											if c.SetDrawingLocked(did, !locked) {
												if !locked {
													status.Set("已锁定画线")
												} else {
													status.Set("已解锁画线")
												}
											}
										},
									}),
									flatButton(dsc, btnOpts{
										id: "hide-" + did, label: "隐", w: 22, h: 22, variant: btnGhost, skin: s,
										active: func() bool { return hidden },
										onClick: func() {
											if c.SetDrawingHidden(did, !hidden) {
												if !hidden {
													status.Set("已隐藏画线")
												} else {
													status.Set("已显示画线")
												}
											}
										},
									}),
									flatButton(dsc, btnOpts{
										id: "color-" + did, label: "色", w: 22, h: 22, variant: btnGhost, skin: s,
										active:  func() bool { return hasColor },
										onClick: func() { cycleDrawingColor(d) },
									}),
									flatButton(dsc, btnOpts{
										id: "dash-" + did, label: "虚", w: 22, h: 22, variant: btnGhost, skin: s,
										active:  func() bool { return dashed },
										onClick: func() { toggleDrawingDash(d) },
									}),
									flatButton(dsc, btnOpts{
										id: "rm-" + did, label: "×", w: 22, h: 22, variant: btnGhost, skin: s,
										disabled: func() bool { return locked },
										onClick: func() {
											if c.RemoveDrawing(did) {
												status.Set("已删除画线")
											}
										},
									}),
								},
							})
						}
						return core.View{Style: core.Style{Width: core.Pct(100), Gap: 4}, Children: rows}
					})

					return core.View{
						Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
						Children: []core.Node{
							core.Scroll{
								Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
								Children: []core.Node{
									core.View{
										Style: core.Style{Width: core.Pct(100), Padding: core.All(10), Gap: 10},
										Children: []core.Node{
											cardBox(s, "行情与回放", []core.Node{summary, playbackRow}),
											cardBox(s, "视图与指标", []core.Node{styleBar, scaleBar, quickViewRow, v04Row, v06Row, indRow}),
											cardBox(s, "画线管理", []core.Node{v05Row, persistRow, drawingList}),
										},
									},
								},
							},
							dividerV(s.border, 0, f.right.h),
						},
					}
				})},
			},

			// Bottom floating dock / status bar.
			core.View{
				StyleFunc: func() core.Style {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					bg := s.chromeBG
					if f.showBottomDock {
						bg = s.appBG
					}
					return rectStyle(f.bottom, bg)
				},
				Children: []core.Node{core.Dynamic(func(sc *core.Scope) core.Node {
					id := skinSig.Get()
					sz := winSize.Get()
					s := lookupSkin(id)
					f := computeLayout(id, float64(sz.Width), float64(sz.Height), inspectorOpen.Get())
					w := f.bottom.w

					var children []core.Node
					statusY := 7.0

					if f.showBottomDock {
						controls := make([]core.Node, 0, 26)
						controls = append(controls, navGroup(sc, s, btnGhost)...)
						controls = append(controls, toolbarSep(26, s.border))
						if id == skinPaper {
							controls = append(controls, iconDrawGroup(sc, s, 26, false)...)
							controls = append(controls, toolbarSep(26, s.border))
						}
						controls = append(controls, viewGroup(sc, s, btnGhost)...)
						controls = append(controls, toolbarSep(26, s.border))
						controls = append(controls, persistGroup(sc, s, btnGhost)...)

						dockW := min(w-24, 960.0)
						if id == skinStudio {
							dockW = min(w-24, 720.0)
						}
						dockH := 38.0
						if id == skinPaper || f.narrow {
							if f.narrow {
								dockW = w - 20
							}
							dockH = 70.0
						}
						dockX := max(10, (w-dockW)/2)
						children = append(children, core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(dockX)), Top: core.Pt(6)},
							Children: []core.Node{floatingDock(s, dockW, dockH, controls)},
						})
						statusY = dockH + 14
					}

					// Left status text + hover tool hint.
					children = append(children, core.View{
						Style:    core.Style{Position: core.Absolute, Left: core.Pt(12), Top: core.Pt(core.Points(statusY)), Direction: core.Row, Gap: 12},
						Children: []core.Node{stateText(s), selectionText(s), hintText(s)},
					})

					// Right-aligned live info in status strip.
					if !f.narrow {
						switch id {
						case skinObsidian:
							children = append(children, core.View{
								Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(12, w-390-12))), Top: core.Pt(0)},
								Children: []core.Node{ohlcvCanvas(c, s, latestQuote, 390, f.bottom.h, true)},
							})
						case skinTerminal:
							children = append(children, core.View{
								Style: core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(12, w-380-12))), Top: core.Pt(0)},
								Children: []core.Node{inlineLabel(380, f.bottom.h, core.Font{Size: 10, Weight: 400}, s.muted, core.TextAlignEnd, func() string {
									return "[1-4] 换肤  [I] 信息框  [Space] 回放  [ESC] 取消  [DEL] 删除  [HOME] 最新"
								})},
							})
						case skinPaper:
							children = append(children, core.View{
								Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(12, w-240-12))), Top: core.Pt(core.Points(statusY - 4))},
								Children: []core.Node{inlineLabel(240, 22, core.Font{Size: 10, Weight: 400}, s.muted, core.TextAlignEnd, func() string { return "纸墨工作台 · 拖拽浏览 · 滚轮缩放" })},
							})
						}
					}

					children = append(children, dividerH(s.border, 0, w))
					return core.View{
						Style:    core.Style{Width: core.Pct(100), Height: core.Pct(100)},
						Children: children,
					}
				})},
			},
		},
	}
}

func demoBars() []chart.Bar {
	return demoBarsFor("1d")
}

func demoBarsFor(interval string) []chart.Bar {
	const count = 320
	out := make([]chart.Bar, count)
	start := time.Date(2026, time.January, 5, 9, 30, 0, 0, time.UTC)
	if interval == "1d" || interval == "1w" {
		start = time.Date(2026, time.January, 5, 0, 0, 0, 0, time.UTC)
	}
	var step time.Duration
	scale, volScale, phase := 1.0, 1.0, 0.0
	switch interval {
	case "15m":
		step, scale, volScale, phase = 15*time.Minute, 0.35, 0.22, 1.2
	case "1h":
		step, scale, volScale, phase = time.Hour, 0.55, 0.45, 2.4
	case "4h":
		step, scale, volScale, phase = 4*time.Hour, 0.80, 0.72, 3.6
	case "1w":
		step, scale, volScale, phase = 7*24*time.Hour, 1.95, 4.2, 0.7
	default: // "1d"
		step, scale, volScale, phase = 0, 1.0, 1.0, 0.0
	}

	close := 104.0
	for i := range out {
		f := float64(i) + phase
		open := close + math.Sin(f*2.23)*1.4*scale
		close = open + (math.Sin(f*.285)*2.7+math.Cos(f*1.7)*1.9+.20)*scale
		if i > 0 {
			if step == 0 {
				for {
					start = start.AddDate(0, 0, 1)
					if start.Weekday() != time.Saturday && start.Weekday() != time.Sunday {
						break
					}
				}
			} else {
				start = start.Add(step)
			}
		}
		out[i] = chart.Bar{
			Timestamp: start.UnixMilli(),
			Open:      open,
			High:      max(open, close) + (.8+math.Abs(math.Sin(f*1.3)))*scale,
			Low:       min(open, close) - (.8+math.Abs(math.Cos(f*.9)))*scale,
			Close:     close,
			Volume:    (85000 + 28000*math.Abs(close-open)/max(0.2, scale) + 50000*math.Abs(math.Sin(f*.81))) * volScale,
		}
	}
	return out
}
