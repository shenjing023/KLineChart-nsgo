package main

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

func TestParseSkinID(t *testing.T) {
	for input, want := range map[string]skinID{
		"":         skinObsidian,
		"obsidian": skinObsidian,
		" PAPER ":  skinPaper, //nolint:gocritic // padded input verifies trimming and lower-casing.
		"Studio":   skinStudio,
		"terminal": skinTerminal,
	} {
		got, ok := parseSkinID(input)
		if !ok || got != want {
			t.Fatalf("parseSkinID(%q) = %q, %v; want %q, true", input, got, ok, want)
		}
	}
	if _, ok := parseSkinID("unknown"); ok {
		t.Fatal("accepted unknown skin")
	}
}

func TestSkinsSwitchWithoutLosingDrawingsOrHistoryMode(t *testing.T) {
	var host *workstationApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		host, node = newWorkstation(cx, demoBars(), demoDataID, "", hostOptions{})
		return node
	}, nsgotest.Size(1190, 760))

	app.Press("id:horizontal")
	clickAt(app, "id:work-chart", core.Point{X: 350, Y: 175})
	app.Find("text:画线 1 · 已选 ov-1")
	app.Press("id:older")
	if s := app.Find("id:work-state").Text; !strings.HasPrefix(s, "历史 ·") {
		t.Fatalf("expected history mode before switch, got %q", s)
	}
	app.Press("id:replay")
	app.Advance(350 * time.Millisecond)
	app.Press("id:replay")
	if host.replaying.Get() {
		t.Fatal("expected replay to pause before switch")
	}
	if !strings.HasPrefix(app.Find("id:work-state").Text, "历史 ·") {
		t.Fatalf("expected history mode and replay progress before switch, got %q", app.Find("id:work-state").Text)
	}
	head, end, loaded := host.head, host.end, host.loadedCount.Get()
	if end <= head || loaded != end-head {
		t.Fatalf("invalid replay progress before switch: head=%d end=%d loaded=%d", head, end, loaded)
	}

	for _, id := range []string{"skin-paper", "skin-studio", "skin-terminal", "skin-obsidian"} {
		app.Press("id:" + id)
		app.Find("id:work-chart-plot")
		if sel := app.Find("id:work-selection").Text; !strings.HasPrefix(sel, "画线 1 ·") {
			t.Fatalf("skin %s lost drawings: %q", id, sel)
		}
		if st := app.Find("id:work-state").Text; !strings.HasPrefix(st, "历史 ·") {
			t.Fatalf("skin %s reset history mode: %q", id, st)
		}
		if host.head != head || host.end != end || host.loadedCount.Get() != loaded || host.replaying.Get() {
			t.Fatalf("skin %s changed history position or replay progress: head=%d end=%d loaded=%d replaying=%v",
				id, host.head, host.end, host.loadedCount.Get(), host.replaying.Get())
		}
	}
}

func TestStudioInspectorDirectControlsAndTimeframes(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return makeWorkstation(cx, demoBars(), demoDataID, "", hostOptions{skin: skinStudio})
	}, nsgotest.Size(1190, 760))

	// Direct style & indicator controls in Studio inspector
	app.Press("id:style-ohlc")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "主图形态: OHLC") {
		t.Fatalf("expected OHLC style, got %q", st)
	}
	app.Press("id:ind-KDJ")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "附图指标: KDJ") {
		t.Fatalf("expected KDJ indicator, got %q", st)
	}

	// Timeframe switching & zoom
	app.Press("id:tf-1h")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "周期: 1时") {
		t.Fatalf("expected 1h timeframe, got %q", st)
	}
	app.Press("id:zoom-in")
	app.Press("id:zoom-out")

	// Collapse and reopen inspector
	wideOpen := app.Find("id:work-chart").Bounds().Size.Width
	app.Press("id:inspector-toggle")
	collapsed := app.Find("id:work-chart").Bounds().Size.Width
	if collapsed <= wideOpen {
		t.Fatalf("collapsing studio inspector did not widen chart: %g -> %g", wideOpen, collapsed)
	}
	app.Press("id:inspector-toggle")
	reopened := app.Find("id:work-chart").Bounds().Size.Width
	if reopened != wideOpen {
		t.Fatalf("reopening studio inspector did not restore chart width: %g != %g", reopened, wideOpen)
	}

	// MA toggle
	app.Press("id:ma-toggle")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已隐藏均线") {
		t.Fatalf("expected MA hidden, got %q", st)
	}
	app.Press("id:ma-toggle")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已显示均线") {
		t.Fatalf("expected MA shown, got %q", st)
	}

	// v0.3 controls: PriceArea, scale modes, VWAP, box zoom, pane maximize, reset Y.
	app.Press("id:style-area")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "主图形态: 分时") {
		t.Fatalf("expected area style, got %q", st)
	}
	app.Press("id:scale-log")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "价格坐标: 对数") {
		t.Fatalf("expected log scale, got %q", st)
	}
	app.Press("id:scale-percent")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "价格坐标: 百分") {
		t.Fatalf("expected percent scale, got %q", st)
	}
	app.Press("id:scale-linear")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "价格坐标: 线性") {
		t.Fatalf("expected linear scale, got %q", st)
	}
	app.Press("id:vwap-toggle")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已开启分时均价线") {
		t.Fatalf("expected VWAP enabled, got %q", st)
	}
	app.Press("id:box-zoom")
	if st := app.Find("id:work-state").Text; !strings.Contains(st, "框选") {
		t.Fatalf("expected box zoom armed, got %q", st)
	}
	app.Press("id:box-zoom")
	app.Press("id:pane-max")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "主图已最大化") {
		t.Fatalf("expected maximized price pane, got %q", st)
	}
	app.Press("id:pane-max")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已恢复多窗格") {
		t.Fatalf("expected restored multi-pane, got %q", st)
	}
	app.Press("id:reset-y")

	// v0.4 controls in Studio inspector: new extra indicators, MA preset, SAR, volume enhance, markers.
	app.Press("id:ind-DMI")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "附图指标: DMI") {
		t.Fatalf("expected DMI indicator, got %q", st)
	}
	app.Press("id:ma-preset")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "均线预设: MA5/10/20/60/120") {
		t.Fatalf("expected extended MA preset, got %q", st)
	}
	app.Press("id:ma-preset")
	app.Press("id:sar-toggle")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已叠加 SAR 抛物转向") {
		t.Fatalf("expected SAR enabled, got %q", st)
	}
	app.Press("id:vol-enhance")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已开启均量线与倍量/空心阳量") {
		t.Fatalf("expected volume enhance enabled, got %q", st)
	}
	app.Press("id:markers-toggle")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已开启九转与信号标记") {
		t.Fatalf("expected markers enabled, got %q", st)
	}
	app.Press("id:markers-toggle")
}

func TestWorkstationSkinsAndControls(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return makeWorkstation(cx, demoBars(), demoDataID, "", hostOptions{skin: skinStudio})
	}, nsgotest.Size(1190, 760), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))

	// 1. Verify v0.5.0 tools & magnet/undo/redo controls in Studio.
	for _, id := range []string{"channel", "hray", "note", "measure", "magnet", "undo", "redo"} {
		app.Find("id:" + id)
	}
	app.Press("id:magnet")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "磁铁吸附: 弱磁") {
		t.Fatalf("expected weak magnet, got %q", st)
	}
	app.Press("id:magnet")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "磁铁吸附: 强磁") {
		t.Fatalf("expected strong magnet, got %q", st)
	}
	app.Press("id:magnet")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "磁铁吸附: 磁铁:关") {
		t.Fatalf("expected magnet off, got %q", st)
	}

	// Arm measure and toggle off.
	app.Press("id:measure")
	if st := app.Find("id:work-state").Text; !strings.Contains(st, "波段测距") {
		t.Fatalf("expected measure armed, got %q", st)
	}
	app.Press("id:measure")

	// Place a HorizontalRay and test per-drawing quick buttons (lock, hide, color, dash) + undo/redo.
	app.Press("id:hray")
	clickAt(app, "id:work-chart", core.Point{X: 360, Y: 180})
	app.Find("text:画线 1 · 已选 ov-1")
	app.Press("id:color-ov-1")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已切换画线颜色") {
		t.Fatalf("expected color toggled, got %q", st)
	}
	app.Press("id:dash-ov-1")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已切换为虚线") {
		t.Fatalf("expected dashed toggled, got %q", st)
	}
	app.Press("id:lock-ov-1")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已锁定画线") {
		t.Fatalf("expected locked, got %q", st)
	}
	app.Press("id:hide-ov-1")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已隐藏画线") {
		t.Fatalf("expected hidden, got %q", st)
	}
	// Undo reverts hide, Redo re-applies hide.
	app.Press("id:undo")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已撤销画线") {
		t.Fatalf("expected undo status, got %q", st)
	}
	app.Press("id:redo")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已重做画线") {
		t.Fatalf("expected redo status, got %q", st)
	}

	// Verify FitAll, Left-Axis compare, and custom RiskReward overlay plugin work in full workstation.
	app.Press("id:fit-all")
	if st := app.Find("id:work-state").Text; !strings.Contains(st, "全景总览") {
		t.Fatalf("expected FitAll status, got %q", st)
	}
	app.Press("id:fit-all")
	app.Press("id:compare-left")
	if st := app.Find("id:work-state").Text; !strings.Contains(st, "左轴对比") {
		t.Fatalf("expected left-axis compare status, got %q", st)
	}
	app.Press("id:compare-left")
	app.Press("id:riskreward")
	clickAt(app, "id:work-chart", core.Point{X: 300, Y: 220})
	clickAt(app, "id:work-chart", core.Point{X: 460, Y: 140})
	app.Find("text:画线 2 · 已选 ov-2")

	// 2. Verify all 4 skins mount cleanly at 1190x760 with new tools.
	for _, skinBtn := range []string{"skin-obsidian", "skin-paper", "skin-terminal", "skin-studio"} {
		app.Press("id:" + skinBtn)
		app.Find("id:work-chart-plot")
		for _, id := range []string{"channel", "hray", "note", "measure"} {
			app.Find("id:" + id)
		}
		if skinBtn == "skin-terminal" || skinBtn == "skin-studio" {
			for _, id := range []string{"magnet", "undo", "redo"} {
				app.Find("id:" + id)
			}
		}
	}
}

func TestWorkstationTooltipSplitAndExport(t *testing.T) {
	exportDir := t.TempDir()
	sg := chart.NewSyncGroup(chart.SyncOptions{Crosshair: true, TimeRange: false})

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return makeWorkstation(cx, demoBars(), demoDataID, "", hostOptions{
			skin:      skinStudio,
			exportDir: exportDir,
			syncGroup: sg,
		})
	}, nsgotest.Size(1190, 760), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))

	// 1. Tooltip mode cycling via Studio inspector button & global 'I' hotkey.
	app.Press("id:tooltip-mode")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "信息框: 顶栏") {
		t.Fatalf("expected TooltipFixed status, got %q", st)
	}
	app.Find("id:work-chart-tooltip-fixed")

	app.Press("id:tooltip-mode")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "信息框: 隐藏") {
		t.Fatalf("expected TooltipHidden status, got %q", st)
	}
	if len(app.Query("id:work-chart-tooltip-fixed")) != 0 {
		t.Fatal("fixed tooltip canvas should unmount when switching to hidden")
	}

	app.Focus("id:work-root")
	app.Key("i")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "信息框: 悬浮") {
		t.Fatalf("expected TooltipFloating after 'i' hotkey, got %q", st)
	}

	// 2. Horizontal split-screen + SyncGroup mount & auto-detach on close.
	if got := len(sg.Charts()); got != 1 {
		t.Fatalf("initial SyncGroup chart count = %d, want 1", got)
	}
	fullMainW := app.Find("id:work-chart").Bounds().Size.Width
	app.Press("id:split-toggle")
	if got := len(sg.Charts()); got != 2 {
		t.Fatalf("SyncGroup chart count after split = %d, want 2", got)
	}
	app.Find("id:work-sub-chart-plot")
	splitMainW := app.Find("id:work-chart").Bounds().Size.Width
	if splitMainW >= fullMainW {
		t.Fatalf("main chart did not shrink for split-screen: %g -> %g", fullMainW, splitMainW)
	}

	// Toggle TimeRange sync on & off.
	app.Press("id:sync-time")
	if !sg.SyncTimeRange() {
		t.Fatal("expected SyncGroup.SyncTimeRange() == true")
	}
	app.Press("id:sync-time")
	if sg.SyncTimeRange() {
		t.Fatal("expected SyncGroup.SyncTimeRange() == false")
	}

	// Verify Terminal skin also exposes v0.6 controls and preserves split.
	app.Press("id:skin-terminal")
	for _, id := range []string{"tooltip-mode", "split-toggle", "sync-time", "export-png"} {
		app.Find("id:" + id)
	}
	app.Find("id:work-sub-chart-plot")

	// Close split-screen -> Dynamic child scope disposes and auto-removes sub-chart from SyncGroup.
	app.Press("id:split-toggle")
	if got := len(sg.Charts()); got != 1 {
		t.Fatalf("SyncGroup chart count after closing split = %d, want 1 (auto-detach)", got)
	}
	if len(app.Query("id:work-sub-chart-plot")) != 0 {
		t.Fatal("sub-chart should be unmounted after closing split-screen")
	}

	// 3. One-click PNG export writes a valid decodable PNG file into -export-dir.
	app.Press("id:export-png")
	deadline := time.Now().Add(20 * time.Second)
	for {
		app.Settle()
		st := app.Find("id:work-state").Text
		if strings.Contains(st, "已导出:") && strings.HasSuffix(st, ".png") {
			break
		}
		if time.Now().After(deadline) || strings.Contains(st, "错误:") {
			t.Fatalf("unexpected export status: %q", st)
		}
		time.Sleep(10 * time.Millisecond)
	}
	entries, err := os.ReadDir(exportDir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", exportDir, err)
	}
	if len(entries) != 1 || !strings.HasSuffix(entries[0].Name(), ".png") {
		t.Fatalf("expected 1 PNG file in %s, got %d", exportDir, len(entries))
	}
	f, err := os.Open(filepath.Join(exportDir, entries[0].Name()))
	if err != nil {
		t.Fatalf("open exported png: %v", err)
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatalf("png.Decode failed: %v", err)
	}
	if img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
		t.Fatalf("invalid exported PNG bounds: %v", img.Bounds())
	}

	// 4. Narrow window (< 760pt) auto-hides sub-chart when split-screen is enabled.
	narrowSG := chart.NewSyncGroup(chart.SyncOptions{Crosshair: true, TimeRange: false})
	narrowApp := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return makeWorkstation(cx, demoBars(), demoDataID, "", hostOptions{
			skin:      skinTerminal,
			syncGroup: narrowSG,
		})
	}, nsgotest.Size(700, 760), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
	narrowApp.Press("id:split-toggle")
	if st := narrowApp.Find("id:work-state").Text; !strings.Contains(st, "760pt") {
		t.Fatalf("expected narrow split hint, got %q", st)
	}
	if got := len(narrowSG.Charts()); got != 1 {
		t.Fatalf("narrow window should keep sub-chart hidden, SyncGroup count = %d", got)
	}
}

func TestWorkstationFourSkinsHoverAndThemeComparability(t *testing.T) {
	for _, sk := range skinOrder {
		t.Run(string(sk), func(t *testing.T) {
			spec := lookupSkin(sk)
			if spec.theme != lookupSkin(sk).theme || !map[chart.Theme]bool{spec.theme: true}[spec.theme] {
				t.Fatal("skin theme lost value semantics")
			}
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return makeWorkstation(cx, demoBars(), demoDataID, "", hostOptions{skin: sk})
			}, nsgotest.Size(1190, 760), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
			app.Press("id:hray")
			clickAt(app, "id:work-chart", core.Point{X: 360, Y: 180})
			plot := app.Find("id:work-chart-plot").Drawing
			app.HoverAt("id:work-chart", core.Point{X: 380, Y: 180})
			if app.Find("id:work-chart-interact") == nil || app.Find("id:work-chart-drawings").Drawing == nil {
				t.Fatal("hovering a drawing did not mount the workstation interact/drawings layers")
			}
			if app.Find("id:work-chart-plot").Drawing != plot {
				t.Fatal("hover re-recorded the workstation base plot")
			}
		})
	}
}

func TestWorkstationChartFillsTallWindow(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return makeWorkstation(cx, demoBars(), demoDataID, "", hostOptions{skin: skinObsidian})
	}, nsgotest.Size(1600, 1000))
	app.Settle()

	plot := app.Find("id:work-chart-plot")
	if got := plot.Bounds().Size.Height; got < 850 {
		t.Fatalf("chart did not expand to fill tall window: height=%v, want >=850", got)
	}
}

func TestToolButtonsTransferFocusAndCommandsExecuteOnce(t *testing.T) {
	var host *workstationApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		host, node = newWorkstation(cx, demoBars(), demoDataID, "", hostOptions{})
		return node
	}, nsgotest.Size(1190, 760), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
	for _, split := range []bool{false, true} {
		app.Post(func() { host.splitEnabled.Set(split) })
		app.Settle()
		for _, skin := range []skinID{skinObsidian, skinPaper, skinStudio, skinTerminal} {
			app.Press("id:skin-" + string(skin))
			app.Press("id:trend")
			if host.c.ActiveDrawingKind() != chart.OverlayTrendLine {
				t.Fatalf("%s split=%v trend not armed", skin, split)
			}
			base := app.Find("id:work-chart-plot").Drawing
			app.Key("escape")
			if host.c.ActiveTool() != chart.ToolIdle {
				t.Fatalf("%s split=%v Escape did not cancel toolbar tool", skin, split)
			}
			if app.Find("id:work-chart-plot").Drawing != base {
				t.Fatal("Escape re-recorded plot")
			}
			app.Key("h")
			if host.c.ActiveDrawingKind() != chart.OverlayHorizontalLine {
				t.Fatalf("%s split=%v H did not arm immediately after Esc", skin, split)
			}
			if host.subChart != nil && host.subChart.ActiveTool() != chart.ToolIdle {
				t.Fatal("primary command armed secondary")
			}
			app.Key("escape")
			app.Press("id:measure")
			app.Key("escape")
			if host.c.ActiveTool() != chart.ToolIdle {
				t.Fatal("Escape did not cancel measure")
			}
			app.Press("id:box-zoom")
			app.Key("escape")
			if host.c.ActiveTool() != chart.ToolIdle {
				t.Fatal("Escape did not cancel box zoom")
			}
			app.Post(func() { host.c.ClearOverlays() })
			app.Press("id:horizontal")
			clickAt(app, "id:work-chart", core.Point{X: 200, Y: 160})
			app.Key("h")
			clickAt(app, "id:work-chart", core.Point{X: 230, Y: 190})
			if n := len(host.c.SnapshotOverlays().Overlays); n != 2 {
				t.Fatalf("%s split=%v expected 2 drawings got %d", skin, split, n)
			}
			app.Key("ctrl+z")
			if n := len(host.c.SnapshotOverlays().Overlays); n != 1 {
				t.Fatalf("undo count=%d", n)
			}
			app.Key("ctrl+y")
			if n := len(host.c.SnapshotOverlays().Overlays); n != 2 {
				t.Fatalf("redo count=%d", n)
			}
			app.Key("escape")
			if split {
				app.Focus("id:work-sub-chart")
				app.Key("h")
				if host.subChart.ActiveTool() != chart.ToolIdle || host.c.ActiveTool() != chart.ToolIdle {
					t.Fatal("secondary focus invoked primary command")
				}
			}
		}
		if split {
			app.Post(func() { host.splitEnabled.Set(false) })
			app.Settle()
			if host.subChart != nil {
				t.Fatal("secondary chart retained after close")
			}
			app.Press("id:trend")
			app.Key("escape")
			app.Key("h")
			if host.c.ActiveDrawingKind() != chart.OverlayHorizontalLine {
				t.Fatal("shortcut did not survive split close")
			}
		}
	}
	app.Press("id:skin-studio")
	for range 2 {
		app.Press("id:split-toggle")
		app.Find("id:work-sub-chart")
		app.Press("id:split-toggle")
		app.Press("id:trend")
		app.Key("escape")
		app.Key("h")
		if host.c.ActiveDrawingKind() != chart.OverlayHorizontalLine {
			t.Fatal("duplicate or missing shortcut after remount")
		}
		app.Key("escape")
	}
}
