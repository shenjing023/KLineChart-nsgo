# 公共 Go API 稳定性与 M4 冻结清单

本文档梳理内核重构完成后根包 `github.com/shenjing023/KLineChart-nsgo` 的全部公开 Go API、12 个统一错误 Sentinel、资源上限、零值与线程契约，以及 Version 2 `OverlayDocument` 持久化语义。

## 1. 模块口径与版本策略

- **模块路径**：保持 `module github.com/shenjing023/KLineChart-nsgo`（不加 `/v2` 后缀，不发布 `v2.0.0` Git 标签，详见 [ADR-0008](adr/0008-refactor-scope-and-overlay-document-schema.md) 与 [ADR-0013](adr/0013-public-api-boundary.md)）。外部宿主按主干目标提交 SHA、伪版本或本地 `replace` 消费。
- **公开边界与零拷贝值叶子包**：纯值结构与枚举收敛于零第三方依赖公开叶子包 `github.com/shenjing023/KLineChart-nsgo/model`，根包 `github.com/shenjing023/KLineChart-nsgo` 通过 Go 类型别名（`type Bar = model.Bar` 等）零拷贝透出全部值类型与常量（详见 [ADR-0014](adr/0014-model-leaf-single-factory-and-cow-undo.md)）。外部宿主仅导入根包即可使用完整公开 API，零接触 `internal/*`。`Options`（6 字段）与 `Theme`（10 字段）保持值可比较性与各自既有位置布局。

## 2. 公开 API 清单（按职责分组）

### 2.1 图表生命周期、外观与基础配置
- 构造与挂载：`New(cx *core.Scope, options Options) *Chart`、`(*Chart).View() core.Node`、`(*Chart).SetHeight(h float64)`、`(*Chart).Len() int`
- 主题与时区：`Theme`、`DarkTheme()`、`LightTheme()`、`(*Chart).Theme() Theme`、`(*Chart).SetTheme(t Theme)`、`(*Chart).SetTimezone(loc *time.Location)`
- 价格形态：`PriceStyle`（`PriceCandles` / `PriceHollow` / `PriceOHLC` / `PriceLine` / `PriceArea`）、`(*Chart).PriceStyle() PriceStyle`、`(*Chart).SetPriceStyle(style PriceStyle) error`
- 辅助显示：`(*Chart).DefaultAveragesVisible()` / `SetDefaultAveragesVisible(bool)`、`(*Chart).AveragePriceLineVisible()` / `SetAveragePriceLineVisible(bool)`、`(*Chart).LastPriceLineVisible()` / `SetLastPriceLineVisible(bool)`、`(*Chart).PaneLegendsVisible()` / `SetPaneLegendsVisible(bool)`、`(*Chart).CursorAxisBadgesVisible()` / `SetCursorAxisBadgesVisible(bool)`
- 信息框模式：`TooltipMode`（`TooltipFloating` / `TooltipFixed` / `TooltipNone`）、`(*Chart).TooltipMode() TooltipMode`、`(*Chart).SetTooltipMode(mode TooltipMode) error`
- 成交量与标记：`VolumeStyle`、`VolumeStyleFunc`、`(*Chart).SetVolumeStyle(fn VolumeStyleFunc)`、`BarMarker`、`MarkerPosition`、`MarkerShape`、`(*Chart).SetMarkers(items []BarMarker)`

### 2.2 行情数据、序列代次与历史分页
- 校验与写入：`Bar`、`Range`、`Series`、`ValidateData(bars []Bar) error`、`(*Chart).SetData(bars []Bar) error`、`(*Chart).PrependHistory(bars []Bar) error`、`(*Chart).UpdateBar(b Bar) error`
- 代次安全写入：`(*Chart).Series() Series`、`(*Chart).Generation() uint64`、`(*Chart).SetSeries(meta Series, bars []Bar) (uint64, error)`、`(*Chart).UpdateSeries(gen uint64, b Bar) error`、`(*Chart).PrependSeries(gen uint64, bars []Bar) error`
- 单飞历史分页：`HistoryRequest`、`HistoryHandler`、`(*Chart).SetHistoryHandler(thresholdBars int, fn HistoryHandler)`、`(*Chart).RequestHistory() bool`、`(*Chart).ApplyHistoryPage(requestID uint64, bars []Bar, hasMore bool) error`、`(*Chart).FailHistory(requestID uint64) error`

### 2.3 视窗、全景 `FitAll`、多窗格与双 Y 轴
- 视窗导航：`(*Chart).VisibleRange() Range`、`(*Chart).FollowingLatest() bool`、`(*Chart).FitAll() bool`、`(*Chart).SetFitAll(enabled bool)`、`(*Chart).PanBars(delta int)`、`(*Chart).ZoomAt(bars int, anchor float64)`、`(*Chart).ScrollToLatest()`、`(*Chart).RightOffsetBars() float64`、`(*Chart).SetRightOffsetBars(bars float64)`、`(*Chart).WheelZoomSensitivity() float64`、`(*Chart).SetWheelZoomSensitivity(factor float64)`
- 坐标映射：`DataPoint`（支持未来留白 `OffsetBars` 与 `Axis`）、`PlotPoint`、`(*Chart).DataToScreen(DataPoint) (PlotPoint, bool)`、`(*Chart).ScreenToData(PlotPoint) (DataPoint, bool)`、`(*Chart).ScreenToDataOnAxis(PlotPoint, AxisID) (DataPoint, bool)`
- 窗格与多轴：`PaneID`（`PricePane` / `VolumePane`）、`AxisID`（`DefaultAxis`）、`AxisSide`（`AxisRight` / `AxisLeft` / `AxisOverlay`）、`ScaleMode`（`ScaleLinear` / `ScaleLog` / `ScalePercent`）、`Bounds`、`PaneOptions`、`AxisOptions`、`(*Chart).Panes() []PaneOptions`、`(*Chart).AddPane(PaneOptions) error`、`(*Chart).RemovePane(PaneID) error`、`(*Chart).SetPaneWeight(PaneID, float64) error`、`(*Chart).PaneCollapsed(PaneID) bool`、`(*Chart).SetPaneCollapsed(PaneID, bool) error`、`(*Chart).MaximizedPane() PaneID`、`(*Chart).SetMaximizedPane(PaneID) error`、`(*Chart).AddAxis(PaneID, AxisOptions) error`、`(*Chart).RemoveAxis(PaneID, AxisID) error`、`(*Chart).SetAxisMode(PaneID, AxisID, ScaleMode) error`、`(*Chart).SetAxisManualScale(PaneID, AxisID, *Bounds) error`
- 跨标的对比：`SeriesID`、`AlignMode`（`AlignExact` / `AlignFloor`）、`(*Chart).AddCompareSeries(id SeriesID, pane PaneID, axis AxisID, align AlignMode, color core.Color, label string, bars []Bar) error`、`(*Chart).RemoveCompareSeries(id SeriesID) bool`

### 2.4 统一计算 DAG 与指标扩展
- 独立引擎与自定义节点：`ComputeEngine`、`NewComputeEngine`、`ComputeInputKind`、`ComputeInput`、`NodeOutput`、`PlotKind`、`ComputePlotSpec`、`ComputeBarView`、`ComputeSeriesView`、`ComputeOutputWriter`、`ComputeKernel`、`ComputeNodeSpec`（含值语义方法 `WithID`/`WithInput`/`Output`）
- 单一指标工厂与图表挂载：`NewMA`、`NewEMA`、`NewBOLL`、`NewMACD`、`NewRSI`、`NewRSIWilder`、`NewKDJ`、`NewVOLMA`、`NewSAR`、`NewOBV`、`NewCCI`、`NewWR`、`NewATR`、`NewDMI`、`NewVWAP`、`(*Chart).RegisterIndicator`、`(*Chart).AddIndicator`、`(*Chart).AddIndicatorOnAxis`、`(*Chart).RemoveIndicator`、`(*Chart).IndicatorValue`、`(*Chart).AddComputeNode`、`(*Chart).ComputeValue`（对固定 OHLCV 输入的指标调用 `WithInput` 会在注册或加入 DAG 时返回 `ErrIndicator`；图表直接注册节点的 ID 不得为空或以 `ind:`、`__builtin_` 开头，非法注册返回 `ErrIndicator` 且不改变既有状态。宿主应迁移此前占用保留前缀的注册名及依赖引用；合法上游引用与独立 `ComputeEngine` 的名称不受此限制）

- 独立引擎方法：`Len`、`ReplaceBars`、`PrependBars`、`UpdateBar`、`AddNode`、`UpdateNode`、`RemoveNode`、`Acquire`、`Release`、`SetTimezone`、`Value`、`ValueByTime`。

### 2.5 正交工具、开放覆盖层插件与 Version 2 持久化
- 插件接口与值类型：`Anchor`、`OverlayStyle`、`Overlay`、`OverlayDocument`（`OverlayDocumentVersion = 2`）、`SnapResult`、`OverlayRect`、`OverlaySegment`、`OverlayPainter`、`OverlayFrame`（含 `PlotBounds`/`Precision`/`AnchorToScreen`/`ScreenToAnchor`/`DeltaBars`/`ShiftAnchor`/`SnapPoint`/`MeasureTextWidth`）、`OverlaySpec`
- 10 种内置常量：`OverlayHorizontalLine`、`OverlayVerticalLine`、`OverlayTrendLine`、`OverlayRayLine`、`OverlayExtendedLine`、`OverlayHorizontalRay`、`OverlayRectangle`、`OverlayParallelChannel`、`OverlayFibonacciRetracement`、`OverlayTextAnnotation`
- 覆盖层与工具操作：`ToolMode`（`ToolIdle` / `ToolDrawing` / `ToolMeasure` / `ToolBoxZoom`）、`MagnetMode`（`MagnetOff` / `MagnetWeak` / `MagnetStrong`）、`(*Chart).RegisterOverlay`、`(*Chart).AddOverlay`、`(*Chart).UpdateOverlay`、`(*Chart).RemoveOverlay`、`(*Chart).ClearOverlays`、`(*Chart).SelectedOverlay`、`(*Chart).SelectOverlay`、`(*Chart).SnapshotOverlays`、`(*Chart).RestoreOverlays`、`(*Chart).Undo`、`(*Chart).Redo`、`(*Chart).CanUndo`、`(*Chart).CanRedo`、`(*Chart).SetTool`、`(*Chart).ActiveTool`、`(*Chart).ActiveDrawingKind`、`(*Chart).SetMagnetMode`、`(*Chart).MagnetMode`、`(*Chart).CancelMeasure`

- `DeltaBars(startPt, curPt PlotPoint) int` 返回相同投影下的整数槽位差（含未来留白、全景），无效坐标返回零；插件整图拖动通过 `ShiftAnchor` 移动初始锚点，保持 ID、Kind、Pane、Axis 不变。
- 框选缩放按绘图区内至少 8 逻辑点的横向选区与真实可见数据的交集执行；交集不足两根不缩放，左右拖动结果一致。

### 2.6 多图联动与纯 Go PNG 导出
- 联动组：`SyncOptions`、`SyncGroup`、`NewSyncGroup`、`(*SyncGroup).Add`、`(*SyncGroup).Remove`、`(*SyncGroup).Charts`、`(*SyncGroup).SyncCrosshair`、`(*SyncGroup).SetSyncCrosshair`、`(*SyncGroup).SyncTimeRange`、`(*SyncGroup).SetSyncTimeRange`、`(*Chart).SyncedTimestamp`、`(*Chart).SetSyncLatestBarEnd`
- 普通联动范围完全越出目标历史时，定位相应历史边缘并保留正常柱距；同周期全景联动不变。
- 跨周期光标接收端保留源时间半开区间的两端，数据和布局刷新不会截断其右界；未命中或解除联动后清除。
- 离屏导出：`ExportOptions`、`(*Chart).ExportImage`、`(*Chart).ExportPNG`、`(*Chart).PreparePNG`

## 3. 12 个统一错误 Sentinel

| Sentinel | 触发场景 |
| --- | --- |
| `ErrInvalidBar` | OHLCV 含 NaN/Inf、超过量级上限、High/Low 倒挂或负成交量 |
| `ErrBarOrder` | 时间戳未严格升序、前插不早于首根或更新早于末根 |
| `ErrSeries` | 过期序列代次、重复对比序列 ID 或非法形态/模式 |
| `ErrHistoryRequest` | 未知或已过期的历史分页 `RequestID` |
| `ErrHistoryPage` | 非终页空批次或历史页校验失败 |
| `ErrPane` | 非法/重复/保留/非空/未知窗格 ID，或超过 8 个自定义窗格 |
| `ErrAxis` | 非法/重复/默认不可删/被引用/未知轴 ID，或非法叠加占比/手工量程 |
| `ErrIndicator` | 非法节点定义、环依赖、重复/未知 ID，或超过 16 个活动指标 |
| `ErrOverlay` | 非法覆盖层、未知种类、更改既有覆盖层种类或跨 `(Pane, Axis)` 原地变更、非法 `Props` JSON/超 16 KiB、超 512 条上限 |
| `ErrExport` | `nil` writer、越界逻辑尺寸/倍率，或总物理像素超 `16,000,000 px` |
| `ErrSync` | `nil`/已释放/跨组重复图表，或超过 8 图上限 |
| `ErrInvalidDocument` | `Version != 2`（含旧版 `v1`）、跨品种、缺窗格/轴、越界 `OffsetBars` 或畸形内容 |

## 4. 线程、信号隔离与持久化契约

1. **单线程引擎契约**：所有 `*Chart` 与 `*SyncGroup` 方法仅在 NSGo 引擎线程调用；后台行情与历史分页通过 `core.Scope.Post` 回投；`PreparePNG` 在引擎线程录制不可变 `gfx.Tape` 后返回的编码闭包可在任意后台 goroutine 并发执行且不持有 `*core.Scope`。
2. **动态挂载隔离**：在 `core.Dynamic` 中创建/配置子 `*Chart` 时必须包裹 `core.Untracked`。
3. **分层信号与挂载门控隔离**：高频渲染修订直连按层拆分的画布信号（`baseRev`/`tailRev`/`lastPriceRev`/`chromeRev`/`overlayRev`/`measureRev`/`interactUIRev`/`cursorRev`），可选图层挂载状态统一在 `Chart.commit()` 末尾同步至 6 路布尔信号；宿主工具栏与画线列表查询仅订阅低频 `toolRev` 与 `overlayMetaRev`，平移、悬停与十字线移动不触发宿主工具栏重建。
4. **Version 2 原子恢复、不可变撤销与窗格级联清理**：`RestoreOverlays` 仅接受 `Version == 2` 且 `Overlays != nil`（显式空切片 `[]` 清空现有画线，缺失 `overlays` 字段返回 `ErrInvalidDocument`）；跨品种文档整批拒绝，同品种跨周期文档允许共享恢复；任一校验失败整批原子拒绝并保持现有画线不变。撤销栈采用 CoW 不可变切片快照（上限 200 步与 4 MiB 堆预算），有效 `RestoreOverlays` 计入单步可撤销记录（空覆盖空保持幂等），`UpdateOverlay` 禁止更改既有覆盖层种类及归一化后的 `(Pane, Axis)`（返回 `ErrOverlay`）。插件 `ApplyDrag` 必须保持起始覆盖层的 ID、种类、窗格及轴；非法结果回滚该次完整拖动，不产生撤销记录，剩余移动与松手被吸收。空轴与默认轴等价。`RemovePane` 与 `RemoveAxis` 在存在活跃数据系列时返回 `ErrPane`/`ErrAxis`，移除成功后级联清理该窗格或轴上的覆盖层、选中态、标记及对应撤销历史。`SyncGroup.Add` 对同一组重复加入保持幂等，跨组加入返回 `ErrSync`。

覆盖层撤销/重做的 4 MiB 非活动历史快照预算在每次状态转换后强制检查；超限先驱逐最早条目，单个超过预算的非活动快照也会被丢弃。

**颜色解析契约**：公开入口接收的 `core.Color` 支持字面量与 NSGo 语义色（`core.ColorBackground`、`core.ColorAccent`、`core.CurrentColor`、`color-mix()` 等）；图表在 `*core.Scope` 上将延迟色解析为具体 32 位 RGBA 后进入内部渲染，`Theme()` 保留宿主传入的原值。覆盖层在 `AddOverlay`、`UpdateOverlay`、`RestoreOverlays` 与插件 `ApplyDrag` 时解析为字面量，`SnapshotOverlays()` 与 `OverlayDocument` 只含解析后的 32 位颜色数值（与旧版字面量兼容）。独立 `ComputeEngine` 没有 `*core.Scope`，`AddNode`/`UpdateNode` 收到延迟色时返回 `ErrIndicator`。

标记显示契约：`BarMarker` 不参与量程计算。主图默认轴锚定 High/Low，成交量默认轴锚定量柱顶端/零基线，其他轴从目标轴边缘向内布局。同轴同柱同侧堆叠；投影偏移无法容纳最小图形/纯文字时允许贴边向内堆叠，两侧共边时避免复合重叠；空间不足优先显示图形，纯文字仅在可读范围显示，不改写原始数据。

旧版 v1 文档须由宿主先完整转换并验证，再保存新版；具体 kind、锚点、窗格/轴与样式迁移见[接入指南](INTEGRATION.md)。
