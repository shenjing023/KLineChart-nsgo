# 架构决策记录（ADR）索引

本目录沉淀 `KLineChart-nsgo` 的关键架构决策（Architecture Decision Records），避免核心权衡散落在历史开发日志或代码注释中。

## 已生效决策

| 编号 | 决策标题 | 状态 | 涉及范围 |
| --- | --- | --- | --- |
| [ADR-0001](0001-pure-go-chartcore-separation.md) | `internal/chartcore` 纯 Go 零外部依赖分层 | Accepted | `internal/chartcore/`、根包 `klinechart` |
| [ADR-0002](0002-ordinal-x-axis-and-timestamp-anchoring.md) | 等距序号 X 轴与时间戳数据坐标锚定 | Accepted | `viewport.go`、`store.go`、`overlays.go` |
| [ADR-0003](0003-layered-canvas-pan-slab-and-tail-fast-path.md) | 多层 Canvas 失效隔离、保留式拖动条带与尾区快路径 | Accepted | `chart.go`、`render*.go`、`pan.go`、`crosshair.go` |
| [ADR-0004](0004-single-thread-nsgo-and-untracked-dynamic.md) | 单线程引擎模型、代次校验与 `core.Untracked` 动态挂载隔离 | Accepted | `chart.go`、`series.go`、`history.go`、`sync.go` |
| [ADR-0005](0005-zero-cgo-offscreen-export-and-v1-json.md) | 纯 Go 零 CGO 离屏光栅导出与 JSON `v1` 向后兼容持久化 | Accepted | `export.go`、`export_raster.go`、`overlays.go` |
| [ADR-0006](0006-non-bloat-host-boundary.md) | 组件防膨胀边界（网络、复权、日历与复杂配置 UI 归宿主） | Accepted | 全仓库公开 API 与 `examples/` |
| [ADR-0007](0007-hover-overlay-layer.md) | 空闲悬停高亮独立图层与派生目标 | Accepted | `hover.go`、`render_overlays.go`、`chart.go` |
| [ADR-0008](0008-refactor-scope-and-overlay-document-schema.md) | 内核重构范围边界、模块版本口径与覆盖层文档 Schema 策略 | Accepted | `go.mod`、`boundary_test.go`、`docs/archive/architecture-refactor-m0-m4.md` |
| [ADR-0009](0009-chunked-soa-and-lod-pyramid.md) | 分块列式存储（Chunked SoA）与块内聚合金字塔 | Accepted | `internal/data/` |
| [ADR-0010](0010-unified-compute-dag.md) | 统一同步计算 DAG、无损尾根更新与 2 层指标金字塔 | Accepted | `internal/compute/`、`compute_api.go` |
| [ADR-0011](0011-frame-state-signals-and-single-track-render.md) | FrameState 懒快照、6+2 路信号扇出与单轨 RenderPass 管线 | Accepted | `internal/gfx/`、`internal/raster/`、`internal/render/` |
| [ADR-0012](0012-orthogonal-hsm-and-overlay-plugins.md) | 正交交互状态机、统一 HitTest 与开放覆盖层插件体系 | Accepted | `internal/interact/` |
| [ADR-0013](0013-public-api-boundary.md) | 根包公开 API 冻结边界与插件适配器收口 | Accepted | 根包 `klinechart`、`boundary_test.go` |
| [ADR-0014](0014-model-leaf-single-factory-and-cow-undo.md) | 零依赖值叶子包 `model`、单一 `New*` 指标工厂与 CoW 快照撤销栈 | Accepted | `model/`、`internal/*`、根包 `klinechart` |

| [ADR-0015](0015-measured-performance-candidate.md) | 性能候选以正确性、所有权和实测门禁为约束 | Accepted | `internal/*`、`export.go`、`docs/PERFORMANCE.md` |

## 新增 ADR 规则

当变更涉及以下任意一项时，须在提交 PR 时同步新增 `docs/adr/NNNN-kebab-case.md` 并更新本索引：
- 更改包间依赖方向或公开 API 冻结策略；
- 更改坐标/视窗数学模型、渲染分层策略或持久化 Schema 版本；
- 修改 Windows 实机性能红线或平台支持承诺；
- 引入新的第三方直接依赖。

每篇 ADR 保持精简，固定包含四节：**背景（Context）**、**决策（Decision）**、**后果与权衡（Consequences）**、**代码落点（References）**。
