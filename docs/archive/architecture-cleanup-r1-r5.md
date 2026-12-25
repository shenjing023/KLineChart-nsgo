# KLineChart-nsgo 全面架构精简与收敛方案（R1 至 R5）

| 项目 | 记录 |
| --- | --- |
| 基线提交 | `04542a1`（主干全门禁通过） |
| 编制日期 | 2026-12-24 |
| 目标约束 | 不牺牲任何既有功能、数值精度、跨路径一致性与性能红线（Windows 11 x64 首帧 <= 2000 ms、拖动+悬停与 10 Hz 更新 P95 <= 33.3 ms、回收后 Go 堆 <= 35 MB） |
| 核心目标 | 修复深审新发现的 9 项确定性缺陷；消除约 2,500 至 2,600 行冗余与重复代码；根除类型镜像拷贝与无效帧分配；维持清晰依赖边界 |

---

## 1. 全仓代码画像与核心诊断

基线 `04542a1` 全仓生产代码共 **22,810 行**（测试 6,497 行）。直接外部依赖仅 2 项（`github.com/nsgo-dev/nsgo v0.7.0`、`golang.org/x/image v0.49.0`），无冗余直接依赖；12 项间接依赖全部由 `nsgo` 引入，无法单独剔除。

| 包 / 目录 | 生产行数 | 测试行数 | 主要冗余与结构问题 |
| --- | ---: | ---: | --- |
| `.`（根包 `klinechart`） | 4,341 | 1,853 | 体量居全仓第一；类型镜像与适配约 946 行（含 10 万根 `toDataBars` 4.8 MB 拷贝）；19 个响应式原语存在“先复用再解复用”；持有重复状态 `compareStores`/`lastLegendBar` |
| `examples/workstation` | 3,942 | 760 | 12 处重复布局序言；手工 4 段圆角路径未复用原生 `d.RoundRect`；`skinPaper`/`skinStudio` 顶栏与工具栏模板重复 |
| `internal/compute` | 3,101 | 1,055 | 15 个内置指标重复状态检查点与双轨滑窗（约 372 行）；`OutputAggNode` 含零读取 `First`/`Last`；`dag.go` 含零调用方法与重复校验 |
| `internal/interact` | 2,830 | 305 | `hsm.go` 单文件 1,395 行；250 行 `Command`/`batchCmd` 撤销系统仍存 2 项确定性缺陷；10 种内置画线重复样板与逐帧分配 |
| `internal/render` | 2,594 | 444 | `passes.go` 与 `ui_passes.go` 存在多组面积/折线/直方图/徽章重复循环；`makeFrameRequest` 对 10 个画布层无条件构造测量与悬停载荷 |
| `internal/scene` | 1,768 | 403 | 槽位取整与 `AxisRect` 回退口径分裂；`ComputeScales` 每次分配 3 个切片；`Model.Panes()` 在拖动热路径触发防御拷贝 |
| `cmd/winbench` | 1,283 | 186 | 实机压测驱动，结构独立，本次不作大改 |
| `internal/raster` | 1,073 | 108 | `acquireMask` 双份实现；虚线两套裁剪循环逐段分配；`RoundRectPanel` 拆成 28 次单段光栅化 |
| `internal/data` | 987 | 627 | 3 层金字塔对 100k/1M 全景必要予以保留；仅含少量零读取终点字段与死 API |
| `internal/gfx` | 578 | 127 | 结构克制，保持 `Tape` 单轨导出 |

---

## 2. 本轮深审新发现的 9 项确定性缺陷

| 编号 | 代码位置 | 缺陷事实 | 根治方案 |
| --- | --- | --- | --- |
| B1 | `internal/interact/overlay.go:330-460` | `deleteOverlayCmd.index` 在 `PrunePane` 删掉前序画线后不再对应原位置，`Undo` 钳位插入导致覆盖层 Z 序反转 | R1：替换为 CoW `[]*Overlay` 不可变快照撤销栈 |
| B2 | `internal/interact/overlay.go:651-684` | `Add(A on price)` → `Update(A 迁至 sub)` → `PrunePane("sub")` 仅丢弃 `updateCmd` 保留 `addCmd`，导致 `Undo` 空转、随后 `Redo` 在 `price` 复活已删画线 | R1：禁止 `Update` 修改归一化后的 `(Pane, Axis)` + CoW 快照过滤 |
| B3 | `internal/interact/builtins.go:106` | `defaultApplyDrag` 使用 `Timestamp > 0 \|\| Value != 0` 代替 `snap.Valid`，时间戳 `<= 0` 且价格为 `0` 时手柄拖动静默失效 | R1：改判 `snap.Valid` |
| B4 | `internal/interact/hsm.go:798` | `GestureAxisDrag` 硬编码 `Pane == scene.VolumePane` 钉住零点，忽视 `AxisSpec.PinZero`，自定义 `PinZero: true` 轴可被拖入负区间 | R1：在 `dragSession` 记录 `ax.Spec.PinZero` 并按该标志钉零 |
| B5 | `internal/interact/hsm.go:885` | `!cursorHit` 无条件设置 `DirtyCursor`，光标已隐藏时在绘图区外移动鼠标仍持续触发 `commit` 与 `cursorRev` 递增 | R1：记录 `cursorVisible`，仅在可见转隐藏时发 `DirtyCursor` |
| B6 | `internal/interact/hsm.go:1355` | `PaintHoveredOverlay` 对未选中画线强制传入 `selected = true` 且未透传 `OffsetX` | R1：改为 `selected := ov.ID == c.selectedID` 并接收 `offsetX` |
| B7 | `internal/scene/viewport.go`、`internal/interact/overlay.go:182-196`、`panes_api.go:323` | `Projection.Pick` 使用 `snapIndex`，而 `ScreenToAnchor` / `ScreenToDataOnAxis` / `defaultApplyDrag` 使用原始 `math.Floor(u)`，整柱边界差 1 根 | R1：在 `Projection` 统一暴露 `SlotAt(x)`（含 `snapIndex`）供三处复用 |
| B8 | `indicators_api.go:226-229`、`chart.go:258` | `SetAveragePriceLineVisible(false)` 残留 `seriesStyles["__builtin_vwap"]`；`hasPaneAxis` 在画线拖动每次移动事件中调用 `scene.Panes()` 拷贝切片 | R1/R3：补删 `seriesStyles` 条目；新增零分配 `scene.Model.HasPaneAxis` |
| B9 | `chart.go:215-219`、`compute_api.go:344-358` | 悬停坐标轴/分隔线时 `interactMounted` 误挂空全屏 `-interact` GPU 画布；`wrapInternalSpec` 丢弃内置指标 `Inputs`/`Outputs` | R3：收窄 `interactMount` 排除 `HitAxis`/`HitPaneDivider`；修复 `wrapInternalSpec` |

---

## 3. 已拍板决策与前置对抗评审裁定

### 3.1 已锁定的 3 项核心决策

1. **零依赖公开值叶子包 `model` + 单一指标工厂体系**
   - **避免 `internal/*` 直接别名泄漏**：不采用 `type Bar = data.Bar` 指向 `internal/*`（该做法会通过 `reflect.Type.PkgPath()`、`go doc`、编译错误信息暴露 `internal/*` 路径并违反 `docs/rules/interfaces-and-boundaries.md`）。改为新增**仅依赖 Go 标准库的公开值叶子包 `model`**（`github.com/shenjing023/KLineChart-nsgo/model`），承载纯值结构与枚举：
     - `Bar`、`Bounds`、`Anchor`、`Range`、`Rect`、`Segment`
     - `PaneID`、`AxisID`、`SeriesID`、`AxisSide`、`ScaleMode`、`AlignMode`、`MagnetMode`、`ToolMode`、`PlotKind`、`InputKind`、`InputRef`
   - 根包 `klinechart` 通过 Go 类型别名（如 `type Bar = model.Bar`）零拷贝透出全部值类型与常量，彻底消除 `toDataBars` 每次 10 万根 4.8 MB 拷贝与 `toInternalAnchor`/`fromInternalAnchor` 等转换层。
   - 同步更新 `boundary_test.go`、`AGENTS.md` 与 `docs/rules/interfaces-and-boundaries.md`：显式校验 `model` 零外部依赖、零 `internal/*` 依赖，并允许纯 Go 内核包导入 `model`。
   - 含 `core.Color` 的公开类型（`Theme`、`OverlayStyle`、`ComputePlotSpec`）继续保留薄适配层，保持 `internal/gfx` 与 `nsgo/core` 完全解耦，并保持 `examples/external-host` 中 `Options`/`Theme` 可比较与位置字面量门禁通过。
   - **单一指标工厂**：移除 `ComputeMA`..`ComputeVWAP` 重复工厂，统一保留 `NewMA`..`NewDMI` 并补齐 `NewVWAP()`；在 `ComputeNodeSpec` 上提供值语义方法 `WithID(id string)`、`WithInput(in ComputeInput)`、`Output(col int) ComputeInput` 以及辅助函数 `NodeOutput(nodeID string, output int) ComputeInput`。`WithInput` 作用于固定多列输入指标（`KDJ`/`SAR`/`ATR`/`DMI`/`VWAP`/`VOLMA`）时显式标记配置非法，在 `AddNode`/`RegisterIndicator` 返回 `ErrIndicator`，禁止静默忽略。

2. **`RestoreOverlays` 纳入撤销栈**
   - 有效 `RestoreOverlays` 压入一次 CoW 快照记录（支持 `Ctrl+Z` 一键撤回误导入），与 `docs/rules/data-and-extensions.md` 契约统一。
   - 若恢复前当前覆盖层集合为空且恢复文档 `Overlays` 也为空切片，保持幂等不压栈也不清空 `redoStack`。
   - 调用 `store.Restore` 前须先由 `Controller` 取消并回滚进行中拖动与草稿，禁止将拖动中间帧写入撤销栈。

3. **`UpdateOverlay` 禁止跨窗格/跨轴迁移**
   - `OverlayStore.Update` 对归一化后的 `(clean.Pane, clean.Axis)` 与现有条目比对，若不一致返回 `ErrOverlay`。

### 3.2 对抗评审明确裁撤（Cut）的高风险/低收益项

以下 6 项经评审确认存在性能退化、边界违例或低投入产出比，**明确不实施**：

1. **不删除 `internal/data` 的 `l0(64)` 与 `l1(512)` 金字塔**：10 万根缩 300 桶时 `l0(64)` 命中约 75%–80% 数据；100 万根删 `l1(512)` 会导致每次 `QueryLODInto` 顺序扫描 24 MB，在 `FitAll` 10 Hz 更新下于 `ComputeScales` 与 `SeriesPass` 双次放大；且 `AggNode` 删 `MinPos`/`MaxPos` 仍因 8 字节对齐占 56 B。
2. **不将 `OutputStore` 的 `l0(256)` 改为懒构建**：10 万根下 10 列总占用仅 96 KiB，引入脏位图与首切 `FitAll` 尖峰得不偿失。
3. **不强行合并 `data/store.go` 与 `compute/output_store.go` 的 Chunked SoA**：前者固定 6 列加时间戳边界，后者变长多列加 `NaN` 填充，强抽象收益低且增加核心间接层。
4. **不将 `SeriesStyle` / `MarkerItem` 下沉至 `internal/scene`**：`boundary_test.go` 严禁 `internal/scene` 导入 `internal/gfx`，且标记不参与自动量程。
5. **不删除 `ComputeKernel.ComputeRange` 的 `fullReset bool` 参数**：属于公开插件契约，外部宿主与工作台均已实现该签名。
6. **不拆分同步导出绕过 `gfx.Tape`，不将 `"OHLC  /  VOL"` 迁出 `passBackground`**：避免冷路径导出双轨分化及默认图表常驻挂载 `-chrome` GPU 层；同时不实施无剖析支撑的 `PriceScale` 对数预计算。

---

## 4. 分阶段实施路线（R1 至 R5）

### 阶段 R1：`internal/interact` 与 `internal/scene` 内核重构（根除 B1–B7，预计净减 ~650 行）

1. **CoW 不可变指针切片快照撤销栈（`internal/interact/overlay.go`）**
   - 用 `items []*Overlay`、`undoStack [][]*Overlay`、`redoStack [][]*Overlay` 替换 250 行 `Command` / `addOverlayCmd` / `deleteOverlayCmd` / `updateOverlayCmd` / `batchCmd` / `pruneCmds`。
   - **4 项硬约束**：
     1. 不可变隔离：所有 `*Overlay` 创建后只读；`PreviewReplace` 分配新 `*Overlay` 替换新拷贝的 `s.items` 槽位，绝不原地修改；`CommitDrag` 基于 `dragStartOv` 构造回滚快照，绝不把预览帧写入历史。
     2. `Restore` 时序与幂等：入口先由 `Controller.PrepareRestore()` 取消并回滚进行中拖动与草稿；校验通过后若新旧集合均为空则幂等返回，否则压入旧快照。
     3. `PrunePane` / `PruneAxis` 指针级去重：过滤 `items`、`undoStack`、`redoStack` 中目标窗格/轴元素；用 `slices.Equal`（指针级比较）折叠相邻重复快照，并剔除 `undoStack` 尾部和 `redoStack` 尾部与当前 `items` 相同的冗余项。
     4. 堆内存上限防护：`Update` 用 `bytes.Equal` 复用未变更的 `Props` 切片维持共享；在 `OverlayStore` 维护撤销/重做栈总保留字节预算上限 **`MaxUndoBytes = 4 * 1024 * 1024`（4 MiB）**，超出时按最旧历史步淘汰（至少保留最近 1 步有效撤销），防止反复大文档恢复突破 35 MB Go 堆红线。
   - `Update` 校验归一化后的 `(clean.Pane, clean.Axis)` 与旧条目一致，否则返回 `ErrOverlay`。
   - 移除 `OverlayFrame.SnapPoint` 死参数 `forceStrong bool`。

2. **拆分与收敛 `Controller`（`internal/interact/hsm.go` + 新增 `internal/interact/hit.go`）**
   - 将 12 个平铺 `drag*` 字段收敛为单个 `drag dragSession` 结构体（含 `axisPinZero bool`、`moved bool`），退出或回滚时一行清零。
   - 移除死枚举 `GestureMeasureDrag`；修复 B4（读 `ax.Spec.PinZero`）、B5（新增 `cursorVisible` 避免隐藏态持续置 `DirtyCursor`）、B6（`PaintHoveredOverlay` 传 `ov.ID == c.selectedID` 并接收 `offsetX`）；修复 `GestureBoxZoomDrag` 在 `ToolIdle + Shift` 结束时不误置 `ToolChanged`；`< 1 pt` 点击未触发拖动预览时不多余调用 `PreviewReplace`。
   - 抽离 `hit.go`（`HitTest`、`ComputeMeasureStats`、`PaintHoveredOverlay`、`PaintAll`），合并 `setMods`、`setMagnetSnap`、`resolveClickSnap` 重复逻辑。

3. **表驱动精简内置覆盖层（`internal/interact/builtins.go`）**
   - 嵌入零尺寸 `defaultDrag` 消除 8 份 3 行 `ApplyDrag` 转发；修复 B3（`defaultApplyDrag` 改判 `snap.Valid`）。
   - 提取 `resolvePoints` 消除 4 类多点覆盖层约 100 行重复手柄与投影前置代码；将 `horizontalLine` / `verticalLine` / `horizontalRay` 合并为参数化 `axisLineSpec`。
   - 虚线切片改为包级只读变量（确认下游 `gfx.Painter` / `raster` 仅只读）；斐波那契线段改为定长栈数组并补充 `data.Finite(y)` 校验。

4. **统一 `internal/scene` 坐标与对齐（`viewport.go`、`anchor.go`、`align.go`、`scene.go`）**
   - `Projection` 新增 `SlotAt(x float64) (int, bool)`（使用 `snapIndex`）供 `ScreenToAnchor`、`ScreenToDataOnAxis` 与 `defaultApplyDrag` 共用，根治 B7。
   - `Model` 新增零分配 `HasPaneAxis(pane, axis)`；`selectVisiblePanes` 常量由 `TopMargin`/`BottomMargin`/`PaneMin*`/`PaneGap` 推导；`ComputeScales` 在 `Model` 上复用 `lodBuf`/`cmpLodBuf`/`cmpIdxBuf` 并以 `hasBase bool` 替代 `st.base == 0`。
   - `ResolveAnchor` 收敛为单次 `FloorIndex`；`NormalizeAnchor` 复用 `ValidateAnchor`。
   - `AlignLODForPrimaryInto` 抽离 `mergeAlignedBar`、补齐 `primaryBuckets[0].From < primary.Len()` 越界守卫、删除恒真 `if mode == AlignFloor`。
   - `AxisRect` 保持对 `axis == ""` 回落至 `DefaultAxis`，对显式指定不存在的 `axisID` 严格返回 `false`（同步核查 `export.go`/`view.go`/`passes.go`/`hsm.go` 调用方）。

**R1 验收门槛**：`go test ./...`、`go vet ./...`、`golangci-lint run ./...` 全绿；新增 B1–B7、`RestoreOverlays` 撤销与空幂等、4 MiB 撤销预算淘汰、禁止跨窗格 `UpdateOverlay` 专项回归测试。

---

### 阶段 R2：`internal/data` 与 `internal/compute` 精简（预计净减 ~420 行）

1. **`internal/data` 精准瘦身（保留 3 层金字塔）**
   - 移除零非测试读取的 `OHLCVBucket.MinIndex` / `OHLCVBucket.MaxIndex`、`RangeSummary.Count` 以及仅测试使用的 `ForEachRange` / `CopyBars`（`store_test.go` 改为直接按索引循环断言）。
   - 合并 `agg.go` 中 `rebuildL0` 与 `mergeChunkRaw` 的重复极值扫描循环。

2. **`internal/compute` `OutputStore` 与 `dag.go` 清理（保留 2 层金字塔与 `fullReset`）**
   - 裁剪 `OutputAggNode`、`OutputSummary`、`OutputBucket` 的零渲染读取字段 `First` / `Last`（`OutputAggNode` 由 40 B 降至 24 B，减 40%），同步更新 `compute_test.go` 金字塔差分断言；合并 `rebuildL0` 与 `mergeOutRaw` 重复扫描循环。
   - `dag.go` 删除零调用的 `Engine.AddDormantNode`、`Engine.Timezone()` 与未使用形参 `allowSelf`；合并 `validateSpec` 与 `ValidateSpec`（在不破坏空 `Factory()` 校验前提下避免重复代码）；`topoSort` 与 `recomputeActiveRefs` 改用线性切片查重替代逐节点分配 map。

3. **内置指标去重（`builtins.go`、`builtins_extra.go`）**
   - 引入约 30 行泛型 `statefulKernel[S any]`，托管纯值 struct 检查点指标（`MACD`、`KDJ`、`SAR`、`ATR`、`DMI`、`VWAP`）的 `prev`/`cur` 切换、全量扫描与 `UpdateTail` 逻辑（保留 `EMA`/`RSI-WILDER` 切片检查点与 `OBV` row-0 特殊语义的直观实现，不做强行抽象）。
   - 抽取 `wilderSmooth` 统一 `RSI-WILDER`、`ATR`、`DMI` 4 处手写 Wilder 平滑。
   - 统一 `MA`/`BOLL`/`RSI`/`CCI`/`WR` 的单行尾更新路径，修正 `RSI` 单行按排序周期单遍倒序扫描，补齐 `CCI` 单行 `data.Finite` 守卫并消除 `computeAt` 重复阈值代码。

**R2 验收门槛**：全套 5000 步随机差分测试通过；`go test -bench` 对比 100k `QueryLODInto` / `RangeAgg` / `UpdateTail` 与基线 `04542a1` 无退化，且 `QueryLODInto` 保持 `0 allocs/op`。

---

### 阶段 R3：公开值包 `model`、单一指标工厂与根包外观瘦身（根除 B8–B9，预计净减 ~850 行）

1. **新建零依赖公开值包 `model/` 并更新架构边界门禁**
   - 创建 `model/` 存放纯值结构与枚举，更新 `internal/data`、`internal/compute`、`internal/scene`、`internal/interact`、`internal/gfx` 引用或别名 `model` 类型；根包 `types.go` / `overlays_api.go` / `compute_api.go` 通过 Go 类型别名透出，删除 `toDataBars`、`toDataBar`、`fromDataBar`、`toInternalAnchor`、`fromInternalAnchor`、`toInternalInput` 等转换函数。
   - 更新 `boundary_test.go` 强制验证 `model` 仅依赖 Go 标准库且放行内核包导入 `model`。

2. **收口单一指标工厂体系**
   - 移除 `ComputeMA`..`ComputeVWAP` 重复函数，保留 `NewMA`..`NewDMI` + 新增 `NewVWAP()`；为 `ComputeNodeSpec` 增加 `WithID`/`WithInput`/`Output` 及包级 `NodeOutput`；修复 `wrapInternalSpec` 保留 `Inputs`/`Outputs`（修复 B9）。
   - 同步迁移 `examples/external-host/compute_dag_test.go` 与根包测试。

3. **拍平响应式图与清理根包冗余状态**
   - 删除 `interactRev`、`measureVer`、`hoverMemo`、`measureMemo`、`measureMounted`、`overlayUIMemo`、`interactMounted`、`drawingsMounted` 及 2 个 key 结构体。
   - 替换为 `measureRev`、`interactUIRev` 和 3 个 `Signal[bool]` 挂载门控（`measureMount`/`drawingsMount`/`interactMount`），**三者 `.Set(...)` 唯一收敛在 `Chart.commit()` 内执行**；收窄 `interactMount` 排除 `HitAxis`/`HitPaneDivider`（修复 B9）。
   - 拆分 `DirtyLastPrice` 供 `SetLastPriceLineVisible` 使用，避免误触 `DirtyTail` 引发 `-tail`、`-chrome`、`-drawings`、`-measure` 与 `FitAll` `-plot` 重录（同时保持 `DirtyTail` 仍刷新 `-last-price`）。
   - 删除冗余字段 `Chart.compareStores`（查重与移除改查 `scene.Model`）、`Chart.lastLegendBar`（在 `frame.Commit` 前读取旧游标）、`indicatorRegistration` 单字段包装、`indicatorAttachment` 的 4 个只写字段、`sync.go` 的 `broadcastTimeRange` 无用形参 `force bool`；补删 `SetAveragePriceLineVisible(false)` 残留的 `seriesStyles["__builtin_vwap"]`（修复 B8）；令 `ErrSeries = scene.ErrSeries` 删除 `mapSceneError`。
   - `makeFrameRequest(scope, ...)` 改为按 `scope` 懒构造 `MeasurePaint` 与 `HoverUIPaint`，消除其余 8 个画布层的无效测距统计与分配。

**R3 验收门槛**：`boundary_test.go`、`render_regression_test.go`（零底图重录 + 5 项 `DirtyTail`）、`examples/external-host`（含 `themelayout` 兼容测试）全绿。

---

### 阶段 R4：`internal/render`、`internal/raster` 与 `examples/workstation` 精简（预计净减 ~650 行）

1. **`internal/render` 去重与死字段清理**
   - 删除死字段 `SeriesStyle.SkipBasePlot`、`LegendPaint.BG`、`LegendPaint.Border`；移除或接入 `OverlayPaintContext.Timezone`；核查并清理未赋值的 `FrameRequest.HideDefaultHeader` 与 `HoverUIPaint.HoverHighlight`。
   - 合并 `passGrid` 中完全相同的两个非主图窗格分支；将 `passMarkers` 的 `stackCount`/`colorOrder` 移入 `Pipeline` 复用。
   - 合并 `TooltipLine` 与 `LegendToken` 为统一类型并合并 `PaintLegend`/`PaintFixedTooltip` 水平绘制循环；抽取 `fillAreaAndStroke`、`drawLODExtremaPoints`、`flushPolyline`、`drawVolumeOrHistRects`、`paintAxisBadge` 与共享兜底字宽函数。

2. **`internal/raster` 去重与描边质量修复**
   - 合并相同的 `acquireMask` 与 `acquireTextMask`。
   - 合并 `strokeDashedSeg` 与 `strokeDashedPolyline` 为单一路径，并在 `session` 复用 `dashBuf` 消除虚线逐段堆分配。
   - `RoundRectPanel` 描边改为闭合折线描边，消除 28 次单段光栅化与粗边微缺口。

3. **`examples/workstation` 精简**
   - 用单个 `core.Memo[layoutState]` 替换 `layout.go` 中 12 处重复 `computeLayout`/`lookupSkin` 序言；合并 `skinPaper`/`skinStudio` 顶栏分支；提取主/副图共用初始化 `configureChartCommon`。
   - 核验 NSGo `v0.7.0` `core.Drawing.RoundRect` 与 100/125/150% DPI 渲染一致性后，删除 `chrome.go` 手工 4 段近似 `roundRectPath`。
   - 抽取 `formatQuoteChange`、`hoverHintBinder`、统一 `drawToolGroup`，并让 `drawingKindZH`/`tooltipModeLabelZH` 复用已有表项。

**R4 验收门槛**：全部导出测试、四皮肤测试、`gofmt`/`go vet`/`golangci-lint` 全绿。

---

### 阶段 R5：文档同步、全门禁回归与 Windows 11 实机验收

1. **文档与 ADR 同步**
   - 更新 `AGENTS.md`、`docs/API-STABILITY.md`、`docs/INTEGRATION.md`、`docs/rules/interfaces-and-boundaries.md`、`docs/rules/data-and-extensions.md`、`docs/rules/render-and-performance.md`（修正“RenderPass[]”“6+2”表述与实际 `Scope`/信号结构一致）。
   - 新增 ADR 记录公开值叶子包 `model`、单一 `New*` 指标工厂与 CoW 快照撤销栈决策。
2. **全仓门禁与 Windows 11 正式 6 轮实机验收**
   - 主模块与 `examples/external-host`：`gofmt -l .`、`go test -count=1 ./...`、`go vet ./...`、`golangci-lint run ./...`、全部二进制构建、`scripts/run_winbench.tests.ps1`。
   - 干净工作树执行 `scripts/run_winbench.ps1 -RequireOfficial` 完成 6/6 全通过实机压测并归档至 `docs/PERFORMANCE.md`；核对 4 皮肤 × 3 档 DPI 视觉无回退。

---

## 5. 预期综合收益

| 指标 | 现状（`04542a1`） | 重构后预期 |
| --- | --- | --- |
| 全仓生产代码量 | 22,810 行 | 约 20,200 至 20,300 行（净减 ~2,500 至 2,600 行） |
| 10 万根 `SetData` 切片拷贝 | 4.8 MB（`toDataBars`） | **0 B**（`model.Bar` 零拷贝透出） |
| 根包响应式原语 | 10 Signal + 9 Memo/Mount | 8 Signal + 6 Mount Signal（0 链式解复用 Memo） |
| 指标 `OutputAggNode` 体积 | 40 B | **24 B**（-40%） |
| 撤销系统正确性与堆上限 | 含 B1/B2 缺陷 | CoW 快照彻底根除，4 MiB 预算封顶且支持 `RestoreOverlays` 撤销 |
| 新发现确定性缺陷 | 9 项（B1–B9） | **0 项** |
