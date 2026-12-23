param(
    [int]$Runs = 3,
    [int]$Bars = 100000,
    [int]$DragSeconds = 30,
    [int]$LiveTicks = 300,
    [switch]$Quick,
    [ValidateSet("baseline", "features", "both")] [string]$Profile = "both",
    [string]$ReportPath = "winbench-report.md"
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

if ($Quick) {
    $Runs = 1
    $DragSeconds = 6
    $LiveTicks = 50
    Write-Host "[Quick mode] Runs=$Runs, DragSeconds=$DragSeconds, LiveTicks=$LiveTicks" -ForegroundColor Yellow
}

$repoRoot = (Get-Location).ProviderPath
if (-not (Test-Path (Join-Path $repoRoot "go.mod"))) {
    throw "请在 KLineChart-nsgo 仓库根目录运行本脚本（未找到 go.mod）。"
}

Write-Host "=== 1/4 采集本机环境信息 ===" -ForegroundColor Cyan
$osInfo   = (Get-CimInstance Win32_OperatingSystem)
$cpuName  = (Get-CimInstance Win32_Processor | Select-Object -First 1 -ExpandProperty Name).Trim()
$ramGB    = [math]::Round((Get-CimInstance Win32_ComputerSystem).TotalPhysicalMemory / 1GB, 1)
$gpus     = (Get-CimInstance Win32_VideoController | Select-Object -ExpandProperty Name) -join "; "
$refresh  = (Get-CimInstance Win32_VideoController | Where-Object { $_.CurrentRefreshRate -gt 0 } | Select-Object -First 1 -ExpandProperty CurrentRefreshRate)
$goVer    = (go version).Trim()
$nsgoVer  = ((Select-String -Path (Join-Path $repoRoot "go.mod") -Pattern 'github\.com/nsgo-dev/nsgo\s+(\S+)').Matches | Select-Object -First 1).Groups[1].Value
$gitRev = "unknown"
$gitTree = "unknown"
$gitClean = $false
try {
    $gitRev = (git rev-parse HEAD 2>$null).Trim()
    $gitTree = (git rev-parse 'HEAD^{tree}' 2>$null).Trim()
    $gitClean = @(git status --porcelain --untracked-files=all).Count -eq 0
} catch {}

Write-Host "OS     : $($osInfo.Caption) (Build $($osInfo.BuildNumber))"
Write-Host "CPU    : $cpuName"
Write-Host "RAM    : ${ramGB} GB"
Write-Host "GPU    : $gpus (Refresh: ${refresh} Hz)"
Write-Host "Build  : commit $gitRev | $goVer | NSGo $nsgoVer"

Write-Host "`n=== 2/4 编译发行版压测程序 (无调试符号) ===" -ForegroundColor Cyan
$exePath = Join-Path $repoRoot "winbench-release.exe"
$env:CGO_ENABLED = "0"
go build -trimpath -ldflags="-s -w" -o $exePath ./cmd/winbench
if ($LASTEXITCODE -ne 0) {
    throw "编译 winbench-release.exe 失败。"
}
$exeSha256 = (Get-FileHash -Algorithm SHA256 $exePath).Hash
Write-Host "已生成: $exePath (SHA256: $exeSha256)"

Write-Host "`n=== 3/4 开始端到端实机压测（测试期间请勿移动鼠标或遮挡窗口）===" -ForegroundColor Cyan
Start-Sleep -Seconds 2

$results = @()
$profiles = if ($Profile -eq "both") { @("baseline","features") } else { @($Profile) }
foreach ($kind in $profiles) {
    for ($i = 1; $i -le $Runs; $i++) {
        Write-Host "`n--- $kind 第 $i / $Runs 轮 ---" -ForegroundColor Green
        $jsonOut = Join-Path $repoRoot "winbench-$kind-run-$i.json"
        if (Test-Path $jsonOut) { Remove-Item $jsonOut -Force }

        & $exePath -profile $kind -run $i -bars $Bars -drag-seconds $DragSeconds -live-ticks $LiveTicks -out $jsonOut
        if ($LASTEXITCODE -ne 0) {
            throw "第 $i 轮压测失败（退出码 $LASTEXITCODE）。"
        }
        $row = Get-Content $jsonOut -Raw -Encoding UTF8 | ConvertFrom-Json
        if ($row.profile -ne $kind) { throw "压测模式与报告不一致。" }
        $results += $row
        if ($i -lt $Runs) {
            Write-Host "冷却 2 秒后进入下一轮..."
            Start-Sleep -Seconds 2
        }
    }
}

Write-Host "`n=== 4/4 生成验收报告 ===" -ForegroundColor Cyan
$allPassed = @($results | Where-Object { -not $_.pass_all }).Count -eq 0
$official = (-not $Quick) -and ($Runs -eq 3) -and ($Profile -eq "both") -and ($osInfo.Caption -match 'Windows 11') -and ($gitClean) -and ($gitRev -match '^[0-9a-f]{40}$') -and ($gitTree -match '^[0-9a-f]{40}$') -and (@($results | Where-Object { -not $_.official_fixture }).Count -eq 0)
$statusText = if (-not $allPassed) { "存在未达标项 (FAIL)" } elseif ($official) { "两组正式压测通过 (PASS)" } else { "运行指标通过，非完整发布验收" }

$sb = [System.Text.StringBuilder]::new()
[void]$sb.AppendLine("# KLineChart-nsgo Windows 实机性能验收报告")
[void]$sb.AppendLine()
[void]$sb.AppendLine("- **测试结论**：$statusText")
[void]$sb.AppendLine("- **测试时间**：$(Get-Date -Format 'yyyy-MM-dd HH:mm:ss')")
[void]$sb.AppendLine("- **操作系统**：$($osInfo.Caption) (Build $($osInfo.BuildNumber))")
[void]$sb.AppendLine("- **处理器 / 内存**：$cpuName / ${ramGB} GB")
[void]$sb.AppendLine("- **显卡枚举 / 首项刷新率（仅诊断）**：$gpus / ${refresh} Hz")
[void]$sb.AppendLine("- **Git tree / clean / SHA256**：$gitTree / $gitClean / $exeSha256")
foreach ($r in $results) {
    [void]$sb.AppendLine("- $($r.profile) #$($r.run_index) 实际窗口显示器：$($r.monitor_device) @ $($r.monitor_refresh_hz) Hz；拖动/悬停/实时按时目标：$($r.drag.on_time_samples)/$($r.drag.target_samples)，$($r.hover.on_time_samples)/$($r.hover.target_samples)，$($r.live_10hz.on_time_samples)/$($r.live_10hz.target_samples)")
}
[void]$sb.AppendLine("- **代码版本**：Commit ``$gitRev`` · $goVer · NSGo ``$nsgoVer``")
[void]$sb.AppendLine("- **压测条件**：$Bars 根内存历史 · 250 根真实可见（三个阶段起点，留白不计） · 1280x720 逻辑点 · 发行构建 · Win32 SendInput + 屏幕像素变化端到端测量；全部目标至少 95% 按时，实时阶段计入计划时间偏差；配对 P95 单独保留")
[void]$sb.AppendLine()
[void]$sb.AppendLine("## 三轮实测明细")
[void]$sb.AppendLine()
[void]$sb.AppendLine("| 模式 / 轮次 | DPI 缩放 | 真实根数：首帧 / 拖动 / 更新 | 探针开销 (ms) | 首帧 (ms, <=2000) | 拖动+十字线 P50 / P95 (ms, <=33.3) | 拖动+十字线匹配 | 10 Hz P50 / P95 (ms, <=33.3) | 10 Hz 匹配（漏样） | 工作集 / 峰值 (MB) | 结论 |")
[void]$sb.AppendLine("| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |")

foreach ($r in $results) {
    $verdict = if ($r.pass_all) { "PASS" } else { "FAIL" }
    $line = "| $($r.profile) #$($r.run_index) | $($r.scale_percent)% ($($r.dpi) DPI) | $($r.visible_bars) / $($r.drag_start_bars) / $($r.live_start_bars) | $($r.probe_bitblt_ms) | $($r.first_frame_ms) | $($r.drag_and_hover.p50_ms) / $($r.drag_and_hover.p95_ms) | $($r.drag_and_hover.matched_samples)/$($r.drag_and_hover.target_samples) | $($r.live_10hz.p50_ms) / $($r.live_10hz.p95_ms) | $($r.live_10hz.matched_samples)/$($r.live_10hz.target_samples) ($($r.live_10hz.missed_samples)) | $($r.working_set_mb) / $($r.peak_working_set_mb) | **$verdict** |"
    [void]$sb.AppendLine($line)
}

[void]$sb.AppendLine()
[void]$sb.AppendLine("## 分项拆分（拖动 vs 悬停）")
[void]$sb.AppendLine()
[void]$sb.AppendLine("| 模式 / 轮次 | 拖动 P50 / P95 (ms) | 拖动匹配（漏样） | 悬停 P50 / P95 (ms) | 悬停匹配（漏样） | Go 堆运行末采样 / 回收后保留 (MB) |")
[void]$sb.AppendLine("| --- | ---: | ---: | ---: | ---: | ---: |")
foreach ($r in $results) {
    $line = "| $($r.profile) #$($r.run_index) | $($r.drag.p50_ms) / $($r.drag.p95_ms) | $($r.drag.matched_samples)/$($r.drag.target_samples) ($($r.drag.missed_samples)) | $($r.hover.p50_ms) / $($r.hover.p95_ms) | $($r.hover.matched_samples)/$($r.hover.target_samples) ($($r.hover.missed_samples)) | $($r.go_heap_alloc_mb) / $($r.go_heap_retained_mb) |"
    [void]$sb.AppendLine($line)
}

$fullReport = Join-Path $repoRoot $ReportPath
[System.IO.File]::WriteAllText($fullReport, $sb.ToString(), [System.Text.UTF8Encoding]::new($false))

Write-Host "`n报告已写入: $fullReport" -ForegroundColor Green
Write-Host "总体结论  : $statusText" -ForegroundColor $(if ($allPassed) { "Green" } else { "Red" })

if (-not $allPassed) { throw "性能或测试配置未达标，请查阅已生成的报告。" }
