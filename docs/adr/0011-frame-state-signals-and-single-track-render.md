# ADR-0011 帧快照与共享绘制流程

2026-12-24 · 沿用，图层信号见 [ADR-0014](0014-model-leaf-single-factory-and-cow-undo.md)

## 背景

屏幕、末根、平移条带与离屏图片分别计算坐标和绘制顺序，容易产生错位或遗漏刷新。

## 决策

`FrameState.Commit` 按 `gfx.DirtyMask` 更新布局、量程和光标快照。只改变光标或悬停目标时复用布局和量程。`Chart.commit` 把变更分发到对应图层，具体条件见 [ADR-0003](0003-layered-canvas-pan-slab-and-tail-fast-path.md)。

`Pipeline.Execute` 按 `Scope` 选择绘制内容。屏幕通过 `NSGoPainter` 直接写入 `core.Drawing`。导出使用独立布局和 `gfx.Tape`，见 [ADR-0005](0005-zero-cgo-offscreen-export-and-v1-json.md)。两条路径共用 `gfx.Painter` 的几何、文字和裁剪接口。

## 后果与权衡

添加绘制内容时，要同时核对所在图层、失效条件、遮挡关系和导出选项。原生文字与软件字体分别测量，测试需区分布局一致性和同一后端内的逐像素一致性。

## 代码落点

[帧状态](../../internal/render/state.go) · [绘制流程](../../internal/render/passes.go) · [绘图接口](../../internal/gfx/painter.go) · [图层回归](../../render_regression_test.go)
