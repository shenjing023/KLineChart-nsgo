# 公共 Go API 稳定性审计与 v1.0.0 冻结清单

本文档基于 `v1.0.0` 候选基线（`go doc -all github.com/shenjing023/KLineChart-nsgo`）梳理全部公开 Go API、错误 Sentinel、零值与线程契约及 JSON `v1` 持久化兼容承诺，作为 `v1.0.0` 正式冻结前的审计依据。

## 1. 版本与冻结状态

- **当前版本定位**：`v1.0.0` 候选（核心功能、视觉与交互修复、正式六轮压测及仓内独立模块回归已完成；待独立生产宿主回归后打标签）。
- **v1.0.0 冻结门禁**：在独立维护的生产宿主完成真实历史分页与实盘行情回归，并勾选 [兼容矩阵](COMPATIBILITY.md) 最后一条门禁后，正式冻结 `v1` 公共 API。当前候选已完成 `input.go` GestureBegan 单次派发修复与 `legends.go` 占位符宽度缓存，回归测试与正式六轮压测通过。
- **兼容性策略**：冻结后在 `v1.x` 生命周期内不删除或破坏性修改已导出类型、方法签名、常量值与错误 Sentinel；`Options`、`Theme`、`ExportOptions`、`SyncOptions` 与 `DrawingDocument` 不把“加字段”自动视为兼容：新增字段可能破坏非键控结构体字面量，新增函数、切片或映射字段则可能破坏 `==` 和 map 键用法。公共示例使用键控字面量；保留现有可比较类型的可比较性，优先增加 setter 或独立可选类型。
- **候选 GoDoc 对照（2026-12-23）**：对 `main`（`2d89ce9`）与 `v1.0.0-upgrade` 候选分别执行 `go doc -all .`，导出函数、方法、类型、常量、错误变量与字段签名一致；差异仅为 `ExportOptions.PixelRatio`、`SetTimezone` 与部分错误 Sentinel 的注释补充。`go test -run '^Example'` 覆盖 `ValidateData`（含 `ErrInvalidBar`）、`NewMA`、`NewMACD`、`DrawingDocument` JSON v1、主题与形态枚举。

## 2. 公开 API 清单（按职责分组）

### 2.1 图表生命周期与基础配置
- 构造与挂载：`New(cx *core.Scope, options Options) *Chart`、`(*Chart).View() core.Node`、`(*Chart).SetHeight(height float64) bool`
- 外观与格式：`Theme`、`DarkTheme()`、`LightTheme()`、`(*Chart).SetTheme(theme Theme)`、`(*Chart).SetTimezone(tz *time.Location)`、`(*Chart).SetPriceDecimals(decimals int)`
- 价格形态：`PriceStyle`（`PriceCandles` / `PriceHollow` / `PriceOHLC` / `PriceLine` / `PriceArea`）、`(PriceStyle).Valid() bool`、`(*Chart).PriceStyle() PriceStyle`、`(*Chart).SetPriceStyle(s PriceStyle) error`
- 坐标模式：`PriceScaleMode`（`ScaleLinear` / `ScaleLog` / `ScalePercent`）、`(*Chart).PriceScaleMode() PriceScaleMode`、`(*Chart).SetPriceScaleMode(mode PriceScaleMode) error`
- 辅助显示：`(*Chart).SetDefaultAveragesVisible(bool)` / `DefaultAveragesVisible()`、`(*Chart).SetAveragePriceLineVisible(bool)` / `AveragePriceLineVisible()`、`(*Chart).SetCursorAxisBadgesVisible(bool)` / `CursorAxisBadgesVisible()`、`(*Chart).SetLastPriceLineVisible(bool)` / `LastPriceLineVisible()`、`(*Chart).SetPaneLegendsVisible(bool)` / `PaneLegendsVisible()`

### 2.2 行情数据、序列代次与历史分页
- 数据类型与校验：`Bar`、`Series`、`Range`、`ValidateData(bars []Bar) error`
- 数据写入：`(*Chart).SetData(bars []Bar) error`、`(*Chart).UpdateBar(b Bar) error`、`(*Chart).PrependHistory(bars []Bar) error`
- 代次安全写入：`(*Chart).SetSeries(meta Series, bars []Bar) (uint64, error)`、`(*Chart).CurrentSeries() (Series, uint64)`、`(*Chart).UpdateSeries(generation uint64, b Bar) error`、`(*Chart).PrependSeries(generation uint64, bars []Bar) error`
- 单飞历史分页：`HistoryRequest`、`(*Chart).SetHistoryHandler(triggerBars int, fn func(HistoryRequest))`、`(*Chart).RequestHistory() bool`、`(*Chart).ApplyHistoryPage(requestID uint64, bars []Bar, hasMore bool) error`、`(*Chart).FailHistory(requestID uint64) bool`

### 2.3 视窗、手势与多窗格
- 视窗与坐标：`(*Chart).VisibleRange() Range`、`(*Chart).FollowingLatest() bool`、`(*Chart).ScrollToLatest()`、`(*Chart).PanBars(delta int)`、`(*Chart).ZoomAt(bars int, anchor float64)`、`(*Chart).RightOffsetBars() float64`、`(*Chart).SetRightOffsetBars(bars float64)`、`(*Chart).WheelZoomSensitivity() float64`、`(*Chart).SetWheelZoomSensitivity(factor float64)`、`DataPoint`、`PlotPoint`、`(*Chart).DataToScreen(DataPoint) (PlotPoint, bool)`、`(*Chart).ScreenToData(PlotPoint) (DataPoint, bool)`
- 框选放大：`(*Chart).BeginBoxZoom()`、`(*Chart).CancelBoxZoom() bool`、`(*Chart).BoxZoomActive() bool`
- 窗格管理：`PaneID`（`PricePane` / `VolumePane`）、`PaneOptions`、`(*Chart).AddPane(PaneOptions) error`、`(*Chart).RemovePane(PaneID) error`、`(*Chart).Panes() []PaneOptions`、`(*Chart).PaneWeight(PaneID) (float64, bool)`、`(*Chart).SetPaneWeight(PaneID, float64) error`、`(*Chart).PaneCollapsed(PaneID) bool`、`(*Chart).SetPaneCollapsed(PaneID, bool) error`、`(*Chart).MaximizedPane() PaneID`、`(*Chart).SetMaximizedPane(PaneID) error`、`(*Chart).PaneAutoScale(PaneID) bool`、`(*Chart).ResetPaneScale(PaneID) bool`、`(*Chart).ResetAllPaneScales() bool`

### 2.4 指标、成交量样式与 K 线标记
- 指标定义与注册：`IndicatorDefinition`、`IndicatorInput`、`IndicatorPlot`、`PlotKind`（`PlotLine` / `PlotHistogram` / `PlotDot`）、`(*Chart).RegisterIndicator(id string, def IndicatorDefinition) error`、`(*Chart).UnregisterIndicator(id string) bool`、`(*Chart).RegisteredIndicators() []string`、`(*Chart).AddIndicator(instanceID, definitionID string, pane PaneID) error`、`(*Chart).UpdateIndicator(instanceID string, def IndicatorDefinition) error`、`(*Chart).RemoveIndicator(id string) bool`、`(*Chart).IndicatorValue(instanceID string, timestamp int64, output int) (float64, bool)`
- 参数化工厂：`NewMA`、`NewEMA`、`NewMACD`、`NewBOLL`、`NewRSI`、`NewRSIWilder`、`NewKDJ`、`NewVOLMA`、`NewSAR`、`NewOBV`、`NewCCI`、`NewWR`、`NewATR`、`NewDMI`
- 成交量回调：`VolumeBarContext`、`VolumeBarStyle`、`VolumeStyleFunc`、`(*Chart).SetVolumeStyleFunc(fn VolumeStyleFunc)`
- 事件标记：`BarMarker`、`MarkerPosition`、`MarkerShape`、`(*Chart).SetMarkers(markers []BarMarker) error`、`(*Chart).ClearMarkers()`、`(*Chart).Markers() []BarMarker`

### 2.5 画线工具、磁铁吸附、测距与撤销重做
- 画线与持久化：`Drawing`、`DrawingKind`（10 种）、`DrawingStyle`、`DrawingDocument`、`(*Chart).BeginDrawing(DrawingKind) error`、`(*Chart).BeginTextDrawing(text string) error`、`(*Chart).CancelDrawing() bool`、`(*Chart).AddDrawing(Drawing) error`、`(*Chart).RemoveDrawing(id string) bool`、`(*Chart).DeleteSelectedDrawing() bool`、`(*Chart).SelectedDrawing() string`、`(*Chart).ActiveDrawingTool() DrawingKind`、`(*Chart).UpdateDrawingStyle(id string, style *DrawingStyle) error`、`(*Chart).UpdateDrawingText(id string, text string) error`、`(*Chart).SetDrawingLocked(id string, locked bool) bool`、`(*Chart).SetDrawingHidden(id string, hidden bool) bool`、`(*Chart).SnapshotDrawings() DrawingDocument`、`(*Chart).RestoreDrawings(DrawingDocument) error`
- 撤销/重做：`(*Chart).CanUndoDrawing() bool`、`(*Chart).CanRedoDrawing() bool`、`(*Chart).UndoDrawing() bool`、`(*Chart).RedoDrawing() bool`
- 磁铁与测距：`MagnetMode`（`MagnetOff` / `MagnetWeak` / `MagnetStrong`）、`(*Chart).MagnetMode() MagnetMode`、`(*Chart).SetMagnetMode(MagnetMode) error`、`MeasureStats`、`(*Chart).BeginMeasure()`、`(*Chart).CancelMeasure() bool`、`(*Chart).MeasureActive() bool`、`(*Chart).MeasureResult() (MeasureStats, bool)`

### 2.6 光标提示、多图联动与快照导出（v0.6.0）
- 十字光标与信息框：`CrosshairState`、`(*Chart).Crosshair() (CrosshairState, bool)`、`TooltipMode`（`TooltipFloating` / `TooltipFixed` / `TooltipHidden`）、`(TooltipMode).Valid() bool`、`(*Chart).TooltipMode() TooltipMode`、`(*Chart).SetTooltipMode(TooltipMode) error`
- 多图联动：`SyncOptions`、`SyncGroup`、`NewSyncGroup(SyncOptions) *SyncGroup`、`(*SyncGroup).Add(*Chart) error`、`(*SyncGroup).Remove(*Chart) bool`、`(*SyncGroup).Charts() []*Chart`、`(*SyncGroup).SetSyncCrosshair(bool)` / `SyncCrosshair() bool`、`(*SyncGroup).SetSyncTimeRange(bool)` / `SyncTimeRange() bool`、`(*Chart).SyncedTimestamp() (int64, bool)`、`(*Chart).SetSyncLatestBarEnd(end int64) bool`
- 离屏快照导出：`ExportOptions`、`(*Chart).ExportImage(ExportOptions) (*image.RGBA, error)`、`(*Chart).ExportPNG(io.Writer, ExportOptions) error`、`(*Chart).PreparePNG(ExportOptions) (func(io.Writer) error, error)`

## 3. 统一错误 Sentinel 契约

所有可预期参数/状态错误均通过 `errors.Is` 匹配以下导出变量：

| Sentinel | 触发场景 |
| --- | --- |
| `ErrInvalidBar` | OHLCV 含 NaN/Inf、High < max(O,C)、Low > min(O,C) 或负成交量 |
| `ErrBarOrder` | 批次时间戳未严格升序、前插数据不早于首根或更新时间戳早于末根 |
| `ErrSeries` | 非法 Series 或 `UpdateSeries` / `PrependSeries` 携带过期代次 |
| `ErrHistoryPage` | `ApplyHistoryPage` 提交非终页（`hasMore=true`）的空批次 |
| `ErrHistoryRequest` | `ApplyHistoryPage` 令牌已过期、已取消或非当前请求 |
| `ErrPane` | 非法/重复/保留/非空/未知窗格 ID，或超过 8 个自定义窗格上限 |
| `ErrIndicator` | 非法指标定义/参数、重复/未知 ID，或超过 16 个活动指标上限 |
| `ErrDrawing` | 非法/重复/未知画线、未知版本、缺失窗格，或超过 512 条上限 |
| `ErrMarker` | 非法标记字段、未知窗格，或超过 4096 条上限 |
| `ErrPriceStyle` | `SetPriceStyle` 传入未支持的形态 |
| `ErrScaleMode` | `SetPriceScaleMode` 传入未支持的坐标模式 |
| `ErrMagnet` | `SetMagnetMode` 传入未支持的磁铁模式 |
| `ErrTooltipMode` | `SetTooltipMode` 传入未支持的信息框模式 |
| `ErrSync` | `SyncGroup.Add` 传入 `nil`、重复图表、已绑定其他组的图表或超过 8 图上限 |
| `ErrExport` | `ExportImage` / `ExportPNG` 传入 `nil` writer、越界尺寸/倍率或超出 16M 像素上限 |

## 4. 零值、线程与持久化语义

1. **线程模型**：所有 `*Chart` 与 `*SyncGroup` 方法必须在同一 NSGo 引擎线程调用；后台 goroutine 采集行情或历史页必须经 `core.Scope.Post` 投递回引擎线程。`PreparePNG` 本身也只在引擎线程调用；其返回的独立编码函数不再访问 Chart，可在后台、图表卸载后使用。
2. **动态挂载隔离**：在 `core.Dynamic(func(sc *core.Scope) core.Node)` 中创建并配置子图表时，应将 `chart.New` 及初始 `SetSeries` / `SetTooltipMode` 包裹在 `core.Untracked(sc, ...)` 中，避免 `Dynamic` 订阅图表内部信号引发响应式循环。
3. **零值默认值**：
   - `Options{}`：高度回落默认逻辑高度、`Theme == nil` 使用 `DarkTheme()`、`Timezone == nil` 使用 UTC、`PriceDecimals == nil` 默认 2 位小数；非 nil 时钳制到 `[0,12]`，显式指向 0 表示不显示小数。
   - `ExportOptions{}`：`Width/Height <= 0` 使用当前布局尺寸（未布局回落 `1280×720`），逻辑尺寸夹紧到宽 `[136, 4096]`、高 `[140, 4096]`；`PixelRatio == 0` 使用 `1.0`，`0 < PixelRatio < 1` 回落为 `1.0`，负数、`> 3.0` 或非有限值返回 `ErrExport`；物理像素超过 `16,000,000` 返回 `ErrExport`。默认包含画线/标记/图例/最新价线且不含鼠标十字线。
4. **JSON `v1` 持久化承诺**：`DrawingDocument.Version` 固定为 `1`；扩展字段（如 `DrawingStyle`、`Text`）始终带 `omitempty`，保证旧版文档可无损恢复，未知 `kind` 或未知版本整批原子拒绝。
5. **时区**：`SetTimezone` 同时影响时间轴标签与 VWAP 的自然日边界。切换时区会重置 VWAP 缓存，开启均价线时自动价格量程随之重新计算。

## 5. 防膨胀边界

本仓库明确不内置（在 `v0.6.0` 及后续 `v1.0.0` 中均维持该边界）：
- 联网行情协议、券商交易接口或 API Key 管理；
- 除权除息复权计算、交易所休市日历、K 线周期合成；
- 上游 JavaScript/DOM API 1:1 复刻或复杂弹窗/配置表单 UI；
- 未经实机验证的移动端与 Web 平台支持承诺。

联动时间契约：`SyncedTimestamp` 是从源图收到的时间，不保证目标有可见匹配。最新粗周期可由宿主在引擎线程调用 `SetSyncLatestBarEnd` 明确当前末根右开区间上界（Unix 毫秒）；0 清除，末根被追加或历史替换时自动失效。缺失可靠上界时不把最新粗周期游标误画至前一交易段；不推断交易日历。