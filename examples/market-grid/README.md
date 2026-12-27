# 多标的联动行情台

```sh
go run ./examples/market-grid
go test ./examples/market-grid
go test ./examples/market-grid -run '^$' -bench BenchmarkLinkedHover -benchtime=100x -benchmem
```

这是四个独立 Chart 嵌入同一个 NSGo 宿主的示例。行情均为确定性合成数据，没有外部行情或交易接口。每个标的从 15m OHLCV 聚合 1h、1d，含午休、周末和缺失交易日；共享回放时钟，不把未来 15m 数据用于正在形成的高周期 K 线。

- 单图独立切标的、切周期、前插历史、向左浏览、回最新。
- 十字线和水平时间范围分别控制；跨周期联动按时间戳，不按数组下标。
- 收起和重新打开后两图会销毁/重建对应作用域、自动从 SyncGroup 解绑/加入；宿主保留标的与周期选择。
- 点击 **请求历史** 后立即切标的/周期，300ms 后旧响应必须被拒绝。重复点请求历史只允许一页在途；**历史失败** 后可以重试。
- 切换标的/周期时模拟迟到旧订阅 tick，使用 SetSeries 的 generation 拒绝串台；状态栏记录拒绝次数。
- 播放每 160ms 推进一个有效 15m 时点，粗周期末根逐步更新，遇交易时段缺口跳过；暂停停止定时器。仅保留一个下一次调度，避免积压。

## 宿主代码入口

[main.go](main.go)：`newDashboard` 布局和 Group、`mount` 动态生命周期、`fixture` 聚合、`load` 系列版本、`request` 延迟历史响应、`step` 有界回放。模拟 I/O 用 Scope.AfterFunc 保证确定性，实际接入异步 I/O 时后台读取、Scope.Post 回引擎线程提交。测试通过 NSGo 无窗口入口触发按钮、悬停、定时器和动态挂载，而不是直接调用内核私有函数。

BenchmarkLinkedHover 计入无窗口联动及 Canvas 录制，非真实窗口端到端帧时。
