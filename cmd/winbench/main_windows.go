//go:build windows

// Command winbench runs the Windows end-to-end chart benchmark harness.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	klinechart "github.com/shenjing023/KLineChart-nsgo"
	"github.com/shenjing023/KLineChart-nsgo/cmd/winbench/diag"
)

const (
	inputMouse            = 0
	mouseEventMove        = 0x0001
	mouseEventLeftDown    = 0x0002
	mouseEventLeftUp      = 0x0004
	mouseEventVirtualDesk = 0x4000
	mouseEventAbsolute    = 0x8000

	smCXScreen        = 0
	smCYScreen        = 1
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79

	swpNoSize     = 0x0001
	swpShowWindow = 0x0040
	hwndTopMost   = ^uintptr(0)
	hwndNoTopMost = ^uintptr(1)

	srcCopy = 0x00CC0020
	wmClose = 0x0010
	dibRGB  = 0
	biRGB   = 0
)

var (
	user32                       = syscall.NewLazyDLL("user32.dll")
	gdi32                        = syscall.NewLazyDLL("gdi32.dll")
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	winmm                        = syscall.NewLazyDLL("winmm.dll")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	procGetClientRect            = user32.NewProc("GetClientRect")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procClientToScreen           = user32.NewProc("ClientToScreen")
	procSetWindowPos             = user32.NewProc("SetWindowPos")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procSetWindowTextW           = user32.NewProc("SetWindowTextW")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	procSendInput                = user32.NewProc("SendInput")
	procGetDC                    = user32.NewProc("GetDC")
	procReleaseDC                = user32.NewProc("ReleaseDC")
	procGetDpiForWindow          = user32.NewProc("GetDpiForWindow")
	procMonitorFromWindow        = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW          = user32.NewProc("GetMonitorInfoW")
	procEnumDisplaySettingsW     = user32.NewProc("EnumDisplaySettingsW")
	procCreateCompatibleDC       = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC                 = gdi32.NewProc("DeleteDC")
	procCreateDIBSection         = gdi32.NewProc("CreateDIBSection")
	procSelectObject             = gdi32.NewProc("SelectObject")
	procDeleteObject             = gdi32.NewProc("DeleteObject")
	procBitBlt                   = gdi32.NewProc("BitBlt")
	procGetCurrentProcess        = kernel32.NewProc("GetCurrentProcess")
	procK32GetProcessMemoryInfo  = kernel32.NewProc("K32GetProcessMemoryInfo")
	procTimeBeginPeriod          = winmm.NewProc("timeBeginPeriod")
	procTimeEndPeriod            = winmm.NewProc("timeEndPeriod")
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winPoint struct {
	X, Y int32
}

type mouseInput struct {
	dx          int32
	dy          int32
	mouseData   uint32
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type winInput struct {
	typ uint32
	_   uint32
	mi  mouseInput
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type bitmapInfo struct {
	bmiHeader bitmapInfoHeader
	bmiColors [1]uint32
}

type processMemoryCounters struct {
	cb                         uint32
	pageFaultCount             uint32
	peakWorkingSetSize         uintptr
	workingSetSize             uintptr
	quotaPeakPagedPoolUsage    uintptr
	quotaPagedPoolUsage        uintptr
	quotaPeakNonPagedPoolUsage uintptr
	quotaNonPagedPoolUsage     uintptr
	pagefileUsage              uintptr
	peakPagefileUsage          uintptr
}

type screenProbe struct {
	retry     []byte
	firstMiss int
	screenDC  uintptr
	memDC     uintptr
	bmp       uintptr
	oldBmp    uintptr
	pixels    []byte
	w, h      int
}

func newScreenProbe(w, h int) (*screenProbe, error) {
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("invalid probe size %dx%d", w, h)
	}
	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, errors.New("GetDC(0) failed")
	}
	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		_, _, _ = procReleaseDC.Call(0, screenDC)
		return nil, errors.New("CreateCompatibleDC failed")
	}
	var bmi bitmapInfo
	bmi.bmiHeader.biSize = uint32(unsafe.Sizeof(bmi.bmiHeader))
	bmi.bmiHeader.biWidth = int32(w)
	bmi.bmiHeader.biHeight = -int32(h) // top-down BGRA
	bmi.bmiHeader.biPlanes = 1
	bmi.bmiHeader.biBitCount = 32
	bmi.bmiHeader.biCompression = biRGB

	var bits unsafe.Pointer
	bmp, _, _ := procCreateDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&bmi)),
		dibRGB,
		uintptr(unsafe.Pointer(&bits)),
		0, 0,
	)
	if bmp == 0 || bits == nil {
		_, _, _ = procDeleteDC.Call(memDC)
		_, _, _ = procReleaseDC.Call(0, screenDC)
		return nil, errors.New("CreateDIBSection failed")
	}
	oldBmp, _, _ := procSelectObject.Call(memDC, bmp)
	p := &screenProbe{
		screenDC: screenDC,
		memDC:    memDC,
		bmp:      bmp,
		oldBmp:   oldBmp,
		pixels:   unsafe.Slice((*byte)(bits), w*h*4),
		w:        w,
		h:        h,
	}
	if diag.Enabled {
		p.retry = make([]byte, w*h*4)
	}
	return p, nil
}

func (p *screenProbe) Close() {
	if p == nil {
		return
	}
	if p.oldBmp != 0 {
		_, _, _ = procSelectObject.Call(p.memDC, p.oldBmp)
	}
	if p.bmp != 0 {
		_, _, _ = procDeleteObject.Call(p.bmp)
	}
	if p.memDC != 0 {
		_, _, _ = procDeleteDC.Call(p.memDC)
	}
	if p.screenDC != 0 {
		_, _, _ = procReleaseDC.Call(0, p.screenDC)
	}
}

func (p *screenProbe) Capture(screenX, screenY int, dst []byte) error {
	diag.Mark("bitblt.begin", -1)
	ret, _, _ := procBitBlt.Call(
		p.memDC, 0, 0, uintptr(p.w), uintptr(p.h),
		p.screenDC, uintptr(screenX), uintptr(screenY), srcCopy,
	)
	diag.Mark("bitblt.end", -1)
	if ret == 0 {
		return errors.New("BitBlt from screen DC failed")
	}
	copy(dst, p.pixels)
	return nil
}

func getSystemMetrics(index int) int {
	v, _, _ := procGetSystemMetrics.Call(uintptr(index))
	return int(int32(v))
}

func sendMouse(screenX, screenY int, flags uint32) {
	vx := getSystemMetrics(smXVirtualScreen)
	vy := getSystemMetrics(smYVirtualScreen)
	vw := getSystemMetrics(smCXVirtualScreen)
	vh := getSystemMetrics(smCYVirtualScreen)
	if vw <= 1 {
		vw = max(1, getSystemMetrics(smCXScreen))
	}
	if vh <= 1 {
		vh = max(1, getSystemMetrics(smCYScreen))
	}
	ax := int32(math.Round(float64(screenX-vx) * 65535.0 / float64(vw-1)))
	ay := int32(math.Round(float64(screenY-vy) * 65535.0 / float64(vh-1)))
	in := winInput{
		typ: inputMouse,
		mi: mouseInput{
			dx:      ax,
			dy:      ay,
			dwFlags: flags | mouseEventAbsolute | mouseEventVirtualDesk,
		},
	}
	_, _, _ = procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func findProcessWindow(timeout time.Duration) (uintptr, error) {
	selfPID := uint32(os.Getpid())
	var found uintptr
	cb := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		var pid uint32
		_, _, _ = procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != selfPID {
			return 1
		}
		var cr winRect
		_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr)))
		if cr.Right-cr.Left >= 300 && cr.Bottom-cr.Top >= 200 {
			found = hwnd
			return 0
		}
		return 1
	})
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		found = 0
		_, _, _ = procEnumWindows.Call(cb, 0)
		if found != 0 {
			return found, nil
		}
		time.Sleep(30 * time.Millisecond)
	}
	return 0, errors.New("timed out waiting for visible benchmark window")
}

func windowDPI(hwnd uintptr) int {
	if procGetDpiForWindow.Find() == nil {
		if dpi, _, _ := procGetDpiForWindow.Call(hwnd); dpi > 0 {
			return int(dpi)
		}
	}
	return 96
}

func positionWindowVisible(hwnd uintptr, title string) (winPoint, winRect, error) {
	if ptr, err := syscall.UTF16PtrFromString(title); err == nil {
		_, _, _ = procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(ptr)))
		runtime.KeepAlive(ptr)
	}
	var wr winRect
	_, _, _ = procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
	winW := int(wr.Right - wr.Left)
	winH := int(wr.Bottom - wr.Top)
	scrW := getSystemMetrics(smCXScreen)
	scrH := getSystemMetrics(smCYScreen)

	posX, posY := 40, 40
	if posX+winW > scrW {
		posX = max(0, scrW-winW)
	}
	if posY+winH > scrH {
		posY = max(0, scrH-winH)
	}
	_, _, _ = procSetWindowPos.Call(hwnd, hwndTopMost, uintptr(posX), uintptr(posY), 0, 0, swpNoSize|swpShowWindow)
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	time.Sleep(200 * time.Millisecond)

	var cr winRect
	if ret, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr))); ret == 0 {
		return winPoint{}, winRect{}, errors.New("GetClientRect failed")
	}
	origin := winPoint{X: 0, Y: 0}
	if ret, _, _ := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin))); ret == 0 {
		return winPoint{}, winRect{}, errors.New("ClientToScreen failed")
	}
	return origin, cr, nil
}

func readProcessMemoryMB() (workingSetMB, peakWorkingSetMB, heapAllocMB float64) {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	heapAllocMB = float64(ms.HeapAlloc) / (1024 * 1024)
	if procK32GetProcessMemoryInfo.Find() == nil {
		h, _, _ := procGetCurrentProcess.Call()
		var pmc processMemoryCounters
		pmc.cb = uint32(unsafe.Sizeof(pmc))
		if ret, _, _ := procK32GetProcessMemoryInfo.Call(h, uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.cb)); ret != 0 {
			workingSetMB = round2(float64(pmc.workingSetSize) / (1024 * 1024))
			peakWorkingSetMB = round2(float64(pmc.peakWorkingSetSize) / (1024 * 1024))
		}
	}
	return
}

func main() {
	runIndex := flag.Int("run", 1, "Run index (1..3)")
	profile := flag.String("profile", "baseline", "Benchmark profile: baseline or features")
	barsCount := flag.Int("bars", benchBarCount, "Number of in-memory historical bars")
	dragSec := flag.Int("drag-seconds", 30, "Duration in seconds for drag & crosshair benchmark")
	liveTicks := flag.Int("live-ticks", 300, "Number of 10 Hz last-bar updates (300 = 30s)")
	outFile := flag.String("out", "", "Optional JSON output path")
	flag.Parse()
	if *profile != "baseline" && *profile != "features" {
		fmt.Fprintln(os.Stderr, "-profile must be baseline or features")
		os.Exit(2)
	}
	features := *profile == "features"
	rightOffset := 0
	if features {
		rightOffset = 8
	}

	if *barsCount < benchVisibleBars || *dragSec <= 0 || *liveTicks <= 0 {
		fmt.Fprintln(os.Stderr, "fixture needs at least 250 bars, positive drag duration and live tick count")
		os.Exit(2)
	}
	if diag.Enabled {
		if err := startDiagnostic(*outFile); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}

	// Improve Windows sleep precision from ~15.6ms to ~1ms during measurement.
	_, _, _ = procTimeBeginPeriod.Call(1)
	defer func() { _, _, _ = procTimeEndPeriod.Call(1) }()

	// Prepare all 100,000 bars in memory before starting the UI window so
	// generation time is excluded from first-frame latency (per PROJECT-SPEC).
	bars := makeBenchBars(*barsCount)
	lastBase := bars[len(bars)-1]

	var benchErr error
	var report runReport

	nsgo.Run(func(cx *core.Scope) core.Node {
		c := klinechart.New(cx, klinechart.Options{
			Height: benchWindowHeight,
			TestID: "bench-chart",
		})
		if features {
			c.SetRightOffsetBars(float64(rightOffset))
			c.SetCursorAxisBadgesVisible(true)
			c.SetLastPriceLineVisible(true)
			c.SetPaneLegendsVisible(true)
			if err := c.AddPane(klinechart.PaneOptions{ID: "macd", Label: "MACD (12,26,9)"}); err != nil {
				panic(err)
			}
			if err := c.AddIndicator("bench-macd", "MACD", "macd"); err != nil {
				panic(err)
			}
		}

		started := false
		layoutReady := make(chan struct{})
		closeOnce := func() {
			if !started {
				started = true
				close(layoutReady)
			}
		}

		go func() {
			defer func() {
				// Always release left button and unpin topmost before exiting.
				sendMouse(100, 100, mouseEventLeftUp)
			}()
			rep, err := executeBenchmark(cx, c, bars, lastBase, layoutReady, *runIndex, *dragSec, *liveTicks, *profile, rightOffset)
			report, benchErr = rep, err
			if hwnd, ferr := findProcessWindow(500 * time.Millisecond); ferr == nil {
				_, _, _ = procSetWindowPos.Call(hwnd, hwndNoTopMost, 0, 0, 0, 0, swpNoSize)
				_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
			}
			time.Sleep(400 * time.Millisecond)
			finishAndExit(report, benchErr, *outFile)
		}()

		return core.View{
			Style: core.Style{
				Width:      core.Pct(100),
				Height:     core.Pct(100),
				Background: core.RGBA(0x101722, 1),
			},
			OnLayout: func(b core.Bounds) {
				if b.Size.Height >= 140 {
					c.SetHeight(float64(b.Size.Height))
					closeOnce()
				}
			},
			Children: []core.Node{c.View()},
		}
	}, nsgo.WindowSize(benchWindowWidth, benchWindowHeight))

	finishAndExit(report, benchErr, *outFile)
}

func finishAndExit(report runReport, err error, outFile string) {
	if diag.Enabled {
		finishDiagnostic(report, err)
		return
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "[winbench] FAILED: %v\n", err)
		os.Exit(1)
	}
	raw, mErr := json.MarshalIndent(report, "", "  ")
	if mErr != nil {
		fmt.Fprintf(os.Stderr, "[winbench] marshal error: %v\n", mErr)
		os.Exit(1)
	}
	if outFile != "" {
		if wErr := os.WriteFile(outFile, raw, 0644); wErr != nil {
			fmt.Fprintf(os.Stderr, "[winbench] write %s: %v\n", outFile, wErr)
			os.Exit(1)
		}
	}
	fmt.Printf("Run #%d | DPI: %d (%d%%) | Client: %dx%d | Visible: %d bars | Probe: %.2f ms\n",
		report.RunIndex, report.DPI, report.ScalePercent,
		report.ClientPhysicalW, report.ClientPhysicalH, report.VisibleBars, report.ProbeBitBltMs)
	fmt.Printf("  First frame  : %6.2f ms (budget <= 2000 ms) [%s]\n", report.FirstFrameMs, passTag(report.PassFirstFrame))
	fmt.Printf("  Drag+Hover   : P50 %6.2f ms | P95 %6.2f ms (%d/%d matched, drag P95=%.2f, hover P95=%.2f) [%s]\n",
		report.DragAndHover.P50Ms, report.DragAndHover.P95Ms,
		report.DragAndHover.MatchedSamples, report.DragAndHover.TargetSamples,
		report.Drag.P95Ms, report.Hover.P95Ms, passTag(report.PassDragAndHover))
	fmt.Printf("  10 Hz Live   : P50 %6.2f ms | P95 %6.2f ms (%d/%d matched) [%s]\n",
		report.Live10Hz.P50Ms, report.Live10Hz.P95Ms,
		report.Live10Hz.MatchedSamples, report.Live10Hz.TargetSamples, passTag(report.PassLive10Hz))
	fmt.Printf("  Memory       : WorkingSet %.1f MB | Peak %.1f MB | GoHeap %.1f MB | Retained %.1f MB\n",
		report.WorkingSetMB, report.PeakWorkingSetMB, report.GoHeapAllocMB, report.GoHeapRetainedMB)
	os.Exit(0)
}

func passTag(ok bool) string {
	if ok {
		return "PASS"
	}
	return "FAIL"
}

// monitorRefresh reads the current mode of the specific monitor containing
// the benchmark window. Unknown is not a valid official refresh rate.
func monitorRefresh(hwnd uintptr) (string, int) {
	mon, _, _ := procMonitorFromWindow.Call(hwnd, 2)
	if mon == 0 {
		return "", 0
	}
	var info struct {
		Size          uint32
		Monitor, Work winRect
		Flags         uint32
		Device        [32]uint16
	}
	info.Size = uint32(unsafe.Sizeof(info))
	ok, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return "", 0
	}
	var mode [220]byte
	*(*uint16)(unsafe.Pointer(&mode[68])) = 220
	ok, _, _ = procEnumDisplaySettingsW.Call(uintptr(unsafe.Pointer(&info.Device[0])), ^uintptr(0), uintptr(unsafe.Pointer(&mode[0])))
	if ok == 0 {
		return syscall.UTF16ToString(info.Device[:]), 0
	}
	return syscall.UTF16ToString(info.Device[:]), int(*(*uint32)(unsafe.Pointer(&mode[184])))
}

func executeBenchmark(
	cx *core.Scope,
	c *klinechart.Chart,
	bars []klinechart.Bar,
	lastBase klinechart.Bar,
	layoutReady <-chan struct{},
	runIndex, dragSec, liveTicks int, profile string, rightOffset int,
) (runReport, error) {
	rep := runReport{
		Profile:         profile,
		RightOffsetBars: rightOffset,
		RunIndex:        runIndex,
		Timestamp:       time.Now().Format(time.RFC3339),
		BarCount:        len(bars),
		WindowLogicalW:  benchWindowWidth,
		WindowLogicalH:  benchWindowHeight,
	}

	select {
	case <-layoutReady:
	case <-time.After(5 * time.Second):
		return rep, errors.New("chart OnLayout did not fire within 5s")
	}

	hwnd, err := findProcessWindow(5 * time.Second)
	if err != nil {
		return rep, err
	}
	title := fmt.Sprintf("KLineChart-nsgo WinBench Run #%d (Do not move mouse)", runIndex)
	origin, cr, err := positionWindowVisible(hwnd, title)
	if err != nil {
		return rep, err
	}
	cw, ch := int(cr.Right-cr.Left), int(cr.Bottom-cr.Top)
	dpi := windowDPI(hwnd)
	scale := float64(dpi) / 96.0
	rep.ClientPhysicalW = cw
	rep.ClientPhysicalH = ch
	rep.DPI = dpi
	rep.ScalePercent = int(math.Round(scale * 100))
	rep.MonitorDevice, rep.MonitorRefreshHz = monitorRefresh(hwnd)
	rep.OfficialFixture = !diag.Enabled && rep.MonitorRefreshHz == 60 && dpi == 144 && cw == benchWindowWidth*3/2 && ch == benchWindowHeight*3/2 &&
		len(bars) == benchBarCount && dragSec == 30 && liveTicks == 300

	// Wait briefly for empty "No data" frame to settle cleanly.
	time.Sleep(350 * time.Millisecond)

	// Main ROI covering central candlestick + crosshair + tooltip area.
	gutterPx := int(math.Round(70 * scale))
	plotW := max(200, cw-gutterPx)
	mainX := int(origin.X) + int(float64(plotW)*0.18)
	mainY := int(origin.Y) + int(float64(ch)*0.08)
	mainW := max(160, int(float64(plotW)*0.56))
	mainH := max(160, int(float64(ch)*0.52))

	mainProbe, err := newScreenProbe(mainW, mainH)
	if err != nil {
		return rep, err
	}
	defer mainProbe.Close()

	beforeMain := make([]byte, mainW*mainH*4)
	afterMain := make([]byte, mainW*mainH*4)

	// Measure baseline BitBlt overhead (average of 5 captures).
	diag.Mark("calibration", -1)
	tCal := time.Now()
	for range 5 {
		if err := mainProbe.Capture(mainX, mainY, beforeMain); err != nil {
			return rep, err
		}
	}
	rep.ProbeBitBltMs = round2(float64(time.Since(tCal).Microseconds()) / 5000.0)

	// -------------------------------------------------------------------------
	// Phase 1: First Frame (in-memory 100k bars -> visible candles on screen)
	// -------------------------------------------------------------------------
	diag.Mark("first.before", -1)
	if err := mainProbe.Capture(mainX, mainY, beforeMain); err != nil {
		return rep, err
	}
	t0 := time.Now()
	setDone := make(chan error, 1)
	diag.Mark("first.submit", -1)
	cx.Post(func() {
		err := c.SetData(bars)
		if err == nil {
			c.ZoomAt(visibleSpan(true, rightOffset), 1)
		}
		setDone <- err
	})

	firstRead := afterMain
	firstFrameDeadline := time.Now().Add(10 * time.Second)
	var firstFrameDur time.Duration
	for time.Now().Before(firstFrameDeadline) {
		if err := mainProbe.Capture(mainX, mainY, firstRead); err != nil {
			return rep, err
		}
		if changedRows(beforeMain, firstRead, mainW, 15) >= 16 {
			firstFrameDur = time.Since(t0)
			diag.Mark("probe.match", -1)
			break
		}
		if diag.Enabled {
			firstRead = mainProbe.miss()
		}
		time.Sleep(1 * time.Millisecond)
	}
	if diag.Enabled {
		mainProbe.finishProbe("first", beforeMain, afterMain, 15, 1)
	}
	if err := <-setDone; err != nil {
		return rep, fmt.Errorf("SetData failed: %w", err)
	}
	if firstFrameDur == 0 {
		return rep, errors.New("first frame pixel change was not detected (is the window occluded?)")
	}
	rep.FirstFrameMs = float64(firstFrameDur.Nanoseconds()) / 1e6

	time.Sleep(350 * time.Millisecond)

	// Query visible bar count to confirm ~250 visible bars.
	visCh := make(chan int, 1)
	cx.Post(func() {
		r := c.VisibleRange()
		visCh <- r.To - r.From
	})
	rep.VisibleBars = <-visCh

	// -------------------------------------------------------------------------
	// Phase 2: 30s Drag & Crosshair Hover (alternating cycles)
	// -------------------------------------------------------------------------
	// Pan slightly into history so drags in either direction never clamp on edges.
	panReady := make(chan int, 1)
	cx.Post(func() {
		c.PanBars(-2000)
		c.ZoomAt(visibleSpan(false, rightOffset), .5)
		r := c.VisibleRange()
		panReady <- r.To - r.From
	})
	rep.DragStartBars = <-panReady
	time.Sleep(250 * time.Millisecond)

	dragStart := time.Now()
	dragEnd := dragStart.Add(time.Duration(dragSec) * time.Second)

	var dragSamples, hoverSamples, combinedSamples []float64
	dragTargets, hoverTargets := 0, 0

	midY := int(origin.Y) + int(float64(ch)*0.34)
	baseX := int(origin.X) + int(float64(plotW)*0.45)
	stepPx := max(18, int(math.Round(24*scale)))

	cycle := 0
	for time.Now().Before(dragEnd) {
		// Sub-phase 2A: Real pointer drag (press down -> 8 drag steps -> release)
		startX := baseX - stepPx*2
		sendMouse(startX, midY, mouseEventMove)
		time.Sleep(25 * time.Millisecond)
		sendMouse(startX, midY, mouseEventMove|mouseEventLeftDown)
		time.Sleep(25 * time.Millisecond)

		dir := 1
		if cycle%2 == 1 {
			dir = -1
		}
		curX := startX
		// First move exceeds PanActivation (6 logical points) to engage pan.
		curX += dir * stepPx
		for s := 0; s < 8 && time.Now().Before(dragEnd); s++ {
			diag.Mark("drag.before", dragTargets)
			if err := mainProbe.Capture(mainX, mainY, beforeMain); err != nil {
				sendMouse(curX, midY, mouseEventMove|mouseEventLeftUp)
				return rep, err
			}
			dragTargets++
			tStep := time.Now()
			diag.Mark("drag.submit", dragTargets-1)
			sendMouse(curX, midY, mouseEventMove)
			lat, ok, perr := waitForPixels(mainProbe, mainX, mainY, afterMain, tStep, 140*time.Millisecond, func(b []byte) bool {
				return changedRows(beforeMain, b, mainW, 12) >= 10
			})
			if diag.Enabled {
				mainProbe.finishProbe("drag", beforeMain, afterMain, 12, 1)
			}
			if perr != nil {
				sendMouse(curX, midY, mouseEventMove|mouseEventLeftUp)
				return rep, perr
			}
			if ok {
				ms := float64(lat.Nanoseconds()) / 1e6
				dragSamples = append(dragSamples, ms)
				combinedSamples = append(combinedSamples, ms)
			}
			curX += dir * stepPx
			// Keep cursor comfortably inside plot area.
			if curX < int(origin.X)+int(float64(plotW)*0.22) || curX > int(origin.X)+int(float64(plotW)*0.70) {
				dir = -dir
				curX += dir * stepPx * 2
			}
			// Pace slightly so gestures span the full 30s cleanly.
			if rem := 90*time.Millisecond - time.Since(tStep); rem > 0 {
				time.Sleep(rem)
			}
		}
		sendMouse(curX, midY, mouseEventMove|mouseEventLeftUp)
		time.Sleep(80 * time.Millisecond)

		// Sub-phase 2B: Crosshair hover across distinct candle columns
		for s := 0; s < 6 && time.Now().Before(dragEnd); s++ {
			diag.Mark("hover.before", hoverTargets)
			hx := int(origin.X) + int(float64(plotW)*(0.26+float64(s)*0.07))
			hy := int(origin.Y) + int(float64(ch)*(0.24+float64(s%3)*0.11))
			if err := mainProbe.Capture(mainX, mainY, beforeMain); err != nil {
				return rep, err
			}
			hoverTargets++
			tStep := time.Now()
			diag.Mark("hover.submit", hoverTargets-1)
			sendMouse(hx, hy, mouseEventMove)
			lat, ok, perr := waitForPixels(mainProbe, mainX, mainY, afterMain, tStep, 120*time.Millisecond, func(b []byte) bool {
				return changedPixels(beforeMain, b, 2) >= 12
			})
			if diag.Enabled {
				mainProbe.finishProbe("hover", beforeMain, afterMain, 1, 2)
			}
			if perr != nil {
				return rep, perr
			}
			if ok {
				ms := float64(lat.Nanoseconds()) / 1e6
				hoverSamples = append(hoverSamples, ms)
				combinedSamples = append(combinedSamples, ms)
			}
			if rem := 90*time.Millisecond - time.Since(tStep); rem > 0 {
				time.Sleep(rem)
			}
		}
		cycle++
	}
	rep.DragDurationSec = round2(time.Since(dragStart).Seconds())
	rep.Drag = summarize(dragSamples, dragTargets)
	rep.Hover = summarize(hoverSamples, hoverTargets)
	rep.DragAndHover = summarize(combinedSamples, dragTargets+hoverTargets)

	// -------------------------------------------------------------------------
	// Phase 3: 30s 10 Hz Last-Bar Updates (300 ticks at 100ms cadence)
	// -------------------------------------------------------------------------
	// Move cursor out of plot area and snap back to latest ~250 bars.
	sendMouse(int(origin.X)+cw-8, int(origin.Y)+8, mouseEventMove)

	type volumePosition struct {
		count int
		x     float64
		ys    [9]float64 // index 0 is the initial volume; 1..8 are fixture tick levels
		ok    bool
	}
	tailReset := make(chan volumePosition, 1)
	cx.Post(func() {
		c.ScrollToLatest()
		c.ZoomAt(visibleSpan(true, rightOffset), 1)
		r := c.VisibleRange()
		pos := volumePosition{count: r.To - r.From, ok: true}
		for i := range pos.ys {
			volume := lastBase.Volume
			if i > 0 {
				volume = tailTickBar(lastBase, i-1).Volume
			}
			p, ok := c.DataToScreen(klinechart.DataPoint{Pane: klinechart.VolumePane, Timestamp: lastBase.Timestamp, Value: volume})
			pos.x, pos.ys[i], pos.ok = p.X, p.Y, pos.ok && ok
		}
		tailReset <- pos
	})
	pos := <-tailReset
	rep.LiveStartBars, rep.TailProbeX = pos.count, pos.x
	if !pos.ok || pos.x < 0 || int(math.Round(pos.x*scale)) >= plotW {
		return rep, errors.New("cannot resolve the actual last volume bar")
	}
	time.Sleep(350 * time.Millisecond)

	// Read the full narrow column; sample all seven boundaries between
	// fixture levels plus always-empty/always-filled interior reference pixels.
	tailX := int(origin.X) + int(math.Round(pos.x*scale))
	var heights [8]int
	for i := range heights {
		heights[i] = int(math.Round(pos.ys[i+1] * scale))
	}
	for i := 1; i < len(heights); i++ {
		if heights[i-1]-heights[i] < 8 {
			return rep, errors.New("volume probe levels too close or inverted")
		}
	}
	gap := heights[0] - heights[1]
	top := heights[7] - max(4, gap/3)
	bottom := heights[0] + max(4, gap/3)
	tailY := int(origin.Y) + top
	tailH := bottom - top + 1
	if top < 0 || bottom >= ch {
		return rep, errors.New("volume probe outside client")
	}
	rows := make([]int, 7)
	for i := range rows {
		rows[i] = (heights[i]+heights[i+1])/2 - top
	}
	tailProbe, err := newScreenProbe(1, tailH)
	if err != nil {
		return rep, err
	}
	defer tailProbe.Close()
	beforeTail, afterTail := make([]byte, tailH*4), make([]byte, tailH*4)
	isLevel := func(b []byte, level int) bool {
		var pattern [7]bool
		for i := range pattern {
			pattern[i] = i+1 < level
		}
		return stateMatchesBand(b, tailH-2, 1, rows, pattern[:], true)
	}
	liveSamples := make([]float64, 0, liveTicks)
	events := make([]liveEvent, 0, liveTicks)
	// The previous-state precondition capture runs outside the scheduled to
	// submission window: once before the clock starts and then right after
	// each event, while the screen still shows the observed state.
	diag.Mark("live.before", 0)
	preStart := time.Now()
	if err := tailProbe.Capture(tailX, tailY, beforeTail); err != nil {
		return rep, err
	}
	preEnd := time.Now()
	liveStart := time.Now()
	diag.Mark("live.origin", -1)
	elapsed := func() float64 { return float64(time.Since(liveStart).Nanoseconds()) / 1e6 }
	beforeCaptureStart := float64(preStart.Sub(liveStart).Nanoseconds()) / 1e6
	beforeCaptureEnd := float64(preEnd.Sub(liveStart).Nanoseconds()) / 1e6
	previous := 4 // initial fixture volume 160,000
	for k := range liveTicks {
		scheduled := liveStart.Add(time.Duration(k) * 100 * time.Millisecond)
		// Prepare and classify the same fresh previous-state capture before
		// waiting for the absolute release time, not after it. No UpdateBar
		// is posted before the slot; all wake/dispatch delay still counts.
		current := k%8 + 1
		e := liveEvent{Index: k, ExpectedLevel: current, PlannedMs: float64(k * 100)}
		beforeStart, beforeEnd := beforeCaptureStart, beforeCaptureEnd
		e.BeforeCaptureStartMs = &beforeStart
		e.BeforeCaptureEndMs = &beforeEnd
		prevLevel := 0
		if previous != current && isLevel(beforeTail, previous) {
			prevLevel = previous
		} else if level, ok := matchingLevel(beforeTail, isLevel, current); ok {
			prevLevel = level
		}
		e.PreviousStateOK = prevLevel != 0
		tickBar := tailTickBar(lastBase, k)
		tickDone := make(chan error, 1)
		waitLiveSlot(scheduled, time.Now, time.Sleep)
		wake := elapsed()
		diag.Mark("live.wake", k)
		e.WakeMs = &wake
		if time.Since(scheduled) >= 100*time.Millisecond {
			diag.Mark("live.expired", k)
			e.Status = "expired_slot"
			events = append(events, e)
			continue
		}
		tInput := time.Now()
		submitted := elapsed()
		e.SubmittedMs = &submitted
		diag.Mark("live.submit", k)
		cx.Post(func() {
			diag.Mark("engine.received", k)
			received := elapsed()
			e.EngineReceivedMs = &received
			err := c.UpdateBar(tickBar)
			done := elapsed()
			diag.Mark("update.done", k)
			e.UpdateDoneMs = &done
			tickDone <- err
		})
		lat, ok, perr := waitForPixels(tailProbe, tailX, tailY, afterTail, tInput, 90*time.Millisecond, func(b []byte) bool {
			return e.PreviousStateOK && isLevel(b, current)
		})
		if diag.Enabled {
			tailProbe.finishProbe("live", beforeTail, afterTail, 1, 1)
		}
		select {
		case err := <-tickDone:
			if err != nil {
				return rep, err
			}
		case <-time.After(2 * time.Second):
			return rep, errors.New("last-bar update was not handled")
		}
		if perr != nil {
			return rep, perr
		}
		e.Status = "timeout"
		if !e.PreviousStateOK {
			e.Status = "previous_state_unconfirmed"
		}
		if ok {
			ms := float64(lat.Nanoseconds()) / 1e6
			obs := submitted + ms
			e.ObservedMs = &obs
			e.Status = "matched"
			liveSamples = append(liveSamples, ms)
		}
		if ok {
			previous = current
		} else if prevLevel != 0 {
			previous = prevLevel
		}
		events = append(events, e)
		diag.Mark("live.refresh", k)
		beforeCaptureStart = elapsed()
		if err := tailProbe.Capture(tailX, tailY, beforeTail); err != nil {
			return rep, err
		}
		beforeCaptureEnd = elapsed()
	}
	rep.LiveEvents = events

	rep.Live10Hz = summarize(liveSamples, liveTicks)
	// Account for schedule slip separately from submitted-to-observed diagnostics.
	rep.Live10Hz.OnTimeSamples = scoreLiveDeadline(events)

	rep.WorkingSetMB, rep.PeakWorkingSetMB, rep.GoHeapAllocMB = readProcessMemoryMB()
	// Record true retained chart heap separately from transient allocations.
	// Collection is after the final event, not inside any latency sample.
	runtime.GC()
	_, _, rep.GoHeapRetainedMB = readProcessMemoryMB()
	runtime.KeepAlive(c)
	rep.score()
	return rep, nil
}

func waitForPixels(
	probe *screenProbe,
	x, y int,
	after []byte,
	t0 time.Time,
	timeout time.Duration,
	match func([]byte) bool,
) (time.Duration, bool, error) {
	deadline := t0.Add(timeout)
	for time.Now().Before(deadline) {
		if err := probe.Capture(x, y, after); err != nil {
			return 0, false, err
		}
		if match(after) {
			diag.Mark("probe.match", -1)
			return time.Since(t0), true, nil
		}
		if diag.Enabled {
			after = probe.miss()
		}
		time.Sleep(1 * time.Millisecond)
	}
	diag.Mark("probe.timeout", -1)
	return 0, false, nil
}
