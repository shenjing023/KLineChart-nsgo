Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

$scriptsDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$repoRoot = Split-Path -Parent $scriptsDir
. (Join-Path $scriptsDir "winbench_official.ps1")

$failures = 0
function Fail([string] $message) {
    $script:failures++
    Write-Host "FAIL $message" -ForegroundColor Red
}
function Pass([string] $message) {
    Write-Host "PASS $message"
}

function Get-Fixture([string] $name) {
    $path = Join-Path $scriptsDir (Join-Path "testdata/winbench" $name)
    $parsed = Get-Content -Raw -Encoding UTF8 $path | ConvertFrom-Json
    return @($parsed)
}

function New-OfficialContext {
    return @{
        Quick = $false
        Runs = 3
        Profile = "both"
        Bars = 100000
        DragSeconds = 30
        LiveTicks = 300
        OSCaption = "Microsoft Windows 11 专业版"
        GitOk = $true
        GitClean = $true
        GitRev = ("a" * 40)
        GitTree = ("b" * 40)
    }
}

function Assert-FixtureFailures {
    param([string] $Name, [string[]] $Expected)
    $context = New-OfficialContext
    $got = @(Test-WinBenchOfficial -Results (Get-Fixture $Name) @context)
    $joined = $got -join "`n"
    foreach ($needle in $Expected) {
        if ($joined -notmatch [regex]::Escape($needle)) {
            Fail "夹具 $Name 缺少未满足项 '$needle'；实际: $joined"
            return
        }
    }
    Pass "夹具 $Name 判定正确"
}

$context = New-OfficialContext
$valid = @(Test-WinBenchOfficial -Results (Get-Fixture "valid.json") @context)
if ($valid.Count -eq 0) {
    Pass "正式六条记录夹具通过"
} else {
    Fail ("合法夹具报告失败: " + ($valid -join " | "))
}

Assert-FixtureFailures -Name "missing-round.json" -Expected @("baseline 缺少第 3 轮")
Assert-FixtureFailures -Name "duplicate-round.json" -Expected @("baseline 第 1 轮重复 2 次", "baseline 缺少第 2 轮")
Assert-FixtureFailures -Name "non-official.json" -Expected @("features #2 的 official_fixture 不为真")
Assert-FixtureFailures -Name "metric-failure.json" -Expected @("features #2 的 pass_all 不为真")
Assert-FixtureFailures -Name "wrong-types.json" -Expected @("run_index 类型无效", "official_fixture 类型无效", "pass_all 类型无效")

function Invoke-WinBenchDirtyProbe {
    param([Parameter(Mandatory)] [string] $Root, [string] $Name = "")
    $state = Get-WinBenchGitState -Root $Root
    if (-not $state.Ok) {
        return [pscustomobject]@{ Skipped = $true; Created = $false; Reason = "git-failed"; Clean = $state.Clean; Marker = ""; Error = $state.Detail }
    }
    if (-not $state.Clean) {
        return [pscustomobject]@{ Skipped = $true; Created = $false; Reason = "dirty"; Clean = $state.Clean; Marker = ""; Error = "" }
    }
    if ([string]::IsNullOrEmpty($Name)) {
        $Name = ".winbench-worktree-check-" + [System.IO.Path]::GetRandomFileName() + ".tmp"
    }
    $marker = Join-Path $Root $Name
    $stream = $null
    $created = $false
    try {
        try {
            $stream = [System.IO.File]::Open($marker, [System.IO.FileMode]::CreateNew, [System.IO.FileAccess]::Write, [System.IO.FileShare]::None)
            $created = $true
        } catch {
            return [pscustomobject]@{ Skipped = $false; Created = $false; Reason = "create-failed"; Clean = $state.Clean; Marker = $marker; Error = $_.Exception.Message }
        }
        $bytes = [System.Text.Encoding]::ASCII.GetBytes("probe")
        $stream.Write($bytes, 0, $bytes.Length)
        $stream.Dispose()
        $stream = $null
        $dirty = Get-WinBenchGitState -Root $Root
        return [pscustomobject]@{ Skipped = $false; Created = $true; Reason = ""; Clean = $dirty.Clean; Marker = $marker; Error = $dirty.Detail }
    } finally {
        if ($null -ne $stream) { $stream.Dispose() }
        if ($created) { Remove-Item -LiteralPath $marker -Force -ErrorAction SilentlyContinue }
    }
}

$state = Get-WinBenchGitState -Root $repoRoot
if ($state.Ok -and $state.Clean) {
    Pass "真实检出工作树干净（$($state.Rev)）"
    $probe = Invoke-WinBenchDirtyProbe -Root $repoRoot
    if (-not $probe.Skipped -and $probe.Created -and -not $probe.Clean) {
        Pass "随机探针令工作树判定为脏"
    } else {
        Fail "脏树探针结果异常: skipped=$($probe.Skipped) created=$($probe.Created) clean=$($probe.Clean) error=$($probe.Error)"
    }
    $restored = Get-WinBenchGitState -Root $repoRoot
    if ($restored.Ok -and $restored.Clean -and -not (Test-Path -LiteralPath $probe.Marker)) {
        Pass "移除探针后恢复干净"
    } else {
        Fail "移除探针后工作树仍为脏或残留标记"
    }
} else {
    Fail "真实检出应为干净工作树: ok=$($state.Ok) clean=$($state.Clean) $($state.Detail)"
    $skipped = Invoke-WinBenchDirtyProbe -Root $repoRoot
    if ($skipped.Skipped -and -not $skipped.Created) {
        Pass "脏检出跳过写入探针"
    } else {
        Fail "脏检出仍尝试创建探针"
    }
}

# 临时 Git 仓库：已有同名受控文件的内容与哈希保持不变，随机探针创建后可清理。
$tempRepo = Join-Path ([System.IO.Path]::GetTempPath()) ("winbench-tests-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tempRepo -Force | Out-Null
try {
    & git -C $tempRepo init -q 2>$null | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "git init failed" }
    & git -C $tempRepo config user.name "winbench-test" | Out-Null
    & git -C $tempRepo config user.email "winbench-test@example.invalid" | Out-Null
    & git -C $tempRepo config core.autocrlf false | Out-Null
    $keepName = ".winbench-worktree-check.tmp"
    $keepPath = Join-Path $tempRepo $keepName
    [System.IO.File]::WriteAllText($keepPath, "keep-me", [System.Text.UTF8Encoding]::new($false))
    & git -C $tempRepo add $keepName | Out-Null
    & git -C $tempRepo commit -q -m "seed" | Out-Null
    $hashBefore = (Get-FileHash -Algorithm SHA256 -LiteralPath $keepPath).Hash
    $collide = Invoke-WinBenchDirtyProbe -Root $tempRepo -Name $keepName
    $hashAfter = (Get-FileHash -Algorithm SHA256 -LiteralPath $keepPath).Hash
    $textAfter = [System.IO.File]::ReadAllText($keepPath)
    if (-not $collide.Created -and $collide.Reason -eq "create-failed" -and $hashAfter -eq $hashBefore -and $textAfter -eq "keep-me") {
        Pass "独占创建遇同名文件时不覆盖不删除"
    } else {
        Fail "同名文件保护失败: created=$($collide.Created) reason=$($collide.Reason) hashSame=$($hashAfter -eq $hashBefore)"
    }
    $tempState = Get-WinBenchGitState -Root $tempRepo
    if (-not $tempState.Clean) {
        Fail "临时仓库夹具未保持干净"
    }
    $fresh = Invoke-WinBenchDirtyProbe -Root $tempRepo
    $tempRestored = Get-WinBenchGitState -Root $tempRepo
    if ($fresh.Created -and -not $fresh.Clean -and $tempRestored.Clean -and -not (Test-Path -LiteralPath $fresh.Marker)) {
        Pass "随机探针在临时仓库创建并清理"
    } else {
        Fail "随机探针在临时仓库结果异常: created=$($fresh.Created) clean=$($fresh.Clean) restored=$($tempRestored.Clean)"
    }
} catch {
    Fail "临时 Git 仓库验证失败: $($_.Exception.Message)"
} finally {
    Remove-Item -LiteralPath $tempRepo -Recurse -Force -ErrorAction SilentlyContinue
}

$powershell = Join-Path $env:SystemRoot "System32\WindowsPowerShell\v1.0\powershell.exe"
if (-not (Test-Path $powershell)) {
    $powershell = "powershell"
}
$scriptPath = Join-Path $scriptsDir "run_winbench.ps1"
$rejections = @(
    @{ Name = "拒绝 -Quick"; Args = @("-RequireOfficial", "-Quick"); Expect = "快速模式" },
    @{ Name = "拒绝单场景"; Args = @("-RequireOfficial", "-Profile", "baseline"); Expect = "-Profile" },
    @{ Name = "拒绝非正式轮数"; Args = @("-RequireOfficial", "-Runs", "1"); Expect = "-Runs" },
    @{ Name = "拒绝非正式拖动时长"; Args = @("-RequireOfficial", "-DragSeconds", "6"); Expect = "-DragSeconds" }
)
foreach ($case in $rejections) {
    $previous = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        $output = & $powershell -NoProfile -ExecutionPolicy Bypass -File $scriptPath @($case.Args) 2>&1 | Out-String
        $code = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $previous
    }
    if ($code -eq 0) {
        Fail "$($case.Name): 退出码为 0"
    } elseif ($output -notmatch [regex]::Escape($case.Expect)) {
        Fail "$($case.Name): 输出未列明 '$($case.Expect)': $output"
    } else {
        Pass "$($case.Name)（退出码 $code）"
    }
}

if ($failures -gt 0) {
    throw "WinBench 严格判定测试失败 $failures 项。"
}
Write-Host "All WinBench official checks passed."
