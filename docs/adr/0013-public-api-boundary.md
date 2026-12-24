# ADR-0013: 根包公开 API 冻结边界与插件适配器收口

- **状态**: Accepted
- **日期**: 2026-12-24
- **关联**: [ADR-0006](0006-non-bloat-host-boundary.md)、[ADR-0008](0008-refactor-scope-and-overlay-document-schema.md)、[API-STABILITY.md](../API-STABILITY.md)

## 背景（Context）

完成 M1–M3 分层重构后，内核拆分为 `internal/gfx`、`internal/data`、`internal/compute`、`internal/scene`、`internal/interact`、`internal/raster`、`internal/render` 七个内部包。外部 Go 宿主（独立模块 `examples/external-host` 与生产应用）无法导入 `internal/*`，同时需要扩展自定义计算 DAG 节点与自定义覆盖层画线插件，并依赖稳定的公开错误 Sentinel、值类型可比较性与单线程信号契约。

## 决策（Decision）

1. **单包导出与零内部泄漏**：所有面向外部宿主的公开接口（`ComputeKernel`、`ComputeNodeSpec`、`OverlaySpec`、`OverlayPainter`、`OverlayFrame`）、值类型（`Bar`、`Range`、`Anchor`、`Overlay`、`OverlayDocument`、`Options`、`Theme`、`ExportOptions`、`SyncOptions`）及 12 个统一错误 Sentinel（`ErrInvalidBar`、`ErrBarOrder`、`ErrSeries`、`ErrHistoryRequest`、`ErrHistoryPage`、`ErrPane`、`ErrAxis`、`ErrIndicator`、`ErrOverlay`、`ErrExport`、`ErrSync`、`ErrInvalidDocument`）全部收口在根包 `klinechart`，由薄适配器桥接 `internal/*`。
2. **保留值可比较性与布局兼容**：`Options` 与 `Theme` 保持值可比较（可作 map 键）与既有 10 字段位置布局；低频宿主 UI 查询（`ActiveTool()`、`ActiveDrawingKind()`、`SelectedOverlay()`、`SnapshotOverlays()`、`CanUndo()`、`CanRedo()`）仅订阅低频 `toolRev`/`overlayMetaRev`，与高频画布渲染信号隔离。
3. **资源上限机械约束**：根包与内核协同执行硬性边界（自定义窗格 `8`、活动指标 `16`、覆盖层 `512`、标记 `4096`、`SyncGroup` 图表 `8`、撤销栈 `200`、插件 `Props` `16 KiB`、`OffsetBars` `10000`、离屏导出 `16,000,000 px`），防止宿主误传异常规模击穿内存与帧预算。
4. **模块版本策略**：遵循 ADR-0008，保持 `module github.com/shenjing023/KLineChart-nsgo` 不加 `/v2`，不发布 `v2.0.0` 标签，以主干目标提交 SHA 与伪版本作为外部宿主消费基线。

## 后果与权衡（Consequences）

- 外部宿主单包导入即可覆盖双 Y 轴、全景 `FitAll`、组合/自定义计算 DAG、自定义覆盖层插件、跨图联动与 `PreparePNG` 后台并发导出。
- 根包薄适配器承担少量类型转换，换取内部 7 包可独立演进且由 `boundary_test.go` 强制无环依赖。

## 代码落点（References）

- `errors.go`、`types.go`、`chart.go`、`view.go`、`compute_api.go`、`indicators_api.go`、`overlays_api.go`、`panes_api.go`、`history.go`、`sync.go`、`export.go`
- `boundary_test.go`、`docs/API-STABILITY.md`
