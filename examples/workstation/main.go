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

	sty, ok := parsePriceStyle(*styles)
	if !ok {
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

type workstationApp struct {
	cx           *core.Scope
	mainChartRef core.Ref
	c            *chart.Chart
	subChart     *chart.Chart
	syncGroup    *chart.SyncGroup
	o            hostOptions
	meta         chart.Series
	drawingPath  string

	curBars     []chart.Bar
	compareBars []chart.Bar
	head, end   int
	epoch       uint64
	saved       chart.OverlayDocument
	savedOK     bool
	stopReplay  func() bool
	lastSize    core.Size
	exportBusy  bool

	status         *core.Signal[string]
	hoverHint      *core.Signal[string]
	skinSig        *core.Signal[skinID]
	inspectorOpen  *core.Signal[bool]
	priceStyleSig  *core.Signal[chart.PriceStyle]
	scaleModeSig   *core.Signal[chart.ScaleMode]
	tooltipModeSig *core.Signal[chart.TooltipMode]
	magnetModeSig  *core.Signal[chart.MagnetMode]
	maximizedSig   *core.Signal[chart.PaneID]
	compareOn      *core.Signal[bool]
	maVisible      *core.Signal[bool]
	vwapVisible    *core.Signal[bool]
	maPresetExt    *core.Signal[bool]
	sarEnabled     *core.Signal[bool]
	volEnhanced    *core.Signal[bool]
	markersEnabled *core.Signal[bool]
	extraInd       *core.Signal[string]
	replaying      *core.Signal[bool]
	timeframeSig   *core.Signal[string]
	latestQuote    *core.Signal[quoteSnap]
	loadedCount    *core.Signal[int]
	totalCount     *core.Signal[int]
	winSize        *core.Signal[core.Size]
	splitEnabled   *core.Signal[bool]
	syncTimeRange  *core.Signal[bool]
	splitVisible   *core.Memo[bool]
	layoutMemo     *core.Memo[layoutState]
}

type layoutState struct {
	id    skinID
	skin  skinSpec
	frame layoutRects
}

func configureChartCommon(c *chart.Chart) {
	c.SetRightOffsetBars(8)
	c.SetCursorAxisBadgesVisible(true)
	c.SetLastPriceLineVisible(true)
	c.SetPaneLegendsVisible(true)
}

func parsePriceStyle(raw string) (chart.PriceStyle, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "candle", "candles":
		return chart.PriceCandles, true
	case "hollow":
		return chart.PriceHollow, true
	case "ohlc":
		return chart.PriceOHLC, true
	case "line":
		return chart.PriceLine, true
	case "area":
		return chart.PriceArea, true
	default:
		return "", false
	}
}

type mid7Kernel struct{}

func (mid7Kernel) ComputeRange(_ *time.Location, src chart.ComputeBarView, _ []chart.ComputeSeriesView, out chart.ComputeOutputWriter, from, to int, _ bool) {
	for i := from; i < to; i++ {
		if i < 6 {
			out.Set(i, 0, math.NaN())
			continue
		}
		b0 := src.Bar(i - 6)
		hi, lo := b0.High, b0.Low
		for j := i - 5; j <= i; j++ {
			b := src.Bar(j)
			hi = max(hi, b.High)
			lo = min(lo, b.Low)
		}
		out.Set(i, 0, (hi+lo)*0.5)
	}
}

func (k mid7Kernel) UpdateTail(tz *time.Location, src chart.ComputeBarView, inputs []chart.ComputeSeriesView, out chart.ComputeOutputWriter, _ bool) {
	n := src.Len()
	if n == 0 {
		return
	}
	k.ComputeRange(tz, src, inputs, out, n-1, n, false)
}

func makeWorkstation(cx *core.Scope, bars []chart.Bar, meta chart.Series, drawingPath string, o hostOptions) core.Node {
	_, node := newWorkstation(cx, bars, meta, drawingPath, o)
	return node
}

func newWorkstation(cx *core.Scope, bars []chart.Bar, meta chart.Series, drawingPath string, o hostOptions) (*workstationApp, core.Node) {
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
	configureChartCommon(c)
	mustSetup(c.RegisterOverlay(riskRewardBoxSpec{}))
	if o.style != "" {
		_ = c.SetPriceStyle(o.style)
	}

	syncGroup := o.syncGroup
	if syncGroup == nil {
		syncGroup = chart.NewSyncGroup(chart.SyncOptions{Crosshair: true, TimeRange: false})
	}
	_ = syncGroup.Add(c)

	a := &workstationApp{
		cx:             cx,
		c:              c,
		syncGroup:      syncGroup,
		o:              o,
		meta:           meta,
		drawingPath:    drawingPath,
		lastSize:       core.Size{Width: defaultWindowW, Height: defaultWindowH},
		status:         core.NewSignal(cx, "就绪"),
		hoverHint:      core.NewSignal(cx, ""),
		skinSig:        core.NewSignal(cx, initialSkin),
		inspectorOpen:  core.NewSignal(cx, true),
		priceStyleSig:  core.NewSignal(cx, c.PriceStyle()),
		scaleModeSig:   core.NewSignal(cx, chart.ScaleLinear),
		tooltipModeSig: core.NewSignal(cx, c.TooltipMode()),
		magnetModeSig:  core.NewSignal(cx, c.MagnetMode()),
		maximizedSig:   core.NewSignal(cx, c.MaximizedPane()),
		compareOn:      core.NewSignal(cx, false),
		maVisible:      core.NewSignal(cx, c.DefaultAveragesVisible()),
		vwapVisible:    core.NewSignal(cx, c.AveragePriceLineVisible()),
		maPresetExt:    core.NewSignal(cx, false),
		sarEnabled:     core.NewSignal(cx, false),
		volEnhanced:    core.NewSignal(cx, false),
		markersEnabled: core.NewSignal(cx, false),
		extraInd:       core.NewSignal(cx, o.indicator),
		replaying:      core.NewSignal(cx, false),
		timeframeSig:   core.NewSignal(cx, meta.Interval),
		latestQuote:    core.NewSignal(cx, quoteSnap{}),
		winSize:        core.NewSignal(cx, core.Size{Width: defaultWindowW, Height: defaultWindowH}),
		splitEnabled:   core.NewSignal(cx, false),
		syncTimeRange:  core.NewSignal(cx, false),
	}
	a.splitVisible = core.NewMemo(cx, func() bool {
		return !a.o.externalData && a.o.feed == nil && a.splitEnabled.Get() && float64(a.winSize.Get().Width) >= 760
	})
	a.layoutMemo = core.NewMemo(cx, func() layoutState {
		id := a.skinSig.Get()
		sz := a.winSize.Get()
		return layoutState{
			id:    id,
			skin:  lookupSkin(id),
			frame: computeLayout(id, float64(sz.Width), float64(sz.Height), a.inspectorOpen.Get()),
		}
	})

	mustSetup(c.AddPane(chart.PaneOptions{ID: "macd", Label: "MACD 12 / 26 / 9"}))
	mustSetup(c.AddIndicator("macd-default", "MACD", "macd"))
	mustSetup(c.AddPane(chart.PaneOptions{ID: "trend", Label: "自定义指标 · 7周期高低中轨", Weight: .8}))
	mustSetup(c.RegisterIndicator("MID7", chart.ComputeNodeSpec{
		ID:       "MID7",
		Label:    "7周期高低中轨",
		Lookback: 7,
		Outputs:  []chart.ComputePlotSpec{{Name: "MID7", Kind: chart.PlotLine, Color: core.RGBA(0xe5a451, 1)}},
		Factory:  func() chart.ComputeKernel { return mid7Kernel{} },
	}))
	mustSetup(c.AddIndicator("midpoint-host", "MID7", "trend"))
	maExtDef, maExtErr := chart.NewMA(5, 10, 20, 60, 120)
	mustSetup(maExtErr)
	mustSetup(c.RegisterIndicator("MA-EXT", maExtDef))

	a.curBars = bars
	a.compareBars = buildCompareBars(a.curBars)
	a.head, a.end = len(a.curBars)/4, max(1, len(a.curBars)*4/5)
	a.end = min(a.end, len(a.curBars))
	if o.indicator != "" {
		mustSetup(c.AddPane(chart.PaneOptions{ID: "extra", Label: "附图指标"}))
		mustSetup(c.AddIndicator("extra", o.indicator, "extra"))
	}
	if o.feed != nil {
		a.head, a.end = 0, len(a.curBars)
	}
	initialSlice := a.curBars[a.head:a.end]
	epoch, err := c.SetSeries(meta, initialSlice)
	if err != nil {
		return nil, core.Text{Content: "无法加载行情数据: " + err.Error()}
	}
	a.epoch = epoch
	a.syncLatestFromSlice(initialSlice)
	a.loadedCount = core.NewSignal(cx, len(initialSlice))
	a.totalCount = core.NewSignal(cx, len(a.curBars))

	if o.feed != nil {
		ctx := cx.Context()
		barCount := len(initialSlice)
		go streamBars(ctx, o.feed, cx.Post, func(b chart.Bar) error {
			if err := c.UpdateSeries(a.epoch, b); err != nil {
				return err
			}
			previous := a.latestQuote.Get()
			if !previous.valid || b.Timestamp > previous.bar.Timestamp {
				barCount++
			}
			if n := len(a.curBars); n > 0 && a.curBars[n-1].Timestamp == b.Timestamp {
				a.curBars[n-1] = b
			} else {
				a.curBars = append(a.curBars, b)
			}
			a.end = len(a.curBars)
			a.pushQuote(b)
			if a.compareOn.Get() {
				a.refreshCompareSeries()
			}
			return nil
		}, func(n int, last int64, err error) {
			if err != nil {
				a.notify("", err)
				return
			}
			cx.Batch(func() {
				a.loadedCount.Set(barCount)
				a.totalCount.Set(barCount)
				a.status.Set(fmt.Sprintf("已接收实时流 %d 条 · 最新时间戳 %d", n, last))
			})
		})
	}

	if drawingPath != "" {
		doc, err := readDrawings(drawingPath)
		if err == nil {
			if err = a.restoreStartupDrawings(doc); err == nil {
				a.saved, a.savedOK = doc, true
			}
		}
		if err != nil && !os.IsNotExist(err) {
			a.notify("", err)
		}
	}

	if o.feed == nil {
		trigger := 30
		if o.externalData {
			trigger = 0
		} // CSV browsing stays manual.
		c.SetHistoryHandler(trigger, a.historyProvider)
	}

	a.bindChartShortcuts()
	return a, a.rootView()
}
