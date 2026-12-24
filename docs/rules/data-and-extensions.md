# 数据与扩展开发规范

> 适用场景：改动 `internal/chartcore`、新增指标工厂、扩展画线/标记/磁铁/测距、维护多图联动或离屏导出时加载。

## 1. 行情数据与时间轴契约

1. **时间戳**：`Bar.Timestamp` 为 K 线开盘时刻的 Unix **毫秒**（`int64`），同一序列严格升序且唯一。休市/周末不合成虚构 K 线。
2. **OHLCV 合法性**：五项均为有限值且 `|v| ≤ 1e100`；满足 `Low ≤ min(Open, Close) ≤ max(Open, Close) ≤ High` 且 `Volume ≥ 0`。`0` 是合法成交量/价格，不代表缺失。
3. **批次原子性**：`SetData` / `PrependHistory` / `UpdateBar` 先完成全批次校验，再修改 `Store`；任何单行错误必须整批拒绝且保持旧快照不变。
4. **等距序号 X 轴**：第 `i` 根 K 线占连续区间 `[i, i+1)`，中心为 `i + 0.5`。历史前插时通过 `Viewport.Prepend(added)` 平移 `left += added`，保证原可见锚点时间戳与屏幕 X 偏差 `≤ 1 pt`。

## 2. 坐标轴与多窗格规范

1. **三种价格坐标模式**（`ScaleLinear` / `ScaleLog` / `ScalePercent`）：
   - 对数轴在可见区出现 `≤ 0` 价格时自动安全回退线性，不产生 `NaN/Inf`。
   - 百分比轴以可见区首根收盘价为 `0%` 基准（拖动条带期间锁定基准，松手刷新）。
   - 三种模式下 `DataToScreen` 与 `ScreenToData` 互逆误差必须 `≤ 1e-9`（相对轴跨度）。
2. **多窗格管理**：
   - `PricePane`（`"price"`）不可删除、不可折叠；`VolumePane`（`"volume"`）不可删除、允许折叠。
   - 自定义窗格不可在仍挂载指标或画线时删除；高度不足时优先隐藏末尾自定义窗格，恢复高度后复现。
   - 右轴拖拽进入手动缩放模式（成交量固定底边 `0`）；双击右轴或 `ResetPaneScale` 恢复自动缩放。

## 3. 指标开发规范（`indicator.go` / `builtins*.go`）

1. **计算一致性**：同一指标在「全量 `SetData`」「`PrependHistory` 前插」「`UpdateBar` 末根替换与追加」三种路径下，同一时间戳的计算结果必须逐点一致。
2. **预热与无值**：数据不足期数时输出 `math.NaN()`，禁止补 `0`；折线绘制遇 `NaN` 断开不跨空值连线；柱状图基线为 `0`。
3. **无状态 vs 递推状态**：
   - 仅依赖有限窗口（如 MA、BOLL、CCI、WR）保持 `StateSize == 0`，前插仅重算受影响前缀。
   - 依赖递推初值（如 EMA、MACD、RSI-WILDER、KDJ、SAR、OBV、ATR、DMI）显式声明 `StateSize > 0`，前插自动全量重算保证一致性。
4. **兼容性**：保留已有内置指标 ID（`EMA`/`MACD`/`BOLL`/`RSI`/`RSI-WILDER`/`KDJ`/`VOL-MA`/`SAR`/`OBV`/`CCI`/`WR`/`ATR`/`DMI`）与默认参数口径不变（特别是 `RSI` 保留旧滚动窗口口径，Wilder 平滑独立为 `RSI-WILDER`）。

## 4. 画线、磁铁、测距与标记规范

1. **数据坐标锚定**：所有画线与标记仅以 `(Timestamp, Value, PaneID)` 持久化，绝不保存像素坐标或数组下标。离屏画线不得污染当前可见区价格轴量程。
2. **交互三向互斥**：`BoxZoom`、`Measure` 与 `Drawing` 工具激活态三向互斥；`Esc` 按 `BoxZoom → Measure → Drawing/Selection` 顺序逐级退出。
3. **磁铁吸附**：仅在绘制落点、拖动端点或测距时计算主图 OHLC 吸附（弱磁铁 `≤ 16 pt`，强磁铁强制吸附，`Ctrl` 临时反转），空闲悬停零探测开销。
4. **撤销/重做**：画线变更推入 200 步有界历史栈；拖动整线/端点在松手后合并为单次记录；更换不同品种/周期的 `SetSeries` 清空历史栈；同序列 `SetSeries` 和 `SetData` 保留，`RestoreOverlays` 的有效替换计入一次撤销；`RemovePane` / `RemoveAxis` 在无活跃数据系列时移除目标并级联清理对应窗格或轴的覆盖层、选中态、标记及孤立历史。
5. **标记层（`BarMarker`）**：不参与价格轴自动量程计算；同时间戳同侧自动堆叠；无标记时零额外渲染开销。

## 5. 多图联动与离屏导出规范

1. **`SyncGroup`**：
   - 使用 `Store.FloorIndex` 与 `[ts, nextTS)` 区间匹配实现跨周期（如日线 ↔ 分钟线）对齐。
   - 远程光标同步只更新 `syncedCursor`，不污染目标图的本地 `Crosshair()` 返回值，也不触发目标图底图重录。
   - 在 Chart 创建 owner 注册成员清理（而非 Add 的当前调用 owner）；子图销毁或源图解绑时清除该源遗留远程游标。最新粗周期需宿主声明右开结束边界，未知时不强行映射至旧交易段。
2. **纯 Go 离屏导出（`export*.go`）**：
   - 保持零 CGO（使用 `golang.org/x/image/font/opentype`，支持 `.ttf`/`.otf` 及 `.ttc` `ParseCollection` 回退与内置点阵字体兜底）。
   - 严格校验 `ExportOptions`（维度夹紧（宽 `[136, 4096]`、高 `[140, 4096]`）、倍率 `0` 与 `(0,1)` 回落 `1.0` 且拒绝负值/`>3`/非有限值、16M 像素上限与非空 `io.Writer`），越界返回 `ErrExport`。
