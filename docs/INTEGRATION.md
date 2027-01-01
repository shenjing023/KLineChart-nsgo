# 宿主接入指南

在独立 Go 模块里引入图表，按 [README 最小可运行示例](../README.md#最小可运行示例) 启动第一张图。以下示例使用根包 `klinechart` 和 NSGo 的 `core` 包。完整应用见[独立宿主](../examples/external-host/main.go)。

## 选择依赖版本

本指南对应提交 `e1c9fce`，使用 Go 1.27.5 和 NSGo v0.8.0。已发布的 `v1.1.0` 依赖 NSGo v0.7.0。新项目先在空目录执行 `go mod init example.com/mychart`。已有项目直接进入宿主模块目录。

同时安装图表包和 NSGo 窗口入口，确保 `go.sum` 包含窗口后端的依赖。

```sh
go get github.com/shenjing023/KLineChart-nsgo@e1c9fce97c8f github.com/nsgo-dev/nsgo@v0.8.0
```

如果宿主和图表仓库位于同一父目录，可以用 `go mod edit -replace=github.com/shenjing023/KLineChart-nsgo=../KLineChart-nsgo` 联调。发布宿主前用 `go mod edit -dropreplace=github.com/shenjing023/KLineChart-nsgo` 移除本地替换，再运行 `go mod tidy` 并确认模块版本。

## 加载数据与切换品种

每个挂载位置用 `klinechart.New(cx, opts)` 创建一张图，挂载一次 `c.View()`。所有 `*Chart` 和 `*SyncGroup` 方法都在 NSGo 引擎线程上调用。后台只做数据读取等工作，通过 `cx.Post` 回到引擎线程提交结果。

宿主负责行情、复权、交易日历与周期合成。`Bar.Timestamp` 取每根 K 线的起始时间，单位为 Unix 毫秒。批量数据按时间严格递增。OHLCV 必须为有限数，绝对值不超过 `1e100`，成交量非负，开盘价和收盘价都在最低价与最高价之间。可用 `klinechart.ValidateData(bars)` 预检。遇到 `ErrInvalidBar` 或 `ErrBarOrder` 时，修正数据后重交，原数据保持不变。

| 操作 | 宿主处理 |
| --- | --- |
| 首次加载或切换序列 | 调用 `epoch, err := c.SetSeries(klinechart.Series{Symbol: "SAMPLE", Interval: "1d"}, bars)`。成功后用返回的 `epoch` 启动该序列的订阅。 |
| 刷新当前序列 | `SetData` 和 `SetSeries` 成功后都重置视窗、递增代次并使待处理的分页请求失效。`SetData` 后可用 `c.Generation()` 取得新代次。 |
| 切换品种或周期 | **任一字段变化都会清空画线和标记。** 先保存需要保留的画线，切换成功后取消旧订阅，再按新序列恢复。品种和周期都相同时保留画线与标记。 |
| 收到新报价 | 用订阅创建时的 `epoch` 调用 `UpdateSeries`。时间戳与末根相同时替换末根，晚于末根时追加一根，早于末根时返回 `ErrBarOrder`。 |

如果初始历史也在后台加载，宿主应为每次切换分配请求编号。回调先确认编号仍然有效，再调用 `SetSeries`。图表的代次从替换成功时开始生效。

## 串行提交实时行情

在引擎线程上用 `context.WithCancel(cx.Context())` 创建订阅上下文，切换序列时调用对应的取消函数。**只在后台读取循环中等待提交结果**。同一时间戳可合并成最新的完整 K 线，跨时间戳必须依次提交。

```go
func submitBar(ctx context.Context, cx *core.Scope, c *klinechart.Chart, epoch uint64, bar klinechart.Bar) error {
	done := make(chan error, 1)
	cx.Post(func() {
		if err := ctx.Err(); err != nil {
			done <- err
			return
		}
		done <- c.UpdateSeries(epoch, bar)
	})
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-done:
		return err
	}
}
```

若 `errors.Is(err, klinechart.ErrSeries)`，停止旧订阅。不要在旧回调中重新读取 `c.Generation()`，否则会把旧行情写入新序列。可参考[实时 CSV 输入](../examples/workstation/live.go)和[多标的联动示例](../examples/market-grid/README.md)。

## 加载更早历史

图中已有数据，且左侧剩余根数不超过阈值时，图表可在平移等操作后触发回调。每次只允许一个待处理请求。阈值为 `0` 时由宿主调用 `c.RequestHistory()`，返回 `true` 表示已发出请求。

```go
func bindHistory(cx *core.Scope, c *klinechart.Chart,
	fetch func(context.Context, klinechart.HistoryRequest) ([]klinechart.Bar, bool, error),
	report func(error),
) {
	ctx := cx.Context()
	c.SetHistoryHandler(30, func(req klinechart.HistoryRequest) {
		go func() {
			page, more, err := fetch(ctx, req)
			cx.Post(func() {
				if err == nil {
					err = c.ApplyHistoryPage(req.RequestID, page, more)
				}
				if err != nil && c.FailHistory(req.RequestID) == nil {
					report(err)
				}
			})
		}()
	})
}
```

- `fetch` 按 `req.Series` 查询时间严格早于 `req.Before` 的数据，按升序返回。最后一页将 `more` 设为 `false`，允许空页。
- `ErrHistoryPage` 表示页面无效或与现有数据重叠，也可能是空页却声明仍有后续数据。请求仍然有效，可以按原编号重交。示例选择调用 `FailHistory` 释放请求，允许下次重试。
- `ErrHistoryRequest` 表示编号已失效。示例通过 `FailHistory` 的返回值过滤过期结果，只报告当前请求的错误。
- 宿主自行管理分页时，用 `PrependSeries(epoch, bars)` 前插。非空页成功写入后保留视窗时间锚点，并使此前的分页编号失效。

## 指标、副图与对比轴

`RegisterIndicator` 注册指标定义，`AddIndicator` 用独立的实例 ID 挂载。以下代码在新图上添加 EMA 副图，并在主图左轴显示对比标的的百分比变化。

```go
func addStudies(c *klinechart.Chart, compare []klinechart.Bar) error {
	def, err := klinechart.NewEMA(12, 26)
	if err != nil {
		return err
	}
	if err := c.RegisterIndicator("EMA-HOST", def); err != nil {
		return err
	}
	if err := c.AddPane(klinechart.PaneOptions{ID: "study", Label: "EMA"}); err != nil {
		return err
	}
	if err := c.AddIndicator("ema-host", "EMA-HOST", "study"); err != nil {
		return err
	}
	axis := klinechart.AxisOptions{ID: "left", Side: klinechart.AxisLeft, Mode: klinechart.ScalePercent}
	if err := c.AddAxis(klinechart.PricePane, axis); err != nil {
		return err
	}
	return c.AddCompareSeries("compare", klinechart.PricePane, "left",
		klinechart.AlignExact, core.RGBA(0x38bc95, 1), "Index", compare)
}
```

`AlignExact` 只匹配相同时间戳，`AlignFloor` 取不晚于主图时间的最近一根。各步独立生效。若在已有图表上添加失败，宿主需处理此前已添加的内容。

修改指标参数时，先用 `RemoveIndicator` 移除实例，再注册新定义并挂载。删除窗格或轴前，先移除关联指标和对比序列，否则会收到 `ErrPane` 或 `ErrAxis`。删除成功会一并移除对应画线和标记。临时隐藏副图可用 `SetPaneCollapsed`。

## 保存画线与迁移旧文档

用 `c.SetTool(klinechart.ToolDrawing, klinechart.OverlayTrendLine)` 启用趋势线，`c.SetTool(klinechart.ToolIdle, "")` 返回浏览。事件标记由 `SetMarkers` 单独管理，宿主另行保存。

1. 引擎线程调用 `c.SnapshotOverlays()`，宿主将返回的 `OverlayDocument` 编码为 JSON。建议以品种和周期为键保存。见[工作台读写示例](../examples/workstation/drawings.go)。
2. 恢复前先加载目标序列，创建所需窗格和轴，注册自定义画线类型。将 JSON 解码为 `klinechart.OverlayDocument` 后，调用 `c.RestoreOverlays(doc)`。图表只在双方品种均非空时检查品种是否一致。需要严格匹配周期时由宿主检查 `Interval`。
3. 恢复成功会整批替换当前画线。空数组 `[]` 表示清空。缺少 `overlays` 字段、值为 `null`、版本错误、重复 ID 或无效锚点等情况都会返回 `ErrInvalidDocument`，保留现有画线。

从 `v1.0.x` 的 `DrawingDocument` 迁移时，保留原文件，按下表在宿主转换，校验通过后再另存。内核只接受 `Version: 2`。

| JSON v1 | JSON v2 |
| --- | --- |
| `series.symbol`、`series.interval` | 提至文档顶层的 `symbol`、`interval`。将 `drawings` 转为 `overlays`。 |
| `start`、`end`、`third` | 将共用窗格写入 `pane`，按顺序将有效点转换成 `points`。每个 `Anchor` 保存 `Timestamp`、`OffsetBars`、`Value`。原始数据点的偏移为 0，右侧留白点以真实 K 线为基准，加正整数偏移。 |
| `kind` | 按[内置画线常量](../overlays_api.go)逐项映射。例如 `horizontal-line` 对应 `OverlayHorizontalLine`，`straight-line` 对应 `OverlayExtendedLine`，`text` 对应 `OverlayTextAnnotation`。 |
| `style.locked`、`style.hidden` | 移至每条画线顶层。保留兼容样式，旧 `fillColor` 没有独立的目标字段。 |

## 动态分屏与联动

用 `klinechart.NewSyncGroup(klinechart.SyncOptions{Crosshair: true, TimeRange: true})` 创建联动组，调用 `group.Add(primary)` 加入主图并处理错误。在 `core.Dynamic` 中只订阅分屏开关，创建、配置和挂载子图都放在 `core.Untracked` 内，避免鼠标移动时重建子图。

```go
func splitView(show *core.Signal[bool], group *klinechart.SyncGroup, bars []klinechart.Bar) core.Node {
	return core.Dynamic(func(sc *core.Scope) core.Node {
		if !show.Get() {
			return nil
		}
		return core.Untracked(sc, func() core.Node {
			sub := klinechart.New(sc, klinechart.Options{Height: 360})
			meta := klinechart.Series{Symbol: "SAMPLE", Interval: "1h"}
			if _, err := sub.SetSeries(meta, bars); err != nil {
				return core.Text{Content: err.Error()}
			}
			if err := group.Add(sub); err != nil {
				return core.Text{Content: err.Error()}
			}
			return sub.View()
		})
	})
}
```

子图卸载时自动退出联动组。同一张图切换联动组前，先从原组移除。

## 导出 PNG

同步导出使用 `ExportImage` 或 `ExportPNG`。后台导出时，在引擎线程上调用 `encode, err := c.PreparePNG(klinechart.ExportOptions{Width: 1280, Height: 720, PixelRatio: 2})`，检查错误后再由后台调用 `encode(dst)` 完成栅格化和 PNG 编码。宿主负责检查写入与关闭错误，通过 `cx.Post` 更新界面。

导出使用调用时的数据和视窗，按输出尺寸重新布局，默认隐藏十字光标。输出上限为 1,600 万物理像素。见[工作台导出示例](../examples/workstation/actions.go)及[参数与错误清单](API-STABILITY.md)。

## 验证宿主接入

在仓库根目录运行 `go -C examples/external-host test -count=1 ./...`。[宿主回归测试](../examples/external-host/main_test.go)覆盖分页、联动、指标、画线插件、持久化和导出。[指标依赖示例](../examples/external-host/compute_dag_test.go)展示如何在图表外组合计算节点。

### 成交复盘示例（独立模块）

`go -C examples/external-host run . -review` 用本地生成的 300 根 5 分钟数据启动双图，不访问行情或券商服务。交易列表点 A/B 查看同柱的不同成交价格；点主图同柱可列出两笔并保留选择。C 分页前插，D 重新加载较晚窗口；LUNCH/HALT 演示休市和停牌；X/Y 演示切换品种后的迟到回包。可模拟分页失败并重试、取消，或重挂一小时图。右侧分别标识列表选中、图表最后定位及光标读数。示例只实现固定合成交易时段，不是交易所日历。
