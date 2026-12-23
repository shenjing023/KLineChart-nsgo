# 目录与命名契约

> 适用场景：新增/拆分文件、调整目录结构、定义导出符号或编写测试文件时加载。

## 1. 目录职责契约（固定落点）

| 目录 | 包名 | 允许职责 | 严格禁止 |
| --- | --- | --- | --- |
| `/`（仓库根） | `klinechart` | 公开 Go API、NSGo 组件装配（`View()`）、手势调度、Canvas 分层绘制、内置指标工厂、画线/标记/联动/离屏导出 | 直接塞入行情网络请求、复权/日历逻辑、桌面工作台 UI |
| `internal/chartcore/` | `chartcore` | 纯 Go 数值与几何内核：OHLCV 校验与存储、连续视窗与投影、多窗格布局与价格比例尺、刻度生成、指标缓存引擎 | 导入任何非 Go 标准库包（严禁 `nsgo`、`x/image`） |
| `cmd/winbench/` | `main` | Windows 11 实机端到端压测程序（`*_windows.go` + `*_other.go` 跨平台构建占位） | 导入 `internal/chartcore`；破坏 Linux `go test ./...` |
| `examples/basic/` | `main` | 最小可运行嵌入示例，验证历史前插与实时更新 | 膨胀为复杂工作台；导入 `internal/` |
| `examples/workstation/` | `main` | 原生中文四皮肤桌面工作台，演示全部公开 API 能力 | 导入 `internal/chartcore`；反向修改内核行为 |
| `examples/external-host/` | `main`（独立 `go.mod`） | 模拟外部仓库仅依赖公开包 `klinechart` 的集成回归夹具 | 使用 `internal/` 或绕过公开 API |
| `scripts/` | — | 本地可复现验收脚本（如 `run_winbench.ps1`） | 写入硬编码本机绝对路径或提交运行产物 |
| `docs/rules/` | — | 当前生效的按需加载工程规范模块（短小、单责） | 堆砌历史开发日志 |
| `docs/adr/` | — | 架构决策记录（`NNNN-kebab-case.md` + `README.md`） | 用 ADR 替代日常 API 手册 |
| `docs/`（顶层） | — | 仅保留 4 份长期有效基线：`API-STABILITY.md`、`COMPATIBILITY.md`、`INTEGRATION.md`、`PERFORMANCE.md` | 在顶层平铺新的过程性实施日志、旧路线图或零散规范 |
| `docs/screenshots/` | — | README 引用的四皮肤 × 100%/125%/150% 实机截图与 `metadata.json` 采集索引 | 存放非截图运行产物或手工修改截图 |

## 2. 源码文件命名契约

### 2.1 根包 `klinechart`（按职责前缀归类）
根包当前已有 26 个非测试 `.go` 文件，为防止继续无序膨胀，新增或拆分文件须遵守以下命名分组：
- **核心编排**：`chart.go`（`Chart` 结构体、`New`、`View`、核心失效调度）。避免继续向 `chart.go` 堆叠单域逻辑（当前 712 行，已达上限警戒线）。
- **单域状态与公开 API**：`<domain>.go`，采用全小写蛇形命名，例如 `series.go`、`history.go`、`panes.go`、`scale.go`、`style.go`、`indicator.go`、`volume.go`、`vwap.go`、`markers.go`、`overlays.go`、`drawing_history.go`、`magnet.go`、`measure.go`、`box_zoom.go`、`crosshair.go`、`sync.go`、`export.go`。
- **纯渲染层文件**：`render_<domain>.go`（主底图在 `render.go`，扩展层用 `render_indicators.go`、`render_markers.go`、`render_overlays.go`；独立光栅器用 `export_raster.go`）。
- **内置扩展集合**：`builtins.go`、`builtins_extra.go`（超过 ~400 行时按指标族拆分，不再无限制追加）。
- **单文件行数警戒线**：核心 `.go` 文件超过 **700 行** 时，新增子功能应优先拆出独立 `<domain>_<subfeature>.go` 文件（如 `drawing_history.go`、`export_raster.go`）。

### 2.2 平台相关文件
- 必须使用标准 Go 构建后缀：`*_windows.go` 与 `*_other.go`（对应 `//go:build !windows`），确保 Linux CI 下 `go test ./...` 与 `go vet ./...` 零阻塞。

### 2.3 测试文件命名契约（已纳入 `boundary_test.go` 门禁）
- **单元测试**：`{domain}_test.go`（与 `{domain}.go` 同名对应，如 `sync_test.go`、`export_test.go`、`overlays_test.go`）。
- **基准测试**：`{domain}_benchmark_test.go`（如 `render_benchmark_test.go`、`prepend_benchmark_test.go`）。
- **跨模块回归测试**：归入对应域的 `{domain}_regression_test.go`（如 `render_regression_test.go`、`prepend_regression_test.go`）。
- **严格禁止**：禁止使用版本号前缀（`v\d+_.*_test.go`）或临时补丁后缀（`*_followup_test.go`）命名测试文件，由 `TestArchitectureBoundaries/TestFileNamingContract` 自动拦截。

## 3. Go 符号命名契约

| 符号类别 | 规范 | 现有正例 |
| --- | --- | --- |
| 配置读写 | Getter 不带 `Get` 前缀，Setter 用 `Set<Name>` | `RightOffsetBars()` / `SetRightOffsetBars(float64)`、`TooltipMode()` / `SetTooltipMode(TooltipMode) error` |
| 布尔开关 | `<Feature>Visible()` / `Set<Feature>Visible(bool)` 或 `<Feature>Active()` | `LastPriceLineVisible()`、`BoxZoomActive()`、`MeasureActive()` |
| 交互工具模式 | `Begin<Tool>()` / `Cancel<Tool>() bool` | `BeginDrawing` / `CancelDrawing`、`BeginBoxZoom` / `CancelBoxZoom`、`BeginMeasure` / `CancelMeasure` |
| 枚举类型与常量 | `type <Domain> string` + 统一前缀常量 + `Valid() bool` | `PriceCandles`/`PriceArea`、`ScaleLinear`/`ScaleLog`、`TooltipFloating`/`TooltipFixed`/`TooltipHidden` |
| 参数化工厂 | `New<Indicator>(params...) (IndicatorDefinition, error)` | `NewMA`、`NewMACD`、`NewRSIWilder`、`NewBOLL` |
| 错误 Sentinel | `var Err<Domain> = errors.New(...)`，外部统一用 `errors.Is` 判断 | `ErrInvalidBar`、`ErrSeries`、`ErrPane`、`ErrSync`、`ErrExport` |
| Canvas TestID | `<chartID>-<layer>`，使用小写短横线 | `klinechart-plot`、`klinechart-tail`、`klinechart-pan`、`klinechart-drawings`、`klinechart-tooltip-fixed` |

## 4. Workstation 宿主文件职责边界
`examples/workstation/` 已按职责拆分为同包（`package main`）文件，后续扩展禁止重新堆回 `main.go`：
- `main.go`：CLI 参数、入口与 `workstationApp` 状态装配
- `demo_data.go`：模拟行情、周期/指标/工具常量与中文标签映射
- `actions.go`：行情回放、周期/指标/形态/坐标轴、画线、分屏与 PNG 导出动作
- `toolbar.go`：工具栏按钮组与状态栏读数组件
- `layout.go`：四套皮肤布局、检视面板、分屏 `core.Untracked` 挂载与全局快捷键分发
- `skins.go` / `chrome.go` / `csv.go` / `drawings.go` / `live.go` / `window_*.go`：皮肤配色、自绘控件、CSV/画线/实时流与平台窗口封装

## 5. 本地临时产物边界
- 根目录下的 `*.exe`、`bench_100k.csv`、`winbench-*.json`、`winbench-report.md`、`*.pprof`、`.kline-drawings-*.tmp`、`Microsoft/` 均为本地运行产物，已列入 `.gitignore`，严禁使用 `git add -f` 提交。
