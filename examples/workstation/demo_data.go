package main

import (
	"fmt"
	"math"
	"time"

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

type toolDef struct {
	id, name, term, hint string
	kind                 string
	msg                  string
	w                    float64
}

var drawingTools = [...]toolDef{
	{"horizontal", "水平线", "[H]水平", "水平线 [H] · 点击一点画价位线", chart.OverlayHorizontalLine, "点击 K 线绘制水平线", 54},
	{"trend", "趋势线", "[T]趋势", "趋势线 [T] · 同窗格点击两点", chart.OverlayTrendLine, "在同窗格点击两点绘制趋势线", 54},
	{"vertical", "垂直线", "[V]垂直", "垂直线 [V] · 点击一点标时间", chart.OverlayVerticalLine, "点击 K 线标记垂直时间线", 54},
	{"rect", "矩形", "[R]矩形", "矩形 [R] · 点击对角两点", chart.OverlayRectangle, "点击对角两点绘制矩形区域", 54},
	{"fib", "斐波那契", "[F]斐波", "斐波那契 [F] · 点击高低两点", chart.OverlayFibonacciRetracement, "点击高低两点绘制斐波那契回撤", 54},
	{"ray", "射线", "[A]射线", "射线 [A] · 点击起点与方向", chart.OverlayRayLine, "点击起点与方向绘制射线", 54},
	{"straight", "直线", "[L]直线", "无限直线 [L] · 点击两点", chart.OverlayExtendedLine, "点击两点绘制无限延伸直线", 54},
	{"channel", "平行通道", "[C]通道", "平行通道 [C] · 依次点击三点", chart.OverlayParallelChannel, "依次点击三点绘制平行通道", 54},
	{"hray", "水平射线", "[E]水射", "水平射线 [E] · 点击起点向右延伸", chart.OverlayHorizontalRay, "点击起点绘制水平射线", 54},
	{"note", "标注", "[N]标注", "价格/文字标注 [N] · 点击 K 线添加标注", chart.OverlayTextAnnotation, "点击 K 线添加价格标注", 54},
	{"riskreward", "盈亏比框", "[K]盈亏", "自定义盈亏比插件 [K] · 点击两点绘制入场/止损/目标区", kindRiskRewardBox, "点击两点绘制自定义盈亏比框", 54},
}

var drawingPalette = [...]core.Color{
	0,
	core.RGB(0xF59E0B),
	core.RGB(0x38BDF8),
	core.RGB(0x22C55E),
	core.RGB(0xEF4444),
}

func styleNameZH(s chart.PriceStyle) string {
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

func scaleNameZH(m chart.ScaleMode) string {
	switch m {
	case chart.ScaleLog:
		return "对数"
	case chart.ScalePercent:
		return "百分"
	default:
		return "线性"
	}
}

func magnetLabelZH(m chart.MagnetMode) string {
	switch m {
	case chart.MagnetWeak:
		return "弱磁"
	case chart.MagnetStrong:
		return "强磁"
	default:
		return "磁铁:关"
	}
}

func tooltipModeLabelZH(m chart.TooltipMode) string {
	switch m {
	case chart.TooltipFixed:
		return "提示:顶栏"
	case chart.TooltipNone:
		return "提示:隐藏"
	default:
		return "提示:悬浮"
	}
}

func tooltipModeNameZH(m chart.TooltipMode) string {
	switch m {
	case chart.TooltipFixed:
		return "顶栏"
	case chart.TooltipNone:
		return "隐藏"
	default:
		return "悬浮"
	}
}

func drawingKindZH(k string) string {
	switch k {
	case chart.OverlayHorizontalLine:
		return "水平线"
	case chart.OverlayTrendLine:
		return "趋势线"
	case chart.OverlayVerticalLine:
		return "垂直线"
	case chart.OverlayRectangle:
		return "矩形"
	case chart.OverlayFibonacciRetracement:
		return "斐波那契"
	case chart.OverlayRayLine:
		return "射线"
	case chart.OverlayExtendedLine:
		return "无限直线"
	case chart.OverlayParallelChannel:
		return "平行通道"
	case chart.OverlayHorizontalRay:
		return "水平射线"
	case chart.OverlayTextAnnotation:
		return "标注"
	case kindRiskRewardBox:
		return "盈亏比框"
	default:
		return k
	}
}

func buildCompareBars(primary []chart.Bar) []chart.Bar {
	out := make([]chart.Bar, len(primary))
	for i, b := range primary {
		// Derive values purely from Timestamp so prepending or appending never rebases existing bars.
		t := float64(b.Timestamp) / 3_600_000.0
		open := 4100.0 + math.Sin(t*0.025)*140.0 + math.Cos(t*0.011)*65.0
		delta := math.Sin(t*0.18)*18.0 + math.Cos(t*0.07)*12.0
		closeV := open + delta
		out[i] = chart.Bar{
			Timestamp: b.Timestamp,
			Open:      open,
			High:      max(open, closeV) + 12,
			Low:       min(open, closeV) - 12,
			Close:     closeV,
			Volume:    b.Volume * 1.4,
		}
	}
	return out
}

func buildDemoMarkers(sl []chart.Bar) []chart.BarMarker {
	var out []chart.BarMarker
	upRun, dnRun := 0, 0
	for i := 4; i < len(sl); i++ {
		b := sl[i]
		switch {
		case b.Close > sl[i-4].Close:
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
		case b.Close < sl[i-4].Close:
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
		default:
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

	lastClose := 104.0
	for i := range out {
		f := float64(i) + phase
		open := lastClose + math.Sin(f*2.23)*1.4*scale
		lastClose = open + (math.Sin(f*.285)*2.7+math.Cos(f*1.7)*1.9+.20)*scale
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
			High:      max(open, lastClose) + (.8+math.Abs(math.Sin(f*1.3)))*scale,
			Low:       min(open, lastClose) - (.8+math.Abs(math.Cos(f*.9)))*scale,
			Close:     lastClose,
			Volume:    (85000 + 28000*math.Abs(lastClose-open)/max(0.2, scale) + 50000*math.Abs(math.Sin(f*.81))) * volScale,
		}
	}
	return out
}
