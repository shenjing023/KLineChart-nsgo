# PR01–PR03 成交复盘：本机实施与验收记录

2027-01-01，Windows amd64，Go 1.27.5，NSGo v0.8.0。基线：`4ebbe31004a76fb303430db1a7b6a98406d7356e`，Git 树 `d4385fdc0091a011b9e07d38efe5ea31b495f902`。只改图表读数、时间定位与合成数据宿主，未做 PR04 以后项目，未发布。

| 阶段 | 交付 | 主要检查 |
| --- | --- | --- |
| PR01 | 订阅式光标/视窗、两种单柱查询、已确认的本地单击事件；basic 可选读数 | 同柱按下释放、取消/新增监听与拖动抑制、移出、base 图不随联动重录 |
| PR02 | 时间精确/向前/最近匹配、锚点和跨度限位、按时间区间设置视窗、程序光标/清除 | 零毫秒、半开区间、等距选早、代次和错误原子性、重复调用、60 根前插、150 点窄窗居中、四种联动、手动量程仅显示时间线 |
| PR03 | `go -C examples/external-host run . -review`；可追加 `-review-log` 记录返回值 | 5 分钟与 1 小时、A/B 同柱、详情逆序、已过期页、较晚窗口、切品种、失败重试、休市/停牌、反复挂卸副图 50 次 |

## 用户可复现的交互

点 A：主图从全景转到 2026-10-15 10:35 的开盘柱，初始数据窗口中可见索引为 [40,141)，成交价 12.50。点 B：仍在同柱，选中项变 B，成交价为 12.55。一小时图显示 10:30 的时间线，不显示主图的成交价。点击主图此柱可列出 A/B；离开主图不取消列表选择。C 触发串行前插，D 换到较晚窗口；点 X 后快速点 Y 可看到旧品种回包不能覆盖新选择。

## 验证证据与限制

- 目标工作区的根模块和外部宿主模块均通过 `go test -count=1 ./...`、`go vet ./...` 和 `golangci-lint run ./...`，lint 两边均为 0。最后两处小改（把一次选择的信号更新归为一个批次、区分可见边缘柱）另做了针对性回归。
- 原生演示在**独立 Windows 桌面**启动；1920×1080 客户区、144 DPI（150%）。向示例自身窗口发送鼠标按下/释放，使用 PrintWindow 仅取得该应用的客户区。见 [A](trade-review-pr01-pr03-evidence/private-client-trade-A.png)、[B](trade-review-pr01-pr03-evidence/private-client-trade-B.png)、[原生日志](trade-review-pr01-pr03-evidence/native-review.log)。该方式没有占用用户前台，也不是物理显示器呈现时延。
- 指标 N：10 万柱、100 个不同目标交替，更新 API 五个样本约 3.2–4.1 微秒/次，重复同一目标 0 分配。[原始数据](trade-review-pr01-pr03-evidence/focus.txt)。**不要把 API 时间当作屏幕时间。**
- 窗口观测：100 次交替选 A/B，从向窗口发出输入到图表客户区指定区域像素变化，包含 PrintWindow 全窗采样开销。合并界面更新前 P95 **102.32 ms**，之后 **102.20 ms**；未达到计划的 **≤100 ms**。这不是每秒 10 次行情更新的六轮正式压测。[前](trade-review-pr01-pr03-evidence/native-focus-before-batch.json) / [后](trade-review-pr01-pr03-evidence/native-focus.json)。程序详情模拟了独立的回包延迟，另行记录。
- 指标 H：四图联动悬停，GOMAXPROCS=4，1000 次/样本，按 ABBAABBAAB，A/B 各 5 个；两组都是 238 allocs/op。主机同时有其他工作，运行时离散较大，不据此宣称加速或通过统计门槛。[原始对照](trade-review-pr01-pr03-evidence/hover-ab.txt)。
- 未签收：没有占用用户正在使用的前台运行 `-RequireOfficial` 六轮、100%/150% 人工评审或取得用户签字。Windows `-race` 也未通过环境前置条件：启用 CGO 后在本机 PATH 找不到 gcc。上述项目不标记为通过。
- 若暂不采用新功能，继续使用默认 external-host 入口，不开 `-review`；原有 `PanBars`、`ZoomAt`、`FocusRange` 内部闭区间和画线文档格式保持原样。不要用整仓回退覆盖原有未提交文件。
