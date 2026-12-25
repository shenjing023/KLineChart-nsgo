# KLineChart-nsgo 性能优化方案与分批实施计划（终稿）

> **文档状态**：交叉审核定稿（融合自审与 2026-12-24 Codex 审核报告全部有效反例与实测数据）
> **代码基线**：`38709f9a3bbbfab6360aa8369731e520e4fcf3f1`（Go `1.27.5` windows/amd64、NSGo `v0.7.0`）
> **硬件与观测环境**：Windows 11 x64（Build 26300）、AMD Ryzen 7 7735H（16 线程）、150% DPI、60 Hz。

---

## 1. 目标、性能边界与已拍板约束

### 1.1 实测边界与目标口径
所有性能提升均在不增加外部资源、不引入新的第三方依赖、不牺牲功能、正确性、稳定性与可维护性的前提下实施。各场景目标均为**待配对实验验证的假设**，最终以同机 `ABBAABBAAB` / `benchstat` 配对结果为准：

1. **物理与框架边界**：
   - Windows 60 Hz 显示器下 NSGo 普通 HWND 交换链同步等待 VSync（`Present1(sync=1, 0)` + `SetMaximumFrameLatency(1)`），刷新节拍固定为 `16.67 ms`。
   - 不修改 NSGo 源码且不引入 P5 `gpu.View` 时，`BenchmarkRecordPlot250/reuse` 与 `BenchmarkTailUpdate/MACD/same_range` 存在 NSGo `Drawing.op` / `Tree.commitRound` / `SnapshotDrawing` 框架下限，目标口径分别校准为 `30–45 µs`（2.5x–3.8x）与 `12–18 µs`（2x–3x）。
2. **高收益核心目标（预期 5x–100x）**：
   - 1080p 离屏 PNG 导出、512 覆盖层命中与绘制、100k 全景双轴对比完整刷新（含 `ComputeScales` + 录制）、100k 重型 DAG 全量重算与历史前插、100k 数据写入及 Windows 悬停/平移 GPU 合成负载。

### 1.2 已拍板约束（综合自审与 Codex 审核）
1. **先落 P0–P4（按 8 批推进），暂缓 P5 `gpu.View`**：仅使用 Go 标准库与 NSGo `v0.7.0` 公开 2D API，保持跨平台一致与可维护性。
2. **保留精确逻辑分桶边界（撤回 64 根 L0 对齐）**：`QueryLODInto` 严格保留原有 `[from, to)` 逻辑切分，杜绝均匀成交量出现 2 倍高度畸变；通过单次前向块/L0 游标合并桶内完整块来提速。
3. **严格守住数据、数值、视觉与并发契约**：
   - `Store.Replace` 先只读校验全批次再就地复用块，保证失败零破坏旧快照且不额外常驻备用缓冲池。
   - `AggNode` 收盘极值必须附带块内相对位置（`uint16`），保留桶内折线/面积图绘制先后顺序。
   - DAG 多核并行首版仅限已验证读写独立的内置节点，自定义宿主 `ComputeKernel` 严格保持原线程顺序；`WaitGroup` 同步汇合返回，零常驻后台 goroutine；`go test -race` 零竞态。
   - 离屏导出仅在最终物理像素全不透明时输出 RGB24（解决非整数 DPI 边缘半像素覆盖与半透明背景问题）；半透明折线拐角重叠作为独立像素语义修复项处理。
   - 保留 `boundary_test.go` 10 包 AST 依赖矩阵门禁与 `examples/external-host` 外部宿主兼容回归。
4. **裁减过度设计**：不引入 `16×16` 均匀网格、`CCI` 有序统计树、`EMA`/`KDJ` 局部早停状态机与非 ASCII 字形 LRU 缓存。

---

## 2. 实测基线与对照证据（`38709f9`）

| 场景 / 基准项 | 实测基线 | 堆分配 / 次数 | 关键证据与热点 |
| --- | ---: | ---: | --- |
| `BenchmarkRecordPlot250/reuse` | 114.9–124.7 µs | 1.28 KB / 28 | NSGo `FillText` 触发 `d.tracked()` 重放全部 K 线路径；Codex 仅调序原型实测 `62.2 µs`（**1.85x**） |
| `BenchmarkDiagnosticPanoramic100K`（纯录制） | 2.33–2.91 ms | 4.70 KB / 90 | `AlignLODForPrimaryInto` 50.7%、`drawComputeLOD` 13.2%、`QueryLODInto` 11.9%、`passMarkers` 2,000 次二分、`6,902 Drawing.Ops`（下限 ~0.24 ms）；Codex 调序+固定复用原型实测 `0.716 ms`（**3.25x**） |
| `internal/data.BenchmarkStoreQueryLOD100K` | 102.1–107.7 µs | 0 B / 0 | 300 桶逐桶 `RangeAgg` + `Timestamp` + 首尾碎片扫描 |
| `internal/compute.BenchmarkHeavyDAG100K/reset_100k` | 25.82–26.06 ms | 15.92 MB / 855 | 单核串行 + 4 遍内存流量（62 MB）+ 250 万次 `locate()` + `VWAP` 10 万次时区日历分解 |
| `internal/compute.BenchmarkHeavyDAG100K/prepend_200` | 19.04–21.29 ms | 11.33 MB / 626 | 5 个状态节点全量重算 100,200 根并重分配全部分块 |
| `BenchmarkDiagnosticOverlays512/hittest_512` | 117.1–123.3 µs | 0 B / 0 | O(N) 全扫 + `frameFor` 30.5% + 768 次 `FloorIndex` 双层二分 + 768 次 `math.Hypot` |
| `BenchmarkDiagnosticOverlays512/paint_512` | 211.7–301.7 µs | 13.37 KB / 385 | 384 次单线段切片逃逸 + 384 次独立 stroke + 重复 `frameFor`/`FloorIndex` |
| `BenchmarkTailUpdate/MACD/same_range` | 30.5–40.3 µs | 17.30 KB / 18 | NSGo `SnapshotDrawing` 占 80.6% 分配、`Tree.commitRound` 占 32.3% CPU、`compute.scanOutAgg` 占 8.87% CPU、`Model.Series()` + `ComputeScales` 占 11% 分配 |
| `BenchmarkExport1080p/total` | 93.7–105.2 ms（空闲 ~36 ms） | 9.85 MB / 310 | `record` 0.16–0.22 ms、`raster` 6.28–8.52 ms / 8.33 MB（`blendPixelSlice` 标量循环占 43.3%，2,500 次 `vector.Rasterizer`）、`png_encode` 82.9–95.4 ms / 1.15 MB（8.3 MB `opaque()` + 5 滤波穷举 + 单核 Level 6） |

---

## 3. 八步分批实施方案（P0 → P1b）

按风险由低到高、每批只验证单一核心变量推进；每批独立提交并通过全量门禁与同机配对对比后进入下一批。

### 第 1 批：P0 基准校准（补齐测量盲区，不改生产逻辑）

**目标文件**：`diagnostics_benchmark_test.go`、`render_benchmark_test.go`、`internal/data/agg_lod_test.go`、`internal/compute/compute_test.go`。

1. **全景完整刷新基准**：保留现有纯录制 `BenchmarkDiagnosticPanoramic100K`，新增 `BenchmarkDiagnosticPanoramicFullRefresh100K`（计时覆盖 `ComputeScales` + 录制，量化真实全景刷新的完整收益）。
2. **`Store.Replace(100k)` 独立基准**：区分冷分配首次替换与切品种重复替换。
3. **覆盖层多场景基准**：除固定点外，拆分首次构建、稳态连续移动、空白未命中、顶层命中、内置+自定义插件混排及数据/视窗失效重建基准；随机点正确性测试独立于性能基准。
4. **DAG 扩展基准**：补齐有上下游依赖的深链（如 `MA -> EMA -> Spread`）、含自定义宿主节点混排及单核 `GOMAXPROCS=1` 对照基准。
5. **1080p 导出对照基线**：固定 `gomono.TTF` 记录首用、稳态与并发 `PreparePNG` 下的 `record` / `raster` / `png_encode` / `total` 耗时、输出字节数与峰值/常驻分配。

---

### 第 2 批：P4a 录制调序与轻量绘制去重（已实测保底 1.85x，目标 2.5x–3.8x）

**目标文件**：`internal/render/{passes.go,ui_passes.go,nsgo_painter.go}`、`view.go`、`chart.go`。

1. **轴与时间刻度提前至 `passSeries` 之前**：
   - 将左右轴槽刻度、轴分隔线与底部时间槽刻度提前到 `passSeries` 之前录制，使 `passSeries` 发出大量蜡烛矩形与指标折线后不再调用 `FillText`，彻底规避 NSGo `Drawing.tracked()` 重放全部历史路径。
   - 非主图窗格内部标题（`pane.Label`）留在 `passBackground` 顶部 `PaneHeaderReserve` 留白带（不与柱体/K 线重叠），并通过渲染回归与离屏导出核验遮挡与 Z 序无退化。
2. **`NSGoPainter` 复用与状态去重**：
   - `Chart` 持有可复用 `painter render.NSGoPainter`（每次回调调用 `Reset(d)`）；在 `NSGoPainter` 缓存 `lastFill`、`lastStroke`、`lastLineWidth`、`lastAlign`、`lastBaseline`（`Save`/`Restore`/`Reset` 清空），减少冗余 `DrawOp`。
3. **内层绘制去重**：
   - 合并 `passGrid` 与 `passAxes` 刻度生成避免重复调用 `PriceTicks` 与字符串格式化；`PriceHollow` 上涨空心柱批量收集为单次 `BeginPath().Rect()...Stroke()`；`passMarkers` 按颜色合批三角形/方块消除 `[]gfx.Point` 逃逸；高频文本格式化（`passLegends`/`BuildOHLCVLines`/`FormatDate`）改用可复用 `[]byte` 缓冲与手写固定时间格式。
   - **验收门槛**：`RecordPlot250/reuse` 降至 `30–45 µs`；零底图重录与 5 项 `DirtyTail` 回归全绿；1080p 导出对比调序前后视觉一致。

---

### 第 3 批：P2a 覆盖层缓存、Z 序保真合批与撤销预算修复（`HitTest` 目标 50x–100x，`PaintAll` 目标 10x–14x）

**目标文件**：`internal/data/store.go`、`internal/interact/{overlay.go,hit.go,hsm.go,builtins.go}`、`overlays_api.go`、`internal/interact/interact_test.go`。

1. **先修复基线已复现的 `OverlayStore` 撤销预算缺陷**：
   - 现状中 `retainedHistoryBytes()` 排除当前活动 `s.items`，从空图恢复 300 条 × 16 KiB（4.87 MiB）后执行一次 `Undo` 会使历史字节突破 `MaxUndoBytes(4 MiB)`。
   - 修订规则：**在 `pushSnapshot`、`Undo`、`Redo`、`Clear` 等所有状态转换后统一校验 `MaxUndoBytes(4 MiB)`**；按先最旧后最新驱逐超限条目，若单步非活动快照本身超过 4 MiB 则不滞留于撤销/重做栈，严格保证非活动历史堆占用永远 `<= 4 MiB`（同步补充边界单测并更新 [API-STABILITY.md](../API-STABILITY.md) 说明）。
   - 在满足上述契约后，引入增量字节上界 `approxHistoryBytes`，仅当上界超限时执行精确去重扫描。
2. **区分 `Store.timeRev` 与 `Store.dataRev`**：
   - `Replace`/`Prepend`/`Append` 递增 `timeRev`（时间轴映射变更）；同时间戳末根 `Update` 仅递增 `dataRev`（价格变更），避免 10 Hz 改价使覆盖层锚点时间索引缓存频繁失效。
3. **两级懒缓存 + 保守包围盒 + 严守原始逆序命中**：
   - **L1 锚点索引缓存**（按 `(store.TimeRev(), overlayStore.Rev())` 失效）：预解析内置覆盖层锚点条形序号 `resolvedIdx [3]int`，消除 `FloorIndex` 双层二分。
   - **L2 平铺屏幕几何与保守 AABB 缓存**（按 `(layout, scales, overlayRev, timeRev)` 失效，**不建均匀网格**）：按图形种类构造保守包围盒——`HorizontalLine` 取全绘图宽度、`VerticalLine` 取全窗格高度、`RayLine`/`ExtendedLine`/`HorizontalRay` 取视口裁剪交点包围盒、`ParallelChannel` 含派生第四点、`TextAnnotation` 含测量文本宽高、全部外扩 `handleHitRadius + strokeWidth/2`；自定义插件标记为无可靠边界走原 `HitTest`。
   - **严守命中优先级**：按覆盖层原始逆序（从顶层到底层）合并遍历内置与自定义插件，手柄优先于主体，锁定图形继续阻断穿透；点距全用平方距离 `dx*dx + dy*dy <= r*r` 消除 `math.Hypot`。
4. **上下文复用、安全合批与降拷贝**：
   - `PaintAll` 按 `(pane, axis)` 外提构建 `OverlayFrame`（每窗格轴 1 次而非 512 次），复用 L1 `resolvedIdx`。
   - 仅对**视觉严格等价**的相邻、非选中、非悬停、同样式连续图元（如纯描边线段、纯不透明矩形）使用可复用 `segBatch` 合批；**禁止将重叠半透明填充矩形合并进单路径**（防止改变重叠区 Alpha 混色）；遇样式变更、半透明填充、文本、手柄或自定义插件立即 flush。
   - `OverlayStore` 维护 `byID map[string]int` 与只读 `peekByID`，将 `GestureOverlayDrag` 单次移动从 4 次深拷贝降至 1 次；消除 `overlays_api.go` 双重深拷贝。
   - **验收门槛**：随机种子 × 10,000 点击点交叉断言与暴力 `HitTest` 100% 一致（覆盖内置+自定义混排、锁定、隐藏、重叠、射线/水平线/文字框边缘）；屏幕与离屏导出验证半透明矩形叠压与 Z 序逐像素一致；实测首次构建、稳态命中、未命中与失效重建各分项耗时。

---

### 第 4 批：P3a 数据列存、精确分桶 LOD、跨标的对齐与零分配量程（全景完整刷新目标 6x–10x）

**目标文件**：`internal/data/{store.go,agg.go,lod.go}`、`internal/scene/{scene.go,scale.go,align.go,anchor.go}`、`internal/render/{state.go,passes.go}`、`chart.go`。

1. **`internal/data` 原子两步写入、精确逻辑分桶游标与收盘极值顺序**：
   - **`Store.Replace(bars)` 两步原子流程**：第 1 步纯只读 8 比较 IEEE-754 全批次校验（失败立即返回且 `s.chunks` 零修改）；第 2 步校验通过后就地复用 `s.chunks` 底层切片，按 4096 块单遍融合转置 + L0/L1/L2 聚合 + 64-bit 时间戳指纹 `tsHash`，`len(bars) >= 16384` 时按块 `WaitGroup` 并行构建。
   - **`AggNode` 收盘极值与先后顺序**：补充 `MinClose`/`MaxClose`（`float64`）与块内相对位置 `MinCloseOff`/`MaxCloseOff`（`uint16`），合并时保持“相等极值取首次出现”语义，供 `drawPrimaryOHLCLOD`（`PriceLine`/`PriceArea`）走金字塔替代 10 万根原始扫描。
   - **`QueryLODInto` 保留精确逻辑分桶**：保持 `[from, to)` 切分公式完全不变，改为单次前向块/L0 游标合并桶内完整 L0/L1 块、仅扫描首尾不足一块的边缘，消除每桶重复定位与 `Timestamp` 查找；对首块非零偏移、历史前插及平均桶宽 63/64/65 根逐桶校验与逐行参考结果完全一致。
   - 暴露同模块只读块切片访问方法供 `internal/compute` 与 `internal/scene` 直接切片遍历。
2. **`internal/scene` 跨标的缓存隔离、精确对齐快路径、零分配量程与标记缓存**：
   - **对比序列缓存隔离与精确对齐**：缓存按对比序列实例（`*data.Store` + `SeriesID` + `primaryRev` + `secondaryRev` + `vis` + `maxB` + `align`）严格隔离，覆盖多对比标的并存、同 ID 删除重建、前插、末根替换与离屏导出。`tsHash` 仅作快速排除；同指纹块首次命中时做确定性时间戳逐块比对并按 `(primaryPtr, primaryTimeRev, secondaryPtr, secondaryTimeRev)` 缓存确认结果，确认同构后直接走 `secondary.RangeAgg` 金字塔；异构块走连续 `[]int64`/`[]float64` 块切片直扫；`AlignFloor` 改单调游标消除 600 次二分。
   - **热路径零分配 `Layout` / `ComputeScales` 与容量回退**：
     - `FrameState.Commit` 解耦窗格/轴几何布局（仅 `DirtyLayout` 调 `Model.Layout`）与 40 B `Projection`（`DirtyViewport | DirtyData` 仅刷新 `Layout.Time`），拖动与行情更新跳过 `Layout`。
     - `ComputeScales` 使用栈上 `[16]accumEntry` 作为初始小容量切片缓冲（`accum := accumBuf[:0]`），超过 16 轴时自动 `append` 扩容，兼容合法的 18+ 轴配置；输出改为可复用扁平 `ScaleSet`（0 allocs）；提供 `Model.SeriesInto(dst)` 消除防御拷贝；`UpdateBar` 与 `pointerPan` 复用结果避免重复 `ComputeScales`。
     - `PriceScale` 预计算 `isLog`、`invSpan`、`logLow`、`invLogSpan`，消除线性除法与对数模式每次 `Y()` 5 次 `math.Log10`。
   - **`passMarkers` 2,000 标记索引缓存**：按 `(store.TimeRev(), markersRev)` 缓存标记对应条形索引，消除全景模式下每帧 2,000 次 `store.Index` 双层二分。
   - **验收门槛**：全场景逐桶与逐行参考结果一致；多对比标的、18 轴、删除重建、批次校验失败原子回滚单测全绿；`DiagnosticPanoramic100K` 纯录制降至 `0.35–0.55 ms`（4.5x–6.5x），`DiagnosticPanoramicFullRefresh100K` 提速 **6x–10x**。

---

### 第 5 批：P3b 多核计算 DAG、块切片内核与 O(1) 末根聚合（`Reset` 目标 10x–17x，`Prepend` 目标 13x–19x）

**目标文件**：`internal/compute/{output_store.go,dag.go,primitives.go,builtins.go,builtins_extra.go}`、`internal/compute/compute_test.go`。

1. **`VWAP` 日界区间缓存与单日增量前插**：
   - 缓存当日 `[dayStartMs, dayEndMs)`（UTC/固定偏移纯整除，含夏令时仅跨日调 1 次 `In(tz)` + 次日零点）；`Prepend` 仅重算 `[0, endOfDay(added))`（覆盖同日、跨日、夏令时、零成交量、下游窗口、前插后立即替换/追加末根全场景验证）。
2. **`OutputStore` 块复用、精确缺失值保护与 O(1) 末根聚合**：
   - `OutputStore.Reset` 复用已有 `chunks`；**仅对保证逐格覆写（含非有限输入显式写 `NaN`）的内置核省略全量 `fillNaN`**，自定义节点或可能跳过输出的内核维持 `fillNaN` 初始化，杜绝复用块泄漏旧值。
   - `rebuildAggAt` 末根原地替换时，同时核对旧值/新值有限性、`Min`/`Max` 索引与 `HasNaN`：若极值未收缩且无 `NaN` 状态翻转，直接 O(1) 原地更新 `l0`/`l1` 极值并跳过 256 行 `scanOutAgg`；否则回退扫描。
3. **块切片内置内核与受控内置并行**：
   - 内置内核按 4096 块直接读写连续 `[]float64` 切片并在写满每 256 行（热在 L1 缓存）同步归约 `l0`/`l1`（4 遍内存流量压为 1 遍）；`monotonicDeque` 改定长 2 的幂环形缓冲；`MA`/`VOLMA` 直接索引输入切片；`CCI` 去双缓冲与冗余 `lo/hi` 保持零漂移紧致循环。
   - `Engine.topoSort` 按 Kahn 层级分组 `waves`；当 `n >= 16384` 且同层存在 `>= 2` 个**已验证读写独立的内置节点**时，在 `Reset` 与 `Prepend` 中使用同步 `sync.WaitGroup` 并行计算并在每层汇合后统一更新 `Prepend` 传播范围 map；**自定义宿主 `ComputeKernel` 始终保持原线程顺序执行**。
   - **验收门槛**：15 个内置指标在随机/极值/NaN 缺口/长切短/切品种/跨日夏令时 10 万根序列上，单核与多核结果与旧实现逐点一致；`go test -race ./internal/compute/...` 全绿；`HeavyDAG100K/reset_100k` 降至 `1.5–2.5 ms`，`prepend_200` 降至 `0.8–1.5 ms`。

---

### 第 6 批：P1a 离屏光栅优化与标准库编码器实测对照

**目标文件**：`internal/raster/{raster.go,font.go}`、`export.go`、`internal/raster/raster_test.go`、`export_test.go`。

1. **像素语义修复（独立提交/测试点）**：
   - 独立修复半透明折线（如 4 px、Alpha 128）内角重叠双倍混色（采用精确不重叠截断或单段掩码），配局部像素断言。
   - 修复非整数 DPI（如 `801×401 @ 1.5x -> 1202×602`）背景下边缘半像素透明问题，并确保最终 RGBA 输出正确反预乘与处理 `Alpha == 0`。
2. **光栅器提速与池化**：
   - 对非轴对齐斜线段 `strokeSegPhysical` 采用紧致扫描行直接解析距离抗锯齿（不透明细线走圆帽衔接，半透明保持不重叠平头+单次拐角）；为不透明与半透明整行矩形填充提供内联特化行循环，消除每像素函数调用与边界检查开销。
   - `FontEngine` 引入零锁 ASCII `[96]cachedGlyph` 定长字形缓存（非 ASCII 回落 `DrawString`），并在全局/实例级按内容哈希缓存不可变 `*FontEngine`（持有独立字体字节副本，限制最大字节数与字号数，隔离并发写入）。
   - 同步路径池化 `render.Pipeline` 与 `gfx.Tape`；将 `physH` 分为 `K = min(GOMAXPROCS, 8)` 水平条带并行回放（预计算 `TapeOp` 物理 Y 区间剪枝）；`ExportImage` 保持返回独立 `*image.RGBA`，`ExportPNG`/`PreparePNG` 借还池化条带缓冲并保持并发安全与快照所有权隔离。
3. **标准库 PNG 编码器对照实验**：
   - 同机配对实测标准库 `png.DefaultCompression`、`png.BestSpeed`、`png.Encoder.BufferPool` 及其组合下的 `record` / `raster` / `png_encode` / `total` 耗时、输出文件体积、平均/峰值/回收后堆占用。
   - **进入 P1b 的决策门控**：若 P1a 完成后 `raster` 降至 `~1–2 ms` 而标准库 `BestSpeed + BufferPool` 编码仍主导端到端导出耗时（如 `> 15 ms`），再执行第 8 批 P1b。

---

### 第 7 批：P4b Windows GPU 显存保留层与窄十字线实机实验

**目标文件**：`view.go`、`chart.go`、`internal/render/passes.go`、`render_regression_test.go`、`audit_fix_regression_test.go`。

1. **`Scope.NewOffscreenImage` GPU 位图保留层（`-plot` 与 `-pan`）**：
   - `-plot` 挂载 `OffscreenImage`（Windows 侧 GPU `ID2D1Bitmap1`），仅在 `baseRev` 变化时 `Invalidate()`，在 `OnLayout` 与 `pixelRatio` 变更时严格 `Resize`；总物理像素超出 `1<<24`（16M）时自动回退普通 `core.Canvas`。
   - `-pan` 的 `OffscreenImage` 挂载在**拖动专属子 `Scope`**上，在 `clearPanSlab()` 统一调用子 `Scope.Dispose()`（彻底释放 Go 清理回调闭包与驱动资源，覆盖松手、取消、缩放、切换数据与卸载），显式保留 `overlayRev` 依赖同步画线/标记/测距，同时校验原有 8M 物理像素软预算与 16M 单图上限。
   - 同步更新 `render_regression_test.go` 与 `audit_fix_regression_test.go`，确保零底图重录门禁持续机械生效。
2. **拆窄 `-cursor`（1px 虚线窄画布 + 紧致浮标）与高频层精确 CPU 裁剪**：
   - 竖向与横向 1px 虚线十字线拆分为窄 `core.Canvas`（仅布局/主题变化时录制一次 `[]float64{4, 4}` 虚线，光标移动仅更新 `Transform`）；悬浮 OHLCV 卡片与轴浮标按实测宽高紧致挂载。
   - 明确接受 NSGo `damage_logic.go` 在双方向移动时会将相交十字线合并为约 85% 外接矩形的事实——此时收益来自 `OffscreenImage` 将 85% 面积的底层重绘从矢量重光栅化降为 1 次 GPU `DrawBitmap` 拷贝；单方向移动与远程竖线同步则额外享有极小脏区提交。
   - `-tail`、`-last-price` 等高频层采用精确线段/多边形求交裁剪替代 `p.ClipRect`（消除 Direct2D `PushLayer`）。
3. **实机判定门控（有实测收益才合入）**：
   - 实机分别采集同柱移动、跨柱移动、单/双方向移动、远程竖线、持续平移及反复拖动释放后的脏区面积、工作集/显存、Go 堆与延迟稳定性；若某子项无稳定正收益则回退保留现有画布。

---

### 第 8 批：P1b 纯标准库条带并行 PNG 编码器（条件执行）

**前置条件**：P1a 实测证实标准库 `BestSpeed + BufferPool` 编码仍主导 1080p 导出耗时，且专用编码器原型能带来显著稳定的端到端加速。

**目标文件**：`internal/raster/png_fast.go`、`export.go`、`internal/raster/raster_test.go`、`export_test.go`。

1. 仅使用标准库 `compress/flate`、`hash/adler32`、`hash/crc32` 实现约 150–200 行条带并行 PNG 编码器。
2. 仅当整帧最终物理像素确认全不透明时输出 `ColorType = 2`（RGB24），存在任一透明/边缘半透明像素时输出 `ColorType = 6`（RGBA32，正确反预乘）。
3. 各条带 worker 在光栅化完成后立即单遍融合打包 + `Sub` 滤波 + 池化 `flate.BestSpeed`（非末段 `Flush()`、末段 `Close()`）+ 局部 `adler32`，主线程按序写入标准 `IDAT` 并用 O(1) `adler32Combine` 合并校验尾。
4. **验收门槛**：以同一张输入图为参照，与标准库 `png.Encode` 输出解码后的像素**逐点 100% 一致**（覆盖奇数尺寸、非整数倍率 1.25x/1.5x、半透明背景/边缘、条带接缝、并发 `PreparePNG` 及写失败错误传播）；文件体积增幅与内存峰值达标。

---

## 4. 综合目标假设汇总表（待配对实测验证）

标有 P0 的新增基线取本机无窗口微基准 6 次运行的中位数。全景完整刷新计入量程重算和录制，数据替换区分新建 Store 与在同一 Store 上交替写入两个序列。后续批次需在同一环境重跑对照。

| 指标 | 基线（`38709f9`） | 待验证目标 | 对应批次 |
| --- | ---: | ---: | --- |
| `RecordPlot250/reuse` | 114.9–124.7 µs / 28 allocs | 30–45 µs / 0–4 allocs（2.5x–3.8x） | P4a |
| `Overlays512/hittest_512`（稳态） | 117.1–123.3 µs | 1.0–2.0 µs（60x–100x） | P2a |
| `Overlays512/paint_512` | 211.7–301.7 µs / 385 allocs | 15–25 µs / 0 allocs（10x–14x） | P2a |
| `DiagnosticPanoramic100K`（纯录制） | 2.33–2.91 ms | 0.35–0.55 ms（4.5x–6.5x） | P4a + P3a |
| `DiagnosticPanoramicFullRefresh100K`（含 `ComputeScales`） | P0 实测 4.330 ms | 相对 P0 基线提速 6x–10x | P0 + P3a |
| `StoreQueryLOD100K`（精确逻辑分桶） | 102.1–107.7 µs | 15–30 µs（3.5x–7x） | P3a |
| `Store.Replace(100k)`（首次 / 切换序列） | P0 实测 2.858 ms / 3.102 ms | 相对 P0 基线提速 4x–8x+ | P0 + P3a |
| `HeavyDAG100K/reset_100k` | 25.82–26.06 ms / 15.92 MB | 1.5–2.5 ms / ~0 MB 复用（10x–17x） | P3b |
| `HeavyDAG100K/prepend_200` | 19.04–21.29 ms / 11.33 MB | 0.8–1.5 ms / ~0 MB 复用（13x–19x） | P3b |
| `TailUpdate/MACD/same_range` | 30.5–40.3 µs / 17.3 KB | 12–18 µs / ~2–4 KB（2x–3x） | P3a + P3b + P4a |
| `Export1080p/raster` | 6.28–8.52 ms / 8.33 MB | 0.8–1.5 ms / 0 B 编码路径（5x–10x） | P1a |
| `Export1080p/total`（含 P1b） | 93.7–105.2 ms（空闲 ~36 ms） | 2.5–4.5 ms / < 32 KB（10x–35x） | P1a + P1b |

---

## 5. 全批次统一验收门禁

1. **每批必过门禁**：
   - `gofmt -l .`
   - `go test -race -count=1 ./...` 与 `go vet ./...`（主模块 + `examples/external-host`）
   - `golangci-lint run ./...`（主模块 + `examples/external-host`，0 issues）
   - `boundary_test.go` 10 包 AST 依赖矩阵门禁
   - 同机 `ABBAABBAAB` / `benchstat` 配对数据，单独报告单项收益与累计收益，附 `pprof` 复查。
2. **终验收门禁（全部批次完成后）**：
   - `scripts/run_winbench.tests.ps1` 全通过。
   - 空闲 Windows 11 桌面干净提交执行 6 轮 `scripts/run_winbench.ps1 -RequireOfficial`（6/6 PASS，满足首帧 ≤ 2000 ms、拖动+十字线与 10 Hz 更新 P95 ≤ 33.3 ms、回收后 Go 堆 ≤ 35 MB）。
   - 四皮肤 × 100%/125%/150% DPI 实机截图视觉回归通过。
   - 同步归档实测数据至 [PERFORMANCE.md](../PERFORMANCE.md)，并新增对应 ADR 记录最终落地决策。
