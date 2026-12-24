// Command workstation is the native Chinese four-skin desktop demo for KLineChart-nsgo,
// built strictly on the public klinechart package API.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

func main() {
	skinFlag := flag.String("skin", "obsidian", "Workstation skin: obsidian, paper, studio, terminal")
	flag.Parse()
	nsgo.Run(func(cx *core.Scope) core.Node {
		return buildWorkstation(cx, *skinFlag).view()
	}, nsgo.WindowSize(1280, 760))
}

// Root builds the default obsidian workstation view.
func Root(cx *core.Scope) core.Node {
	return buildWorkstation(cx, "obsidian").view()
}

type workstationApp struct {
	cx          *core.Scope
	loc         *time.Location
	chart       *klinechart.Chart
	splitChart  *klinechart.Chart
	chartH      float64
	syncGroup   *klinechart.SyncGroup
	skin        *core.Signal[workstationSkin]
	symIdx      *core.Signal[int]
	ivIdx       *core.Signal[int]
	priceStyle  *core.Signal[klinechart.PriceStyle]
	fitAll      *core.Signal[bool]
	compareOn   *core.Signal[bool]
	splitOn     *core.Signal[bool]
	bollOn      *core.Signal[bool]
	macdOn      *core.Signal[bool]
	vwapOn      *core.Signal[bool]
	statusText  *core.Signal[string]
	allBars     []klinechart.Bar
	loadedStart int
	loadedEnd   int
	compareBars []klinechart.Bar
}

func buildWorkstation(cx *core.Scope, initialSkin string) *workstationApp {
	loc := shanghaiTZ()
	sk := skinByID(initialSkin)

	c := klinechart.New(cx, klinechart.Options{
		Height: 610,
		TestID: "workstation-chart",
		Theme:  &sk.ChartTheme,
	})
	c.SetTimezone(loc)
	c.SetRightOffsetBars(10)
	c.SetLastPriceLineVisible(true)
	c.SetPaneLegendsVisible(true)
	c.SetCursorAxisBadgesVisible(true)
	_ = c.SetTooltipMode(klinechart.TooltipFixed)
	_ = c.RegisterOverlay(riskRewardBoxSpec{})

	sg := klinechart.NewSyncGroup(klinechart.SyncOptions{Crosshair: true, TimeRange: true})
	_ = sg.Add(c)

	app := &workstationApp{
		cx:         cx,
		loc:        loc,
		chart:      c,
		chartH:     610,
		syncGroup:  sg,
		skin:       core.NewSignal(cx, sk),
		symIdx:     core.NewSignal(cx, 0),
		ivIdx:      core.NewSignal(cx, 0),
		priceStyle: core.NewSignal(cx, klinechart.PriceCandles),
		fitAll:     core.NewSignal(cx, false),
		compareOn:  core.NewSignal(cx, true),
		splitOn:    core.NewSignal(cx, false),
		bollOn:     core.NewSignal(cx, true),
		macdOn:     core.NewSignal(cx, true),
		vwapOn:     core.NewSignal(cx, false),
		statusText: core.NewSignal(cx, "就绪 · 双轴对比与盈亏比插件已启用"),
	}
	app.loadSeries(0, 0)
	return app
}

func (a *workstationApp) loadSeries(symIdx, ivIdx int) {
	sym := workstationSymbols[symIdx]
	iv := workstationIntervals[ivIdx]
	a.allBars = generateWorkstationBars(sym, iv, 320, a.loc)
	a.compareBars = generateCompareIndex(a.allBars)
	a.loadedStart = 80
	a.loadedEnd = 280

	slice := a.allBars[a.loadedStart:a.loadedEnd]
	_, _ = a.chart.SetSeries(klinechart.Series{Symbol: sym.Code, Interval: iv.Code}, slice)
	a.syncIndicators()
	a.syncCompare()
	a.seedDefaultOverlays(slice)
	a.fitAll.Set(false)
	a.symIdx.Set(symIdx)
	a.ivIdx.Set(ivIdx)
	a.statusText.Set(fmt.Sprintf("%s %s · %s · 已载入 %d 根", sym.Code, sym.Name, iv.Label, len(slice)))
}

func (a *workstationApp) syncIndicators() {
	if a.bollOn.Get() {
		_ = a.chart.AddIndicator("ws-boll", "BOLL", klinechart.PricePane)
	} else {
		a.chart.RemoveIndicator("ws-boll")
	}
	if a.macdOn.Get() {
		_ = a.chart.AddPane(klinechart.PaneOptions{ID: "macd", Label: "MACD (12,26,9)", Weight: 1.0})
		_ = a.chart.AddIndicator("ws-macd", "MACD", "macd")
	} else {
		a.chart.RemoveIndicator("ws-macd")
		_ = a.chart.RemovePane("macd")
	}
	a.chart.SetAveragePriceLineVisible(a.vwapOn.Get())
}

func (a *workstationApp) syncCompare() {
	a.chart.RemoveCompareSeries("ws-hs300")
	if a.compareOn.Get() {
		_ = a.chart.AddAxis(klinechart.PricePane, klinechart.AxisOptions{
			ID:        "left",
			Side:      klinechart.AxisLeft,
			Mode:      klinechart.ScaleLinear,
			Precision: 0,
		})
		_ = a.chart.AddCompareSeries(
			"ws-hs300",
			klinechart.PricePane,
			"left",
			klinechart.AlignExact,
			a.skin.Get().CompareCol,
			"沪深300",
			a.compareBars[a.loadedStart:a.loadedEnd],
		)
	} else {
		_ = a.chart.RemoveAxis(klinechart.PricePane, "left")
	}
}

func (a *workstationApp) seedDefaultOverlays(slice []klinechart.Bar) {
	if len(slice) < 40 {
		return
	}
	b0 := slice[len(slice)-36]
	b1 := slice[len(slice)-14]
	lo := min(b0.Low, b1.Low)
	hi := max(b0.High, b1.High)
	_ = a.chart.AddOverlay(klinechart.Overlay{
		ID:   "ws-rr-sample",
		Kind: kindRiskRewardBox,
		Pane: klinechart.PricePane,
		Points: []klinechart.Anchor{
			{Timestamp: b0.Timestamp, Value: lo},
			{Timestamp: b1.Timestamp, Value: hi + (hi-lo)*0.35},
		},
		Props: json.RawMessage(`{"stopRatio":0.32}`),
	})
	_ = a.chart.AddOverlay(klinechart.Overlay{
		ID:     "ws-support",
		Kind:   klinechart.OverlayHorizontalLine,
		Pane:   klinechart.PricePane,
		Points: []klinechart.Anchor{{Timestamp: b0.Timestamp, Value: lo}},
		Style:  &klinechart.OverlayStyle{Dashed: true, LineWidth: 1.2},
	})
}

func (a *workstationApp) setSkin(id string) {
	sk := skinByID(id)
	a.skin.Set(sk)
	a.chart.SetTheme(sk.ChartTheme)
	if a.splitChart != nil {
		a.splitChart.SetTheme(sk.ChartTheme)
	}
	if a.compareOn.Get() {
		a.syncCompare()
	}
	a.statusText.Set("皮肤已切换：" + sk.Name)
}

func (a *workstationApp) toggleCompare() {
	a.compareOn.Set(!a.compareOn.Get())
	a.syncCompare()
}

func (a *workstationApp) toggleFitAll() {
	next := !a.fitAll.Get()
	a.fitAll.Set(next)
	a.chart.SetFitAll(next)
}

func (a *workstationApp) toggleBOLL() {
	a.bollOn.Set(!a.bollOn.Get())
	a.syncIndicators()
}

func (a *workstationApp) toggleMACD() {
	a.macdOn.Set(!a.macdOn.Get())
	a.syncIndicators()
}

func (a *workstationApp) toggleVWAP() {
	a.vwapOn.Set(!a.vwapOn.Get())
	a.syncIndicators()
}

func (a *workstationApp) loadOlder() {
	if a.loadedStart <= 0 {
		a.statusText.Set("无更多历史数据")
		return
	}
	nextStart := max(0, a.loadedStart-40)
	if err := a.chart.PrependHistory(a.allBars[nextStart:a.loadedStart]); err != nil {
		a.statusText.Set("前插失败：" + err.Error())
		return
	}
	a.loadedStart = nextStart
	if a.compareOn.Get() {
		a.syncCompare()
	}
	a.statusText.Set(fmt.Sprintf("已前插历史 · 当前 %d 根", a.chart.Len()))
}

func (a *workstationApp) stepLiveBar() {
	if a.loadedEnd >= len(a.allBars) {
		a.statusText.Set("模拟行情已到末尾")
		return
	}
	bar := a.allBars[a.loadedEnd]
	if err := a.chart.UpdateBar(bar); err != nil {
		a.statusText.Set("更新失败：" + err.Error())
		return
	}
	a.loadedEnd++
	a.statusText.Set(fmt.Sprintf("实时更新 · 最新收盘 %.2f", bar.Close))
}

func (a *workstationApp) exportPNG() {
	enc, err := a.chart.PreparePNG(klinechart.ExportOptions{Width: 1280, Height: 720, PixelRatio: 1.5})
	if err != nil {
		a.statusText.Set("导出失败：" + err.Error())
		return
	}
	go func() {
		var buf bytes.Buffer
		encErr := enc(&buf)
		outPath := filepath.Join(os.TempDir(), fmt.Sprintf("klinechart-export-%d.png", time.Now().Unix()))
		if encErr == nil {
			encErr = os.WriteFile(outPath, buf.Bytes(), 0644)
		}
		a.cx.Post(func() {
			if encErr != nil {
				a.statusText.Set("导出失败：" + encErr.Error())
			} else {
				a.statusText.Set("已导出 PNG：" + outPath)
			}
		})
	}()
}

func (a *workstationApp) chip(testID, label string, active func() bool, onPress func()) core.Node {
	return core.View{
		TestID: testID,
		OnPress: func(core.PressEvent) {
			onPress()
		},
		StyleFunc: func() core.Style {
			sk := a.skin.Get()
			bg := sk.ControlBG
			if active != nil && active() {
				bg = sk.ActiveBG
			}
			return core.Style{
				Background:   bg,
				BorderColor:  sk.Border,
				BorderWidth:  1,
				CornerRadius: 4,
				Padding:      core.Edges{Top: 4, Bottom: 4, Left: 8, Right: 8},
			}
		},
		Children: []core.Node{
			core.Text{
				Content: label,
				StyleFunc: func() core.Style {
					sk := a.skin.Get()
					col := sk.Text
					if active != nil && active() {
						col = rgb(0xffffff)
					}
					return core.Style{FontSize: 12, FontWeight: 500, Color: col}
				},
			},
		},
	}
}

func (a *workstationApp) view() core.Node {
	return core.View{
		TestID: "workstation-root",
		StyleFunc: func() core.Style {
			return core.Style{
				Width:      core.Pct(100),
				Height:     core.Pct(100),
				Background: a.skin.Get().WindowBG,
				Padding:    core.All(8),
				Gap:        6,
			}
		},
		Children: []core.Node{
			// Top primary bar: symbol, interval, styles, dual-Y, FitAll, skins, export.
			core.View{
				TestID: "ws-topbar",
				StyleFunc: func() core.Style {
					sk := a.skin.Get()
					return core.Style{
						Width:        core.Pct(100),
						Direction:    core.Row,
						Wrap:         core.Wrap,
						AlignItems:   core.AlignCenter,
						Gap:          6,
						Padding:      core.Edges{Top: 6, Bottom: 6, Left: 10, Right: 10},
						Background:   sk.SurfaceBG,
						BorderColor:  sk.Border,
						BorderWidth:  1,
						CornerRadius: 6,
					}
				},
				Children: []core.Node{
					a.chip("sym-0", "茅台", func() bool { return a.symIdx.Get() == 0 }, func() { a.loadSeries(0, a.ivIdx.Get()) }),
					a.chip("sym-1", "五粮液", func() bool { return a.symIdx.Get() == 1 }, func() { a.loadSeries(1, a.ivIdx.Get()) }),
					a.chip("sym-2", "宁德", func() bool { return a.symIdx.Get() == 2 }, func() { a.loadSeries(2, a.ivIdx.Get()) }),
					a.chip("iv-0", "日线", func() bool { return a.ivIdx.Get() == 0 }, func() { a.loadSeries(a.symIdx.Get(), 0) }),
					a.chip("iv-1", "60分", func() bool { return a.ivIdx.Get() == 1 }, func() { a.loadSeries(a.symIdx.Get(), 1) }),
					a.chip("style-candles", "蜡烛", func() bool { return a.priceStyle.Get() == klinechart.PriceCandles }, func() {
						a.priceStyle.Set(klinechart.PriceCandles)
						_ = a.chart.SetPriceStyle(klinechart.PriceCandles)
					}),
					a.chip("style-area", "面积", func() bool { return a.priceStyle.Get() == klinechart.PriceArea }, func() {
						a.priceStyle.Set(klinechart.PriceArea)
						_ = a.chart.SetPriceStyle(klinechart.PriceArea)
					}),
					a.chip("toggle-fitall", "全景", func() bool { return a.fitAll.Get() }, a.toggleFitAll),
					a.chip("toggle-compare", "左轴对比", func() bool { return a.compareOn.Get() }, a.toggleCompare),
					a.chip("toggle-boll", "BOLL", func() bool { return a.bollOn.Get() }, a.toggleBOLL),
					a.chip("toggle-macd", "MACD", func() bool { return a.macdOn.Get() }, a.toggleMACD),
					a.chip("toggle-vwap", "VWAP", func() bool { return a.vwapOn.Get() }, a.toggleVWAP),
					a.chip("toggle-split", "分屏联动", func() bool { return a.splitOn.Get() }, func() { a.splitOn.Set(!a.splitOn.Get()) }),
					a.chip("act-older", "前插", nil, a.loadOlder),
					a.chip("act-live", "新K线", nil, a.stepLiveBar),
					a.chip("act-png", "导出PNG", nil, a.exportPNG),
					a.chip("skin-obsidian", "曜石", func() bool { return a.skin.Get().ID == "obsidian" }, func() { a.setSkin("obsidian") }),
					a.chip("skin-paper", "宣纸", func() bool { return a.skin.Get().ID == "paper" }, func() { a.setSkin("paper") }),
					a.chip("skin-studio", "暗灰", func() bool { return a.skin.Get().ID == "studio" }, func() { a.setSkin("studio") }),
					a.chip("skin-terminal", "终端", func() bool { return a.skin.Get().ID == "terminal" }, func() { a.setSkin("terminal") }),
				},
			},

			// Low-frequency drawing toolbar: subscribes ONLY to toolRev & overlayMetaRev.
			core.View{
				TestID: "ws-drawbar",
				StyleFunc: func() core.Style {
					sk := a.skin.Get()
					return core.Style{
						Width:        core.Pct(100),
						Direction:    core.Row,
						AlignItems:   core.AlignCenter,
						Gap:          6,
						Padding:      core.Edges{Top: 5, Bottom: 5, Left: 10, Right: 10},
						Background:   sk.SurfaceBG,
						BorderColor:  sk.Border,
						BorderWidth:  1,
						CornerRadius: 6,
					}
				},
				Children: []core.Node{
					a.chip("tool-idle", "浏览", func() bool { return a.chart.ActiveTool() == klinechart.ToolIdle }, func() { a.chart.SetTool(klinechart.ToolIdle, "") }),
					a.chip("tool-trend", "趋势线", func() bool { return a.chart.ActiveDrawingKind() == klinechart.OverlayTrendLine }, func() { a.chart.SetTool(klinechart.ToolDrawing, klinechart.OverlayTrendLine) }),
					a.chip("tool-hline", "水平线", func() bool { return a.chart.ActiveDrawingKind() == klinechart.OverlayHorizontalLine }, func() { a.chart.SetTool(klinechart.ToolDrawing, klinechart.OverlayHorizontalLine) }),
					a.chip("tool-rr", "盈亏比框", func() bool { return a.chart.ActiveDrawingKind() == kindRiskRewardBox }, func() { a.chart.SetTool(klinechart.ToolDrawing, kindRiskRewardBox) }),
					a.chip("tool-measure", "测距", func() bool { return a.chart.ActiveTool() == klinechart.ToolMeasure }, func() { a.chart.SetTool(klinechart.ToolMeasure, "") }),
					a.chip("tool-boxzoom", "框选放大", func() bool { return a.chart.ActiveTool() == klinechart.ToolBoxZoom }, func() { a.chart.SetTool(klinechart.ToolBoxZoom, "") }),
					a.chip("act-undo", "撤销", func() bool { return a.chart.CanUndo() }, func() { a.chart.Undo() }),
					a.chip("act-redo", "重做", func() bool { return a.chart.CanRedo() }, func() { a.chart.Redo() }),
					core.Text{
						TestID: "ws-status",
						ContentFunc: func() string {
							sel := a.chart.SelectedOverlay()
							if sel != "" {
								return a.statusText.Get() + " · 选中:" + sel
							}
							return a.statusText.Get()
						},
						StyleFunc: func() core.Style {
							return core.Style{FontSize: 12, Color: a.skin.Get().Muted}
						},
					},
				},
			},

			// Main chart area (with optional synced split-screen sub-chart wrapped in core.Untracked).
			core.View{
				Style: core.Style{
					Width:     core.Pct(100),
					FlexGrow:  1,
					Direction: core.Row,
					Gap:       6,
				},
				OnLayout: func(b core.Bounds) {
					h := float64(b.Size.Height)
					if h >= 140 {
						a.chartH = h
						a.chart.SetHeight(h)
						if a.splitChart != nil {
							a.splitChart.SetHeight(h)
						}
					}
				},
				Children: []core.Node{
					core.View{
						Style:    core.Style{FlexGrow: 1, Height: core.Pct(100)},
						Children: []core.Node{a.chart.View()},
					},
					core.Dynamic(func(sc *core.Scope) core.Node {
						if !a.splitOn.Get() {
							return nil
						}
						return core.Untracked(sc, func() core.Node {
							sk := a.skin.Get()
							sec := klinechart.New(sc, klinechart.Options{
								Height: core.Points(max(140.0, a.chartH)),
								TestID: "workstation-split-chart",
								Theme:  &sk.ChartTheme,
							})
							a.splitChart = sec
							sc.Cleanup(func() {
								if a.splitChart == sec {
									a.splitChart = nil
								}
							})
							sec.SetTimezone(a.loc)
							sec.SetPaneLegendsVisible(true)
							sec.SetCursorAxisBadgesVisible(true)
							_ = sec.SetTooltipMode(klinechart.TooltipFixed)
							sym := workstationSymbols[a.symIdx.Get()]
							subBars := generateWorkstationBars(sym, workstationIntervals[1], 240, a.loc)
							_, _ = sec.SetSeries(klinechart.Series{Symbol: sym.Code, Interval: "60m"}, subBars)
							_ = a.syncGroup.Add(sec)
							return core.View{
								Style:    core.Style{FlexGrow: 1, Height: core.Pct(100)},
								Children: []core.Node{sec.View()},
							}
						})
					}),
				},
			},
		},
	}
}
