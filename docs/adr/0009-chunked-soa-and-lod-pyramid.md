# ADR-0009: 分块列式存储（Chunked SoA）与块内聚合金字塔

- **状态**：Accepted
- **日期**：2026-12-24（M1）

## 背景

`v1.0.1` 的 `internal/chartcore/store.go` 采用单连续数组存储 OHLCV 并硬编码内置均线，多次历史前插耗尽头部预留槽时会触发整块历史拷贝；自动量程扫描为 $O(V)$，无法支撑 `FitAll` 全景 10 万根视图与瞬时测距统计。

## 决策

1. **Chunked SoA 与三态不变式**：`internal/data.Store` 采用每块 `4096`（$2^{12}$）根的列式分块布局，显式定义三种状态：空表、单块任意合法 `[start, end)`（按需从实际小容量升格至 4096）以及多块表（首块右对齐 `end == 4096`、中间块严格满 `[0, 4096)`、尾块左对齐 `start == 0`），保证任意逻辑下标通过 `phys := i + chunks[0].start` 纯算术 $O(1)$ 定位。
2. **3 层块内金字塔（64 / 512 / 4096）**：每块内嵌 `l0[64]`、`l1[8]`、`l2` 汇总节点，同时保存 `MinLow`、`MaxHigh`、`MaxVolume`（常规视图成交量自动缩放）、`SumVolume`（LOD 与测距汇总）、`FirstOpen`、`LastClose` 以及块内极值相对位置 `MinPos`/`MaxPos`（支持 M4 极值先后序还原）。
3. **无漂移尾根更新与复杂度口径**：同时间戳尾根更新重算对应 64 根子段与上级节点，禁止做差值加减防止浮点漂移；`RangeAgg` 跨 $B$ 个完整块复杂度为 $O(B)$（10 万根最多 25 块）。

## 后果与权衡

- **收益**：10 万根 `Prepend(100)` 零历史搬移（首次跨块分配 26.5–28.9 µs）；50,000 根 `RangeAgg` 实测 193–197 ns/op（0 allocs）；10 万根压缩为 300 个 `OHLCVBucket` 实测 66.9–71.3 µs/op（0 allocs）。
- **代价**：超百万根跨全范围查询若超过预算，再在块外按需追加跨块树索引。

## 代码落点

- `internal/data/store.go`、`internal/data/agg.go`、`internal/data/lod.go`
- `internal/data/store_test.go`、`internal/data/agg_lod_test.go`
