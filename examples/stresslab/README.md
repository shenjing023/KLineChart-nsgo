# 复杂功能与性能实验室

```sh
go run ./examples/stresslab -bars 10000
go run ./examples/stresslab -bars 100000 -export-dir .
go test ./examples/stresslab
go test ./examples/stresslab -run '^$' -bench BenchmarkMixed100k -benchtime=120x -benchmem
```

支持 1,000–100,000 根确定性模拟历史 OHLCV（包含平盘、零成交量和价格范围突变）。只使用 KLineChart 公共 API，没有行情、账户或交易依赖。

- 主图 MA、BOLL、SAR、左侧百分比参考轴；成交量自定义着色、MACD、RSI Wilder、DMI 五窗格同时运行。
- 密集历史标记、同根 K 线事件堆叠、16 条覆盖物（锁定水平线、区间矩形、趋势线、斐波那契和 RSI 辅助线）、图例、最新价和固定 OHLCV。
- 单次或连续 **120 次尾部/追加** 测试：每 10 个事件增加一根并收敛前一根，同时间戳更新不增加 K 线。
- **120 次混合场景**：在连续实时更新中交替执行拖移等价的 PanBars、缩放、回最新与 FitAll，专门覆盖状态叠加；可以一键停止，没有额外积压的任务。
- 向左查看历史，前插 256 根（历史已到头时减少数量），继续实时更新时保持历史视窗；RSI 折叠、MACD 最大化、RSI 单独图例开关、亮暗主题。
- JSON v2 画线保存/清空/恢复（内存中演示，不覆盖文件）；异步 PNG：引擎线程调用 PreparePNG 录制不可变快照，后台编码写入唯一文件名（输出目录需已存在）。
- 参考轴展示固定的低频历史样本（间隔五根）；主序列回放不伪造参考标的的实时行情。

状态栏的 API P95 / max 是有界场景的公开 API 同步处理时间（混合模式含相应布局操作），**不含实际窗口呈现、刷新等待或 GPU 时间**；只能作为开发时相对比较。同参数和机器重复运行才能比较趋势。BenchmarkMixed100k 另外通过 NSGo 无窗口宿主执行事件并等待渲染命令稳定，报告 ns/op 与 allocs/op。它不是 Windows 官方 60Hz 验收，正式实机门槛见 [性能文档](../../docs/PERFORMANCE.md)。

[main.go](main.go) 是可复制的宿主实现；[main_test.go](main_test.go) 通过按钮覆盖历史前插、实时更新、暂停、画线 JSON、窗格模式及真实 PNG 文件产出。
