# 性能优化目标与复测方法

本页保留专项优化的原始目标，便于决定下一次测量什么。**各项基准分别验收**。Windows 窗口延迟及正式六轮结果见[实机记录](../PERFORMANCE.md)，原始设计与实验细节见[历史计划](https://github.com/shenjing023/KLineChart-nsgo/blob/e1c9fce97c8f56ceeaf33e1260456c57b70e9963/docs/plans/performance-10x-p1-p4.md)。

## 需要继续验证的目标

基准名省略 `Benchmark` 前缀。耗时和分配均按每次操作统计。相对目标以 `1fc70f6` 的 P0 基准为起点，比较时在同一机器上重测两侧。

| 范围 | 基准 | 原计划目标 |
| --- | --- | --- |
| P4a 常规录制 | `RecordPlot250/reuse` | 30–45 µs，至多 4 次分配 |
| P2a 512 条画线 | `DiagnosticOverlays512/hittest_512`、`paint_512` | 稳态命中 1–2 µs，绘制 15–25 µs、零分配 |
| P3a 全景 | `DiagnosticPanoramic100K`、`DiagnosticPanoramicFullRefresh100K` | 纯录制 0.35–0.55 ms，含量程计算的完整刷新提速 6–10 倍 |
| P3a 列存 | `StoreQueryLOD100K`、`StoreReplace100K` | 精确分桶 15–30 µs，首次写入和切换序列分别提速至少 4 倍 |
| P3b 指标计算 | `HeavyDAG100K/reset_100k`、`prepend_200` | 全量 1.5–2.5 ms，前插 0.8–1.5 ms |
| 末根更新 | `TailUpdate/MACD/same_range` | 12–18 µs，约 2–4 KB |
| P1a 离屏光栅化 | `Export1080p/raster` | 0.8–1.5 ms，复用缓冲 |
| P1b PNG 导出 | `Export1080p/total` | 端到端 2.5–4.5 ms，分配小于 32 KB，需先满足下文的启动条件 |

## 实现现状与取舍

- **P2a 画线**。稳态命中使用缓存，首次命中、未命中、移动和插件混绘需分别取样。保持逆序命中优先级、半透明叠加顺序和撤销预算。
- **P3a 列存与全景**。精确保留每个逻辑桶的起止位置、极值首次出现的位置和缺口。前插、切换序列和不同时间轴对齐需与逐行结果对照。
- **P3b 计算图**。只并行处理相互独立的内置节点。外部计算回调保持串行。保留 BOLL 的数值稳定性处理。历史对照中，它增加了部分全量和前插开销，移除会重现极端方差抵消错误。
- **P4a / P4b 录制与显示**。Windows 已在合适的历史视窗和拖动场景复用位图，读数由父视图裁剪。进一步优化先测窗口损伤面积、底图重录、显存和释放后的资源占用，分别覆盖单向与双向移动、远端光标、持续平移、反复松手。
- **P1a / P1b 导出**。当前使用标准库 `BestSpeed` 和 `BufferPool`。并行光栅化条带曾增加分配，端到端收益不稳定。仅当光栅化稳定在约 1–2 ms 且编码仍占主要耗时，再评估专用编码器。要对照半透明边缘、非整数 DPI 和解码后的 RGBA。

## 复测

在仓库根目录按改动范围选择命令。首次先用 `-benchtime=1x` 检查数据规模和子项，正式对照使用相同的采样时长、并行度和硬件环境。

```powershell
go test -run '^$' -bench '^Benchmark(RecordPlot250|TailUpdate|PanSlabReuse|DiagnosticOverlays512)$' -benchmem .
go test -run '^$' -bench '^BenchmarkDiagnosticPanoramic(FullRefresh)?100K$' -benchmem .
go test -run '^$' -bench '^BenchmarkStore(QueryLOD|Replace)100K$' -benchmem ./internal/data
go test -run '^$' -bench '^Benchmark(HeavyDAG100K|BOLLClosure|BOLLClosureSigned)$' -benchmem ./internal/compute
go test -run '^$' -bench '^Benchmark(Export1080p|PreparePNG1080p|ExportPNGVariants1080p)$' -benchmem .
```

按 `ABBAABBAAB` 交替运行基线 A 与候选 B，分别存储原始样本。用 `benchstat` 比较时间、字节数和分配次数，必要时用 `pprof` 定位开销。分开报告单项与累计收益、冷启动与稳态、单核与多核结果。

提交前执行[工程检查](../../AGENTS.md)，渲染和交互变更另跑实机六轮及四皮肤三档截图。验收时记录提交、源码树、环境、有效样本和回退项。正确性条件见 [ADR-0015](../adr/0015-measured-performance-candidate.md)。
