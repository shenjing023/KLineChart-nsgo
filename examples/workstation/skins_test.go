package main

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestParseSkinID(t *testing.T) {
	for input, want := range map[string]skinID{
		"":         skinObsidian,
		"obsidian": skinObsidian,
		" PAPER ":  skinPaper,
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
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Workstation(cx, demoBars())
	}, nsgotest.Size(1190, 760))

	app.Press("id:horizontal")
	app.PressAt("id:work-chart", core.Point{X: 350, Y: 175})
	app.Find("text:画线 1 · 已选 drawing-1")
	app.Press("id:older")
	if s := app.Find("id:work-state").Text; !strings.HasPrefix(s, "历史 ·") {
		t.Fatalf("expected history mode before switch, got %q", s)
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

func TestV05WorkstationSkinsAndControls(t *testing.T) {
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
	app.PressAt("id:work-chart", core.Point{X: 360, Y: 180})
	app.Find("text:画线 1 · 已选 drawing-1")
	app.Press("id:color-drawing-1")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已切换画线颜色") {
		t.Fatalf("expected color toggled, got %q", st)
	}
	app.Press("id:dash-drawing-1")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已切换为虚线") {
		t.Fatalf("expected dashed toggled, got %q", st)
	}
	app.Press("id:lock-drawing-1")
	if st := app.Find("id:work-state").Text; !strings.HasSuffix(st, "已锁定画线") {
		t.Fatalf("expected locked, got %q", st)
	}
	app.Press("id:hide-drawing-1")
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
