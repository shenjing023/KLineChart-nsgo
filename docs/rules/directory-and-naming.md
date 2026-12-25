# 目录与命名契约

> 适用场景：新增/拆分文件、调整目录结构、定义导出符号或编写测试文件时加载。

## 1. 目录职责契约（固定落点）

| 目录 | 包名 | 允许职责 | 严格禁止 |
| --- | --- | --- | --- |
| `/`（仓库根） | `klinechart` | 公开 Go API、NSGo 组件装配（`View()`）、手势调度、Canvas 分层绘制、内置指标工厂、画线/标记/联动/离屏导出 | 直接塞入行情网络请求、复权/日历逻辑、桌面工作台 UI |
| `model/` | `model` | 公开纯值叶子包：OHLCV、坐标、锚点、ID、枚举 | 仅标准库，不依赖根包及内部包 |
| `internal/gfx/` | `gfx` | 绘图原语、像素对齐、Painter、Tape | 不引入平台绘制依赖 |
| `internal/data/` | `data` | OHLCV 校验、分块列存、聚合及 LOD | 不引入第三方及场景或绘制包 |
| `internal/compute/` | `compute` | 计算 DAG、指标工厂、输出列存 | 不引入第三方及平台绘制 |
| `internal/scene/` | `scene` | 多窗格、多轴、视窗、投影、跨标的对齐、混合坐标锚点 | 不引入第三方及渲染、交互 |
| `internal/interact/` | `interact` | HSM、命中、覆盖层插件、持久化与撤销 | 不引入第三方及渲染包 |
| `internal/raster/` | `raster` | 软件光栅、字体、PNG | 不依赖 NSGo |
| `internal/render/` | `render` | FrameState、Pipeline、保留拖动条带、薄 NSGo 适配 | 不读网络/文件，不调用宿主应用 |
| `cmd/winbench/` | `main` | Windows 11 实机端到端压测程序（`*_windows.go` + `*_other.go` 跨平台构建占位） | 导入任何 `internal/*`；破坏 Linux `go test ./...` |
| `examples/basic/` | `main` | 最小可运行嵌入示例，验证历史前插与实时更新 | 膨胀为复杂工作台；导入 `internal/` |
| `examples/workstation/` | `main` | 原生中文四皮肤桌面工作台，演示全部公开 API 能力 | 导入任何 `internal/*`；反向修改内核行为 |
| `examples/external-host/` | `main`（独立 `go.mod`） | 模拟外部仓库仅依赖公开包 `klinechart` 的集成回归夹具 | 使用 `internal/` 或绕过公开 API |
| `scripts/` | — | 本地可复现验收脚本（如 `run_winbench.ps1`） | 写入硬编码本机绝对路径或提交运行产物 |
| `docs/rules/` | — | 当前生效的按需加载工程规范模块（短小、单责） | 堆砌历史开发日志 |
| `docs/adr/` | — | 架构决策记录（`NNNN-kebab-case.md` + `README.md`） | 用 ADR 替代日常 API 手册 |
| `docs/`（顶层） | — | 仅保留 4 份长期有效基线：`API-STABILITY.md`、`COMPATIBILITY.md`、`INTEGRATION.md`、`PERFORMANCE.md` | 在顶层平铺新的过程性实施日志、旧路线图或零散规范 |
| `docs/plans/` | — | 当前可执行的实施与验收方案 | 将已经结束的过程报告冒充当前规则 |
| `docs/archive/` | — | 保留历史实施计划、原始和独立复核报告及验证记录 | 将历史候选结论冒充当前正式验收 |
| `docs/screenshots/` | — | README 引用的四皮肤 × 100%/125%/150% 实机截图与 `metadata.json` 采集索引 | 存放非截图运行产物或手工修改截图 |

## 2. 源码文件命名契约

### 2.1 根包 `klinechart`（按职责前缀归类）
根包保持薄外观，为防止继续无序膨胀，新增或拆分文件须遵守以下命名分组：
- **核心编排**：`chart.go`（`Chart` 结构体、`New`、核心失效调度）与 `view.go`（NSGo 装配和交互回调）。避免继续向 `chart.go` 堆叠单域逻辑。
- **单域状态与公开 API**：`<domain>.go`，采用全小写蛇形命名，例如现有 `history.go`、`panes_api.go`、`indicators_api.go`、`compute_api.go`、`overlays_api.go`、`sync.go`、`export.go`；公开值类型别名位于 `types.go`，统一错误位于 `errors.go`。
- **纯渲染层文件**：位于 `internal/render`（`passes.go`、`ui_passes.go`、`state.go` 等），绘图原语在 `internal/gfx`，光栅导出在 `internal/raster`。
- **内置扩展集合**：`internal/compute/builtins.go`、`internal/compute/builtins_extra.go` 与 `internal/interact/builtins.go`（超过 ~400 行时按指标族拆分，不再无限制追加）。
- **单文件行数警戒线**：核心 `.go` 文件超过 **700 行** 时，新增子功能应优先拆出独立 `<domain>_<subfeature>.go` 文件，按实际职责落入对应内部包。

### 2.2 平台相关文件
- 必须使用标准 Go 构建后缀：`*_windows.go` 与 `*_other.go`（对应 `//go:build !windows`），确保 Linux CI 下 `go test ./...` 与 `go vet ./...` 零阻塞。

### 2.3 测试文件命名契约（已纳入 `boundary_test.go` 门禁）
- **单元测试**：`{domain}_test.go`（按域对应，如 `sync_test.go`、`export_test.go`、`internal/interact/interact_test.go`）。
- **基准测试**：`{domain}_benchmark_test.go`（如 `render_benchmark_test.go`、`diagnostics_benchmark_test.go`）。
- **跨模块回归测试**：归入对应域的 `{domain}_regression_test.go`（如 `render_regression_test.go`、`historical_regression_test.go`）。
- **严格禁止**：禁止使用版本号前缀（`v\d+_.*_test.go`）或临时补丁后缀（`*_followup_test.go`）命名测试文件，由 `TestArchitectureBoundaries/TestFileNamingContract` 自动拦截。

## 3. Go 符号命名契约

| 符号类别 | 规范 | 现有正例 |
| --- | --- | --- |
| 配置读写 | Getter 不带 `Get` 前缀，Setter 用 `Set<Name>` | `RightOffsetBars()` / `SetRightOffsetBars(float64)`、`TooltipMode()` / `SetTooltipMode(TooltipMode) error` |
| 布尔开关 | `<Feature>Visible()` / `Set<Feature>Visible(bool)` 或 `<Feature>Active()` | `LastPriceLineVisible()`、`PaneLegendsVisible()`、`CursorAxisBadgesVisible()` |
| 交互工具模式 | 统一 `SetTool(mode, kind)` 与只读低频查询 | `SetTool(ToolDrawing, OverlayTrendLine)` / `SetTool(ToolIdle, "")`、`ActiveTool`、`ActiveDrawingKind`、`CancelMeasure` |
| 枚举类型与常量 | `type <Domain> string` + 统一前缀常量 + `Valid() bool` | `PriceCandles`/`PriceArea`、`ScaleLinear`/`ScaleLog`、`TooltipFloating`/`TooltipFixed`/`TooltipNone` |
| 参数化工厂 | `New<Indicator>(params...) (ComputeNodeSpec, error)` | `NewMA`、`NewMACD`、`NewRSIWilder`、`NewBOLL` |
| 错误 Sentinel | `var Err<Domain> = errors.New(...)`，外部统一用 `errors.Is` 判断 | `ErrInvalidBar`、`ErrSeries`、`ErrPane`、`ErrSync`、`ErrExport` |
| Canvas TestID | `<chartID>-<layer>`，使用小写短横线 | `klinechart-plot`、`klinechart-tail`、`klinechart-pan`、`klinechart-drawings`、`klinechart-tooltip-fixed` |

## 4. Workstation 宿主文件职责边界
`examples/workstation/` 已按职责拆分为同包（`package main`）文件，后续扩展禁止重新堆回 `main.go`：
- `main.go`：CLI 参数、入口与 `workstationApp` 状态装配
- `demo_data.go`：模拟行情、周期/指标/工具常量与中文标签映射
- `actions.go`：行情回放、周期/指标/形态/坐标轴、画线、分屏与 PNG 导出动作
- `toolbar.go`：工具栏按钮组与状态栏读数组件
- `layout.go`：四套皮肤布局、检视面板、分屏 `core.Untracked` 挂载、主图容器焦点与快捷键作用域
- `skins.go` / `chrome.go` / `csv.go` / `drawings.go` / `live.go` / `window_*.go`：皮肤配色、自绘控件、CSV/画线/实时流与平台窗口封装

## 5. 本地临时产物边界
- 根目录下的 `*.exe`、`bench_100k.csv`、`winbench-*.json`、`winbench-report.md`、`*.pprof`、`.kline-drawings-*.tmp`、`Microsoft/` 均为本地运行产物，已列入 `.gitignore`，严禁使用 `git add -f` 提交。
