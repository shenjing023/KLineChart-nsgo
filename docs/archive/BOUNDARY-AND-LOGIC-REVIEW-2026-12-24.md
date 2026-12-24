# KLineChart-nsgo 边界条件与逻辑审核报告

审核目标是定位导致行情读数错误、画线丢失、交互失效、导出异常和验收误判的输入与操作顺序。

| 项目 | 记录 |
| --- | --- |
| 审核日期 | 2026-12-24 |
| 代码基线 | `974dcdc50995eaae4a41df511af1f0fbd552b76f` |
| 运行环境 | Windows amd64，Go 1.27.5，NSGo v0.7.0 |
| 审核范围 | 图表公开接口、数据存储与计算、坐标与联动、交互与持久化、渲染与导出、工作台示例、WinBench 判定逻辑 |
| 处理状态 | 已完成审查与定向复现，修复建议待实施 |

## 结论与优先级

本次按触发条件和可观察后果归纳出 **50 项问题**。另列 6 项数值边界、契约差异和静态检查发现。以下优先级用于安排修复顺序。

| 优先级 | 编号 | 数量 | 影响 |
| --- | --- | ---: | --- |
| P0 | [01 至 02](#导出故障) | 2 | PNG 导出发生切片越界或长时间阻塞。 |
| P1 | [03 至 12](#行情计算与坐标) | 10 | 指标沿用旧标的数据，全景图错误聚合，可见新柱未刷新，时间和价格读数错位。 |
| P1 | [13 至 20](#画线数据与持久化) | 8 | 画线丢失、跨标的误写、撤销历史损坏，保存后的文件无法读取。 |
| P2 | [21 至 38](#交互联动与视窗) | 18 | 锁定、键盘、手势、联动、分页和坐标反查行为异常。 |
| P2 | [39 至 50](#绘制扩展与验收) | 12 | 导出内容缺失、绘制层过期、指标依赖与注册冲突、验收阈值误判。 |

建议先修复导出裁剪，再处理序列切换和数据一致性，然后修复画线持久化与撤销重做。优先级基于触发后的影响，未估计用户触发频率。

## 验证与复查

审核时，主模块和独立宿主的原有 `go test -count=1 ./...`、`go vet ./...`、`golangci-lint run ./...` 均通过。格式检查无输出。WinBench 严格判定脚本夹具在同一提交的独立检出中通过。未执行六轮实机性能测量、物理触屏、跨 DPI 或其他操作系统验收。默认环境关闭 CGO 且缺少 GCC，临时 Zig 工具链成功链接后，ThreadSanitizer 启动时分配影子内存失败，竞态检测未完成。

使用真实 Go 引擎、NSGo 无窗口驱动、绘制指令、光栅输出和文件读写。独立复现包中的 `results.txt` 记录 76 个顶层用例，其中 74 个触发断言失败。两个通过的用例分别记录跨周期恢复行为与虚线几何参数。原有测试和独立复现用例分开运行。虚线实际导出在单独进程中限时运行，栈见 `timeout.txt`。多个用例覆盖同一原因，一个用例也可能暴露多项问题。表中按问题分组，用例列省略统一前缀 `TestAudit`。代码位置相对仓库根目录。观察来自本次运行，建议列为修复后的验收条件。

复现包 `KLineChart-audit-974dcdc.zip` 随审核结果单独交付，未纳入仓库。包内包含 6 份 Go 测试文件、运行脚本、原始报告及日志。文件 SHA-256 为 `f444aaa58f48dc83bf99c8089b4f3c93db34ceebcfeff95313403ea6e30feb19`。

解压后在复现包目录运行以下命令，将 `$repo` 设为本地仓库根目录。脚本使用 Go 的 `-overlay` 载入测试，运行时不向仓库写入测试文件。当前版本出现非零退出码符合复现预期。裁剪问题的超时测试独立执行。

```powershell
$repo = 'D:\Tools\KLineChart-nsgo'
powershell -NoProfile -ExecutionPolicy Bypass -File .\run.ps1 -Repo $repo
powershell -NoProfile -ExecutionPolicy Bypass -File .\run.ps1 -Repo $repo -Pattern '^TestAuditComputeChartSeries$'
powershell -NoProfile -ExecutionPolicy Bypass -File .\run.ps1 -Repo $repo -DashTimeout
```

## 导出故障

|编号|触发与结果|代码位置|用例|建议|
|---|---|---|---|---|
|01|末柱添加 4096 个 W 的文本标记，导出 136×140，发生切片越界 panic。光栅器已计算可见起点，但取行切片时仍采用负的原始 X。|[internal/raster/raster.go:354–371](../../internal/raster/raster.go#L354)|ClippedMarker|先算裁剪后目标行起点，再按相对列混色。验证部分出界、完全出界和跨行。|
|02|相邻柱的虚线趋势线取值 100 和 1e12，1280×600 导出产生长约 2.03×10¹³ 像素的线段。3 秒超时，栈停在虚线细分。|[internal/raster/raster.go:569–612](../../internal/raster/raster.go#L569)|Dash|先按当前裁剪矩形截取可见区间，再以已跳过长度计算虚线相位。检查极小步长下循环进度。|

## 行情、计算与坐标

|编号|触发与结果|代码位置|用例|建议|
|---|---|---|---|---|
|03|A 依次为 10、20、30，切换到空的 B，同日追加等量首根 100，VWAP 为 40。EMA、MACD、RSI-Wilder、KDJ、SAR 也沿用旧状态。空序列分支把节点标为就绪。|[internal/compute/dag.go:482–486,613–631](../../internal/compute/dag.go#L482)|ComputeReset、ComputeChartSeries|清空输出时一并重置递推状态。B 的预热和值逐点对照新引擎。|
|04|CCI(14) 输入 10 后接 14 个 10.01，全量为 0，末根追加为 −66.6667。RSI(6) 输入 0.08、0.15 和 7 个 0.09，结果为 0 和 50。滚动残差影响零分母分支。|[internal/compute/primitives.go:53](../../internal/compute/primitives.go#L53)，[internal/compute/builtins_extra.go:239,283,296](../../internal/compute/builtins_extra.go#L239)，[internal/compute/builtins.go:542,578](../../internal/compute/builtins.go#L542)|ComputeFlat|统一平盘窗口的零值判定和重算路径，覆盖前插、替换、追加。|
|05|主序列与对比序列 3000 根均错开 30 秒。AlignExact 在普通模式匹配 0 点，FitAll 却画出 320 点，轴上限由 108.92 变为 1072.62。聚合时只检查桶时间区间。|[internal/scene/align.go:64–79](../../internal/scene/align.go#L64)，[internal/scene/scene.go:813](../../internal/scene/scene.go#L813)，[internal/render/passes.go:1126](../../internal/render/passes.go#L1126)|CompareExact、ComputeAlignment、Align|先按精确时间戳筛选，再聚合匹配点。量程和绘制共用同一组结果。|
|06|3000 根的收盘价均为 100，最高 110、最低 90。全景折线和面积图在 Y≈90 至 403 之间波动。普通模式用收盘价，全景路径取最高最低价。|[internal/render/passes.go:690–705,732–753](../../internal/render/passes.go#L690)|LOD|为折线和面积图单独聚合收盘价，恒定收盘价应为水平线。|
|07|右侧预留 8 柱，往历史平移 1 柱后追加。新柱中心在图内，公开范围已为 [186,301)，画面仍为 [186,300)，最新价和固定信息也未更新。|[chart.go:495–504](../../chart.go#L495)|Append|用追加后的投影判断可见性，单独更新读取末根的图层。|
|08|右侧留白设为 200，尾区左端恰为 0。底图保留旧末柱，等量程修改开盘后仅尾层更新，旧实体仍在底图。|[view.go:397](../../view.go#L397)，[internal/render/passes.go:482](../../internal/render/passes.go#L482)|TailZero|独立传递尾区有效标志，允许合法坐标 0。|
|09|挂载后修改轴模式或手动范围时仍读旧布局。设置 [0,400] 后价格 102 的 Y 仍为 205.985，平移后才变为 335.641。|[panes_api.go:128–149](../../panes_api.go#L128)，[internal/render/state.go:86–97](../../internal/render/state.go#L86)，[internal/scene/scene.go:747](../../internal/scene/scene.go#L747)|IntScale、PercentManual、Axes|轴规格变化时同步更新布局内规格，下一帧的标签、绘制、坐标转换应一致。|
|10|百分比轴设定手动量程后，刷新布局使 Base 变成 0，百分比刻度退回绝对价。手工量程分支跳过基准价采集。|[internal/scene/scene.go:770,844–852](../../internal/scene/scene.go#L770)|IntPercent、PercentManual|独立计算首根收盘价，只跳过自动上下界。|
|11|悬停时前插 40 根分钟线，光标下标仍为 227，读数提前 40 分钟，线中心从指针附近移到 X=85。本地和远程均出现。|[chart.go:429–443](../../chart.go#L429)，[internal/render/ui_passes.go:425](../../internal/render/ui_passes.go#L425)|PrependCursor、SyncPrepend|按时间戳重新定位两类光标，刷新图例和提示。|
|12|已声明末根右开结束时间，源时间超出边界时依然映射到末根 99。反向测试中，00:00 日线明确覆盖当天 09:30，分钟图却找不到首根。|[sync.go:144–163,223–238](../../sync.go#L144)|SyncIntervals、SyncOpen|检查源与目标的有效区间是否相交。覆盖首根前、恰到右界、间隔休市与无可信末端的情况。|

## 画线数据与持久化

|编号|触发与结果|代码位置|用例|建议|
|---|---|---|---|---|
|13|自定义窗格或附加轴仅挂有画线时，删除成功且画线数归零。场景检查只遍历数据系列，随后清理画线及历史。工作台关闭附图也会走此路径。|[panes_api.go:49–56,115–121](../../panes_api.go#L49)，[internal/scene/scene.go:383,456](../../internal/scene/scene.go#L383)，[examples/workstation/actions.go:211–216](../../examples/workstation/actions.go#L211)|Pane|删除前检查画线引用，返回 ErrPane 或 ErrAxis 并保留原状态。|
|14|主图 A、副图 B，清空后再加 A，删除空副图，然后全部撤销再全部重做。出现两个 A，图表自己的快照恢复失败。跨窗格的批命令被整条丢弃。|[internal/interact/overlay.go:320,390,605,622](../../internal/interact/overlay.go#L320)|IntPrune|清理批命令时保留无关子操作，并验证重放后 ID 唯一、快照可恢复。|
|15|拖动 A 时恢复同名画线，值为 105。再切工具，旧手势回滚把新值覆盖为 100。|[overlays_api.go:401–417](../../overlays_api.go#L401)，[internal/interact/hsm.go:404](../../internal/interact/hsm.go#L404)|IntRestoreMidDrag|恢复成功后废弃旧手势。恢复失败时保持原文档和交互现场。|
|16|绘制时鼠标按下，切换标的再释放，旧操作在新标的上创建画线。|[internal/interact/hsm.go:355,906–923](../../internal/interact/hsm.go#L355)|IntSwitch|重置序列时作废未完成的按下事件，释放时核对代次。|
|17|恢复已有 ov-1 的文档后手绘第一条线，新编号仍为 ov-1。写入失败，工具退出，新线消失。|[internal/interact/hsm.go:941–971](../../internal/interact/hsm.go#L941)|IntID|分配未占用的 ID，显式反馈容量或校验失败。|
|18|V2 文档中的 1e101 通过恢复，投影却拒绝这个值。Go 传入 NaN 字号也能覆盖旧状态，随后 JSON 编码失败。|[internal/interact/overlay.go:113,450–479,701](../../internal/interact/overlay.go#L113)，[internal/scene/anchor.go:25](../../internal/scene/anchor.go#L25)|IntDocument|复用同一锚点校验，校验样式的有限性与可表示范围，失败保留旧快照和历史。|
|19|插件 ApplyDrag 返回非法 JSON，预览和重做直接写入，快照无法编码或恢复。重复注册同名内置工具并改变点数要求，也会使旧文档失效。|[internal/interact/hsm.go:760–761,899](../../internal/interact/hsm.go#L760)，[internal/interact/overlay.go:274,517–526](../../internal/interact/overlay.go#L274)|IntPlugin、IntDuplicateKind|在插件返回处验证 ID、点、样式和 Props。禁止静默替换已有种类。|
|20|工作台保存 40 条各含约 14 KB 合法 Props 的画线成功，重新读取报超过 512 KiB。写入可覆盖旧文件。|[examples/workstation/drawings.go:15–54](../../examples/workstation/drawings.go#L15)，[examples/workstation/actions.go:488–497](../../examples/workstation/actions.go#L488)|Save|读写共用大小限制，重命名前验证最终编码体积，超限保留旧文件。|

## 交互、联动与视窗

|编号|触发与结果|代码位置|用例|建议|
|---|---|---|---|---|
|21|工作台选中并锁定画线，工具栏删除按钮仍能删掉它。检视面板对同一操作禁用。|[examples/workstation/toolbar.go:272–305](../../examples/workstation/toolbar.go#L272)，[examples/workstation/actions.go:473](../../examples/workstation/actions.go#L473)，[examples/workstation/layout.go:602](../../examples/workstation/layout.go#L602)|Locked|让用户删除操作共用一次锁定判断。|
|22|拖动 0.8 pt 使水平线从 100 变为 99.9607，未产生撤销记录。|[internal/interact/hsm.go:761,899](../../internal/interact/hsm.go#L761)|IntDrag|低于阈值时还原预览，或根据最终内容是否变化记录一次撤销。|
|23|空图点击绘制可创建时间戳和值均为 0 的锚点。坐标转换失败时返回空结果，调用方继续提交。|[internal/interact/overlay.go:207–216](../../internal/interact/overlay.go#L207)，[internal/interact/hsm.go:940–946](../../internal/interact/hsm.go#L940)|IntNoData|用显式成功标志区分失败与合法的零值数据。|
|24|撤销添加或删除窗格后，选中 ID 指向已消失的画线。重建同名窗格还能看到旧标记。|[overlays_api.go:422–440](../../overlays_api.go#L422)，[panes_api.go:49–57](../../panes_api.go#L49)|IntSelect、IntPane|变更后校验选择和标记引用，并向订阅者发布变化。|
|25|横向滚轮结束，或平移途中切换工具后松手，手势已结束而 PanSlab 仍存在，光标层停止绘制。|[view.go:202–207,356–366,639](../../view.go#L202)，[internal/interact/hsm.go:315,1049](../../internal/interact/hsm.go#L315)|IntWheel、IntToolPan|所有离开平移的路径执行收尾。滚轮要有独立结束条件。|
|26|Windows 无窗口驱动实际给出 escape、backspace、delete。即使显式聚焦，取消和删除仍无效。控制器只匹配首字母大写。|[view.go:367–375](../../view.go#L367)，[internal/interact/hsm.go:1092,1124](../../internal/interact/hsm.go#L1092)|IntKey、IntKeyControl|按 NSGo 键名统一分派，分别测试选中、草稿和焦点转移。|
|27|Shift 拖动使视窗由 [207,300) 平移到 [174,267)，跨度未变。主动框选从已有图形处开始也无效。|[internal/interact/hsm.go:647–671,687](../../internal/interact/hsm.go#L647)，[README.md:9](../../README.md#L9)|ShiftZoom、IntBox|明确框选手势优先级，覆盖普通区域及图形上方。|
|28|测距只点起点就切工具，再进测距首击直接完成旧测量。|[internal/interact/hsm.go:307–344,978–1005](../../internal/interact/hsm.go#L307)|IntMeasure|工具切换时清除未完成测距，区分已完成结果。|
|29|强磁铁模式下按住 Ctrl 仍吸附。弱磁铁距最近价位 14 pt 时未吸附，实现半径 12 pt，接入文档写 16 pt。|[internal/interact/hsm.go:471](../../internal/interact/hsm.go#L471)，[internal/interact/overlay.go:234–237](../../internal/interact/overlay.go#L234)，[docs/INTEGRATION.md:149](../../docs/INTEGRATION.md#L149)|IntCtrl、Weak|按修饰键反转有效模式，统一半径并测试临界值。|
|30|轴拖动中切工具，手动上下界保留。两次按下纵向相距 100 pt 也触发双击复位，代码只判断时间与轴。|[internal/interact/hsm.go:417,616,704](../../internal/interact/hsm.go#L417)，[docs/INTEGRATION.md:136](../../docs/INTEGRATION.md#L136)|IntAxisCancel、AxisDouble|保存拖动前自动或手动状态。双击同时核验距离、时间和是否发生拖动。|
|31|光标移到右侧留白或轴后仍显示原 K 线。|[internal/interact/hsm.go:780–791](../../internal/interact/hsm.go#L780)|CursorWhitespace、IntCursor|未命中时清理旧读数并通知联动图。|
|32|解绑源图后目标图仍显示远程光标。目标图 SetData 后光标已隐藏，SyncedTimestamp 仍返回旧值。|[sync.go:66–84,135–143](../../sync.go#L66)，[chart.go:401–425](../../chart.go#L401)|SyncDetach、SyncPrepend|记录远程来源并在解绑、切换、关闭联动时同步清理。|
|33|源端移动 5 分钟仍落在目标同一根粗周期柱时，远程时间戳变化，cursorRev 保持 3，订阅者不会更新。|[sync.go:135–141,209–220](../../sync.go#L135)|SyncSignal|将源时间戳变化纳入通知条件，保持底图不重录。|
|34|分页阈值设 0，平移至最左端仍触发回调。同步 FailHistory 后，一次横向滚轮触发两次请求。|[history.go:85–100](../../history.go#L85)，[chart.go:789–790](../../chart.go#L789)，[view.go:237](../../view.go#L237)，[internal/interact/hsm.go:1050–1058](../../internal/interact/hsm.go#L1050)，[docs/INTEGRATION.md:123](../../docs/INTEGRATION.md#L123)|Paging|统一触边判断与去重。阈值 0 保留显式请求入口。|
|35|运行时加左轴，视窗缓存宽度仍为 1210，实际图宽 1140，VisibleRange 多报 7 根。|[view.go:313–321](../../view.go#L313)，[panes_api.go:96–112](../../panes_api.go#L96)，[chart.go:516](../../chart.go#L516)|AxisWidth、Viewport|在轴、窗格改变绘图区宽度时同步调整持久视窗。|
|36|ScreenToData 在 X=−10 和左轴区域返回有效 K 线。左轴值 3000 映射后反查得到默认轴 101.79。|[panes_api.go:259–290](../../panes_api.go#L259)|Viewport、Axes|先检查绘图区。明确默认轴反查规则，并提供按目标轴反查的方式。|
|37|对数轴手动上下界设 100 和其后相邻浮点数，设置成功，投影下界失败。两值取对数后相同。|[internal/scene/scene.go:496–517](../../internal/scene/scene.go#L496)，[internal/scene/scale.go:36–58](../../internal/scene/scale.go#L36)|Axes|校验变换后的跨度，拒绝退化范围或采用稳定的相对对数计算。|
|38|量尺从价格 0 到 5，价差 5，百分比显示 0%。起始值为零时比率无定义。|[internal/interact/hsm.go:1179–1184](../../internal/interact/hsm.go#L1179)，[view.go:134–146](../../view.go#L134)|Zero|将百分比缺失与实际 0% 分开显示。|

## 绘制、扩展与验收

|编号|触发与结果|代码位置|用例|建议|
|---|---|---|---|---|
|39|增加左轴后导出 136×140，两侧轴占用超过可用宽度，返回完全透明图，错误为空。|[internal/scene/scene.go:627–630](../../internal/scene/scene.go#L627)，[export.go:43–48,103–112](../../export.go#L43)|SmallExport|校验可用绘图区，无法布局时返回 ErrExport 或使用明确的窄屏布局。|
|40|同柱同侧两个异色标记和一个标记的覆盖面积都为 36 像素。8 色标记连续导出 16 次得到不同图像。圆形与方形相同，二者附文被跳过。|[internal/render/passes.go:1237–1269](../../internal/render/passes.go#L1237)|IntStack、MarkerOrder、Markers|按稳定次序布局堆叠，分别绘制形状和文本。|
|41|普通面积图底图裁剪至 X=1193，尾区从 X=1195 起绘制，出现 2 pt 空隙。|[internal/render/passes.go:690–697](../../internal/render/passes.go#L690)，[view.go:443–451](../../view.go#L443)|AreaGap|以连接点统一裁剪和尾区路径起点，检查不同缩放比例。|
|42|远端两点定义的射线和无限直线只延长固定距离，平移后消失。垂直基线的平行通道移动第三点的 X，导出像素不变。|[internal/interact/builtins.go:236,411–421](../../internal/interact/builtins.go#L236)|Ray、IntRay、IntVerticalChannel|求直线与可见矩形的交点。通道沿基线法向计算偏移。|
|43|悬停命中画线，交互层绘制指令为 0，原画线层也未更新。|[view.go:162–192](../../view.go#L162)，[chart.go:310–315](../../chart.go#L310)|Hover、IntHover|让独立交互层绘制命中轮廓和端点，保持底图不变。|
|44|拖入新低点时最新价应由 Y=144.23 移到 104.50，最新价层仍沿用旧图。|[chart.go:810–818](../../chart.go#L810)，[view.go:522](../../view.go#L522)|PanLastPrice|条带量程变化时同步更新依赖该量程的图层。|
|45|连续平移两次各 1 柱，条带覆盖且线性上下界不变，仅 Base 从 103 变为 102 就重录底图与条带。历史范围 [79,200) 替换屏外第 299 号柱也重录底图。|[internal/render/state.go:174,204](../../internal/render/state.go#L174)，[chart.go:495–504](../../chart.go#L495)|Pan、PanReuse、HistoryReplace|线性轴忽略无关基准，百分比轴拖动中锁定基准。屏外替换区分底图与读取末根的图层。|
|46|休眠上游 A 经 UpdateNode 被 B 引用后，A 和 B 历史值缺失，追加也未补齐。另一路径中，删除被依赖的指标返回成功，随后重加报重复。|[internal/compute/dag.go:335–351,496–504](../../internal/compute/dag.go#L335)，[indicators_api.go:353–363](../../indicators_api.go#L353)|ComputeRewire、ComputeRemoval|按拓扑顺序唤醒上游，删除前先验证依赖，失败保留全部挂载关系。|
|47|宿主抢占内置 VWAP 节点名，结果从正确的 20 变为 30。切换内置线还会移除同名对比序列。无输出的定义可覆盖内置 MA，挂载时才失败。|[indicators_api.go:172,207–244,383](../../indicators_api.go#L172)，[panes_api.go:163](../../panes_api.go#L163)|ComputeCollision、ComputeValidation、ID|隔离内置与宿主 ID，完整校验后再变更注册表。|
|48|非法轴侧、轴模式、对齐模式及计算输入 255 被接收，非法轴模式还清除手工量程。对比序列与指标系列 ID 冲突时 errors.Is 无法匹配公开 ErrSeries。|[internal/scene/scene.go:295,478–491,527](../../internal/scene/scene.go#L295)，[internal/compute/dag.go:190](../../internal/compute/dag.go#L190)，[errors.go:20](../../errors.go#L20)，[panes_api.go:178](../../panes_api.go#L178)|Axes、ComputeValidation、ComputeCollision|统一枚举校验与公开错误映射。失败时保留先前配置。|
|49|工作台前插 48 根后，同一时间戳的模拟对比收盘价由 4112 改为 4239.67。每次只按当前切片从相同初值重新生成。|[examples/workstation/actions.go:86,277–298](../../examples/workstation/actions.go#L86)，[examples/workstation/demo_data.go:152](../../examples/workstation/demo_data.go#L152)|CompareRebase|按完整数据生成一次，显示时按时间戳截取。|
|50|WinBench 先四舍五入再评分，构造 2000.004 ms 和 35.004 MiB 均被判通过。这里验证评分函数，数值来自边界夹具。|[cmd/winbench/main_windows.go:332,614](../../cmd/winbench/main_windows.go#L332)，[cmd/winbench/stats.go:295–302](../../cmd/winbench/stats.go#L295)|Limits|用原始时间和字节数判断阈值，仅在展示时舍入。|

## 其他边界与契约差异

- **极端数值** MA(2) 与 BOLL(2,2) 上轨输入 [1e18,10,10]，全量为 0，末根追加为 10。大值出窗时有效位损失。建议在出现严重抵消时重算窗口。见 `internal/compute/primitives.go:53,145,157` 和 `ComputeFlat`。
- **恢复范围** 相同品种的 1d 文档能覆盖 1m 画线。缺失 overlays 字段的 V2 文档也能清空现有数据。当前公开说明明确拒绝跨品种，未完整规定周期共享和缺失列表。建议区分显式空数组与缺字段，并明确跨周期策略。见 `internal/interact/overlay.go:673–704`、`overlays_api.go:401–412`、`OverlayInterval`、`IntDocument`。
- **重复入组** 同一图表重复加入同一组返回 nil，成员未重复。接入文档写明返回 ErrSync。建议统一幂等约定。见 `sync.go:47–56`、`docs/INTEGRATION.md:275` 和 `DuplicateGroup`。
- **静态检查** README.md 第 9、148 行列出触摸捏合、Home 和方向键。控制器有 OnPinch，根包 View 未接入该方法。键盘分派中未找到 Home 和方向键分支。见 `view.go:323–378`、`internal/interact/hsm.go:1074–1166`、`examples/workstation/layout.go:10–85`。应补原生输入验收。
- **规范版本** README.md 第 11 行与 docs/rules/data-and-extensions.md 第 4 节写 100 步撤销，当前 MaxUndoDepth 为 200。docs/rules/testing-and-release.md 仍提 DrawingDocument v1，当前 API 使用 OverlayDocument v2。审查以 v2 公开接口和真实路径为准。
- **静态检查** 工作台普通回放 update 只追加主图，实时回调也仅更新主图。对比序列由 refreshCompareSeries 单独生成，开启后可随主图新增数据停止延伸。见 `examples/workstation/actions.go:100–114,277–298`、`examples/workstation/main.go:306–316`。

## 回归顺序

1. 对 01、02、39 先用真实图像导出检查可见像素、异常与完成时间。虚线用例保留单独进程超时。
2. 对 03 至 12 同时核对全量和增量、普通和全景、公开读数和绘制结果。每次切换都对照一个从目标状态新建的图表。
3. 对 13 至 24 把“任何已发布快照都可编码、恢复，ID 唯一，失败保留旧值”作为连续操作后的检查条件。
4. 其余问题按输入处理、绘制失效、扩展接口和宿主分组。保留当前十字光标不重录底图的测试。涉及绘制或平移的修复完成后再做项目规定的 Windows 实机验收。
