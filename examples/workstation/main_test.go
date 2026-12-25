package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

func clickAt(app *nsgotest.App, sel string, pt core.Point) {
	app.MouseDownAt(sel, pt, core.MouseButtonLeft)
	app.MouseUpAt(sel, pt, core.MouseButtonLeft)
}

func TestCSVValidatesHistoryAndFutureBatches(t *testing.T) {
	const header = "timestamp,open,high,low,close,volume\n"
	const rows = "10,3,6,2,4,0\n18,5,8,3,7,1000\n"
	data, err := loadCSV(strings.NewReader(header + rows))
	if err != nil || len(data) != 2 || data[1].Timestamp != 18 {
		t.Fatalf("CSV: %v %v", data, err)
	}
	for _, bad := range []string{"18,5,8,3,7,1000\n", "19,5,8,3,7,NaN\n", "19,5,1,3,7,5\n"} {
		if _, err := loadCSV(strings.NewReader(header + rows + bad)); err == nil {
			t.Errorf("accepts %s", bad)
		}
	}
}

func TestPublicHostWorkflowAndFileReload(t *testing.T) {
	target := filepath.Join(t.TempDir(), "drawings.json")
	bars := demoBars()
	root := func(cx *core.Scope) core.Node { return workstation(cx, bars, demoDataID, target) }
	app := nsgotest.Start(t, root, nsgotest.Size(1190, 760))
	app.Find("id:work-chart-plot")
	app.Press("id:horizontal")
	clickAt(app, "id:work-chart", core.Point{X: 350, Y: 175})
	app.Find("text:画线 1 · 已选 ov-1")
	app.Press("id:save")
	stored, err := readDrawings(target)
	if err != nil || stored.Version != chart.OverlayDocumentVersion || len(stored.Overlays) != 1 || stored.Overlays[0].Kind != chart.OverlayHorizontalLine {
		t.Fatalf("persistence: %#v %v", stored, err)
	}
	app.Press("id:delete")
	app.Find("text:画线 0 · 已选 ")
	app.Press("id:restore")
	app.Find("text:画线 1 · 已选 ")
	app.Press("id:older")
	app.Press("id:history")
	app.Press("id:live")
	app.Press("id:latest")
	app.Press("id:theme")
	other := nsgotest.Start(t, root, nsgotest.Size(1190, 760))
	other.Find("text:画线 1 · 已选 ")
	tooLong := filepath.Join(t.TempDir(), "oversized.json")
	if err := os.WriteFile(tooLong, make([]byte, 512*1024+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readDrawings(tooLong); err == nil {
		t.Fatal("loaded an oversized file")
	}
}

func TestHostReplayAdvancesWithinEngineScope(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node { return Workstation(cx, demoBars()) }, nsgotest.Size(1190, 760))
	state := func() string { return app.Find("id:work-state").Text }
	before := state()
	app.Press("id:replay")
	app.Advance(350 * time.Millisecond)
	after := state()
	if after == before || !strings.Contains(after, "已接收新 K 线") {
		t.Fatalf("replay: %q -> %q", before, after)
	}
	app.Press("id:replay")
	app.Advance(500 * time.Millisecond)
	final := state()
	if !strings.Contains(final, "回放已暂停") || strings.SplitN(final, " · ", 3)[1] != strings.SplitN(after, " · ", 3)[1] {
		t.Fatalf("replay pause: %q -> %q", after, final)
	}
}

func TestIndicatorSelectorMatchesLaunchOptionsIncludingWilder(t *testing.T) {
	for _, start := range []string{"", "RSI-WILDER"} {
		t.Run(start, func(t *testing.T) {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return makeWorkstation(cx, demoBars(), demoDataID, "", hostOptions{indicator: start})
			}, nsgotest.Size(1210, 870))
			want := []string{"RSI", "RSI-WILDER", "KDJ", "EMA", "BOLL", "OBV", "CCI", "WR", "ATR", "DMI", ""}
			if start == "RSI-WILDER" {
				want = append(want[2:], want[:2]...)
			}
			for _, id := range want {
				app.Press("id:indicator-select")
				label := "附图指标: " + id
				if id == "" {
					label = "已关闭附图指标"
				}
				if state := app.Find("id:work-state").Text; !strings.HasSuffix(state, label) {
					t.Fatalf("expected %q, got %q", label, state)
				}
			}
		})
	}
}

func TestWorkstationAuditFixesSaveLimitLockedDeleteAndCompareStability(t *testing.T) {
	// 1. buildCompareBars is timestamp-keyed so prepending bars never rebases values.
	all := demoBars()
	sub := buildCompareBars(all[48:])
	full := buildCompareBars(all)
	if sub[0].Timestamp != full[48].Timestamp || sub[0].Close != full[48].Close {
		t.Fatalf("compare bars rebased across prepend: %v vs %v", sub[0].Close, full[48].Close)
	}

	// 2. writeDrawings rejects >512 KiB documents atomically without touching target.
	target := filepath.Join(t.TempDir(), "oversize.json")
	doc := chart.OverlayDocument{Version: chart.OverlayDocumentVersion}
	big := json.RawMessage(`"` + strings.Repeat("x", 16000) + `"`)
	for i := range 40 {
		doc.Overlays = append(doc.Overlays, chart.Overlay{
			ID:     fmt.Sprintf("ov-%d", i),
			Kind:   chart.OverlayHorizontalLine,
			Pane:   chart.PricePane,
			Points: []chart.Anchor{{Timestamp: all[0].Timestamp, Value: 100}},
			Props:  big,
		})
	}
	if err := writeDrawings(target, doc); err == nil {
		t.Fatal("writeDrawings accepted >512 KiB document")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("oversized write left file behind: %v", err)
	}

	// 3. Toolbar delete button respects locked overlays.
	var a *workstationApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var n core.Node
		a, n = newWorkstation(cx, all, demoDataID, "", hostOptions{})
		return n
	}, nsgotest.Size(1190, 760))
	app.Settle()
	app.Press("id:horizontal")
	clickAt(app, "id:work-chart", core.Point{X: 350, Y: 175})
	app.Post(func() {
		ov := a.c.SnapshotOverlays().Overlays[0]
		ov.Locked = true
		if err := a.c.UpdateOverlay(ov); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	app.Press("id:delete")
	app.Post(func() {
		if len(a.c.SnapshotOverlays().Overlays) != 1 {
			t.Fatal("toolbar delete removed locked overlay")
		}
	})
	app.Settle()
}

func TestMainChartShortcutsYieldToEditing(t *testing.T) {
	var host *workstationApp
	var typed string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		host, node = newWorkstation(cx, demoBars(), demoDataID, "", hostOptions{})
		root := node.(core.View)
		// A host extension inside the scoped chart container must keep normal
		// text editing keys. The production workstation has no text input.
		stage := root.Children[0].(core.View)
		stage.Children = append(stage.Children, core.Input{TestID: "focus-edit", Style: core.Style{Position: core.Absolute, Width: core.Pt(120), Height: core.Pt(24)}, OnChange: func(s string) { typed = s }})
		root.Children[0] = stage
		return root
	}, nsgotest.Size(1190, 760), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
	app.Focus("id:focus-edit")
	app.Key("h")
	app.Key("t")
	if typed != "ht" || host.c.ActiveTool() != chart.ToolIdle {
		t.Fatalf("text editing hijacked: typed=%q active=%v", typed, host.c.ActiveTool())
	}
	app.Press("id:trend")
	app.Key("escape")
	if host.c.ActiveTool() != chart.ToolIdle {
		t.Fatal("toolbar failed after editing")
	}
}
