# KLineChart-nsgo

用 Go 和 [NSGo](https://github.com/nsgo-dev/nsgo) 实现的原生 K 线组件。参考 [KLineChart v10.1.1](https://github.com/klinecharts/KLineChart/tree/v10.1.1) 的数据、窗格、视窗和绘图架构；不嵌入 WebView，不依赖原版 JavaScript，也不是其 API 的直接替代。

## 已实现

- OHLC 蜡烛、价格和时间轴，以及共享时间轴但独立缩放的成交量窗格。
- MA5 / MA10 / MA20，红涨绿跌为默认配色，可通过 Theme 改为其他配色。
- 十字光标和 OHLCV 提示、横向拖动、滚轮与触摸捏合缩放，以及返回最新行情。
- 成批设置历史、更新当前 K 线、追加新 K 线。停在最新位置时自动跟随，查看历史时保持视窗。

## 运行示例

需要 Go 1.27.5 或更新版本。示例内置模拟数据，不需要外部行情服务。

    go run ./examples/basic
    go test ./...

桌面窗口依赖宿主的 NSGo [平台运行要求](https://nsgo.dev/docs/)。测试使用 NSGo 的无窗口测试驱动，检查图表渲染命令和交互。

## 集成

在应用的 NSGo 根函数中创建图表并把 chart.View() 放进布局：

    import klinechart "github.com/shenjing023/KLineChart-nsgo"

    chart := klinechart.New(cx, klinechart.Options{Height: 420})
    if err := chart.SetData([]klinechart.Bar{
        {Timestamp: 1796601600000, Open: 104.5, High: 106.2, Low: 103.9, Close: 105.7, Volume: 126000},
    }); err != nil {
        // 交给宿主处理错误。
    }
    node := chart.View()

时间戳为 Unix 毫秒。历史记录按时间严格升序排列，默认显示 UTC；可传入应用的交易所时区。背景行情回调经 cx.Post 切回 NSGo 引擎线程，再调用 UpdateBar。切换品种或周期时传入新的 SetData 数据。

## 架构

| KLineChart 的职责 | 此实现 |
| --- | --- |
| Chart 调度数据、视窗和输入 | chart.go，创建 NSGo 组件并接收手势 |
| Store 持有行情及指标结果 | store.go，校验 OHLCV、维护当前 bar、计算均线 |
| Pane 与坐标轴负责窗格、可见区和坐标转换 | viewport.go，划分价格区、成交量区，映射索引和价格 |
| View / Widget / Figure 负责绘图 | render.go，底图和光标分层，记录为 NSGo Canvas 命令 |

KLineChart 的上游实现为 Apache-2.0；本项目借鉴架构与行为，使用独立的 Go 实现，保留本仓库的 MIT 许可证。首版暂不实现数据加载协议、历史分页、自定义指标/画线注册、更多窗格和原版 API 的完整兼容。
