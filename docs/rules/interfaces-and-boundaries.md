# 接口类型与模块边界

> 适用场景：修改或新增公开类型/方法、调整 `internal/chartcore` 内部接口、处理错误 Sentinel、跨线程投递或持久化结构时加载。完整逐方法冻结清单见 [docs/API-STABILITY.md](../API-STABILITY.md)。

## 1. 三层架构与依赖方向（单向禁止回环）

```text
宿主应用 (examples/workstation, examples/basic, examples/external-host, cmd/winbench)
        │  仅允许依赖公开根包
        ▼
根包 klinechart (chart.go, render*.go, overlays.go, sync.go, export.go, ...)
        │  负责 NSGo 适配、Signal/Memo 编排、手势、绘制与公开 API
        ▼
内部内核 internal/chartcore (store.go, viewport.go, geometry.go, ticks.go, indicator.go)
        │  纯 Go 标准库，零外部依赖
```

### 跨层硬性约束
1. `internal/chartcore` **不知道** NSGo、`core.Color`、`core.Points`、鼠标事件、皮肤、画线或字体；全部坐标计算使用 `float64` 逻辑点与 `int64` Unix 毫秒时间戳。
2. `klinechart` 根包将底层高频值类型以类型别名暴露（`type Bar = chartcore.Bar`、`type Range = chartcore.Range`、`type IndicatorInput = chartcore.IndicatorInput`），避免跨层拷贝；但不暴露 `Store`、`Viewport`、`Geometry`、`PriceScale` 等内部可变状态机。
3. 宿主应用只通过 `*Chart` 与 `*SyncGroup` 方法交互，不持有内部切片引用，也不假设底层 Canvas 节点树细节（测试除外）。

## 2. 内部内核契约（`internal/chartcore`）

| 模块文件 | 核心导出类型 / 函数 | 职责与不变式 |
| --- | --- | --- |
| `store.go` | `Bar`, `Store`, `Validate`, `AveragePeriods`, `Finite`, `ErrInvalidBar`, `ErrBarOrder` | 持有拷贝后的 `bars` 与内置 `MA5/10/20` 缓存；通过 `head` 前缀预留（`max(256, rows/8)`）摊薄 `Prepend` 拷贝成本；`Replace`/`Prepend`/`Update` 先校验后提交，失败不改旧状态；`Index`/`FloorIndex` 提供 $O(\log N)$ 二分查找。 |
| `viewport.go` | `Range`, `Viewport`, `Projection` | 维护连续序号坐标 `left`、柱距 `space ∈ [2, 36]`、`rightOffset ∈ [0, 200]` 与显式 `follow` 状态。`Projection` 为只读快照，提供 `X(u)`、`U(x)`、`Center(i)`、`Visible()`（半开区间 `[From, To)`）、`Pick(x)`、`Slice(left, w)`。 |
| `geometry.go` | `Pane`, `PaneBounds`, `LayoutConfig`, `Geometry`, `PriceScale`, `PlotWidth`, `LayoutPanesConfig`, `VisibleScales` | 计算主图、成交量、自定义窗格的布局矩形及 `ScaleModeLinear` / `ScaleModeLog` / `ScaleModePercent` 纵轴映射；`PriceScale.Y` 与 `ValueAt` 在非退化区间互逆误差 `≤ 1e-9`。 |
| `ticks.go` | `PriceTicks` | 按线性/对数/百分比三种模式生成最多 5 个可读价格刻度，无堆分配（返回 `[5]float64`）。 |
| `indicator.go` | `IndicatorInput`, `Calculator`, `IndicatorSeries`, `NewIndicatorSeries` | 管理单指标缓存与状态数组；无状态指标前插仅重算受影响前缀，有状态（`state > 0`）指标前插全量重算；末根更新/追加始终 $O(1)$ 单行计算。 |

## 3. 根包公开类型与接口契约（`klinechart`）

### 3.1 入口与配置值类型
- **核心实体**：`*Chart`（单挂载点独占，禁止同一 `*Chart` 挂载两次）、`*SyncGroup`（跨图联动协调器）。
- **值配置结构**：`Options`、`Theme`、`Series`、`PaneOptions`、`ExportOptions`、`SyncOptions`、`DrawingStyle`、`Drawing`、`DrawingDocument`、`BarMarker`、`MeasureStats`、`CrosshairState`、`HistoryRequest`、`DataPoint`、`PlotPoint`。
- **函数回调接口**：
  - `SetHistoryHandler(triggerBars int, fn func(HistoryRequest))`：在 NSGo 引擎线程同步派发，回调内必须立即返回并将 I/O 放后台，通过 `Scope.Post` 调 `ApplyHistoryPage` / `FailHistory`。
  - `IndicatorDefinition.Calculate func(input IndicatorInput, values, state []float64)`：纯计算回调，严禁 I/O、修改 `*Chart` 或跨 goroutine 共享可变闭包状态；未就绪点写入 `math.NaN()`。
  - `VolumeStyleFunc func(VolumeBarContext) VolumeBarStyle`：纯样式映射回调；传 `nil` 恢复零开销 3 色合批快路径。

### 3.2 强类型枚举契约
- `PriceStyle`：`PriceCandles` / `PriceHollow` / `PriceOHLC` / `PriceLine` / `PriceArea`（带 `Valid() bool`）
- `PriceScaleMode`：`ScaleLinear` / `ScaleLog` / `ScalePercent`
- `PaneID`：`PricePane ("price")` / `VolumePane ("volume")` / 自定义非空 ID
- `PlotKind`：`PlotLine` / `PlotHistogram` / `PlotDot`
- `MarkerPosition` / `MarkerShape`：`MarkerAboveBar`/`MarkerBelowBar`/`MarkerInBar`；`MarkerArrowUp`/`MarkerArrowDown`/`MarkerCircle`/`MarkerSquare`/`MarkerText`
- `DrawingKind`（10 种）：`HorizontalLine` / `TrendLine` / `VerticalLine` / `Rectangle` / `FibonacciRetracement` / `RayLine` / `StraightLine` / `HorizontalRay` / `ParallelChannel` / `TextAnnotation`
- `MagnetMode`：`MagnetOff` / `MagnetWeak` / `MagnetStrong`
- `TooltipMode`：`TooltipFloating` / `TooltipFixed` / `TooltipHidden`（带 `Valid() bool`）

### 3.3 15 个统一错误 Sentinel（必须支持 `errors.Is`）
`ErrInvalidBar`、`ErrBarOrder`、`ErrSeries`、`ErrHistoryPage`、`ErrHistoryRequest`、`ErrPane`、`ErrIndicator`、`ErrDrawing`、`ErrMarker`、`ErrPriceStyle`、`ErrScaleMode`、`ErrMagnet`、`ErrTooltipMode`、`ErrSync`、`ErrExport`。
- 禁止用裸字符串 `fmt.Errorf("...")` 替代对应 Sentinel；如需附带上下文，必须用 `%w` 包装 Sentinel。

### 3.4 硬性资源与容量边界（防止内存/帧率失控）

| 维度 | 硬性上限 | 超限行为 |
| --- | --- | --- |
| 自定义窗格数（不含 `price`/`volume`） | `8` | 返回 `ErrPane` |
| 活动指标实例数 | `16` | 返回 `ErrIndicator` |
| 单序列画线数 | `512` | 返回 `ErrDrawing` |
| 画线撤销/重做历史栈 | `100` 步 | 自动丢弃最早条目 |
| 单序列 K 线标记数 | `4096` | 返回 `ErrMarker` |
| `SyncGroup` 图表数 | `8` | 返回 `ErrSync` |
| 离屏导出逻辑宽高 / 倍率 / 物理像素 | 宽 `[136, 4096]`、高 `[140, 4096]` / `0` 与 `(0,1)` 回落 `1.0`，负值或 `>3` 或非有限值拒绝 / `16,000,000 px` | 返回 `ErrExport` |
| 右侧留白 `RightOffsetBars` | `[0, 200]` | 自动夹紧 |
| 滚轮灵敏度 `WheelZoomSensitivity` | `[0.25, 4.0]` | 自动夹紧 |
| 单 Bar 数值绝对值 | `1e100`（且必须 `Finite`） | 返回 `ErrInvalidBar` |

## 4. 零值、线程、所有权与持久化边界

1. **切片所有权**：`SetData` / `PrependHistory` / `SetMarkers` / `RestoreDrawings` 均防御性拷贝输入；`Panes()` / `Markers()` / `Charts()` / `SnapshotDrawings()` 返回副本，外部修改不影响内核。
2. **零值安全**：`Options{}` 默认 `Height=380`、`Timezone=UTC`、`Theme=DarkTheme()`、`PriceDecimals=2`；`ExportOptions{}` 默认使用当前布局尺寸（未布局回落 `1280×720`）、`PixelRatio=1.0`。
3. **代次与单飞语义**：`SetSeries` 校验通过才递增 `generation`；切换不同 `Symbol` 或 `Interval` 自动清空画线、撤销栈、标记并作废在途 `HistoryRequest`；刷新同 `Series` 保留画线。
4. **JSON `v1` 持久化**：`DrawingDocument.Version == 1`，新增可选字段必须带 `omitempty`；未知版本、未知 `DrawingKind`、跨品种或缺失窗格时整批原子拒绝。
5. **非目标边界**：不内置网络拉取、行情协议、复权、休市日历、周期聚合、交易下单或配置弹窗 UI。
