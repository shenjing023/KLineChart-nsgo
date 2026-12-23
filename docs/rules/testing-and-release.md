# 测试、宿主集成与发布门禁

> 适用场景：编写测试、修改 `examples/workstation` / `examples/external-host`、运行 Windows 压测或准备版本发布时加载。发布门禁明细见 [docs/COMPATIBILITY.md](../COMPATIBILITY.md)。

## 1. 自动化测试规范

1. **确定性数据**：所有单元测试与回归测试必须使用内存合成或固定夹具数据，严禁依赖外网或在线行情接口。
2. **必须覆盖的回归维度**：
   - **数据与状态**：非法 OHLCV/乱序/重叠拒绝且保留旧快照；修改调用方源切片不影响图表；过期 `generation` / `RequestID` 拒绝。
   - **视窗与坐标**：前插锚点 X 偏差 `≤ 1 pt`；历史视窗收实时更新不跳位；线性/对数/百分比正反变换误差 `≤ 1e-9`。
   - **分层渲染**：使用 NSGo 无窗口测试驱动断言——移动光标时 `klinechart-plot` 重绘计数不增加；稳态末根更新只重绘 `klinechart-tail`；跨图联动不触发目标图底图重绘。
   - **指标与画线**：全量/前插/末根更新三路径一致；`DrawingDocument` JSON `v1` 往返无损；撤销/重做与快照一致。
3. **CI 必过项（`.github/workflows/ci.yml`）**：
   - `gofmt -l .` 输出为空
   - `go test ./...`、`go test -race ./...`、`go vet ./...`
   - `examples/external-host` 独立模块：`go test -race ./...`、`go vet ./...`
   - Windows x64 构建（`CGO_ENABLED=0 GOARCH=amd64`）：`examples/basic`、`examples/workstation`、`examples/external-host`、`cmd/winbench`

## 2. NSGo 宿主集成约束（`examples/workstation` 与外部宿主）

1. **`core.Untracked` 陷阱**：在 `core.Dynamic(func(sc *core.Scope) core.Node)` 中动态创建并配置子 `*Chart`（如分屏副图）时，必须包裹在 `core.Untracked(sc, func() { ... })` 中，否则 `Dynamic` 会订阅子图内部信号并在每次交互时销毁重建子图。
2. **异步行情背压**：参考 `examples/workstation/live.go`，后台 goroutine 读到新行情后通过 `Scope.Post` 投递，最多保留有限待处理更新，避免生产者快于 UI 时无限堆积回调；窗口关闭/切换品种时必须停止旧订阅。
3. **仅用公开 API**：`examples/*` 与 `cmd/winbench` 严禁引用 `internal/chartcore`，保持与外部生产宿主一致的集成边界。

## 3. Windows 11 实机与性能验收口径

1. **什么时候必须重跑实机压测**：凡改动渲染分层、Canvas 绘制、手势平移/缩放、指标/画线热路径、NSGo 版本或 Go 工具链时，必须在 Windows 11 x64（150% DPI、60 Hz）重跑：
   ```powershell
   powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1
   ```
   `-Quick` 仅用于开发期快速自检，不能作为正式版本验收结论。正式验收使用 `-RequireOfficial`：拒绝快速模式、单场景、非默认参数与脏工作树，并校验两场景各唯一的第 1–3 轮、六条记录的 `official_fixture`/`pass_all` 与汇总 `official`；未满足时返回非零并列出条件。`scripts/run_winbench.tests.ps1` 使用固定 JSON 夹具覆盖缺轮、重复、非正式与指标失败，并验证真实检出的脏树判定。
2. **证据归档**：正式 6 轮（`baseline` / `features` 各 3 轮）结果需记录硬件/DPI/窗口所在显示器的真实刷新率/干净提交的完整 SHA 与树/二进制 SHA256/Go 与 NSGo 版本，并同步归档到 `docs/PERFORMANCE.md`；Linux 无窗口测试或 GitHub Windows 构建**不能**替代 Windows 实机验收。WinBench 另外区分配对率、配对样本未舍入 P95（≤33.3 ms）和全部目标中按时的比例（≥95%），超时和漏样不能算按时。正式场景可由脚本校验 Windows 11、干净工作树、显示器刷新和数据尺寸，但是否物理屏幕仍需附设备证据。

## 4. `v1.0.0` API 冻结门禁

候选提交必须单独记录以下门槛；历史提交的通过结论不自动继承。全部完成前，不得打 `v1.0.0` 标签或宣称 `v1` 稳定：
- [ ] `gofmt` / `go test -race` / `go vet` / `examples/external-host` 与 Windows x64 `cmd/winbench` 构建在 GitHub CI 全绿
- [ ] Windows 11 x64 100% 与 150% DPI 实机视觉与交互核验通过
- [ ] Windows 11 150% DPI 60 Hz 正式 WinBench 6 轮全绿且无性能退化
- [ ] 在独立维护的外部生产宿主中完成真实历史分页 + 实盘行情（含 `Asia/Shanghai` 与品种/周期切换）回归
