# ADR-0008: 内核重构范围边界、模块版本口径与覆盖层文档 Schema 策略

- **状态**：Accepted
- **日期**：2026-12-24（基线 `v1.0.1` / `161eaa9`）

## 背景

在 `v1.0.1` 完成基础交互、指标与性能修复后，项目启动面向统一多轴场景、同步计算 DAG、全景 LOD 与可扩展覆盖层插件的内核重构（规划见 [architecture-refactor-m0-m4.md](../archive/architecture-refactor-m0-m4.md)）。实施前需先消除三项与既有文档的契约冲突：

1. 仓库已有 `v0.1.0`、`v1.0.0`、`v1.0.1` 标签，按 Go Modules 语义导入版本（SIV）规则，保留无 `/v2` 后缀的模块路径时不能发布 `v2.0.0` 标签。
2. [ADR-0005](0005-zero-cgo-offscreen-export-and-v1-json.md) 承诺 `DrawingDocument` JSON `v1` 向后兼容，而新内核引入多轴与未来留白区混合锚点，不再维护旧版 JSON 导入器。
3. 外部宿主需要编写自定义计算节点与覆盖层插件，但 Go 编译器禁止外部模块导入 `internal/*`。

## 决策

1. **模块路径与交付口径**：[go.mod](../../go.mod) 保持 `module github.com/shenjing023/KLineChart-nsgo` 不加 `/v2`，本轮重构不发布 `v2.0.0` Git 标签，外部宿主通过目标提交 SHA、伪版本或本地 `replace` 消费；既有 `v0.1.0`、`v1.0.0`、`v1.0.1` 标签保持不变。
2. **持久化文档 Schema 范围界定**：[ADR-0005](0005-zero-cgo-offscreen-export-and-v1-json.md) 的 JSON `v1` 兼容承诺限定适用于 `v1.0.x` 基线。新内核采用显式标注版本号的新 `OverlayDocument`（`Version: 2`），不提供 `v1` JSON 导入器；解析器遇到旧版 `Version: 1`、未知版本、跨品种、缺失窗格/轴或越界偏移时整批原子拒绝，保持当前内存画线与磁盘原文件不变。
3. **外部宿主插件边界**：所有面向外部宿主的自定义计算节点与覆盖层插件接口、只读视图与值类型统一收口在根包 `klinechart`，由根包通过薄适配器桥接 `internal/*`，外部模块保持单包导入且零依赖 `internal/*`。
4. **交付范围裁剪**：M0–M4 核心交付统一 `Pane/Axis/Series`、双 Y 轴、基础跨标的对齐、`FitAll` 全景 LOD、同步计算 DAG、正交交互 HSM、未来锚点、开放覆盖层插件、`SyncGroup` 与纯 Go 池化光栅 PNG 导出；SVG 矢量导出、`ScaleIndexed` 指数化坐标与复杂跨市场对齐后置至 M5（M2 绘图原语保留矢量友好槽位）；字形图集、大周期 CCI 有序滑窗与跨块聚合索引按实测决定。

## 后果与权衡

- **收益**：避免外部模块因无 `/v2` 路径打 `v2.0.0` 出现 `go get` 解析失败；避免旧 JSON 迁移代码污染新锚点与多轴模型；收缩首轮交付面并保持外部宿主单包导入体验。
- **代价**：不提供 Go SIV 大版本标签承诺；升级至新内核的宿主需按新 API 迁移，旧版 `v1` 画线文档不会被自动导入。

## 代码落点

- `docs/archive/architecture-refactor-m0-m4.md`（M0–M4 总体蓝图）
- `boundary_test.go`（9 包 AST 依赖矩阵门禁）
- `go.mod`、`examples/external-host/go.mod`
