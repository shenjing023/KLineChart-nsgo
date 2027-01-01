# 功能范围与发布检查

本项目参考 [KLineChart v10.1.1](https://github.com/klinecharts/KLineChart/tree/4a67cb9c0ac5395b0f0c65197ba5c1230b09cda0) 的图表行为。宿主使用 [Go API](API-STABILITY.md)，已有 JavaScript 或 DOM 调用需要改写。模块版本、依赖版本和画线 JSON 版本独立管理。

## 功能范围

| 领域 | 组件提供 | 验证入口 |
| --- | --- | --- |
| 数据 | 批量替换、当前 K 线更新、追加、历史前插、代次校验和单页请求管理 | [分页实现](../history.go) · [独立宿主回归](../examples/external-host/main_test.go) |
| 浏览 | 等距时间轴、历史位置保持、回到最新、全景、拖动、滚轮、捏合和框选缩放 | [交互测试](../interact_regression_test.go) |
| 价格和成交量 | 实体与空心蜡烛、OHLC、折线、分时面积图、自定义量柱、主题、事件标记 | [绘制测试](../render_regression_test.go) |
| 窗格与轴 | 共享时间轴、独立纵轴、线性／对数／百分比刻度、手动量程、窗格折叠与最大化、对比序列 | [窗格测试](../panes_regression_test.go) |
| 指标 | 内置指标、参数化工厂、宿主自定义计算和节点依赖 | [指标注册](../indicators_api.go) · [计算图示例](../examples/external-host/compute_dag_test.go) |
| 画线 | 十种内置工具、自定义覆盖层、吸附、测距、锁定、显隐、撤销与重做、版本 2 文档 | [画线接口](../overlays_api.go) · [迁移说明](INTEGRATION.md#保存画线与迁移旧文档) |
| 联动与导出 | 跨周期十字光标、可选时间范围联动、悬浮或固定读数、离屏图像与后台 PNG 编码 | [联动测试](../sync_test.go) · [导出测试](../export_test.go) |

`Chart` 注册 15 个指标名称。MA、EMA、BOLL、MACD、SAR、VWAP 可用于价格分析，VOL-MA 用于成交量，另有 RSI、RSI-WILDER、KDJ、OBV、CCI、WR、ATR、DMI。`RSI` 使用滚动窗口，`RSI-WILDER` 使用 Wilder 平滑。工作台的 MID7 和盈亏比框演示宿主扩展。

行情获取、交易日历、复权、周期合成、文件读写和券商交易由宿主处理。[工作台](../examples/workstation/README.md)提供 CSV、回放、皮肤和分屏示例。各类数量限制、错误与失败后的状态见 [API 清单](API-STABILITY.md#错误与上限)。

## 平台与验收记录

以下记录对应 [PR #11](https://github.com/shenjing023/KLineChart-nsgo/pull/11)。实机采集提交 `4866b1d` 和合并提交 `e1c9fce` 的 Git 树均为 `190fa1084331ee68d5e40beeb8d68577b5d142ce`。这两个提交使用 Go 1.27.5 和 NSGo v0.8.0，已发布的 `v1.1.0` 依赖 NSGo v0.7.0。

| 验收项 | 已有证据 | 覆盖范围 |
| --- | --- | --- |
| Linux | [主干 CI](https://github.com/shenjing023/KLineChart-nsgo/actions/runs/53113171074) 通过 | 根模块和独立宿主的无窗口测试、竞态检测、静态检查与覆盖率 |
| Windows x64 | 同一 CI 的构建任务通过 | basic、workstation、winbench 和独立宿主 |
| Windows 11 实机 | [正式六轮](PERFORMANCE.md#实机结果)全部通过 | 150% 缩放、60 Hz，拖动、悬停、末根更新及内存 |
| 窗口外观 | [12 张截图](../examples/workstation/README.md#工作台皮肤)及[采集元数据](screenshots/metadata.json) | 四种皮肤，各有 100%、125%、150% 三档 |
| 像素一致性 | [末根](../internal/render/tail_clip_test.go)、[读数分区](../internal/render/ui_regions_test.go)、[Windows 挂载](../view_readouts_windows_test.go)回归通过 | 末根覆盖 100%、125%、150%、175%、200%。读数和挂载覆盖 100%、125%、150%、200% |

其他桌面平台、移动端和 Web 暂无本项目的正式支持承诺。

## 发布前检查

对每个拟发布版本，保存提交、Git 树、环境、测试结果和构建物校验值。若验证提交与发布提交不同，核对源码差异并重测受影响的项目。

1. 对照 [CI 配置](../.github/workflows/ci.yml)核查主模块、独立宿主及 Windows 构建结果。公开接口变更同步更新 [API 清单](API-STABILITY.md)或[架构决策](adr/README.md)。
2. 从干净检出运行 [Windows 验收与截图](PERFORMANCE.md#复现步骤)。在 100% 和 150% 下记录拖动、滚轮缩放、十字线对齐、最大化与还原、长标签遮挡及缺陷复测结果。
3. 在独立维护的生产宿主中记录真实历史分页、连续行情、交易所时区、切换品种和切换周期的结果。仓内 `examples/external-host` 使用合成数据。
4. 分发二进制时，用 `go version -m` 核对模块，另行核对嵌入资源和原生依赖，随包附上适用的许可证与 NOTICE。

**本次仍缺少**完整的人工交互记录和独立生产宿主回归记录。早期评审、版本计划和执行日志可在 [e1c9fce 的文档归档](https://github.com/shenjing023/KLineChart-nsgo/tree/e1c9fce97c8f56ceeaf33e1260456c57b70e9963/docs/archive)查阅。
