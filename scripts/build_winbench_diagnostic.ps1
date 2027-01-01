Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

function Set-DiagnosticSource([string]$Path, [hashtable]$Edits) {
    $source = [IO.File]::ReadAllText($Path)
    foreach ($anchor in $Edits.Keys) {
        if ($source.IndexOf($anchor, [StringComparison]::Ordinal) -lt 0 -or
            $source.IndexOf($anchor, [StringComparison]::Ordinal) -ne $source.LastIndexOf($anchor, [StringComparison]::Ordinal)) {
            throw "Expected a unique hook in $Path at $anchor"
        }
        $source = $source.Replace($anchor, $Edits[$anchor])
    }
    [IO.File]::WriteAllText($Path, $source, [Text.UTF8Encoding]::new($false))
}

$root = Split-Path -Parent $PSScriptRoot
$tempRoot = [IO.Path]::GetTempPath()
$scratch = Join-Path $tempRoot ("winbench-diag-" + [guid]::NewGuid().ToString("N"))
$previousWork = $env:GOWORK
$previousCgo = $env:CGO_ENABLED
Push-Location $root
try {
    $env:GOWORK = "off"
    $env:CGO_ENABLED = "0"
    $module = "github.com/nsgo-dev/nsgo"
    $dep = go mod download -json $module | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0 -or $dep.Version -ne "v0.8.0" -or $dep.Sum -cne "h1:dUFJDvkKytMmQjH/sy3ef6+VFCi/T0F8J/ID4qN+3ww=") {
        throw "WinBench diagnostic hooks require the pinned NSGo v0.8.0 module"
    }

    # Go prohibits overlays inside GOMODCACHE. Instrument a private copy of the pinned archive.
    New-Item -ItemType Directory -Path $scratch | Out-Null
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    [IO.Compression.ZipFile]::ExtractToDirectory($dep.Zip, $scratch)
    $nsgo = Join-Path $scratch "$module@$($dep.Version)"
    $mod = Join-Path $scratch "diagnostic.mod"
    Copy-Item -LiteralPath "go.mod" -Destination $mod
    Copy-Item -LiteralPath "go.sum" -Destination (Join-Path $scratch "diagnostic.sum")
    go mod edit "-modfile=$mod" "-replace=$module=$nsgo"
    if ($LASTEXITCODE -ne 0) { throw "Cannot prepare diagnostic module" }

    $import = 'import ( diag "github.com/shenjing023/KLineChart-nsgo/cmd/winbench/diag"' + "`n"
    Set-DiagnosticSource (Join-Path $nsgo "internal/engine/engine.go") @{
        'import (' = $import
        'type message struct {' = 'type message struct { diagnostic int;'
        'class, key, barrier := classifyMessage(&m)' = @'
class, key, barrier := classifyMessage(&m)
reason := class.String()
switch {
case m.frame: reason = "frame"
case m.frameWindow != frameWindowUnknown: reason = "frameWindow"
case m.resize != nil: reason = "resize"
case m.env != nil: reason = "environment"
case m.tokens != nil: reason = "tokens"
case m.fonts: reason = "fonts"
case m.at != nil: reason = "pressAt"
case m.keyDown != nil: reason = m.keyDown.event.Kind.String()
case class == MessageCoalescableInput || class == MessageDiscreteInput: reason = m.event.Kind.String()
}
m.diagnostic = diag.Enqueue(reason, uint32(m.event.ID))
'@
        'case <-e.wake:' = 'case <-e.wake: diag.Mark("engine.wake", -1)'
        'taken = carry' = 'diag.Mark("engine.carry", -1); taken = carry'
        'm := &taken[i]' = 'm := &taken[i]; diag.Dispatch(m.diagnostic)'
        'm.fn()' = 'm.fn(); diag.Mark("post.callback.end", -1)'
        'committed := commit(start)' = 'diag.Mark("commit.begin", -1); committed := commit(start); diag.Mark("commit.end", -1)'
    }
    Set-DiagnosticSource (Join-Path $nsgo "internal/platform/windows/windows.go") @{
        'import (' = $import
        'if w.ignoreTestInput(message) {' = @'
if w.primary {
    kind := ""
    switch message {
    case wmMouseMove: kind = "WM_MOUSEMOVE"
    case wmLButtonDown: kind = "WM_LBUTTONDOWN"
    case wmLButtonUp: kind = "WM_LBUTTONUP"
    case wmMouseLeave: kind = "WM_MOUSELEAVE"
    case wmCaptureChanged: kind = "WM_CAPTURECHANGED"
    }
    if kind != "" {
        extra, _, _ := getMessageExtraInfo.Call()
        point := lParam
        if message == wmCaptureChanged || message == wmMouseLeave { extra, point = 0, 0 }
        defer diag.EndMouse(diag.BeginMouse(kind, point, extra, uint32(wParam)))
    }
}
if w.ignoreTestInput(message) {
'@
        'type window struct {' = 'type window struct { diagnosticSeq uint64;'
        'case driver.ItemCanvas:' = 'case driver.ItemCanvas: diag.Invalidate(w.diagnosticSeq, uint32(v.id), v.viewProps().TestID)'
        'if w.batches.PushCommit(seq, b)' = 'diag.Native("mount.queue", seq, 0); if w.batches.PushCommit(seq, b)'
        'driver.Apply(b, w.apply)' = 'diag.Native("apply.begin", c.Seq, 0); w.diagnosticSeq = c.Seq; driver.Apply(b, w.apply); w.diagnosticSeq = 0; diag.Native("apply.end", c.Seq, 0)'
    }
    Set-DiagnosticSource (Join-Path $nsgo "internal/platform/windows/gfx.go") @{
        'import (' = $import
        'type swapChain struct {' = 'type swapChain struct { diagnostic diag.SwapChain;'
        'releaseAll(&s.target, &s.swap)' = 'if s.swap != nil { s.diagnostic.Release(s.swap.ptr(), s.swap.vtbl) }; releaseAll(&s.target, &s.swap)'
    }
    Set-DiagnosticSource (Join-Path $nsgo "internal/platform/windows/paint.go") @{
        'import (' = $import
        'type painter struct {' = 'type painter struct { diagnostic diag.Frame;'
        'changed, drawn, changedAll, all := w.frameDamage(client, whole)' = @'
changed, drawn, changedAll, all := w.frameDamage(client, whole)
p.diagnostic.ChangedAll, p.diagnostic.DrawAll = changedAll, all
if changedAll { p.diagnostic.ChangedPixels = client.area() }
if all { p.diagnostic.DrawnPixels = client.area() }
for _, r := range changed { p.diagnostic.ChangedPixels += r.area() }
for _, r := range drawn { p.diagnostic.DrawnPixels += r.area() }
'@
        'func (w *window) frame() {' = 'func (w *window) frame() { diag.Native("frame.begin", w.appliedSeq, 0)'
        "`tdc.call(rtBeginDraw)" = 'diag.Native("draw.begin", w.appliedSeq, 0); dc.call(rtBeginDraw)'
        'hr := dc.call(rtEndDraw, 0, 0)' = 'diag.Native("enddraw.begin", w.appliedSeq, 0); hr := dc.call(rtEndDraw, 0, 0); diag.Native("enddraw.end", w.appliedSeq, hr); diag.DrawEnd(w.appliedSeq, hr, p.diagnostic)'
        'presentHR := w.swap.present(changed, changedAll, w.gpuPresent)' = 'diag.Native("present.begin", w.appliedSeq, 0); presentHR := w.swap.present(changed, changedAll, w.gpuPresent); if w.primary { w.swap.diagnostic.Presented(w.appliedSeq, presentHR, w.swap.swap.ptr(), w.swap.swap.vtbl) } else { diag.Native("present.end", w.appliedSeq, presentHR) }'
    }
    Set-DiagnosticSource (Join-Path $nsgo "internal/platform/windows/canvascache.go") @{
        'import (' = $import
        'func (p *painter) canvas(v *view, width, height float32) {' = @'
func (p *painter) canvas(v *view, width, height float32) {
    p.diagnostic.CanvasCalls++
    id := v.viewProps().TestID
    var work diag.Canvas
    if diag.TrackCanvas(id) {
        work.Ops = len(v.drawing.Ops)
        work.Bitmap = len(v.drawing.Images) == 1 && v.drawing.Images[0].Offscreen != nil
        if id == "bench-chart-plot" && work.Bitmap { p.diagnostic.PlotBitmapCalls++ }
        area := v.area
        if len(p.areas) == 1 { area = area.intersect(p.areas[0]) }
        work.Pixels = -1
        if !unknown(area) && area != noArea {
            client := rect{0, 0, int32(p.targetWidth), int32(p.targetHeight)}
            work.Pixels = pixels(area, float64(p.scale)).intersect(client).area()
        }
        prior := p.diagnostic.ListRecordings
        defer func() {
            work.Recordings = p.diagnostic.ListRecordings - prior
            work.End(p.w.appliedSeq, uint32(v.id), id)
        }()
        work.Begin()
    }
'@
        'p.dc.call(dcDrawImage, list.ptr(), 0, 0, d2dInterpolationLinear, 0)' = 'work.ListDraws++; p.dc.call(dcDrawImage, list.ptr(), 0, 0, d2dInterpolationLinear, 0)'
        '(list *comObject, waited bool) {' = '(list *comObject, waited bool) { p.diagnostic.ListRecordings++'
    }

    $source = Join-Path $root "cmd/winbench/diag/trace_windows.go"
    $copy = Join-Path $scratch "trace_windows.go"
    Copy-Item -LiteralPath $source -Destination $copy
    Set-DiagnosticSource $copy @{ 'const Enabled = false' = 'const Enabled = true' }
    $bench = Join-Path $root "cmd/winbench/main_windows.go"
    $benchCopy = Join-Path $scratch "main_windows.go"
    Copy-Item -LiteralPath $bench -Destination $benchCopy
    Set-DiagnosticSource $benchCopy @{ 'mi: mouseInput{' = 'mi: mouseInput{dwExtraInfo: diag.TagMouse(screenX, screenY, flags),' }
    $view = Join-Path $root "view.go"
    $viewCopy = Join-Path $scratch "view.go"
    Copy-Item -LiteralPath $view -Destination $viewCopy
    Set-DiagnosticSource $viewCopy @{
        'import (' = $import
        'res.Dirty &^= gfx.DirtyCursor' = 'diag.Mark("cursor.unchanged", -1); res.Dirty &^= gfx.DirtyCursor'
    }
    $overlay = Join-Path $scratch "overlay.json"
    $json = @{ Replace = @{ $source = $copy; $bench = $benchCopy; $view = $viewCopy } } | ConvertTo-Json
    [IO.File]::WriteAllText($overlay, $json, [Text.UTF8Encoding]::new($false))
    $flags = @("-modfile=$mod", "-overlay=$overlay", "-trimpath")
    go test @flags -count=1 ./cmd/winbench/...
    if ($LASTEXITCODE -ne 0) { throw "WinBench diagnostic tests failed" }
    go build @flags -ldflags="-s -w" -o winbench-diagnostic.exe ./cmd/winbench
    if ($LASTEXITCODE -ne 0) { throw "WinBench diagnostic build failed" }
    Get-FileHash -Algorithm SHA256 -LiteralPath "winbench-diagnostic.exe"
} finally {
    $env:GOWORK = $previousWork
    $env:CGO_ENABLED = $previousCgo
    Pop-Location
    if ((Test-Path -LiteralPath $scratch) -and
        [IO.Path]::GetDirectoryName([IO.Path]::GetFullPath($scratch)) -eq $tempRoot.TrimEnd('\')) {
        Remove-Item -LiteralPath $scratch -Recurse -Force
    }
}
