# 数据与扩展开发规范

> 适用场景：改动 `internal/data`、`internal/compute`、`internal/scene`、`internal/interact`、新增指标工厂、扩展画线/标记/磁铁/测距、维护多图联动或离屏导出时加载。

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
   - 自定义窗格或轴若仍挂载数据系列则不可删除；仅有画线不阻止删除，删除成功后级联清理相关覆盖层、选中态、标记及撤销历史；高度不足时优先隐藏末尾自定义窗格，恢复高度后复现。
   - 右轴拖拽进入手动缩放模式（成交量固定底边 `0`）；双击坐标轴或 `SetAxisManualScale(pane, axis, nil)` 恢复自动缩放；`SetAxisMode(pane, axis, mode)` 切换指定轴模式。

## 3. 指标开发规范（`internal/compute/` 与 `compute_api.go`）

1. **计算一致性**：同一指标在「全量 `SetData`」「`PrependHistory` 前插」「`UpdateBar` 末根替换与追加」三种路径下，同一时间戳的计算结果必须逐点一致。
2. **预热与无值**：数据不足期数时输出 `math.NaN()`，禁止补 `0`；折线绘制遇 `NaN` 断开不跨空值连线；柱状图基线为 `0`。
3. **无状态 vs 递推状态**：
   - 仅依赖有限窗口（如 MA、BOLL、CCI、WR）声明 `IncrementalPrepend: true`，前插仅重算受影响前缀。
   - 依赖递推初值（如 EMA、MACD、RSI-WILDER、KDJ、SAR、OBV、ATR、DMI、VWAP）声明 `IncrementalPrepend: false`，前插自动全量重算保证一致性；VWAP 可在确认完整日界与尾部 checkpoint 后只重算受影响前缀；其余内部递推核共用 `statefulKernel[S]` 泛型模板并维护 `prevState`/`lastState` 双快照支撑同柱末根无损覆盖。
4. **单一工厂与兼容性**：内置与独立 DAG 共用单一 `New*` 工厂体系（`NewMA`..`NewDMI` + `NewVWAP()`），通过 `ComputeNodeSpec.WithID`/`WithInput`/`Output` 及 `NodeOutput` 组合上游输入；固定 OHLCV 输入指标拒绝 `WithInput`（返回 `ErrIndicator`）。保留已有内置指标 ID（`EMA`/`MACD`/`BOLL`/`RSI`/`RSI-WILDER`/`KDJ`/`VOL-MA`/`SAR`/`OBV`/`CCI`/`WR`/`ATR`/`DMI`）与默认参数口径不变（`RSI` 保留滚动窗口口径，Wilder 平滑独立为 `RSI-WILDER`）。

BOLL 保持总体标准差及原有周期/预热语义；对滑窗异常值移出、极端抵消、近零有符号上游和有限值极端范围进行同口径的稳定均值/方差处理。常态滚动路径保持有界更新，必要的补偿/精确回退以四路径数值 oracle 和测量守护；不可仅钳制负方差或放宽容差掩盖真实波动。

5. **图表节点命名**：`Chart.AddComputeNode` 拒绝空公开 ID 和实际写入 ID 的 `ind:`、`__builtin_` 保留前缀（返回 `ErrIndicator`，不调用工厂、不修改旧节点）。原先占用前缀的宿主请同步迁移注册名及对应依赖引用；该限制不改变已有保留节点的合法上游引用、内置节点注册或独立 `ComputeEngine`。

## 4. 画线、磁铁、测距与标记规范

1. **混合数据坐标锚定**：所有画线仅以 `Anchor{Timestamp, OffsetBars, Value}` 及 `(Pane, Axis)` 持久化为 `OverlayDocument`（`Version: 2`），绝不保存像素坐标或数组下标。离屏画线不得污染当前可见区价格轴量程。整图拖动使用 `OverlayFrame.DeltaBars(startPt, curPt)` 计算槽位差，再以 `ShiftAnchor` 移动原始锚点；无效坐标返回零，不采用固定柱距。
2. **交互正交与互斥**：`ToolIdle`、`ToolDrawing`、`ToolMeasure` 与 `ToolBoxZoom` 互斥；框选缩放只使用与真实可见数据相交的槽位，绘图区内宽度至少 8 逻辑点且交集至少两根；`Esc` 按当前活动手势/工具/选中态逐级退出。
3. **磁铁吸附**：仅在绘制落点、拖动端点或测距时计算主图 OHLC 吸附（弱磁铁 `≤ 16 pt`，强磁铁强制吸附，`Ctrl` 临时反转），空闲悬停零探测开销。
4. **CoW 快照撤销/重做**：覆盖层变更推入不可变 `[]*Overlay` CoW 快照撤销栈（上限 200 步且总字节预算 `≤ 4 MiB`）；拖动整线/端点期间经 `PreviewReplace` 原地预览、松手合并为单次快照、取消零分配回滚；更换不同品种/周期的 `SetSeries` 清空历史栈，同序列 `SetSeries` 和 `SetData` 保留；有效 `RestoreOverlays` 计入单次撤销（空覆盖空幂等），`UpdateOverlay` 禁止更改种类或跨 `(Pane, Axis)` 迁移（返回 `ErrOverlay`）；插件拖动必须保持起始 ID、种类及归一化窗格和轴，任何非法预览均回滚整个拖动并吸收剩余事件，不产生撤销记录；`RemovePane` / `RemoveAxis` 在无活跃数据系列时移除目标并级联清理对应窗格或轴的覆盖层、选中态、标记及撤销栈中孤立条目。
5. **标记层（`BarMarker`）**：不参与价格轴自动量程计算；主图默认轴以 High/Low 为锚，成交量默认轴以量柱顶端/零基线为锚，其他轴从对应轴边缘向内排列；同轴同时间戳同侧自动堆叠；优先保持数据锚定与正常方位，只有在投影偏移无法容纳最小图形/纯文字时改为贴边向内排列，两侧共享边界时避免重叠；空间不足时优先保留图形并略去放不下的文字或标记，纯文字标记保留可读文字；不修改原始标记；无标记时零额外渲染开销。

## 5. 多图联动与离屏导出规范

1. **`SyncGroup`**：
   - 使用 `Store.FloorIndex` 与 `[ts, nextTS)` 区间匹配实现跨周期（如日线 ↔ 分钟线）对齐。
   - 普通时间范围完全处于目标历史之前或之后时，定位首根或末根并保持正常柱距；同周期全景同步的语义保持不变，部分重叠使用已有范围映射。
   - 接收图保存原始半开区间 `[startTS,endTS)`，数据追加、前插及布局刷新复用原区间；同起点的新右界覆盖旧值，解除联动时一起清除。
   - 远程光标同步将远程来源及区间与本地悬停状态分开，`SyncedTimestamp()` 提供来源时间戳查询，也不触发目标图底图重录。
   - 在 Chart 创建 owner 注册成员清理（而非 Add 的当前调用 owner）；子图销毁或源图解绑时清除该源遗留远程游标。最新粗周期需宿主声明右开结束边界，未知时不强行映射至旧交易段。
2. **纯 Go 离屏导出（`export*.go`）**：
   - 保持零 CGO（使用 `golang.org/x/image/font/opentype`，支持 `.ttf`/`.otf` 及 `.ttc` `ParseCollection` 回退与内置点阵字体兜底）。
   - 严格校验 `ExportOptions`（维度夹紧（宽 `[136, 4096]`、高 `[140, 4096]`）、倍率 `0` 与 `(0,1)` 回落 `1.0` 且拒绝负值/`>3`/非有限值、16M 像素上限与非空 `io.Writer`），越界返回 `ErrExport`。
