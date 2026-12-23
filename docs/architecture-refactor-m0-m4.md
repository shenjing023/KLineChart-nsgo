# KLineChart-nsgo 内核重构实施蓝图（M0–M4，审核定稿版）

> **编制与定稿日期**：2026-12-24 · **对照基线**：`v1.0.1`（`161eaa9`）
>
> **定位与前提**：当前项目处于演进开发期，本轮重构不做 `v1.0.x` API 向下兼容，不提供旧版 `v1` 画线 JSON 导入器，在独立 `refactor/m0-m4` 分支实施，全部验收通过后合入 `main` 替代现有实现。本稿已吸收代码库全量核查、外部架构审核与五项拍板决策，作为 M0–M4 研发与验收的唯一基线。

## 0. 总体边界、版本口径与范围裁剪

### 0.1 模块路径、版本与依赖策略

* **模块路径与发布口径**：[go.mod](../go.mod) 保持 `module github.com/shenjing023/KLineChart-nsgo` 不加 `/v2`；**不发布 `v2.0.0` Git 标签**，不对外承诺 Go Modules 语义导入版本（SIV）大版本，外部宿主以主干目标提交 SHA、伪版本或本地 `replace` 消费。仓库既有的 `v0.1.0`、`v1.0.0`、`v1.0.1` 标签保持不动。[examples/external-host/go.mod](../examples/external-host/go.mod) 与 [boundary_test.go](../boundary_test.go) 沿用原模块路径前缀。
* **画线持久化版本策略**：新内核启用新版覆盖层文档 Schema，不提供 `v1` JSON 导入器。M0 阶段新增 ADR 界定 [ADR-0005](adr/0005-zero-cgo-offscreen-export-and-v1-json.md) 的 JSON `v1` 兼容承诺仅适用于 `v1.0.x` 基线；新解析器遇到旧版 `v1` 文档、未知版本、跨品种、缺轴或畸形内容时整批原子拒绝，保持当前内存画线与原文件不变。
* **依赖与工具链基线**：维持零 WebView、零 CGO（`CGO_ENABLED=0`），直接外部依赖限定为 `github.com/nsgo-dev/nsgo v0.7.0` 与 `golang.org/x/image v0.49.0`；Go `1.27.5`、`golangci-lint v2.16.0`。

### 0.2 范围边界与后置项

| 范围分类 | 具体内容 | 约束说明 |
| --- | --- | --- |
| **M0–M4 核心交付** | 统一 `Pane / Axis / Series`、双 Y 轴、基础跨标的对齐（`AlignExact`/`AlignFloor`）、`FitAll` 全景模式与 LOD、同步计算 DAG（13 内置指标 + MA + VWAP + 组合自定义节点）、正交交互 HSM、未来留白区锚点、开放自定义覆盖层插件、`SyncGroup` 多图联动、纯 Go 池化光栅 PNG 导出（含 `PreparePNG` 后台并发编码） | 覆盖长历史全景浏览、双轴序列对比、组合指标、专业画线扩展与离线复盘归档 |
| **M5 后置（预留槽位）** | `internal/export/svg` 与 `ExportSVG`/`PrepareSVG`、`ScaleIndexed` 指数化坐标、复杂跨市场休市/缺口对齐规则 | M2 的 `gfx.Painter`/`Tape` 保留轴对齐 `ClipRect`、`PixelAlign{Disabled}`、显式颜色透明度与显式文本基线，确保 M5 接入 SVG 不改 `RenderPass[]` |
| **按实测决定** | 单次导出会话级字形图集、大周期 CCI 有序滑窗、跨块聚合索引 | 先用基准测出实际瓶颈，确认收益后再引入对应结构 |

### 0.3 不可违背的架构红线与既有资产继承

* **纯 Go 内核隔离**：底层原语、数据、计算、场景与交互包严禁导入 `nsgo` 与 `golang.org/x/image`，由 [boundary_test.go](../boundary_test.go) 的 AST 检查机械锁死。
* **单线程引擎契约**：所有数据、计算、布局与交互状态变更在 NSGo 引擎线程同步执行，热路径零锁；后台行情与历史 I/O 经 `core.Scope.Post` 与代次令牌回投；`core.Dynamic` 内创建子图必须包裹 `core.Untracked`，且其内部 `core.Memo` 绑定到当前子 `Scope`。
* **防膨胀边界**：不内置行情网络、券商交易、除权复权、交易日历、周期合成与复杂配置弹窗 UI。
* **数据原子性**：所有批次写入先完整校验再原子发布，失败保持旧快照。
* **继承 `v1.0.1` 既有修复**：动态层 `Memo` 作用域隔离、测距不触发画线层重录、递推指标 2 行尾部检查点、时间轴 48h 阈值与自定义量柱像素对齐、双窗格连续权重及工具状态查询均已在 `v1.0.1` 落地（见 [PERFORMANCE.md](PERFORMANCE.md)），重构实现须完整保留对应行为与回归用例。
* **Windows 11 实机性能红线**（150% DPI / 60 Hz / 1280×720 逻辑点 / 100,000 根历史 / 250 根真实可见，沿用 [stats.go](../cmd/winbench/stats.go) 与 [testing-and-release.md](rules/testing-and-release.md) 全部口径）：首帧 $\le 2000\text{ ms}$，拖动、悬停、合并及 10 Hz 未舍入 P95 $\le 33.3\text{ ms}$，全部目标中按时比例 $\ge 95\%$（漏样计入分母），回收后 Go 堆 $\le 35\text{ MB}$。

## 1. 目标架构与严格无环包拓扑

通过纯标准库原语包 `internal/gfx` 消除内部循环依赖；**所有面向外部宿主的自定义插件类型（指标计算节点、覆盖层插件、只读视图与绘图接口）统一收口在根包 `klinechart`**，通过根包薄适配器桥接 `internal/*`，保持外部宿主单包导入且零接触 `internal/*`。

```text
  宿主应用 (examples/basic, examples/workstation, examples/external-host, cmd/winbench)
                                    │ 仅允许导入公开根包 github.com/shenjing023/KLineChart-nsgo
                                    ▼
  根包 klinechart (薄外观 API / 公开插件接口与只读值类型 / 6 路画布信号 + 2 路低频元数据信号 / SyncGroup)
         │                                                                 │
         ▼                                                                 ▼
  internal/interact (纯 Go 标准库)                                   internal/render (分纯 Go 管线与薄 nsgo 适配)
  ├─ 正交 HSM (ToolMode × DraftStep × GestureSession) + Clock        ├─ FrameState (分层懒快照) + gfx.DirtyMask
  ├─ Unified HitTest (含未来区索引初筛)                                ├─ 单轨 RenderPass[] (屏幕/尾区/拖动/导出统一)
  ├─ OverlaySpec 注册表 + 10 内置 + 增量 Command 撤销栈                ├─ Retained Pan Slab (覆盖全活动轴) + Narrow Tail
  └─ OverlayDocument 新版 JSON 编解码                                 └─ NSGo Painter 适配 + PNG 导出编排
         │                                                                 │       │
         │                    ┌────────────────────────────────────────────┘       └──▶ internal/raster (x/image，池化光栅)
         │                    │                                                                    │
         │                    ▼                                                                    │
         │             internal/gfx (纯 Go 标准库，零内部依赖) ◀─────────────────────────────────────┘
         │             └─ Color / Point / Rect / Segment / FontSpec / DirtyMask / PixelAlign / TextMeasurer / Painter / Tape
         ▼
  internal/scene (纯 Go 标准库)
  ├─ 统一 Pane[] -> Axis[] -> Series[] (含双 Y 轴、AxisOverlay 占比与跨标的对齐)
  ├─ Viewport (常规缩放 + 独立 FitAll 全景模式)
  ├─ Hybrid Anchor (Timestamp + OffsetBars >= 0，只读解析)
  └─ PriceScale (Linear/Log/Percent) + PriceTicks
         │
         ▼
  internal/compute (纯 Go 标准库)
  ├─ 统一同步计算 DAG (MA / VOL-MA / VWAP / 13 内置 / 组合与自定义节点)
  ├─ 2 行尾部 Checkpoint + 批量滑窗 / 单行无损尾根更新
  └─ OutputStore (独立 4096 满内部块 + 2 层极值金字塔 256/4096)
         │
         ▼
  internal/data (纯 Go 标准库)
  ├─ Chunked SoA (4096 bars/chunk，空表/单块/多块显式不变式)
  ├─ 3 层块内聚合金字塔 (64/512/4096，含 MaxVolume 与极值相对位置)
  └─ 校验、二级二分索引、OHLCV / M4 LOD 采样器
```

### 包依赖矩阵（`boundary_test.go` AST 强制门禁）

| 包路径 | 允许的内部依赖 | 允许的外部依赖 | 严禁 |
| --- | --- | --- | --- |
| `internal/gfx` | 无 | 仅标准库 | `nsgo`、`x/image`、任何其他 `internal/*` |
| `internal/data` | 无 | 仅标准库 | `nsgo`、`x/image`、任何其他 `internal/*` |
| `internal/compute` | `internal/data` | 仅标准库 | `nsgo`、`x/image` |
| `internal/scene` | `internal/data`、`internal/compute` | 仅标准库 | `nsgo`、`x/image` |
| `internal/interact` | `internal/data`、`internal/scene`、`internal/gfx` | 仅标准库 | `nsgo`、`x/image`、`internal/render` |
| `internal/raster` | `internal/gfx` | `golang.org/x/image` | `nsgo` |
| `internal/render` | `gfx`、`data`、`compute`、`scene`、`interact`、`raster` | `nsgo/core`（仅限薄适配文件） | `examples/*`、网络/文件 I/O |
| 根包 `klinechart` | 全部 `internal/*` | `nsgo/core` | 暴露 `internal/*` 类型或可变结构给外部调用方 |
| `examples/*`、`cmd/*` | 无 | 仅根包 + `nsgo` | 任何 `internal/*` 包 |

## 2. 五阶段（M0–M4）实施路线总览

全部开发在独立 `refactor/m0-m4` 分支推进，每阶段过门禁后合入该分支，M4 全部验收通过后再合入 `main`。

| 阶段 | 核心范围 | 关键交付物 | 硬性出口门禁 | 配套 ADR |
| --- | --- | --- | --- | --- |
| **M0 准备与基线** | 分支初始化、文档与基准补齐、最小公开入口 | 重构范围与文档 Schema ADR；`v1.0.1` `BenchmarkExport1080p` 与空闲实机正式六轮对照记录；`refactor/m0-m4` 分支最小根包入口；旧 `examples/workstation` 暂降为最小可编译占位；更新 `boundary_test.go` | `go test -race ./...`、`examples/external-host` 与新 9 包 AST 门禁全绿；基线性能与行为数据归档完毕 | `0008-refactor-scope-and-overlay-document-schema.md` |
| **M1 纯内核底座** | `internal/gfx`（最小集）、`internal/data`、`internal/compute`、`internal/scene` + 根包计算公开入口 | 按 M1.1–M1.6 六批交付：分块存储与聚合、同步 DAG、13 指标+MA+VWAP、统一场景、`FitAll` 与只读混合锚点 | `examples/external-host` 通过根包注册并读取组合指标；5,000 步随机差分与 `MA2(MA2)`/`EMA(RSI)` 反例全过；`heavy_dag_100k` 达标；8 周期 `RSI-WILDER < 7 MiB`；`Store`/`PriceScale` Fuzz 通过 | `0009-chunked-soa-and-lod-pyramid.md`、`0010-unified-compute-dag.md` |
| **M2 单轨渲染与 PNG 导出** | `gfx.Painter`/`Tape` 定型、`internal/render`、`internal/raster` + 接通 `basic` 与 `cmd/winbench` | 6 路画布信号 + 2 路低频元数据信号、单轨 `RenderPass[]`、覆盖全活动轴的 `panSlab`、双范围窄尾区、池化光栅器与 `PreparePNG` | `nsgotest` 零误重录与末根 5 类读数同步刷新断言；250 根常态与 100k `FitAll` 全景分别验收（双口径命令预算达标）；4 项微基准不劣于 M0 基线；PNG 黄金图与并发编码 `-race` 通过 | `0011-frame-state-signals-and-single-track-render.md` |
| **M3 交互、插件与首轮压测** | `internal/interact`、根包覆盖层插件公开接口与适配器、`SyncGroup` | 正交 HSM + `Clock`、统一 `HitTest`、开放 `OverlaySpec` 注册表 + 10 内置、增量 Command 撤销栈、新版 JSON 编解码、`SyncGroup` 像素/时间节流 | 零 `time.Sleep` 全量交互与原子恢复回归；`examples/external-host` 跑通自定义画线插件全生命周期；**第一次 Windows 11 `-RequireOfficial` 正式六轮压测全绿** | `0012-orthogonal-hsm-and-overlay-plugins.md` |
| **M4 API 冻结、工作台重写与验收** | 根包 API 冻结、`examples/workstation` 完整重写、独立诊断 Profile 与生产回归 | 完整四皮肤工作台（双 Y 轴对比、自定义插件演示、PNG 导出、分屏 `Untracked`）；`v1.0.1` 回归资产全量迁移清单；独立诊断 Profile；实机截图与人工交互核验 | 托管 CI 全绿；四皮肤 × 100%/125%/150% 实机截图与操作记录；**第二次 `-RequireOfficial` 正式六轮全绿**；独立生产宿主真实回归通过后合入主干 | `0013-public-api-boundary.md` |

## 3. 阶段 M1：纯 Go 内核底座（分 M1.1–M1.6 六批）

### 3.1 `internal/gfx` — 零外部依赖绘图原语层

* **M1 最小交付集**：`Color`（`uint32` RGBA，透明度归属颜色值而非全局状态）、`Point`、`Rect`、`Segment`、`FontSpec`、`TextAlign`、`TextBaseline`、`MarkerGlyph`、`DirtyMask`（强类型掩码，供 `interact`/`render`/根包共用）、`PixelAlign`（支持 `Disabled: true`）与最小 `TextMeasurer` 接口。
* **推迟到 M2 定型**：批处理 `Painter` 与不可变 `Tape` 在 M2 与屏幕 `nsgoPainter`、离屏 `internal/raster` 两大后端同步定型，避免在没有消费端时过早冻结方法集造成返工。

### 3.2 `internal/data` — Chunked SoA + 3 层块内金字塔

#### 显式分态不变式与 $O(1)$ 位运算定位

取 `ChunkSize = 4096`（$2^{12}$），显式区分三种表状态：
1. **空表**：`len(chunks) == 0 && count == 0`。
2. **单块表（`len(chunks) == 1`）**：允许任意合法区间 `0 <= start < end <= 4096`（小数据集可按实际长度起步、前插或追加跨阈值时升格至 4096，避免多图分屏的小样本内存浪费）。
3. **多块表（`len(chunks) > 1`）**：`chunks[0]` 严格右对齐（`end == 4096`），所有中间块严格满块（`start == 0 && end == 4096`），`chunks[last]` 严格左对齐（`start == 0`）。

在该不变式下，逻辑下标 `i` 到物理块的定位恒为纯算术 $O(1)$：

```go
phys := i + s.chunks[0].start
c := s.chunks[phys>>12]
off := phys & 4095
```

```go
package data

const (
	ChunkShift = 12
	ChunkSize  = 1 << ChunkShift // 4096
	ChunkMask  = ChunkSize - 1
	AggL0Size  = 64              // 64 bars -> 64 nodes/chunk
	AggL1Size  = 512             // 512 bars -> 8 nodes/chunk
	maxMag     = 1e100
)

type Bar struct {
	Timestamp                      int64
	Open, High, Low, Close, Volume float64
}

type AggNode struct {
	MinLow, MaxHigh float64
	MaxVolume       float64 // 常规视图成交量自动缩放用单根最大值
	SumVolume       float64 // LOD 聚合桶与测距区间汇总用总成交量
	FirstOpen       float64
	LastClose       float64
	MinPos, MaxPos  uint16  // 块内极值相对位置，供折线/面积 M4 抽稀还原极值先后序
	Valid           bool
}
```

#### 核心操作与复杂度口径

* **前插（`Prepend`）**：先完整校验严格升序与 `page[last].Timestamp < firstTS`。
  * 单块表场景：若 `end + added <= 4096` 原地合并（保持单块）；若超出 4096，则将旧单块迁入尾块并令新数据从后往前切分为满 4096 块，确保新 `chunks[0].end == 4096`。
  * 多块表场景：先用 `page` 尾部填满现有 `chunks[0]` 的 `[0, start)` 空槽，再将剩余部分向前切分为满块，仅新 `chunks[0]` 留有左侧空槽。
* **尾部更新（`Update`）**：幂等相等直接返回 `changed=false`；同时间戳原地修改尾块，并**从对应 64 根子段与 8 个 L0 节点重算** `L0 -> L1 -> L2`（禁止 `sum += newVol - oldVol` 差值更新防浮点漂移）；超出 4096 时封存当前尾块并新建尾块。
* **区间聚合（`RangeAgg`）**：边缘块下钻 `l1`/`l0`，完整块直接读取 `l2`。跨 $B$ 个完整块的复杂度为 **$O(B)$**（100,000 根仅 25 块，单次查询微秒内完成）；跨块树索引按实测需要再定。
* **全景 LOD 采样（`QueryLOD`）**：OHLC 桶输出 `(FirstOpen, MaxHigh, MinLow, LastClose, SumVolume, MaxVolume)`；折线/面积 M4 抽稀利用 `MinPos`/`MaxPos` 还原桶内极值先后序并约定并列极值取舍规则；明确量柱在 LOD 模式下使用桶内聚合口径且绘制与量程计算统一。

### 3.3 `internal/compute` — 统一同步计算 DAG + 2 层指标金字塔

全链路采用确定性单线程同步计算，消除异步重放队列与 Y 轴二次跳变：

* **统一节点模型**：默认 MA5/10/20、VOL-MA、日内 VWAP（按 `*time.Location` 切自然日）、13 个内置指标、宿主自定义 Go 节点及组合衍生节点（如 `EMA(RSI(14), 9)`、`MA2(MA2(Close))`）全部统一为 DAG `Node`。`refCount == 0` 时释放输出列休眠，重新订阅时重建。
* **2 行尾部检查点 + 批量与尾根路径分离**：
  * 递推节点继承 `v1.0.1` 的 2 行尾部检查点（`prevCheckpoint`、`curCheckpoint`），不落盘全历史状态。
  * `RingSMA`、`RingWelford`（窗口基准平移 $d = x - \text{ref}$ + 每 4096 根重锚定）与 `MonotonicDeque` **仅在 `Reset` 与 `Prepend` 批量扫区间时作为局部状态机使用**（把批量复杂度降为 $O(N)$）。
  * `UpdateTail` 单行更新（特别是 `appended == false` 高频替换末根）对滑窗节点直接做窗口扫描或基于 `N-2` 标量快照的无损重算，彻底规避 `MonotonicDeque` 弹出极值不可回滚与 `RingWelford` 反复减旧加新产生负方差 `NaN` 的缺陷。
  * CCI 默认使用连续列切片双遍扫描，大周期有序滑窗按实测决定。
* **DAG 级联前插脏区间传播**：
  * 首版对组合节点、递推节点与未声明增量能力的自定义节点执行完整重算，确保正确性优先；
  * 启用增量前插时按拓扑序传递脏区间 `[0, dirtyEnd)`：多输入取并集，无状态滑窗向右扩展 `min(N, maxParentDirtyEnd + Lookback - 1)`，任意上游 `Stateful` 或全量重算传染其全部下游。
* **独立 `OutputStore` + 2 层极值金字塔**：
  * 每个 `OutputStore` 独立维护 4096 满内部块（不强绑 `data.Store.chunks[0].start`），对外按逻辑下标读写；`internal/compute` 内部批量算子直接接收 `*data.Store` 与 `*OutputStore` 指针按块读取连续切片，避免热循环接口虚调用。
  * 每块每列附带 **2 层极值金字塔**（L0 每 256 根 1 节点共 16 个 + L1 整块 1 节点 = 17 节点/块，含 `Min`/`Max`/`First`/`Last`、极值先后位置与 `HasNaN` 断点标志）。测算 8 周期 `RSI-WILDER` 100,000 根纯数据 6.55 MiB + 金字塔约 136 KiB，合计约 **6.69 MiB**（稳定低于 `< 7 MiB` 门禁），同时保障全景 M4 抽稀不跨 `NaN` 错误连线。

### 3.4 `internal/scene` — 统一 `Pane / Axis / Series`、`FitAll` 与只读混合锚点

```go
package scene

type AxisSide uint8
const (
	AxisRight AxisSide = iota
	AxisLeft
	AxisOverlay // 独立比例尺但不占左右刻度槽
)

type ScaleMode uint8
const (
	ScaleLinear ScaleMode = iota
	ScaleLog
	ScalePercent // ScaleIndexed 移至 M5
)

type AlignMode uint8
const (
	AlignExact AlignMode = iota // 精确时间戳匹配，缺失处输出 NaN 断开
	AlignFloor                  // 取副 Store 中 <= primaryTS 的最近一根
)

type AxisSpec struct {
	ID               AxisID
	Side             AxisSide
	Mode             ScaleMode
	PinZero          bool
	ManualScale      *Bounds
	Precision        int
	UnitSuffix       string
	TopMarginFrac    float64 // 仅 AxisOverlay 生效，例如 0.80 表示仅占用底部 20% 高度
	BottomMarginFrac float64
}
```

* **统一布局与双轴全局对齐**：`DefaultStockPreset()` 预装 `"price"`（不可删/不可折叠，Weight `3.6`）和 `"volume"`（`PinZero: true`，Weight `1.1`），全部窗格走同一连续权重公式。当任意窗格挂载 `AxisLeft` 或不同轴宽时，所有窗格的绘图区左右边界统一取全局最大左轴宽与最大右轴宽，保证垂直十字线与共享时间轴对齐。
* **常规缩放 + 独立 `FitAll` 全景模式**：常规缩放保留实用最小柱距（默认 `minSpace = 2.0`，支持缩放至合理紧凑视图）；另设独立 `FitAll` 模式，数据非空时按 `space = plotWidth / float64(count)` 动态计算，在 `1280×720` 开启双轴下真实完整展示 `[0, 100000)`。窗口尺寸变化、双轴显隐切换与历史前插后自动重算 `FitAll` 柱距；用户手动滚轮缩放、框选或平移时显式退出 `FitAll`。当 `space < 1.5` 时置位 `LODActive = true`。
* **跨标的对齐（常规 vs LOD）**：非 LOD 模式下对可见区间 `[r.From, r.To)` 执行双指针归并（$O(V + \log N)$）；`LODActive` / `FitAll` 模式下改为按主图每个像素桶的时间窗 `[bucketStartTS, bucketEndTS]` 查询副标的 `Store` 金字塔，复杂度降至屏幕宽度级 $O(W)$。
* **只读混合未来锚点**：
  ```go
  type Anchor struct {
      Timestamp  int64   `json:"timestamp"`
      OffsetBars int     `json:"offsetBars,omitempty"` // 校验 0 <= OffsetBars <= MaxOffsetBars
      Value      float64 `json:"value"`
  }
  ```
  * `Pane` 与 `Axis` 归属覆盖层本体（避免单覆盖层跨轴歧义），空 `Axis` 确定性回退该窗格主轴；
  * 渲染与命中阶段只读解析 `idx := baseIdx + anchor.OffsetBars`（显式定义 `Store.Index(ts)` 未精确命中时的离屏/未加载边界行为）；`UpdateBar` 永不静默修改已存覆盖层的 `Anchor`，仅用户拖拽落回真实 K 线时由拖拽命令规范化为 `(realTS, 0)`。

### 3.5 M1 分批实施与出口门禁

| 批次 | 交付内容 | 验证重点 |
| --- | --- | --- |
| **M1.1** | `internal/gfx`（最小集）、`internal/data` 分块存储、索引与校验 | 与连续数组对照，覆盖 `0 / 1 / 4095 / 4096 / 4097` 根前插与追加、非法批次保留旧快照 |
| **M1.2** | `RangeAgg`（含 `MaxVolume`）与 OHLCV/M4 LOD 聚合 | 对照逐根扫描，覆盖跨块、极值先后序、并列极值、断点与成交量口径 |
| **M1.3** | `internal/compute` DAG、MA、EMA、组合指标 + 根包公开计算接口 | `examples/external-host` 通过根包加载数据、注册节点并读取结果；环依赖拒绝 |
| **M1.4** | 前插脏传播、无损单行尾根更新、检查点与休眠恢复 | `MA2(MA2(Close))` 与 `EMA(RSI(14), 9)` 前插反例、重复替换末根、上游改参、删除与恢复对照 |
| **M1.5** | 其余内置指标与 VWAP | 13 内置指标 + MA + VWAP 的 5,000 步随机差分（误差 $\le 10^{-9}$ 或同为 `NaN`）、高价窄幅 BOLL 与时区切换；8 周期 `RSI-WILDER < 7 MiB` |
| **M1.6** | `internal/scene` 窗格、双轴、`AxisOverlay`、`FitAll`、跨标的 LOD 对齐与混合锚点 | 双轴正反投影误差 $\le 10^{-9}$、1280×720 开启双轴 `FitAll` 真实可见 `[0, 100000)`、跨标的 `AlignExact`/`AlignFloor` 与未来锚点解析、`heavy_dag_100k` 计时与 Fuzz 种子回放 |

## 4. 阶段 M2：单轨渲染、6+2 路信号扇出与 PNG 导出

### 4.1 `FrameState + DirtyMask`、6 路画布信号与 2 路低频元数据信号

内核保持零 NSGo 信号，通过 `Commit(mask gfx.DirtyMask)` 分层懒更新 `*FrameSnapshot`（`LayoutSnap`、`ScaleSnap`、`CursorSnap` 独立指针复用，纯 `DirtyCursor`/`DirtyHover` 不重算布局、量程与跨标的对齐）。根包 `Chart.commit(mask)` 在单次 `scope.Batch(...)` 内按掩码位递增修订信号：

| 修订信号 | 驱动对象 | 响应的 `DirtyMask` | 隔离与下游 `Memo` 约束 |
| --- | --- | --- | --- |
| `baseRev` | 底图 + 保留式拖动条带 | `DirtyData \| DirtyViewport \| DirtyScale \| DirtyLayout \| DirtyTheme` | 光标、悬停、画线、测距、同量程尾根零重录 |
| `tailRev` | 窄尾区层 + 最新价线/浮标 | `DirtyTail \| DirtyScale \| DirtyLayout \| DirtyTheme` | 稳态 10 Hz 局部快路径；最新价移出 `cursorRev` 避免与鼠标互相误刷 |
| `chromeRev` | 固定左右 Y 轴、窗格标题、图例、固定顶栏 | `DirtyScale \| DirtyLayout \| DirtyTheme` + 尾根命中读数 | **`panSlab` 新建、单调扩宽与松手时同步递增**，防止双轴刻度与条带 K 线错位 |
| `overlayRev` | 持久画线与 K 线标记 | `DirtyDrawings \| DirtyMarkers \| DirtyViewport \| DirtyScale \| DirtyLayout \| DirtyTheme` + 末根依附标记 | 独立于底图与定格测距 |
| `interactRev` | 悬停高亮、测距尺、框选、分割线引导、磁吸环（`Dynamic` 按需挂载） | `DirtyHover \| DirtyMeasure \| DirtyOverlayUI \| DirtyViewport \| DirtyScale \| DirtyLayout \| DirtyTheme` | 下游用值可比 `Memo` 拆出 `hoverKey`/`measureRev`/`boxZoomRect`/`dividerGuideY`，防悬停误刷定格测距；`Dynamic` 内 `Memo` 绑定子 `Scope` |
| `cursorRev` | 十字线细条 Transform、悬浮 OHLCV、轴浮标 | `DirtyCursor \| DirtyScale \| DirtyLayout \| DirtyTheme` + 停在末根时的 `DirtyTail` | 下游拆 `geom` 与 `paint` 值可比 `Memo`，同柱移动仅 `Transform` 平移零重录提示框 |
| `toolRev`（低频） | 宿主 UI 查询 `ActiveTool()` / `ActiveOverlayKind()` | 仅工具模式切换 | 与高频画布信号隔离，平移与悬停不触发宿主工具栏重建 |
| `overlayMetaRev`（低频） | 宿主 UI 查询 `SelectedOverlay()` / `SnapshotOverlays()` / `CanUndo()` | 仅覆盖层增删改选与撤销栈变更 | 与高频画布信号隔离，预览与悬停不触发宿主画线列表重建 |

#### 同量程末根更新（`DirtyTail`）的 5 类同步刷新契约

| 场景 | 必须同步刷新的内容 | 验收要求 |
| --- | --- | --- |
| 同量程末根变化 | 尾区、最新价线与价格浮标 | 底图零重录 |
| 光标或图例读取末根 | 悬浮提示框、固定顶栏 OHLCV、窗格图例指标值 | 光标下标与量程不变时读数仍实时更新 |
| 测距覆盖末根 | 测距统计（价差/涨跌幅/成交量）与显示文本 | 仅刷测距层，不刷底图与画线 |
| 可见标记依附末根 | 受影响标记位置与样式 | 无依附末根标记时不触发重录 |
| `FitAll` 全景末根变化 | 最后一个聚合桶、与相邻桶接线及相关读数 | 逐帧对照全量重绘像素一致 |

### 4.2 单轨 `RenderPass[]`、尾区双范围与双 Y 轴 `panSlab`

* **统一规则、按需选段**：`BackgroundPass` → `GridPass` → `SeriesPass` → `MarkersPass` → `DrawingsPass` → `LastPricePass` → `MeasurePass` → `AxesPass` → `LegendsPass` → `TooltipPass` → `HoverPass` → `CrosshairPass` → `BadgesPass` 共用同一套坐标映射、像素对齐、图元原语、文本度量与绘制顺序；按调用场景传入 `RenderScope` 选择执行的 Pass 子集，不牺牲局部刷新与拖动复用收益。
* **尾区双范围上下文**：`SeriesPass` 接收 `TailContext{BarRange, ConnectRange, OffsetX, BaseTailClipX}`：离散柱体（蜡烛/成交量/柱状与点状指标）仅绘 `BarRange = [last, last+1)` 防止半透明二次叠乘；连续折线/面积绘 `ConnectRange = [last-1, last+1)` 保证接缝连贯且底图按 `BaseTailClipX` 像素裁剪。
* **局部原点 UI 组件**：浮窗、图例、固定顶栏、轴浮标、十字线与最新价统一按 `(0, 0, w, h)` 局部原点绘制，屏幕走 `Style.Transform` 零重录平移，离屏导出走 `Painter.Save/Translate/Restore`。
* **双 Y 轴下的 `panSlab` 与时间轴统一**：
  * 引入 `AxisLeft` 后，`-pan` 外层 `Overflow: Hidden` 裁剪容器定位在 `Left: plotLeft, Width: plotWidth`；
  * `panSlab` 的可复用判定与单调 `union` 扩宽覆盖**每个窗格的全部活动轴**（含 `AxisLeft` 与 `AxisOverlay`），物理像素上限维持 `8,000,000 px`；
  * `-tail` 定位在 `plotLeft + tile.left`，其 `PixelAlign` 偏移必须计入 `plotLeft` 以保证 125%/150% DPI 无接缝；
  * 普通态与 `panSlab` 统一采用柱距/时间周期刻度，彻底消除松手时时间刻度跳变。

### 4.3 `gfx.Painter` / `gfx.Tape` 与 NSGo `v0.7.0` 适配

* **矢量友好批处理接口**：`gfx.Painter` 提供 `FillRects`、`StrokeSegments`、`StrokePolyline`、`FillPolygon`、`RoundRectPanel`、`DrawText`、`ClipRect(gfx.Rect)`，复用会话级临时切片缓冲；每调用显式传 `gfx.Color`（含 Alpha），`PixelAlign` 支持 `Disabled: true`，为 M5 接入 SVG 留足接口兼容。
* **屏幕热路径直写 `nsgoPainter`**：直接录制到 `*core.Drawing`（复用 NSGo `canvasNode` 池），不经 `gfx.Tape` 二次中转。遵循三项 NSGo `v0.7.0` 源码级优化：
  1. 用 `BeginPath().Rect(...).Fill()` 替代 `d.FillRect`，消除 `new(Path)` 与 `tracked()` 堆分配；
  2. 在 `nsgoPainter` 内缓存 `dash` 切片，避免高频调用 `SetLineDash` 触发 `slices.Clone` 堆逃逸；
  3. `MarkersPass` 与 `DrawingsPass` 按窗格合并 `ClipRect`（每窗格 1 次而非逐元素 1 次），规避 Windows Direct2D 高频 `pushLayer`。
* **屏幕文本度量**：屏幕端 `gfx.TextMeasurer` 直接封装 NSGo `v0.7.0` 公开的 `(*core.Scope).MeasureText`（与 `Canvas.Draw` 共用 1024 项 `TextMetricsCache`），彻底删除旧版 `estimateTextWidth` 与 `drawing.textBoxes` 渲染副作用缓存。在 `HitTest` 等非响应式路径调用时必须包裹 `core.Untracked`，避免意外订阅内部 `fontsRead` 信号。
* **纯 Go 管线可测性**：仅 `nsgoPainter` 与 NSGo 视图绑定依赖 `nsgo/core`，其余 `RenderPass[]` 编排纯 Go 实现，可在无 `nsgotest` 环境下跑纯 Go 单元测试与录制微基准。

### 4.4 `internal/raster`（独立池化软件光栅器与 PNG 导出）

* 为 `StrokePolyline` 补齐 `miter`（`miterLimit=4` 退化 `bevel`）与 `round` 拐角连接。
* 单次 `Rasterize(tape, opts)` 会话内复用 `vector.Rasterizer` 与 `image.Alpha` 临时遮罩（仅清零活动子矩形）；`effA == 255` 的轴对齐填充走连续行切片直写；`BaselineMiddle` 偏移公式与 NSGo 保持一致。
* 会话级有界字形图集（若实测基准证实有效再启用，上限 512 字形，禁止全局无限 map）。
* 保留 `ExportOptions` 安全上限（逻辑宽 `[136, 4096]`、高 `[140, 4096]`、`PixelRatio <= 3.0`、总物理像素 $\le 16{,}000{,}000\text{ px}$）。`PreparePNG` 在引擎线程录制不可变 `gfx.Tape` 并完成全部文本度量，后台编码闭包绝不持有 `*core.Scope`。

### 4.5 M2 出口门禁

* 接通 `examples/basic` 与 `cmd/winbench`（最小运行路径）。
* 无窗口 `nsgotest` 断言：光标移动、悬停、测距预览、同量程尾根更新零误重录底图与无关层；末根 5 类读数同步刷新断言全绿；折叠轴与隐藏轴回归通过。
* **双场景分别验收**：
  * **250 根常态场景**：录制命令数守住 2,000 `Ops` 预算；
  * **100,000 根 `FitAll` 全景场景**（1280×720 开启双轴 + 默认均线 + BOLL + MACD + 2,000 标记）：先断言真实可见 `[0, 100000)`、首尾时间戳及左右边界命中，再逐桶核对 O/H/L/C、极值先后、成交量与 `NaN` 断点；执行**双口径命令预算**（`gfx.Tape` 批处理提交 $\le 120$ 次，`core.Drawing.Ops` 实际图元/顶点数 $\le 8{,}000$ 条，单帧录制耗时 $< 1\text{ ms}$）。
* 微基准对照 M0 基线：`BenchmarkRecordPlot250`、`BenchmarkTailUpdate`、`BenchmarkPanSlabReuse`、`BenchmarkExport1080p` 不劣于 `v1.0.1` 实测基准。
* 离屏导出回归：固定字体（`gomono.TTF`）PNG 黄金图容差比对（1x / 1.5x / 2x）+ `PreparePNG` 后台并发编码 `-race` 测试通过。

## 5. 阶段 M3：交互正交 HSM、开放覆盖层插件与联动

### 5.1 正交分层状态机（`ToolMode × DraftStep × GestureSession`）+ 可注入 `Clock`

* **完整状态与手势收口**：`ToolMode`（`ToolIdle` / `ToolDrawing` / `ToolMeasure` / `ToolBoxZoom`）与多步草稿阶段 `DraftStep`、活跃手势 `GestureKind`（`None` / `AxisDrag` / `DividerDrag` / `BoxZoomDrag` / `MeasureDrag` / `OverlayDrag` / `ViewportPan` / `GestureConsumed`）正交建模。显式定义转移表，保持既有交互行为：测距落第 1 点、多点画线落第 1/2 点后允许拖拽平移视窗寻找下一点且保留已确认锚点。
* **零闭包可变状态**：双指缩放（`OnPinch`）与滚轮/触控板翻页防抖（`OnWheel`，200 ms）连同轴双击复位（350 ms）全部收归 `internal/interact` 并经可注入 `Clock` 计时，测试零 `time.Sleep`。
* **失焦与打断防护**：`PanBegan` 置 `suppressClick = true`；手势中途切工具或按 `Escape` 回滚原会话并转入 `GestureConsumed` 吞掉余下事件；根包 `bindInput` 同时接线 `core.View.OnBlur` 与 `core.Env.Lifecycle()`，确保无焦点拖动后切换窗口也能清空 `shiftHeld`/`ctrlHeld`/磁吸/悬停并终止未完成拖拽。
* **强类型脏掩码**：`EventResult.Dirty` 直接使用 `gfx.DirtyMask`，消除跨包裸 `uint32` 位漂移风险。
* **测距聚合**：`MeasureStats` 直接调用 `data.Store.RangeAgg(lo, hi)`，移除手工历史聚合缓存。

### 5.2 统一纯函数 `HitTest` 与开放 `OverlaySpec` 插件体系

* **唯一命中优先级**：`Axis`（右/左轴） > `PaneDivider` > `OverlayHandle` > `OverlayBody`（逆绘制序；隐藏跳过，锁定停止穿透） > `PlotArea`。
* **未来区锚点初筛修正**：普通历史覆盖层按 `[minTS, maxTS]` 初筛；含 `OffsetBars > 0` 或 `UnboundedTime() == true` 的覆盖层跳过原始时间戳初筛（按解析后索引区间或数据版本缓存范围判断），杜绝未来区画线在基准时间戳滑出左边界后被误剔除。
* **根包公开插件接口与安全边界**：
  * 根包导出公开 `OverlaySpec`、`Overlay`、`OverlayFrame`（只读视图）、`OverlayPainter`、`SnapResult` 等接口与值类型，内部适配到 `internal/interact` 与 `internal/gfx`；
  * `ApplyDrag` 显式返回更新后的覆盖层与磁吸结果（驱动磁吸高亮环），跨历史实 K 线与未来区的锚点整体平移统一调用 `OverlayFrame.ShiftAnchor(a, deltaBars, deltaY)`；
  * `Paint(..., draft bool)` 明确允许 `1 <= len(Points) <= maxPts` 草稿态绘制；
  * `Points` 与 `Props`（`json.RawMessage`）在写入、快照与增量 Command 撤销栈入栈/出栈时全部深拷贝，校验合法 JSON 语法与字节上限，防止插件通过共享切片污染历史快照。
* **增量 Command 撤销栈与新版持久化**：
  * `AddOverlayCmd` / `DeleteOverlayCmd` / `UpdateOverlayCmd` / `BatchCmd` 单次常规编辑 $O(1)$；
  * `RemovePane` / `RemoveAxis` 同步清理撤销栈中关联条目，防止 `Ctrl+Z` 复活孤儿覆盖层；
  * 新版 `OverlayDocument` 显式标注文档 Schema 版本号（`Version: 2`），遇旧版 `Version: 1`、未知版本、跨品种、缺失窗格/轴或越界 `OffsetBars` 整批原子拒绝。

### 5.3 `SyncGroup` 全景适配

* 保留 `[ts, nextTS)` 跨周期区间对齐与 `SetSyncLatestBarEnd`；远端光标仅触及 `cursorRev` / `chromeRev`（绝不触碰 `baseRev`）。
* **拖动同步节流**：废弃按 `panSyncAccum >= 1.0`（1 根 K 线）触发时间范围广播，改为按屏幕像素位移（`>= 4 pt`）或时间节流（`>= 16 ms`）广播并在松手时补发最终对齐，避免 `FitAll` 下 1 像素跨数十根 K 线导致联动图每帧重录。
* **跨周期柱距钳制**：区分同周期（允许同步至 `FitAll`）与跨周期（按目标图合理最小柱距钳制并居中对齐时间戳），防止粗周期把细周期图压成纯色块。

### 5.4 M3 出口门禁

* 全量交互回归通过（零 `time.Sleep`），覆盖多步草稿态平移、失焦防粘键、未来区锚点、原子恢复拒绝旧版 `v1`/畸形 JSON、`RemovePane` 撤销栈清理与跨图联动。
* `examples/external-host` 独立模块实现并跑通 1 个自定义 `OverlaySpec` 插件的完整生命周期（注册、绘制、命中、拖拽、撤销/重做、序列化恢复与 PNG 导出）。
* **第一次 Windows 11 实机正式六轮压测**（`pwsh -File .\scripts\run_winbench.ps1 -RequireOfficial`）全部 PASS，归档候选提交 SHA 与二进制哈希确认实测对象为新内核实现。

## 6. 阶段 M4：公开 API 冻结、工作台重写与发布验收

### 6.1 根包 `klinechart` 薄外观最终冻结

* `Chart` 结构体收敛为约 10–15 个内聚字段（`scope`、`store`、`compute`、`scene`、`interact`、`renderer`、`sync`、`history`、`series/gen`、`opts` 及 6+2 路修订信号）。
* 保留 `DataToScreen` / `ScreenToData`（含 `PaneID`/`AxisID` 映射）等核心公开坐标接口以支撑宿主与 `cmd/winbench`。
* 统一错误 Sentinel：`ErrInvalidBar`、`ErrBarOrder`、`ErrSeries`、`ErrHistoryRequest`、`ErrHistoryPage`、`ErrPane`、`ErrAxis`、`ErrIndicator`、`ErrOverlay`、`ErrExport`、`ErrSync`、`ErrInvalidDocument`。

### 6.2 三端示例完备与旧版回归资产迁移

* **`examples/basic`**：最简新 API 接入 + 10 万根 `FitAll` 全景缩放演示。
* **`examples/workstation`**：从 M0 占位完整重写为正式四皮肤中文工作台，接入低频 `toolRev`/`overlayMetaRev` 消除悬停与窗口缩放重建，新增双 Y 轴对比标的、1 个宿主自定义覆盖层插件（如盈亏比框）与 PNG 导出，保留分屏 `core.Untracked` 动态挂载。
* **`examples/external-host`**：独立 Go Module 覆盖组合计算 DAG、自定义覆盖层插件与 `PreparePNG` 后台并发编码测试。
* **既有回归资产核对**：逐项核验 [audit_regression_test.go](../audit_regression_test.go)、[axis_interaction_test.go](../axis_interaction_test.go)、[chart_history_test.go](../chart_history_test.go)、[chart_session_test.go](../chart_session_test.go)、[input_regression_test.go](../input_regression_test.go)、[overlays_test.go](../overlays_test.go)、[sync_test.go](../sync_test.go)、[pan_test.go](../pan_test.go) 中的历史边界用例已在新实现中等价覆盖。

### 6.3 四项合入主干验收门禁

1. **托管 CI 与独立模块消费全绿**：`gofmt -l .`、`golangci-lint run ./...`（主模块与 `external-host`）、`go test -race ./...`、`go vet ./...`、9 包 `boundary_test.go`、Fuzz 种子回放、Windows x64 `CGO_ENABLED=0` 四入口构建，并在合入前使用去掉本地 `replace` 的独立宿主按候选提交 SHA（或伪版本）经临时模块代理解析并构建通过。
2. **Windows 11 实机视觉与交互核验**：在干净候选上用 [capture_workstation.ps1](../scripts/capture_workstation.ps1) 采集四皮肤 × 100% / 125% / 150% 物理截图，另附人工操作记录验证双轴切换、未来区拖拽、`FitAll` 全景缩放、Alt+Tab 失焦后继续交互与长标签无遮挡。
3. **第二次正式六轮压测与独立诊断 Profile**：
   * `cmd/winbench` 跑通 10 万根 / 250 根真实可见 / `baseline` & `features` 各 3 轮 `-RequireOfficial` 严格口径（全部 PASS）；
   * 另以独立诊断入口运行 `panoramic_100k`、`heavy_dag_100k`、`overlays_512` 三个诊断 Profile，不修改 [winbench_official.ps1](../scripts/winbench_official.ps1) 的 6 记录硬校验与 [run_winbench.tests.ps1](../scripts/run_winbench.tests.ps1) 夹具。
4. **独立生产宿主回归**：接入真实历史分页 + 实盘行情（含 `Asia/Shanghai`、品种/周期切换与迟到请求拒绝），归档全部实测证据后合入 `main`（不发布 `v2.0.0` 标签，以主干目标提交 SHA 作为交付基线）。

## 7. 关键风险登记册与缓释措施

| 风险项 | 影响 | 缓释与可量化门禁 |
| --- | --- | --- |
| M0–M3 期间旧 `workstation` 阻塞编译与 CI | 无法保持干净树推进与 M3 压测 | M0 在 `refactor/m0-m4` 分支将 `workstation` 暂降为最小可编译占位，M4 完整重写 |
| `RingWelford`/`MonotonicDeque` 在高频尾根替换下漂移或丢极值 | 实时指标读数偏离参考实现或产生 `NaN` | 批量扫区间用滑窗，`UpdateTail` 走无损重算；5,000 步差分测试 $10^{-9}$ 拦截 |
| 10 万根 `FitAll` 全景下折线或跨标的对齐击穿帧预算 | 全景缩放掉帧或命令暴涨 | M2 强制双口径预算（批处理 $\le 120$，`Ops` $\le 8{,}000$，录制 $< 1\text{ ms}$）+ 副标的走金字塔桶聚合 |
| 双 Y 轴下拖动条带、窄尾区与固定 Y 轴接缝错位 | 拖动期价格刻度与 K 线偏离或高 DPI 接缝闪烁 | `chromeRev` 同步响应 `panSlab` 生命周期，`-tail` 计入 `plotLeft` 对齐，1x/1.25x/1.5x DPI 像素断言覆盖 |
| M5 接入 SVG 导出时被迫重改 `RenderPass[]` | 后期返工 | M2 强制 `gfx.Painter` 仅用轴对齐 `ClipRect`、显式颜色透明度与 `PixelAlign{Disabled}` 语义 |
| 历史 `v1.0.1` 边界行为在重写中回退 | 既有已修缺陷复发 | M0 保存基线，M4 合入前完成旧版回归用例逐项映射核销 |

## 8. 起步执行清单（M0 动作）

1. 从当前 `main`（`161eaa9`）切出 `refactor/m0-m4` 开发分支，`go.mod` 保持 `module github.com/shenjing023/KLineChart-nsgo` 不变。
2. 新增 `docs/adr/0008-refactor-scope-and-overlay-document-schema.md`，明确不兼容 `v1.0.x` API、不提供旧版 `v1` JSON 导入器、不发布 `v2.0.0` 标签及 M5 后置清单。
3. 在 `v1.0.1` 代码上补测并记录 `BenchmarkExport1080p`（固定字体 `gomono.TTF`、1920×1080，分别记录录制/光栅/编码耗时与分配），并在空闲 Windows 11 实机复跑归档一份干净的 `v1.0.1` 正式六轮对照结果。
4. 在 `refactor/m0-m4` 分支扩展 [boundary_test.go](../boundary_test.go) 的 9 包 AST 依赖矩阵，建立最小根包公开入口，将 `examples/workstation` 暂降为最小可编译占位，确保全仓 `go test -race ./...` 与 `examples/external-host` 通过。
5. 启动 M1.1（`internal/gfx` 最小集 + `internal/data` 分块存储与边界测试），后续按 M1.1–M1.6 逐批验证推进。
