# ADR-0008 模块版本与覆盖层文档版本

2026-12-24 · 沿用，替代 [ADR-0005](0005-zero-cgo-offscreen-export-and-v1-json.md) 的 JSON v1 兼容策略

## 背景

多轴和未来锚点需要新的画线格式。Go 模块的语义导入版本与 JSON 文档版本分别管理。

## 决策

保留模块路径 `github.com/shenjing023/KLineChart-nsgo`。当前路径使用 v1 系列标签。发布 Go 主版本 v2 时需要迁移至带 `/v2` 后缀的模块路径。

覆盖层采用 `OverlayDocument` 版本 2。`RestoreOverlays` 先校验整个文档，再一次性替换。版本不符、`overlays` 缺失或为 `null`、ID 重复、类型未知、锚点无效、窗格或轴不存在都会使整批失败。图表和文档的品种代码都非空时，二者必须相同。

## 后果与权衡

失败保留原画线。空数组可清空画线。宿主负责文件读写和旧格式迁移，也负责按需要检查周期。计算与覆盖层插件通过根包接入，见 [ADR-0013](0013-public-api-boundary.md)。

## 代码落点

[模块](../../go.mod) · [文档接口](../../overlays_api.go) · [原子校验](../../internal/interact/overlay.go) · [迁移说明](../INTEGRATION.md)
