# ADR-0004: 单线程引擎模型、代次校验与 `core.Untracked` 动态挂载隔离

- **状态**：Accepted
- **日期**：2026-12-22（v0.2.0 确立单飞分页，v0.6.0 补齐动态挂载隔离）

## 背景

实时行情推送、历史分页拉取通常在后台 goroutine 执行，而 NSGo 响应式信号与 Canvas 渲染运行在单一引擎线程。若在 `*Chart` 内部加锁不仅无法消除渲染帧与布局快照的不一致，还会引入锁竞争；同时，异步回调可能在宿主已经切换品种/周期之后才到达，造成旧品种数据污染新品种图表。此外，v0.6.0 在 `examples/workstation` 引入 `core.Dynamic` 分屏动态创建副图时，发现若直接在 `Dynamic` 回调里初始化并配置 `*Chart`，`Dynamic` 会意外追踪子图内部信号导致交互时反复重建子图。

## 决策

1. **单线程引擎契约**：`*Chart` 与 `*SyncGroup` 明确不提供并发调用安全，所有方法必须在同一 NSGo 引擎线程调用；后台 goroutine 必须经 `core.Scope.Post` 将更新投递回引擎线程。
2. **序列代次与单飞分页令牌**：
   - `SetSeries` 在校验通过后递增单调 `generation`；异步调用使用 `UpdateSeries(gen, bar)` / `PrependSeries(gen, bars)`，过期代次返回 `ErrSeries` 并被安全丢弃。
   - 自动/手动历史分页通过 `HistoryRequest.RequestID` 实现单飞防抖，`ApplyHistoryPage` / `FailHistory` 校验令牌有效性，切换序列或独立前插立即作废旧令牌。
3. **动态挂载必须用 `core.Untracked` 隔离**：凡在 `core.Dynamic(func(sc *core.Scope) core.Node)` 内创建并配置子 `*Chart`（`New`、`SetSeries`、`SetTooltipMode` 等），必须包裹在 `core.Untracked(sc, ...)` 中，同时依赖 `sc.Cleanup` 自动从 `SyncGroup` 解绑。

## 后果与权衡

- **收益**：热路径零锁开销；布局、绘制与命中始终读取同一帧一致快照；彻底消除品种切换竞态与动态分屏重建循环。
- **代价**：宿主必须在接入层显式使用 `Scope.Post`、保存 `generation` 与处理 `core.Untracked`（已写入 `docs/INTEGRATION.md` 与 `AGENTS.md`，并由 `boundary_test.go` 做 AST 门禁）。

## 代码落点

- `series.go`（`SetSeries`、`UpdateSeries`、`PrependSeries`）
- `history.go`（`HistoryRequest`、`ApplyHistoryPage`、`FailHistory`）
- `sync.go`（`Scope.Cleanup` 自动解绑）
- `examples/workstation/main.go`、`examples/external-host/main.go`
