param(
    [Parameter(Mandatory)] [string]$OutDir,
    [ValidateSet("obsidian", "paper", "studio", "terminal")] [string]$Skin = "obsidian",
    [switch]$AllSkins,
    [string]$ExePath = "",
    [int]$WaitMs = 2500
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

$repoRoot = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
if ([string]::IsNullOrWhiteSpace($ExePath)) {
    $ExePath = Join-Path $repoRoot "klinechart-workstation.exe"
    if (-not (Test-Path $ExePath)) {
        Push-Location $repoRoot
        try {
            $env:CGO_ENABLED = "0"
            go build -o $ExePath ./examples/workstation
            if ($LASTEXITCODE -ne 0) { throw "构建 workstation 失败。" }
        } finally {
            Pop-Location
        }
    }
}
if (-not (Test-Path $OutDir)) {
    New-Item -ItemType Directory -Path $OutDir -Force | Out-Null
}

$gitRev = "unknown"
$gitTree = "unknown"
$gitClean = $false
try {
    $rev = @(& git -C $repoRoot rev-parse HEAD 2>$null)
    if ($LASTEXITCODE -eq 0 -and $rev.Count -gt 0) { $gitRev = ([string]$rev[0]).Trim() }
    $tree = @(& git -C $repoRoot rev-parse 'HEAD^{tree}' 2>$null)
    if ($LASTEXITCODE -eq 0 -and $tree.Count -gt 0) { $gitTree = ([string]$tree[0]).Trim() }
    $gitClean = @(& git -C $repoRoot status --porcelain --untracked-files=all 2>$null).Count -eq 0
} catch {}
$appliedDPI = 96
try {
    $dpiValue = (Get-ItemProperty 'HKCU:\Control Panel\Desktop\WindowMetrics' -Name AppliedDPI -ErrorAction SilentlyContinue).AppliedDPI
    if ($null -ne $dpiValue -and [int]$dpiValue -gt 0) { $appliedDPI = [int]$dpiValue }
} catch {}

Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Runtime.InteropServices;
public static class WorkstationCapture {
    [StructLayout(LayoutKind.Sequential)]
    public struct RECT { public int Left, Top, Right, Bottom; }
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr hWnd, out RECT rect);
    [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr hWnd, IntPtr hdcBlt, uint flags);
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
}
"@
[void][WorkstationCapture]::SetProcessDPIAware()

function Capture-Skin([string]$skinId) {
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
        $scale = [math]::Round($appliedDPI * 100 / 96)
        $stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
        $file = "$skinId-${scale}pct-$stamp.png"
        $path = Join-Path $OutDir $file
        $bitmap.Save($path, [System.Drawing.Imaging.ImageFormat]::Png)
        $bitmap.Dispose()
        $meta = [pscustomobject]@{
            skin          = $skinId
            file          = $file
            commit        = $gitRev
            tree          = $gitTree
            git_clean     = $gitClean
            window_width  = $width
            window_height = $height
            applied_dpi   = $appliedDPI
            scale_percent = $scale
            captured_at   = (Get-Date -Format 'yyyy-MM-dd HH:mm:ss zzz')
        }
        $metaPath = Join-Path $OutDir "$skinId-${scale}pct.json"
        $meta | ConvertTo-Json | Set-Content -LiteralPath $metaPath -Encoding UTF8
        Write-Host "已保存: $path"
    } finally {
        if ($proc -and -not $proc.HasExited) {
            [void]$proc.CloseMainWindow()
            if (-not $proc.WaitForExit(3000)) { $proc.Kill() }
        }
    }
}

if ($AllSkins) {
    foreach ($id in @("obsidian", "paper", "studio", "terminal")) {
        Capture-Skin $id
    }
} else {
    Capture-Skin $Skin
}
