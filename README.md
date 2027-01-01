# KLineChart-nsgo

用 Go 和 [NSGo](https://github.com/nsgo-dev/nsgo) 实现的原生桌面 K 线组件。宿主提供 OHLCV 数据，图表负责绘制、缩放、指标计算、画线、多图联动和 PNG 导出。无需 WebView 或 CGO。

## 运行示例

在仓库根目录使用 Go 1.27.5 运行以下任一示例。主干依赖 NSGo v0.8.0，示例默认使用模拟行情。

| 目标 | 命令 | 代码与操作 |
| --- | --- | --- |
| 查看单图，前插历史和更新末根 | `go run ./examples/basic` | [基础示例](examples/basic/main.go) |
| 试用中文工作台、画线和 CSV | `go run ./examples/workstation` | [工作台使用说明](examples/workstation/README.md) |
| 联动四张图，切换标的和周期 | `go run ./examples/market-grid` | [多标的联动](examples/market-grid/README.md) |
| 检查密集指标、更新和导出 | `go run ./examples/stresslab -bars 10000` | [压力测试](examples/stresslab/README.md) |
| 在独立 Go 模块中接入 | `go -C examples/external-host run .` | [宿主示例](examples/external-host/main.go) |

在基础示例中依次点击 **Older**、**Load history** 和 **Next live bar**。前插历史和接收新行情时，视窗保留正在浏览的位置。点击 **Latest** 恢复跟随最新行情。

![复盘工作台，显示价格、成交量、MACD、十字光标与右侧控制面板](docs/screenshots/studio-125.png)

[查看四种皮肤](examples/workstation/README.md#工作台皮肤) · [桌面运行环境](https://nsgo.dev/docs/) · [功能与平台范围](docs/COMPATIBILITY.md)

## 最小可运行示例

在独立 Go 模块中按[接入指南](docs/INTEGRATION.md#选择依赖版本)添加依赖。将以下内容保存为 `main.go`，运行 `go run .`。

```go
package main

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

func main() { nsgo.Run(root, nsgo.WindowSize(960, 640)) }

func root(cx *core.Scope) core.Node {
	chart := klinechart.New(cx, klinechart.Options{Height: 520})
	bars := make([]klinechart.Bar, 120)
	start := time.Date(2026, time.January, 5, 0, 0, 0, 0, time.UTC).UnixMilli()
	const day = int64(24 * time.Hour / time.Millisecond)
	closePrice := 100.0
	for i := range bars {
		open := closePrice
		closePrice = open + math.Sin(float64(i)*0.37)*2.1
		bars[i] = klinechart.Bar{
			Timestamp: start + int64(i)*day,
			Open:      open,
			High:      max(open, closePrice) + 0.8,
			Low:       min(open, closePrice) - 0.8,
			Close:     closePrice,
			Volume:    120_000 + float64(i%7)*9_000,
		}
	}
	if err := chart.SetData(bars); err != nil {
		return core.Text{Content: err.Error()}
	}
	return chart.View()
}
```

`Timestamp` 使用 Unix 毫秒，批量数据按时间严格升序排列。后台行情通过 `cx.Post` 回到引擎线程。允许切换品种或周期时，用 `SetSeries` 返回的代次提交更新，防止旧行情写入新图。

## 开发文档

| 问题 | 入口 |
| --- | --- |
| 如何分页、接入实时行情、保存画线或异步导出？ | [宿主接入指南](docs/INTEGRATION.md) |
| 有哪些公开方法、错误和数量限制？ | [Go API 与兼容性约定](docs/API-STABILITY.md) |
| 哪些功能由宿主提供，发布前如何验收？ | [兼容性与发布检查](docs/COMPATIBILITY.md) |
| 如何复现 Windows 实机结果、排查丢帧？ | [性能与诊断](docs/PERFORMANCE.md) |
| 模块如何划分，改动后运行哪些检查？ | [架构决策](docs/adr/README.md) · [工程约束](AGENTS.md) · [边界测试](boundary_test.go) |

本项目采用 [MIT 许可证](LICENSE)。设计参考 [KLineChart v10.1.1](https://github.com/klinecharts/KLineChart/tree/v10.1.1) 的可观察行为，宿主使用独立的 Go API。
