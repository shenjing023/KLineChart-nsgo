# 公开 Go API 与兼容性约定

宿主导入根包 `github.com/shenjing023/KLineChart-nsgo` 即可使用全部接口。模块路径保持不带 `/v2`，画线 JSON 的版本单独管理。根包通过类型别名复用 [model](../model/model.go) 的纯值类型。公开边界见 [ADR-0013](adr/0013-public-api-boundary.md) 和 [ADR-0014](adr/0014-model-leaf-single-factory-and-cow-undo.md)。

| 代码版本 | NSGo | 窗格图例 | 画线格式 |
| --- | --- | --- | --- |
| `v1.1.0` | `v0.7.0` | 全局开关 | 版本 2 |
| 当前主干 | [`v0.8.0`](../go.mod) | 全局开关和单窗格开关 | 版本 2 |

## 调用约定

- 每个 `Chart` 调用一次 `View` 挂载。`*Chart` 和 `*SyncGroup` 的所有方法在 NSGo 引擎线程调用。后台 I/O 通过 `core.Scope.Post` 回投。在 `core.Dynamic` 中创建和配置子图表时用 `core.Untracked` 隔离订阅。示例见[接入指南](INTEGRATION.md)。
- `Options` 和 `Theme` 保留可比较性与原字段顺序，分别有 6 和 10 个字段。`Options{}` 默认高度 380 逻辑点、UTC、暗色、价格 2 位小数、实心蜡烛和浮动提示框。`PriceDecimals` 指针可显式指定 0，取值限制在 0 到 12。
- `Bar.Timestamp` 是开盘时间的 Unix 毫秒值。`Range` 使用从零开始的半开区间 `[From, To)`。`PlotPoint` 用图表内的逻辑点表示位置。

## 根包冻结清单

下表按接收者列出公开名称。可在模块根目录运行 `go doc -all .` 查看完整签名、字段和注释，或用 `go doc Chart.SetSeries` 查询单个方法。

### 图表与行情

| 用途 | 类型和常量 | 包函数或 `*Chart` 方法 |
| --- | --- | --- |
| 创建与配置 | `Chart`、`Options`、`Theme` | `New`、`View`、`SetHeight`、`DarkTheme`、`LightTheme`、`Theme`、`SetTheme`、`SetTimezone` |
| 写入 | `Bar` | `Len`、`ValidateData`、`SetData`、`UpdateBar`、`PrependHistory` |
| 序列代次 | `Series` | `Series`、`Generation`、`SetSeries`、`UpdateSeries`、`PrependSeries` |
| 历史分页 | `HistoryRequest`、`HistoryHandler` | `SetHistoryHandler`、`RequestHistory`、`ApplyHistoryPage`、`FailHistory` |
| 价格形态 | `PriceStyle`、`PriceCandles`、`PriceHollow`、`PriceOHLC`、`PriceLine`、`PriceArea` | `PriceStyle`、`SetPriceStyle` |
| 成交量 | `VolumeStyle`、`VolumeStyleFunc` | `SetVolumeStyle` |
| 均线与最新价 | | `DefaultAveragesVisible`、`SetDefaultAveragesVisible`、`AveragePriceLineVisible`、`SetAveragePriceLineVisible`、`LastPriceLineVisible`、`SetLastPriceLineVisible` |
| 图例与光标 | `TooltipMode`、`TooltipFloating`、`TooltipFixed`、`TooltipNone` | `TooltipMode`、`SetTooltipMode`、`CursorAxisBadgesVisible`、`SetCursorAxisBadgesVisible`、`PaneLegendsVisible`、`SetPaneLegendsVisible`、`SetPaneLegendVisible` |
| 标记 | `BarMarker`、`MarkerPosition`、`MarkerAboveBar`、`MarkerBelowBar`、`MarkerShape`、`MarkerArrowUp`、`MarkerArrowDown`、`MarkerCircle`、`MarkerSquare`、`MarkerText` | `SetMarkers` |

- `SetData` 与 `SetSeries` 在整批校验通过后递增代次，重置视窗、手动量程和分页状态。`Series` 的品种或周期改变时还会清空画线、撤销记录和标记。异步行情使用 `SetSeries` 返回的代次写入。
- `UpdateBar` 在时间戳与末根相同时替换末根，时间戳更新时追加一根。前插数据必须全部早于现有首根。失败保留原数据。
- 每次只处理一个分页请求。`ErrHistoryPage` 保留当前请求，宿主可用原 `RequestID` 重交或调用 `FailHistory` 结束请求。
- `SetPaneLegendsVisible` 控制全图。`SetPaneLegendVisible(id, visible)` 单独控制某个窗格，显示时需同时开启全局开关。
- `SetMarkers` 仅保留前 4,096 条。标记不参与量程计算。价格和成交量默认轴分别锚定高低价、量柱顶端与零基线，其他轴从边缘向内布局。同轴同柱同侧的标记堆叠，空间不足时优先显示图形。

### 视窗、窗格与坐标

| 用途 | 类型和常量 | `*Chart` 方法 |
| --- | --- | --- |
| 导航 | `Range` | `VisibleRange`、`FollowingLatest`、`FitAll`、`SetFitAll`、`PanBars`、`ZoomAt`、`ScrollToLatest`、`RightOffsetBars`、`SetRightOffsetBars`、`WheelZoomSensitivity`、`SetWheelZoomSensitivity` |
| 坐标换算 | `DataPoint`、`PlotPoint` | `DataToScreen`、`ScreenToData`、`ScreenToDataOnAxis` |
| 窗格 | `PaneID`、`PaneOptions`、`PricePane`、`VolumePane` | `Panes`、`AddPane`、`RemovePane`、`SetPaneWeight`、`PaneCollapsed`、`SetPaneCollapsed`、`MaximizedPane`、`SetMaximizedPane` |
| 纵轴 | `AxisID`、`DefaultAxis`、`AxisOptions`、`AxisSide`、`AxisRight`、`AxisLeft`、`AxisOverlay`、`ScaleMode`、`ScaleLinear`、`ScaleLog`、`ScalePercent`、`Bounds` | `AddAxis`、`RemoveAxis`、`SetAxisMode`、`SetAxisManualScale` |
| 对比序列 | `SeriesID`、`AlignMode`、`AlignExact`、`AlignFloor` | `AddCompareSeries`、`RemoveCompareSeries` |

删除窗格或轴前需移除关联的数据系列。删除成功后同步清理关联画线、选中状态、标记及相关撤销历史。框选缩放要求横向选区至少 8 逻辑点，且与真实可见数据的交集至少两根，左右拖动结果相同。

### 计算与指标

| 类别 | 名称 |
| --- | --- |
| 创建与数据 | `NewComputeEngine` 返回 `*ComputeEngine`，提供 `Len`、`ReplaceBars`、`PrependBars`、`UpdateBar`、`SetTimezone` |
| 计算图与取值 | `AddNode`、`UpdateNode`、`RemoveNode`、`Acquire`、`Release`、`Value`、`ValueByTime` |
| 节点与依赖 | `ComputeNodeSpec` 的 `WithID`、`WithInput`、`Output`，包函数 `NodeOutput` |
| 输入 | `ComputeInput`、`ComputeInputKind`、`ComputeInputClose`、`ComputeInputOpen`、`ComputeInputHigh`、`ComputeInputLow`、`ComputeInputVolume`、`ComputeInputTypicalPrice`、`ComputeInputNodeOutput` |
| 绘制 | `ComputePlotSpec`、`PlotKind`、`PlotLine`、`PlotHistogram`、`PlotDot` |
| 自定义计算 | `ComputeKernel` 的 `ComputeRange`、`UpdateTail`，`ComputeBarView` 的 `Len`、`Bar`，`ComputeSeriesView` 的 `Len`、`At`，`ComputeOutputWriter` 的 `Set` |
| 指标工厂 | `NewMA`、`NewEMA`、`NewBOLL`、`NewMACD`、`NewRSI`、`NewRSIWilder`、`NewKDJ`、`NewVOLMA`、`NewSAR`、`NewOBV`、`NewCCI`、`NewWR`、`NewATR`、`NewDMI`、`NewVWAP` |
| `*Chart` 方法 | `RegisterIndicator`、`AddIndicator`、`AddIndicatorOnAxis`、`RemoveIndicator`、`IndicatorValue`、`AddComputeNode`、`ComputeValue` |

`WithInput` 只支持可替换的单列输入。对固定输入或多列输入调用后，注册或添加节点时返回 `ErrIndicator`。`Chart.AddComputeNode` 要求非空 ID，禁止使用 `ind:` 和 `__builtin_` 前缀。依赖项可引用使用这些前缀的现有节点，独立引擎允许使用这两个前缀。

### 工具与画线

| 类别 | 名称 |
| --- | --- |
| 工具 | `ToolMode`、`ToolIdle`、`ToolDrawing`、`ToolMeasure`、`ToolBoxZoom`、`MagnetMode`、`MagnetOff`、`MagnetWeak`、`MagnetStrong` |
| `*Chart` 工具方法 | `SetTool`、`ActiveTool`、`ActiveDrawingKind`、`SetMagnetMode`、`MagnetMode`、`CancelMeasure` |
| 数据 | `Anchor`、`Overlay`、`OverlayStyle`、`OverlayDocument`、`OverlayDocumentVersion`、`SnapResult`、`OverlaySegment` |
| 内置种类 | `OverlayHorizontalLine`、`OverlayVerticalLine`、`OverlayTrendLine`、`OverlayRayLine`、`OverlayExtendedLine`、`OverlayHorizontalRay`、`OverlayRectangle`、`OverlayParallelChannel`、`OverlayFibonacciRetracement`、`OverlayTextAnnotation` |
| `*Chart` 画线方法 | `RegisterOverlay`、`AddOverlay`、`UpdateOverlay`、`RemoveOverlay`、`ClearOverlays`、`SelectedOverlay`、`SelectOverlay`、`SnapshotOverlays`、`RestoreOverlays`、`Undo`、`Redo`、`CanUndo`、`CanRedo` |
| `OverlaySpec` | `Kind`、`MinPoints`、`MaxPoints`、`UnboundedTime`、`Paint`、`HitTest`、`ApplyDrag` |
| `OverlayFrame` | `PlotBounds`、`Precision`、`AnchorToScreen`、`ScreenToAnchor`、`DeltaBars`、`ShiftAnchor`、`SnapPoint`、`MeasureTextWidth` |
| `OverlayPainter` | `Save`、`Restore`、`Translate`、`ClipRect`、`FillRects`、`StrokeSegments`、`StrokePolyline`、`FillPolygon`、`RoundRectPanel`、`DrawText` |
| `OverlayRect` | `Right`、`Bottom`、`Empty`、`Contains`、`Intersect` |

工具栏与画线列表可订阅工具、选中项、画线快照及撤销状态查询。移动十字光标不会触发这些订阅。插件整体拖动可调用 `DeltaBars` 计算两点之间的整数柱距，再用 `ShiftAnchor` 平移原锚点。`DeltaBars` 支持全景和未来留白，无效坐标返回 0。

### 多图联动与导出

| 类别 | 名称 |
| --- | --- |
| 联动组 | `NewSyncGroup` 接受 `SyncOptions`，返回 `*SyncGroup`，提供 `Add`、`Remove`、`Charts`、`SyncCrosshair`、`SetSyncCrosshair`、`SyncTimeRange`、`SetSyncTimeRange` |
| `*Chart` 联动方法 | `SyncedTimestamp`、`SetSyncLatestBarEnd` |
| `*Chart` 导出方法 | `ExportImage`、`ExportPNG`、`PreparePNG` 均接受 `ExportOptions` |

- 同组重复 `Add` 幂等。普通时间范围完全超出目标数据时，定位到相应边缘并保留柱距。跨周期光标按源柱半开时间区间匹配，刷新时保留区间两端，未命中或解除联动时清除。
- 导出使用视窗副本，保持屏幕状态。`PreparePNG` 在引擎线程完成录制和文字测量，返回的编码函数可在后台并发调用，图表释放后仍有效。
- 宽高非正时分别沿用当前布局，缺省回退至 1280 × 720，最小为 136 × 140 逻辑点。`PixelRatio` 在 0 到 1 之间时按 1 处理。

## 画线持久化

1. `SnapshotOverlays` 保存 `version`、`symbol`、`interval`、`overlays`。`Anchor` 使用 `Timestamp`、`OffsetBars`、`Value`，偏移范围为 0 到 10,000 根。`Value` 必须有限，绝对值不超过 `1e100`。
2. `RestoreOverlays` 仅接受版本 2。`overlays` 缺失或为 `null` 时拒绝，显式 `[]` 清空画线。图表与文档均指定 `Symbol` 时必须一致，允许跨周期恢复。版本 1 由宿主[迁移](INTEGRATION.md)后再恢复。
3. 恢复前先注册插件并建立目标窗格与轴。空窗格和空轴分别按 `PricePane` 和 `DefaultAxis` 处理。每条画线的 ID 必须唯一，种类已注册，锚点数符合插件约束。样式中的 `LineWidth`、`FillAlpha`、`FontSize` 需为有限值，范围分别为 0 到 64、0 到 1、0 到 128。
4. 任一画线无效时整批拒绝，保持原状态。成功恢复记为一步撤销，空集合覆盖空集合不新增记录。撤销深度上限 200 步，撤销与重做的非活动快照共用 4 MiB 估算预算，超限时先淘汰最早记录，单份超限也会被丢弃。
5. `UpdateOverlay` 和插件 `ApplyDrag` 必须保留 ID、种类以及归一化后的窗格和轴。非法拖动回滚整个手势，忽略后续移动与松手，不增加撤销记录。

图表按当前 `core.Scope` 解析 NSGo 语义色，`Theme()` 保留宿主原值。添加、更新、恢复或拖动画线时，样式颜色解析为 32 位 RGBA 数值后再保存。独立 `ComputeEngine` 的 `AddNode` 和 `UpdateNode` 收到延迟解析的颜色时返回 `ErrIndicator`。

## 错误与上限

使用 `errors.Is` 判断[公开错误](../errors.go)，可识别包装或合并后的错误。

| 错误 | 触发条件 |
| --- | --- |
| `ErrInvalidBar` | OHLCV 含非有限值或绝对值超过 `1e100`，成交量为负，或最高最低价未覆盖开收盘价 |
| `ErrBarOrder` | 时间戳未严格递增，历史页重叠或更新早于末根 |
| `ErrSeries` | 代次为零或过期，对比序列 ID 非法或重复，或形态、提示框、对齐模式无效 |
| `ErrHistoryRequest` | 请求 ID 未知或失效 |
| `ErrHistoryPage` | 有后续页却提交空页，或历史页前插失败 |
| `ErrPane` | 窗格 ID 或操作无效、窗格仍被引用，或超过 8 个自定义窗格 |
| `ErrAxis` | 轴 ID、叠加占比或手动量程无效，删除默认轴或仍被引用的轴 |
| `ErrIndicator` | 节点定义、依赖或 ID 无效，存在环，或超过 16 个活动指标实例 |
| `ErrOverlay` | 画线无效、种类或坐标系变更、非空 `Props` 的 JSON 语法错误或超过 16 KiB，或画线超过 512 条 |
| `ErrInvalidDocument` | 画线文档未通过版本、品种或任一画线校验 |
| `ErrSync` | 联动组或图表指针为空、图表已释放、跨组重复加入，或同组超过 8 张图表 |
| `ErrExport` | 写入器为空，布局无效，任一逻辑边长超过 4,096，倍率非有限或超出 0 到 3，或输出超过 16,000,000 物理像素 |

### 宿主光标与点击

`Crosshair() (CrosshairSnapshot, bool)` 按值读取可见柱、OHLCV、图内坐标、来源和独立轴值有效位。远端只提供源柱半开区间；不复制主图价格。`BarAt`、`BarAtTime` 是非订阅式单柱查询；`ViewportState` 可订阅。`OnBarClick(func(BarClick))` 返回幂等解绑函数，仅在本地同柱有效单击时分发。写回请 `Scope.Post` 并重查代次。运行 `go run ./examples/basic -readout` 查看示例。

### 按开盘时间定位

`FocusBar(FocusRequest) (FocusResult,error)` 接收当前代次、开盘毫秒、总跨度、锚点比率、匹配模式及可选 `CursorTarget`。默认 `MatchExact`；`MatchFloor`、`MatchNearest` 不外推，等距取早柱。重复定位成功，`Changed=false`。不传光标时清除旧光标。`SetVisibleTimeRange(gen,fromMS,toMS)` 使用半开区间，并区分匹配和可见索引。`SetCrosshair(gen,openMS,target)` 只作用于已显示的柱；`ClearCrosshair()` 幂等。受手动量程限制时保留请求价但只画时间线。错误可通过 `errors.Is` 检查 `ErrSeries`、`ErrNavigation`、`ErrNotReady`、`ErrRangeNotLoaded`、`ErrBarNotFound`、`ErrAxis`；失败不发布状态。
