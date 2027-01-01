# Windows 实机性能与渲染诊断

## 实机结果

2027-01-01，`scripts/run_winbench.ps1 -RequireOfficial` 在 Windows 11 x64 上 **6 轮全部通过**。1,632 次交互全部匹配，其中 1,625 次按时，7 次超时均发生在拖动。1,800 次 10 Hz 更新全部按时。

| 场景 | 首帧 ms | 拖动 P95 ms | 悬停 P95 ms | 合并 P95 ms | 交互按时 | 实时配对 P95 ms | 实时按时 | 回收后 Go 堆 MB |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| baseline 1 | 35.68 | 18.95 | 18.26 | 18.78 | 269/272 | 20.93 | 300/300 | 13.18 |
| baseline 2 | 37.05 | 18.90 | 18.15 | 18.79 | 272/272 | 21.12 | 300/300 | 13.18 |
| baseline 3 | 36.18 | 18.72 | 18.07 | 18.56 | 271/272 | 21.35 | 300/300 | 13.19 |
| features 1 | 35.62 | 18.37 | 17.80 | 18.27 | 272/272 | 21.76 | 300/300 | 16.01 |
| features 2 | 36.23 | 18.63 | 17.98 | 18.58 | 270/272 | 22.02 | 300/300 | 16.01 |
| features 3 | 35.50 | 18.65 | 17.79 | 18.45 | 271/272 | 21.63 | 300/300 | 16.01 |

- 构建来自 [PR #11 的提交 4866b1d](https://github.com/shenjing023/KLineChart-nsgo/commit/4866b1dd4009dd13339d91ab4c7dcbbfe8851e54)，工作树干净。合并提交 [e1c9fce](https://github.com/shenjing023/KLineChart-nsgo/commit/e1c9fce97c8f56ceeaf33e1260456c57b70e9963) 与该提交的 Git 树相同，均为 `190fa1084331ee68d5e40beeb8d68577b5d142ce`。
- Go 1.27.5，NSGo v0.8.0，`CGO_ENABLED=0`，`-trimpath -ldflags="-s -w"`。压测程序 SHA-256 为 `14F4CFE6116E3846C59B860CE35E1E5B3A3302454CC06DC5D914DAA39E7D3A9C`。
- Windows 11 Pro Build 26300，Ryzen 7 7735H，27.7 GB 内存。系统枚举到 AMD Radeon Graphics 和 GameViewer Virtual Display Adapter。六轮窗口均位于 `\\.\DISPLAY1`，60 Hz、144 DPI，客户区 1920 × 1080 物理像素。
- `baseline` 使用默认图表。`features` 另启用 8 根右侧留白、光标轴标签、最新价、窗格图例和 MACD。每轮预先生成 10 万根行情，首帧、交互和实时阶段开始时各有 250 根真实 K 线可见。

## 判定规则

[WinBench](../cmd/winbench/main_windows.go) 使用 Win32 `SendInput` 注入鼠标事件，通过 `BitBlt` 读取屏幕像素。测量包含引擎调度、绘制、桌面合成和采样等待。60 Hz 下一个刷新周期约 16.67 ms。

| 项目 | 计时与取样 | 每轮要求 |
| --- | --- | --- |
| 首帧 | 从投递内存中的行情到检测出有效的 K 线像素变化，排除行情生成时间 | 大于 0 且不超过 2,000 ms |
| 拖动、悬停及两者合并 | 30 秒内从输入到目标像素变化，三组分别计分 | 原始 P95 大于 0 且不超过 33.3 ms，匹配率至少 90%，按时率至少 95% |
| 末根更新 | 每 100 ms 调度一次，按八档成交量的前后状态匹配 300 个目标 | 原始配对 P95 大于 0 且不超过 33.3 ms，匹配率和按时率均至少 95%，即至少 285 次按时 |
| 内存 | 回收后的 Go 堆，工作集与峰值单列 | 大于 0 且不超过 35 MB |

**实时配对 P95 从实际提交时刻起算，按时率从计划时刻起算。** 按时率的分母包含全部目标，未匹配和逾期的目标都会降低按时率。检查原始 JSON 时，先看 `live_events` 的 `previous_state_ok` 与 `status`，再比较 `planned_ms`、`submitted_ms`、`engine_received_ms`、`update_done_ms`、`observed_ms`。

[评分实现](../cmd/winbench/stats.go)使用未四舍五入的 P95。[严格判定脚本](../scripts/winbench_official.ps1)检查两场景各有第 1 至 3 轮且无重复，要求每条记录的 `official_fixture` 和 `pass_all` 均为真。

## 复现步骤

在干净检出的仓库根目录，用 Windows 11、150% 缩放、60 Hz 和空闲桌面运行。压测会控制鼠标，期间保持窗口可见。截图脚本依次切换显示倍率，结束时尝试恢复原倍率。

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.tests.ps1
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1 -RequireOfficial
powershell -ExecutionPolicy Bypass -File .\scripts\capture_workstation.ps1 -AllSkins -Scales '100,125,150' -OutDir ..\klinechart-screenshots
```

第一条命令检查评分规则和 Git 工作树探针。第二条生成 `winbench-release.exe`、`winbench-report.md` 和六份 `winbench-*-run-*.json`。下次运行会覆盖同名文件，复测前将整组产物保存在检出目录外。`-Quick` 仅用于快速自检。第三条生成每张工作台截图和对应的 JSON，收录版本见[截图索引](screenshots/metadata.json)。

## 如何排查慢帧

诊断构建校验 NSGo v0.8.0 的模块校验和，在临时副本中插入计时点。它保留原评分逻辑，固定 `official_fixture=false`。`-out` 必须指定尚不存在的文件。

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build_winbench_diagnostic.ps1
.\winbench-diagnostic.exe -profile features -out winbench-diagnostic-features-run-1.json
```

1. 先检查 `diagnostic.dropped`。按阶段和 `index` 找目标，再按提交序号 `seq` 关联窗口事件。多次提交合成一帧时，绘制事件使用已应用的最新序号。`before` 和 `cause` 是从 1 开始的事件引用。
2. 比较 `live.wake`、`live.submit`、`engine.received` 和 `update.done`，区分唤醒延迟、队列等待及行情处理。继续检查 `commit.begin/end`、`mount.queue` 和 `apply.begin/end`，定位提交与应用耗时。
3. 用 `draw.begin` 到 `enddraw.begin`、`enddraw.begin` 到 `enddraw.end` 分开统计绘制与 EndDraw。`canvas.end` 的 `test_id`、`recordings`、`list_draws` 和 `bitmap` 可区分命令列表重录、复用和位图引用。
4. 对比 `present.end`、`bitblt.end` 与 `probe.miss/match`。`present.end` 记录提交返回时刻。核对实际刷新需按交换链及提交编号查 `dxgi.displayed`，再结合 `dwm` 时基分析。首次未命中的像素摘要保存在 `probe.miss.pixels`。
5. 事件的 `ms` 相对诊断启动计时。实时阶段用 `live.origin` 对齐。两个 `qpc` 值之差乘 1,000 再除以 `diagnostic.qpc_hz` 得到毫秒数。字段定义见[诊断代码](../cmd/winbench/diag)。

### 读数裁剪与窗口重绘

Windows 在图表坐标下录制读数，父视图裁剪可见区域。末根需要裁剪时，裁剪覆盖整个窗格的绘制指令，避免改变半透明重叠区的混合顺序。缓存条件和回退路径见 [ADR-0003](adr/0003-layered-canvas-pan-slab-and-tail-fast-path.md) 与 [view_plot.go](../view_plot.go)。

`4866b1d` 的独立 features 短诊断记录了 30 次悬停和 60 次实时更新，均未重录底图。60 次实时更新的窗口损伤面积均为 1920 × 1080，修复前 `07ae6fa` 的 300 次实时诊断也都覆盖整窗。分析时分别检查画布裁剪范围、底图重录次数和 `draw.end.frame.changed_pixels`。窗口损伤面积可以包含大量未改变颜色的像素。

## 无窗口回归与历史数据

```powershell
go test -count=1 -run '^Test(DeferredTailClipPixels|ReadoutRasterCropsPreservePixels|ReadoutRasterAreaBudget)$' ./internal/render
go test -count=1 -run '^Test(WindowsReadoutClips|ZeroRerecordInvariants|DirtyTailFiveSynchronizedReadouts)$' .
go test -count=1 -run '^Test(WindowsRetainedPlot|WindowsHistoryAndPanCache|LiveFixtureRetainsPlot)$' ./cmd/winbench
go test -run '^$' -bench '^BenchmarkLiveFixture$' -benchmem -count=3 ./cmd/winbench
```

这组测试检查逐像素一致性、挂载后的裁剪范围、光标及末根更新时的底图复用。最后一条命令只测引擎和绘制命令录制。本次 Windows 三次采样中，两个场景的安全末根均为零裁剪，baseline 每帧 33 条末根指令、每次更新 8 次分配，features 分别为 52 条和 63 次。

[专项优化计划](plans/performance-10x-p1-p4.md)保留计算、图形和导出的独立目标。[历史测量记录](https://github.com/shenjing023/KLineChart-nsgo/blob/e1c9fce97c8f56ceeaf33e1260456c57b70e9963/docs/PERFORMANCE.md)包含各版本明细、BOLL 精度修复成本、Linux 实验及 `266942e` 同一二进制先后取得 1/6 和 6/6 的两次结果。
