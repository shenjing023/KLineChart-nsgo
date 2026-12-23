package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

func (a *workstationApp) handleKeyDown(e core.KeyEvent) bool {
	if e.Modifiers.Control || e.Modifiers.Platform || e.Modifiers.Alt {
		return false
	}
	switch e.Key {
	case "h", "H":
		a.armDrawing(chart.HorizontalLine, "点击 K 线绘制水平线")
		return true
	case "t", "T":
		a.armDrawing(chart.TrendLine, "在同窗格点击两点绘制趋势线")
		return true
	case "v", "V":
		a.armDrawing(chart.VerticalLine, "点击 K 线标记垂直时间线")
		return true
	case "r", "R":
		a.armDrawing(chart.Rectangle, "点击对角两点绘制矩形区域")
		return true
	case "f", "F":
		a.armDrawing(chart.FibonacciRetracement, "点击高低两点绘制斐波那契回撤")
		return true
	case "a", "A":
		a.armDrawing(chart.RayLine, "点击起点与方向绘制射线")
		return true
	case "l", "L":
		a.armDrawing(chart.StraightLine, "点击两点绘制无限延伸直线")
		return true
	case "c", "C":
		a.armDrawing(chart.ParallelChannel, "依次点击三点绘制平行通道")
		return true
	case "e", "E":
		a.armDrawing(chart.HorizontalRay, "点击起点绘制水平射线")
		return true
	case "n", "N":
		a.armDrawing(chart.TextAnnotation, "点击 K 线添加价格标注")
		return true
	case "m", "M":
		a.toggleMeasure()
		return true
	case "g", "G":
		a.cycleMagnet()
		return true
	case "i", "I":
		a.cycleTooltipMode()
		return true
	case " ", "Space":
		if a.o.feed == nil {
			a.toggleReplay()
			return true
		}
	case "1":
		a.applySkin(skinObsidian)
		return true
	case "2":
		a.applySkin(skinPaper)
		return true
	case "3":
		a.applySkin(skinStudio)
		return true
	case "4":
		a.applySkin(skinTerminal)
		return true
	case "+", "=":
		a.zoomBy(0.75)
		return true
	case "-", "_":
		a.zoomBy(1.33)
		return true
	}
	return false
}

func (a *workstationApp) handleLayout(b core.Bounds) {
	if b.Size.Width <= 0 || b.Size.Height <= 0 || b.Size == a.lastSize {
		return
	}
	prevW := a.lastSize.Width
	a.lastSize = b.Size
	a.cx.Batch(func() {
		a.winSize.Set(b.Size)
		a.syncChartHeight(a.skinSig.Get(), b.Size, a.inspectorOpen.Get())
		if a.splitEnabled.Get() && float64(b.Size.Width) < 760 && float64(prevW) >= 760 {
			a.status.Set("窗口宽度不足 760pt，已自动隐藏副图")
		}
	})
}

func (a *workstationApp) rootView() core.Node {
	children := append(a.chartStageNodes(),
		a.topBarNode(),
		a.leftRailNode(),
		a.inspectorPanelNode(),
		a.bottomBarNode(),
	)
	return core.View{
		TestID:    "work-root",
		Focusable: func() bool { return true },
		StyleFunc: func() core.Style {
			s := lookupSkin(a.skinSig.Get())
			return core.Style{
				Width:      core.Pct(100),
				Height:     core.Pct(100),
				Background: s.appBG,
				Overflow:   core.Hidden,
			}
		},
		OnKeyDown: a.handleKeyDown,
		OnLayout:  a.handleLayout,
		Children:  children,
	}
}

func (a *workstationApp) chartStageNodes() []core.Node {
	return []core.Node{
		// Main chart slot stays mounted across all skin switches.
		core.View{
			StyleFunc: func() core.Style {
				id := a.skinSig.Get()
				sz := a.winSize.Get()
				s := lookupSkin(id)
				f := computeLayout(id, float64(sz.Width), float64(sz.Height), a.inspectorOpen.Get())
				mainR, _, _ := splitRects(f.chart, a.splitVisible.Get())
				return rectStyle(mainR, s.theme.Background)
			},
			Children: []core.Node{a.c.View()},
		},
		// Vertical divider between split charts.
		core.View{
			PointerEvents: core.PointerEventsNone,
			StyleFunc: func() core.Style {
				id := a.skinSig.Get()
				sz := a.winSize.Get()
				s := lookupSkin(id)
				f := computeLayout(id, float64(sz.Width), float64(sz.Height), a.inspectorOpen.Get())
				_, _, divR := splitRects(f.chart, a.splitVisible.Get())
				return rectStyle(divR, s.border)
			},
		},
		// Secondary 1h chart mounted in an isolated Dynamic sub-scope for SyncGroup auto-detach.
		core.View{
			StyleFunc: func() core.Style {
				id := a.skinSig.Get()
				sz := a.winSize.Get()
				s := lookupSkin(id)
				f := computeLayout(id, float64(sz.Width), float64(sz.Height), a.inspectorOpen.Get())
				_, subR, _ := splitRects(f.chart, a.splitVisible.Get())
				return rectStyle(subR, s.theme.Background)
			},
			Children: []core.Node{core.Dynamic(func(sc *core.Scope) core.Node {
				if !a.splitVisible.Get() {
					return nil
				}
				return core.Untracked(sc, func() core.Node {
					skinNow := a.skinSig.GetUntracked()
					s := lookupSkin(skinNow)
					th := s.theme
					sz := a.winSize.GetUntracked()
					f := computeLayout(skinNow, float64(sz.Width), float64(sz.Height), a.inspectorOpen.GetUntracked())
					sub := chart.New(sc, chart.Options{
						Height: core.Points(f.chart.h),
						TestID: "work-sub-chart",
						Theme:  &th,
					})
					sub.SetRightOffsetBars(8)
					sub.SetCursorAxisBadgesVisible(true)
					sub.SetLastPriceLineVisible(true)
					sub.SetPaneLegendsVisible(true)
					_ = sub.SetTooltipMode(a.c.TooltipMode())
					subSym := a.meta.Symbol
					if subSym == "" {
						subSym = demoDataID.Symbol
					}
					_, _ = sub.SetSeries(chart.Series{Symbol: subSym, Interval: "1h"}, demoBarsFor("1h"))
					_ = a.syncGroup.Add(sub)
					a.subChart = sub
					sc.Cleanup(func() {
						if a.subChart == sub {
							a.subChart = nil
						}
					})
					return sub.View()
				})
			})},
		},
	}
}

func (a *workstationApp) topBarNode() core.Node {
	return core.View{
		StyleFunc: func() core.Style {
			id := a.skinSig.Get()
			sz := a.winSize.Get()
			s := lookupSkin(id)
			f := computeLayout(id, float64(sz.Width), float64(sz.Height), a.inspectorOpen.Get())
			return rectStyle(f.top, s.chromeBG)
		},
		Children: []core.Node{core.Dynamic(func(sc *core.Scope) core.Node {
			id := a.skinSig.Get()
			sz := a.winSize.Get()
			s := lookupSkin(id)
			f := computeLayout(id, float64(sz.Width), float64(sz.Height), a.inspectorOpen.Get())
			w := f.top.w

			var children []core.Node
			switch id {
			case skinPaper:
				tf := a.timeframeBar(sc, s, false)
				if f.narrow {
					row2 := []core.Node{}
					if tf != nil {
						row2 = append(row2, tf, toolbarSep(28, s.border))
					}
					row2 = append(row2, ohlcvCanvas(a.c, s, a.latestQuote, max(200, w-220), 28, false))
					children = append(children,
						core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(16), Top: core.Pt(8)},
							Children: []core.Node{symbolHeader(a.c, s, a.latestQuote, 224, 28)},
						},
						core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(16, w-skinTrackW-16))), Top: core.Pt(8)},
							Children: []core.Node{a.skinSwitcher(sc, s, id)},
						},
						core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(16), Top: core.Pt(44), Direction: core.Row, Gap: 4},
							Children: row2,
						},
					)
				} else {
					left := []core.Node{symbolHeader(a.c, s, a.latestQuote, 224, 28)}
					if tf != nil {
						left = append(left, toolbarSep(28, s.border), tf)
					}
					left = append(left, toolbarSep(28, s.border), ohlcvCanvas(a.c, s, a.latestQuote, 360, 28, false))
					children = append(children,
						core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(16), Top: core.Pt(10), Direction: core.Row, Gap: 4},
							Children: left,
						},
						core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(16, w-skinTrackW-16))), Top: core.Pt(10)},
							Children: []core.Node{a.skinSwitcher(sc, s, id)},
						},
					)
				}
			case skinStudio:
				panelBtn := flatButton(sc, btnOpts{
					id: "inspector-toggle", w: 50, h: 28, variant: btnCard, skin: s,
					active: func() bool { return a.inspectorOpen.Get() },
					labelFunc: func() string {
						if a.inspectorOpen.Get() {
							return "收起"
						}
						return "面板"
					},
					onClick: a.toggleInspector,
				})
				rightW := skinTrackW + 6 + 50
				tf := a.timeframeBar(sc, s, false)
				if f.narrow {
					row2 := []core.Node{}
					if tf != nil {
						row2 = append(row2, tf, toolbarSep(28, s.border))
					}
					row2 = append(row2, ohlcvCanvas(a.c, s, a.latestQuote, max(200, w-220), 28, false))
					children = append(children,
						core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(12), Top: core.Pt(8)},
							Children: []core.Node{symbolHeader(a.c, s, a.latestQuote, 220, 28)},
						},
						core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(12, w-rightW-12))), Top: core.Pt(8), Direction: core.Row, Gap: 6},
							Children: []core.Node{a.skinSwitcher(sc, s, id), panelBtn},
						},
						core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(12), Top: core.Pt(42), Direction: core.Row, Gap: 4},
							Children: row2,
						},
					)
				} else {
					left := []core.Node{symbolHeader(a.c, s, a.latestQuote, 220, 28)}
					if tf != nil {
						left = append(left, toolbarSep(28, s.border), tf)
					}
					left = append(left, toolbarSep(28, s.border), ohlcvCanvas(a.c, s, a.latestQuote, 350, 28, false))
					children = append(children,
						core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(12), Top: core.Pt(8), Direction: core.Row, Gap: 4},
							Children: left,
						},
						core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(12, w-rightW-12))), Top: core.Pt(8), Direction: core.Row, Gap: 6},
							Children: []core.Node{a.skinSwitcher(sc, s, id), panelBtn},
						},
					)
				}
			case skinTerminal:
				tf := a.timeframeBar(sc, s, false)
				row1Left := []core.Node{symbolHeader(a.c, s, a.latestQuote, 220, 28)}
				if tf != nil {
					row1Left = append(row1Left, toolbarSep(28, s.border), tf)
				}
				if !f.narrow {
					row1Left = append(row1Left, toolbarSep(28, s.border), ohlcvCanvas(a.c, s, a.latestQuote, 350, 28, false))
				}
				row2 := make([]core.Node, 0, 32)
				row2 = append(row2, a.navGroup(sc, s, btnCard)...)
				row2 = append(row2, toolbarSep(26, s.border))
				row2 = append(row2, a.termDrawGroup(sc, s)...)
				row2 = append(row2, toolbarSep(26, s.border))
				row2 = append(row2, a.v05Group(sc, s, btnCard)...)
				row2 = append(row2, toolbarSep(26, s.border))
				row2 = append(row2, a.viewGroup(sc, s, btnCard)...)
				row2 = append(row2, toolbarSep(26, s.border))
				row2 = append(row2, a.v04Group(sc, s, btnCard)...)
				row2 = append(row2, toolbarSep(26, s.border))
				row2 = append(row2, a.v06Group(sc, s, btnCard)...)
				row2 = append(row2, toolbarSep(26, s.border))
				row2 = append(row2, a.persistGroup(sc, s, btnCard)...)
				row2 = append(row2, a.actionBtn(sc, s, btnCard, "export-png", "截图", 38, a.exportPNG))
				children = append(children,
					core.View{
						Style:    core.Style{Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(4), Direction: core.Row, Gap: 4},
						Children: row1Left,
					},
					core.View{
						Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(10, w-skinTrackW-10))), Top: core.Pt(4)},
						Children: []core.Node{a.skinSwitcher(sc, s, id)},
					},
					dividerH(s.subtleBorder, 35, w),
					core.View{
						Style:    core.Style{Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(41), Width: core.Pt(core.Points(w - 20)), Direction: core.Row, Gap: 3, Wrap: core.Wrap},
						Children: row2,
					},
				)
			default: // skinObsidian
				tf := a.timeframeBar(sc, s, true)
				actions := make([]core.Node, 0, 20)
				if tf != nil {
					actions = append(actions, tf, toolbarSep(26, s.border))
				}
				actions = append(actions, a.navGroup(sc, s, btnGhost)...)
				actions = append(actions, toolbarSep(26, s.border))
				actions = append(actions, a.viewGroup(sc, s, btnGhost)...)
				actions = append(actions, toolbarSep(26, s.border))
				actions = append(actions, a.persistGroup(sc, s, btnGhost)...)
				if f.narrow {
					children = append(children,
						core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(8)},
							Children: []core.Node{symbolHeader(a.c, s, a.latestQuote, 224, 28)},
						},
						core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(10, w-skinTrackW-10))), Top: core.Pt(8)},
							Children: []core.Node{a.skinSwitcher(sc, s, id)},
						},
						core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(44), Width: core.Pt(core.Points(w - 20)), Direction: core.Row, Gap: 3, Wrap: core.Wrap},
							Children: actions,
						},
					)
				} else {
					left := append([]core.Node{
						symbolHeader(a.c, s, a.latestQuote, 212, 28),
						toolbarSep(28, s.border),
					}, actions...)
					children = append(children,
						core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(8), Direction: core.Row, Gap: 3},
							Children: left,
						},
						core.View{
							Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(10, w-skinTrackW-10))), Top: core.Pt(8)},
							Children: []core.Node{a.skinSwitcher(sc, s, id)},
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
	}
}

func (a *workstationApp) leftRailNode() core.Node {
	return core.View{
		StyleFunc: func() core.Style {
			id := a.skinSig.Get()
			sz := a.winSize.Get()
			s := lookupSkin(id)
			f := computeLayout(id, float64(sz.Width), float64(sz.Height), a.inspectorOpen.Get())
			return rectStyle(f.left, s.chromeBG)
		},
		Children: []core.Node{core.Dynamic(func(sc *core.Scope) core.Node {
			id := a.skinSig.Get()
			sz := a.winSize.Get()
			f := computeLayout(id, float64(sz.Width), float64(sz.Height), a.inspectorOpen.Get())
			if f.left.w <= 0 {
				return nil
			}
			s := lookupSkin(id)
			items := a.iconDrawGroup(sc, s, 32, true)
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
	}
}

func (a *workstationApp) inspectorPanelNode() core.Node {
	return core.View{
		StyleFunc: func() core.Style {
			id := a.skinSig.Get()
			sz := a.winSize.Get()
			s := lookupSkin(id)
			f := computeLayout(id, float64(sz.Width), float64(sz.Height), a.inspectorOpen.Get())
			return rectStyle(f.right, s.chromeBG)
		},
		Children: []core.Node{core.Dynamic(func(sc *core.Scope) core.Node {
			id := a.skinSig.Get()
			sz := a.winSize.Get()
			f := computeLayout(id, float64(sz.Width), float64(sz.Height), a.inspectorOpen.Get())
			if !f.showInspector {
				return nil
			}
			s := lookupSkin(id)

			// Card 1: Playback & progress
			summary := quoteSummaryCard(s, a.latestQuote, func() (int, int) {
				return a.loadedCount.Get(), a.totalCount.Get()
			})
			playbackRow := core.View{Style: core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap}, Children: a.navGroup(sc, s, btnCard)}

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
					active:  func() bool { return a.c.PriceStyle() == item.style },
					onClick: func() { a.setPriceStyle(item.style) },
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
					active:  func() bool { return a.c.PriceScaleMode() == item.mode },
					onClick: func() { a.setScaleMode(item.mode) },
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
					active:  func() bool { return a.extraInd.Get() == tid },
					onClick: func() { a.setExtraIndicator(tid) },
				}))
			}
			quickViewRow := core.View{
				Style:    core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap},
				Children: a.viewGroup(sc, s, btnCard),
			}
			v04Row := core.View{
				Style:    core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap},
				Children: a.v04Group(sc, s, btnCard),
			}
			v06Row := core.View{
				Style:    core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap},
				Children: a.v06Group(sc, s, btnCard),
			}
			indRow := core.View{
				Style:    core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap},
				Children: indGrid,
			}

			// Card 3: Drawings management
			v05Row := core.View{
				Style:    core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap},
				Children: a.v05Group(sc, s, btnCard),
			}
			persistRow := core.View{
				Style: core.Style{Direction: core.Row, Gap: 4, Wrap: core.Wrap},
				Children: append(a.persistGroup(sc, s, btnCard),
					a.actionBtn(sc, s, btnCard, "clear-drawings", "清空", 44, a.clearAllDrawings),
					a.actionBtn(sc, s, btnCard, "export-png", "截图", 44, a.exportPNG),
				),
			}
			drawingList := core.Dynamic(func(dsc *core.Scope) core.Node {
				doc := a.c.SnapshotDrawings()
				sel := a.c.SelectedDrawing()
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
									if a.c.SetDrawingLocked(did, !locked) {
										if !locked {
											a.status.Set("已锁定画线")
										} else {
											a.status.Set("已解锁画线")
										}
									}
								},
							}),
							flatButton(dsc, btnOpts{
								id: "hide-" + did, label: "隐", w: 22, h: 22, variant: btnGhost, skin: s,
								active: func() bool { return hidden },
								onClick: func() {
									if a.c.SetDrawingHidden(did, !hidden) {
										if !hidden {
											a.status.Set("已隐藏画线")
										} else {
											a.status.Set("已显示画线")
										}
									}
								},
							}),
							flatButton(dsc, btnOpts{
								id: "color-" + did, label: "色", w: 22, h: 22, variant: btnGhost, skin: s,
								active:  func() bool { return hasColor },
								onClick: func() { a.cycleDrawingColor(d) },
							}),
							flatButton(dsc, btnOpts{
								id: "dash-" + did, label: "虚", w: 22, h: 22, variant: btnGhost, skin: s,
								active:  func() bool { return dashed },
								onClick: func() { a.toggleDrawingDash(d) },
							}),
							flatButton(dsc, btnOpts{
								id: "rm-" + did, label: "×", w: 22, h: 22, variant: btnGhost, skin: s,
								disabled: func() bool { return locked },
								onClick: func() {
									if a.c.RemoveDrawing(did) {
										a.status.Set("已删除画线")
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
	}
}

func (a *workstationApp) bottomBarNode() core.Node {
	return core.View{
		StyleFunc: func() core.Style {
			id := a.skinSig.Get()
			sz := a.winSize.Get()
			s := lookupSkin(id)
			f := computeLayout(id, float64(sz.Width), float64(sz.Height), a.inspectorOpen.Get())
			bg := s.chromeBG
			if f.showBottomDock {
				bg = s.appBG
			}
			return rectStyle(f.bottom, bg)
		},
		Children: []core.Node{core.Dynamic(func(sc *core.Scope) core.Node {
			id := a.skinSig.Get()
			sz := a.winSize.Get()
			s := lookupSkin(id)
			f := computeLayout(id, float64(sz.Width), float64(sz.Height), a.inspectorOpen.Get())
			w := f.bottom.w

			var children []core.Node
			statusY := 7.0

			if f.showBottomDock {
				controls := make([]core.Node, 0, 26)
				controls = append(controls, a.navGroup(sc, s, btnGhost)...)
				controls = append(controls, toolbarSep(26, s.border))
				if id == skinPaper {
					controls = append(controls, a.iconDrawGroup(sc, s, 26, false)...)
					controls = append(controls, toolbarSep(26, s.border))
				}
				controls = append(controls, a.viewGroup(sc, s, btnGhost)...)
				controls = append(controls, toolbarSep(26, s.border))
				controls = append(controls, a.persistGroup(sc, s, btnGhost)...)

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
				Children: []core.Node{a.stateText(s), a.selectionText(s), a.hintText(s)},
			})

			// Right-aligned live info in status strip.
			if !f.narrow {
				switch id {
				case skinObsidian:
					children = append(children, core.View{
						Style:    core.Style{Position: core.Absolute, Left: core.Pt(core.Points(max(12, w-390-12))), Top: core.Pt(0)},
						Children: []core.Node{ohlcvCanvas(a.c, s, a.latestQuote, 390, f.bottom.h, true)},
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
				case skinStudio:
					// Studio 的行情读数位于右侧检视面板。
				}
			}

			children = append(children, dividerH(s.border, 0, w))
			return core.View{
				Style:    core.Style{Width: core.Pct(100), Height: core.Pct(100)},
				Children: children,
			}
		})},
	}
}
