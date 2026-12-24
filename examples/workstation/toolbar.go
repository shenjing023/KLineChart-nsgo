package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

const skinTrackW = 196.0

func (a *workstationApp) actionBtn(sc *core.Scope, s skinSpec, v btnVariant, id, label string, w float64, click func()) core.Node {
	return flatButton(sc, btnOpts{
		id: id, label: label, w: w, h: 26, variant: v,
		disabled: a.feedDisabled(id), onClick: click, skin: s,
	})
}

func (a *workstationApp) skinSwitcher(sc *core.Scope, s skinSpec, active skinID) core.Node {
	items := make([]core.Node, 0, len(skinOrder)+1)
	for _, id := range skinOrder {
		spec := lookupSkin(id)
		target := id
		items = append(items, flatButton(sc, btnOpts{
			id: "skin-" + string(id), label: spec.shortName, w: 40, h: 24,
			variant: btnSegment, active: func() bool { return target == active },
			onClick: func() { a.applySkin(target) }, skin: s,
		}))
	}
	items = append(items, flatButton(sc, btnOpts{
		id: "theme", label: "↻", w: 24, h: 24, variant: btnSegment,
		onClick: func() { a.applySkin(nextSkin(a.skinSig.Get())) }, skin: s,
	}))
	return segmentedTrack(s, skinTrackW, 28, items)
}

func (a *workstationApp) timeframeBar(sc *core.Scope, s skinSpec, compact bool) core.Node {
	if a.o.externalData || a.o.feed != nil {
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
			active:  func() bool { return a.timeframeSig.Get() == tSpec.id },
			onClick: func() { a.switchTimeframe(tSpec.id) },
			skin:    s,
		}))
	}
	return segmentedTrack(s, totalW, 28, items)
}

func (a *workstationApp) navGroup(sc *core.Scope, s skinSpec, v btnVariant) []core.Node {
	return []core.Node{
		a.actionBtn(sc, s, v, "older", "左移", 36, func() { a.c.PanBars(-36) }),
		a.actionBtn(sc, s, v, "history", "前插", 36, a.load),
		a.actionBtn(sc, s, v, "live", "新K", 34, a.update),
		flatButton(sc, btnOpts{
			id: "replay", w: 42, h: 26, variant: v, skin: s,
			disabled: a.feedDisabled("replay"),
			active:   func() bool { return a.replaying.Get() },
			labelFunc: func() string {
				if a.replaying.Get() {
					return "暂停"
				}
				return "回放"
			},
			onClick: a.toggleReplay,
		}),
		a.actionBtn(sc, s, v, "latest", "最新", 36, a.c.ScrollToLatest),
		a.actionBtn(sc, s, v, "zoom-out", "−", 24, func() { a.zoomBy(1.33) }),
		a.actionBtn(sc, s, v, "zoom-in", "+", 24, func() { a.zoomBy(0.75) }),
	}
}

func (a *workstationApp) viewGroup(sc *core.Scope, s skinSpec, v btnVariant) []core.Node {
	return []core.Node{
		flatButton(sc, btnOpts{
			id: "indicator-select", w: 46, h: 26, variant: v, skin: s,
			active: func() bool { return a.extraInd.Get() != "" },
			labelFunc: func() string {
				if cur := a.extraInd.Get(); cur != "" {
					if cur == "RSI-WILDER" {
						return "RSI-W"
					}
					return cur
				}
				return "附图"
			},
			onClick: a.cycleIndicator,
		}),
		flatButton(sc, btnOpts{
			id: "style", w: 36, h: 26, variant: v, skin: s,
			labelFunc: func() string { return styleNameZH(a.priceStyleSig.Get()) },
			onClick:   a.cyclePriceStyle,
		}),
		flatButton(sc, btnOpts{
			id: "scale-mode", w: 34, h: 26, variant: v, skin: s,
			active:    func() bool { return a.scaleModeSig.Get() != chart.ScaleLinear },
			labelFunc: func() string { return scaleNameZH(a.scaleModeSig.Get()) },
			onClick:   a.cycleScaleMode,
		}),
		flatButton(sc, btnOpts{
			id: "fit-all", label: "全景", w: 34, h: 26, variant: v, skin: s,
			active:  func() bool { return a.c.FitAll() },
			onClick: a.toggleFitAll,
		}),
		flatButton(sc, btnOpts{
			id: "ma-toggle", label: "均线", w: 34, h: 26, variant: v, skin: s,
			active:  func() bool { return a.maVisible.Get() },
			onClick: a.toggleMA,
		}),
		flatButton(sc, btnOpts{
			id: "vwap-toggle", label: "均价", w: 34, h: 26, variant: v, skin: s,
			active:  func() bool { return a.vwapVisible.Get() },
			onClick: a.toggleVWAP,
		}),
		flatButton(sc, btnOpts{
			id: "box-zoom", label: "框选", w: 34, h: 26, variant: v, skin: s,
			active:  func() bool { return a.c.ActiveTool() == chart.ToolBoxZoom },
			onClick: a.toggleBoxZoom,
		}),
		flatButton(sc, btnOpts{
			id: "pane-max", w: 34, h: 26, variant: v, skin: s,
			active: func() bool { return a.maximizedSig.Get() != "" },
			labelFunc: func() string {
				if a.maximizedSig.Get() != "" {
					return "还原"
				}
				return "全屏"
			},
			onClick: a.toggleMaximizePrice,
		}),
		flatButton(sc, btnOpts{
			id: "reset-y", label: "重置Y", w: 40, h: 26, variant: v, skin: s,
			onClick: a.resetYScales,
		}),
	}
}

func (a *workstationApp) v04Group(sc *core.Scope, s skinSpec, v btnVariant) []core.Node {
	return []core.Node{
		flatButton(sc, btnOpts{
			id: "ma-preset", w: 54, h: 26, variant: v, skin: s,
			active: func() bool { return a.maPresetExt.Get() },
			labelFunc: func() string {
				if a.maPresetExt.Get() {
					return "5均线"
				}
				return "均线组"
			},
			onClick: a.toggleMAPreset,
		}),
		flatButton(sc, btnOpts{
			id: "sar-toggle", label: "SAR", w: 40, h: 26, variant: v, skin: s,
			active:  func() bool { return a.sarEnabled.Get() },
			onClick: a.toggleSAR,
		}),
		flatButton(sc, btnOpts{
			id: "vol-enhance", label: "均量", w: 40, h: 26, variant: v, skin: s,
			active:  func() bool { return a.volEnhanced.Get() },
			onClick: a.toggleVolEnhance,
		}),
		flatButton(sc, btnOpts{
			id: "markers-toggle", label: "标记", w: 40, h: 26, variant: v, skin: s,
			active:  func() bool { return a.markersEnabled.Get() },
			onClick: a.toggleMarkers,
		}),
	}
}

func (a *workstationApp) v05Group(sc *core.Scope, s skinSpec, v btnVariant) []core.Node {
	return []core.Node{
		flatButton(sc, btnOpts{
			id: "magnet", w: 50, h: 26, variant: v, skin: s,
			active:    func() bool { return a.magnetModeSig.Get() != chart.MagnetOff },
			labelFunc: func() string { return magnetLabelZH(a.magnetModeSig.Get()) },
			onClick:   a.cycleMagnet,
		}),
		flatButton(sc, btnOpts{
			id: "undo", label: "撤销", w: 38, h: 26, variant: v, skin: s,
			disabled: func() bool { return !a.c.CanUndo() },
			onClick:  a.undoDrawing,
		}),
		flatButton(sc, btnOpts{
			id: "redo", label: "重做", w: 38, h: 26, variant: v, skin: s,
			disabled: func() bool { return !a.c.CanRedo() },
			onClick:  a.redoDrawing,
		}),
	}
}

func (a *workstationApp) v06Group(sc *core.Scope, s skinSpec, v btnVariant) []core.Node {
	nodes := []core.Node{
		flatButton(sc, btnOpts{
			id: "tooltip-mode", w: 66, h: 26, variant: v, skin: s,
			active:    func() bool { return a.tooltipModeSig.Get() != chart.TooltipFloating },
			labelFunc: func() string { return tooltipModeLabelZH(a.tooltipModeSig.Get()) },
			onClick:   a.cycleTooltipMode,
		}),
		flatButton(sc, btnOpts{
			id: "compare-left", label: "左轴对比", w: 58, h: 26, variant: v, skin: s,
			active:  func() bool { return a.compareOn.Get() },
			onClick: a.toggleCompare,
		}),
	}
	if !a.o.externalData && a.o.feed == nil {
		nodes = append(nodes,
			flatButton(sc, btnOpts{
				id: "split-toggle", label: "分屏", w: 42, h: 26, variant: v, skin: s,
				active:  func() bool { return a.splitEnabled.Get() },
				onClick: a.toggleSplit,
			}),
			flatButton(sc, btnOpts{
				id: "sync-time", label: "时间联动", w: 60, h: 26, variant: v, skin: s,
				active:  func() bool { return a.syncTimeRange.Get() },
				onClick: a.toggleSyncTime,
			}),
		)
	}
	return nodes
}

func (a *workstationApp) persistGroup(sc *core.Scope, s skinSpec, v btnVariant) []core.Node {
	return []core.Node{
		a.actionBtn(sc, s, v, "save", "保存", 36, a.saveDrawings),
		a.actionBtn(sc, s, v, "restore", "恢复", 36, a.restoreDrawings),
	}
}

func (a *workstationApp) iconDrawGroup(sc *core.Scope, s skinSpec, size float64, rail bool) []core.Node {
	nodes := make([]core.Node, 0, len(drawingTools)+2)
	for _, td := range drawingTools {
		tdef := td
		nodes = append(nodes, flatButton(sc, btnOpts{
			id: tdef.id, icon: tdef.id, w: size, h: size, variant: btnGhost,
			railAccent: rail,
			active:     func() bool { return a.isToolActive(tdef.kind) },
			onHover: func(on bool) {
				if on {
					a.hoverHint.Set(tdef.hint)
				} else if a.hoverHint.Get() == tdef.hint {
					a.hoverHint.Set("")
				}
			},
			onClick: func() { a.armDrawing(tdef.kind, tdef.msg) },
			skin:    s,
		}))
	}
	const measureHint = "波段测距 [M] · 点击或拖动测量涨跌幅与区间"
	nodes = append(nodes, flatButton(sc, btnOpts{
		id: "measure", icon: "measure", w: size, h: size, variant: btnGhost,
		railAccent: rail,
		active:     func() bool { return a.c.ActiveTool() == chart.ToolMeasure },
		onHover: func(on bool) {
			if on {
				a.hoverHint.Set(measureHint)
			} else if a.hoverHint.Get() == measureHint {
				a.hoverHint.Set("")
			}
		},
		onClick: a.toggleMeasure, skin: s,
	}))
	const delHint = "删除选中画线 [Del]"
	nodes = append(nodes, flatButton(sc, btnOpts{
		id: "delete", icon: "delete", w: size, h: size, variant: btnGhost,
		onHover: func(on bool) {
			if on {
				a.hoverHint.Set(delHint)
			} else if a.hoverHint.Get() == delHint {
				a.hoverHint.Set("")
			}
		},
		onClick: a.deleteDrawing, skin: s,
	}))
	return nodes
}

func (a *workstationApp) termDrawGroup(sc *core.Scope, s skinSpec) []core.Node {
	nodes := make([]core.Node, 0, len(drawingTools)+2)
	for _, td := range drawingTools {
		tdef := td
		nodes = append(nodes, flatButton(sc, btnOpts{
			id: tdef.id, label: tdef.term, w: tdef.w, h: 24, variant: btnCard,
			active:  func() bool { return a.isToolActive(tdef.kind) },
			onClick: func() { a.armDrawing(tdef.kind, tdef.msg) },
			skin:    s,
		}))
	}
	nodes = append(nodes, flatButton(sc, btnOpts{
		id: "measure", label: "[M]测距", w: 54, h: 24, variant: btnCard,
		active:  func() bool { return a.c.ActiveTool() == chart.ToolMeasure },
		onClick: a.toggleMeasure, skin: s,
	}))
	nodes = append(nodes, flatButton(sc, btnOpts{
		id: "delete", label: "[Del]", w: 42, h: 24, variant: btnCard,
		onClick: a.deleteDrawing, skin: s,
	}))
	return nodes
}

func (a *workstationApp) stateText(s skinSpec) core.Node {
	return core.Text{
		TestID: "work-state",
		ContentFunc: func() string {
			r := a.c.VisibleRange()
			mode := "历史"
			if a.c.FollowingLatest() {
				mode = "最新"
			}
			return fmt.Sprintf("%s · 可见 [%d,%d) · %s", mode, r.From, r.To, a.status.Get())
		},
		Style: core.Style{FontSize: 11, Color: s.muted},
	}
}

func (a *workstationApp) selectionText(s skinSpec) core.Node {
	return core.Text{
		TestID: "work-selection",
		ContentFunc: func() string {
			return fmt.Sprintf("画线 %d · 已选 %s", len(a.c.SnapshotOverlays().Overlays), a.c.SelectedOverlay())
		},
		Style: core.Style{FontSize: 11, Color: s.muted},
	}
}

func (a *workstationApp) hintText(s skinSpec) core.Node {
	return core.Text{
		ContentFunc: func() string {
			if h := a.hoverHint.Get(); h != "" {
				return "· " + h
			}
			return ""
		},
		Style: core.Style{FontSize: 11, Color: s.accent},
	}
}
