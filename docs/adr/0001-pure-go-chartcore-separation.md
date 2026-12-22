# ADR-0001: `internal/chartcore` 纯 Go 零外部依赖分层

- **状态**：Accepted
- **日期**：2026-12-21（立项基线，v0.6.0 复核生效）

## 背景

K 线图表既包含强数学/数据结构逻辑（OHLCV 校验、前缀摊薄存储、连续视窗投影、线性/对数/百分比比例尺、刻度与指标缓存），也包含 NSGo UI 框架适配（`core.Signal` / `core.Memo`、Canvas 绘图命令、手势与窗口生命周期）。若两者耦合在同一层，核心算法将绑定到 UI 线程与图形后端，难以做高覆盖率属性测试，也容易在框架升级时引发大面积回归。

## 决策

1. 将与 UI 框架无关的全部核心算法下沉到 `internal/chartcore` 包，**严格限制只导入 Go 标准库**（禁止依赖 `github.com/nsgo-dev/nsgo` 或 `golang.org/x/image`）。
2. 根包 `klinechart` 作为唯一公开外观层：通过类型别名（`Bar`、`Range`、`IndicatorInput`）零拷贝复用纯值类型，但隐藏 `Store`、`Viewport`、`Geometry`、`PriceScale` 等内部可变状态机。
3. 所有宿主示例（`examples/*`）与压测工具（`cmd/winbench`）只能导入根包 `klinechart`，严禁绕过公开 API 访问 `internal/chartcore`。

## 后果与权衡

- **收益**：核心数据、视窗与比例尺逻辑可在任意平台以毫秒级纯单元测试与基准测试验证；未来切换或升级 NSGo 大版本时，内核算法零改动。
- **代价**：部分几何与坐标类型需在根包做一层轻量转换（如 `float64` 逻辑点到 `core.Points` / `float32`），且公开方法无法直接暴露 `chartcore` 内部结构。

## 代码落点

- `internal/chartcore/store.go`、`viewport.go`、`geometry.go`、`ticks.go`、`indicator.go`
- `chart.go`（类型别名与委托封装）
- `examples/external-host/`（CI 独立模块验证外部仅依赖公开根包）
