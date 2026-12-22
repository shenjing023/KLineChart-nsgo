# ADR-0002: 等距序号 X 轴与时间戳数据坐标锚定

- **状态**：Accepted
- **日期**：2026-12-21（v0.1.0 确立，v0.2.0–v0.6.0 持续扩展）

## 背景

金融行情存在周末、节假日、午休与停牌缺口。若 X 轴按自然时间戳线性铺排，图表会出现大片无效空白；但若业务状态（画线、标记、前插视窗锚点、跨图联动）直接保存数组下标或屏幕像素，则一旦执行历史前插（`PrependHistory`）、窗口缩放或跨周期对齐，原有下标会整体偏移导致图形错位或视窗跳动。

## 决策

1. **渲染与交互采用等距序号 X 轴**：第 `i` 根已加载 K 线占据连续逻辑区间 `[i, i+1)`，柱中心为 `i + 0.5`，由 `Viewport` 与只读 `Projection` 统一提供 `X(u)` / `U(x)` / `Pick(x)`，不合成虚构休市 K 线。
2. **业务与持久化统一使用时间戳数据坐标**：画线锚点（`DataPoint{Timestamp, Value, Pane}`）、K 线标记（`BarMarker.Timestamp`）与多图联动光标（`[ts, nextTS)`）全部以 `int64` Unix 毫秒时间戳为身份标识，渲染时通过 `Store.Index` / `Store.FloorIndex`（$O(\log N)$ 二分）动态映射为当前数组下标。
3. **历史前插显式保持视窗锚点**：`Store` 预留前缀空槽 `head = max(256, rows/8)` 摊薄前插内存搬移；`Viewport.Prepend(added)` 将 `left += float64(added)`，保证历史前插后原可见锚点时间戳的屏幕 X 偏差 `≤ 1 pt`，且历史视窗不会因追加实时 K 线而自动切回跟随态。

## 后果与权衡

- **收益**：视觉紧凑无休市断层；前插历史、缩放、窗口 resize、跨重启恢复画线与日线/分钟线跨周期联动均保持精确锚定。
- **代价**：时间型画线在恢复时要求锚点时间戳已存在于当前加载数据中；多图跨周期联动需要借助 `[ts, nextTS)` 与 `FloorIndex` 处理开盘时间偏移（如日线 `00:00` 对应分钟线 `09:30`）。

## 代码落点

- `internal/chartcore/store.go`（`head` 前缀预留、`Index`、`FloorIndex`）
- `internal/chartcore/viewport.go`（`Viewport`、`Projection`、`Prepend`、`rightOffset`）
- `overlays.go`（`DataPoint`）、`markers.go`、`sync.go`
