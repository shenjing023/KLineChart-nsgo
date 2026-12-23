# ADR-0011: FrameState 懒快照、6+2 路信号扇出与单轨 RenderPass 管线

- **状态**: Accepted
- **日期**: 2026-12-24
- **关联**: [ADR-0003](0003-layered-canvas-pan-slab-and-tail-fast-path.md)、[ADR-0008](0008-refactor-scope-and-overlay-document-schema.md)

## 背景（Context）

旧实现在根包 `klinechart` 维护 23 路信号、28+ 派生 `Memo` 与屏幕/尾区/拖动条带/离屏导出四套重复绘制逻辑，导致坐标对齐、双轴刻度与尾根刷新语义容易漂移；软件光栅器每次填充和文字渲染均分配新缓冲，1080p 导出光栅阶段耗时约 35 ms、分配 7,550 次。

## 决策（Decision）

1. **矢量友好批处理接口与不可变 `gfx.Tape`**：`internal/gfx` 定义显式颜色透明度、轴对齐 `ClipRect` 与 `PixelAlign{Disabled}` 语义的 `Painter` 接口及平面数组 `Tape`，供屏幕 `NSGoPainter`、离屏 `internal/raster` 及后续 M5 矢量后端共用。
2. **单轨 `RenderPass[]` 与分层 `FrameState`**：`internal/render` 通过 `FrameState.Commit(gfx.DirtyMask)` 懒更新 `Layout` / `Scales` / `Cursor` 子快照；屏幕热路径 `NSGoPainter` 直写 `*core.Drawing`（`BeginPath().Rect().Fill()`、缓存虚线模式、按窗格合并 `ClipRect`、`Scope.MeasureText` 复用字体度量缓存）；普通态与 `PanSlab` 共享统一时间轴算法，`PanSlab` 覆盖全部活动轴（右轴、左轴与叠加轴）。
3. **10 万根 `FitAll` 全景双口径预算与 L0 边界对齐**：全景 LOD 桶数收敛在 `[160, 320]`，指标 `OutputStore.QueryM4Into` 将内部桶边界对齐到 256 行 L0 金字塔节点，在 1280×720 开启双轴 + MA + BOLL + MACD + 2,000 标记下实测 `gfx.Tape` 79 次（预算 $\le 120$）、`core.Drawing.Ops` 7,068 条（预算 $\le 8,000$）、录制约 0.89 ms（目标 $< 1\text{ ms}$）。
4. **池化纯 Go 软件光栅器**：`internal/raster` 在单次导出会话内复用 `vector.Rasterizer`、`image.Alpha` 遮罩及 `sync.Pool` 字体实例集合，对不透明轴对齐矩形走连续行切片直写，并补齐折线 `miter`/`round`/`bevel` 拐角与对齐 NSGo 的 `BaselineMiddle` 偏移。1080p 导出光栅实测降至约 3.3 ms、18 次分配。

## 后果与权衡（Consequences）

- 屏幕、窄尾区、拖动条带与离线 PNG 导出共用同一坐标与渲染规则，M5 接入 SVG 无需重写 `RenderPass[]`。
- 池化 `FontEngine` 采用 `sync.Pool` 隔离并发 `opentype.Face`，消除多 goroutine 并发 `PreparePNG` 时的数据竞争。
- 根包信号切换与旧 `internal/chartcore` 移除随 M2/M3 根包收口一并完成。

## 代码落点（References）

- `internal/gfx/painter.go`、`internal/gfx/tape.go`
- `internal/raster/font.go`、`internal/raster/raster.go`
- `internal/render/theme.go`、`internal/render/state.go`、`internal/render/passes.go`、`internal/render/ui_passes.go`、`internal/render/nsgo_painter.go`
- `internal/compute/output_store.go`、`internal/scene/scene.go`
