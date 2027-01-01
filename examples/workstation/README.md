# 中文 K 线工作台

在仓库根目录运行 `go run ./examples/workstation -skin studio`。默认使用模拟行情，主图下方有成交量、MACD 和宿主自定义的 7 周期高低中轨 MID7。

## 工作台皮肤

| 快捷键 | 皮肤 | 布局 | Windows 实机截图 |
| --- | --- | --- | --- |
| `1` | 暗夜 `obsidian`，默认 | 单行顶部工具栏、左侧画线工具和底部读数 | [100%](../../docs/screenshots/obsidian-100.png) · [125%](../../docs/screenshots/obsidian-125.png) · [150%](../../docs/screenshots/obsidian-150.png) |
| `2` | 纸墨 `paper` | 浅色背景、底部浮动工具栏 | [100%](../../docs/screenshots/paper-100.png) · [125%](../../docs/screenshots/paper-125.png) · [150%](../../docs/screenshots/paper-150.png) |
| `3` | 复盘 `studio` | 右侧面板可设置指标、回放和画线 | [100%](../../docs/screenshots/studio-100.png) · [125%](../../docs/screenshots/studio-125.png) · [150%](../../docs/screenshots/studio-150.png) |
| `4` | 极客 `terminal` | 高密度网格和双层快捷命令栏 | [100%](../../docs/screenshots/terminal-100.png) · [125%](../../docs/screenshots/terminal-125.png) · [150%](../../docs/screenshots/terminal-150.png) |

切换皮肤时保留视窗、画线和回放进度。截图的版本、尺寸和 DPI 见[采集记录](../../docs/screenshots/metadata.json)。

## 浏览与复盘

- 拖动图表浏览历史，滚轮缩放，按住 `Shift` 拖动框选放大。拖动右轴调整量程，双击复位。
- 点击 **前插** 补入较早数据，点击 **新K** 推进一根。按空格开始或暂停回放，每 100 ms 调度一次。
- 在复盘或极客皮肤中打开 **分屏**，用 **时间联动** 控制两图的可见时间范围。分屏需要模拟行情和至少 760 逻辑点的窗口宽度。
- 选中画线后可拖动整条线或端点。点击 **保存** 记录当前画线，**恢复** 读取最近保存的快照。传入 `-drawings` 可跨重启保存，文件上限为 512 KiB。建议不同品种、周期使用不同文件。
- 关闭附图或左轴对比时，工作台会为仍有画线、草稿或撤销记录引用的坐标系保留窗格或轴。见[坐标系恢复测试](drawing_space_test.go)。

## 导入行情

历史文件至少包含一条数据。首行须为以下六列，时间戳为 Unix 毫秒，严格递增。

```csv
timestamp,open,high,low,close,volume
1767571200000,100,103,99,102,120000
1767657600000,102,105,101,104,136000
```

将数据保存为 `history.csv`。单独使用 `-csv` 时，工作台会预留一部分数据供前插和回放。`-interval` 记录输入周期，外部数据模式锁定周期切换。

```sh
go run ./examples/workstation -csv history.csv -symbol SAMPLE -interval 1d -drawings sample-1d.json
```

使用 `-live-stdin` 时必须同时给出 `-csv`。工作台先加载完整历史，再逐行读取标准输入，并停用前插、新 K 和回放。可在 PowerShell 中用下面两行数据分别测试替换末根和追加新根。

```powershell
'1767657600000,102,106,101,105,140000', '1767744000000,105,108,104,107,95000' |
    go run ./examples/workstation -csv history.csv -symbol SAMPLE -interval 1d -live-stdin
```

实时流首行可带相同表头。遇到过期时间戳或无效行情，工作台停止接收并显示错误。输入结束后窗口保持打开。解析和回调分别见 [csv.go](csv.go) 和 [live.go](live.go)。

`-style` 可选 `candle`、`hollow`、`ohlc`、`line`、`area`。`-indicator` 可选 RSI、RSI-WILDER、KDJ、EMA、BOLL、OBV、CCI、WR、ATR、DMI。`-export-dir` 指定 PNG 输出目录。完整参数见 `go run ./examples/workstation -h`。

## 键盘操作

先点击主图取得焦点。编辑文本时，工作台快捷键让给输入框。

| 操作 | 按键 |
| --- | --- |
| 浏览 | `←` / `→` 平移，`+` / `-` 缩放，`Home` 回到最新，`P` 切换全景 |
| 画线 | `H` 水平线、`T` 趋势线、`V` 垂直线、`A` 射线、`L` 无限直线、`E` 水平射线 |
| 区间与标注 | `R` 矩形、`F` 斐波那契回撤、`C` 平行通道、`N` 文字、`K` [自定义盈亏比框](plugin.go) |
| 辅助工具 | `M` 测距、`G` 切换磁铁、`I` 切换悬浮提示、固定顶栏与隐藏模式 |
| 编辑 | `Esc` 取消、`Del` 删除选中画线、`Ctrl+Z` 撤销、`Ctrl+Y` 或 `Ctrl+Shift+Z` 重做 |

[宿主快捷键](layout.go) · [图表键盘处理](../../internal/interact/hsm.go) · [宿主接入指南](../../docs/INTEGRATION.md)
