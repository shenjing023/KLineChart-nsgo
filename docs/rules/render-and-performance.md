# 渲染分层与性能红线

> 适用场景：修改 `render*.go`、`chart.go`（`View()`）、`pan.go`、`crosshair.go`、`legends.go`、`last_price.go`、`display_badges.go`、`box_zoom.go` 或优化帧率与内存时加载。历史实测记录见 [docs/PERFORMANCE.md](../PERFORMANCE.md)。

## 1. Canvas 分层架构（自底向上）

`(*Chart).View()` 将画面拆为独立订阅不同 `core.Signal` / `core.Memo` 的覆盖层，严禁把高频交互合并回底图：

| 层级 TestID | 渲染内容 | 订阅的失效信号 | 设计目的 |
| --- | --- | --- | --- |
| `<id>-plot` | 网格、坐标轴、蜡烛/折线/面积、成交量、均线、指标（不含可见末根与拖动态） | `plotRevision`、`slide` | 最重图层，仅在数据全量/缩放/量程变化/布局变化时重录 |
| `<id>-tail` | 仅覆盖最新一根 K 线的窄画布区域 | `tailRevision`、`revision`、`slide` | 10 Hz 实时末根同量程更新的局部快路径 |
| `<id>-pan` | 保留式拖动条带（原生 DPI 快照平移） | `slide` | 拖动时直接 `Transform` 平移，避免每帧重绘全图 |
| `<id>-last-price` + `-last-price-value` | 最新价水平虚线与右轴实时价签（按需 `Dynamic` 挂载） | `lastPriceEnabled`、`lastPrice`、`lastPriceBadge` | 关闭时零节点开销；末根更新轻量刷新 |
| `<id>-legends` | 各窗格左上角动态数值图例（悬停读光标，离开读末根） | `legendsEnabled`、`legendIndex` | 移动光标仅刷图例层，不碰底图 |
| `<id>-drawings` | 10 种画线、K 线事件标记（按需订阅 `tailRevision`） | `drawing.revision`、`markers.revision`、`revision` | 画线编辑与底图解耦 |
| `<id>-hover` | 空闲悬停高亮（分割线或画线轮廓/端点，按需挂载，`PointerEventsNone`） | 游标、`drawing.revision`、几何帧与工具激活信号 | 与点击共用命中；同一目标移动不重录，跨目标仅刷新该层 |
| `<id>-measure` | 测距尺（首个锚点之后按需挂载） | `measure.revision`、`revision`；量尺包含末根时另订阅 `tailRevision` | 同量程实时更新只刷新受影响的量尺，不重录底图与画线；缓存选区的不可变历史部分 |
| `<id>-crosshair-x` / `-crosshair-y` | 十字光标竖线（跨窗格）与横线（当前窗格） | `cursorFrame`、`cursorInk` | 仅移动已绘细线，零底图重录 |
| `<id>-cursor` / `-tooltip-fixed` / `-cursor-indicators` | 悬浮 OHLCV 框 / 顶栏固定条 / 浮动指标读数 | `tooltipMode`、`cursorDetails`、`cursorReadout`、`legendsEnabled` | `TooltipFixed` 与 `PaneLegends` 自动避让 |
| `<id>-cursor-price` / `-cursor-time` | 价格轴与时间轴光标浮标（按需 `Dynamic` 挂载） | `cursorBadges`、`cursorValueBadge`、`cursorTimeBadge` | 关闭时零开销；开启时独立平移更新 |
| `<id>-divider-guide` / `-box-zoom` | 窗格分割线拖拽参考线 / 框选放大半透明选区 | `dividerGuide`、`boxZoomOverlay` | 仅在对应手势激活时动态挂载 |

## 2. 失效与快路径规则

1. **光标零底图重录铁律**：本地移动鼠标（`OnMouseMove`）或 `SyncGroup` 接收远程光标广播时，**只能**更新 `cursor` / `syncedCursor` 及其下游 `Memo`，绝对禁止递增 `plotRevision`。
2. **悬停只读**：悬停目标由 `core.Memo` 推导，不修改选择、撤销栈、文字命中缓存或磁铁状态，不写入导出与持久化；移动指针不得重录 `-plot` 与 `-drawings`。
3. **尾区热更新条件**：当 `UpdateBar` 仅替换当前可见的最后一根 K 线、且所有参与绘制窗格的纵轴量程未发生变化时，只递增 `tailRevision`（不递增 `plotRevision`）。若量程变化、追加新柱触发跟随或切换样式，则走全量失效。
4. **历史浏览静默更新**：当处于历史视窗（`!FollowingLatest()`）且最新一根 K 线位于可见区间外时，实时 `UpdateBar` 不应触发可见图表重绘。
5. **保留式拖动条带（`panSlab`）**：
   - 单次拖动内，仅当新进入视窗的极值超出当前条带量程时才扩大量程（单调不收缩防抖动）；松手或拖出条带边界后按当前可见区重新贴合。
   - 物理像素面积上限 `8,000,000 px`（高 DPI 防爆显存），超出时自动退化为普通矢量重绘。
6. **按颜色合批绘制**：可见蜡烛（涨/跌/平）与默认成交量柱按颜色分批绘制；禁止在可见区间外扫描全量 10 万根历史数据。
7. **离屏导出零副作用**：`ExportImage` / `ExportPNG` 必须使用 `Viewport` 值拷贝与独立 `core.NewDrawing`，严禁修改 `c.window`、`c.bounds` 或触发任何 `Signal.Set`。

## 3. Windows 11 性能红线（不可退化）

测试基准：Windows 11 x64、150% DPI、60 Hz、1280×720 逻辑点、100,000 根历史、~250 根可见、`cmd/winbench` 发行构建（`baseline` 与 `features` 各 3 轮）：

| 指标 | 硬性预算 | v0.6.0 实测基线（参考） |
| --- | --- | --- |
| 首帧渲染（数据入内存起） | `≤ 2000 ms` | `baseline` 34.8–35.1 ms / `features` 52.1–52.9 ms |
| 30s 拖动 + 十字线端到端 P95 | `≤ 33.3 ms` | `baseline` 18.65–18.68 ms / `features` 18.68–18.91 ms（0 missed） |
| 300 次 10 Hz 末根更新 P95 | `≤ 33.3 ms` | `baseline` 19.08–19.27 ms / `features` 19.82–19.99 ms（0 missed） |
| 10 万根常驻 Go 堆（Post-GC） | `≤ 35 MB` | `baseline` ~15.6 MB / `features` ~21.8 MB |

> **Windows DWM 提醒**：60 Hz VSync 下 `GetDC(0) + BitBlt` 锁定在 ~16.7 ms 帧窗口；单帧绘制一旦超过 16.67 ms 就会掉到下一帧（~33.3 ms）。任何新增渲染逻辑不得在鼠标移动或 10 Hz 热路径中引入全量遍历或高频堆分配。
