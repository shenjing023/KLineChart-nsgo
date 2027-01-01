# ADR-0005 离屏导出与早期画线文档

2026-12-22 · 导出决策沿用，画线 JSON v1 兼容策略由 [ADR-0008](0008-refactor-scope-and-overlay-document-schema.md) 替代

## 背景

宿主需要在窗口被遮挡、尚未挂载或指定其他尺寸时导出图片，还需要跨会话恢复画线。

## 决策

导出使用纯 Go 软件光栅器。引擎线程复制 `Viewport`，按导出尺寸重新计算布局与量程，将绘制命令录入独立的 `gfx.Tape`。导出不修改实时视窗、信号或屏幕缓存。

`ExportImage` 返回调用方独占的图像。`ExportPNG` 同步写出。`PreparePNG` 完成录制与文字度量，返回的编码函数可在后台并发写入不同目标。字体按宿主提供的 TTF、OTF 或 TTC、系统字体、内置点阵字体的顺序选择。

## 后果与权衡

软件光栅器需要维护文字、裁剪和透明合成规则。早期 `DrawingDocument` 的 v1 兼容承诺限于 `v1.0.x`，当前 `OverlayDocument` 只接受版本 2。

## 代码落点

[导出](../../export.go) · [字体](../../internal/raster/font.go) · [光栅化](../../internal/raster/raster.go) · [导出回归](../../export_test.go)
