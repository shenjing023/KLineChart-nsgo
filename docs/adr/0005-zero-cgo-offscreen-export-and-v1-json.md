# ADR-0005: 纯 Go 零 CGO 离屏光栅导出与 JSON `v1` 向后兼容持久化

- **状态**：Accepted
- **日期**：2026-12-22（v0.5.0 确立 JSON v1 扩展规范，v0.6.0 确立纯 Go 导出）

## 背景

专业看盘与复盘场景需要两类持久化产物：（1）画线文档的跨重启保存与恢复；（2）当前视图的高清 PNG 截图归档（且可能对未挂载或未布局的图表调用）。如果离屏导出依赖 Skia/Cairo/系统窗口截图或 CGO，将破坏本仓库 `CGO_ENABLED=0` 的纯 Go 交叉编译与 Linux 无窗口测试优势；如果画线文档频繁破坏 JSON Schema，则会导致用户历史复盘画线失效。

## 决策

1. **纯 Go 零 CGO 离屏导出**：
   - `ExportImage` / `ExportPNG` 复用现有绘制逻辑录制到独立 `core.NewDrawing`，再通过纯 Go 光栅器（`export_raster.go`）输出 `*image.RGBA` / PNG。
   - 字体加载基于 `golang.org/x/image/font/opentype`，依次支持调用方传入 `FontData`（含 `.ttf`/`.otf` 与 `.ttc` `ParseCollection` 回退）、平台系统字体与内置点阵字体兜底。
   - 渲染期间使用 `Viewport` 值拷贝，严格保证零副作用（不改 `window`、`bounds` 或任何 `Signal`），并设置 `16,000,000 px` 物理像素上限防 OOM。
2. **JSON `v1` 持久化向后兼容**：
   - `DrawingDocument.Version` 固定为 `1`，所有新增可选字段（如 `Style`、`Text`）均带 `omitempty` 且零值回落主题默认值。
   - `RestoreDrawings` 采用整批原子校验：遇到未知版本、未知 `DrawingKind`、跨品种或缺失窗格时整批拒绝并保留原画线。

## 后果与权衡

- **收益**：保持 `CGO_ENABLED=0` 单二进制构建与全平台无窗口可测性；导出 PNG 不受屏幕缩放或窗口遮挡影响；旧版 `v1` 画线文件可无损升级恢复。
- **代价**：纯 Go 光栅器需要自行维护路径、裁剪、虚线与抗锯齿文字渲染，且需持续与 NSGo 原生绘制视觉保持对齐。

## 代码落点

- `export.go`、`export_raster.go`、`export_test.go`
- `overlays.go`（`DrawingDocument`、`DrawingStyle`、`SnapshotDrawings`、`RestoreDrawings`）
- `docs/API-STABILITY.md`
