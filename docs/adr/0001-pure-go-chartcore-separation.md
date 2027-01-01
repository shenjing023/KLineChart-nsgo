# ADR-0001 算法与界面分层

2026-12-21 · 分层原则沿用，原 `internal/chartcore` 已拆分

## 背景

数据校验、坐标投影和指标计算需要独立于窗口、手势和绘图后端进行测试。

## 决策

初版将纯 Go 算法集中在 `internal/chartcore`。后续按职责拆为 `data`、`compute`、`scene`、`interact`、`gfx`、`render` 和 `raster`。共享值类型见 [ADR-0014](0014-model-leaf-single-factory-and-cow-undo.md)。

根包负责 NSGo 组件和宿主 API。`internal/render` 可使用 NSGo 的 `core`，`internal/raster` 可使用 `golang.org/x/image`。其余内部包的直接依赖限于标准库和边界测试允许的项目包。

## 后果与权衡

宿主通过根包使用图表。内部实现可以替换，跨包调用必须遵循依赖方向，新增依赖需同步核对边界测试。

## 代码落点

[依赖矩阵](../../boundary_test.go) · [图表状态](../../chart.go) · [原生视图](../../view.go) · [外部宿主](../../examples/external-host/)
