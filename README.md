# KLineChart-nsgo

用 Go 和 [NSGo](https://github.com/nsgo-dev/nsgo) 实现的原生 K 线组件。参考 [KLineChart v10.1.1](https://github.com/klinecharts/KLineChart/tree/v10.1.1) 的数据、窗格、视窗和绘图架构；不嵌入 WebView，不依赖原版 JavaScript，也不是其 API 的直接替代。

## 已实现

- 实体蜡烛、空心蜡烛、OHLC 线、收盘折线与分时面积图（含可选惰性日内均价线 VWAP）。价格、成交量和指标窗格共用时间轴，纵轴独立并支持线性 / 对数 / 百分比坐标。
- MA5 / MA10 / MA20（支持显隐切换），红涨绿跌为默认配色，可通过 Theme 改为其他配色。
- 十字光标和三态 OHLCV 信息框（悬浮 / 固定顶栏 / 隐藏）、多图表联动控制器（`SyncGroup`，支持跨周期时间戳对齐与可选时间范围联动）、横向拖动、滚轮（可调灵敏度）与触摸捏合缩放、框选区间放大（按钮或 `Shift + 拖动`）、右轴手势缩放与双击复位、多窗格分割线拖拽改高度与折叠/最大化，以及返回最新行情。
- 成批设置历史、更新当前 K 线、追加新 K 线。停在最新位置时自动跟随，查看历史时保持视窗。
- 十种原生绘图：水平线、趋势线段、垂直线、矩形（半透明填充）、斐波那契回撤（色带填充）、射线、无限直线、水平射线、三点平行通道和文字标注，支持 OHLC 弱/强磁铁吸附、价格/时间区间测距尺、单图样式/锁定/显隐与 200 步画线撤销/重做（`Ctrl+Z` / `Ctrl+Y`），按数据坐标编辑并保存；支持 K 线事件标记层（买卖箭头、点/方标、文本与同柱自动堆叠）、成交量自定义着色/空心柱回调与空闲悬停高亮（画线轮廓/端点、窗格分割线）。
- Go 指标注册、参数化指标工厂与重新挂载，内置 13 个指标（MACD / EMA / BOLL / RSI / RSI-WILDER / KDJ / VOL-MA / SAR / OBV / CCI / WR / ATR / DMI），图上切换附图；纯 Go 零 CGO 离屏快照导出（`ExportImage` / `ExportPNG`）；独立 CSV 历史和实时管道输入。

## 运行示例

项目工具链锁定 Go 1.27.5、NSGo v0.7.0。示例内置模拟数据，不需要外部行情服务。

```sh
go run ./examples/basic
go run ./examples/workstation
go run ./examples/market-grid
go run ./examples/stresslab -bars 10000
go test ./...
```

| 示例 | 适用场景 |
| --- | --- |
| [basic](examples/basic) | 最小入门，单图、前插、更新和缩放 |
| [workstation](examples/workstation) | 单品种完整功能工作台及 CSV 接入 |
| [market-grid](examples/market-grid/README.md) | 四图多标的/多周期联动、合成行情订阅、过期响应、失败重试、动态挂载 |
| [stresslab](examples/stresslab/README.md) | 1千至10万根、密集指标/图层、120次可停止混合压力、PNG快照及无窗口基准 |

桌面窗口依赖宿主的 NSGo [平台运行要求](https://nsgo.dev/docs/)。测试使用 NSGo 的无窗口测试驱动，检查图表渲染命令和交互。

## 最小可运行示例

在独立 Go 宿主模块（不要放入本仓库根包）按[接入指南](docs/INTEGRATION.md)添加依赖后，将以下代码保存为 `main.go`，执行 `go run .`。图表使用内置模拟数据，窗口内可直接拖动、缩放和悬停：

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

时间戳为 Unix 毫秒，历史记录按时间严格升序排列，默认显示 UTC；可传入应用的交易所时区。背景行情回调经 `cx.Post` 切回 NSGo 引擎线程，再调用 `UpdateBar`。切换品种或周期时使用 `SetSeries`，宿主按序列版本号提交异步更新。宿主布局、历史分页、指标、画线、联动与导出见[高级接入](docs/INTEGRATION.md)。

## 四皮肤实机截图

Windows 11 x64 上由 `scripts/capture_workstation.ps1 -AllSkins -Scales 100,125,150` 采集（最终候选提交 `dd09c7a`，干净工作树，程序版本经 `go version -m` 核对；12 张 PNG 与此前 `c883715` 采集结果逐字节一致）。每套皮肤覆盖 100%（96 DPI，1206×799）、125%（120 DPI，1506×997）与 150%（144 DPI，1807×1196）三档。下表为 150% 画面，全部 12 张截图索引见 [docs/screenshots/metadata.json](docs/screenshots/metadata.json)。

| 暗夜（obsidian） | 纸墨（paper） |
| --- | --- |
| ![暗夜皮肤 150%](docs/screenshots/obsidian-150.png) | ![纸墨皮肤 150%](docs/screenshots/paper-150.png) |
| 复盘（studio） | 极客（terminal） |
| ![复盘皮肤 150%](docs/screenshots/studio-150.png) | ![极客皮肤 150%](docs/screenshots/terminal-150.png) |

## 架构

| KLineChart 的职责 | 此实现 |
| --- | --- |
| Chart 调度数据、视窗和输入 | `chart.go`、`view.go`：公开外观、NSGo 挂载与修订信号 |
| Store 持有行情及指标结果 | `internal/data`：分块 OHLCV 列存及 LOD；`internal/compute`：计算 DAG 和输出列存 |
| Pane 与坐标轴负责窗格、可见区和坐标转换 | `internal/scene`：多窗格、多轴模型、视窗、跨标的对齐与混合数据锚点 |
| Widget / Figure 负责交互和绘图 | `internal/interact`：正交 HSM、命中、覆盖层插件与撤销；`internal/render`：按 Scope 录制绘图命令；`internal/raster`：离屏光栅化和 PNG |

分层自上而下如下：

```text
宿主 NSGo 根节点（cx.Post 回投、布局、窗口）
        │ 指针 / 滚轮 / 键盘 / 手势事件
        ▼
根包 klinechart（公开 API、chart.go / view.go 装配与修订信号）
        │ 行情 / 计算 / 场景 / 交互
        ▼
model（公开纯值叶子包）
internal/data（分块行情 + LOD） · internal/compute（计算 DAG）
internal/scene（多轴、视窗、坐标） · internal/interact（HSM、覆盖层）
        │ FrameState 快照
        ▼
internal/render（Pipeline / Scope） · internal/gfx（Painter / Tape）
      十层画布（自底向上，六个可选层按需挂载）
      -plot · -tail · -pan · -chrome · -last-price · -drawings
      -measure · -interact · -tooltip-fixed · -cursor
        │                               │
        ▼                               ▼
NSGo 原生 Canvas                    internal/raster（离屏 PNG）
```

严格的单向依赖关系由 [boundary_test.go](boundary_test.go) 机械门禁校验；渲染分层红线与验证入口见 [AGENTS.md](AGENTS.md)。

KLineChart 的上游实现为 Apache-2.0；本项目借鉴架构与行为，使用独立的 Go 实现，保留本仓库的 MIT 许可证。不自动连接行情源、不复制上游 JavaScript API；已有能力和明确未移植项见[兼容矩阵](docs/COMPATIBILITY.md)。

## 功能交付与平台状态

核心功能以纯 Go 内核提供历史前插与连续位置锚定，现已交付多窗格、参数化指标、十种画线、多图联动、零 CGO 离屏导出及中文四皮肤桌面工作台。详见[兼容矩阵](docs/COMPATIBILITY.md)与[API 稳定性审计](docs/API-STABILITY.md)。

Windows 11 x64 是首个计划支持的平台。`v1.0.0` 候选（提交 `dd09c7a`）在 150% DPI、10 万根历史、250 根可见条件下通过 `-RequireOfficial` 正式六轮压测，详见[绘制性能复验](docs/PERFORMANCE.md)。

基础示例中的 **Older → Load history → Next live bar** 用来验证浏览历史时补数据、收实时数据不会把视窗拉走；**Latest** 恢复跟随。`PrependHistory` 只接受严格早于当前首根的有序数据，不负责向外部获取行情。使用 `VisibleRange` 查询数据索引时，请在图表布局后读取。

## 绘制策略

可见蜡烛与成交量按颜色批量交给原生 Canvas。浏览历史时，不在可见区的实时末根更新不会重绘图表。可见的同一根蜡烛在参与绘制的各窗格量程不变时，只重绘尾部窄画布及选中的提示；缩放、追加后跟随最新或数值范围变化时仍刷新完整视图。

鼠标拖动时，保留原生分辨率的平移条带，横向移动已绘制的数据与底部日期刻度，不重复栅格化整张图。条带内纵轴只在新极值需要显示时扩大；拖出条带或松手时按当前可见区重新调整。光标两条细线与提示框分开，停在同一根数据内只移动已绘图形。完整的采样方法、Linux 历史数据及 Windows 11 正式六轮端到端实测见[绘制性能复验](docs/PERFORMANCE.md)。

## 原生工作台

```sh
go run ./examples/workstation
go run ./examples/workstation -csv /path/to/bars.csv -symbol SAMPLE -interval 1d -drawings /path/to/annotations.json
```

工作台仅使用图表的公开 Go API，默认标题为 **`KLineChart-nsgo`**（Windows 下自动通过 `window_windows.go` 内嵌图标并更新窗口标题与任务栏图标，同时附带 `nsgo.yaml` 及 `assets/` 图标资源）。既可打开内置模拟数据，也可读取本地 CSV（表头 `timestamp,open,high,low,close,volume`，Unix 毫秒严格升序）；回放按 100 ms 调度，不因渲染变慢而堆积回调，无需账号、API Key 或联网。

- **四套可热切换皮肤**（顶部右上角分段槽或快捷键 `1`–`4` / `↻` 切换，保留视窗、画线与回放进度）：
  - `暗夜`（`-skin obsidian`，默认）：单行顶栏 + 左侧矢量图标画线栏 + 底部状态栏与彩色开高低收量读数
  - `纸墨`（`-skin paper`）：暖纸白浅色主题 + 底部居中双行悬浮工具坞
  - `复盘`（`-skin studio`）：左侧图标画线栏 + 右侧可折叠检视面板（行情与回放进度、主图形态与附图指标直选、画线颜色/虚线/锁定/显隐/删除快捷操作与 `清空`）
  - `极客`（`-skin terminal`）：高密度网格 + 双层快捷键命令栏
- **周期、视图、分屏与截图**：演示模式支持在 `15分` / `1时` / `4时` / `日线` / `周线` 间切换（加载外部 `-csv` 或 `-live-stdin` 时锁定真实周期）；支持 `左移`、`前插`、`新K`、`回放`/`暂停`、`最新`、`−`/`+` 缩放、`均线` / `均价` 开关、`框选` 放大、`全屏`/`还原`、`重置Y`，以及 `实体`/`空心`/`OHLC`/`折线`/`分时` 主图形态与 `线性`/`对数`/`百分` 坐标轴切换；复盘（`studio`）与极客（`terminal`）提供 `提示:悬浮/顶栏/隐藏`、演示模式 `分屏`（主图 55% + 1时副图 45%）与 `时间联动` 开关，以及一键 `截图`（支持 `-export-dir` 指定目录）。
- **多窗格与指标**：默认挂载 MACD 与宿主自定义 7 周期高低中轨（`MID7`）；可通过 **附图** 按钮或 `-indicator` 安装/切换 `RSI`、`RSI-WILDER`（按钮显示 `RSI-W`）、`KDJ`、`EMA`、`BOLL`、`OBV`、`CCI`、`WR`、`ATR`、`DMI`。`RSI` 保留旧滚动窗口口径，`RSI-WILDER` 为独立 Wilder 平滑版本；复盘（`studio`）检视面板与极客（`terminal`）命令栏还提供参数化均线预设（`5/10/20` / `5/20/60`）、`SAR` 叠加、`放量`（`VOL-MA` + 自定义量柱着色/空心）与 `信号`（神奇九转/突破标记）开关；关闭附图指标或左轴对比仅关闭对应数据系列；若目标窗格/轴仍被画线、草稿或可撤销历史引用（或无法排除引用），工作台保留其坐标空间，恢复指标/对比时复用；保存关闭状态再启动时，工作台仅恢复已知可选画线坐标空间并按完整文档校验，未知空间或坏文档仍整批拒绝。宿主显式调用 `RemovePane` / `RemoveAxis` 则按公开契约级联删除对应画线、标记及历史。
- **十种画线、测距尺与持久化**：左侧/命令栏提供 **水平线**、**趋势线**、**垂直线**、**矩形**、**斐波那契**、**射线**、**直线**、**水平射线**、**平行通道**、**文字标注** 以及 **测距尺**、**磁铁（关/弱/强）** 与 **撤销/重做**，悬停纯图标时底部状态栏显示中文提示；单击选中后可拖整线或端点，**保存** / **恢复** 读写数据锚点（指定 `-drawings` 可落盘跨重启还原）。
- **常用快捷键**：`H`/`T`/`V`/`R`/`F`/`A`/`L`/`E`/`C`/`N` 切换画线工具、`M` 测距尺、`G` 切换磁铁模式、`I` 循环信息框模式、`Ctrl+Z` / `Ctrl+Y`（或 `Ctrl+Shift+Z`）撤销/重做画线、`Space` 播放/暂停回放、`1`–`4` 切换皮肤、`+`/`-` 缩放、`Esc` 取消当前工具/测距/选择、`Del` 删除选中画线、`Home` 回到最新、方向键左右平移。

[高级接入](docs/INTEGRATION.md)解释 API、数据所有权、指标、画线、多图联动与快照导出；[API 稳定性审计](docs/API-STABILITY.md)列出公开 API 契约与 `v1.0.0` 冻结清单；[兼容矩阵](docs/COMPATIBILITY.md)列出交付范围和发布门槛；仓内独立模块 `examples/external-host` 用于验证外部宿主仅依赖公开包的完整集成回归。

### 工程协作与架构文档

日常开发与 AI 辅助协作请从唯一入口 [AGENTS.md](AGENTS.md) 开始，静态边界由 [boundary_test.go](boundary_test.go) 自动校验：

- [AGENTS.md](AGENTS.md)：核心红线、真相源索引与验证命令
- [boundary_test.go](boundary_test.go)：10 包依赖矩阵、公开 API 隔离、命名与目录门禁
- [架构决策记录（ADR 索引）](docs/adr/README.md)

### 外部历史 + 实时行情

将自有行情适配器输出的 CSV 行送入工作台。此模式先加载整个历史文件（不分段回放），然后按输入顺序提交真实更新；同一时间戳替换末根，新时间戳追加，旧时间戳、非法数值或无效 OHLC 会停止订阅并在窗口显示错误。关闭窗口取消等待，不创建无限回调队列。

```sh
go run ./examples/workstation -csv history.csv -live-stdin -symbol SAMPLE -interval 1d -style ohlc -indicator RSI < updates.csv
```

- 实时 CSV 可带同名的首行表头，后续每行一根，格式与历史相同；标准输入 EOF 后保留窗口。
- `-style` 取 `candle`、`hollow`、`ohlc`、`line`、`area`；`-indicator` 取 `RSI`、`RSI-WILDER`、`KDJ`、`EMA`、`BOLL`、`OBV`、`CCI`、`WR`、`ATR`、`DMI`；`-skin` 取 `obsidian`、`paper`、`studio`、`terminal`；`-export-dir` 可指定截图输出目录。

## Windows 实机压测

仓库提供独立的 `cmd/winbench`（仅在 Windows 下执行真实窗口测量，非 Windows 平台为占位入口，不影响 Linux CI）与一键脚本 `scripts/run_winbench.ps1`：

```powershell
# 快速自检（缩短场景，不能代替正式验收）
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1 -Quick

# 正式 6 轮：baseline / features 各 3 轮（10 万根历史 / 250 根真实可见 / 30 秒拖动+十字线 / 300 次 10 Hz 更新）
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1

# 严格验收：拒绝快速/单场景/非正式参数与脏工作树，并校验六条 official_fixture/pass_all 记录
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1 -RequireOfficial

# 严格判定夹具（缺轮、重复、非正式、指标失败）与真实检出工作树检查
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.tests.ps1
```

v1.0.0 候选（提交 `dd09c7a`，tree `af68ae2`，2026-12-23）正式六轮结果：

| 指标 | 预算 | 实测 |
| --- | --- | --- |
| 首帧 | ≤ 2000 ms | 34.09–53.93 ms |
| 拖动 + 十字线 P95 | ≤ 33.3 ms | 18.67–19.14 ms |
| 10 Hz 实时更新 P95 | ≤ 33.3 ms | 20.62–24.66 ms |
| 10 Hz 按时次数 | ≥ 95% | 299–300 / 300 |
| 回收后 Go 堆 | 记录值 | 15.66–21.98 MB |

六条记录 `official_fixture` 与 `pass_all` 均为真。完整采样与诊断见[绘制性能复验](docs/PERFORMANCE.md)。

四皮肤（暗夜、纸墨、复盘、极客）× 100% / 125% / 150% 的窗口截图可用 `scripts/capture_workstation.ps1 -AllSkins -Scales 100,125,150 -OutDir <目录>` 采集；脚本默认从干净工作树重建程序并核对模块版本，按窗口句柄截取物理像素，同时记录皮肤、窗口大小、DPI 倍率、程序 SHA-256 与提交，采集结束后恢复显示倍率。仓库内的 12 张截图与元数据位于 [docs/screenshots](docs/screenshots/metadata.json)。

默认输出 `winbench-report.md` 报告，历史实测结果见[绘制性能复验](docs/PERFORMANCE.md)。分发二进制时随包附带实际项目及依赖的许可证与 NOTICE；可用 `go version -m <binary>` 核对二进制的模块列表，并独立列出嵌入资源和原生运行依赖。

> 托管 CI 的 Windows 构建不代表实机交互或性能；完整验收口径见[兼容矩阵与发布门禁](docs/COMPATIBILITY.md)与[Go 宿主集成](docs/INTEGRATION.md)。
