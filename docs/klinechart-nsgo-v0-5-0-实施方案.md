# KLineChart-nsgo v0.5.0 实施方案

* **版本目标**：补齐《演进规划》阶段四的专业画线与复盘工具（OHLC 磁铁吸附、波段测距尺、矩形/斐波那契视觉增强、平行通道/水平射线/文字标注、单线样式与锁定/隐藏、画线撤销/重做），使画线系统从“基础可用”升级为“精准、高效、可回退”的专业复盘工具。
* **基线提交**：`v0.4.0`（已通过 Windows 11 150% DPI 双场景 6/6 压测与 GitHub CI 全绿，拖动+十字线 P95 `18.62–19.51 ms`，10 Hz P95 `18.94–19.85 ms`，回收后 Go 堆 `15.57–21.84 MB`）。
* **实施原则**：按「OHLC 磁铁吸附 → 波段测距尺 → 视觉增强/新工具/单线样式 → 撤销与重做 → 工作台与验收」拆分为 **5 个独立提交**，每批单独通过测试并可独立回退。

---

## 一、架构红线与前置避坑

1. **零新增常驻 Canvas 节点与悬停零退化**：
   * 延续 `v0.4.0` 合并 `markers` 的成功经验，波段测距尺与磁铁吸附高亮环直接复用 `klinechart-drawings`（以及拖动期间的 `panLayer`）绘制，视图树节点数零增加。
   * `drawOverlays` 的非空早退条件扩展为 `hasDrawings || hasMarkers || hasMeasure || hasMagnetPreview`（`hasMagnetPreview` 仅在 `c.drawing.tool != "" || c.measure.armed` 时为真）；普通看盘悬停时 `OnMouseMove` 不做磁铁探测、不触碰 `drawing.revision`，保证 `winbench` 悬停 P95 零退化。
2. **画线 JSON `v1` 严格向后兼容**：
   * `DrawingDocument.Version` 维持 `1`；新增字段（`Third`、`Text`、`Style`）全部标记 `omitempty`，旧版 `v1` JSON 文件无损恢复，不带样式的普通画线序列化结果与旧版一致。
   * `cloneDrawing` 同步深拷贝 `End`、`Third`、`Style` 三个指针，杜绝快照与撤销栈共享可变引用。
3. **6 级互斥手势与键位契约**：
   * 遵循 `v0.3.0` 已锁定的键位契约：`Shift + 拖动` 继续固定给框选放大，**波段测距尺统一使用工具入口与快捷键 `M`**。
   * `chart.go` 指针调度顺序：`1. 右轴 Y 缩放` → `2. 分割线拖拽` → `3. 框选放大` → `4. 波段测距尺` → `5. 画线工具与编辑` → `6. 常规横向平移`。
   * `BeginDrawing`、`BeginBoxZoom`、`BeginMeasure` 三者两两互斥；`Esc` 按 `BoxZoom → Measure → Drawing` 顺序逐级取消；工作台 `OnKeyDown` 在 `Ctrl / Meta / Alt` 按下时跳过单字母工具快捷键，防止 `Ctrl+C / Ctrl+R / Ctrl+Z` 误触画线。
4. **多皮肤布局防溢出**：
   * `暗夜（obsidian）` 单行顶栏保持现有紧凑宽度，绝不塞爆 `1190 pt` 默认窗口；新增工具图标进入左侧可滚动画线栏（`obsidian` & `studio`）与 `极客（terminal）` 双层命令栏；磁铁、撤销/重做及单线锁/隐/样式控制放在 `复盘（studio）` 右侧可滚动检视面板与 `极客` 命令栏。
   * `纸墨（paper）` 底部浮动坞根据扩充后的按钮数量放宽宽度上限（`min(w-24, 960.0)`）并在窄屏自动切换两行高度（`70.0 pt`），避免垂直裁切。

---

## 二、公开 Go API 增量设计

不修改 `Options` 与 `Theme` 结构体，所有 `v0.5.0` 能力通过类型扩展与 `*Chart` 方法暴露：

```go
// 1. OHLC 磁铁吸附（magnet.go）
type MagnetMode string

const (
	MagnetOff    MagnetMode = "off"
	MagnetWeak   MagnetMode = "weak"   // 距最近 OHLC 价格 <= 16pt 时吸附
	MagnetStrong MagnetMode = "strong" // 始终吸附命中 K 线的最近 OHLC 价格
)

func (m MagnetMode) Valid() bool
func (c *Chart) MagnetMode() MagnetMode
func (c *Chart) SetMagnetMode(mode MagnetMode) error

// 2. 波段测距尺（measure.go — 瞬态分析工具，不污染 DrawingDocument）
type MeasureStats struct {
	Pane          PaneID
	Start, End    DataPoint
	PriceDelta    float64 // End.Value - Start.Value（保留正反向符号）
	PercentChange float64 // (End.Value - Start.Value) / Start.Value * 100
	HasPercent    bool    // 仅 Start.Value > 0 时为 true
	Amplitude     float64 // 区间 (MaxHigh - MinLow) / MinLow * 100（主图且 MinLow > 0 有效）
	HasAmplitude  bool
	BarCount      int     // 含起止根数: abs(endIdx - startIdx) + 1
	DurationMs    int64   // abs(End.Timestamp - Start.Timestamp)
	TotalVolume   float64 // 区间累计成交量
}

func (c *Chart) BeginMeasure()
func (c *Chart) CancelMeasure() bool
func (c *Chart) MeasureActive() bool
func (c *Chart) MeasureResult() (MeasureStats, bool) // 响应式读取当前测距结果

// 3. 新画线形态与可选单线样式（overlays.go）
const (
	HorizontalRay   DrawingKind = "horizontal-ray"   // 1 点：向右水平延伸射线
	ParallelChannel DrawingKind = "parallel-channel" // 3 点：平行通道
	TextAnnotation  DrawingKind = "text"             // 1 点：价格/文字标注
)

type DrawingStyle struct {
	Color     core.Color `json:"color,omitempty"`     // 0 回落主题默认线色
	FillColor core.Color `json:"fillColor,omitempty"` // 0 复用线色
	FillAlpha float64    `json:"fillAlpha,omitempty"` // 0 用默认填充透明度，范围 [0, 1]
	LineWidth float64    `json:"lineWidth,omitempty"` // 0 默认 1.5，范围 [0, 12]
	Dashed    bool       `json:"dashed,omitempty"`
	Locked    bool       `json:"locked,omitempty"`
	Hidden    bool       `json:"hidden,omitempty"`
}

// Drawing 结构体向后兼容扩展（所有新字段 omitempty）
type Drawing struct {
	ID    string        `json:"id"`
	Kind  DrawingKind   `json:"kind"`
	Start DataPoint     `json:"start"`
	End   *DataPoint    `json:"end,omitempty"`
	Third *DataPoint    `json:"third,omitempty"` // 仅 ParallelChannel 使用
	Text  string        `json:"text,omitempty"`  // 仅 TextAnnotation 使用（<= 120 rune）
	Style *DrawingStyle `json:"style,omitempty"`
}

func (c *Chart) BeginTextDrawing(text string) error // 武装文字标注工具（空文本落点时自动展示价格）
func (c *Chart) UpdateDrawingStyle(id string, style *DrawingStyle) error
func (c *Chart) UpdateDrawingText(id string, text string) error
func (c *Chart) SetDrawingLocked(id string, locked bool) bool
func (c *Chart) SetDrawingHidden(id string, hidden bool) bool

// 4. 画线撤销 / 重做（drawing_history.go）
func (c *Chart) CanUndoDrawing() bool
func (c *Chart) CanRedoDrawing() bool
func (c *Chart) UndoDrawing() bool
func (c *Chart) RedoDrawing() bool
```

---

## 三、分批实施方案（5 个独立提交）

### 第 1 批：OHLC 磁铁吸附（弱磁铁 / 强磁铁 + `Ctrl` 临时切换）

* **涉及文件**：`magnet.go`（新增）、`overlays.go`、`render_overlays.go`、`chart.go`、`v05_magnet_test.go`（新增）
* **实现要点**：
  * **吸附算法（`magnet.go`）**：仅作用于 `PricePane`。命中 K 线索引 `i` 后，将 `bar.Open / High / Low / Close` 投影至当前 `scale` 的屏幕 Y（天然兼容 `Linear / Log / Percent` 与手动 Y 缩放），寻找距离 `p.Y` 最近的价格：
    * `MagnetStrong`：直接将 `DataPoint.Value` 替换为最近 OHLC 值；
    * `MagnetWeak`：当 $|p.Y - \text{bestY}| \le 16.0$ 时吸附，否则保留原始指针反算价位。
  * **`Ctrl` 临时反相切换**：在 `chart.go` 的 `OnKeyDown / OnKeyUp` 维护 `c.ctrlHeld`（匹配 `strings.HasPrefix(strings.ToLower(key), "control")` 或 `e.Modifiers.Ctrl`，在 `OnMouseLeave` 清零）。按住 `Ctrl` 时：`MagnetOff` 临时按 `MagnetWeak` 吸附，`MagnetWeak / MagnetStrong` 临时关闭吸附。
  * **接入范围与高亮环**：接入落点（`pressOverlay`）、实时预览（含落第一点前的磁铁预览，仅当 `tool != "" || measure.armed` 时运行）与端点/水平线拖拽（`d.handle != 0` 或 `HorizontalLine`）；**整线平移（`d.handle == 0`）不启用磁铁**。发生吸附时在 `paintDrawings` 绘制 `4 pt` 主题高亮环反馈（使用已验证的 Canvas 路径 API 绘制多边形/菱形环，避免依赖未验证的 `Arc/Circle` 原生命令）。
* **验收**：弱磁铁阈值内外行为准确、强磁铁恒吸附最近 OHLC、按住 `Ctrl` 临时反转生效；吸附写入 `DataPoint.Value`，在缩放、前插及对数/百分比轴下仍精确贴合目标 K 线高低点；普通无工具悬停零额外重录。

### 第 2 批：波段测距尺（Price & Date Range Ruler）

* **涉及文件**：`measure.go`（新增）、`render_overlays.go`、`chart.go`、`pan.go`、`panes.go`、`v05_measure_test.go`（新增）
* **实现要点**：
  * **清晰的交互状态机（无手势冲突）**：
    * 武装态且未落第一点（`armed && start == nil`）：按下并拖动（$> 6\text{ pt}$）走**拖拽测距**（松手定型并退出武装态）；按下直接抬起走**点选第一点**；
    * 已落第一点等待第二点（`armed && start != nil`）：此时允许正常拖动画布平移（保留第一点不丢失），下一次点击定型第二点并退出武装态；
    * 测距定型后保留在图上供复盘读数，支持自由缩放与平移；仅由 `Esc`、`CancelMeasure()`、再次激活工具/测距、或点击图内空白处（未命中右轴、分割线与已有画线）清除。
  * **区间统计与边界口径**：
    * 按 `Start → End` 方向计算 **涨跌额**；仅当 `Start.Value > 0` 时 `HasPercent = true` 并计算百分比（负值附图起点安全置 `false` 显示 `—`）；
    * 扫描闭区间 `[min(i1, i2), max(i1, i2)]` 计算 **振幅**（主图且 `minLow > 0`）、**K 线根数**（`hi - lo + 1`）、**自然时长**（`< 24h` 显示时分、`>= 24h` 显示天数）与 **累计成交量**。
    * 响应式读取与生命周期：`MeasureResult()` 订阅 `measure.revision`（或复用 `drawing.revision`），保持 `Chart.View()` 零新增节点；`SetSeries`、`SetData` 或目标窗格被移除时自动清空；`PrependHistory` 与缩放保留时间戳锚点并重算。
  * **渲染与卡片防越界**：在 `drawOverlays` 与 `panLayer` 中渲染半透明选区（上涨 `Rising`、下跌 `Falling`，Alpha `0.14`）、中轴虚线及多行统计卡片；卡片按 `MeasureText` 计算尺寸并夹紧在当前窗格安全区内，绝不遮挡价轴、时间轴或邻窗。
* **验收**：正向/反向/负值起点/单根/跨周末均无 NaN；缩放、拖动条带、前插历史与对数/百分比轴下选区锚定稳定且卡片不越界；闲置时零额外节点。

### 第 3 批：画线视觉增强、3 种新工具与单线样式/锁定/隐藏

* **涉及文件**：`overlays.go`、`render_overlays.go`、`v05_drawings_test.go`（新增）
* **实现要点**：
  * **严格校验与深拷贝**：
    * `validatesDrawing` 补齐约束：单点工具（`HorizontalLine / VerticalLine / HorizontalRay / TextAnnotation`）要求 `End == nil && Third == nil`；两点工具要求 `End != nil && Third == nil && Start != *End`；三点工具（`ParallelChannel`）要求 `End != nil && Third != nil && Start != *End` 且三点同窗格；`TextAnnotation` 要求 `utf8.RuneCountInString(Text) <= 120 && !hasControlRune(Text)`，非文本形态要求 `Text == ""`；`Style != nil` 时校验 `LineWidth ∈ [0, 12]`、`FillAlpha ∈ [0, 1]` 且有限。
    * `cloneDrawing` 同步深拷贝 `End`、`Third`、`Style`。
  * **矩形与斐波那契视觉增强（防离屏畸变）**：
    * `Rectangle`：先将矩形与 `[0, w] × [axis.Top, axis.Bottom]` 做 AABB 求交裁剪，再以 `FillColor`（缺省线色）+ `FillAlpha`（缺省 `0.12`）填充，最后描边四框。
    * `FibonacciRetracement`：相邻回撤带交替淡色填充（缺省 Alpha `0.06`）；各档位价位由原始 `Start.Value / End.Value` 计算（线性/百分比模式为 $v_0 + (v_1 - v_0)\cdot r$，对数模式且两者均 $>0$ 时为 $10^{\log_{10} v_0 + (\log_{10} v_1 - \log_{10} v_0)\cdot r}$），再用 `scale.Y` 投影；宽度 $> 96\text{ pt}$ 时同时标注百分比与 `c.axisPriceLabel` 价位，宽度 `48–96 pt` 回落为仅显示百分比。
  * **3 种新工具**：
    * **`HorizontalRay`（水平射线）**：1 点锚定，自 `Start.X` 向右水平延伸至 `f.geometry.Width`；支持端点句柄（调起点时间与价格）与整线垂直拖动。
    * **`ParallelChannel`（平行通道）**：3 点工具（`drawingState` 增加 `second *DataPoint`，平移期间保留已确认的前 1/2 个锚点；`overlayUsesPane` 同步检查 `second`，`CancelDrawing` 同步清零 `second` 与 `draft`）。屏幕偏移口径：当 $x_1 \neq x_2$ 时以基准线在 $x_3$ 处的纵坐标差 $\Delta y = y_3 - (y_1 + \frac{y_2-y_1}{x_2-x_1}(x_3-x_1))$ 构造平行边与中轨；当 $x_1 = x_2$ 时退化为水平偏移 $\Delta x = x_3 - x_1$ 防除零。整通道平移（`handle == 0`）对 `Start / End / Third` 三点同步采用像素位移反算（`scale.ValueAt(scale.Y(orig) + dy)`），杜绝对数轴拖动时通道宽度畸变；填充使用栈上定长 `[12]PlotPoint` 执行 Sutherland-Hodgman 四边裁剪（零堆分配、防 `±1e12` 离屏畸变）；绘制两条平行边界与虚线中轨，命中支持 3 个端点句柄（`1 / 2 / 3`，其中 `3` 位于 `Third` 点）与整通道平移。
    * **`TextAnnotation`（价格/文字标注）**：1 点锚定（`BeginDrawing(TextAnnotation)` 合法且等价于 `BeginTextDrawing("")`），绘制圆角背景标签（空 `Text` 自动回落展示 `c.axisPriceLabel` 锚点价位）。在 `drawingState` 维护轻量 `textBoxes map[string]textBoxRect`：每次 `paintDrawings` 用 `d.MeasureText` 实测宽高后回写，`hitDrawing` 优先查表（首帧前按 ASCII `6.5 pt` / 非 ASCII `11.5 pt` + 左右 `10 pt` 内边距兜底），确保中英文标注外框命中精准。
  * **单线样式、锁定与隐藏**：
    * `Hidden == true`：跳过绘制与命中，`SetDrawingHidden` 与 `UpdateDrawingStyle` 将 `Hidden` 设为 `true` 时若为当前选中项均自动清选；
    * `Locked == true`：允许选中、解锁（`SetDrawingLocked(id, false)`）、切换显隐及 `RestoreDrawings` 整体替换，但禁止画布拖拽编辑与删除（`DeleteSelectedDrawing / RemoveDrawing` 返回 `false`）。
* **验收**：旧版 `v1` JSON 文件无损反序列化；3 种新工具在缩放、前插、窗口 resize 及对数轴下锚点与命中精准；锁定不可拖不可删、隐藏不可见不可点选；3 点工具放置前两点期间拖动平移不丢锚点；离屏多边形填充无 `float32` 畸变。

### 第 4 批：画线撤销 / 重做（Undo / Redo）

* **涉及文件**：`drawing_history.go`（新增）、`overlays.go`、`panes.go`、`chart.go`、`v05_undo_redo_test.go`（新增）
* **实现要点**：
  * **有界历史栈**：在 `drawingState` 维护 `undoStack` 与 `redoStack`（上限 `100` 步，超限淘汰最旧条目），每步保存深拷贝的 `[]Drawing` 与 `selected`。
  * **精准入栈与合并边界**：
    * 新增、删除、样式/文本/锁定/隐藏修改、`RestoreDrawings` 在变更前压栈并清空 `redoStack`；若 `SetDrawingLocked / SetDrawingHidden / UpdateDrawingStyle / UpdateDrawingText` 目标值未变化，作为 no-op 不压栈；
    * 拖拽合并为单步：`dragDrawing` 仅在 `GestureEnded` 且最终结果与 `d.orig` 确实变化时压入 1 步；`GestureCancelled` 回滚不入栈；
    * `UndoDrawing / RedoDrawing` 执行前先取消任何进行中的画线草稿（`tool / start / second / draft`）或拖拽，且不受 `Locked` 限制（误锁定后可直接 `Ctrl+Z` 撤销）。
  * **生命周期与删窗格一致性**：
    * 切换 `Series` 时清空历史栈；同序列 `SetData / PrependHistory / UpdateBar` 保留历史栈；
    * `RemovePane(id)` 成功移除自定义窗格时，同步调用 `pruneDrawingHistoryForPane(id)` 清理历史栈中引用该窗格的画线并去重相邻空快照，杜绝撤销“复活”已删除窗格上的非法画线。
  * **快捷键绑定**：`chart.go` 的 `OnKeyDown` 用 `strings.ToLower(e.Key)` 匹配 `Ctrl/Meta+Z`（`UndoDrawing`）与 `Ctrl/Meta+Y` / `Ctrl/Meta+Shift+Z`（`RedoDrawing`）。
* **验收**：覆盖新增、拖拽、端点编辑、样式修改、锁定、删除与清空后的连续撤销/重做；超过 100 步正确淘汰；删除自定义窗格后再按 `Ctrl+Z` 不会复活失效窗格画线；切换 `Series` 自动清空。

### 第 5 批：工作台接入、微基准、文档同步与双场景实机验收

* **涉及文件**：`examples/workstation/main.go`、`examples/workstation/chrome.go`、`examples/workstation/skins_test.go`、`render_benchmark_test.go`、`docs/INTEGRATION.md`、`docs/COMPATIBILITY.md`、`docs/PERFORMANCE.md`、`README.md`
* **实现要点**：
  * **四套中文皮肤工作台接入**：
    * 左侧可滚动画线栏（`obsidian` & `studio`）与 `terminal` 第二层命令栏新增 **平行通道 (`C`)**、**水平射线 (`E`)**、**标注 (`N`)**、**波段测距 (`M`)**；
    * `studio`（复盘）右侧检视面板「画线管理」卡片与 `terminal` 命令栏新增：`磁铁(关/弱/强)` (`G`)、`撤销` (`Ctrl+Z`)、`重做` (`Ctrl+Y`)，以及单条画线的快捷 **`锁` / `隐` / `色` / `虚`** 切换控件；
    * `paper` 皮肤底部浮动坞放宽宽度并支持两行自适应；工作台 `OnKeyDown` 在 `Ctrl / Meta / Alt` 按下时放行组合键不误触单字母工具；`skins_test.go` 补充 `1190×760` 下四套皮肤布局与新增控件测试。
  * **专项微基准与文档**：
    * 在 `render_benchmark_test.go` 新增 `BenchmarkOverlaysPaint100`（100 条含填充矩形、斐波那契、平行通道与文字标注的复合画线单帧录制耗时与分配）。
    * 同步更新 `docs/INTEGRATION.md`、`docs/COMPATIBILITY.md`、`README.md`，并在 Windows 11 实机复跑 `scripts/run_winbench.ps1` 后将 `v0.5.0` 3+3 轮成绩归档至 `docs/PERFORMANCE.md`。

---

## 四、验收标准与边界

1. **自动化与 CI**：`gofmt -l .`、`go test ./...`、`go test -race ./...`、`go vet ./...` 及 GitHub Actions（`linux` + `windows`）全绿；`v05_*_test.go` 与 `BenchmarkOverlaysPaint100` 全部通过。
2. **Windows 11 实机压测门禁**：同机器 150% DPI / 60 Hz、1280×720 逻辑点、10 万根历史、250 根真实可见，复跑 `scripts/run_winbench.ps1`（`baseline` + `features` 各 3 轮）全项 `PASS`：首帧 $\le 2000\text{ ms}$，拖动/悬停/10 Hz P95 $\le 33.3\text{ ms}$，回收后 Go 堆 $\le 35\text{ MB}$。另在实机工作台手工核验 4 套皮肤的布局无重叠及磁铁吸附、波段测距、3 种新画线、锁定隐藏与撤销重做。
3. **本轮明确不做**：多图表联动控制器 `SyncGroup`、Tooltip 固定顶部条模式切换、PNG 快照导出与独立外部宿主 `v1.0.0` API 冻结（留给 `v0.6.0 → v1.0.0`）。