package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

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
	app.PressAt("id:work-chart", core.Point{X: 350, Y: 175})
	app.Find("text:Drawings 1 · Selected drawing-1")
	app.Press("id:save")
	stored, err := readDrawings(target)
	if err != nil || stored.Version != 1 || len(stored.Drawings) != 1 || stored.Drawings[0].Kind != chart.HorizontalLine {
		t.Fatalf("persistence: %#v %v", stored, err)
	}
	app.Press("id:delete")
	app.Find("text:Drawings 0 · Selected ")
	app.Press("id:restore")
	app.Find("text:Drawings 1 · Selected ")
	app.Press("id:older")
	app.Press("id:history")
	app.Press("id:live")
	app.Press("id:latest")
	app.Press("id:theme")
	other := nsgotest.Start(t, root, nsgotest.Size(1190, 760))
	other.Find("text:Drawings 1 · Selected ")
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
	if after == before || !strings.Contains(after, "Live bar accepted") {
		t.Fatalf("replay: %q -> %q", before, after)
	}
	app.Press("id:replay")
	app.Advance(500 * time.Millisecond)
	final := state()
	if !strings.Contains(final, "Replay paused") || strings.SplitN(final, " · ", 3)[1] != strings.SplitN(after, " · ", 3)[1] {
		t.Fatalf("replay pause: %q -> %q", after, final)
	}
}

func TestIndicatorSelectorMatchesLaunchOptionsIncludingWilder(t *testing.T) {
	for _, start := range []string{"", "RSI-WILDER"} {
		t.Run(start, func(t *testing.T) {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return makeWorkstation(cx, demoBars(), demoDataID, "", hostOptions{indicator: start})
			}, nsgotest.Size(1210, 870))
			want := []string{"RSI", "RSI-WILDER", "KDJ", "EMA", "BOLL", ""}
			if start == "RSI-WILDER" {
				want = append(want[2:], want[:2]...)
			}
			for _, id := range want {
				app.Press("id:indicator-select")
				label := "Extra indicator: " + id
				if id == "" {
					label = "Extra indicator off"
				}
				if state := app.Find("id:work-state").Text; !strings.HasSuffix(state, label) {
					t.Fatalf("expected %q, got %q", label, state)
				}
			}
		})
	}
}
