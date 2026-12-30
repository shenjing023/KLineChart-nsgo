# KLineChart-nsgo 接入与使用指南

`KLineChart-nsgo` 是纯 Go + NSGo 的原生 K 线图表组件——**没有浏览器、没有 WebView、没有 CGO**，直接作为普通 `core.Node` 嵌入你的桌面应用界面。

> 本库只负责高性能绘图、缩放交互、指标计算和画线；**联网拉行情、券商下单、复权计算、交易日历和周期合成**由你的宿主程序负责。

## 1. 5 分钟跑起第一张图

### 安装依赖

在你的项目目录执行：

```bash
go get github.com/shenjing023/KLineChart-nsgo
```

本地联调时，可以在你的 `go.mod` 里临时指向本地源码（路径区分大小写）：

```bash
go mod edit -replace github.com/shenjing023/KLineChart-nsgo=../source
```

### 最小可运行示例

```go
package main

import (
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

func main() {
	nsgo.Run(func(cx *core.Scope) core.Node {
		// 1. 创建图表（每个挂载位置建一个 Chart）
		chart := klinechart.New(cx, klinechart.Options{Height: 560})

		// 2. 设置时区与常见看盘选项
		if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
			chart.SetTimezone(loc)
		}
		chart.SetRightOffsetBars(8)         // 右侧留 8 根未来空白
		chart.SetLastPriceLineVisible(true) // 显示最新价虚线与右轴价签
		chart.SetPaneLegendsVisible(true)   // 显示左上角动态数值图例

		// 3. 灌入历史 K 线，并记住返回的序列版本号 epoch
		bars := []klinechart.Bar{
			{Timestamp: 1735689600000, Open: 100, High: 103, Low: 99, Close: 102, Volume: 120000},
			{Timestamp: 1735776000000, Open: 102, High: 105, Low: 101, Close: 104, Volume: 150000},
		}
		epoch, err := chart.SetSeries(klinechart.Series{Symbol: "SAMPLE", Interval: "1d"}, bars)
		if err != nil {
			return core.Text{Content: "加载失败: " + err.Error()}
		}
		_ = epoch // 后面推送实时行情或前插历史时要传这个 epoch

		// 4. 放进你的 NSGo 页面布局
		return chart.View()
	}, nsgo.WindowSize(1280, 720))
}
```

## 2. 接入前必须记住的 3 条规则

1. **所有图表方法只能在 NSGo 主（引擎）线程调用**
   后台 goroutine 拉到行情或历史数据后，**不要直接调用 `chart` 上的方法**，必须用 `cx.Post(func() { ... })` 扔回引擎线程执行。
2. **数据格式与防串台**
   - `Bar.Timestamp` 是 **Unix 毫秒**，必须按时间严格递增（不能重复或乱序）；`Volume >= 0`，`Low <= min(Open, Close)`、`High >= max(Open, Close)`。
   - 切品种或切周期时调 `SetSeries` 会拿到一个新的 `epoch`（版本号）。之后推实时行情调 `UpdateSeries(epoch, bar)`，如果返回 `errors.Is(err, klinechart.ErrSeries)`，说明用户已经切走了，直接丢弃旧订阅即可。
3. **动态显示/隐藏子图必须套 `core.Untracked`**
   在 `core.Dynamic` 里新建并配置子 `*Chart` 时，必须用 `core.Untracked(sc, ...)` 包起来，否则每次移动鼠标都会把子图销毁重建（见场景 E 示例）。

## 3. 常见接入场景（可直接照抄）

### 场景 A：接入实时行情（带防堆积背压）

后台推行情可能比屏幕刷新快。对**同一根 K 线的频繁跳价**可以合并，但**跨时间戳的新 K 线**必须按顺序提交，不能用一个覆盖式 pending 指针丢掉中间的新 K 线。下面是一个可直接用于串行行情读取循环的有界背压方案：一次只投递一根，等待引擎处理后再读下一根。创建订阅时捕获对应的 epoch，切品种或窗口退出时取消订阅。

```go
// 在后台订阅 goroutine 中串行调用；不要在引擎线程里等待。
submitBar := func(ctx context.Context, epoch uint64, bar klinechart.Bar) error {
	done := make(chan error, 1)
	cx.Post(func() {
		if ctx.Err() != nil {
			done <- ctx.Err()
			return
		}
		done <- chart.UpdateSeries(epoch, bar)
	})
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-done:
		return err
	}
}
// errors.Is(err, klinechart.ErrSeries) 时，停止旧订阅；其他错误由宿主报告。
// cx.Cleanup(cancel) 可取消上下文，避免窗口关闭时等待未执行的 Post。
```

代码参照 [workstation 的串行 CSV 实时输入](../examples/workstation/live.go)；另见 [market-grid](../examples/market-grid/README.md) 多标的动态订阅和过期响应示例。

> **提示**：当用户正在往左拖看历史行情时，收到新实时数据**不会**强行把画面拉回最新；同一根 K 线更新且价格/成交量范围没变时，图表只局部重绘最右边一窄条，开销极低。

### 场景 B：往左拖自动加载更早历史（历史分页）

注册 `SetHistoryHandler(30, ...)` 后，只要用户向左拖到距离最左端不足 30 根 K 线，图表就会自动触发一次回调（同一时间只会发一次，不会重复发请求）：

```go
chart.SetHistoryHandler(30, func(req klinechart.HistoryRequest) {
	// 回调里不要阻塞，开 goroutine 去拉接口/数据库
	go func() {
		// req.Series 是当前品种和周期，req.Before 是当前最早一根的时间戳（Unix 毫秒）
		page, hasMore, err := fetchOlderBars(req.Series, req.Before)

		cx.Post(func() {
			if err != nil {
				// 失败时归还请求令牌，用户下次再拖或调 RequestHistory() 会重试
				chart.FailHistory(req.RequestID)
				log.Printf("fetch history: %v", err)
				return
			}
			if err := chart.ApplyHistoryPage(req.RequestID, page, hasMore); err != nil {
				if errors.Is(err, klinechart.ErrHistoryRequest) {
					return // 请求期间切换了品种/周期，旧数据自动作废
				}
				log.Printf("apply history: %v", err)
			}
		})
	}()
})
```

- 传 `hasMore = false` 表示已经翻到最早一页，后续不再触发。
- 如果不想自动触发，把阈值设为 `0`，改由你自己的按钮调用 `chart.RequestHistory()`。
- 前插历史后，用户当前看到的 K 线位置会自动保持不动，不会跳位。

### 场景 C：添加副图、技术指标和双 Y 轴对比

库内置 13 个常用指标：`EMA`、`MACD`、`BOLL`、`RSI`、`RSI-WILDER`、`KDJ`、`VOL-MA`、`SAR`、`OBV`、`CCI`、`WR`、`ATR`、`DMI`，另提供 `NewMA` 和 `NewVWAP()` 工厂。

**1. 挂载主图/副图指标：**

```go
// 主图默认自带 MA5/10/20，不需要可关掉
chart.SetDefaultAveragesVisible(false)

// 在主图挂自定义参数的 EMA
emaSpec, err := klinechart.NewEMA(12, 26)
if err == nil {
	_ = chart.RegisterIndicator("EMA-CUSTOM", emaSpec)
	_ = chart.AddIndicator("ema-main", "EMA-CUSTOM", klinechart.PricePane)
}

// 新增一个副图窗格，挂 RSI-WILDER
_ = chart.AddPane(klinechart.PaneOptions{ID: "rsi", Label: "RSI", Weight: 0.7})
rsiSpec, err := klinechart.NewRSIWilder(6, 12, 24)
if err == nil {
	_ = chart.RegisterIndicator("RSI-CUSTOM", rsiSpec)
	_ = chart.AddIndicator("rsi-pane", "RSI-CUSTOM", "rsi")
}

// 想改参数时：先 RemoveIndicator，再重新 RegisterIndicator + AddIndicator
```

**2. 主图叠加第二条标的（左侧百分比 Y 轴）：**

```go
// 添加左侧百分比坐标轴
_ = chart.AddAxis(klinechart.PricePane, klinechart.AxisOptions{
	ID:   "left",
	Side: klinechart.AxisLeft,
	Mode: klinechart.ScalePercent,
})
// 在左轴叠加对比标的（AlignExact 精确时间戳对齐，AlignFloor 向下最近对齐）
_ = chart.AddCompareSeries("index", klinechart.PricePane, "left",
	klinechart.AlignExact, core.RGBA(0x38bc95, 1), "沪深300", compareBars)
```

> **删除规则**：如果窗格或轴上还挂着指标或对比线，需要先 `RemoveIndicator` / `RemoveCompareSeries`，再 `RemovePane` / `RemoveAxis`。如果只是临时隐藏指标显示，建议保留或折叠窗格（`SetPaneCollapsed`），以免删掉用户在上面画的线。

### 场景 D：切换看盘样式、画线工具与保存/恢复画线

**1. 常用看盘开关：**

```go
// K 线形态：实体蜡烛 / 空心蜡烛 / OHLC / 收盘折线 / 分时面积图
chart.SetPriceStyle(klinechart.PriceCandles)
chart.SetAveragePriceLineVisible(true)        // 分时均价线（按当前时区自然日计算 VWAP）
chart.SetTooltipMode(klinechart.TooltipFixed) // 信息框：TooltipFloating / TooltipFixed / TooltipNone
chart.SetCursorAxisBadgesVisible(true)        // 十字线双轴数值浮标
chart.SetFitAll(false)                        // true 为全景缩览全部历史
```

**2. 切换交互工具（画线 / 测距 / 框选放大）：**

```go
chart.SetTool(klinechart.ToolDrawing, klinechart.OverlayTrendLine) // 开始画趋势线
chart.SetMagnetMode(klinechart.MagnetWeak)                         // 弱磁铁吸附 OHLC（按住 Ctrl 临时反转）
chart.SetTool(klinechart.ToolMeasure, "")                          // 切换到波段测距尺
chart.SetTool(klinechart.ToolBoxZoom, "")                          // 切换到框选放大（平常也可 Shift+拖动）
chart.SetTool(klinechart.ToolIdle, "")                             // 取消工具回到普通浏览
```

支持撤销/重做：`chart.Undo()` / `chart.Redo()`（快捷键 `Ctrl+Z` / `Ctrl+Y`，`Esc` 逐级取消）。

**3. 保存和恢复画线（JSON v2）：**

画线只保存**时间戳 + 价格**（不存像素和数组下标），所以缩放、拉窗口、前插历史都不会错位。画线样式中的 NSGo 语义色在添加或恢复时按图表 `*core.Scope` 当前调色板解析为 32 位 RGBA 字面量，保存的文档只含字面量数值：

```go
// 保存
doc := chart.SnapshotOverlays() // Version 固定为 2
raw, err := json.Marshal(doc)

// 恢复（顺序：先 SetSeries、建好需要的副图和轴，再 RestoreOverlays）
var restored klinechart.OverlayDocument
if err := json.Unmarshal(raw, &restored); err == nil {
	if err := chart.RestoreOverlays(restored); err != nil {
		log.Printf("restore overlays: %v", err) // 品种不匹配、版本不是 2 或轴不存在会整批拒绝
	}
}
```

**4. 添加 K 线买卖点/事件标记：**

```go
chart.SetMarkers([]klinechart.BarMarker{
	{Timestamp: bars[len(bars)-1].Timestamp, Position: klinechart.MarkerBelowBar, Shape: klinechart.MarkerArrowUp, Text: "买"},
})
// 清空传 chart.SetMarkers(nil)；切换品种或周期会自动清空。
```

### 场景 E：多图联动与动态分屏

把两张图加入同一个 `SyncGroup`，就能同步十字光标和时间范围（支持日线 ↔ 分钟线等跨周期自动对齐）：

```go
group := klinechart.NewSyncGroup(klinechart.SyncOptions{
	Crosshair: true,
	TimeRange: true,
})
_ = group.Add(primaryChart)
_ = group.Add(secondaryChart)

// 如果在 core.Dynamic 里动态开关分屏副图，一定要包一层 core.Untracked：
subNode := core.Dynamic(func(sc *core.Scope) core.Node {
	if !showSplit.Get() {
		return nil
	}
	return core.Untracked(sc, func() core.Node {
		sub := klinechart.New(sc, klinechart.Options{Height: 360})
		_, _ = sub.SetSeries(klinechart.Series{Symbol: "SAMPLE", Interval: "1h"}, hourlyBars)
		_ = group.Add(sub) // 副图卸载时会自动从 group 解绑
		return sub.View()
	})
})
```

### 场景 F：导出高清 PNG 截图（不卡界面）

`PreparePNG` 在引擎线程瞬间截取画面快照，把耗时的 PNG 压缩编码放到后台 goroutine 执行，不会卡顿 UI，也不会受图表后续变化影响：

```go
encode, err := chart.PreparePNG(klinechart.ExportOptions{
	Width:      1280,
	Height:     720,
	PixelRatio: 2, // 2 倍高清图（总物理像素上限 16,000,000）
})
if err != nil {
	log.Printf("prepare png: %v", err)
} else {
	go func() {
		f, err := os.Create("kline.png")
		if err != nil {
			return
		}
		defer f.Close()
		_ = encode(f)
	}()
}
```

## 4. 常见问题速查

| 遇到的问题 | 原因与解决办法 |
| --- | --- |
| `UpdateSeries` 返回 `ErrSeries` | 品种或周期已经切走，这是旧行情订阅发来的过期数据，直接停掉旧订阅即可。 |
| `ApplyHistoryPage` 返回 `ErrHistoryRequest` | 请求期间切了品种/周期或已手动前插，旧分页令牌失效，忽略即可。 |
| `SetSeries` / `UpdateSeries` 返回 `ErrInvalidBar` 或 `ErrBarOrder` | 检查时间戳是否 Unix 毫秒且严格升序，OHLC 是否满足 `Low <= Open/Close <= High`，且不含 `NaN/Inf`。可先用 `klinechart.ValidateData(bars)` 预检。 |
| 切品种后画线没了 | 设计如此：换品种会清空画线防串台；同品种切周期或刷新当前序列不会丢画线（可通过 `SnapshotOverlays`/`RestoreOverlays` 持久化）。 |
| 动态分屏时鼠标一动副图就闪烁重置 | `core.Dynamic` 里创建子图忘了包 `core.Untracked(sc, ...)`。 |
| 怎么从旧版 v1 画线 JSON 迁移？ | 内核不自动升级 v1。需在宿主代码里把旧 `series` 提至顶层，旧点位转成 `Points []Anchor`（真实数据 `OffsetBars: 0`），旧连字符 `kind`（如 `horizontal-line`）映射到新常量（`OverlayHorizontalLine`），把 `Locked/Hidden` 提至顶层、`Version` 改为 `2`，经 `RestoreOverlays` 校验后再保存。 |

## 5. 进阶参考

- **完整公开 API 清单与错误码**：[docs/API-STABILITY.md](API-STABILITY.md)
- **自定义指标计算节点与画线插件**：参考 [examples/external-host/main_test.go](../examples/external-host/main_test.go)（`TestDocumentedHostWorkflow`、`riskRewardSpec`）与 [examples/external-host/compute_dag_test.go](../examples/external-host/compute_dag_test.go)
- **最小示例与完整桌面工作台**：[examples/basic/main.go](../examples/basic/main.go)、[examples/workstation/](../examples/workstation/)
