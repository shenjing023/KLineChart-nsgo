# ADR-0012: 正交交互状态机、统一 HitTest 与开放覆盖层插件体系

- **状态**: Accepted
- **日期**: 2026-12-24
- **关联**: [ADR-0002](0002-ordinal-x-axis-and-timestamp-anchoring.md)、[ADR-0007](0007-hover-overlay-layer.md)、[ADR-0008](0008-refactor-scope-and-overlay-document-schema.md)

## 背景（Context）

旧实现将画线状态、指针拖动、滚轮防抖、轴双击复位与悬停命中分散在根包多个文件及事件闭包中，且画线种类硬编码、撤销栈采用整表快照复制、文本标注依赖渲染副作用缓存 `textBoxes`。

## 决策（Decision）

1. **正交分层状态机（`ToolMode × DraftStep × GestureKind`）与可注入 `Clock`**：`internal/interact` 将工具模式与指针手势正交建模，允许在多点画线或测距草稿态中途拖拽平移视窗并保留已落锚点；中途按 `Escape` 或切换工具回滚当前手势并进入 `GestureConsumed` 吞掉余下事件流；轴双击（350 ms）与滚轮历史边界防抖（200 ms）统一通过可注入 `Clock` 计时，测试零 `time.Sleep`；`OnBlur` 同步清理修饰键、悬停与磁吸高亮并回滚活动拖拽。
2. **统一纯函数 `HitTest` 与未来区锚点豁免**：命中优先级锁定为 `Axis > PaneDivider > OverlayHandle > OverlayBody > PlotArea`（逆绘制序、跳过隐藏、锁定停止穿透）；对含 `OffsetBars > 0` 或 `UnboundedTime() == true` 的覆盖层跳过原始 `[minTS, maxTS]` 初筛，防止基准时间戳滑出左边界后未来区画线失灵；`TextAnnotation` 直接调用 `gfx.TextMeasurer`，消除渲染副作用缓存。
3. **开放 `OverlaySpec` 插件注册表与增量 `Command` 撤销栈**：内置 10 种画线与外部自定义覆盖层共享同一 `OverlaySpec` 契约；所有写入与撤销栈节点深拷贝 `Points`/`Props` 并校验 JSON 语法与 16 KiB 上限；`PrunePane`/`PruneAxis` 同步清理撤销/重做栈中关联条目，杜绝 `Ctrl+Z` 复活孤儿覆盖层。
4. **新版 `OverlayDocument`（`Version: 2`）原子恢复**：严格要求 `Version == 2`，遇旧版 `Version: 1`、未知版本、跨品种、缺轴或越界 `OffsetBars` 时整批原子拒绝，保持现有覆盖层不变。

## 后果与权衡（Consequences）

- 交互内核保持纯 Go 零外部依赖，可在无窗口环境下确定性验证全部状态转移。
- 外部宿主仅通过根包 `klinechart` 暴露的薄适配器注册和驱动自定义 `OverlaySpec`，不接触 `internal/*`。

## 代码落点（References）

- `internal/interact/overlay.go`、`internal/interact/builtins.go`、`internal/interact/hsm.go`、`internal/interact/interact_test.go`
