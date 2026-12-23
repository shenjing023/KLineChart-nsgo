# Shared formal-verdict checks for scripts/run_winbench.ps1 and its fixture tests.

function Get-WinBenchGitState {
    param([Parameter(Mandatory)] [string] $Root)
    $state = [pscustomobject]@{ Ok = $true; Clean = $false; Rev = "unknown"; Tree = "unknown"; Detail = "" }
    $details = New-Object System.Collections.Generic.List[string]
    try {
        $rev = @(& git -C $Root rev-parse HEAD 2>$null)
        $revCode = $LASTEXITCODE
        $tree = @(& git -C $Root rev-parse 'HEAD^{tree}' 2>$null)
        $treeCode = $LASTEXITCODE
        $status = @(& git -C $Root status --porcelain --untracked-files=all 2>$null)
        $statusCode = $LASTEXITCODE
        if ($revCode -ne 0 -or $rev.Count -eq 0) {
            $state.Ok = $false
            $details.Add("git rev-parse HEAD 退出码 $revCode")
        } else {
            $state.Rev = ([string]$rev[0]).Trim()
        }
        if ($treeCode -ne 0 -or $tree.Count -eq 0) {
            $state.Ok = $false
            $details.Add("git rev-parse HEAD^{tree} 退出码 $treeCode")
        } else {
            $state.Tree = ([string]$tree[0]).Trim()
        }
        if ($statusCode -ne 0) {
            $state.Ok = $false
            $details.Add("git status 退出码 $statusCode")
        } else {
            $state.Clean = $status.Count -eq 0
        }
    } catch {
        $state.Ok = $false
        $details.Add($_.Exception.Message)
    }
    $state.Detail = ($details -join "; ")
    return $state
}

function Test-WinBenchInteger {
    param([AllowNull()] $Value)
    return ($Value -is [int]) -or ($Value -is [long]) -or ($Value -is [int16]) -or ($Value -is [byte])
}

function Test-WinBenchOfficial {
    param(
        [AllowEmptyCollection()] [object[]] $Results = @(),
        [bool] $Quick = $false,
        [int] $Runs = 3,
        [string] $Profile = "both",
        [int] $Bars = 100000,
        [int] $DragSeconds = 30,
        [int] $LiveTicks = 300,
        [string] $OSCaption = "",
        [bool] $GitOk = $true,
        [bool] $GitClean = $false,
        [string] $GitRev = "",
        [string] $GitTree = ""
    )
    $failures = New-Object System.Collections.Generic.List[string]
    if ($Quick) { $failures.Add("快速模式（-Quick）不能作为正式验收") }
    if ($Runs -ne 3) { $failures.Add("-Runs 必须为 3（当前 $Runs）") }
    if ($Profile -ne "both") { $failures.Add("-Profile 必须为 both（当前 $Profile）") }
    if ($Bars -ne 100000) { $failures.Add("-Bars 必须为 100000（当前 $Bars）") }
    if ($DragSeconds -ne 30) { $failures.Add("-DragSeconds 必须为 30（当前 $DragSeconds）") }
    if ($LiveTicks -ne 300) { $failures.Add("-LiveTicks 必须为 300（当前 $LiveTicks）") }
    if ($OSCaption -notmatch 'Windows 11') { $failures.Add("系统必须为 Windows 11（当前 '$OSCaption'）") }
    if (-not $GitOk) { $failures.Add("Git 命令校验失败") }
    if (-not $GitClean) { $failures.Add("工作树不干净（存在已修改或未跟踪文件）") }
    if ($GitRev -notmatch '^[0-9a-f]{40}$') { $failures.Add("提交 SHA 无效（当前 '$GitRev'）") }
    if ($GitTree -notmatch '^[0-9a-f]{40}$') { $failures.Add("树 SHA 无效（当前 '$GitTree'）") }

    $records = @($Results)
    if ($records.Count -ne 6) { $failures.Add("需要 6 条完整记录（当前 $($records.Count) 条）") }
    $validKinds = @("baseline", "features")
    $kindIndices = @{
        baseline = New-Object System.Collections.Generic.List[int]
        features = New-Object System.Collections.Generic.List[int]
    }
    foreach ($r in $records) {
        $props = $r.PSObject.Properties
        $kindVal = if ($null -ne $props["profile"]) { $props["profile"].Value } else { $null }
        $indexVal = if ($null -ne $props["run_index"]) { $props["run_index"].Value } else { $null }
        $fixtureVal = if ($null -ne $props["official_fixture"]) { $props["official_fixture"].Value } else { $null }
        $passVal = if ($null -ne $props["pass_all"]) { $props["pass_all"].Value } else { $null }
        $kindOk = ($kindVal -is [string]) -and ($validKinds -contains $kindVal)
        $indexOk = Test-WinBenchInteger $indexVal
        $labelKind = if ($kindVal -is [string]) { $kindVal } else { "<非字符串>" }
        $labelIndex = if ($null -eq $indexVal) { "<缺失>" } else { "$indexVal" }
        if (-not ($kindVal -is [string])) {
            $failures.Add("记录 profile 类型无效（$labelIndex）")
        } elseif (-not $kindOk) {
            $failures.Add("未知场景 '$kindVal'（第 $labelIndex 轮）")
        }
        if (-not $indexOk) {
            $failures.Add("$labelKind 记录的 run_index 类型无效（$labelIndex）")
        }
        if (-not ($fixtureVal -is [bool])) {
            $failures.Add("$labelKind #$labelIndex 的 official_fixture 类型无效")
        } elseif (-not $fixtureVal) {
            $failures.Add("$labelKind #$labelIndex 的 official_fixture 不为真")
        }
        if (-not ($passVal -is [bool])) {
            $failures.Add("$labelKind #$labelIndex 的 pass_all 类型无效")
        } elseif (-not $passVal) {
            $failures.Add("$labelKind #$labelIndex 的 pass_all 不为真")
        }
        if ($kindOk -and $indexOk) {
            $kindIndices[$kindVal].Add([int]$indexVal)
        }
    }
    foreach ($kind in $validKinds) {
        $indices = $kindIndices[$kind]
        foreach ($n in 1..3) {
            $count = @($indices | Where-Object { $_ -eq $n }).Count
            if ($count -eq 0) {
                $failures.Add("${kind} 缺少第 $n 轮")
            } elseif ($count -gt 1) {
                $failures.Add("${kind} 第 $n 轮重复 $count 次")
            }
        }
        foreach ($idx in $indices) {
            if ($idx -lt 1 -or $idx -gt 3) {
                $failures.Add("${kind} 轮次编号超出 1-3（$idx）")
            }
        }
    }
    return $failures.ToArray()
}
