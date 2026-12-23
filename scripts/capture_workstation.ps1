param(
    [Parameter(Mandatory)] [string]$OutDir,
    [ValidateSet("obsidian", "paper", "studio", "terminal")] [string]$Skin = "obsidian",
    [switch]$AllSkins,
    [string]$ExePath = "",
    [int]$WaitMs = 2500,
    [string]$Scales = ""
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

$repoRoot = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
. (Join-Path $PSScriptRoot "winbench_official.ps1")

$gitState = Get-WinBenchGitState -Root $repoRoot
if (-not $gitState.Ok) {
    throw "无法读取仓库状态：$($gitState.Detail)"
}
$tempExe = ""
$builtFresh = $false
if ([string]::IsNullOrWhiteSpace($ExePath)) {
    if (-not $gitState.Clean) {
        throw "默认模式需要干净工作树以记录准确的候选提交；请先提交更改，或通过 -ExePath 传入与当前提交匹配的程序。"
    }
    $tempExe = Join-Path ([System.IO.Path]::GetTempPath()) ("klinechart-workstation-" + [guid]::NewGuid().ToString("N") + ".exe")
    $ExePath = $tempExe
    Push-Location $repoRoot
    try {
        $env:CGO_ENABLED = "0"
        & go build -trimpath -o $ExePath ./examples/workstation
        if ($LASTEXITCODE -ne 0) { throw "构建 workstation 失败（退出码 $LASTEXITCODE）。" }
        $builtFresh = $true
    } finally {
        Pop-Location
    }
}

function Get-WorkstationBinaryInfo([string]$path) {
    $lines = @(& go version -m $path 2>&1)
    if ($LASTEXITCODE -ne 0) {
        throw "无法读取程序构建信息: $path"
    }
    $info = [pscustomobject]@{ Path = ""; Revision = ""; Modified = $false }
    foreach ($line in $lines) {
        $text = ([string]$line).Trim()
        if ($text -match '^path\s+(\S+)') {
            $info.Path = $Matches[1]
        } elseif ($text -match '^build\s+vcs\.revision=([0-9a-f]{40})$') {
            $info.Revision = $Matches[1]
        } elseif ($text -match '^build\s+vcs\.modified=(.+)$') {
            $info.Modified = ($Matches[1].Trim() -eq 'true')
        } elseif ($text -match '^mod\s+\S+\s+(\S+)$' -and $Matches[1] -match '\+dirty$') {
            $info.Modified = $true
        }
    }
    return $info
}

$exeInfo = Get-WorkstationBinaryInfo $ExePath
$expectedPath = "github.com/shenjing023/KLineChart-nsgo/examples/workstation"
if ($exeInfo.Path -ne $expectedPath) {
    throw "程序构建路径为 '$($exeInfo.Path)'，需要 '$expectedPath'。"
}
if ($exeInfo.Revision -ne $gitState.Rev) {
    throw "程序提交 $($exeInfo.Revision) 与当前仓库 HEAD $($gitState.Rev) 不一致，拒绝错标构建。"
}
if ($exeInfo.Modified) {
    throw "程序构建标记为已修改（vcs.modified=true），拒绝记录为候选。"
}
$exeSha256 = (Get-FileHash -Algorithm SHA256 -LiteralPath $ExePath).Hash

if (-not (Test-Path $OutDir)) {
    New-Item -ItemType Directory -Path $OutDir -Force | Out-Null
}

Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Runtime.InteropServices;
public static class WorkstationCapture {
    [StructLayout(LayoutKind.Sequential)]
    public struct RECT { public int Left, Top, Right, Bottom; }
    [StructLayout(LayoutKind.Sequential)]
    public struct LUID { public uint LowPart; public int HighPart; }
    [StructLayout(LayoutKind.Sequential)]
    public struct RATIONAL { public uint Numerator; public uint Denominator; }
    [StructLayout(LayoutKind.Sequential)]
    public struct PATH_SOURCE_INFO { public LUID adapterId; public uint id; public uint modeInfoIdx; public uint statusFlags; }
    [StructLayout(LayoutKind.Sequential)]
    public struct PATH_TARGET_INFO {
        public LUID adapterId; public uint id; public uint modeInfoIdx; public uint outputTechnology;
        public uint rotation; public uint scaling; public RATIONAL refreshRate; public uint scanLineOrdering;
        public int targetAvailable; public uint statusFlags;
    }
    [StructLayout(LayoutKind.Sequential)]
    public struct PATH_INFO { public PATH_SOURCE_INFO sourceInfo; public PATH_TARGET_INFO targetInfo; public uint flags; }
    [StructLayout(LayoutKind.Sequential)]
    public struct MODE_INFO { public uint infoType; public uint id; public LUID adapterId; public ulong u0, u1, u2, u3, u4, u5; }
    [StructLayout(LayoutKind.Sequential)]
    public struct DEVICE_INFO_HEADER { public int type; public uint size; public LUID adapterId; public uint id; }
    [StructLayout(LayoutKind.Sequential)]
    public struct GET_DPI_SCALE { public DEVICE_INFO_HEADER header; public int minScaleRel; public int curScaleRel; public int maxScaleRel; }
    [StructLayout(LayoutKind.Sequential)]
    public struct SET_DPI_SCALE { public DEVICE_INFO_HEADER header; public int scaleRel; }
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr hWnd, out RECT rect);
    [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr hWnd, IntPtr hdcBlt, uint flags);
    [DllImport("user32.dll")] public static extern uint GetDpiForWindow(IntPtr hWnd);
    [DllImport("user32.dll")] public static extern uint GetDpiForSystem();
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool SetProcessDpiAwarenessContext(IntPtr context);
    [DllImport("user32.dll")] public static extern IntPtr SetThreadDpiAwarenessContext(IntPtr context);
    [DllImport("user32.dll")] private static extern int GetDisplayConfigBufferSizes(uint flags, out uint numPath, out uint numMode);
    [DllImport("user32.dll")] private static extern int QueryDisplayConfig(uint flags, ref uint numPath, [Out] PATH_INFO[] paths, ref uint numMode, [Out] MODE_INFO[] modes, IntPtr topologyId);
    [DllImport("user32.dll")] private static extern int DisplayConfigGetDeviceInfo(ref GET_DPI_SCALE info);
    [DllImport("user32.dll")] private static extern int DisplayConfigSetDeviceInfo(ref SET_DPI_SCALE info);

    private static bool FirstSource(out LUID adapterId, out uint sourceId) {
        adapterId = new LUID();
        sourceId = 0;
        uint np, nm;
        int rc = GetDisplayConfigBufferSizes(2, out np, out nm);
        if (rc != 0 || np == 0) { return false; }
        var paths = new PATH_INFO[np];
        var modes = new MODE_INFO[nm];
        rc = QueryDisplayConfig(2, ref np, paths, ref nm, modes, IntPtr.Zero);
        if (rc != 0 || np == 0) { return false; }
        adapterId = paths[0].sourceInfo.adapterId;
        sourceId = paths[0].sourceInfo.id;
        return true;
    }

    public static int GetScale(out int minRel, out int curRel, out int maxRel) {
        minRel = curRel = maxRel = 0;
        LUID adapterId; uint sourceId;
        if (!FirstSource(out adapterId, out sourceId)) { return -1; }
        var info = new GET_DPI_SCALE();
        info.header.type = -3;
        info.header.size = (uint)Marshal.SizeOf(typeof(GET_DPI_SCALE));
        info.header.adapterId = adapterId;
        info.header.id = sourceId;
        int rc = DisplayConfigGetDeviceInfo(ref info);
        if (rc != 0) { return rc; }
        minRel = info.minScaleRel;
        curRel = info.curScaleRel;
        maxRel = info.maxScaleRel;
        return 0;
    }

    public static int SetScale(int rel) {
        LUID adapterId; uint sourceId;
        if (!FirstSource(out adapterId, out sourceId)) { return -1; }
        var info = new SET_DPI_SCALE();
        info.header.type = -4;
        info.header.size = (uint)Marshal.SizeOf(typeof(SET_DPI_SCALE));
        info.header.adapterId = adapterId;
        info.header.id = sourceId;
        info.scaleRel = rel;
        return DisplayConfigSetDeviceInfo(ref info);
    }
}
"@
$perMonitorV2 = [IntPtr](-4)
[void][WorkstationCapture]::SetProcessDpiAwarenessContext($perMonitorV2)
[void][WorkstationCapture]::SetThreadDpiAwarenessContext($perMonitorV2)
[void][WorkstationCapture]::SetProcessDPIAware()

$scalePlan = @()
$initialScaleRel = -999
$scaleTargets = @()
if (-not [string]::IsNullOrWhiteSpace($Scales)) {
    foreach ($part in ($Scales -split '[,\s]+')) {
        if ($part -eq '') { continue }
        $value = 0
        if (-not [int]::TryParse($part, [ref]$value)) {
            throw "无法解析 -Scales 中的 '$part'。"
        }
        if ($value -ne 100 -and $value -ne 125 -and $value -ne 150) {
            throw "仅支持 -Scales 100、125、150，收到 $value。"
        }
        $scaleTargets += $value
    }
}
if ($scaleTargets.Count -gt 0) {
    $minRel = 0
    $curRel = 0
    $maxRel = 0
    $rc = [WorkstationCapture]::GetScale([ref]$minRel, [ref]$curRel, [ref]$maxRel)
    if ($rc -ne 0) { throw "读取显示器 DPI 步进失败（rc=$rc）。" }
    $initialScaleRel = $curRel
    $currentPercent = [int][math]::Round([double][WorkstationCapture]::GetDpiForSystem() * 100 / 96)
    $recommendedPercent = $currentPercent - 25 * $curRel
    foreach ($target in $scaleTargets) {
        $delta = $target - $recommendedPercent
        if (($delta % 25) -ne 0) {
            throw "目标倍率 $target% 不在当前显示器的 25% 标准步进上（推荐倍率 $recommendedPercent%）。"
        }
        $rel = [int]($delta / 25)
        if ($rel -lt $minRel -or $rel -gt $maxRel) {
            throw "目标倍率 $target% 超出显示器允许范围（步进 $minRel..$maxRel）。"
        }
        $scalePlan += [pscustomobject]@{ Percent = $target; Rel = $rel }
    }
}

function Capture-Skin([string]$skinId, [int]$requestedPercent) {
    $proc = Start-Process -FilePath $ExePath -ArgumentList @("-skin", $skinId) -PassThru
    try {
        $deadline = (Get-Date).AddMilliseconds($WaitMs + 6000)
        $hwnd = [IntPtr]::Zero
        while ((Get-Date) -lt $deadline) {
            $proc.Refresh()
            if ($proc.HasExited) { throw "workstation 提前退出（退出码 $($proc.ExitCode)）。" }
            if ($proc.MainWindowHandle -ne [IntPtr]::Zero) {
                $hwnd = $proc.MainWindowHandle
                break
            }
            Start-Sleep -Milliseconds 100
        }
        if ($hwnd -eq [IntPtr]::Zero) { throw "未找到 workstation 主窗口。" }
        Start-Sleep -Milliseconds $WaitMs
        $rect = New-Object WorkstationCapture+RECT
        if (-not [WorkstationCapture]::GetWindowRect($hwnd, [ref]$rect)) { throw "GetWindowRect 失败。" }
        $width = $rect.Right - $rect.Left
        $height = $rect.Bottom - $rect.Top
        if ($width -le 0 -or $height -le 0) { throw "窗口尺寸无效: ${width}x${height}" }
        $dpi = [int][WorkstationCapture]::GetDpiForWindow($hwnd)
        if ($dpi -le 0) { throw "GetDpiForWindow 返回无效值 $dpi。" }
        $scale = [math]::Round($dpi * 100 / 96)
        if ($requestedPercent -gt 0 -and $scale -ne $requestedPercent) {
            throw "窗口 DPI $dpi 对应 $scale%，与请求的 $requestedPercent% 不一致。"
        }
        $bitmap = New-Object System.Drawing.Bitmap($width, $height)
        $graphics = [System.Drawing.Graphics]::FromImage($bitmap)
        $hdc = $graphics.GetHdc()
        $ok = $false
        try {
            $ok = [WorkstationCapture]::PrintWindow($hwnd, $hdc, 2)
            if (-not $ok) { $ok = [WorkstationCapture]::PrintWindow($hwnd, $hdc, 0) }
        } finally {
            $graphics.ReleaseHdc($hdc)
            $graphics.Dispose()
        }
        if (-not $ok) {
            $bitmap.Dispose()
            throw "PrintWindow 截图失败。"
        }
        $stamp = (Get-Date).ToString("yyyyMMdd-HHmmss-fff")
        $baseName = "$skinId-${scale}pct-$stamp"
        $file = "$baseName.png"
        $path = Join-Path $OutDir $file
        $bitmap.Save($path, [System.Drawing.Imaging.ImageFormat]::Png)
        $bitmap.Dispose()
        $meta = [pscustomobject]@{
            skin           = $skinId
            file           = $file
            commit         = $gitState.Rev
            tree           = $gitState.Tree
            git_clean      = $gitState.Clean
            exe_sha256     = $exeSha256
            exe_revision   = $exeInfo.Revision
            exe_modified   = $exeInfo.Modified
            window_width   = $width
            window_height  = $height
            window_dpi     = $dpi
            scale_percent  = $scale
            captured_at    = (Get-Date -Format 'yyyy-MM-dd HH:mm:ss zzz')
        }
        $metaPath = Join-Path $OutDir "$baseName.json"
        $meta | ConvertTo-Json | Set-Content -LiteralPath $metaPath -Encoding UTF8
        Write-Host "已保存: $path"
    } finally {
        if ($proc -and -not $proc.HasExited) {
            [void]$proc.CloseMainWindow()
            if (-not $proc.WaitForExit(3000)) { $proc.Kill() }
        }
    }
}

$skins = if ($AllSkins) { @("obsidian", "paper", "studio", "terminal") } else { @($Skin) }
try {
    if ($scalePlan.Count -eq 0) {
        foreach ($id in $skins) {
            Capture-Skin $id 0
        }
    } else {
        foreach ($entry in $scalePlan) {
            $rc = [WorkstationCapture]::SetScale($entry.Rel)
            if ($rc -ne 0) { throw "设置显示倍率 $($entry.Percent)% 失败（rc=$rc）。" }
            Start-Sleep -Milliseconds 900
            foreach ($id in $skins) {
                Capture-Skin $id $entry.Percent
            }
        }
    }
} finally {
    if ($initialScaleRel -ne -999) {
        $restore = [WorkstationCapture]::SetScale($initialScaleRel)
        if ($restore -ne 0) { Write-Warning "恢复原始显示倍率失败（rc=$restore）。" }
    }
    if (-not [string]::IsNullOrEmpty($tempExe) -and (Test-Path -LiteralPath $tempExe)) {
        Remove-Item -LiteralPath $tempExe -Force -ErrorAction SilentlyContinue
    }
}
