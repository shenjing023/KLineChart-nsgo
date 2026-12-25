# KLineChart-nsgo 架构与边界整改复审与收口建议报告

| 项目 | 说明 |
| --- | --- |
| 复审日期 | 2026-12-25 |
| 审查对象 | PR01–PR18 整改后的全仓 22 份导出源码、测试与工程文档（程序集成点 `f373683`，tree `e2a7763`） |
| 复审方法 | 从第一性原理出发，逐项核验 18 项整改的数据不变式、几何/数值边界、交互状态机转移与跨 PR 耦合行为 |
| 总体结论 | **18 项整改整体完成度高，核心缺陷均已触及根因并配有确定性无窗口回归测试**；复审新定位出 **2 项可稳定复现的 P2 边界缺陷（N1、N2）** 与 **3 项次要边界/文档残余（B1–B3）**，建议在小补丁收口后再执行 Windows 11 物理屏正式终验 |

---

## 一、 PR01–PR18 逐项复核总览

| 任务 | 复核结论 | 第一性原理核验要点 |
| :---: | :---: | --- |
| **PR01** 离屏追加尾层交接 | **通过** | `chart.go` 在 `appended` 离屏早退前对比新旧 `ComputeTailRegion` 有效性；仅在旧尾区有效且新尾区失效时触发一次底图重录，无论最新价/图例/顶栏开关如何均不丢柱，后续深历史保持零底图重录 |
| **PR02** 联动越界定位 | **通过** | `sync.go` 优先拦截完全左越界（`endTS < firstTS`）与完全右越界（`startTS > lastTS`），经 `CenterHistorical(0 / N-1)` 贴边定位并保留正常柱距与同周期 `FitAll`，消除 `FloorIndex` 未命中误判 |
| **PR03** 远程光标完整区间 | **通过** | `syncMemberState` 持久化 `syncedEndTS`，`refreshSyncCursor` 透传原右界，解绑、禁用、换序列与销毁统一经 `clearSyncedCursor` 清理，跨周期前插/追加/Resize 不再丢失光标 |
| **PR04** 插件拖动跨轴禁令 | **通过** | `validateOverlayReplacement` 统一约束 `Update`、拖动预览与松手提交的 ID、Kind、归一化 Pane/Axis；非法预览立即回滚 `startOv` 并切入 `GestureConsumed` 吸收余下事件，零撤销污染 |
| **PR05** 指针手势配对 | **通过** | `OnMouseMove` 对 `pointerDown && !buttonDown` 统一调用 `rollbackGestureInto` 并清零 `pressHit` 与 `lastAxisClickAt`；`OnBlur` 经 `applyInteractResult` 走同一回滚路径，覆盖全部 5 种活动手势 |
| **PR06** 屏幕几何命中 | **通过** | 冷/热路径彻底移除锚点时间戳误筛；`TextAnnotation` 与自定义插件走动态精确测量，其余内置图形使用含派生顶点与手柄半径的保守包围盒，逆序/手柄优先/锁定阻挡保持一致 |
| **PR07** 持久层与悬停隔离 | **有条件通过** | `-drawings` 恒传 `hovered=false`，内置悬停仅绘轮廓无半透明双倍混色，`NeedsHoverRefresh` 覆盖全部覆盖层变更；但 **`SetTool` 切入非空闲工具时未清理 `c.hover`（见 N2）** |
| **PR08** 草稿态起拖平移 | **通过** | `ToolDrawing` / `ToolMeasure` 下放行 `HitOverlayBody` / `HitOverlayHandle` 满 `6 pt` 转入 `GestureViewportPan` 并抑制点击，保留原草稿锚点与未提交状态 |
| **PR09** 留白区框选放大 | **通过** | 改用 `PickUnclamped`（右边界取 `math.Nextafter(PlotWidth, 0)`）与 `Visible()` 求交，正确处理右侧留白、反向拖动、纯留白、单根、空图与 `FitAll` |
| **PR10** 按目标轴布局标记 | **有条件通过** | 左轴与 MACD 等非默认轴向内安全堆叠且不越界；但 **`VolumePane` 默认轴的 `MarkerBelowBar` 第 2 个及以上标记必然被静默丢弃（见 N1）** |
| **PR11** 空心柱像素对齐 | **通过** | `hollowStrokeRect` 以 `2*pw + 1e-9*pw` 分流空心内移 `pw/2` 与窄柱实心填充，100%/125%/150% 透明底边缘 Alpha 断言闭环 |
| **PR12** 图表节点保留前缀 | **通过** | `AddComputeNode` 在调用 `AddNode`（及 `Factory`）前拒绝空公开 ID 及 `ind:` / `__builtin_` 实际写入 ID，独立 `ComputeEngine` 与合法上游引用不受影响 |
| **PR13** 均线极端抵消精度 | **通过** | 双 limb 精确前缀 + `windowSum` + `exactWindowSum`（2304 bit `big.Int`/`big.Float`）在四路径下与 `big.Rat` 完全对齐；仅 `BOLL` 的 `ringWelford` 尚未同步（见 B1） |
| **PR14** `OverlayFrame.DeltaBars` | **通过** | 公开与内置整图拖动统一走 `SlotAt` 槽位差并带 `int` 溢出守卫，零分配；工作台盈亏比框已消除 `/10.0` 硬编码 |
| **PR15** `UpdateNode` 单遍拓扑 | **通过** | `recomputeSubgraph` 合并唤醒上游、替换节点与受影响活跃下游为单次拓扑遍历，全量回调 `2 → 1`，成环或缩减输出失败保持原子回滚 |
| **PR16** 工作台工具焦点与快捷键 | **通过** | 工具按钮调用 `focusMainChart()` 移交焦点至 `mainChartRef`，宿主快捷键经 `FocusWithin` + `KeyNotEditing` 单次绑定，四皮肤与分屏回归全绿 |
| **PR17** 图例复缓冲与引用释放 | **通过** | `passLegends` 每次调用 `Model.SeriesInto(pl.seriesBuf)` 恢复模型顺序，并在缩容时 `clear` 尾部释放已移除对比标的引用 |
| **PR18** 文档与独立宿主示例 | **有条件通过** | `README.md`、`docs/INTEGRATION.md` 与 `docs/API-STABILITY.md` 主干已对齐 10 层架构与 v2 API 且独立宿主编译/行为测试通过；残留 2 处细微旧表述（见 B3） |

---

## 二、 新定位的 2 项确定性缺陷（建议终验前修复）

### N1（P2，PR10 边界遗漏）：`VolumePane` 默认轴的 `MarkerBelowBar` 无法堆叠第 2 个及以上标记

* **代码位置**：`internal/render/passes.go`（`passMarkers`）
* **第一性原理推演**：
  * `VolumePane` 默认轴固定 `PinZero: true`；在常规全非负成交量下 `scale.Low == 0`，因此 `scale.Y(0, aTop, aBot)` 恒等于窗格底边 **`aBot`**。
  * 当在同一根 K 线的成交量窗格放置 2 个 `MarkerBelowBar`（`m.Above == false`）时：
    1. 代码判定 `anchored = true`、`direction = +1`（向下堆叠），`anchor = aBot + 10`；
    2. 第 1 个标记因 `stacked == false` 被钳制至 `y = aBot - high`，并记录堆叠边界 `pl.markerStack[key] = y + high = aBot`；
    3. 第 2 个标记进入 `stacked == true`，算出 `y = edge + low + 2 = aBot + low + 2`，随后 `y + high <= aBot` **必然为假**（即便降级隐藏文字，`aBot + 4 + 2 + 4 <= aBot` 仍为假），导致**无论成交量窗格多高，第 2 个及以后的下方标记都被静默丢弃**。
* **修复建议**：当 `pane.ID == scene.VolumePane && !m.Above && scale.Low >= 0` 时，底边下方物理上不存在任何空间，直接按非锚定下边缘处理（`anchored = false`，`direction = -1`，从 `aBot` 向上向内堆叠）；仅当 `scale.Low < 0`（零基线悬浮于窗格中部）时保持向下锚定零基线。
* **回归测试**：在 `internal/render/render_test.go` 补充 `VolumePane` 同柱 2–3 个 `MarkerBelowBar` 堆叠用例，断言全部标记均在 `[aTop, aBot]` 内且互不重叠。

### N2（P2，PR07 / PR08 状态耦合）：`SetTool` 切入非空闲工具未清理 `c.hover`，导致旧悬停高亮残留并错位冻结

* **代码位置**：`internal/interact/hsm.go`（`SetTool`、`OnMouseMove`）
* **第一性原理推演**：
  1. 在 `ToolIdle` 下鼠标悬停于某覆盖层（如 `"rect-1"`），`c.hover` 置为 `{Kind: HitOverlayBody, OverlayID: "rect-1"}`，`-interact` 挂载并绘出高亮轮廓。
  2. 指针仍在 `"rect-1"` 上时，用户通过快捷键（如 `T`/`H`/`M`）或工具栏按钮调用 `SetTool` 切入 `ToolDrawing` / `ToolMeasure` / `ToolBoxZoom`。
  3. `SetTool` 未清理 `c.hover`，而 `OnMouseMove` 仅在 `c.tool == ToolIdle` 时刷新 `c.hover`。
  4. **后果**：整个画线、测距或框选期间，即使鼠标移走，`"rect-1"` 的悬停高亮仍永久停留在 `-interact` 上；若用户按 PR08 在草稿态拖拽平移视窗，`-pan` 通过 GPU `Transform` 平移而 `-interact` 不重绘，旧高亮边框会**原地悬浮错位在旧屏幕坐标上**。
* **修复建议**：在 `Controller.SetTool` 中，当 `mode != ToolIdle && c.hover.Kind != HitNone` 时立即清零 `c.hover = HitResult{}` 并置 `res.Dirty |= gfx.DirtyHover`。
* **回归测试**：在 `render_regression_test.go` 或 `interact_regression_test.go` 增加“悬停画线 → `SetTool(ToolDrawing, OverlayTrendLine)` → 验证 `-interact` 立即卸载且 `Hover().Kind == HitNone`”用例。

---

## 三、 次要边界与文档残余（按需收口）

* **B1：`BOLL` 极端抵消精度尚未与 `MA` 统一**
  * PR13 已将 `MA`/`VOL-MA`/`RSI`/`CCI` 的极端抵消收敛至与 `big.Rat` 一致，但 `BOLL` 仍使用 `ringWelford`（以首元素作为 `r.ref`，每 4096 步重锚定）。在 `[1e18, 10, 10]` 输入下，`BOLL(2, 2)` 全量仍输出 `MID = 0`，而 `UpdateTail` 输出 `10`。后续若需全内置滑窗指标数值口径统一，可在 `ringWelford.push` 检测到剧烈抵消时提前触发 `reanchor()`。
* **B2：鼠标静止时滚轮缩放/键盘平移/折叠窗格后的滞留悬停**
  * `chart.go` 当前仅在 `DirtyDrawings` 时执行 `RefreshHover`。若鼠标静止悬停在某覆盖层上，随后通过滚轮、方向键平移/缩放或折叠该窗格，覆盖层已移走或隐藏，但在下一次鼠标移动前 `c.hover` 不会清空。可在 `commit` 检测到 `DirtyViewport | DirtyScale | DirtyLayout` 且 `c.interact.Hover().Kind != HitNone` 时一并重算或清除悬停。
* **B3：3 处细微文档与目录残余**
  1. `README.md` 第 153 行（“多窗格与指标”段末）仍写着 `绘图所在窗格不会被隐式删除`，与当前 `RemovePane` 级联清理行为矛盾，建议删改。
  2. `docs/rules/directory-and-naming.md` 第 3 节符号命名表仍残留已移除的旧符号正例 `BoxZoomActive()`、`MeasureActive()` 与 `IndicatorDefinition`，建议替换为 `ActiveTool()` 与 `ComputeNodeSpec`。
  3. 顶层 `docs/` 存在 `docs/klinechart-nsgo-架构-边界与潜在缺陷审查报告.md`，与 `docs/rules/directory-and-naming.md`“顶层仅保留 4 份长期基线、过程性审查归档 `docs/archive/`”的约定不符，建议移入 `docs/archive/` 或删除重复副本。

---

## 四、 最终发布前建议收口顺序

1. **小补丁修复 N1 + N2（可选顺带清理 B2、B3）**：补齐 `VolumePane` 下方标记堆叠与 `SetTool` 清理悬停的确定性回归测试，确保 `gofmt`、`go test -race ./...`、`go vet ./...`、`golangci-lint run ./...` 及独立宿主 `examples/external-host` 全绿。
2. **Windows 11 物理屏正式验收**：在空闲 Windows 11 x64 物理显示器（150% DPI、60 Hz、1280×720）上基于干净提交执行：
   * `powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.tests.ps1`
   * `powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1 -RequireOfficial`（6/6 PASS）
   * `powershell -ExecutionPolicy Bypass -File .\scripts\capture_workstation.ps1 -AllSkins -Scales 100,125,150 -OutDir <仓外目录>`（四皮肤 × 三档 DPI 截图归档）
3. **归档实机证据**：将最终干净提交的 SHA、树哈希、二进制 SHA-256 与实机压测结果记入 `docs/PERFORMANCE.md` 与 `docs/COMPATIBILITY.md`，完成整轮闭环。