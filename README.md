# KLineChart-nsgo

用 Go 和 [NSGo](https://github.com/nsgo-dev/nsgo) 实现的原生 K 线组件。参考 [KLineChart v10.1.1](https://github.com/klinecharts/KLineChart/tree/v10.1.1) 的数据、窗格、视窗和绘图架构；不嵌入 WebView，不依赖原版 JavaScript，也不是其 API 的直接替代。

## 已实现

- 实体蜡烛、空心蜡烛、OHLC 线和收盘折线。价格、成交量和指标窗格共用时间轴，纵轴独立。
- MA5 / MA10 / MA20，红涨绿跌为默认配色，可通过 Theme 改为其他配色。
- 十字光标和 OHLCV 提示、横向拖动、滚轮与触摸捏合缩放，以及返回最新行情。
- 成批设置历史、更新当前 K 线、追加新 K 线。停在最新位置时自动跟随，查看历史时保持视窗。

- 七种原生绘图：水平线、趋势线段、垂直线、矩形、射线、无限直线和斐波那契回撤线。按数据坐标编辑并保存。
- Go 指标注册、MACD/EMA/BOLL/RSI/RSI-WILDER/KDJ，图上切换附图；独立 CSV 历史和实时管道输入。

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

时间戳为 Unix 毫秒。历史记录按时间严格升序排列，默认显示 UTC；可传入应用的交易所时区。背景行情回调经 cx.Post 切回 NSGo 引擎线程，再调用 UpdateBar。切换品种或周期时使用 SetSeries，宿主按序列版本号提交异步更新。

## 架构

| KLineChart 的职责 | 此实现 |
| --- | --- |
| Chart 调度数据、视窗和输入 | chart.go，创建 NSGo 组件并接收手势 |
| Store 持有行情及指标结果 | internal/chartcore/store.go、indicator.go，校验 OHLCV、维护行情和指标缓存 |
| Pane 与坐标轴负责窗格、可见区和坐标转换 | internal/chartcore/viewport.go、geometry.go，管理稳定窗格和共享时间坐标 |
| View / Widget / Figure 负责绘图 | render*.go，底图、实时尾区、绘图和光标分层，记录为 NSGo Canvas 命令 |

KLineChart 的上游实现为 Apache-2.0；本项目借鉴架构与行为，使用独立的 Go 实现，保留本仓库的 MIT 许可证。不自动连接行情源、不复制上游 JavaScript API；已有能力和明确未移植项见下文兼容矩阵。

## 功能交付与平台状态

首版核心功能以纯 Go 内核提供历史前插与连续位置锚定。本候选包同时加入路线图后续的多窗格、指标和画线行为。详见[项目规范](docs/PROJECT-SPEC.md)和[路线图](docs/ROADMAP.md)。Windows 是首个计划支持的平台；在通过实机、DPI 和端到端性能门槛之前不视为已发布。

示例中的 **Older → Load history → Next live bar** 用来验证浏览历史时补数据、收实时数据不会把视窗拉走；**Latest** 恢复跟随。PrependHistory 只接受严格早于当前首根的有序数据，不负责向外部获取行情。使用 VisibleRange 查询数据索引时，请在图表布局后读取。

## 绘制策略

可见蜡烛与成交量按颜色批量交给原生 Canvas。浏览历史时，不在可见区的实时末根更新不会重绘图表。可见的同一根蜡烛在参与绘制的各窗格量程不变时，只重绘尾部窄画布及选中的提示；缩放、追加后跟随最新或数值范围变化时仍刷新完整视图。

完整的采样方法、前后数据和待验收的平台门槛见[绘制性能复验](docs/PERFORMANCE.md)。

鼠标拖动时，保留原生分辨率的平移条带，横向移动已绘制的数据与底部日期刻度，不重复栅格化整张图。条带内纵轴只在新极值需要显示时扩大；拖出条带或松手时按当前可见区重新调整。光标两条细线与提示框分开，停在同一根数据内只移动已绘图形。这个策略不降低 DPI 或更改行情与画线锚点。最新同机数据见交付包的性能验收报告。

## 原生工作台

```sh
go run ./examples/workstation
go run ./examples/workstation -csv /path/to/bars.csv -symbol SAMPLE -interval 1d -drawings /path/to/annotations.json
```

工作台只用图表的公开 Go API，既可打开内置模拟数据，也可读取本地 CSV。
表头为 `timestamp,open,high,low,close,volume`；时间戳用 Unix 毫秒，严格升序。
回放按 100 ms 调度，不因渲染变慢而堆积回调。无需账号、API Key 或联网。

- 价量与多指标窗格共享时间轴，纵轴各自缩放。工作台同时示范 MACD 和宿主自定义指标；还可安装 EMA、BOLL、RSI、RSI-WILDER 和 KDJ。
- **Horizontal** 点一次创建水平线；**Trend line** 在同一窗格点两次创建趋势线。单击选中，拖整线或趋势线端点；用 **Delete** 删除、**Escape** 取消。
- **Save drawings** 保存数据锚点；指定 `-drawings` 可退出后重开还原。未指定时仅保存到当前程序内存。指定 CSV 时建议用 `-symbol` 明确标识，可在后续追加或前插数据而不丢画线。
- **Theme** 切换深浅配色，不重置视窗。

[高级接入](docs/INTEGRATION.md)解释 API、数据所有权、指标与画线；
[兼容矩阵](docs/COMPATIBILITY.md)列出交付范围和未完成的发布门槛。Windows
可构建，但不把交叉编译视作 Windows 11 的原生验收。


### 外部历史 + 实时行情

将自有行情适配器输出的 CSV 行送入工作台。此模式先加载整个历史文件（不分段回放），然后按输入顺序提交真实更新；同一时间戳替换末根，新时间戳追加，旧时间戳、非法数值或无效 OHLC 会停止订阅并在窗口显示错误。关闭窗口取消等待，不创建无限回调队列。

```sh
go run ./examples/workstation -csv history.csv -live-stdin -symbol SAMPLE -interval 1d -style ohlc -indicator RSI < updates.csv
```

- 实时 CSV 可带同名的首行表头，后续每行一根，格式与历史相同；标准输入 EOF 后保留窗口。
- `-style` 取 `candle`、`hollow`、`ohlc`、`line`；亦可点底部 **Price style** 切换。
- `-indicator` 可选 RSI / RSI-WILDER / KDJ / EMA / BOLL；**Indicator** 可切换额外窗格，绘图所在窗格不会被强制删除。RSI 保持原窗口口径；RSI-WILDER 为独立的 Wilder 平滑版本。
- 底部绘图工具栏还有 **Fibonacci / Rectangle / Vertical / Ray / Straight**。窗口较矮时向下滚动。百分比刻度标的是两锚点价格之间的线性分位，不是买卖建议。
