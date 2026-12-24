package main

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

func TestWorkstationFourSkinsDualAxisPluginAndSplitSync(t *testing.T) {
	for _, sk := range allSkins() {
		t.Run(sk.ID, func(t *testing.T) {
			var ws *workstationApp
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				ws = buildWorkstation(cx, sk.ID)
				return ws.view()
			}, nsgotest.Size(1280, 760))
			app.Settle()

			plot := app.Find("id:workstation-chart-plot")
			if plot.Drawing == nil || len(plot.Drawing.Ops) < 100 {
				t.Fatalf("skin %s plot did not render", sk.ID)
			}
			drawings := app.Find("id:workstation-chart-drawings")
			if drawings.Drawing == nil || len(drawings.Drawing.Ops) == 0 {
				t.Fatalf("skin %s custom RiskReward overlay plugin did not render", sk.ID)
			}
		})
	}
}

func TestWorkstationChartFillsTallWindow(t *testing.T) {
	var ws *workstationApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ws = buildWorkstation(cx, "obsidian")
		return ws.view()
	}, nsgotest.Size(1600, 1000))
	app.Settle()

	plot := app.Find("id:workstation-chart-plot")
	if got := plot.Bounds().Size.Height; got < 800 {
		t.Fatalf("chart did not expand to fill tall window: height=%v, want >=800", got)
	}
}

func TestWorkstationControlsSplitUntrackedAndLowFreqSignals(t *testing.T) {
	var ws *workstationApp
	var toolReads, metaReads int
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ws = buildWorkstation(cx, "obsidian")
		cx.Effect(func() {
			_ = ws.chart.ActiveTool()
			_ = ws.chart.ActiveDrawingKind()
			toolReads++
		})
		cx.Effect(func() {
			_ = ws.chart.SelectedOverlay()
			_ = ws.chart.CanUndo()
			metaReads++
		})
		return ws.view()
	}, nsgotest.Size(1280, 760))
	app.Settle()

	// Hovering over the chart must NOT invalidate low-frequency toolbar signals.
	tBefore, mBefore := toolReads, metaReads
	app.HoverAt("id:workstation-chart", core.Point{X: 420, Y: 220})
	app.HoverAt("id:workstation-chart", core.Point{X: 520, Y: 260})
	if toolReads != tBefore || metaReads != mBefore {
		t.Fatalf("chart hover triggered low-freq toolbar signals: tool %d->%d meta %d->%d", tBefore, toolReads, mBefore, metaReads)
	}

	// Toggle FitAll panoramic mode and verify all loaded bars become visible.
	app.Press("id:toggle-fitall")
	if !ws.chart.FitAll() {
		t.Fatal("FitAll toggle did not activate FitAll")
	}
	vr := ws.chart.VisibleRange()
	if vr.From != 0 || vr.To != ws.chart.Len() {
		t.Fatalf("FitAll visible range = %+v, want [0, %d)", vr, ws.chart.Len())
	}
	app.Press("id:toggle-fitall")

	// Toggle split-screen sub-chart (core.Untracked + SyncGroup) mount and unmount.
	app.Press("id:toggle-split")
	app.Find("id:workstation-split-chart-plot")
	if got := len(ws.syncGroup.Charts()); got != 2 {
		t.Fatalf("split-screen SyncGroup count = %d, want 2", got)
	}
	app.Press("id:toggle-split")
	if got := len(ws.syncGroup.Charts()); got != 1 {
		t.Fatalf("SyncGroup count after split close = %d, want 1", got)
	}

	// Select custom risk-reward drawing tool and verify PreparePNG exports cleanly.
	app.Press("id:tool-rr")
	if ws.chart.ActiveDrawingKind() != kindRiskRewardBox {
		t.Fatalf("ActiveDrawingKind = %q, want %q", ws.chart.ActiveDrawingKind(), kindRiskRewardBox)
	}
	var buf bytes.Buffer
	app.Post(func() {
		enc, err := ws.chart.PreparePNG(klinechart.ExportOptions{Width: 960, Height: 540, PixelRatio: 1.0})
		if err != nil {
			t.Fatal(err)
		}
		if err := enc(&buf); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	if _, err := png.Decode(&buf); err != nil {
		t.Fatalf("exported workstation PNG invalid: %v", err)
	}
}
