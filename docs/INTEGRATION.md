# 原生 Go 宿主接入

图表是原生 NSGo `core.Node`，不依赖浏览器、WebView 或 JavaScript。尽量保留
原来宿主的 `New`、`View`、`SetData`、`UpdateBar`、`PrependHistory`、
`PanBars` 和 `ZoomAt` 调用。这些仍可用。

## 快速接入

1. 在宿主 `go.mod` 引入 `github.com/shenjing023/KLineChart-nsgo`；独立模块接入参考 `examples/external-host`。
2. 在 NSGo 根函数中调用 `klinechart.New(cx, klinechart.Options{Height: 520})`，同一挂载实例创建一个 Chart 与一个 Scope。
3. 在引擎线程调用 `SetSeries(Series{...}, bars)` 取得代次，将 `chart.View()` 放入宿主布局；简单替换数据可使用 `SetData`。
4. 后台行情或历史结果经 `cx.Post` 回到引擎线程；`UpdateSeries` / `PrependSeries` 传入代次，`errors.Is(err, klinechart.ErrSeries)` 表示旧订阅。
5. 交互工具、指标、画线持久化、联动与导出按下方配方调用；所有 `*Chart` 与 `*SyncGroup` 方法均在 NSGo 引擎线程执行。
6. 离屏导出在引擎线程调用 `PreparePNG` 取得编码函数，编码本身可在后台 goroutine 执行。

## 独立宿主

`examples/workstation` 仅使用公开接口。作为另一个模块接入时，从该应用
的 `go.mod` 依赖 Git 提交或受审发布；在本地审阅时可用
`go mod edit -replace github.com/shenjing023/KLineChart-nsgo=../source`。
依赖路径区分大小写。示意：

```go
chart := klinechart.New(cx, klinechart.Options{Height: 570})
epoch, err := chart.SetSeries(klinechart.Series{
    Symbol: "SAMPLE", Interval: "1d",
}, initial)
if err != nil {
    return core.Text{Content: err.Error()}
}
// 此处返回 chart.View() 或将它放进宿主树。
// 订阅回调可以在其他 goroutine，但须提交到 NSGo：
onTick := func(bar klinechart.Bar) {
    cx.Post(func() {
        if err := chart.UpdateSeries(epoch, bar); err != nil {
            // ErrSeries 表示旧订阅；其他错误交给宿主处理。
        }
    })
}
_ = onTick
return chart.View()
```

- 每个挂载实例创建一个 Chart 和一个 Scope，不把同一个组件挂载两次。
  `Scope.Post` 在释放后丢弃排队回调，宿主仍负责终止网络订阅和其他资源。
- `SetSeries` 在通过批次校验后才推进版本并发布；`UpdateSeries` /
  `PrependSeries` 比较提交时带的版本。品种或周期改变清空绘图，不会
  把上一个品种的画线带进下一个品种。刷新同一个 Series 不清空画线。
  `SetData` 总是替换数据、清空光标并重置视窗。
- 时间戳为 Unix 毫秒，且严格升序。周期字符串只作元数据。可用
  `ValidateData` 提前检查批次。图表复制输入；宿主不能修改内部数组。
- `VisibleRange` 是半开索引范围，历史前插后索引会变化；应以时间戳作为
  业务标识。只关心可读快照时，可以在 NSGo `ContentFunc` 里读取
  `VisibleRange`、`FollowingLatest`、`Crosshair`、`IndicatorValue` 或
  `SelectedDrawing`。坐标方法采用图表局部逻辑点；`DataToScreen` 可能
  返回屏外位置，`ScreenToData` 不会吸附到虚构时间。

## 窗格和指标

内置 `price`、`volume` 窗格不可删除。自定义窗格有稳定 ID，独立比例尺、
按添加顺序摆放，共享同一个 X 和十字线；不可删除仍含指标或画线的窗格。
高度不足时隐藏最末尾的额外窗格，数据与 ID 不变，扩大高度后复现；
`SetHeight` 能从宿主调整绘图高度。

`RegisterIndicator` 注册当前 chart 实例内的定义，`AddIndicator` 将定义
装入指定窗格；两者 ID 独立。默认 MA5/10/20 与成交量层不属于注册实例。
`SetDefaultAveragesVisible(false)` 可隐藏默认均线和图例，并排除其自动轴范围，
不会影响宿主独立注册的指标。
`RegisteredIndicators` 列出可安装的内置或自定义定义：

| 定义 | 参数与初始化 |
| --- | --- |
| EMA | 6/12/20；首根收盘价为递推种子，对应期数之前不显示 |
| MACD | 12/26/9；首根收盘价初始化快慢 EMA，信号初始 0；第 26 根起 DIF，第 34 根起 DEA 和两倍差值柱 |
| BOLL | 20 根收盘价、两倍总体标准差 |
| RSI | 6/12/24 个变化的涨量占绝对变化比例；全平时 50（旧口径不变） |
| RSI-WILDER | 6/12/24 个变化用简单平均初始化，再用 Wilder 平滑；与上游一样无跌量（含全平）返回 100 |
| KDJ | 9 根高低价窗口，K/D 从 50 起做 1/3 平滑，J=3K−2D；全平窗口 RSV 为 50 |

自定义 `Calculate` 只读取当前及有限历史。未就绪输出保留 NaN，画线不跨空值，
柱的基线是零。无状态指标在前插后仅刷新受影响的缓存前缀；使用
`StateSize` 的递推指标重新计算，因为输入序列起点变了。两者处理末根
替换或新增时都只算一行。不要在回调中做 I/O、改图表、保存临时视图，
或从其他 goroutine 动态修改闭包状态。若更换计算参数，用新定义；不要
在后台突变回调的依赖。

## 绘图持久化

图形通过 `SnapshotDrawings` 得到版本化结构，由宿主选择保存位置。包括
Series、绘图 ID、形状和时间戳/值/窗格 ID。不持久化像素、数组索引和视窗。
时间型绘图的锚点须已加载（可离屏）；多点图形须加载全部时间戳。水平线只
依赖窗格和值，仍保存旧版时间戳，不会在空图绘制。绘图工具启用时可拖动
平移，未完成的第一锚点不变；拖动松开不会落点。跨品种恢复、未知版本、缺失窗格、重复 ID 或无效锚点整批拒绝。
先设置 Series，再创建自定义窗格，最后还原文档。缩放、窗口变化和补历史
不修改锚点；显式拖动才会改。默认主题上涨红、下跌绿；`LightTheme`、
`DarkTheme`、`SetTheme` 只改变外观。


## 原生价格样式和扩展画线

`SetPriceStyle` 接受 `PriceCandles`、`PriceHollow`、`PriceOHLC`、`PriceLine` 或 `PriceArea`。只切换价格绘制方式；不改变数据、均线、指针读到的 OHLCV、跟随状态或时间/价格锚点。末根图块与底图采用同一形态，收盘折线与分时面积跨图块保持连续且无二次透明叠乘。

`BeginDrawing(VerticalLine)` 与 `HorizontalLine` 只需一个数据锚点。两点工具为 `TrendLine`、`Rectangle`、`FibonacciRetracement`、`RayLine`、`StraightLine`。斐波那契线显示从第一个锚点价格到第二个价格的 0/23.6/38.2/50/61.8/78.6/100%，方向可反转。所有图形共用呈现和命中的裁剪几何，离屏数据不会污染轴范围。两点工具可编辑任一端点或平移整体。水平线只改变值，垂直线只改变时间戳。JSON 仍为 v1 结构；旧应用只识别旧的 kind，遇到未知 kind 会拒绝恢复而不改变已有图形。

自定义 `OverlaySpec.ApplyDrag` 的整图拖动应使用 `f.DeltaBars(startPt, curPt)` 得到当前投影的槽位差，并用 `f.ShiftAnchor(startOv.Points[i], deltaBars, deltaValue)` 移动原始锚点；不要用固定柱距换算。跨过槽边界即移动一柱，同槽移动零柱，全景与未来留白沿用相同规则，无效坐标返回零。垂直移动仍由插件按自身语义计算。

工作台的 `-live-stdin` 展示如何将阻塞输入的读取工作放到后台，再通过 `Scope.Post` 逐条提交。只允许一个等待处理的更新，避免生产者快于 UI 时无限挤压内存。截断/错误行直接报错，不静默排序或生成行情。一根只改末尾或追加，历史批次仍通过 `PrependSeries` 提交。


原生拖动画布可复用，以避免鼠标事件滞后。保留条带使用和图上成交量/指标/画线一致的 Y 轴；在一次拖动的小范围内，轴范围不会因暂时离开图边的极值缩小。拖出条带或松手后恢复按当前可见窗口计算。程序化调用 `PanBars` 的行为不变。

十字光标的 OHLCV 框显示上一根**已加载** K 线的收盘涨跌幅；
没有前一根或前收不为正时显示 `—`，不以开盘价替代。指标值单独显示
在当前悬停窗格的读数框内，逐行排列，空间不足时标记省略项；
这些读数不会使蜡烛层重绘。

## v0.2 看盘显示与历史分页

- `SetRightOffsetBars(8)` 预留 8 根柱的 X 空间，默认 0；未来空白不是数据。
  `ZoomAt` 的跨度始终按槽位计算，若需要 250 根真实 K 线且跟随/留白 8，通常使用 `ZoomAt(258, 1)`，
  随后确认 `VisibleRange`。历史区没有留白时仍使用 250。
- `SetCursorAxisBadgesVisible(true)`、`SetLastPriceLineVisible(true)`、`SetPaneLegendsVisible(true)`
  可独立开启。图例开启才会替换旧浮动指标框，OHLCV 提示始终保留。最新价签超出量程或与光标价签
  冲突时隐藏，不改变历史视窗。默认嵌入样式不变，工作台开启这些选项。
- `SetHistoryHandler(30, provider)` 配置触边回调；阈值 0 时仅 `RequestHistory()` 主动发起。
  短促反复拖动不会堆叠请求，布局/缩放本身不会请求。宿主回调在 NSGo 线程排队派发，请立即返回，
  使用宿主自己的 goroutine 及上下文做 I/O，再用 `Scope.Post` 交回结果。
  成功在 NSGo 线程调用 `ApplyHistoryPage(req.RequestID, page, hasMore)`，不要先调用
  `PrependSeries` 再检查令牌。请求只接受严格早于 `EarliestTime` 的升序数据。
  可以提交最后一页数据并置 `hasMore=false`，或提交空终页。失败调用
  `FailHistory(req.RequestID)`，直到下一次用户操作或显式请求才重试。
  过期的令牌返回 `ErrHistoryRequest`，不会写数据。更换序列、设置新处理器或独立
  `PrependSeries` 成功都会使旧令牌失效，宿主可同时取消自己的后台取数。

## v0.3 坐标轴、多窗格与分时框选交互

- **价格坐标模式**：`SetPriceScaleMode(ScaleLinear | ScaleLog | ScalePercent)` / `PriceScaleMode()` 切换主图纵轴映射，不修改已存储的 OHLCV 或画线 JSON 原始价格。可见区含 `<= 0` 价格时对数模式自动安全回退线性；百分比模式以可见区首根收盘价为 `0%` 基准（拖动条带期间锁定基准防重建，松手刷新）。
- **右侧 Y 轴手势缩放与复位**：拖拽任意窗格右轴区域可独立拉伸/压缩该窗格纵轴（成交量固定底边 `0`）；双击右轴（`<= 350 ms`、`<= 6 pt`）或调用 `ResetPaneScale(pane)` / `ResetAllPaneScales()` 恢复自动贴合，`PaneAutoScale(pane)` 查询状态。
- **多窗格拖拽调高、折叠与最大化**：拖拽相邻窗格间隙可等和调整两者权重并受最小高度保护；提供 `PaneWeight` / `SetPaneWeight`、`PaneCollapsed` / `SetPaneCollapsed`（主图不可折叠）及 `MaximizedPane` / `SetMaximizedPane`（传 `""` 恢复），折叠或最大化期间保留全部指标缓存与画线。
- **分时面积图、惰性均价线与框选放大**：`SetPriceStyle(PriceArea)` 启用分时面积图；`SetAveragePriceLineVisible(true)` 按当前时区自然日惰性计算分时 VWAP（切换时区会重置自然日边界与缓存，关闭时释放缓冲、零分配）；`BeginBoxZoom()` / `CancelBoxZoom()` / `BoxZoomActive()` 或 `Shift + 拖动` 支持框选区间放大；`SetWheelZoomSensitivity(factor)` 调整滚轮灵敏度（默认 `1.0`，范围 `[0.25, 4.0]`）。

## v0.4 参数化指标、成交量增强与 K 线标记

- **参数化指标工厂与热更新**：提供 `NewMA(periods...)`、`NewEMA(periods...)`、`NewMACD(fast, slow, signal)`、`NewBOLL(period, mult)`、`NewRSI(periods...)`、`NewRSIWilder(periods...)`、`NewKDJ(period, kSmooth, dSmooth)`、`NewVOLMA(periods...)`、`NewSAR(step, maxStep)`、`NewOBV(emaPeriod)`、`NewCCI(period)`、`NewWR(periods...)`、`NewATR(period)`、`NewDMI(period, adxPeriod)` 工厂函数（非法参数返回 `ErrIndicator`）。支持 `PlotDot` 点状绘图及 `IndicatorPlot.LineWidth` / `Dashed` 自定义样式；通过 `UpdateIndicator(instanceID, def)` 可原地替换已挂载指标实例的参数与计算器并自动重算，通过 `UnregisterIndicator(name)` 可注销未挂载指标。
- **13 个默认内置指标**：初始化时自动注册 `EMA`、`MACD`、`BOLL`、`RSI`、`RSI-WILDER`、`KDJ`、`VOL-MA`（仅注册、不默认挂载；宿主可按需通过 `AddIndicator("vol-ma-host", "VOL-MA", VolumePane)` 挂载）、`SAR`、`OBV`、`CCI`、`WR`、`ATR`、`DMI`（`MA` 为 `NewMA` 可选注册，原 `Store` 内置 `MA5/10/20` 与 `SetDefaultAveragesVisible` 保持不变）。
- **成交量自定义着色与空心柱**：`SetVolumeStyleFunc(fn VolumeStyleFunc)` 允许按单根 K 线上下文（`VolumeBarContext`：索引、OHLCV、前一根成交量）返回自定义填充/描边颜色与空心模式（`VolumeBarStyle{Color, Hollow}`）；传 `nil` 恢复默认 3 色批量零开销快路径。
- **K 线事件标记层（Bar Markers）**：提供 `SetMarkers(markers []BarMarker)`、`ClearMarkers()`、`Markers()`，支持 `MarkerAboveBar` / `MarkerBelowBar` / `MarkerInBar` 与 `MarkerArrowUp` / `MarkerArrowDown` / `MarkerCircle` / `MarkerSquare` / `MarkerText`，可独立挂载至 `PricePane`、`VolumePane` 或任意自定义附图窗格；单序列上限 `4096` 条，同时间戳同侧自动堆叠，复用现有 `drawings` 画布渲染（无标记时零额外节点，仅当可见末根存在标记时按需订阅 `tailRevision`）。`SetSeries` 自动清空标记，`RemovePane` 自动清理该窗格标记。

## v0.5 专业画线工具、磁铁吸附、测距尺与撤销重做

- **OHLC 磁铁吸附**：`SetMagnetMode(MagnetOff | MagnetWeak | MagnetStrong)` / `MagnetMode()` 控制主图锚点吸附。弱磁铁在 `<= 16 pt` 半径内吸附当前 K 线的 `Open/High/Low/Close`，强磁铁强制吸附最近 OHLC 价位；按住 `Ctrl` 临时反转吸附模式（弱/强 ↔ 关闭，关闭 → 弱吸附）。仅在绘制、拖动端点或测距时启用，空闲悬停零探测开销。
- **价格 / 时间区间测距尺**：`BeginMeasure()`、`CancelMeasure()`、`MeasureActive()` 与 `MeasureResult() (MeasureStats, bool)` 提供两次点击区间测量（两击之间允许拖动画布平移视窗），实时与落点后显示价差、涨跌幅（%）、K 线柱数、时间跨度与区间成交量汇总，并适配对数 / 百分比价格轴。与 `BoxZoom` 及画线工具三向互斥，`Esc` 按层级依次退出当前工具 / 测距 / 选中状态。
- **扩展画线工具与视觉增强**：新增 `HorizontalRay`（单点向右无限延伸）、`ParallelChannel`（三点平行通道，带视窗裁剪半透明填充与对数轴像素平移）和 `TextAnnotation`（经 `BeginTextDrawing(text)` 放置，支持命中选择与拖动）；`Rectangle` 增加半透明区域填充，`FibonacciRetracement` 增加交替色带填充及对数轴几何比例价位标签。
- **单图样式、锁定与显隐**：通过 `DrawingStyle{Color, FillColor, FillAlpha, LineWidth, Dashed, Locked, Hidden}` 与 `UpdateDrawingStyle`、`UpdateDrawingText`、`SetDrawingLocked`、`SetDrawingHidden` 独立调整单条画线。`DrawingDocument.Version` 保持 `1`，新增 JSON 字段均带 `omitempty` 以兼容既有文档；锁定图形禁止拖动与删除但可点击解锁，隐藏图形不渲染、不参与命中且不污染坐标轴范围。
- **画线撤销 / 重做**：提供 `CanUndoDrawing()`、`CanRedoDrawing()`、`UndoDrawing()`、`RedoDrawing()`，并在画布聚焦时响应 `Ctrl/Meta+Z` 与 `Ctrl/Meta+Y` / `Ctrl/Meta+Shift+Z`。内置 100 步有界历史栈，拖拽平移或调整端点在松手后合并为单次历史记录；更换为不同品种/周期的 `SetSeries` 清空旧画线及其历史；同序列 `SetSeries` 和 `SetData` 保留画线及撤销历史。`RestoreDrawings` 替换画线时记录为一个可撤销操作，`RemovePane` 同步清理对应窗格的历史条目。

## v0.6 信息框模式、多图表联动与快照导出

- **信息框三态切换**：`SetTooltipMode(TooltipFloating | TooltipFixed | TooltipHidden)` / `TooltipMode()`（非法模式返回 `ErrTooltipMode`）。`TooltipFloating` 保持默认随光标 5 行提示框；`TooltipFixed` 通过 `core.Dynamic` 按需在主图顶部 `y=4, h=16 pt` 渲染单行 OHLCV + 涨跌幅信息条（离开图表自动回落最新一根，与 `PaneLegendsVisible(true)` 自动避让）；`TooltipHidden` 隐藏内置 OHLCV 框并收紧浮动指标读数位置。
- **多图表联动（`SyncGroup`）**：`NewSyncGroup(SyncOptions{Crosshair, TimeRange})` 创建同线程联动控制器，`Add(c)` / `Remove(c)` / `Charts()` 管理最多 8 个独立图表（同组重复加入幂等返回 `nil`，跨组加入返回 `ErrSync`），并在图表 `Scope` 卸载时自动解绑。十字光标广播携带 `[ts, nextTS)` 以支持日线 `00:00` ↔ 分钟线 `09:30` 跨周期对齐；历史柱在提供标准 `Series.Interval` 时按标称周期上限截断以避开周末与午休空档，最新粗周期可调用 `c.SetSyncLatestBarEnd(unixMillis)` 声明右开区间上界（0 清除，追加新数据柱或替换历史会使其失效）；未声明且无标准周期时仅精确匹配末根时间戳。远程态仅绘制竖线、底部时间浮标、动态图例与 `TooltipFixed`，不触发目标图底图重录。`Chart.Crosshair()` 仍仅反映本地悬停，源端远程同步时间戳通过 `SyncedTimestamp() (int64, bool)` 查询（不保证目标存在可见匹配）。在 `core.Dynamic` 中动态挂载联动副图时，需用 `core.Untracked(sc, ...)` 包裹初始化配置。
- **纯 Go 离屏快照导出**：`ExportImage(opts ExportOptions) (*image.RGBA, error)` 与 `ExportPNG(w io.Writer, opts ExportOptions) error` 使用纯 Go 零 CGO 光栅器按独立 `Viewport` 副本离屏渲染完整图层（支持未挂载图表、对数/百分比轴、分时面积与高 DPI `PixelRatio`（`0` 与 `(0,1)` 回落 `1.0`，负值或 `>3` 或非有限值返回 `ErrExport`；物理像素上限 `16,000,000`，逻辑尺寸夹紧（宽 `[136, 4096]`、高 `[140, 4096]`））），不修改图表任何运行状态。
- **独立模块回归与 API 稳定性**：仓内提供独立 Go Module `examples/external-host`（仅依赖公开包）验证外部宿主集成路径，完整公开 API 与 `v1.0.0` 冻结清单见 [API 稳定性审计](API-STABILITY.md)。

## 场景配方

以下片段运行在 NSGo 引擎线程，`cx` 为图表 Scope，`primary` 为已创建的 `*klinechart.Chart`。

### 有界行情回投

后台生产者只保留最新一根待提交行情；同一时刻最多存在一个排队的 `cx.Post` 回调，图表处理慢时旧值被新值覆盖：

```go
var (
	feedMu  sync.Mutex
	pending *klinechart.Bar
	posted  bool
)

// publish 可在任意 goroutine 调用。
publish := func(bar klinechart.Bar) {
	feedMu.Lock()
	pending = &bar
	if posted {
		feedMu.Unlock()
		return
	}
	posted = true
	feedMu.Unlock()
	cx.Post(func() {
		feedMu.Lock()
		bar := pending
		pending = nil
		posted = false
		feedMu.Unlock()
		if bar == nil {
			return
		}
		if err := primary.UpdateSeries(epoch, *bar); err != nil {
			if errors.Is(err, klinechart.ErrSeries) {
				return // 序列已切换，旧订阅停止调用 publish。
			}
			log.Printf("update series: %v", err)
		}
	})
}
```

### 分页重试

`SetHistoryHandler` 派发单飞请求；宿主在后台取数并用 `fetchPage func(klinechart.Series, int64) ([]klinechart.Bar, bool, error)` 实现重试、超时与取消。失败调用 `FailHistory` 仅解除当前令牌，下一次用户手势或 `RequestHistory()` 会重新发起：

```go
primary.SetHistoryHandler(30, func(req klinechart.HistoryRequest) {
	go func() {
		page, hasMore, err := fetchPage(req.Series, req.EarliestTime)
		cx.Post(func() {
			if err != nil {
				primary.FailHistory(req.RequestID)
				log.Printf("fetch history: %v", err)
				return
			}
			if err := primary.ApplyHistoryPage(req.RequestID, page, hasMore); err != nil {
				if errors.Is(err, klinechart.ErrHistoryRequest) {
					return // 令牌过期、已取消或序列已切换。
				}
				log.Printf("apply history: %v", err)
			}
		})
	}()
})
```

### 指标注册与挂载

注册 ID 与实例 ID 相互独立；单一 `New*` 工厂体系同时支持图表指标与独立计算 DAG（通过 `WithID` / `WithInput` / `Output` 组合上游节点）：

```go
def, err := klinechart.NewEMA(12, 26)
if err != nil {
	log.Printf("indicator definition: %v", err)
} else if err := primary.RegisterIndicator("EMA-HOST", def); err != nil {
	log.Printf("register indicator: %v", err)
} else if err := primary.AddIndicator("ema-host", "EMA-HOST", klinechart.PricePane); err != nil {
	log.Printf("add indicator: %v", err)
}

// 更换参数时移除旧实例并重新注册/挂载：
primary.RemoveIndicator("ema-host")
updated, err := klinechart.NewEMA(20, 40)
if err != nil {
	log.Printf("indicator update definition: %v", err)
} else if err := primary.RegisterIndicator("EMA-HOST", updated); err != nil {
	log.Printf("re-register indicator: %v", err)
} else if err := primary.AddIndicator("ema-host", "EMA-HOST", klinechart.PricePane); err != nil {
	log.Printf("re-add indicator: %v", err)
}
```

### 覆盖层 JSON v2

`OverlayDocument.Version` 固定为 `2`（旧版 `v1` 或缺失 `overlays` 字段均整批拒绝并返回 `ErrInvalidDocument`）。恢复顺序为 `SetSeries`、`AddPane`/`AddAxis`、`RestoreOverlays`；有效恢复计入单步可撤销历史，校验失败保持旧画线不变：

```go
doc := primary.SnapshotOverlays()
raw, err := json.Marshal(doc)
if err != nil {
	log.Printf("snapshot overlays: %v", err)
} else {
	// 宿主将 raw 保存到自己的存储。
	var restored klinechart.OverlayDocument
	if err := json.Unmarshal(raw, &restored); err != nil {
		log.Printf("decode overlays: %v", err)
	} else if err := primary.RestoreOverlays(restored); err != nil {
		log.Printf("restore overlays: %v", err)
	}
}
```

### 联动

`secondary` 为同一引擎线程上的另一图表。`SyncGroup` 最多容纳 8 个图表，重复加入或加入其他组返回 `ErrSync`；粗周期图可声明最新末根的右开区间上界：

```go
group := klinechart.NewSyncGroup(klinechart.SyncOptions{Crosshair: true, TimeRange: true})
if err := group.Add(primary); err != nil {
	log.Printf("sync add primary: %v", err)
}
if err := group.Add(secondary); err != nil {
	log.Printf("sync add secondary: %v", err)
}
// nextDailyOpen 为下一日线开始时间（Unix 毫秒）；0 清除。
primary.SetSyncLatestBarEnd(nextDailyOpen)
```

### 动态挂载

在 `core.Dynamic` 中创建并初始化子图表时使用 `core.Untracked`，避免 `Dynamic` 订阅图表内部信号引起重绘循环：

```go
node := core.Dynamic(func(sc *core.Scope) core.Node {
	return core.Untracked(sc, func() core.Node {
		sub := klinechart.New(sc, klinechart.Options{Height: 240, TestID: "sub"})
		if err := sub.SetTooltipMode(klinechart.TooltipFixed); err != nil {
			log.Printf("tooltip mode: %v", err)
		}
		if _, err := sub.SetSeries(klinechart.Series{Symbol: "SAMPLE", Interval: "1h"}, hourly); err != nil {
			log.Printf("set series: %v", err)
		}
		if err := group.Add(sub); err != nil {
			log.Printf("sync add sub: %v", err)
		}
		return sub.View()
	})
})
```

### 后台编码

`PreparePNG` 在引擎线程记录不可变快照并返回编码函数；编码函数不访问 Chart，可在后台运行，图表随后变化或卸载均不影响结果。同一快照的并发编码串行执行，多次 `PreparePNG` 得到相互独立的快照。`ExportPNG` 与 `ExportImage` 同步在调用线程渲染：

```go
if encode, err := primary.PreparePNG(klinechart.ExportOptions{Width: 1280, Height: 720, PixelRatio: 2}); err != nil {
	log.Printf("prepare png: %v", err) // ErrExport；物理像素不超过 16,000,000。
} else {
	go func() {
		f, err := os.Create("snapshot.png")
		if err != nil {
			log.Printf("create snapshot: %v", err)
			return
		}
		defer f.Close()
		if err := encode(f); err != nil {
			log.Printf("encode png: %v", err)
		}
	}()
}
```

`ExportOptions` 的逻辑尺寸夹紧到宽 `[136, 4096]`、高 `[140, 4096]`；`PixelRatio` 为 `0` 或 `(0, 1)` 时按 `1.0` 处理，负值、`> 3` 或非有限值返回 `ErrExport`。
