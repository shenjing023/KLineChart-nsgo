# ADR-0010: 统一同步计算 DAG、无损尾根更新与 2 层指标金字塔

- **状态**：Accepted
- **日期**：2026-12-24（M1）

## 背景

`v1.0.1` 中默认 MA、日内 VWAP 与通用指标分属三条独立链路，无法表达 `EMA(RSI(14), 9)` 等组合衍生指标；滑窗指标每行重扫 $O(P)$，且缺少指标侧极值金字塔支撑全景自动缩放与 M4 抽稀。

## 决策

1. **单线程同步 DAG**：`internal/compute.Engine` 将 MA、VOL-MA、VWAP、13 内置指标、组合指标及外部自定义节点统一为无环计算图，支持引用计数驱动的惰性休眠与唤醒重算，并由 `SetTimezone` 仅失效时区敏感子图。
2. **前插脏区间传播与 2 行检查点**：递推节点仅保留 `prev`/`cur` 2 行尾部类型化结构体检查点；前插按拓扑序传播 `[0, dirtyEnd)`（无状态滑窗向右扩展 `Lookback - 1`，上游 `Stateful` 或全量重算传染下游），避免组合滑窗前插残留旧值。
3. **批量滑窗与无损单行尾根分离**：`RingSMA`、`RingWelford`（基准平移 + 4096 根重锚定）与 `MonotonicDeque` 仅用于 `Reset`/`Prepend` 批量扫区间；`UpdateTail` 单行更新改走直接扫描或无损重算，彻底消除 `MonotonicDeque` 不可回滚与 `RingWelford` 高频覆盖漂移产生 `NaN`。
4. **独立 `OutputStore` + 2 层金字塔（256 / 4096）**：每块每列仅存 `16 + 1 = 17` 个摘要节点（含 `HasNaN` 断点标志与极值位置），兼顾全景 M4 抽稀与 `< 7 MiB` 内存红线；外部宿主通过根包 `compute_api.go` 接入，零接触 `internal/*`。

## 后果与权衡

- **收益**：8 周期 `RSI-WILDER`（10 万根）实测保留堆增量 `6.40 MiB`（低于 `7 MiB` 门禁）；7 指标重型 DAG 尾根替换实测 `16.8–22.3 µs/op`、`0 allocs/op`；5,000 步全指标随机差分误差 $\le 10^{-9}$。
- **代价**：大周期 CCI 维持连续切片双遍扫描，有序滑窗结构留待实测出现瓶颈再评估。

## 代码落点

- `internal/compute/output_store.go`、`internal/compute/dag.go`、`internal/compute/primitives.go`、`internal/compute/builtins*.go`
- `compute_api.go`、`examples/external-host/compute_dag_test.go`
