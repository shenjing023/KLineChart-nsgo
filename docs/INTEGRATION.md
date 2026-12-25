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
  `VisibleRange`、`FollowingLatest`、`IndicatorValue` 或
  `SelectedOverlay`。坐标方法采用图表局部逻辑点；`DataToScreen` 可能
  返回屏外位置，`ScreenToData` 在未来留白中返回末根时间戳及 `OffsetBars > 0`，不构造虚假时间。

## 窗格、双轴与指标

内置 `PricePane`、`VolumePane` 不可删除。自定义窗格有稳定 ID，各轴独立比例尺并共享 X；高度不足时隐藏末尾额外窗格，恢复高度后复现。主图不可折叠。若窗格或轴仍持有数据系列（指标或对比系列等），`RemovePane` / `RemoveAxis` 返回 `ErrPane` / `ErrAxis`。先移除相关系列，再删除窗格或轴；删除成功后级联清理对应画线、选中态、标记及撤销/重做中孤立条目。仅有画线不阻止显式删除。宿主若只是关闭某个指标或对比显示，应移除数据系列而非隐式删除仍可能被用户画线/撤销历史引用的窗格或轴；可以保留并折叠窗格，恢复显示时复用原坐标空间。工作台保存关闭状态后重启时仅恢复宿主已知的可选空间，再走原子文档验证；独立宿主同样应在恢复文档前建立业务所需的合法坐标空间，而不能绕开未知空间校验。

`AddPane`、`SetPaneWeight`、`SetPaneCollapsed`、`SetMaximizedPane`（空 ID 恢复）管理窗格；`AddAxis` 支持右轴、左轴和叠加轴。以 `SetAxisMode(pane, axis, ScaleLinear | ScaleLog | ScalePercent)` 切换指定轴，数据与画线原始值不变。对数轴在量程含非正值时回退线性；百分比轴以当前基准价格显示涨跌幅。双击坐标轴或调用 `SetAxisManualScale(pane, axis, nil)` 恢复自动量程。通过 `AddCompareSeries` 在指定轴添加对比标的，选择 `AlignExact` 或 `AlignFloor`。

`RegisterIndicator(name, spec)` 注册可复用定义，`AddIndicator(instanceID, name, pane)` 或 `AddIndicatorOnAxis(instanceID, name, pane, axis)` 挂载实例。默认 MA5/10/20 与成交量层不属于宿主注册的实例；`SetDefaultAveragesVisible(false)` 隐藏默认均线。更换挂载参数时先 `RemoveIndicator`，重新注册并挂载。注册名称与实例 ID 独立。

13 个内置定义：EMA、MACD、BOLL、RSI、RSI-WILDER、KDJ、VOL-MA、SAR、OBV、CCI、WR、ATR、DMI。单一 `New*` 工厂支持参数化（如 `NewEMA(12, 26)`、`NewMACD(12, 26, 9)`）；`NewMA` 和 `NewVWAP()` 也可供宿主自行组合。RSI 保留滚动窗口口径，RSI-WILDER 使用 Wilder 平滑；无数据区不填零。

自定义计算使用 `ComputeNodeSpec.Factory` 返回 `ComputeKernel`，实现 `ComputeRange` / `UpdateTail`，通过只读 `ComputeBarView`、`ComputeSeriesView` 和 `ComputeOutputWriter.Set(row, plot, value)` 处理数据。不保存临时调用视图，不在回调执行 I/O 或修改图表；跨线程更新经 `Scope.Post`。声明 `IncrementalPrepend` 须保证窗口或已证明的递推前插一致性。未就绪输出写 `math.NaN()`；`ComputePlotSpec` 可指定颜色、线宽、虚线、`PlotLine`、`PlotHistogram` 或 `PlotDot`。

独立 DAG 用 `NewComputeEngine`、`AddNode`、`UpdateNode`、`Acquire`、`Release`、`ValueByTime`；在图表使用 `AddComputeNode`、`ComputeValue`。节点通过 `WithID`、`WithInput`、`Output` 组合上游，固定 OHLCV 输入指标不支持重新绑定输入。直接图表注册节点的 ID 不可为空或以 `ind:`、`__builtin_` 开头；若旧宿主占用前缀，迁移节点 ID 与所有依赖引用。该限制不禁止引用已有内置节点，也不限制独立 `ComputeEngine` 命名。

## 画线、持久化与宿主迁移

`SetTool(ToolDrawing, OverlayTrendLine)` 或其他内置 kind 启动画线，`SetTool(ToolIdle, "")` 取消工具。水平线、垂直线、水平射线和文字标注为单点，平行通道为三点，其余为两点。使用 `Overlay{ID, Kind, Pane, Axis, Points, Text, Style, Props, Locked, Hidden}` 和 `AddOverlay` 程序化创建；`UpdateOverlay` 调整文本、样式、锁定或显隐，不允许原地更改种类、窗格或轴。插件使用 `RegisterOverlay(OverlaySpec)`，只通过公开 `OverlayPainter` 和 `OverlayFrame` 绘制、命中和编辑。

`SetTool(ToolMeasure, "")` 启动测距，`CancelMeasure()` 取消；`SetTool(ToolBoxZoom, "")` 或 Shift + 拖动框选可见数据（绘图区内至少 8 逻辑点且交集不少于两根）。`ToolIdle`、`ToolDrawing`、`ToolMeasure` 和 `ToolBoxZoom` 互斥。Esc 逐级退出当前活动手势、工具或选中状态。丢失鼠标左键、失焦或 Esc 中断时不提交未完成编辑；迟到松手不产生落点。工作台工具按钮将键盘焦点交给主图，Esc 可直接取消，随后 H 可启动水平线；图表原处理器独占 Esc、删除、Home、左右键和撤销/重做。

`SetMagnetMode(MagnetOff | MagnetWeak | MagnetStrong)` 配置主图 OHLC 磁吸，弱磁吸半径 16 逻辑点，Ctrl 临时反转吸附模式。自定义 `OverlaySpec.ApplyDrag` 的整图拖动应使用 `f.DeltaBars(startPt, curPt)` 得到当前投影的槽位差，并用 `f.ShiftAnchor(startOv.Points[i], deltaBars, deltaValue)` 移动原始锚点。跨过槽边界即移动一柱，同槽移动零柱，全景与未来留白沿用相同规则，无效坐标返回零；垂直移动仍由插件计算。插件必须保持起始 ID、种类、归一化窗格及轴，非法结果回滚整次拖动，不产生历史记录。

图形通过 `SnapshotOverlays()` 获取 `OverlayDocument`（版本 2），宿主选择文件或数据库保存。锚点保存 Unix 毫秒时间戳、未来留白偏移 `OffsetBars` 与原始坐标值；不保存像素、数组索引或视窗。先创建 Series、窗格、轴及自定义插件，再调用 `RestoreOverlays`。缺字段、未知 kind、窗格或轴不存在、重复 ID、跨品种、非法数据或旧版本整批拒绝；同品种跨周期文档可恢复。缩放、窗口变化、历史前插不修改锚点。显式空数组可以清空，缺失或 null 的 overlays 字段不可用于清空。有效恢复是一条撤销记录；`CanUndo`、`CanRedo`、`Undo`、`Redo` 使用最多 200 步且 4 MiB 非活动快照预算，松手只记录一次合法拖动。

**v1 JSON 迁移必须由宿主显式完成**，内核不自动接受或升级 v1。先保留旧文档，再逐条将旧 `series` 中的 symbol/interval 提至顶层；将旧 start/end/third 按顺序转换为 `Points []Anchor`，保留时间戳与值并给旧真实数据锚点设 `OffsetBars: 0`。旧同一画线的点必须属于同一窗格；指定顶层 Pane、默认 Axis。旧连字符 kind 必须映射到现在的公开常量（例如旧 `horizontal-line` → `OverlayHorizontalLine`，旧 `straight-line` → `OverlayExtendedLine`，旧 `text` → `OverlayTextAnnotation`），不能仅将 version 改为 2。将旧 Style 中的 Locked/Hidden 移至 Overlay 顶层；保留可表达的 Color、FillAlpha、LineWidth、Dashed 等字段。独立 FillColor 等不存在于新结构的字段需由宿主明确选择如何迁移。无法转换或非法的条目应报错、保留旧文件；完整转换通过 `RestoreOverlays` 验证后再保存新文档。

## 价格样式、看盘显示与历史分页

- `SetPriceStyle` 接受 `PriceCandles`、`PriceHollow`、`PriceOHLC`、`PriceLine`、`PriceArea`。只改变绘图形态；`SetAveragePriceLineVisible(true)` 挂接当前时区自然日 VWAP，关闭时释放计算引用。空心柱按物理像素内移描边，过窄绘制为实心。
- `SetVolumeStyle(fn VolumeStyleFunc)` 回调接收 `(bar Bar, index int)`，返回 `VolumeStyle{Color, Hollow, Custom}`；`Custom: false` 使用默认色，传 nil 恢复默认合批。`SetMarkers([]BarMarker)` 最多保留 4096 项；`MarkerAboveBar` / `MarkerBelowBar` 支持箭头、圆、方或文字，绑定 Pane/Axis，具体布局见[数据与扩展开发规范](rules/data-and-extensions.md)。`SetMarkers(nil)` 清空；切换品种或周期清除旧标记。
- `SetRightOffsetBars(8)` 保留 8 根未来空白；`ZoomAt` 按槽位计算，若跟随末根且留白 8，250 根真实可见通常使用 `ZoomAt(258, 1)` 并确认 `VisibleRange`。`SetFitAll(true)` 全景查看全部历史；`SetWheelZoomSensitivity` 调整滚轮灵敏度（默认 1.0、范围 [0.25, 4.0]）。
- `SetTooltipMode(TooltipFloating | TooltipFixed | TooltipNone)` 三态显示，非法值返回 `ErrSeries`。`SetCursorAxisBadgesVisible`、`SetLastPriceLineVisible`、`SetPaneLegendsVisible` 可独立启用。图例读取当前柱或末根；同柱移动时不重录图例或底图。
- `SetHistoryHandler(30, provider)` 配置触边单飞历史请求；阈值 0 时仅 `RequestHistory()` 主动发起。回调尽快返回，在后台取数并通过 `Scope.Post` 回投 `ApplyHistoryPage(req.RequestID, page, hasMore)`。失败使用 `FailHistory(req.RequestID)`。只接受严格早于首根的升序批次；空页只能标记终页。更换序列、处理器或独立前插成功会使旧令牌失效，过期请求返回 `ErrHistoryRequest`。

工作台 `-live-stdin` 将阻塞读取放在后台，经 `Scope.Post` 按顺序提交。只保留一个等待处理更新，避免 UI 落后导致无限排队；拒绝非法和乱序行情。一般宿主必须保证连续新柱不被丢弃，只可合并同柱尚未提交的替换。

## 联动与离屏导出

同线程 `NewSyncGroup(SyncOptions{Crosshair, TimeRange})` 最多纳入 8 图，同组重复加入幂等、跨组返回 `ErrSync`；Scope 卸载自动解绑。跨周期光标使用半开时间区间，历史柱按已知周期限制区间；最新粗周期可用 `SetSyncLatestBarEnd(unixMillis)` 声明右界，0 清除。接收端保留完整源区间，前插、更新、布局刷新不截断；解除联动/未命中清理远程状态。`SyncedTimestamp()` 查询源同步时间戳。普通范围完全越出目标历史时定位相应边缘并保持正常柱距，同周期全景不变。远程光标不触发底图重录；在 `core.Dynamic` 内动态挂载副图时需用 `core.Untracked` 包裹初始化。

`ExportImage`、`ExportPNG` 与 `PreparePNG` 以独立快照零副作用渲染；支持高 DPI、图层、覆盖层和双轴。具体容量见下文编码配方。完整公开 API 见[API 稳定性审计](API-STABILITY.md)，独立宿主的加载、指标、双轴、插件、恢复及 PNG 行为由 [external-host 测试](../examples/external-host/main_test.go)验证，并不替代生产宿主与 Windows 实机验收。

## 场景配方

以下片段运行在 NSGo 引擎线程，`cx` 为图表 Scope，`primary` 为已创建的 `*klinechart.Chart`。

### 有界行情回投

以下配方只针对同一时间戳的重复更新（调用方保证未提交的 pending 与新值属于同一柱），可将尚未提交的旧值覆盖；跨时间戳的新柱必须使用有界队列或背压逐根保序。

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

### 双轴与工具命令

`compareBars` 是已经校验、按时间严格升序的对比标的数据；`primary` 已加载本图数据。

```go
if err := primary.AddAxis(klinechart.PricePane, klinechart.AxisOptions{
    ID: "left", Side: klinechart.AxisLeft, Mode: klinechart.ScaleLinear,
}); err != nil {
    log.Printf("add axis: %v", err)
} else if err := primary.AddCompareSeries("compare", klinechart.PricePane,
    "left", klinechart.AlignExact, core.RGBA(0x38bc95, 1), "Index", compareBars); err != nil {
    log.Printf("compare series: %v", err)
} else if err := primary.SetAxisMode(klinechart.PricePane, "left",
    klinechart.ScalePercent); err != nil {
    log.Printf("axis mode: %v", err)
}
if err := primary.SetAxisManualScale(klinechart.PricePane, "left", nil); err != nil {
    log.Printf("reset axis: %v", err)
}
if err := primary.SetTooltipMode(klinechart.TooltipNone); err != nil {
    log.Printf("tooltip: %v", err)
}
primary.SetTool(klinechart.ToolDrawing, klinechart.OverlayTrendLine)
// 取消当前工具（宿主按钮示例）。
primary.SetTool(klinechart.ToolIdle, "")
```

`RemoveCompareSeries("compare")` 成功后才能删除其轴。完整宿主操作见独立模块的 `TestDocumentedHostWorkflow` 和 `riskRewardSpec`。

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

`secondary` 为同一引擎线程上的另一图表。`SyncGroup` 最多容纳 8 个图表，同组重复加入幂等，加入其他组返回 `ErrSync`；粗周期图可声明最新末根的右开区间上界：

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
