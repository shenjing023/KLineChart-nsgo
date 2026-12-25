# KLineChart-nsgo 架构与边界缺陷实施计划

目标是让离屏追加、联动、画线和指标计算在不同操作顺序下保持一致，修复工作台可复现的操作错误，并把性能实验与正确性修复分开验收。保留现有包边界、单线程图表模型、十层画布、`OverlayDocument` v2 和 Go 模块路径。

依据为[独立复核修订稿](../archive/ARCHITECTURE-BOUNDARY-REVIEW-2026-12-25.md)，代码基线为 `main@e8a31ecf3252ba411472497465093bd91d536a33`。下列 PR 编号为计划内编号。所有复选框均待执行。每个 PR 独立提交回归用例、修复和必要的契约变更，按下列顺序合入。性能实验不占用修复批次。

## 一、依赖与交付顺序

| 批次 | 建议合入顺序 | 从主干独立起步 | 需等待的前置工作 | 批次验收 |
| --- | --- | --- | --- | --- |
| 1　数据和写入边界 | PR01 → PR02 → PR03 → PR04 | PR01、PR02、PR04 | PR03 依赖 PR02，共用联动状态 | 历史浏览不丢柱，远程光标不丢失，非法插件写入无副作用 |
| 2　交互状态 | PR05 → PR06 → PR07 → PR08 → PR09 | PR06 | PR05 依赖 PR04。PR07 依赖 PR05、PR06。PR08 依赖 PR05、PR06。PR09 依赖 PR08 | 拖动、中断、命中、悬停、落点和框选可连续操作 |
| 3　显示、计算与宿主 | PR10 → PR11 → PR12 → PR13 → PR14 → PR15 → PR16 | PR10、PR12、PR13、PR15 | PR11 依赖 PR10。PR14 依赖 PR04、PR08。PR16 依赖 PR05、PR14 | 图文位置、像素和读数正确，外部插件与工作台行为一致 |
| 4　图例和文档 | PR17 → PR18 | PR17 | PR18 依赖 PR01 至 PR17 | 图例顺序和显示内容稳定，公开示例可运行，完整候选通过终验 |

表内箭头表示建议的合入次序，前置工作列说明实际依赖。独立项可在不同工作树提前开发。PR02/03 共用 `sync.go`，PR04/05/07/08/09 共用 `hsm.go`，PR10/11 共用 `passes.go`，按表串行。共用测试文件或规范时按各自章节合并，同时复跑相邻任务。独立分支合入前更新到当时的主干，再做最后一次对照。

**交互评审**　PR02 至 PR09、PR14、PR16 在合入前向项目负责人提交操作步骤、修复前后录像或事件记录和回归结果，确认行为。PR01、PR10、PR11 另附相同数据和视窗下的前后图。PR12 明示节点命名兼容性影响。计划不包含发布、打标签或远程推送。

### 启动检查

- [ ] 记录主干和候选的提交 SHA、Git 树、Go、NSGo、操作系统、CPU、DPI 与已知失败。检查 [CI](../../.github/workflows/ci.yml)、[模块边界](../rules/interfaces-and-boundaries.md)、[数据契约](../rules/data-and-extensions.md) 和[渲染规范](../rules/render-and-performance.md)。
- [ ] 从目标提交创建仓库外的干净 Git 工作树，保留原工作区中的审查资料及 `_repo_export`。该导出目录会被文档链接测试递归读取。禁止通过删资料、放宽测试或忽略新失败取得绿灯。仅做源码测试时可用 `git archive`，正式压测使用有 Git 元数据的干净检出。
- [ ] 先跑第七节的主模块和外部宿主测试。按任务建立最小复现，在修复前记录实际失败断言及正常对照。新测例使用固定数据、真实内核和 NSGo 无窗口驱动，避免依赖临时目录、Mock、网络或休眠计时。
- [ ] 需要工作台暂未提供的数据组合时，使用仓库外的临时 Go 宿主，以 `replace` 指向待测检出，只调用公开 API。记录数据生成参数和事件顺序。图表方法在引擎线程调用，异步更新经 `Scope.Post` 回投。分屏动态创建图表沿用 `core.Untracked`。

### 每项验证的统一口径

**自动验证**　每项列出的测试文件为现有文件或明确标注的新文件。先让新增缺陷用例在基线失败，再让候选通过，同时跑所在包完整测试。效率项在基线记录原始开销，文档项记录旧示例的编译或链接错误。禁止把绘制指令总数、内存地址等偶然细节当作唯一行为断言。

**实际运行**　交互与绘制走 Windows 原生工作台或上述最小宿主。纯计算用独立模块从公开接口读回结果，记录输入、输出或错误。每项附可复跑步骤和实际结果。静态截图不替代动态操作。

**性能**　先在该 PR 对照的干净主干上测量，再以相同输入、编译参数和硬件测候选。每项下方给出探针和失败条件。涉及耗时的微基准按 A、B、B、A 顺序交替三组，每侧六次，记录 `ns/op`、`B/op` 和 `allocs/op`。建议以中位耗时增加超过 5% 作为本计划的复测线，复测仍超过 5% 时暂停该项并定位原因。此线是本次工程建议，项目正式阈值见第七节。新增探针须能在两侧用同一份测试代码运行。已有缺陷会跳过实际工作的场景，改用完成相同工作的正常对照，单独记录修复的必要开销。

**证据和回退**　每项记录基线、候选、命令、失败样本、通过结果和证据目录。每个 PR 的自动、实际运行和性能三项都通过后才勾选完成。任一项失败，先隔离该 PR，保留复现用例和原始结果。已合入时按依赖逆序回退相关提交，复跑对应批次和受影响的下游。不要重置共享分支或覆盖用户文件。

## 二、第一批　数据和写入边界

### PR01　P1-09　旧末根从尾层切回底图

- [ ] 从主干开始。修改 [chart.go](../../chart.go#L449)、[historical_regression_test.go](../../historical_regression_test.go#L77) 和 [render_regression_test.go](../../render_regression_test.go#L115)。
- [ ] 只在成功追加且原拟离屏早退时，对照新旧数据长度和同一视窗的 [ComputeTailRegion](../../internal/render/state.go#L152)。旧尾区有效而新尾区失效时走现有完整刷新路径。两次均无尾区时维持原早退。同柱替换、跟随、全景及条带已有路径保持独立。
- [ ] 自动验证。900 × 400、300 根、右侧留白 20，分别平移 −20、−21、−100 根。给索引 299 的量柱唯一颜色，追加后核对旧末根、蜡烛和连线与同视窗完整重绘一致。组合最新价、图例和固定提示框开关。
- [ ] 实际运行。在宿主停留于 `[217,300)` 后连续追加两根，旧末根始终可见，价格标签更新，视窗不跳。回到最新后恢复跟随。
- [ ] 性能。观察 `-plot` 的 Drawing 更新次数。仅交接的第一根允许一次底图重录，第二根与深历史对照均为零。`BenchmarkTailUpdate/MACD/same_range` 适用统一复测线。

### PR02　P1-04　联动范围越界定位

- [ ] 从主干开始。修改 [sync.go](../../sync.go#L360)、[sync_test.go](../../sync_test.go)、[数据与扩展规范](../rules/data-and-extensions.md) 及 [API 稳定性清单](../API-STABILITY.md) 的联动条款。
- [ ] 保留同周期全景的既有语义。在普通区间映射中优先识别完全左越界或右越界，分别用 `CenterHistorical` 定位首根或末根，保持正常柱距。其余交给原有部分重叠、单点和跨周期可读性逻辑。
- [ ] 自动验证。两图各 300 根、时间完全错开，覆盖前后两个方向、恰好等于首末时间、部分重叠、空图、全景和粗细周期。普通缩放下由末端移至首端时可见根数允许一根舍入差。
- [ ] 实际运行。分屏开启时间联动，将主图拖到副图历史起点之前再拖回。副图贴近首根，保留柱距，重新重叠后恢复范围联动。
- [ ] 性能。记录一次广播导致的每个目标图视窗提交数，不超过一次。重复发送相同区间时底图新增录制为零。保留已有平移节流与禁止回播逻辑。

### PR03　P1-05　保留远程光标的完整时间区间

- [ ] 等 PR02。修改 [sync.go](../../sync.go#L237)、[chart.go](../../chart.go#L391)、[sync_test.go](../../sync_test.go) 和 PR02 的联动条款。
- [ ] 接收端同时保存来源、有效标志和半开区间 `[startTS,endTS)`。刷新使用原右界，同起点新右界也要覆盖保存。集中处理未命中、解绑、禁用、换序列和销毁时的清理，保留本地图表自身的最新柱右界配置语义。
- [ ] 自动验证。日线 00:00 对齐小时线 09:30，分开验证前插、追加、尺寸变化和同起点新右界。补休市间隔、刚好触及右开边界、末根未知周期、来源销毁及重新加入。
- [ ] 实际运行。宿主关闭时间范围同步，仅开光标联动。悬停日线期间向目标图追加和前插数据后改变窗口大小，确认目标柱时间正确，移出或解绑后消失。
- [ ] 性能。用已有 `TestSyncGroupZeroBaseRerecordAndCrossIntervalClamp` 加八图对照。纯光标广播时每张目标图底图重录均为零。数据和布局本身需要的重录分开统计。

### PR04　P2-02 提升为 P1　阻止插件跨窗格和跨轴写入

- [ ] 从主干开始。修改 [overlay.go](../../internal/interact/overlay.go#L549)、[hsm.go](../../internal/interact/hsm.go#L754)、[interact_test.go](../../internal/interact/interact_test.go)、[独立宿主插件测试](../../examples/external-host/main_test.go#L248) 和 `docs/API-STABILITY.md`、`docs/rules/data-and-extensions.md`。
- [ ] 复用既有归一化校验，把更新、拖动预览和最终提交的 ID、种类、窗格及轴与拖动起始对象比较。非法结果不得写入预览或撤销栈。先合法再非法时，明确回滚该次拖动并吸收余下事件，避免松手提交旧预览。保留空轴与默认轴等价。
- [ ] 自动验证。注册真实自定义插件，分别改变窗格、轴、ID、类型，验证拖动中及松手后的快照、撤销与重做可用性。合法拖动仍只生成一步历史。
- [ ] 实际运行。外部宿主在双轴价格图和成交量窗格间拖动插件，检查预览无迁移。保存、恢复后归属不变，合法拖动可撤销、重做。
- [ ] 性能。连续移动 100 次，撤销记录在松手前增加零条，合法松手增加一条，非法拖动增加零条。用 `BenchmarkDiagnosticOverlays512/plugin_mixed` 检查插件命中路径未被拖动校验拖慢。

## 三、第二批　交互状态

### PR05　P1-02　按下、移动与松手配对

- [ ] 等 PR04。修改 [hsm.go](../../internal/interact/hsm.go#L582)、[interact_test.go](../../internal/interact/interact_test.go#L112)、[interact_regression_test.go](../../interact_regression_test.go)。核对 [view.go](../../view.go#L362) 传递的左键状态。
- [ ] 只有本图接收按下且左键仍按住时才允许起拖。活动手势丢键时通过 `rollbackGestureInto` 结束平移、恢复比例尺或预览、移除参考线和磁吸。清理旧按下目标。迟到或无配对的松手不得执行点击，下一次新按下可正常开始。保留 Esc、工具切换、失焦和 `GestureConsumed` 的事件顺序。
- [ ] 自动验证。对平移、画线、轴缩放、分隔条、框选五种手势分别输入丢键移动、迟到松手、失焦、重新按下。另测外部按住进入、按下后未越阈值丢键、正常单击和双击。
- [ ] 实际运行。拖出窗口后松手再移回，另做 Alt+Tab 与 Esc 中断。画面不再随空闲移动变化，未提交的画线和窗格尺寸恢复，下一次点击只执行一次。
- [ ] 性能。`BenchmarkPanSlabReuse/MACD/reuse` 对照重建分支，条带范围内普通平移新增底图重录为零。单次中断的 `PanFinished` 最多一次。

### PR06　P1-03　按屏幕几何命中可见画线

- [ ] 从主干开始。修改 [hit.go](../../internal/interact/hit.go#L97)、[hit_cache.go](../../internal/interact/hit_cache.go#L189)、[interact_test.go](../../internal/interact/interact_test.go#L483) 和 [diagnostics_benchmark_test.go](../../diagnostics_benchmark_test.go#L291)。
- [ ] 从冷、热路径同时移除会误排可见几何的锚点时间筛选。已有保守包围盒只排除必定未命中的点，文本和插件走实际测量与精确判断。保留逆序、手柄优先和锁定阻挡。首击继续按需计算。
- [ ] 自动验证。构造左缘可见文字、通道派生边、半径覆盖边界的手柄和未来锚点。直接以预期 ID 和手柄号断言，再比较首次、重复、平移、缩放及前插后的结果。避免仅比较共享同一过滤条件的两条实现。
- [ ] 实际运行。把文字锚点拖出左边界一根，从仍显示的文字框内选中并移动。对通道、重叠与锁定图形重复，空白处不得误选。
- [ ] 性能。比较 `BenchmarkDiagnosticOverlays512` 的 `first_hit`、`cold_burst_10`、`blank_miss`、`hittest_512` 和 `plugin_mixed`。正确命中场景应用统一复测线，稳态命中不得新增堆分配。若退化，限于优化保守几何判断。

### PR07　P1-06　分离持久样式与悬停反馈

- [ ] 等 PR05、PR06。修改 [hit.go](../../internal/interact/hit.go#L190)、[builtins.go](../../internal/interact/builtins.go)、[hsm.go](../../internal/interact/hsm.go)、[chart.go](../../chart.go#L245)、[overlays_api.go](../../overlays_api.go#L288)、[view.go](../../view.go#L653) 和 `render_regression_test.go`、`interact_regression_test.go`。涉及窗格清理时检查 `panes_api.go`。
- [ ] 持久层忽略悬停，保留选中态。内置图形的瞬态层只画强调轮廓及必要手柄，避免再次合成填充与文字背景。保留插件原有回调和导出语义。覆盖层集合变化时核验当前目标，清除失效引用或刷新已改变的目标。键盘和公开方法使用同一规则。
- [ ] 自动验证。悬停半透明矩形时更新末根标记，移开后比较初始像素。分别触发更新、删除、隐藏、清空、撤销、重做、恢复和窗格清理，验旧指令移除。对同 ID 新几何及外部插件补用例。
- [ ] 实际运行。悬停矩形、通道、文字并触发实时更新，再删除悬停对象。填充不变深，移开后轮廓恢复，删除后画面无残留，PNG 不带悬停样式。
- [ ] 性能。单独移入移出时 `-plot` 与 `-drawings` 均零重录，内置半透明区域额外填充次数为零。`paint_512` 与 `paint_plugin_mixed` 适用统一复测线。

### PR08　P1-07　草稿拖动不得误落点

- [ ] 等 PR05、PR06。修改 [hsm.go](../../internal/interact/hsm.go#L678)、[interact_test.go](../../internal/interact/interact_test.go#L74) 和 `interact_regression_test.go`。
- [ ] 画线或测距工具在绘图区、图形本体或手柄按下并移动至少 6 逻辑点后转为平移，抑制本次落点，保留已有草稿。排除轴、分隔条和 `HitNone`。空闲工具下锁定画线的策略另议。
- [ ] 自动验证。分别移动 5、6、45 逻辑点。前者保持单击，后两者平移且不增加锚点。随后在新位置单击完成下一点，原锚点的时间和值不变。
- [ ] 实际运行。工作台绘制趋势线第一点，在已有矩形上按住拖动寻找第二点，松手仍为草稿，再单击完成。测距重复相同步骤。
- [ ] 性能。单次拖动新增已提交画线和撤销记录均为零。对照普通平移，记录条带复用期的底图重录，要求为零。

### PR09　P1-08　框选跨留白时保留有效数据段

- [ ] 等 PR08。修改 [hsm.go](../../internal/interact/hsm.go#L867)、[interact_test.go](../../internal/interact/interact_test.go)、`interact_regression_test.go` 和 `docs/API-STABILITY.md`、`docs/rules/data-and-extensions.md`。
- [ ] 先排序并截取绘图区内的横向范围，保留最小 8 逻辑点宽度。利用 [PickUnclamped](../../internal/scene/viewport.go#L338) 或等价的未截断槽位求与可见真实区间的交集，再把闭区间交给 `FocusRange`。处理右侧开边界，空数据、纯留白或少于两根时不缩放。
- [ ] 自动验证。200 根、留白 20，右端落入槽位 204 时保留至索引 199。覆盖反向、左侧空白、越过窗口、单根、全景和空图。
- [ ] 实际运行。在工作台从实体柱向右拖入留白再反向重复，检查两次缩放到同一区间。纯留白操作结束后工具正常退出。
- [ ] 性能。记录一次完整框选的 `FocusRange` 请求数，有效一次、无效零次。移动选框期间底图零重录。

## 四、第三批　显示、计算与宿主

### PR10　P1-01　按目标窗格布局标记

- [ ] 从主干开始。修改 [passes.go](../../internal/render/passes.go#L1190)、[render_test.go](../../internal/render/render_test.go)、`render_regression_test.go`、`export_test.go` 和 `docs/API-STABILITY.md`、`docs/rules/data-and-extensions.md`。
- [ ] 主图默认轴保留 High/Low 锚定。成交量默认轴分别参考量柱顶端和零基线。其他轴缺少标记专属数值时，建议从目标轴上缘或下缘向内布局。统一计算图形、文字偏移和堆叠的总边界。空间不足时优先保留图形，纯文字标记保留可读文字，避免把多个中心挤到同一像素。
- [ ] 自动验证。价格约 100、左轴 4000 至 4500、MACD 约 −2 至 2，分别测上下标记、纯文字、同柱堆叠和窄窗格。另测全景既有聚合语义、双轴同柱及全量程前后相等。
- [ ] 实际运行。工作台检查量柱，临时宿主检查双轴与 MACD，比较普通窗口和 PNG。窄窗格恢复高度后应恢复完整图文，不能改写原始标记。
- [ ] 性能。用 `BenchmarkDiagnosticPanoramic100K` 和 0、4096 个标记的同视窗对照。零标记时额外绘制指令为零，有标记时按统一复测线检查。

### PR11　P2-01　空心柱描边对齐

- [ ] 等 PR10。修改 [蜡烛](../../internal/render/passes.go#L648)与[量柱](../../internal/render/passes.go#L888)生成逻辑、`internal/render/render_test.go`、`render_regression_test.go`。如需真实几何基准，在 `render_benchmark_test.go` 添加相同样式的录制工况。
- [ ] 设 `pw` 为一个物理像素对应的逻辑宽度。宽或高不超过 `2*pw` 时实心填充，否则描边矩形四边内移 `pw/2`。保留平盘原路径、透明度、绘制顺序和原生合批条件。
- [ ] 自动验证。移植 `v1.0.1` 的 `TestHollowCandleStrokeAlignsToPixelCenters` 行为断言。透明底、完全不透明描边时，边缘内列 Alpha 至少 250，外列为 0。分别覆盖 100%、125%、150%、尾区偏移、窄柱、透明色与自定义量柱。
- [ ] 实际运行。切换空心样式并缩放到极窄柱，检查平盘不消失，末根替换与完整绘制对齐。截取三档 DPI 原生局部图与同倍率 PNG。
- [ ] 性能。对比真实空心样式录制耗时与指令数。保留 `TestHollowStrokeBatchGuard`，250 根普通图不超过 2000 条指令。`BenchmarkHollowRectRecording` 仅用于检查合批开销。

### PR12　P2-03　图表节点 ID 校验

- [ ] 从主干开始。修改 [indicators_api.go](../../indicators_api.go#L313)、`examples/external-host/compute_dag_test.go`、`docs/API-STABILITY.md` 和 `docs/rules/data-and-extensions.md`。先搜索仓内宿主对 `ind:`、`__builtin_` 的注册与引用。
- [ ] `Chart.AddComputeNode` 拒绝空的公开 ID。转换后校验实际写入节点的 ID，拒绝两类保留前缀并返回可由 `errors.Is` 识别的 `ErrIndicator`。仅限制图表直接注册，保留独立引擎、内置注册、合法上游引用的语义。已有占用前缀的宿主先改注册名及依赖引用。
- [ ] 自动验证。覆盖两种注册顺序、`WithID` 后清空字段、普通自定义节点、独立引擎相同名称。失败前后比较旧节点输出、下游读数和指标集合。
- [ ] 实际运行。外部宿主先尝试保留 ID 再装载同名实例，确认前者被拒、后者正常，原图仍能追加更新。以迁移后的名称再接一层计算节点。
- [ ] 性能。用自定义核记录调用次数。非法注册触发的工厂调用、全量计算和底图重录均为零。普通更新沿用原路径。

### PR13　P2-04　均线极端抵消与四条数据路径一致

- [ ] 从主干开始。修改 [primitives.go](../../internal/compute/primitives.go#L34)、[builtins.go](../../internal/compute/builtins.go#L158)、必要时的 [builtins_extra.go](../../internal/compute/builtins_extra.go#L209)、`internal/compute/compute_test.go` 和 `performance_hotspot_test.go`。不改变指标周期与预热规则。
- [ ] 在测试端用 `math/big.Rat` 按实际输入浮点值计算窗口参考值。优先试验分开扣旧与加新、补偿求和并在累计误差可能影响结果时从当前窗口稳定重算。全量和末根使用同一精度标准。清空、NaN、周期重算以及 RSI 连续平盘时同步清理补偿状态。禁止仅修复指定三个数或每步无条件扫描整个窗口。
- [ ] 自动验证。下表每组用全量、历史前插、追加、同柱替换生成同一终态。整数、半整数精确断言，1/3 按正确舍入的参考值核对。补连续 NaN、接近周期重算边界和多周期输入。运行 `TestAllBuiltins5000StepRandomizedDifferential`，维持现有误差标准，核对 MA、VOL-MA、RSI、CCI。
- [ ] 实际运行。独立宿主通过 `NewComputeEngine` 读取同一时间戳的四种结果，再通过图表指标读数核对首个用例。无值区保持无值。
- [ ] 性能。执行 `BenchmarkHeavyDAG100K` 的 `reset_100k`、`prepend_200` 和 `update_tail_replace`。另测长周期普通数据与连续抵消输入，报告重算次数。普通数据每步重扫窗口或持续新增逐点分配均退回重做。

计划阶段用隔离的浮点算例比较了原滚动和、出入值相差超过百万倍时重算、单个补偿项三种方法。首行还通过项目的真实计算引擎复现。其余行用于选择回归样本，需在 Go 实现上复验。

| 周期与输入 | 最后窗口均值 | 选取原因 |
| --- | ---: | --- |
| 2，`[1e18,10,10]` | 10 | 现有全量为 0，增量为 10 |
| 2，`[1e18,1,1e12]` | 500000000000.5 | 严格大于百万倍的条件漏掉边界，结果少 0.5 |
| 3，`[1e18,1,-1e18]` | 1/3 | 普通顺序与逆序求和都可能得到 0，单纯比较两条路径会漏检 |
| 3，`[1e100,1e50,1,0,0]` | 1/3 | 连续移出两个极大值后，试验中的单个补偿项仍得到 0 |

### PR14　A1　公开一致的整图拖动换算

- [ ] 等 PR04、PR08。修改 [内部 OverlayFrame](../../internal/interact/overlay.go#L214)、[默认拖动](../../internal/interact/builtins.go#L136)、[公开适配器](../../overlays_api.go#L81)、[工作台插件](../../examples/workstation/plugin.go#L124)、`internal/interact/interact_test.go`、`examples/external-host/main_test.go` 和 `docs/API-STABILITY.md`、`docs/INTEGRATION.md`、`docs/rules/data-and-extensions.md`。
- [ ] 为值类型增加 `OverlayFrame.DeltaBars(startPt, curPt PlotPoint) int`。内部统一扣除绘图区起点与偏移，使用已有槽位差规则。明确无效坐标返回零。默认拖动和盈亏比框均通过该方法调用 `ShiftAnchor`，移除固定柱距 10。保持 `OverlaySpec` 接口、序列化格式和插件垂直位移语义。
- [ ] 自动验证。相同起止点驱动内置图形和独立宿主插件。覆盖跨一条槽边界但移动不足半柱、同槽移动、反向、非默认缩放、全景、未来留白和历史前插。断言各锚点落到相同时间戳与偏移。
- [ ] 实际运行。工作台将盈亏比框和矩形横移相同槽数，改变缩放后重复，保存再恢复。框宽、相对锚点和未来偏移与预期一致。
- [ ] 性能。以 `testing.AllocsPerRun` 验证有效坐标的单次换算零分配，拖动一次只产生一次撤销。回退时同步回退插件、调用方和方法，避免旧调用方编译失败。

### PR15　A3　节点替换只执行一次全量计算

- [ ] 从主干开始。修改 [dag.go](../../internal/compute/dag.go#L437)、`internal/compute/compute_test.go`、`internal/compute/performance_hotspot_test.go` 和 `examples/external-host/compute_dag_test.go`。
- [ ] 保留规格校验、环检测、下游输出检查和原子替换。更新引用后按拓扑顺序处理一次，活跃且未就绪的上游先物化，替换节点与受影响的活跃下游各算一次，休眠节点保持未就绪。保留添加、启用节点的独立唤醒语义。
- [ ] 自动验证。用实际输出收盘价的自定义核记录全量调用。覆盖链、菱形依赖、唤醒休眠上游、空数据、无关节点、缩减输出和成环失败。结果与新建完整图一致。
- [ ] 实际运行。外部宿主装载数据后替换活跃上游，读取下游，再尝试非法替换并追加行情。旧图持续输出正确读数。
- [ ] 性能。新增 `BenchmarkUpdateNode100K`，仅计时替换。有效替换且有数据时，每个受影响的活跃节点全量回调一次，无关节点零次。错误替换不得重算或重置有效输出。

### PR16　A5　工作台绘图命令与键盘焦点

- [ ] 等 PR05、PR14。只修改工作台的 [main.go](../../examples/workstation/main.go#L108)、[layout.go](../../examples/workstation/layout.go#L127)、[actions.go](../../examples/workstation/actions.go#L470)、`skins_test.go` 和 `main_test.go`。
- [ ] 主图常驻容器绑定 `core.Ref`。画线、测距、框选命令激活后，用 `core.MoveFocusWithin` 将焦点交给工具命令实际操作的主图。通过 `OnKeyWith`、`FocusWithin` 与 `KeyNotEditing` 复用宿主快捷键。Esc、删除、Home、左右键、撤销重做只由图表原处理器消费。保留副图独立焦点和卸载逻辑，不增加根包焦点 API。
- [ ] 自动验证。按钮的真实 `OnPress` 后直接按 Esc，再按 H。四皮肤分别覆盖单图、分屏、关闭副图、切换皮肤、文本编辑与连续撤销。确认绑定未重复注册，副图没有被误切工具。
- [ ] 实际运行。用鼠标选择趋势线后直接按 Esc，不点击画布即可取消。随后 H 激活水平线，绘制两条后 Ctrl+Z 只撤销一条，Ctrl+Y 只恢复一条。检查输入框内快捷键不被抢占。
- [ ] 性能。一次按键同一命令最多执行一次，单纯切换焦点新增底图重录为零。反复开关分屏后执行次数不得增加。

无窗口焦点原型对照中，仅聚焦根容器时 H 生效而 Esc 失效，仅聚焦图表时相反。组合方案已在单图和分屏复现 Esc 后 H 正常。正式改动仍需完成上述四皮肤及输入框验证。

## 五、第四批　图例与接入文档

### PR17　A4　图例复用列表缓冲区

- [ ] 从主干开始。修改 [ui_passes.go](../../internal/render/ui_passes.go#L286) 和 `internal/render/render_test.go`，必要时增加 `internal/render/legends_benchmark_test.go`。
- [ ] 每次图例录制调用 `SeriesInto` 重新填充当前管线的缓冲区，保持模型顺序。避免读取按 Z 序排过的旧值或保留已移除标的引用。保持对比读数现状。
- [ ] 自动验证。先单独录图例，再按底图、图例顺序录制，比较内容、顺序、颜色、隐藏项和缺值。覆盖移除对比序列、切换窗格及无系列。检查旧引用释放。
- [ ] 实际运行。开启多个指标，移动到同柱、跨柱、移出图表后追加实时数据。核对同柱无闪动，跨柱读数与末根回退正确。
- [ ] 性能。新增 `BenchmarkLegends`，预热后仅录制图例，记录分配和耗时。非空系列列表的防御副本分配应消失，同柱光标移动图例重录为零。若分配无改善则撤回缓冲区变更。

### PR18　文档一致性与独立宿主示例

- [ ] 等 PR01 至 PR17。修改 [README](../../README.md#L86)、[接入指南](../INTEGRATION.md#L89)、[目录规范](../rules/directory-and-naming.md#L10)、[数据规范](../rules/data-and-extensions.md#L20)、[API 清单](../API-STABILITY.md) 及 `examples/external-host/main_test.go`。保留原审查材料。
- [ ] 将旧 `internal/chartcore` 和画布清单改为当前模块与十层画布。用 `SetTool`、`SnapshotOverlays`、`RestoreOverlays`、`SetAxisMode`、`TooltipNone` 替换失效示例。说明 v1 文档拒绝、版本 2 的宿主迁移、活跃系列阻止删窗格以及删除成功后的级联清理。核对 PR12、PR14 的 API 变化。
- [ ] 自动验证。把可运行示例放入独立模块的编译和行为测试，校验全部相对链接；历史归档中引用旧符号的说明不做全局替换。
- [ ] 实际运行。按新版指南从独立宿主依次完成加载、指标注册、双轴、插件拖动、保存与恢复、无效文档拒绝、移除窗格和 PNG 导出。校对输出与文档逐项一致。
- [ ] 性能。与 PR17 后的主干对照，产品 Go 文件变更为零，示例运行产生的额外常驻任务为零。最终候选统一执行第七节。

## 六、独立决策与性能实验

以下项目单独记录结果，不作为 PR01 至 PR18 已完成的功能。没有新证据时按默认处理继续推进主线。

| 事项 | 默认处理 | 启动条件与验证 |
| --- | --- | --- |
| P1-07 锁定画线平移 | PR08 保留空闲态已有选择语义 | 如采纳锁定图形上起拖可平移，单独评审短按选中、越阈值平移、锁定对象不动且不穿透。依赖 PR05、PR06、PR08 |
| A4 对比标的读数 | PR17 只复用缓冲区 | 确认精确与向前对齐、缺值、颜色、隐藏和截断规则后，按 [align.go](../../internal/scene/align.go) 与实际绘制值对照。依赖 PR17 |
| P2-04 极端文本坐标 | 保留现有有限值检查 | 若收到可复现的异常或决定扩展健壮性，独立修改 [DrawText](../../internal/raster/raster.go#L431)。用完整对齐和基线后的文字边界裁剪，验证巨大正负坐标不写像素、部分可见文字保留 |
| A2 聚合缓存 | 保留独立缓存 | 独立测冷查询、热复用、多标的与不同尺寸交替导出，记录分桶次数、分配和耗时。现有两个全景基准均预热，需补冷路径。只有重复计算成本可观、候选有稳定收益且旧帧及导出像素不变时才立项。禁止将 [Query 的借用切片](../../internal/data/lod.go#L176)存入已发布快照 |
| P2-05 标题顺序 | 保持当前顺序 | 在关闭图例的真实附图下，对 `BenchmarkRecordPlot250/reuse` 仅改变标题顺序，比较普通、窄窗格和叠加轴的遮挡与像素。收益落入重复测量波动范围则停止。当前 features 已开启图例 |
| P4b 拖动与 GPU | 先做分段诊断 | 按 [ADR-0015](../adr/0015-measured-performance-candidate.md) 执行下列实验。只有同机对照确认 GPU 瓶颈，且保留层改善端到端结果、资源释放和交互均合格时再提出合入方案 |

### 拖动实验顺序

1. 先在未插桩的干净主干上测正式场景。历史两轮中首步有 6/40 超时，其他步骤为 8/273，不能据此将全部慢帧归到 PanSlab 或 GPU。
2. 在独立诊断分支对照 [压测输入循环](../../cmd/winbench/main_windows.go#L650)、[pointerPan](../../chart.go#L780)、[BuildOrReusePanSlab](../../internal/render/state.go#L231) 和 [画布录制](../../view.go#L429)。逐目标保存场景、轮次、周期、原始步号、方向、输入发送与接收、条带状态、各层录制次数和耗时、像素观察时间、漏样及超时。缺少 GPU 计时的部分保留未知。
3. 单独估算观测开销，按首步和其余步骤分组对比。保留所有目标参与正式判定，漏样不得压缩步号。若集中在事件排队、录制或采样，优先解决实测对应阶段。恢复无插桩构建再跑终验。

## 七、批次验证、回退与交付

### 自动检查与构建

在候选检出根目录执行，逐条检查退出码。若将计划入库，一并纳入其引用的独立复核修订稿，避免干净检出后出现失效链接。主模块的 `./...` 不包含独立宿主。工具链按仓库锁定的 Go 1.27.5、NSGo v0.7.0 和 golangci-lint v2.16.0。各批次先运行受影响包，集成后执行完整检查。

```powershell
git rev-parse HEAD
git rev-parse 'HEAD^{tree}'
git status --porcelain --untracked-files=all
go version
go list -m github.com/nsgo-dev/nsgo
golangci-lint version
gofmt -l .
go test -count=1 ./...
go vet ./...
golangci-lint run ./...
go -C examples/external-host test -count=1 ./...
go -C examples/external-host vet ./...
Push-Location examples/external-host
try { golangci-lint run ./... } finally { Pop-Location }
```

格式检查输出应为空。依照 CI 在具备 CGO 工具链的 Linux 环境分别执行以下命令。编制计划时，本机 `CGO_ENABLED=0`，PATH 中未找到 gcc，竞态检测与 Windows 发行构建分开运行。

```sh
go test -race ./...
go -C examples/external-host test -race ./...
go test -count=1 -covermode=atomic -coverprofile=coverage.out ./...
go -C examples/external-host test -count=1 -covermode=atomic -coverprofile=coverage.out ./...
```

Windows x64 发行构建在独立 PowerShell 会话中执行，产物输出到仓库外。下列编译目录每轮新建。

```powershell
$env:GOARCH = 'amd64'
$env:CGO_ENABLED = '0'
$out = Join-Path $env:TEMP ("nsgo-build-" + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $out
go build -o (Join-Path $out 'basic.exe') ./examples/basic
go build -o (Join-Path $out 'workstation.exe') ./examples/workstation
go build -o (Join-Path $out 'winbench.exe') ./cmd/winbench
go -C examples/external-host build -o (Join-Path $out 'external-host.exe') .
```

### 微基准与实机

按 PR 选对应基准，每次只在一侧运行一轮，结果存入该次 SHA 对应的仓库外目录。以下是现有探针。PR15、PR17 的新增探针按各自任务另跑。

```powershell
go test -run '^$' -bench '^Benchmark(TailUpdate|PanSlabReuse|RecordPlot250)$' -benchmem -count=1 .
go test -run '^$' -bench '^BenchmarkDiagnostic(Overlays512|Panoramic100K|PanoramicFullRefresh100K)$' -benchmem -count=1 .
go test -run '^$' -bench '^BenchmarkHeavyDAG100K$' -benchmem -count=1 ./internal/compute
go test -run '^$' -bench '^BenchmarkHollowRectRecording$' -benchmem -count=1 ./internal/render
```

在干净的 Windows 11 x64 物理桌面上按[发布规范](../rules/testing-and-release.md)执行。涉及渲染、交互、计算热路径的集成候选及最终候选均需对应实机记录。同一提交的有效证据可复用。短测仅用于诊断，脚本会覆盖根目录的同名 JSON，短测与正式轮次采用不同检出或提前独立归档。

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.tests.ps1
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1 -RequireOfficial
$shots = Join-Path $env:TEMP ("nsgo-screens-" + [guid]::NewGuid().ToString('N'))
powershell -ExecutionPolicy Bypass -File .\scripts\capture_workstation.ps1 -AllSkins -Scales '100,125,150' -OutDir $shots
```

- [ ] 先确认干净检出、150% DPI、60 Hz、1280 × 720 逻辑点、10 万根历史、250 根可见。默认 baseline 与 features 各三轮，每场景 1 至 3 轮唯一齐全。核对六份 JSON、汇总报告、提交与树、二进制 SHA256、真实显示器、工具链和设备信息。
- [ ] 按 [score](../../cmd/winbench/stats.go#L287) 检查每一轮。首帧 ≤ 2000 ms，回收后 Go 堆 ≤ 35 MB。拖动、悬停、合并三组配对率分别 ≥ 90%，10 Hz 实时配对率 ≥ 95%。四组各自的未舍入 P95 ≤ 33.3 ms、全部目标按时率 ≥ 95%。核对每轮 `official_fixture`、`pass_all` 和汇总 `official`。
- [ ] 核对四种皮肤 × 三档 DPI 的 12 张 PNG 及 12 份同名 JSON，核实截图后恢复原 DPI。另附 PR 所需的动态操作证据。原始 JSON、可执行文件和临时报告留在仓库外。验收完成后按规范将候选 SHA 和结论记入 [PERFORMANCE.md](../PERFORMANCE.md)，保留失败轮次。

### 回退范围

| 触发条件 | 回退与复验 |
| --- | --- |
| 第一批出现丢柱、视窗跳动、远程状态泄漏或越权写入 | 按复现点隔离 PR01、PR02/03 或 PR04。涉及联动共享改动时先回退 PR03。重跑深历史、边界追加、跨周期和插件快照用例 |
| 第二批出现误提交、粘连、命中退化或重录 | 保留原事件序列，优先回退最下游 PR。恢复原图层或手势路径后复跑整段按下、移动、中断和松手 |
| 第三批出现数值误差、兼容性破坏或重复命令 | 按 PR 回退对应计算、宿主或绘制改动。公开方法、调用方、示例和契约同步处理。保留精度反例，禁止通过放宽容差消除失败 |
| 第四批或实机终验失败 | 图例退化单独撤回 PR17。文档示例不符时修正文档并复跑独立模块。实机超标时冻结候选并按批次二分复测，换 SHA 后重新验收 |

### 计划编制时的验证状态

在基线的干净源码归档中，主模块和独立宿主的 `go test -count=1 ./...` 已通过。上述现有微基准用 `-benchtime=1x` 验证了入口和工况。该运行只检查可执行性。修复后的自动回归、耗时对照、交互评审、正式六轮实机及原生截图均待实施阶段执行。
