# AGENTS.md — KLineChart-nsgo 工程协作入口

> **项目定位**：基于 Go `1.27.5` + [NSGo](https://github.com/nsgo-dev/nsgo) `v0.7.0` 的原生 K 线图表组件（零 WebView、零 CGO、对标 KLineChart `v10.1.1` 可观察行为，不移植 JS API）。当前基线：`v1.0.0` 。

## 1. 不可违背的红线

1. **依赖隔离**：`model` 仅允许标准库；`internal/gfx`、`internal/data`、`internal/compute`、`internal/scene`、`internal/interact` 严禁引入任何非标准库第三方依赖（仅可按矩阵依赖 `model` 及低层 `internal/*`，禁止 `nsgo`、`golang.org/x/image`）；`internal/raster` 仅允许 `internal/gfx` 与 `golang.org/x/image`；`examples/*` 与 `cmd/*` 严禁直接导入任何 `internal/*`（由 `boundary_test.go` 10 包 AST 门禁机械校验）。
2. **单线程引擎模型**：所有 `*Chart` 与 `*SyncGroup` 方法只能在 NSGo 引擎线程调用；后台行情/历史 I/O 必须经 `core.Scope.Post` 回投，且通过 `SetSeries` / `UpdateSeries` / `PrependSeries` 代次或 `HistoryRequest.RequestID` 防陈旧写入。
3. **动态挂载隔离**：在 `core.Dynamic(func(sc *core.Scope) core.Node)` 中创建/配置子 `*Chart` 时，必须用 `core.Untracked(sc, ...)` 包裹初始化，防止 `Dynamic` 订阅图表内部信号引发重绘循环。
4. **渲染分层与性能红线**：
   - 移动十字光标、悬停或跨图同步光标，**绝不能**触发底图 `klinechart-plot` 重录。
   - 稳态末根更新保持 `klinechart-tail` 尾区快路径；拖动复用 `PanSlab` 保留条带。
   - Windows 11 x64（150% DPI、60 Hz、1280×720、10 万根历史、250 根可见）：首帧 `≤ 2000 ms`，拖动+十字线 P95 `≤ 33.3 ms`，10 Hz 更新 P95 `≤ 33.3 ms`，回收后 Go 堆 `≤ 35 MB`。
5. **数据与持久化原子性**：所有批次写入先完整校验再原子发布，失败保持旧快照；覆盖层持久化仅存混合数据坐标 `Anchor{Timestamp, OffsetBars, Value}`，采用 `OverlayDocument`（`Version: 2`），遇旧版 `v1` 或畸形内容整批原子拒绝。
6. **防膨胀边界**：图表内核绝不内置联网行情、券商交易、复权计算、交易日历、周期合成或复杂配置弹窗 UI。

## 2. 按需加载规范模块（只读当前任务所需）

> 请勿一次性通读 `docs/` 全部历史文档。按修改范围按需加载对应模块：

| 当前任务场景 | 必读规范模块 | 关联参考 |
| --- | --- | --- |
| 新增/移动文件、调整目录、命名类型或测试 | [目录与命名契约](docs/rules/directory-and-naming.md) | — |
| 改动公开 API、错误 Sentinel、跨包依赖或持久化结构 | [接口类型与模块边界](docs/rules/interfaces-and-boundaries.md) | [API-STABILITY.md](docs/API-STABILITY.md) |
| 改动 `render*.go`、`crosshair.go`、`pan.go`、`legends.go` 等绘制与性能 | [渲染分层与性能红线](docs/rules/render-and-performance.md) | [PERFORMANCE.md](docs/PERFORMANCE.md) |
| 改动 `internal/data`/`compute`/`scene`/`interact`、指标、画线、标记、联动或离屏导出 | [数据与扩展开发规范](docs/rules/data-and-extensions.md) | [INTEGRATION.md](docs/INTEGRATION.md) |
| 编写测试、修改 `examples/workstation`、发版或实机压测 | [测试、宿主与发布门禁](docs/rules/testing-and-release.md) | [COMPATIBILITY.md](docs/COMPATIBILITY.md) |
| 评估重大架构变更、查阅历史设计权衡 | [架构决策记录 (ADR)](docs/adr/README.md) | [API-STABILITY.md](docs/API-STABILITY.md) |

## 3. 项目目录速查

```text
.
├── *.go                     # 根包 klinechart：薄外观 API、model 类型别名透出、直连分层信号、View() 装配、公开插件接口与适配器
├── model/                   # 纯标准库零依赖公开值叶子包（Bar/Range/Bounds/Anchor/Point/Rect/Segment、ID 与纯值枚举）
├── internal/
│   ├── gfx/                 # 纯 Go 绘图原语、PixelAlign、DirtyMask、Painter 与不可变 Tape
│   ├── data/                # Chunked SoA (4096) 与 3 层块内金字塔 + OHLCV LOD
│   ├── compute/             # 同步计算 DAG、13 内置指标 + MA + VWAP、2 层 OutputStore 金字塔
│   ├── scene/               # 统一 Pane/Axis/Series、双 Y 轴、FitAll 全景、跨标的对齐、混合锚点
│   ├── interact/            # 正交 HSM + Clock、统一 HitTest、OverlaySpec 注册表、CoW 不可变快照撤销栈、v2 JSON
│   ├── raster/              # 纯 Go 池化软件光栅器（x/image）与 PNG 导出
│   └── render/              # FrameState 懒快照、按 Scope 调度的单轨渲染管线、PanSlab 与薄 NSGoPainter 适配
├── cmd/winbench/            # Windows 11 实机端到端压测程序（非 Windows 为构建占位）
├── examples/
│   ├── basic/               # 最小可运行嵌入示例（含 FitAll 全景模式演示）
│   ├── workstation/         # 原生中文四皮肤桌面工作台（仅用公开 API）
│   └── external-host/       # 独立 Go Module 回归夹具（验证外部宿主集成与自定义插件）
├── scripts/                 # Windows 实机压测（run_winbench.ps1）、严格判定夹具与工作台截图
└── docs/
    ├── rules/               # 按需加载的工程规范模块（当前生效）
    ├── adr/                 # 架构决策记录（ADR-0001..0014）
    └── *.md                 # 稳定基线（API-STABILITY / COMPATIBILITY / INTEGRATION / PERFORMANCE）
```

## 4. 常用验证命令

```powershell
# 1. 格式检查（CI 强制）
gofmt -l .

# 2. 主模块测试、竞态检测与静态分析
go test ./...
go test -race ./...
go vet ./...

# 3. 独立外部宿主模块回归（CI 强制）
Push-Location examples/external-host; go test -race ./...; go vet ./...; Pop-Location

# 4. 静态检查（锁定 v2.16.0，Go 1.27.5 验证）
golangci-lint run ./...
Push-Location examples/external-host; golangci-lint run ./...; Pop-Location

# 5. Windows 实机压测（仅涉及渲染/交互/性能变更时）
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1 -Quick            # 快速自检
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1                   # 正式 6 轮（baseline/features 各 3 轮）
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1 -RequireOfficial  # 严格验收：拒绝快速/单场景/脏树并校验六条记录
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.tests.ps1             # 严格判定夹具与脏树检查
powershell -ExecutionPolicy Bypass -File .\scripts\capture_workstation.ps1 -AllSkins -Scales 100,125,150 -OutDir ..\klinechart-screenshots  # 四皮肤 × 三档 DPI 实机截图
```

## 5. 工作流约束

- **先读规范再改代码**：涉及公开 API 或数据/坐标语义变更时，须同步更新 `docs/API-STABILITY.md` 与对应 `docs/rules/` 或新增 ADR。
- **小步验证**：新增行为或修 Bug 必须附带确定性无窗口回归测试；不在未跑通实机压测的情况下修改性能结论或宣称支持新平台。
- **不提交本地产物**：`*.exe`、`bench_100k.csv`、`winbench-*.json`、`winbench-report.md`、`Microsoft/` 均已在 `.gitignore` 中忽略，禁止强行入库。
