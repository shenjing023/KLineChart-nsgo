# AGENTS.md — KLineChart-nsgo 工程约束

> Go `1.27.5` + NSGo `v0.7.0` 原生 K 线图表组件（零 WebView、零 CGO、对标 KLineChart `v10.1.1` 可观察行为，不移植 JS API）。

## 1. 不可违背的红线

1. **单线程引擎模型**：所有 `*Chart` 与 `*SyncGroup` 方法只在 NSGo 引擎线程调用；后台行情/历史 I/O 必须经 `core.Scope.Post` 回投，并通过 `SetSeries` / `UpdateSeries` / `PrependSeries` 代次或 `HistoryRequest.RequestID` 防陈旧写入。
2. **动态挂载隔离**：在 `core.Dynamic` 中创建/配置子 `*Chart` 必须包裹在 `core.Untracked(sc, ...)` 中，避免订阅图表内部信号引发重绘循环（由 `boundary_test.go` AST 门禁强制校验）。
3. **渲染热路径铁律**：
   - 移动十字光标、悬停或跨图同步光标，**严禁**递增 `baseRev` 或触发底图 `klinechart-plot` 重录。
   - 稳态同量程末根更新走 `gfx.DirtyTail`（`klinechart-tail`），并同步刷新最新价、图例/顶栏、覆盖末根的测距、末根标记与 `FitAll` 末桶；拖动复用 `PanSlab`。
   - 离屏导出（`ExportImage` / `ExportPNG` / `PreparePNG`）必须基于 `Viewport` 值拷贝记录不可变 `gfx.Tape`，零副作用。
   - Windows 60 Hz DWM 下 `BitBlt` 帧窗为 `16.67 ms`；鼠标移动与 10 Hz 热路径禁止新增全量遍历或高频堆分配，新增可选画布层必须按需 `core.Dynamic` 挂载。
4. **数据与持久化原子性**：批次写入先完整校验再原子发布，失败保持旧快照；覆盖层仅存混合数据坐标 `Anchor{Timestamp, OffsetBars, Value}`（`OverlayDocument` `Version: 2`），遇旧版 `v1` 或畸形内容整批原子拒绝。
5. **防膨胀边界**：图表内核不内置联网行情、券商交易、复权计算、交易日历、周期合成或复杂配置弹窗 UI。
6. **实机验收诚实性**：不以 Linux 无窗口测试、交叉构建或 `-Quick` 冒充 Windows 11 实机 `-RequireOfficial` 六轮 PASS；未跑通实机压测不改写性能结论，也不宣称支持未验证平台。

## 2. 真相源索引（直接查代码与基线文档）

- 模块依赖矩阵、公开 API 隔离、命名与目录门禁：[boundary_test.go](boundary_test.go)
- 公开 API 冻结清单：[docs/API-STABILITY.md](docs/API-STABILITY.md)
- 宿主接入与并发/迁移配方：[docs/INTEGRATION.md](docs/INTEGRATION.md)
- 性能基线与 Windows 实机预算：[docs/PERFORMANCE.md](docs/PERFORMANCE.md)
- 兼容矩阵与发布门禁：[docs/COMPATIBILITY.md](docs/COMPATIBILITY.md)
- 架构决策记录：[docs/adr/README.md](docs/adr/README.md)

## 3. 验证命令

```powershell
# 1. 格式、测试、竞态与静态检查（CI 强制）
gofmt -l .
go test -race ./...
go vet ./...
golangci-lint run ./...

# 2. 独立外部宿主模块回归（CI 强制）
Push-Location examples/external-host; go test -race ./...; go vet ./...; golangci-lint run ./...; Pop-Location

# 3. Windows 11 实机压测与截图（仅涉及渲染/交互/性能变更时）
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.tests.ps1
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1 -RequireOfficial
powershell -ExecutionPolicy Bypass -File .\scripts\capture_workstation.ps1 -AllSkins -Scales 100,125,150 -OutDir ..\klinechart-screenshots
```

## 4. 协作纪律

- 新增行为或修 Bug 必须附带确定性无窗口回归测试；涉及公开 API 或持久化语义变更时同步更新 `docs/API-STABILITY.md` 或新增 ADR。
- 严禁强行提交 `.gitignore` 中的本地产物（`*.exe`、`bench_100k.csv`、`winbench-*.json`、`winbench-report.md`、`*.pprof`）。
