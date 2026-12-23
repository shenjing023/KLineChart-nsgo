# **KLineChart-nsgo v1.0.0 全面工程升级计划方案（审核修订版）**

# **项目现状与收敛原则**

基于当前 v0.6.0 基线的代码审计，KLineChart-nsgo 已具备扎实的底层工程基础：

* **架构隔离清晰**：`internal/chartcore` 保持纯 Go 零外部依赖隔离。  
* **渲染分层明确**：底图（plot）、实时尾区（tail）、平移保留条带（pan）、画线与标记（drawings）、测距（measure）与十字光标（cursor）分层清晰，避免无关重录。  
* **零 CGO 离屏导出**：内置纯 Go 软件光栅化导出能力（ExportImage / ExportPNG / PreparePNG）。  
* **工程规范完善**：已建立 `AGENTS.md`、`docs/rules/` 与 `docs/adr/` 协作与架构决策体系。

为避免在 v1.0.0 冻结前发生范围膨胀、别名 Bug 与返工，本修订版将升级任务收敛为 **v1.0.0 必做（稳固与定型）** 与 **v1.1+ 演进（深化与提速）** 两档，并确保公开 API 向后兼容与关键节点实机压测闭环。  
---

# **一、 架构解耦与状态机重构（Architecture）**

当前 `chart.go` 中 `Chart` 结构体字段较多，`View()` 方法超过 250 行；交互手势通过硬编码 `if` 链串行路由，工具互斥逻辑散落在 `BeginBoxZoom`、`BeginMeasure`、`BeginDrawing` 各自内部。

| 升级项 | 阶段定位 | 具体改造方案 | 预期收益 |
| :---- | :---- | :---- | :---- |
| 统一手势路由与工具互斥状态机 | v1.0.0 必做 | 将 `View()` 中的事件回调拆分为独立的 `input.go`，以 Responder Chain 模式明确手势优先级（Axis \> Divider \> BoxZoom \> Measure \> Drawing \> Pan）；引入显式 `activeTool` 枚举与统一的 `cancelActiveTool()`，消除各工具 `Begin*` 互相手动清理状态的脆弱逻辑。 | 新增交互工具零侵入，彻底杜绝状态残留与手势冲突。 |
| 适度收口 `Chart` 内部状态 | v1.0.0 必做 | 仅按状态机边界收口高内聚子结构体（如 `toolState`、`paneLayout`），避免过度碎片化，保持渲染热路径字段扁平。公开 API 签名 100% 向后兼容。 | 降低单文件认知负荷，同时不增加热路径访问开销。 |
| 剥离软件光栅化子包 | v1.1+ 演进 | 将 `export_raster.go` 下沉至 `internal/raster`，直接消费 `core.Drawing`（不做过度中间层抽象），根包 `export.go` 仅负责图层合成编排；在 `boundary_test.go` 中补充规则，确保 `internal/chartcore` 仍保持纯标准库零依赖，且 `examples/*` 与 `cmd/*` 禁导 `internal/raster`。 | 根包减负 500+ 行，光栅化引擎可独立单测与压测。 |
| 指标公共原语沉淀 | v1.1+ 演进 | 梳理 `builtins.go` 与 `builtins_extra.go` 的公共滑窗/平滑原语（SMA、EMA、Wilder、RollingMinMax），沉淀至 `internal/chartcore` 内部辅助函数。 | 降低新指标实现成本，保证数值口径与前插一致性。 |

---

# **二、 性能深度优化与压测门禁（Performance）**

在坚守 Windows 11 x64（150% DPI、10 万根历史、250 根可见）性能红线（首帧 \<= 2000 ms，拖动+十字线 P95 \<= 33.3 ms，10 Hz 更新 P95 \<= 33.3 ms）的基础上，消除热路径分配并严防别名 Bug。

## **1\. 渲染热路径 Zero-Alloc 优化（v1.0.0 必做）**

* **值类型定长结构体替代 `map`（关键安全修正）**：`paneScales` 严禁复用可变 `map`（复用同一 `map` 会污染 `baseDisplay` 与 `panSlab` 快照，并导致 `UpdateBar` 尾区快路径的 `maps.Equal` 失效）。鉴于自定义窗格上限已硬性限制为 8 个，改为使用值类型定长数组结构体（如 `type paneScaleSet struct { items [10]paneScaleEntry; n int }`），实现天然零堆分配、直接 `==` 值比较，彻底杜绝引用别名污染。  
* **文本与数字格式化减负**：针对热路径中的 `price()`、`shortNumber()`、`briefVolume()`，减少临时字符串拼接，按需引入 `strconv.AppendFloat` 缓冲与轻量缓存。

## **2\. 离屏导出引擎提速（v1.1+ 演进）**

* **会话级缓冲区复用**：在单次 `rasterizeDrawing` 会话内复用 `image.Alpha` scratch buffer 与 `vector.Rasterizer`，消除多边形与文字渲染时的重复堆分配。  
* **不透明填充快路径**：针对 `effA == 255` 的实心矩形、水平/垂直线与背景清空，跳过逐像素 `rasterBlendOver` 计算，改为切片批量填充，显著降低 2x/3x 高分屏导出耗时。

## **3\. 压测门禁与基准回归**

* **Windows 11 实机压测门禁节点**：在 **Stage 1（架构重构后）** 与 **Stage 2（视觉定型后）** 均须跑通 `scripts/run_winbench.ps1` 正式 6 轮压测，验证圆角/半透明绘制未造成 150% DPI 帧率回退。  
* **基准测试扩展（v1.1+）**：在 `render_benchmark_test.go` 补齐 `BenchmarkTailUpdate10Hz`、`BenchmarkExportPNG1080p`、`BenchmarkPanSlabReuse`，并在 CI 接入 `benchstat` 基线对比。

---

# **三、 视觉审美与交互微体验升级（Aesthetics & UX）**

## **1\. 现代金融终端视觉系统（v1.0.0 必做）**

* **几何与层次**：为悬浮 Tooltip、测距统计卡、坐标轴价格/时间 Badge、文字标注框引入圆角矩形（`RoundRect`）、1px 精致描边与微透明背景层次；弱化背景网格线（更低对比度色阶或细虚线），突出 K 线主体。  
* **高 DPI 像素对齐**：系统性审查 1px 线条（十字线、网格、蜡烛影线、分割线、最新价虚线）在 100% / 125% / 150% DPI 下的半像素对齐策略，消除发虚与粗细不均。  
* **排版与数字对齐**：统一 OHLCV 固定顶栏、悬浮框、右轴刻度与动态 Legend 的间距与对齐规范，降低实时跳动时的视觉抖动。

## **2\. Theme 扩展与兼容策略（v1.0.0 冻结前定型）**

* 在 `docs/API-STABILITY.md` 中明确声明 `Theme` 仅支持 keyed struct literal（避免无键位置字面量破坏兼容）；同时规避 `core.Color` 零值与透明黑的语义冲突。  
* 优先通过可选 `StyleOptions` 或在 `v1.0.0` 冻结前一次性定型美学参数（网格样式、卡片边框色、圆角半径等），避免 v1.0.0 后频繁修改 `Theme`。  
* 同步打磨 `DarkTheme`、`LightTheme` 及 `examples/workstation` 四套皮肤（暗夜、纸墨、复盘、极客）的对比度与可读性。

## **3\. 交互微体验打磨（v1.0.0 必做）**

* 增强画线端点手柄、选中态与磁铁吸附环的视觉辨识度。  
* 为窗格分割线与可拖拽画线增加悬停高亮态（Hover Highlight），提升桌面端操控手感。

---

# **四、 代码质量、测试与 CI 门禁升级（Code Quality & Testing）**

## **1\. 测试规范化与静态检查（v1.0.0 必做）**

* **清理版本号测试命名**：将残留的 `TestV02*`、`TestV03*`、`TestV04*`、`TestV05*`、`TestV06*` 重命名为按**领域行为**命名的测试函数，与 `boundary_test.go` 的命名契约保持一致。  
* **CI 静态门禁**：新增 `.golangci.yml`（启用 `errcheck`、`gocritic`、`exhaustive`、`prealloc`、`revive`、`unconvert`），并在 `.github/workflows/ci.yml` 中集成 lint、race、`examples/external-host` 外部宿主回归与覆盖率报告。

## **2\. 深度回归防线（v1.1+ 演进，顺序前置校准）**

* **增量计算差分测试（Differential Testing）**：编写随机操作序列测试，校验任意次 `PrependHistory` \+ `UpdateBar` 与全量 `SetData` 的结果完全一致，覆盖全部 13 个内置指标、VWAP 与 `measureAggregate` 缓存。  
* **Fuzz Testing**：为 `Store.Replace/Prepend/Update`、`DrawingDocument` JSON 反序列化、`PriceScale` 线性/对数/百分比坐标互转编写 Go 原生 `Fuzz*` 测试，验证 NaN/Inf/极小值与畸形输入的健壮性。  
* **视觉回归测试（Golden Image）**：明确安排在 **Stage 2 视觉定型之后** 执行，利用零 CGO `ExportImage` 在无窗口 CI 中冻结典型多窗格场景基准图并做容差比对，避免视觉改版期间重复失效返工。

---

# **五、 文档体系与使用说明重构（Docs & DX）**

## **1\. 门面与开发者手册（v1.0.0 必做）**

* **升级 `README.md`**：增加四皮肤视觉展示区（含截图生成脚本）、核心设计哲学、30 秒最小可运行示例、架构分层图与 Windows 11 实机压测数据摘要。  
* **新增 `docs/QUICKSTART.md` 与 `docs/RECIPES.md`**：提供生产级场景配方：  
  * 实时 WebSocket 行情接入 \+ `Scope.Post` 线程回投  
  * 历史分页防抖与防陈旧写入（`Generation` / `RequestID`）  
  * 自定义 Go 指标开发与热更新  
  * 画线 JSON v1 持久化与版本兼容  
  * 多图联动（`SyncGroup`）与后台协程离屏导出（`PreparePNG`）  
* **GoDoc 与示例**：补全所有公开类型、方法与错误 Sentinel 的 GoDoc 注释，增加可运行的 `Example*` 测试。

## **2\. 规范同步与边界校验**

* 同步更新 `AGENTS.md`、`docs/API-STABILITY.md` 并为关键架构改动补充 ADR。  
* 扩展 `boundary_test.go`，增加对 `docs/` 内部 Markdown 链接有效性与 `internal/raster` 依赖隔离的自动校验。

---

# **六、 分阶段收敛执行路线图（Roadmap）**

| 阶段 | 范围定位 | 核心任务 | 验收与门禁标准 |
| :---- | :---- | :---- | :---- |
| **Stage 1：架构与质量加固** | v1.0.0 必做 | 拆分 `input.go` 统一手势路由与 `activeTool` 互斥；`paneScales` 改用值类型定长结构体（零分配且无别名风险）；适度收口 `Chart` 内部状态；清理 `TestV02*`–`TestV06*` 命名；接入 `.golangci.yml`。 | 全量 `go test -race ./...`、`examples/external-host`、lint 通过；Windows 11 实机 6 轮压测达标。 |
| **Stage 2：视觉定型与文档冻结** | v1.0.0 必做 | 完成圆角/描边/高 DPI 像素对齐、悬停高亮与 `Theme` 最终定型；工作台四套皮肤同步升级；补全 `README.md`、`QUICKSTART.md`、`RECIPES.md` 与 GoDoc `Example*`；完成 `API-STABILITY.md` 最终审计。 | Windows 11 实机 6 轮压测再次通过（确认视觉升级无帧率回退）；独立生产宿主回归通过后冻结 `v1.0.0`。 |
| **Stage 3：深度优化与回归防线** | v1.1+ 演进 | `export_raster.go` 下沉 `internal/raster` 并做缓冲区池化与不透明填充快路径；沉淀指标公共原语；引入 Golden Image 视觉回归（基于已定型视觉）、增量差分测试与 Fuzz 测试；CI 接入 `benchstat`。 | 离屏高分屏导出耗时与分配显著下降；差分/Fuzz/Golden 测试全部绿灯并纳入 CI 门禁。 |

---

# **七、 v1.0.0 升级审核结果与发版修复方案**

## **1\. 总体审核结论：有条件通过（Conditional Go）**

对照本方案的 Stage 1 与 Stage 2 要求对当前代码库进行全面复核，核心架构重构、零分配优化、视觉微交互与静态检查门禁均已落地。但审核发现 **1 处手势路由双次派发 Bug**，同时有 **1 项热路径性能风险** 与 **3 项发版收口门禁** 需在打 `v1.0.0` 标签前闭环。

## **2\. 升级完成度核验**

| 升级模块 | 当前状态 | 核验要点 |
| :---- | :---- | :---- |
| 统一手势路由与工具互斥 | 已完成（需修 1 处缺陷） | 已落地 `input.go` 与 `input_regression_test.go`，通过 `activeTool()`、`beginTool()` 与 `gestureOwner` 统一管理模态工具与手势归属。 |
| `paneScales` 零分配值类型改造 | 已完成 | `coordinateFrame` 与 `UpdateBar` 已切换为 `paneScaleSet`，支持值比较（`nextScales == scales`），消除每帧 `map` 分配与别名风险，并补充 `TestTailUpdateUsesEffectivePaneScales`。 |
| 视觉审美、高 DPI 对齐与微交互 | 已完成 | 已引入 `roundedPanel` 圆角描边、`newPixelAlign` 像素对齐、Legend/固定顶栏数字列宽预留及独立悬停高亮层 `hover.go`（ADR-0007）；`DarkTheme()` 已改为 keyed struct literal。 |
| 代码质量、测试命名与 CI 门禁 | 已完成 | 已新增 `.golangci.yml`（v2.16.0，启用 6 项核心 linter）；`TestV02*`–`TestV06*` 已按领域重命名；补齐公开错误 Sentinel 注释与 `example_test.go`（7 个可运行 Example）；`boundary_test.go` 已覆盖全仓 Markdown 相对链接校验。 |
| 压测与截图自动化夹具 | 已就绪 | 已新增 `scripts/testdata/winbench/*` 严格判定测试夹具、`docs/screenshots/metadata.json`，并在 `AGENTS.md` 接入 `-RequireOfficial` 门禁命令。 |

## **3\. 发版前必须修复的缺陷与风险**

### **3.1 高危代码 Bug（必修）：`input.go` 在 `GestureBegan` 阶段双次派发非平移手势**

* **问题根因**：在 `input.go` 的 `v.OnPan` 中，当 `owner == gestureNone` 时调用了 `c.dragOwner(e)`（其内部已经执行了命中的 `dragAxis` / `dragDivider` / `dragBoxZoom` / `dragMeasure` / `dragDrawing`），紧接着下方的 `if owner != gesturePan` 又再次调用了 `c.dragOwned(e, owner)`，导致非平移手势在 `GestureBegan` 首帧被连续执行两次。  
* **直接影响**：  
  * `dragDrawing` / `dragAxis` / `dragDivider` 在首帧双次触发状态变更与重绘失效；  
  * `dragMeasure` 第二次进入 `GestureBegan` 时因 `m.pendingStart` 已被清空且 `m.start != nil`，误走回退分支并提前返回 `false`。  
* **修复方案**：在 `owner == gestureNone` 命中非平移手势后直接收尾返回，仅在后续帧（`owner != gestureNone && owner != gesturePan`）调用 `c.dragOwned(e, owner)`：

```go
if owner == gestureNone {
	owner = c.dragOwner(e)
	if owner == gestureNone {
		owner = gesturePan
	} else {
		if e.Phase == core.GestureEnded || e.Phase == core.GestureCancelled {
			owner = gestureNone
			c.pressing.Set(false)
		}
		return
	}
} else if owner != gesturePan {
	c.dragOwned(e, owner)
	if e.Phase == core.GestureEnded || e.Phase == core.GestureCancelled {
		owner = gestureNone
		c.pressing.Set(false)
	}
	return
}
```

* **回归测试要求**：在 `input_regression_test.go` 中补充断言，验证右轴拖拽、分割线拖拽、框选、测距与画线拖拽在 `GestureBegan` 阶段仅触发一次处理。

### **3.2 性能回归风险（必测 \+ 建议优化）：Legend 双次文本测量与视觉开销**

* **风险点**：`legends.go` 中的 `legendSlotWidth` 对每个可见 token 调用两次 `d.MeasureText`（实际文本与占位符各一次），且 `legendSlotPlaceholder` 每次重复拼装 `strings.Repeat("0", precision)`；叠加圆角面板（`roundedPanel`）与悬停层（`hover.go`），在 150% DPI 十字线扫动场景下存在拉高单帧耗时的风险。  
* **应对方案**：  
  * 1\. 必须基于最终代码在 Windows 11 实机上重跑正式 6 轮压测，确认拖动+十字线及 10 Hz 更新的 P95 仍满足 \<= 33.3 ms；  
  * 2\. 建议按精度预生成占位符字符串并缓存对应宽度，消除每帧重复 `strings.Repeat` 与重复 `MeasureText`。

### **3.3 文档与发版收口缺口（必核）**

* **版本基线更新**：`AGENTS.md` 顶部仍标注“当前基线：`v0.6.0`（待独立生产宿主回归后冻结 `v1.0.0`）”，发版前需更新为 `v1.0.0`。  
* **使用手册内容复核**：确认 `README.md` 与 `docs/INTEGRATION.md`（或补充独立的 `docs/QUICKSTART.md` / `docs/RECIPES.md`）已完整覆盖实时行情 `Scope.Post` 回投、历史分页防陈旧、自定义 Go 指标、画线 JSON v1 持久化、多图联动与后台 `PreparePNG` 场景配方。  
* **核心基准文档一致性核对**：人工核对 `docs/API-STABILITY.md`、`docs/COMPATIBILITY.md`、`docs/PERFORMANCE.md` 与 `.github/workflows/ci.yml` 与当前最终代码完全同步。

## **4\. 正式发布 v1.0.0 最终验收清单**

* **1\. 修复代码与补齐测试**：落地 `input.go` 手势双派发修复，在 `input_regression_test.go` 中补充回归测试并运行 `go test -run TestInput -v .` 通过。  
* **2\. 全量质量门禁**：执行格式、竞态、静态分析与独立外部宿主回归，要求全部零错误、零告警：

```sh
gofmt -l .
go test -race ./...
go vet ./...
golangci-lint run ./...
Push-Location examples/external-host
go test -race ./...
go vet ./...
golangci-lint run ./...
Pop-Location
```

* **3\. Windows 11 严格模式实机压测**：提交修复保证工作树干净后执行正式 6 轮压测与判定夹具，并将结果写入 `docs/PERFORMANCE.md`：

```sh
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.ps1 -RequireOfficial
powershell -ExecutionPolicy Bypass -File .\scripts\run_winbench.tests.ps1
```

验收标准：首帧 \<= 2000 ms，拖动+十字线 P95 \<= 33.3 ms，10 Hz 更新 P95 \<= 33.3 ms。

* **4\. 独立生产宿主回归与冻结打标**：使用真实外部宿主工程完成端到端回归，更新 `AGENTS.md`、`docs/API-STABILITY.md` 与 `docs/COMPATIBILITY.md` 冻结声明，正式发布 `v1.0.0`。
