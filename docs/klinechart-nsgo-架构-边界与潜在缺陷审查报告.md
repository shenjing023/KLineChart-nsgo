# KLineChart-nsgo 架构、边界与潜在缺陷审查报告（修订版）

| 项目 | 说明 |
| --- | --- |
| 审查日期 | 2026-12-25 |
| 审查对象 | 全仓 25 份导出源码、测试、工程文档及工作区 `winbench` 原始数据 |
| 代码形态 | Go `1.27.5` + NSGo `v0.7.0`，仅 2 项直接外部依赖（`nsgo`、`golang.org/x/image`）；含 `aa259b4` / ADR-0015 性能候选改动与 `38709f9` 实机压测产物 |
| 架构概况 | 零依赖公开值叶子包 `model/` + 7 个严格无环 `internal/*` 内核包 + 薄外观根包 `klinechart`，由 `boundary_test.go` 10 包 AST 依赖矩阵校验 |
| 审查结论 | 整体分层清晰、核心不变式与回归测试扎实，未发现 P0 级崩溃故障；共定位 **8 项 P1 确定性缺陷**、**5 项 P2 边界/视觉/待验证缺陷**、**5 项架构与 API 缺口**，并澄清了 Windows `features` 拖动掉帧的物理根因及文档漂移问题 |

---

## 一、 确定性缺陷与边界问题总览

| 编号 | 级别 | 代码位置 | 问题摘要 | 影响 |
| :---: | :---: | --- | --- | --- |
| **P1-01** | P1 | `internal/render/passes.go` (`passMarkers`) | 附图与非默认轴误用主图 `High/Low` 投影且缺双边钳制 | 挂在成交量、MACD 或左轴对比标的上的标记被 `ClipRect` 裁掉消失 |
| **P1-02** | P1 | `internal/interact/hsm.go` (`OnMouseMove`) | 5 种活动拖拽手势未校验 `buttonDown` | 窗口外松手或弹窗打断 `MouseUp` 后，平移/画线/轴缩放永久粘连跟随鼠标 |
| **P1-03** | P1 | `internal/interact/hit.go` (`hitTest`) | 按原始锚点 `[minTS, maxTS]` 粗筛可见覆盖层 | 锚点刚滚出左缘的 `TextAnnotation`、穿屏 `ParallelChannel` 与边缘手柄看得见却点不中 |
| **P1-04** | P1 | `sync.go` (`applySyncedTimeRange`) | `FloorIndex` 未命中时误将 `toIdx` 设为 `Len()-1` | 主图拖到副图最早历史之前时，副图异常拉全成整段历史 `[0, N-1]` |
| **P1-05** | P1 | `sync.go` (`refreshSyncCursor`) | 未保存源端区间右界 `endTS`，硬传 `syncedTS + 1` | 跨周期联动（如日线→小时线）下，副图前插、追加或 Resize 丢失同步光标 |
| **P1-06** | P1 | `internal/interact/hit.go` (`PaintAll`) | `-drawings` 层写入瞬态 `hovered` 样式且 `-interact` 二次叠绘 | 悬停期间触发 `overlayRev` 后高亮永久残留；半透明覆盖层悬停时双倍混色 |
| **P1-07** | P1 | `internal/interact/hsm.go` (`OnMouseMove`) | 启动视窗平移仅允许 `pressHit.Kind == HitPlotArea` | 草稿态按在已有画线上或空闲态按在锁定画线上无法拖拽平移，草稿态松手还会误落锚点 |
| **P1-08** | P1 | `internal/interact/hsm.go` (`OnMouseUp`) | `GestureBoxZoomDrag` 用 `Time.Pick` 计算右边界 | 启用 `RightOffsetBars` 后框选右边界落入未来留白区时静默失效 |
| **P2-01** | P2 | `internal/render/passes.go` (`drawPrimaryOHLC`, `drawPrimaryVolume`) | 空心蜡烛与自定义空心量柱按整数像素边缘做 1 px 描边 | 1 px 描边跨像素边界发虚（回退了 `v1.0.x` 对齐修复） |
| **P2-02** | P2 | `internal/interact/hsm.go` (`OnMouseMove`) | 插件 `ApplyDrag` 返回值未校验 `(Pane, Axis)` 不可变 | 自定义覆盖层插件拖动可绕过 `OverlayStore.Update` 的跨窗格/跨轴禁令 |
| **P2-03** | P2 | `indicators_api.go` (`AddComputeNode`) | 仅拦截 `"__builtin_"` 前缀，未保留 `"ind:"` 命名空间 | 宿主注册 `ind:xxx` 节点会与 `AddIndicator("xxx", ...)` 发生内部 ID 碰撞 |
| **P2-04** | P2 | `internal/raster/raster.go` (`DrawText`) / `internal/compute/primitives.go` (`ringSMA`) | `DrawText` 极端坐标强转 `int` 存在溢出风险；`ringSMA` 极端量级出窗丢精度 | 超大离屏坐标可能符号回绕；`[1e18, 10, 10]` 序列导致全量与 `UpdateTail` 读数分叉 |
| **P2-05** | P2 | `internal/render/passes.go` (`Execute`, `passAxisLabels`) | `earlyAxes` 模式仍将非主图标题（如 `"Volume"`）留在 `passSeries` 之后 | 可能触发一次后置 `FillText` 路径重放，需单变量消融基准证实收益后再按窗格高度安全调整 |

---

## 二、 缺陷根因分析与修复方案

### 1. P1 级确定性缺陷

* **P1-01：附图与非默认轴 `BarMarker` 坐标投影失真并被裁剪**

  * **根因**：`passMarkers` 对任意窗格与任意轴均直接读取主图 `b.High` / `b.Low` 并代入目标轴的 `scale.Y(val, aTop, aBot)`，且 `Above` 仅做下界 `max(aTop+8, ...)`、`Below` 仅做上界 `min(aBot-8, ...)`。当标记挂在 `MACD`（量程 `[-2, 2]`）或左轴对比标的（量程 `[4000, 4500]`）时，主图价格 `100` 会投影到 `-5000` 或 `+10000`，单边钳制失效并直接被窗格 `ClipRect` 裁掉。
  * **修复**：`PricePane + DefaultAxis` 保持锚定 `b.High` / `b.Low`；`VolumePane + DefaultAxis` 锚定 `b.Volume`（或窗格顶/底）；其他附图或非默认轴统一锚定窗格上/下轨道（`aTop + 8 + stackOff` / `aBot - 8 - stackOff`）；所有分支最终均做双边钳制 `min(aBot-8, max(aTop+8, y))`。

* **P1-02：`OnMouseMove` 在活动拖拽手势期间漏检 `buttonDown`**

  * **根因**：`view.go` 在 `OnMouseMove` 中已将 `e.PressedButton == core.MouseButtonLeft` 作为 `buttonDown` 传入 `Controller.OnMouseMove`，但状态机仅在 `GestureNone` 启动平移时读取了 `buttonDown`，进入 `switch c.gesture` 后对 5 种活动拖拽全部未校验。一旦窗口外松手或系统弹窗吞掉 `MouseUp`（且未触发失焦），鼠标移回图表后会永久粘连。
  * **修复**：在 `OnMouseMove` 进入 `switch c.gesture` 之前增加守卫：若 `c.gesture != GestureNone && c.gesture != GestureConsumed && !buttonDown`，立即按 `OnMouseUp` / `rollbackGestureInto` 收口当前手势并复位 `c.pointerDown = false`、`c.gesture = GestureNone`。

* **P1-03：`HitTest` 原始时间戳粗筛误杀可见图形与边缘手柄**

  * **根因**：`hitTest` 对 `!spec.UnboundedTime() && !ov.HasFutureAnchor()` 的覆盖层执行 `if ovMax < minTS || ovMin > maxTS { continue }`。`TextAnnotation` 文本框向右延伸、`ParallelChannel` 存在法向派生的第四顶点，且所有覆盖层端点手柄均有 `7 pt` 命中半径；一旦原始锚点刚滚出视窗外 1 根，图形在 `PaintAll` 中清晰可见，却被 `HitTest` 提前跳过。
  * **修复**：将 `TextAnnotation` 与 `ParallelChannel` 纳入粗筛豁免（或统一将粗筛窗口向左右各放宽若干柱/交由 `hitCache` 的保守屏幕包围盒 `bounds.Contains(pt)` 负责裁剪）。

* **P1-04 & P1-05：`SyncGroup` 左越界拉全历史与跨周期刷新丢光标**

  * **根因（P1-04）**：`Store.FloorIndex(endTS)` 仅在 `endTS < minTS[0]`（完全早于副图最早历史）时才返回 `ok2 == false`（晚于最末根会返回 `(count-1, true)`）；`applySyncedTimeRange` 在 `!ok2` 时错把 `toIdx` 设为 `c.store.Len() - 1`，导致主图拖到副图起点之前时副图被拉成整段历史或跨周期居中到历史中段。
  * **根因（P1-05）**：`syncMemberState` 仅存 `syncedTS` 而丢弃了源端区间右界 `endTS`，`refreshSyncCursor` 硬编码调用 `applySyncedCursor(..., syncedTS, syncedTS+1)`。当日线 `00:00` 同步到小时线 `09:30` 时，副图发生 `PrependHistory`、`UpdateBar` 追加或 `OnLayout` 后，区间 `[00:00, 00:00:00.001)` 与 `09:30` 不再重叠，远程光标被清空。
  * **修复**：`!ok2` 时置 `toIdx = 0` 并居中到首根；在 `syncMemberState` 新增 `syncedEndTS int64`，`applySyncedCursor` 保存之、`refreshSyncCursor` 透传之。

* **P1-06：`-drawings` 固化悬停态残留与 `-interact` 半透明双倍混色**

  * **根因**：`PaintAll` 在 `-drawings` 层写入了 `hovered` 标志，但鼠标移开仅触发 `DirtyHover`（`interactUIRev`）而不刷 `overlayRev`；悬停期间只要触发一次 `overlayRev`（如末根带 `BarMarker` 收到 `DirtyTail`），加粗态就会永久滞留在 `-drawings` 层。此外，`-interact` 在 `-drawings` 之上完整重绘被悬停图形，导致带半透明填充的矩形、平行通道和文字标注在悬停时 Alpha 双倍叠乘。
  * **修复**：`PaintAll` 中 `hovered` 恒传 `false`，悬停反馈完全收口到 `-interact` 层；同时对 `PaintHoveredOverlay` 仅绘制高对比外轮廓与端点手柄（避免重复叠加半透明区域填充与文字背景）。

* **P1-07 & P1-08：手势平移受阻与留白区框选静默失效**

  * **根因（P1-07）**：`OnMouseMove` 启动视窗平移写死了 `c.pressHit.Kind == HitPlotArea`。在多点画线/测距草稿态按在已有画线上，或在 `ToolIdle` 按在大型锁定画线上，移动超过 `6 pt` 无法启动平移（草稿态松手还会在原位落点）。
  * **根因（P1-08）**：`GestureBoxZoomDrag` 松手调用 `Time.Pick` 映射框选两端，右边界一旦进入 `RightOffsetBars` 留白区即返回 `false`，导致整次框选无响应。
  * **修复**：`ToolDrawing`/`ToolMeasure` 下只要按下目标非 `HitAxis`/`HitPaneDivider`，以及 `ToolIdle` 下按中 `hit.Locked == true` 的覆盖层时，移动 `>= panActivationPt` 均允许转入 `GestureViewportPan`；框选松手改用 `Time.SlotAt` 并将 `[i0, i1]` 钳制到 `[0, primary.Len()-1]`。

### 2. P2 级边界、视觉与待验证项

* **P2-01：空心蜡烛与自定义空心量柱高 DPI 像素对齐（含窄柱防消失约束）**

  * **问题**：当前以 `px.SpanX`/`px.SpanY`（对齐整数像素边缘）返回的矩形做 `pw = px.Width()`（1 物理像素）描边，跨像素边缘导致抗锯齿分裂成两列半透明像素。
  * **安全修复**：不可盲目将所有矩形向内收缩 `pw/2`（否则平盘十字星 `h == pw` 或极窄柱 `w == pw` 收缩后 `W <= 0 || H <= 0`，被 `rect.Empty()` 丢弃导致 K 线消失）。应按物理内腔存在性分流：当 `w <= 2*pw || h <= 2*pw` 时直接归入实心 `FillRects` 绘制 `{lx, ty, w, h}`；仅当 `w > 2*pw && h > 2*pw` 时才对 `{lx + pw/2, ty + pw/2, w - pw, h - pw}` 执行描边。

* **P2-02：插件拖动路径缺失 `(Pane, Axis)` 不可变校验**

  * `hsm.go` 在 `GestureOverlayDrag` 中校验了 `updated.ID == startOv.ID && updated.Kind == startOv.Kind`，需补充检查归一化后的 `clean.Pane == startOv.Pane && clean.Axis == startOv.Axis`，与 `OverlayStore.Update` 的约束保持一致。

* **P2-03：`AddComputeNode` 遗漏 `"ind:"` 内部命名空间保护**

  * `indicators_api.go` 中 `AddIndicatorOnAxis` 使用 `compute.NodeID("ind:" + instanceID)`，而 `AddComputeNode` 仅禁止 `"__builtin_"` 前缀，应同步拒绝 `"ind:"` 前缀并返回 `ErrIndicator`。

* **P2-04：光栅极端文本坐标与 `ringSMA` 极端抵消精度**

  * `internal/raster/raster.go` 的 `DrawText` 应在 `int(math.Round(px))` 前按 `clip` 边界及有限范围做浮点早退，防止超大离屏坐标强转 `int` 溢出回绕；`internal/compute/primitives.go` 的 `ringSMA.push` 可在出窗旧值与入窗新值量级悬殊（如 `|old| > 1e6 * max(1, |v|)`）时触发窗口重算，消除 `[1e18, 10, 10]` 下全量与 `UpdateTail` 的读数分叉。

* **P2-05：`earlyAxes` 下非主图标题的录制顺序（先消融再决策）**

  * `passes.go` 在 `earlyAxes == true` 时仍将非主图标题（如 `"Volume"`）留在 `passSeries` 之后绘制。该项不作为 P0 假定，应先通过单变量消融微基准验证其对 `RecordPlot250/reuse` 的真实耗时影响；若确认有显著正收益，仅在窗格顶部留白 `header >= 14`（标题与数据区物理不相交）时前移，避免窄窗格下柱体遮挡标题。

---

## 三、 架构、公开 API 与性能效率缺口

* **A1：公开插件 `OverlayFrame` 缺少横向柱距/槽位位移换算接口**
  * `overlays_api.go` 暴露了 `ShiftAnchor(a, deltaBars, deltaValue)`，但未向外部插件提供 `DeltaBars(startPt, curPt PlotPoint) int` 或 `BarSpace() float64`，导致连仓内官方示例 `examples/workstation/plugin.go` 都只能硬编码 `int(math.Round((curPt.X - startPt.X) / 10.0))`，在非默认缩放与 `FitAll` 下整图水平拖拽严重漂移。
* **A2：`LODCache`/`AlignedLODCache` 双份冗余及离屏导出缓存副作用**
  * `scene.Model`（服务 `ComputeScales`）与 `render.Pipeline`（服务 `passSeries`）各自独立维护 `data.LODCache` 与 `map[SeriesID]*scene.AlignedLODCache`，全景刷新时主图与对比标的聚合会被计算两遍；同时 `export.go` 调用 `c.scene.ComputeScales` 会以导出尺寸覆写实时 `c.scene` 的内部缓存。建议将只读聚合桶随帧挂入 `ScaleSnapshot` 供 `Pipeline` 直接消费，并为离屏导出提供无缓存写入的独立量程路径。
* **A3：`compute.Engine.UpdateNode` 对新替换节点连续全量计算两次**
  * `internal/compute/dag.go` 的 `UpdateNode` 先调 `materializeWokenNodes()`（此时新替换节点 `ready == false` 被算第 1 次），紧接着调用 `recomputeSubgraph(specCopy.ID)`（又被算第 2 次）。可先计算受影响子图集合，对唤醒的非子图上游先物化，再统一重算子图。
* **A4：`passLegends` 每帧防御拷贝切片且遗漏对比标的读数**
  * `internal/render/ui_passes.go` 的 `passLegends` 每次绘制调用 `req.Model.Series()` 分配新切片，而 `Pipeline` 已有可复用的 `pl.seriesBuf`（经 `SeriesInto`）；此外 `switch spec.Source.Kind` 跳过了 `SourceCompareStore`，开启左轴对比时图例缺失对比标的数值。
* **A5：Workstation 根容器快捷键转发断层**
  * `examples/workstation/layout.go` 在极客皮肤状态栏明确标示 `[ESC] 取消  [DEL] 删除  [HOME] 最新`，但 `work-root` 的 `handleKeyDown` 未处理或转发 `Escape`、`Delete`、`Home`、方向键及 `Ctrl+Z/Y`，用户点击工具栏按钮使焦点留在 `work-root` 后上述快捷键失效。

---

## 四、 Windows 11 实机 `features` 拖动抖动诊断

结合仓库根目录保留的 6 份 `winbench` 原始 JSON（构建自 `38709f9`）做分样本物理拆解：

* **区分环境干扰与代码自身特征**：`winbench-features-run-1.json`（Quick 短测）中，完全不涉及 `PanSlab` 与 `ComputeScales` 的 **`hover` P50 也从 `17.6 ms` 飙至 `31.50 ms`**，表明该轮受系统或虚拟显示适配器（`GameViewer`）背景负载干扰，不宜作为算法归因依据。
* **正式样本的周期性跨帧尖峰**：在正式配置 `features-run-2.json`（拖动 P95 `33.60 ms`，按时 `146/156` 未达标；悬停 P95 `18.97 ms` 正常）与 `features-run-3.json`（拖动 P95 `23.68 ms`，全通过）中，`> 33 ms` 尖峰大量精确集中在样本下标 **`0, 8, 40, 56, 64, 144`**——即每个 8 步拖拽周期的**第 0 步**。
* **物理根因与数量级界定**：60 Hz VSync 下每帧仅 `16.67 ms`，`SendInput` + DWM 合成基线已占 `~17–19 ms`；每轮拖拽第 0 步触发 **`PanSlab` 首次创建**（`-pan` 宽度从 `0` 变 `1210 pt` 触发布局 + 同帧双录 `-plot` 与带左右 `200 pt` 缓冲的三窗格矢量 `-pan` + Direct2D 整屏矢量重光栅化），只要渲染耗时增加 `3–5 ms` 就会跨过单帧截止点跃升至双帧 `33.4–37.5 ms`。相比之下，`ComputeScales` 在 250 根可见下的 `map` 分配耗时仅约 `5–8 µs`（占单帧预算 `~0.05%`），并非 `33.6 ms` 掉帧的成因；真正能消除第 0 步跨帧尖峰的方向是压缩三窗格 `-pan` 的 Direct2D 矢量光栅化成本（如在空闲 Windows 实机上验证 P4b GPU `OffscreenImage` 保留层收益）。

---

## 五、 文档、规范与交付一致性漂移

* **架构文档滞后**：`README.md` 与 `docs/rules/directory-and-naming.md` 仍描述已移除的 `v1.0.x` 结构（`internal/chartcore`、`input.go`、`hover.go`、`-hover`、`-crosshair-x/y`），与当前 `model/` + 7 个 `internal/*` 包和 `view.go` 10 层结构不一致。
* **接入指南版本撕裂**：`docs/INTEGRATION.md` 前半部分沿用旧版 v1 符号（`BeginDrawing`、`SnapshotDrawings`、`SetPriceScaleMode`、`BeginBoxZoom`、`TooltipHidden`、`DrawingDocument v1`），文末“场景配方”已更新为新版 v2 API。
* **规则内部冲突**：`docs/rules/data-and-extensions.md` 第 2.2 节写“自定义窗格不可在仍挂载指标或画线时删除”，第 4.4 节又写 `RemovePane` 级联清理该窗格的画线及撤销栈（与 `panes_api.go` 实际实现一致），需统一删除第 2.2 节中的过时表述。
* **压测产物混杂与终验待闭环**：根目录残留 `38709f9` 的 `winbench-*.json`（含 Quick 短测与更早正式轮次混存，`features-run-1/2` 为 FAIL），而最新性能候选 `aa259b4` 尚未在空闲 Windows 11 桌面完成干净工作树的 `-RequireOfficial` 正式 6 轮压测及 4 皮肤 × 3 档 DPI 视觉截图复验。

---

## 六、 经第一性原理核验排除的误报备案

* **`chart.go` 历史浏览离屏追加未递增 `FrameState.layout.Time.count`（已排除）**：该早退分支受 `afterVis.To <= c.store.Len() - 1` 严格保护；在此不变式下，`Projection` 对所有可见槽位的 `Visible()`、`Pick()`、`Center()`、`SlotAt()` 计算对 `count` 增大完全恒等，且 `VisibleRange()` 直接读 `c.vp`、`passLastPrice` 直接读 `c.store.Len()-1`，不存在实际可见缺陷。

---

## 七、 建议修复与验收排期

1. **第一批（P1 正确性与状态机止血）**：修复 **P1-01 至 P1-08**（附图标记锚定与双边钳制、`OnMouseMove` `!buttonDown` 防粘连、`HitTest` 粗筛放行、`SyncGroup` 左越界与 `syncedEndTS`、`PaintAll` 去 `hovered`、草稿/锁定画线平移与留白区框选），每项附带确定性无窗口回归测试。
2. **第二批（P2 边界收口与架构去冗余）**：修复 **P2-01 至 P2-04**（空心柱按 `<= 2*pw` 分流对齐、插件拖动轴校验、`ind:` 前缀保留、`DrawText` 溢出与 `ringSMA` 抵消防护）及 **A1–A5**（`OverlayFrame.DeltaBars`、共享 LOD 缓存并隔离导出副作用、`UpdateNode` 去重算、`passLegends` 复缓冲与对比读数、`work-root` 快捷键转发）。
3. **第三批（数据驱动验证、文档同步与实机终验）**：对 **P2-05** 运行单变量消融微基准决定是否前移；在空闲 Windows 11 实机评估 P4b GPU 保留层对 `features` 第 0 步拖动尖峰的实际收益；同步刷新 `README.md`、`docs/INTEGRATION.md` 与 `docs/rules/`，清理根目录临时压测文件，并以干净提交完成 `-RequireOfficial` 正式 6 轮与 4 皮肤 × 3 档 DPI 截图归档。