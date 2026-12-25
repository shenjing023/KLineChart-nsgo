# ADR-0014: 零依赖值叶子包 `model`、单一 `New*` 指标工厂与 CoW 快照撤销栈

- **状态**：Accepted
- **日期**：2026-12-24
- **关联文档**：[docs/API-STABILITY.md](../API-STABILITY.md)、[docs/rules/interfaces-and-boundaries.md](../rules/interfaces-and-boundaries.md)、[docs/architecture-cleanup-r1-r5.md](../archive/architecture-cleanup-r1-r5.md)

## 背景（Context）

完成 M0–M4 模块化内核重构后，全仓在结构收敛阶段仍保留四类高代价冗余：

1. **跨包值类型镜像与拷贝**：根包与 `internal/{gfx,data,compute,scene,interact}` 重复定义 `Bar`/`Range`/`Bounds`/`Anchor`/`Point`/`Rect`/`Segment` 及 10 组枚举，导致 10 万根 `SetData` 每次触发 `toDataBars` 4.8 MB 切片拷贝，自定义覆盖层绘制每帧需分配转换切片。
2. **双套内置指标工厂**：根包同时暴露 `ComputeMA`..`ComputeVWAP` 与 `NewMA`..`NewDMI` 两套工厂函数，功能重叠且 `wrapInternalSpec` 未保留 `Inputs`/`Outputs` 元信息。
3. **增量命令撤销栈复杂度与边界缺陷**：`internal/interact` 的 `Command` / `batchCmd` 实现约 250 行代码，但在连续更新合并与全量恢复后存在回退顺序错位风险，且 `RestoreOverlays` 不可撤销。
4. **信号链先复用再解复用**：`Chart` 将悬停、测距与瞬态 UI 复用至单一 `interactRev` 再通过 6 个 `core.Memo` 解复用，且 `SetLastPriceLineVisible` 复用 `DirtyTail` 导致无效尾区重录。

## 决策（Decision）

1. **提取纯标准库零依赖公开叶子包 `model/`**：
   - 将纯值结构（`Bar`、`Range`、`Bounds`、`Anchor`、`Point`、`Rect`、`Segment`）与纯值 ID/枚举迁入 `github.com/shenjing023/KLineChart-nsgo/model`。
   - 根包 `klinechart` 与 `internal/*` 通过 Go 类型别名（`type Bar = model.Bar`）零拷贝共享同一类型，不向外部暴露 `internal/*` 类型（避免 `reflect`/`go doc` 泄漏）。`boundary_test.go` 扩展为 10 包 AST 依赖门禁。
2. **收口为单一 `New*` 指标工厂体系**：
   - 移除 `ComputeMA`..`ComputeVWAP`，保留 `NewMA`..`NewDMI` 并补齐 `NewVWAP()`。
   - 在 `ComputeNodeSpec` 上提供值语义方法 `WithID`、`WithInput`、`Output` 与辅助函数 `NodeOutput`；固定 OHLCV 输入的指标若被调用 `WithInput` 则在校验期返回 `ErrIndicator`。
3. **CoW 不可变快照撤销栈与严格位置约束**：
   - `internal/interact/overlay.go` 改用 CoW 不可变 `[]*Overlay` 快照栈，强制施加 200 步与 4 MiB 堆预算双上限；拖拽预览经 `PreviewReplace` 仅替换单槽指针，取消拖动零分配回滚。
   - 有效 `RestoreOverlays` 计入单步可撤销记录（空覆盖空保持幂等，拖拽中恢复先原子校验再回滚拖拽）；`UpdateOverlay` 禁止原地更改既有覆盖层归一化后的 `(Pane, Axis)`（返回 `ErrOverlay`）。
4. **直连按层修订信号与集中式挂载门控**：
   - 拆分 `lastPriceRev`（配 `gfx.DirtyLastPrice`）、`measureRev` 与 `interactUIRev`，删除 `interactRev` 及 6 个链式解复用 `Memo`。
   - 6 路按需挂载布尔信号全部收敛到 `Chart.commit()` 末尾同步；`makeFrameRequest(scope, ...)` 按 `scope` 懒构造 `MeasurePaint` 与 `HoverUIPaint`。

## 后果与权衡（Consequences）

- **正向收益**：
  - `SetData(100k)` 与 `AddCompareSeries` 消除 4.8 MB 切片拷贝，自定义覆盖层 `OverlayPainter` 实现零分配直传。
  - 指标工厂 API 面减半且完全支持独立 DAG 与图表挂载组合复用。
  - 撤销栈逻辑从命令接口树收敛为不可变快照，消除多点拖拽与 `RestoreOverlays` 回滚边界缺陷并具备硬内存封顶。
  - 渲染信号链路更短、隔离度更高，悬停坐标轴/分隔线不再挂载 `-interact` 画布。
- **权衡**：
  - 开发期一次性移除 `ComputeMA`..`ComputeVWAP` 重复工厂，相关调用方统一迁移至 `New*` + `WithID`/`WithInput`。

## 代码落点（References）

- `model/model.go`、`boundary_test.go`、`types.go`、`compute_api.go`、`indicators_api.go`、`overlays_api.go`
- `internal/interact/overlay.go`、`internal/interact/hsm.go`
- `chart.go`、`view.go`、`export.go`、`panes_api.go`
