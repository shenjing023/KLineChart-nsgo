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
}
