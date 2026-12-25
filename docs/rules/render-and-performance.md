# 渲染分层与性能红线

> 适用场景：修改 `internal/render/*`、`internal/raster/*`、`view.go`、`chart.go`（`commit()` 与 `pointerPan()`）或优化帧率与内存时加载。历史实测记录见 [docs/PERFORMANCE.md](../PERFORMANCE.md)。

## 1. Canvas 分层架构（自底向上）

`(*Chart).View()` 通过按 `render.Scope` 调度的单轨管线（`internal/render/Pipeline`）与直连分层修订信号拆分画布，可选图层通过 `Chart.commit()` 末尾集中同步的 6 路布尔信号按需 `core.Dynamic` 挂载，严禁把高频交互合并回底图：

| 层级 TestID | 渲染内容与 `render.Scope` | 订阅的修订 / 挂载信号 | 设计目的 |
| --- | --- | --- | --- |
| `<id>-plot` | 背景、网格、Y 轴、全量序列与时间轴（`ScopeBasePlot` / 拖动态 `ScopeBasePlotPanning`） | `baseRev` | 最重图层，仅在数据/视窗/量程/布局/主题变化时重录 |
| `<id>-tail` | 仅覆盖可见末根 K 线的窄画布区域（`ScopeTail`） | `baseRev`、`tailRev` | 10 Hz 同量程末根更新的局部快路径；切换最新价开关不触发 |
| `<id>-pan` | 保留式拖动条带（`ScopePanSlab`，纯 `Transform.TranslateX` 平移） | `panSlabRev`、`overlayRev`、`panTransformRev` | 拖动期间直接 GPU 平移条带，避免每帧重录底图 |
| `<id>-chrome` | 各窗格左上角动态数值图例（`ScopeLegends`，按需挂载） | `legendsMount`、`chromeRev` | 悬停读光标、离开读末根；同 K 线内移动不重录 |
| `<id>-last-price` | 最新价水平虚线与右轴实时价签（`ScopeLastPrice`，按需挂载） | `lastPriceMount`、`lastPriceRev` | 关闭时零 GPU 表面；独立于 `tailRev` 隔离响应开关与量程变化 |
| `<id>-drawings` | 持久覆盖层、草稿覆盖层与 K 线事件标记（`ScopeMarkers \| ScopeDrawings`，按需挂载） | `drawingsMount`、`overlayRev`、`panSlabRev` | 画线与标记编辑与底图解耦；拖动期间宽置 `0` 由 `-pan` 承接 |
| `<id>-measure` | 波段测距尺与统计卡片（`ScopeMeasure`，按需挂载） | `measureMount`、`measureRev`、`panSlabRev` | 独立修订信号，悬停画线不触发测距重录；含末根时随 `DirtyTail` 同步 |
| `<id>-interact` | 框选放大、分隔条参考线、磁铁吸附环与画线悬停高亮（`ScopeHover`，按需挂载） | `interactMount`、`interactUIRev` | 仅当存在瞬态交互反馈或悬停画线时挂载，悬停坐标轴/分隔线不挂载 |
| `<id>-tooltip-fixed` | 顶部固定 OHLCV 信息条（`ScopeTooltip`，按需挂载） | `fixedTipMount`、`chromeRev` | 同 K 线移动不重录；与 `-chrome` 图例自动避让 |
| `<id>-cursor` | 十字光标、悬浮 OHLCV 卡片与坐标轴浮标（`ScopeCrosshair \| ScopeTooltip \| ScopeBadges`） | `cursorRev` | 静态样式零布局开销，移动鼠标与远程同步仅刷新此层 |

## 2. 失效与快路径规则

1. **光标零底图重录铁律**：本地移动鼠标（`OnMouseMove`）或 `SyncGroup` 接收远程光标广播时，**只能**提交 `gfx.DirtyCursor`（触发 `cursorRev` 及跨柱时的 `chromeRev`），绝对禁止递增 `baseRev`。
2. **悬停只读与按需挂载**：悬停目标由 `interact.Controller` 统一 `HitTest` 推导，不修改选择、撤销栈或持久化状态；仅当命中覆盖层本体/手柄或存在框选/分隔线/磁铁反馈时挂载 `-interact`，悬停坐标轴或空白区零额外画布开销。合法非空闲工具切换、匹配指针按下及实际数据/视窗/量程/布局/主题失效清除旧闲置 hover，下一次本地 idle move 重建命中；覆盖层同 ID 变更可在可信位置重验。保留式拖动及稳态尾根不增加逐帧全量命中。
3. **尾区热更新与 5 项同步契约**：当 `UpdateBar` 仅替换当前可见末根且所有参与绘制窗格的纵轴量程未变化时，仅提交 `gfx.DirtyTail`（不递增 `baseRev`），并同步刷新：最新价（`lastPriceRev`）、读取末根的图例/顶栏/光标（`chromeRev`/`cursorRev`）、覆盖末根的可见测距尺（`measureRev`）、锚定末根的标记（`overlayRev`）以及 `FitAll` 末桶（`baseRev`）。
4. **按 `Scope` 懒构造请求**：`Chart.makeFrameRequest(scope, ...)` 仅在 `scope.Has(ScopeMeasure)` 时构造 `MeasurePaint`，仅在 `scope.Has(ScopeHover)` 时构造 `HoverUIPaint`，其余画布层零无效统计分配。
5. **保留式拖动条带（`PanSlab`）**：
   - 单次拖动内，仅当新进入视窗的极值超出当前条带量程时才单调扩大量程（防抖动）；松手或拖出边界后恢复按当前可见区精确贴合。
   - 物理像素面积上限 `8,000,000 px`（高 DPI 防爆显存），超出时自动退化为普通矢量重绘。
6. **按颜色合批与离屏导出零副作用**：可见蜡烛（涨/跌/平）与默认成交量柱按颜色分批绘制；`ExportImage` / `ExportPNG` / `PreparePNG` 使用 `Viewport` 值拷贝记录不可变 `gfx.Tape`，严禁修改实时 `Chart` 状态或触发任何信号。

## 3. Windows 11 性能红线（不可退化）

测试基准：Windows 11 x64、150% DPI、60 Hz、1280×720 逻辑点、100,000 根历史、~250 根可见、`cmd/winbench` 发行构建（`baseline` 与 `features` 各 3 轮）：

| 指标 | 硬性预算 | M4 实测基线（`8aaf538` 参考） |
| --- | --- | --- |
| 首帧渲染（数据入内存起） | `≤ 2000 ms` | `baseline` 35.29–36.94 ms / `features` 35.11–35.97 ms |
| 30s 拖动 + 十字线端到端 P95 | `≤ 33.3 ms` | `baseline` 18.30–18.66 ms / `features` 18.39–18.49 ms |
| 300 次 10 Hz 末根更新 P95 | `≤ 33.3 ms` | `baseline` 20.74–20.87 ms / `features` 23.47–23.64 ms（300/300） |
| 10 万根常驻 Go 堆（Post-GC） | `≤ 35 MB` | `baseline` 16.21 MB / `features` 19.93 MB |

> **Windows DWM 提醒**：60 Hz VSync 下 `GetDC(0) + BitBlt` 锁定在 ~16.7 ms 帧窗口；单帧绘制一旦超过 16.67 ms 就会掉到下一帧（~33.3 ms）。任何新增渲染逻辑不得在鼠标移动或 10 Hz 热路径中引入全量遍历或高频堆分配。
