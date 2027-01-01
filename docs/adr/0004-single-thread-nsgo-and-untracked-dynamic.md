# ADR-0004 引擎线程与异步回调

2026-12-22 · 沿用

## 背景

切换品种后，旧行情和历史页可能延迟到达。动态分屏还可能因订阅子图内部信号而反复重建。

## 决策

`Chart` 和 `SyncGroup` 的所有方法都在 NSGo 引擎线程调用。后台 I/O 通过 `core.Scope.Post` 回投结果。

- `SetSeries` 或 `SetData` 成功替换数据后递增代次。`UpdateSeries` 和 `PrependSeries` 拒绝零代次或过期代次，返回 `ErrSeries`。
- 历史分页一次只允许一个待处理请求。`ApplyHistoryPage` 和 `FailHistory` 校验 `RequestID`。成功替换数据、前插非空历史或重新设置处理函数会使旧请求失效。
- 在 `core.Dynamic` 中创建和配置子图时，用 `core.Untracked(sc, ...)` 隔离子图信号。作用域清理时解除同步组成员关系。

## 后果与权衡

宿主负责将发起请求时的代次或请求编号随结果带回。无效历史页保留待处理请求，宿主可以更正后重交，或调用 `FailHistory` 释放。

## 代码落点

[数据替换](../../chart.go) · [请求校验](../../history.go) · [动态挂载检查](../../boundary_test.go) · [接入示例](../INTEGRATION.md)
