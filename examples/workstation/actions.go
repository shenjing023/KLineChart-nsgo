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
	if req.Generation != a.epoch || a.head >= a.end || a.curBars[a.head].Timestamp != req.EarliestTime {
		a.c.FailHistory(req.RequestID)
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
		a.head, a.end = nextHead, nextEnd
		a.epoch = newEpoch
		a.meta = nextMeta
		a.activeTool.Set("")
		a.markersEnabled.Set(false)
		a.timeframeSig.Set(tf)
		a.syncLatestFromSlice(a.curBars[a.head:a.end])
		a.loadedCount.Set(a.end - a.head)
		a.totalCount.Set(len(a.curBars))
		a.status.Set("周期: " + intervalLabel(tf))
	})
}

func (a *workstationApp) setExtraIndicator(next string) {
	cur := a.extraInd.Get()
	if cur == next {
		return
	}
	if cur != "" {
		a.c.RemoveIndicator("extra")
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
	} else {
		_ = a.c.RemovePane("extra")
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
	a.notify("主图形态: "+styleNameZH(next), a.c.SetPriceStyle(next))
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

func (a *workstationApp) setScaleMode(next chart.PriceScaleMode) {
	a.notify("价格坐标: "+scaleNameZH(next), a.c.SetPriceScaleMode(next))
}

func (a *workstationApp) cycleScaleMode() {
	m := map[chart.PriceScaleMode]chart.PriceScaleMode{
		chart.ScaleLinear:  chart.ScaleLog,
		chart.ScaleLog:     chart.ScalePercent,
		chart.ScalePercent: chart.ScaleLinear,
	}
	a.setScaleMode(m[a.c.PriceScaleMode()])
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
	if a.c.BoxZoomActive() {
		a.c.CancelBoxZoom()
		a.status.Set("已取消框选放大")
		return
	}
	a.activeTool.Set("")
	a.c.BeginBoxZoom()
	a.status.Set("拖拽框选区间放大 [Esc 取消]")
}

func (a *workstationApp) toggleMaximizePrice() {
	if a.c.MaximizedPane() != "" {
		a.notify("已恢复多窗格", a.c.SetMaximizedPane(""))
		return
	}
	a.notify("主图已最大化", a.c.SetMaximizedPane(chart.PricePane))
}

func (a *workstationApp) resetYScales() {
	if a.c.ResetAllPaneScales() {
		a.status.Set("已重置全部 Y 轴缩放")
	} else {
		a.status.Set("所有窗格均为自动 Y 轴")
	}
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
			a.c.SetVolumeStyleFunc(func(ctx chart.VolumeBarContext) chart.VolumeBarStyle {
				if ctx.HasPrev && ctx.Bar.Volume >= 1.8*ctx.Prev.Volume {
					return chart.VolumeBarStyle{Color: core.RGBA(0xf59e0b, 0.9)}
				}
				if ctx.Bar.Close > ctx.Bar.Open {
					return chart.VolumeBarStyle{Hollow: true}
				}
				return chart.VolumeBarStyle{}
			})
			a.volEnhanced.Set(true)
			a.status.Set("已开启均量线与倍量/空心阳量")
		} else {
			a.c.RemoveIndicator("vol-ma")
			a.c.SetVolumeStyleFunc(nil)
			a.volEnhanced.Set(false)
			a.status.Set("已关闭均量增强")
		}
	})
}

func (a *workstationApp) toggleMarkers() {
	next := !a.markersEnabled.Get()
	a.cx.Batch(func() {
		if next {
			if err := a.c.SetMarkers(buildDemoMarkers(a.curBars[a.head:a.end])); err != nil {
				a.notify("", err)
				return
			}
			a.markersEnabled.Set(true)
			a.status.Set("已开启九转与信号标记")
		} else {
			a.c.ClearMarkers()
			a.markersEnabled.Set(false)
			a.status.Set("已清除信号标记")
		}
	})
}

func (a *workstationApp) isToolActive(kind chart.DrawingKind) bool {
	if a.activeTool.Get() != kind {
		return false
	}
	return len(a.c.SnapshotDrawings().Drawings) == a.armedCount && a.c.SelectedDrawing() == ""
}

func (a *workstationApp) armDrawing(kind chart.DrawingKind, msg string) {
	if a.isToolActive(kind) {
		a.c.CancelDrawing()
		a.activeTool.Set("")
		a.status.Set("已取消画线")
		return
	}
	if err := a.c.BeginDrawing(kind); err != nil {
		a.notify("", err)
		return
	}
	a.armedCount = len(a.c.SnapshotDrawings().Drawings)
	a.activeTool.Set(kind)
	a.status.Set(msg)
}

func (a *workstationApp) deleteDrawing() {
	a.activeTool.Set("")
	if a.c.DeleteSelectedDrawing() {
		a.status.Set("已删除画线")
	}
}

func (a *workstationApp) clearAllDrawings() {
	a.activeTool.Set("")
	doc := a.c.SnapshotDrawings()
	if len(doc.Drawings) == 0 {
		return
	}
	doc.Drawings = nil
	if err := a.c.RestoreDrawings(doc); err != nil {
		a.notify("", err)
		return
	}
	a.status.Set("已清空全部画线")
}

func (a *workstationApp) saveDrawings() {
	doc := a.c.SnapshotDrawings()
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
	a.activeTool.Set("")
	a.notify("画线已恢复", a.c.RestoreDrawings(a.saved))
}

func (a *workstationApp) toggleMeasure() {
	a.activeTool.Set("")
	if a.c.MeasureActive() {
		a.c.CancelMeasure()
		a.status.Set("已退出波段测距")
		return
	}
	a.c.BeginMeasure()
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
	if err := a.c.SetMagnetMode(next); err != nil {
		a.notify("", err)
		return
	}
	a.status.Set("磁铁吸附: " + magnetLabelZH(next))
}

func (a *workstationApp) undoDrawing() {
	a.activeTool.Set("")
	if a.c.UndoDrawing() {
		a.status.Set("已撤销画线")
	}
}

func (a *workstationApp) redoDrawing() {
	a.activeTool.Set("")
	if a.c.RedoDrawing() {
		a.status.Set("已重做画线")
	}
}

func (a *workstationApp) cycleDrawingColor(d chart.Drawing) {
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
	if err := a.c.UpdateDrawingStyle(d.ID, &st); err == nil {
		a.status.Set("已切换画线颜色")
	}
}

func (a *workstationApp) toggleDrawingDash(d chart.Drawing) {
	var st chart.DrawingStyle
	if d.Style != nil {
		st = *d.Style
	}
	st.Dashed = !st.Dashed
	if err := a.c.UpdateDrawingStyle(d.ID, &st); err == nil {
		if st.Dashed {
			a.status.Set("已切换为虚线")
		} else {
			a.status.Set("已切换为实线")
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
		next = chart.TooltipHidden
	default:
		next = chart.TooltipFloating
	}
	if err := a.c.SetTooltipMode(next); err != nil {
		a.notify("", err)
		return
	}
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
