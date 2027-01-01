# 复杂图表压力测试

在仓库根目录运行 `go run ./examples/stresslab -bars 100000 -export-dir .`。`-bars` 可取 1,000 至 100,000，默认 10,000。模拟数据包含平盘、零成交量和价格突变。

[示例](main.go)同时显示价格、成交量、MACD、RSI Wilder 和 DMI 五个窗格。左轴参考序列每五根取一个样本，按 `AlignFloor` 对齐。主图叠加均线、BOLL、SAR、事件标记和画线。

| 操作 | 观察内容 |
| --- | --- |
| **120 次尾部/追加** | 每十次事件中，前九次替换末根，第十次确定末根数据并追加一根 |
| **120 次混合场景** | 更新行情时交替平移、缩放、回到最新和切换全景，可随时停止 |
| **向左 100 根**，再点 **前插 256 根** | 历史不足时只加载剩余数据，接收新行情时保留历史位置 |
| 保存、清空、恢复画线 | 在内存中用版本 2 的 JSON 验证恢复，保留锁定状态与窗格归属 |
| **异步导出 PNG** | 引擎线程调用 `PreparePNG`，后台编码并写入指定的已有目录 |

状态栏的 P95 和最大值只计入同步 API 调用。下列[无窗口基准](main_test.go)还会等待绘制命令稳定。屏幕延迟由 [Windows 实机验收](../../docs/PERFORMANCE.md)测量。

```sh
go test ./examples/stresslab
go test ./examples/stresslab -run '^$' -bench BenchmarkMixed100k -benchtime=120x -benchmem
```
