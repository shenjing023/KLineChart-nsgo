package main

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

func (a *workstationApp) notify(message string, err error) {
	if err != nil {
		a.status.Set("错误: " + err.Error())
		return
	}
	a.status.Set(message)
}

func mustSetup(err error) {
	if err != nil {
		panic(err)
	}
}

func (a *workstationApp) syncLatestFromSlice(sl []chart.Bar) {
	if len(sl) == 0 {
		a.latestQuote.Set(quoteSnap{})
		return
	}
	q := quoteSnap{bar: sl[len(sl)-1], valid: true}
	if len(sl) > 1 {
		q.prevClose = sl[len(sl)-2].Close
		q.hasPrev = true
	}
	a.latestQuote.Set(q)
}

func (a *workstationApp) pushQuote(b chart.Bar) {
	cur := a.latestQuote.Get()
	if !cur.valid {
		a.latestQuote.Set(quoteSnap{bar: b, valid: true})
		return
	}
	if b.Timestamp == cur.bar.Timestamp {
		cur.bar = b
		a.latestQuote.Set(cur)
		return
	}
	a.latestQuote.Set(quoteSnap{bar: b, prevClose: cur.bar.Close, hasPrev: true, valid: true})
}

func (a *workstationApp) stopActiveReplay() {
	if a.stopReplay != nil {
		a.stopReplay()
		a.stopReplay = nil
		a.replaying.Set(false)
	}
}

func (a *workstationApp) historyProvider(req chart.HistoryRequest) {
	if a.c.Generation() != a.epoch || a.head >= a.end || a.curBars[a.head].Timestamp != req.Before {
		_ = a.c.FailHistory(req.RequestID)
		return
	}
	if a.head == 0 {
		if err := a.c.ApplyHistoryPage(req.RequestID, nil, false); err != nil {
			a.notify("", err)
		} else {
			a.status.Set("没有更早的历史数据")
		}
		return
	}
	next := max(0, a.head-48)
	if err := a.c.ApplyHistoryPage(req.RequestID, a.curBars[next:a.head], next > 0); err != nil {
		a.notify("", err)
		return
	}
	a.head = next
	a.loadedCount.Set(a.end - a.head)
	if a.compareOn.Get() {
		a.refreshCompareSeries()
	}
	a.status.Set("已加载历史数据")
}

func (a *workstationApp) load() {
	if a.head == 0 {
		a.status.Set("没有更早的历史数据")
		return
	}
	a.c.RequestHistory()
}

func (a *workstationApp) update() {
	if a.end >= len(a.curBars) {
		a.status.Set("回放已完成")
		return
	}
	nextBar := a.curBars[a.end]
	if err := a.c.UpdateSeries(a.epoch, nextBar); err != nil {
		a.notify("", err)
		return
	}
	a.pushQuote(nextBar)
	a.end++
	a.loadedCount.Set(a.end - a.head)
	if a.compareOn.Get() {
		a.refreshCompareSeries()
	}
	a.status.Set("已接收新 K 线")
}

func (a *workstationApp) replay() {
	if a.end >= len(a.curBars) {
		a.stopReplay = nil
		a.replaying.Set(false)
		a.status.Set("回放已完成")
		return
	}
	a.update()
	a.stopReplay = a.cx.AfterFunc(100*time.Millisecond, a.replay)
}

func (a *workstationApp) toggleReplay() {
	if a.stopReplay != nil {
		a.stopActiveReplay()
		a.status.Set("回放已暂停")
		return
	}
	a.replaying.Set(true)
	a.stopReplay = a.cx.AfterFunc(100*time.Millisecond, a.replay)
}

func (a *workstationApp) zoomBy(ratio float64) {
	r := a.c.VisibleRange()
	span := max(10, r.To-r.From)
	nextSpan := max(10, min(500, int(math.Round(float64(span)*ratio))))
	if nextSpan == span {
		if ratio < 1 {
			nextSpan = max(10, span-4)
		} else {
			nextSpan = min(500, span+4)
		}
	}
	if a.c.FollowingLatest() {
		// The toolbar expresses zoom in real bars; ZoomAt uses slots.
		nextSpan += int(math.Ceil(a.c.RightOffsetBars()))
	}
	a.c.ZoomAt(nextSpan, 1)
}

func (a *workstationApp) switchTimeframe(tf string) {
	if a.o.externalData || a.o.feed != nil || a.timeframeSig.Get() == tf {
		return
	}
	a.stopActiveReplay()
	nextBars := demoBarsFor(tf)
	nextHead, nextEnd := len(nextBars)/4, max(1, len(nextBars)*4/5)
	nextEnd = min(nextEnd, len(nextBars))
	nextMeta := chart.Series{Symbol: a.meta.Symbol, Interval: tf}
	newEpoch, err := a.c.SetSeries(nextMeta, nextBars[nextHead:nextEnd])
	if err != nil {
		a.notify("", err)
		return
	}
	a.cx.Batch(func() {
		a.curBars = nextBars
		a.compareBars = buildCompareBars(nextBars)
		a.head, a.end = nextHead, nextEnd
		a.epoch = newEpoch
		a.meta = nextMeta
		a.markersEnabled.Set(false)
		a.timeframeSig.Set(tf)
		if a.compareOn.Get() {
			a.refreshCompareSeries()
		}
		a.syncLatestFromSlice(a.curBars[a.head:a.end])
		a.loadedCount.Set(a.end - a.head)
		a.totalCount.Set(len(a.curBars))
		a.status.Set("周期: " + intervalLabel(tf))
	})
}

// preserveDrawingSpace is conservative when the public drawing history can
// reference a coordinate space no longer present in the live document.
// A display toggle must never prune user history or interrupt a draft by
// implicitly deleting its pane/axis. No extra public API is needed.
func (a *workstationApp) preserveDrawingSpace(pane chart.PaneID, axis chart.AxisID) bool {
	if a.c.CanUndo() || a.c.CanRedo() || a.c.ActiveTool() != chart.ToolIdle {
		return true
	}
	references := func(doc chart.OverlayDocument) bool {
		for _, ov := range doc.Overlays {
			ovAxis := ov.Axis
			if ovAxis == "" {
				ovAxis = chart.DefaultAxis
			}
			if ov.Pane == pane && (axis == "" || ovAxis == axis) {
				return true
			}
		}
		return false
	}
	return references(a.c.SnapshotOverlays()) || (a.savedOK && references(a.saved))
}

func (a *workstationApp) setExtraIndicator(next string) {
	cur := a.extraInd.Get()
	if cur == next {
		return
	}
	if cur != "" && !a.c.RemoveIndicator("extra") {
		a.notify("", fmt.Errorf("无法关闭附图指标: %w", chart.ErrIndicator))
		return
	}
	if next != "" {
		present := false
		for _, p := range a.c.Panes() {
			if p.ID == "extra" {
				present = true
			}
		}
		if !present {
			if e := a.c.AddPane(chart.PaneOptions{ID: "extra", Label: "附图指标"}); e != nil {
				a.notify("", e)
				return
			}
		}
		if e := a.c.AddIndicator("extra", next, "extra"); e != nil {
			a.notify("", e)
			return
		}
		// Reopening a previously disabled indicator restores its retained pane.
		if cur == "" && a.c.PaneCollapsed("extra") {
			_ = a.c.SetPaneCollapsed("extra", false)
		}
	} else {
		if a.preserveDrawingSpace("extra", "") {
			// Hiding the indicator is not an explicit RemovePane: retain all
			// overlays and history and restore this space on the next enable.
			if a.c.MaximizedPane() == "extra" {
				_ = a.c.SetMaximizedPane("")
				a.maximizedSig.Set("")
			}
			_ = a.c.SetPaneCollapsed("extra", true)
		} else {
			_ = a.c.RemovePane("extra")
			a.maximizedSig.Set(a.c.MaximizedPane())
		}
	}
	a.extraInd.Set(next)
	if next == "" {
		a.status.Set("已关闭附图指标")
	} else {
		a.status.Set("附图指标: " + next)
	}
}

func (a *workstationApp) cycleIndicator() {
	cur := a.extraInd.Get()
	idx := max(0, slices.Index(extraIndicators[:], cur))
	next := extraIndicators[(idx+1)%len(extraIndicators)]
	a.setExtraIndicator(next)
}

func (a *workstationApp) setPriceStyle(next chart.PriceStyle) {
	if err := a.c.SetPriceStyle(next); err != nil {
		a.notify("", err)
		return
	}
	a.priceStyleSig.Set(next)
	a.status.Set("主图形态: " + styleNameZH(next))
}

func (a *workstationApp) cyclePriceStyle() {
	m := map[chart.PriceStyle]chart.PriceStyle{
		chart.PriceCandles: chart.PriceHollow,
		chart.PriceHollow:  chart.PriceOHLC,
		chart.PriceOHLC:    chart.PriceLine,
		chart.PriceLine:    chart.PriceArea,
		chart.PriceArea:    chart.PriceCandles,
	}
	a.setPriceStyle(m[a.c.PriceStyle()])
}

func (a *workstationApp) setScaleMode(next chart.ScaleMode) {
	if err := a.c.SetAxisMode(chart.PricePane, chart.DefaultAxis, next); err != nil {
		a.notify("", err)
		return
	}
	a.scaleModeSig.Set(next)
	a.status.Set("价格坐标: " + scaleNameZH(next))
}

func (a *workstationApp) cycleScaleMode() {
	m := map[chart.ScaleMode]chart.ScaleMode{
		chart.ScaleLinear:  chart.ScaleLog,
		chart.ScaleLog:     chart.ScalePercent,
		chart.ScalePercent: chart.ScaleLinear,
	}
	a.setScaleMode(m[a.scaleModeSig.Get()])
}

func (a *workstationApp) toggleFitAll() {
	next := !a.c.FitAll()
	a.c.SetFitAll(next)
	if next {
		a.status.Set("已开启全景总览 [FitAll]")
	} else {
		a.status.Set("已退出全景总览")
	}
}

func comparisonAxisOptions() chart.AxisOptions {
	return chart.AxisOptions{ID: "left", Side: chart.AxisLeft, Mode: chart.ScaleLinear, Precision: 0}
}

func (a *workstationApp) refreshCompareSeries() {
	a.c.RemoveCompareSeries("ws-hs300")
	if !a.compareOn.Get() {
		// Axis deletion deliberately prunes drawings and undo/redo. Disabling
		// the comparison only removes its series; preserve a referenced axis
		// and its scale settings rather than silently discarding user data.
		if !a.preserveDrawingSpace(chart.PricePane, "left") {
			_ = a.c.RemoveAxis(chart.PricePane, "left")
		}
		return
	}
	_ = a.c.AddAxis(chart.PricePane, comparisonAxisOptions())
	col := lookupSkin(a.skinSig.Get()).accent
	if len(a.compareBars) != len(a.curBars) {
		a.compareBars = buildCompareBars(a.curBars)
	}
	_ = a.c.AddCompareSeries(
		"ws-hs300",
		chart.PricePane,
		"left",
		chart.AlignExact,
		col,
		"沪深300",
		a.compareBars[a.head:a.end],
	)
}

func (a *workstationApp) toggleCompare() {
	next := !a.compareOn.Get()
	a.compareOn.Set(next)
	a.refreshCompareSeries()
	if next {
		a.status.Set("已开启左轴对比 (沪深300)")
	} else {
		a.status.Set("已关闭左轴对比")
	}
}

func (a *workstationApp) toggleMA() {
	next := !a.c.DefaultAveragesVisible()
	a.cx.Batch(func() {
		a.c.SetDefaultAveragesVisible(next)
		a.maVisible.Set(next)
		if next {
			a.status.Set("已显示均线")
		} else {
			a.status.Set("已隐藏均线")
		}
	})
}

func (a *workstationApp) toggleVWAP() {
	next := !a.c.AveragePriceLineVisible()
	a.cx.Batch(func() {
		a.c.SetAveragePriceLineVisible(next)
		a.vwapVisible.Set(next)
		if next {
			a.status.Set("已开启分时均价线")
		} else {
			a.status.Set("已关闭分时均价线")
		}
	})
}

func (a *workstationApp) toggleBoxZoom() {
	a.focusMainChart()
	if a.c.ActiveTool() == chart.ToolBoxZoom {
		a.c.SetTool(chart.ToolIdle, "")
		a.status.Set("已取消框选放大")
		return
	}
	a.c.SetTool(chart.ToolBoxZoom, "")
	a.status.Set("拖拽框选区间放大 [Esc 取消]")
}

func (a *workstationApp) toggleMaximizePrice() {
	if a.c.MaximizedPane() != "" {
		if err := a.c.SetMaximizedPane(""); err != nil {
			a.notify("", err)
			return
		}
		a.maximizedSig.Set("")
		a.status.Set("已恢复多窗格")
		return
	}
	if err := a.c.SetMaximizedPane(chart.PricePane); err != nil {
		a.notify("", err)
		return
	}
	a.maximizedSig.Set(chart.PricePane)
	a.status.Set("主图已最大化")
}

func (a *workstationApp) resetYScales() {
	for _, p := range a.c.Panes() {
		_ = a.c.SetAxisManualScale(p.ID, chart.DefaultAxis, nil)
		if p.ID == chart.PricePane {
			// A comparison axis can remain as an independent drawing space
			// even if its comparison series is currently disabled.
			_ = a.c.SetAxisManualScale(p.ID, "left", nil)
		}
	}
	a.status.Set("已重置全部 Y 轴缩放")
}

func (a *workstationApp) toggleMAPreset() {
	next := !a.maPresetExt.Get()
	a.cx.Batch(func() {
		if next {
			a.c.SetDefaultAveragesVisible(false)
			a.maVisible.Set(false)
			if err := a.c.AddIndicator("ma-ext", "MA-EXT", chart.PricePane); err != nil {
				a.notify("", err)
				return
			}
			a.maPresetExt.Set(true)
			a.status.Set("均线预设: MA5/10/20/60/120")
		} else {
			a.c.RemoveIndicator("ma-ext")
			a.c.SetDefaultAveragesVisible(true)
			a.maVisible.Set(true)
			a.maPresetExt.Set(false)
			a.status.Set("均线预设: MA5/10/20")
		}
	})
}

func (a *workstationApp) toggleSAR() {
	next := !a.sarEnabled.Get()
	a.cx.Batch(func() {
		if next {
			if err := a.c.AddIndicator("sar-overlay", "SAR", chart.PricePane); err != nil {
				a.notify("", err)
				return
			}
			a.sarEnabled.Set(true)
			a.status.Set("已叠加 SAR 抛物转向")
		} else {
			a.c.RemoveIndicator("sar-overlay")
			a.sarEnabled.Set(false)
			a.status.Set("已关闭 SAR 抛物转向")
		}
	})
}

func (a *workstationApp) toggleVolEnhance() {
	next := !a.volEnhanced.Get()
	a.cx.Batch(func() {
		if next {
			if err := a.c.AddIndicator("vol-ma", "VOL-MA", chart.VolumePane); err != nil {
				a.notify("", err)
				return
			}
			a.c.SetVolumeStyle(func(b chart.Bar, idx int) chart.VolumeStyle {
				if idx > 0 && a.head+idx < len(a.curBars) && b.Volume >= 1.8*a.curBars[a.head+idx-1].Volume {
					return chart.VolumeStyle{Color: core.RGBA(0xf59e0b, 0.9), Custom: true}
				}
				if b.Close > b.Open {
					return chart.VolumeStyle{Hollow: true}
				}
				return chart.VolumeStyle{}
			})
			a.volEnhanced.Set(true)
			a.status.Set("已开启均量线与倍量/空心阳量")
		} else {
			a.c.RemoveIndicator("vol-ma")
			a.c.SetVolumeStyle(nil)
			a.volEnhanced.Set(false)
			a.status.Set("已关闭均量增强")
		}
	})
}

func (a *workstationApp) toggleMarkers() {
	next := !a.markersEnabled.Get()
	a.cx.Batch(func() {
		if next {
			a.c.SetMarkers(buildDemoMarkers(a.curBars[a.head:a.end]))
			a.markersEnabled.Set(true)
			a.status.Set("已开启九转与信号标记")
		} else {
			a.c.SetMarkers(nil)
			a.markersEnabled.Set(false)
			a.status.Set("已清除信号标记")
		}
	})
}

func (a *workstationApp) isToolActive(kind string) bool {
	return a.c.ActiveTool() == chart.ToolDrawing && a.c.ActiveDrawingKind() == kind
}

func (a *workstationApp) armDrawing(kind string, msg string) {
	a.focusMainChart()
	if a.isToolActive(kind) {
		a.c.SetTool(chart.ToolIdle, "")
		a.status.Set("已取消画线")
		return
	}
	a.c.SetTool(chart.ToolDrawing, kind)
	a.status.Set(msg)
}

func (a *workstationApp) deleteDrawing() {
	id := a.c.SelectedOverlay()
	if id == "" {
		return
	}
	for _, ov := range a.c.SnapshotOverlays().Overlays {
		if ov.ID == id && ov.Locked {
			a.status.Set("画线已锁定，无法删除")
			return
		}
	}
	if a.c.RemoveOverlay(id) {
		a.status.Set("已删除画线")
	}
}

func (a *workstationApp) clearAllDrawings() {
	doc := a.c.SnapshotOverlays()
	if len(doc.Overlays) == 0 {
		return
	}
	a.c.ClearOverlays()
	a.status.Set("已清空全部画线")
}

func (a *workstationApp) saveDrawings() {
	doc := a.c.SnapshotOverlays()
	if a.drawingPath != "" {
		if err := writeDrawings(a.drawingPath, doc); err != nil {
			a.notify("", err)
			return
		}
	}
	a.saved, a.savedOK = doc, true
	a.notify("画线已保存", nil)
}

func (a *workstationApp) restoreDrawings() {
	if !a.savedOK {
		a.status.Set("暂无已保存画线")
		return
	}
	a.notify("画线已恢复", a.c.RestoreOverlays(a.saved))
}

func (a *workstationApp) toggleMeasure() {
	a.focusMainChart()
	if a.c.ActiveTool() == chart.ToolMeasure {
		a.c.CancelMeasure()
		a.c.SetTool(chart.ToolIdle, "")
		a.status.Set("已退出波段测距")
		return
	}
	a.c.SetTool(chart.ToolMeasure, "")
	a.status.Set("波段测距：点击或拖动测量涨跌幅与区间")
}

func (a *workstationApp) cycleMagnet() {
	next := chart.MagnetWeak
	switch a.c.MagnetMode() {
	case chart.MagnetWeak:
		next = chart.MagnetStrong
	case chart.MagnetStrong:
		next = chart.MagnetOff
	case chart.MagnetOff:
	default:
	}
	a.c.SetMagnetMode(next)
	a.magnetModeSig.Set(next)
	a.status.Set("磁铁吸附: " + magnetLabelZH(next))
}

func (a *workstationApp) undoDrawing() {
	if a.c.Undo() {
		a.status.Set("已撤销画线")
	}
}

func (a *workstationApp) redoDrawing() {
	if a.c.Redo() {
		a.status.Set("已重做画线")
	}
}

func (a *workstationApp) cycleDrawingColor(d chart.Overlay) {
	var st chart.OverlayStyle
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
	d.Style = &st
	if err := a.c.UpdateOverlay(d); err == nil {
		a.status.Set("已切换画线颜色")
	}
}

func (a *workstationApp) toggleDrawingDash(d chart.Overlay) {
	var st chart.OverlayStyle
	if d.Style != nil {
		st = *d.Style
	}
	st.Dashed = !st.Dashed
	d.Style = &st
	if err := a.c.UpdateOverlay(d); err == nil {
		if st.Dashed {
			a.status.Set("已切换为虚线")
		} else {
			a.status.Set("已切换为实线")
		}
	}
}

func (a *workstationApp) toggleDrawingLocked(d chart.Overlay) {
	d.Locked = !d.Locked
	if err := a.c.UpdateOverlay(d); err == nil {
		if d.Locked {
			a.status.Set("已锁定画线")
		} else {
			a.status.Set("已解锁画线")
		}
	}
}

func (a *workstationApp) toggleDrawingHidden(d chart.Overlay) {
	d.Hidden = !d.Hidden
	if err := a.c.UpdateOverlay(d); err == nil {
		if d.Hidden {
			a.status.Set("已隐藏画线")
		} else {
			a.status.Set("已显示画线")
		}
	}
}

func (a *workstationApp) syncChartHeight(id skinID, sz core.Size, open bool) {
	f := computeLayout(id, float64(sz.Width), float64(sz.Height), open)
	a.c.SetHeight(f.chart.h)
	if a.subChart != nil {
		a.subChart.SetHeight(f.chart.h)
	}
}

func (a *workstationApp) applySkin(next skinID) {
	s := lookupSkin(next)
	a.cx.Batch(func() {
		a.skinSig.Set(next)
		a.c.SetTheme(s.theme)
		if a.subChart != nil {
			a.subChart.SetTheme(s.theme)
		}
		if a.compareOn.Get() {
			a.refreshCompareSeries()
		}
		a.syncChartHeight(next, a.winSize.Get(), a.inspectorOpen.Get())
		a.status.Set("皮肤: " + s.name)
	})
}

func (a *workstationApp) cycleTooltipMode() {
	var next chart.TooltipMode
	switch a.c.TooltipMode() {
	case chart.TooltipFloating:
		next = chart.TooltipFixed
	case chart.TooltipFixed:
		next = chart.TooltipNone
	default:
		next = chart.TooltipFloating
	}
	if err := a.c.SetTooltipMode(next); err != nil {
		a.notify("", err)
		return
	}
	a.tooltipModeSig.Set(next)
	if a.subChart != nil {
		_ = a.subChart.SetTooltipMode(next)
	}
	a.status.Set("信息框: " + tooltipModeNameZH(next))
}

func (a *workstationApp) toggleSplit() {
	if a.o.externalData || a.o.feed != nil {
		return
	}
	next := !a.splitEnabled.Get()
	a.splitEnabled.Set(next)
	if next {
		if float64(a.winSize.Get().Width) < 760 {
			a.status.Set("窗口宽度不足 760pt，已自动隐藏副图")
		} else {
			a.status.Set("已开启分屏联动 (主图 + 1时副图)")
		}
	} else {
		a.status.Set("已关闭分屏联动")
	}
}

func (a *workstationApp) toggleSyncTime() {
	next := !a.syncTimeRange.Get()
	a.syncTimeRange.Set(next)
	a.syncGroup.SetSyncTimeRange(next)
	if next {
		a.status.Set("已开启多图时间联动")
	} else {
		a.status.Set("已关闭多图时间联动")
	}
}

func (a *workstationApp) exportPNG() {
	if a.exportBusy {
		a.status.Set("PNG 正在导出")
		return
	}

	dir := strings.TrimSpace(a.o.exportDir)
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
	sym := a.meta.Symbol
	if sym == "" {
		sym = demoDataID.Symbol
	}
	iv := a.timeframeSig.Get()
	if iv == "" {
		iv = a.meta.Interval
	}
	if iv == "" {
		iv = "1d"
	}
	stem := fmt.Sprintf("%s-%s-%s", clean(sym), clean(iv), time.Now().Format("20060102-150405"))
	encode, err := a.c.PreparePNG(chart.ExportOptions{PixelRatio: 1.5})
	if err != nil {
		a.notify("", err)
		return
	}
	a.exportBusy = true
	a.status.Set("PNG 正在导出")
	// Only immutable data and the encoder are used off-thread. Post is the
	// documented thread-safe engine entry; it drops callbacks after disposal.
	// An already started file export may finish after the window is closed.
	cx := a.cx
	go func() {
		err := os.MkdirAll(dir, 0o755)
		var name string
		if err == nil {
			name, err = writePNGExclusive(dir, stem, encode)
		}
		cx.Post(func() {
			a.exportBusy = false
			a.notify("已导出: "+name, err)
		})
	}()

}

// writePNGExclusive creates an exclusive, uniquely named file in dir. On
// failure only that invocation's file is removed, even if Close fails.
func writePNGExclusive(dir, stem string, encode func(io.Writer) error) (string, error) {
	f, err := os.CreateTemp(dir, stem+"-*.png")
	if err != nil {
		return "", err
	}
	path := f.Name()
	encodeErr := encode(f)
	closeErr := f.Close()
	if encodeErr == nil {
		encodeErr = closeErr
	}
	if encodeErr != nil {
		_ = os.Remove(path)
		return "", encodeErr
	}
	return filepath.Base(path), nil

}

func (a *workstationApp) toggleInspector() {
	next := !a.inspectorOpen.Get()
	a.cx.Batch(func() {
		a.inspectorOpen.Set(next)
		a.syncChartHeight(a.skinSig.Get(), a.winSize.Get(), next)
	})
}

func (a *workstationApp) feedDisabled(id string) func() bool {
	if a.o.feed != nil && (id == "replay" || id == "live" || id == "history") {
		return func() bool { return true }
	}
	return nil
}
