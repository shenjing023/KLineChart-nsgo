# 接口类型与模块边界

> 适用场景：修改或新增公开类型/方法、调整 `internal/*` 包间边界、处理错误 Sentinel、跨线程投递或持久化结构时加载。完整公开冻结清单见 [docs/API-STABILITY.md](../API-STABILITY.md)。

## 1. 严格无环 9 包依赖矩阵（`boundary_test.go` AST 强制门禁）

| 包路径 | 允许的内部依赖 | 允许的外部依赖 | 严禁 |
| --- | --- | --- | --- |
| `internal/gfx` | 无 | 仅标准库 | `nsgo`、`x/image`、任何 `internal/*` |
| `internal/data` | 无 | 仅标准库 | `nsgo`、`x/image`、任何 `internal/*` |
| `internal/compute` | `internal/data` | 仅标准库 | `nsgo`、`x/image` |
| `internal/scene` | `internal/data`、`internal/compute` | 仅标准库 | `nsgo`、`x/image` |
| `internal/interact` | `internal/data`、`internal/scene`、`internal/gfx` | 仅标准库 | `nsgo`、`x/image`、`internal/render` |
| `internal/raster` | `internal/gfx` | `golang.org/x/image` | `nsgo` |
| `internal/render` | `gfx`、`data`、`compute`、`scene`、`interact`、`raster` | `nsgo/core`（仅薄适配文件） | `examples/*`、网络/文件 I/O |
| 根包 `klinechart` | 全部 `internal/*` | `nsgo/core` | 暴露 `internal/*` 类型给外部调用方 |
| `examples/*`、`cmd/*` | 无 | 仅根包 + `nsgo` | 任何 `internal/*` 包 |

## 2. 统一错误 Sentinel（12 项）

`ErrInvalidBar`、`ErrBarOrder`、`ErrSeries`、`ErrHistoryRequest`、`ErrHistoryPage`、`ErrPane`、`ErrAxis`、`ErrIndicator`、`ErrOverlay`、`ErrExport`、`ErrSync`、`ErrInvalidDocument`。外部统一用 `errors.Is` 判定。

## 3. 硬性资源与容量边界

| 维度 | 硬性上限 | 超限行为 |
| --- | --- | --- |
| 自定义窗格数（不含 `price`/`volume`） | `8` | 返回 `ErrPane` |
| 活动指标实例数 | `16` | 返回 `ErrIndicator` |
| 单序列覆盖层数 | `512` | 返回 `ErrOverlay` / `ErrInvalidDocument` |
| 覆盖层增量撤销栈 | `200` 步 | 自动丢弃最早条目 |
| 插件自定义 `Props` | `16 KiB`（合法 JSON） | 返回 `ErrOverlay` |
| 未来留白 `OffsetBars` | `[0, 10000]` | 返回 `ErrOverlay` / `ErrInvalidDocument` |
| 单序列 K 线标记数 | `4096` | 截断至上限 |
| `SyncGroup` 图表数 | `8` | 返回 `ErrSync` |
| 离屏导出尺寸 / 倍率 / 总像素 | 宽 `[136, 4096]`、高 `[140, 4096]`、倍率 `(0, 3]`、`16,000,000 px` | 返回 `ErrExport` |
| 右侧留白 `RightOffsetBars` / 滚轮灵敏度 | `[0, 200]` / `[0.25, 4.0]` | 自动夹紧 |
| 单 Bar 数值绝对值 | `1e100`（且必须 `Finite`） | 返回 `ErrInvalidBar` |

## 4. 零值、线程与非目标边界

1. **防御性拷贝**：`SetData`、`PrependHistory`、`SetMarkers`、`AddOverlay`、`UpdateOverlay`、`RestoreOverlays` 均深拷贝输入切片与 `Props`；只读查询均返回副本。
2. **线程契约**：所有 `*Chart` 与 `*SyncGroup` 方法在 NSGo 引擎线程调用；后台 I/O 经 `core.Scope.Post` 回投；`PreparePNG` 返回的编码函数不持有 `*core.Scope`，可跨 goroutine 并发执行。
3. **非目标边界**：不内置网络拉取、券商交易、复权计算、休市日历、周期合成或复杂配置弹窗 UI。
