package main

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

func drawingSpaceHost(t *testing.T, indicator string) (*workstationApp, *nsgotest.App) {
	t.Helper()
	var host *workstationApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		host, node = newWorkstation(cx, demoBars(), demoDataID, "", hostOptions{indicator: indicator, skin: skinStudio})
		return node
	}, nsgotest.Size(1190, 760))
	app.Settle()
	return host, app
}

func workstationHasPane(c *chart.Chart, pane chart.PaneID) bool {
	for _, p := range c.Panes() {
		if p.ID == pane {
			return true
		}
	}
	return false
}

func TestDisplayTogglePreservesDrawingsAndHistory(t *testing.T) {
	for _, tc := range []struct {
		name    string
		pane    chart.PaneID
		axis    chart.AxisID
		value   float64
		enable  func(*workstationApp)
		disable func(*workstationApp)
	}{
		{
			name: "extra", pane: "extra", axis: chart.DefaultAxis, value: 50,
			enable:  func(a *workstationApp) { a.setExtraIndicator("RSI") },
			disable: func(a *workstationApp) { a.setExtraIndicator("") },
		},
		{
			name: "compare", pane: chart.PricePane, axis: "left", value: 3500,
			enable: func(a *workstationApp) {
				if !a.compareOn.Get() {
					a.toggleCompare()
				}
			},
			disable: func(a *workstationApp) {
				if a.compareOn.Get() {
					a.toggleCompare()
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host, app := drawingSpaceHost(t, "")
			app.Post(func() {
				tc.enable(host)
				ts := host.curBars[host.end-10].Timestamp
				add := func(ov chart.Overlay) {
					if err := host.c.AddOverlay(ov); err != nil {
						t.Fatal(err)
					}
				}
				add(chart.Overlay{ID: "untouched", Kind: chart.OverlayHorizontalLine, Pane: chart.PricePane, Points: []chart.Anchor{{Timestamp: ts, Value: 100}}})
				locked := chart.Overlay{ID: "locked", Kind: chart.OverlayHorizontalLine, Pane: tc.pane, Axis: tc.axis, Points: []chart.Anchor{{Timestamp: ts, Value: tc.value}}, Locked: true}
				hidden := chart.Overlay{ID: "hidden", Kind: chart.OverlayHorizontalLine, Pane: tc.pane, Axis: tc.axis, Points: []chart.Anchor{{Timestamp: ts, Value: tc.value + 1}}, Hidden: true, Style: &chart.OverlayStyle{Color: core.RGBA(0x4477aa, 1), LineWidth: 2}}
				add(locked)
				add(hidden)
				host.c.SelectOverlay("locked")
				before := host.c.SnapshotOverlays()
				if !host.c.CanUndo() {
					t.Fatal("fixture needs undo history")
				}
				if err := host.c.SetAxisManualScale(tc.pane, tc.axis, &chart.Bounds{Low: tc.value - 20, High: tc.value + 20}); err != nil {
					t.Fatal(err)
				}
				if tc.pane == "extra" {
					if err := host.c.SetMaximizedPane("extra"); err != nil {
						t.Fatal(err)
					}
					host.maximizedSig.Set("extra")
				}
				tc.disable(host)
				if !reflect.DeepEqual(host.c.SnapshotOverlays(), before) || host.c.SelectedOverlay() != "locked" || !host.c.CanUndo() {
					t.Fatal("closing display changed persisted drawings, selection, or history")
				}
				if tc.pane == "extra" {
					if !host.c.PaneCollapsed("extra") || host.c.MaximizedPane() != "" || host.maximizedSig.Get() != "" {
						t.Fatal("disabled extra pane should be collapsed and maximization cleared")
					}
					if _, ok := host.c.IndicatorValue("extra", ts, 0); ok {
						t.Fatal("disabled indicator was left active")
					}
				} else {
					dp := chart.DataPoint{Pane: tc.pane, Axis: tc.axis, Timestamp: ts, Value: tc.value}
					if _, ok := host.c.DataToScreen(dp); !ok {
						t.Fatal("left drawing space was removed")
					}
				}
				tc.enable(host)
				if !reflect.DeepEqual(host.c.SnapshotOverlays(), before) || host.c.SelectedOverlay() != "locked" {
					t.Fatal("reopening display changed original document")
				}
				if tc.pane == "extra" && host.c.PaneCollapsed("extra") {
					t.Fatal("reopening left the indicator collapsed")
				}
				if !host.c.Undo() || len(host.c.SnapshotOverlays().Overlays) != 2 || !host.c.Redo() || !reflect.DeepEqual(host.c.SnapshotOverlays(), before) {
					t.Fatal("display toggles pruned or created spurious undo snapshots")
				}
			})
			app.Settle()
		})
	}
}

func TestDisplayTogglePreservesRedoOnlyCoordinateSpace(t *testing.T) {
	for _, name := range []string{"extra", "compare"} {
		t.Run(name, func(t *testing.T) {
			host, app := drawingSpaceHost(t, "")
			app.Post(func() {
				pane, axis, v := chart.PaneID("extra"), chart.DefaultAxis, 50.0
				enable := func() { host.setExtraIndicator("RSI") }
				disable := func() { host.setExtraIndicator("") }
				if name == "compare" {
					pane, axis, v = chart.PricePane, "left", 3500
					enable, disable = host.toggleCompare, host.toggleCompare
				}
				enable()
				ts := host.curBars[host.end-10].Timestamp
				if err := host.c.AddOverlay(chart.Overlay{ID: "redo-only", Kind: chart.OverlayHorizontalLine, Pane: pane, Axis: axis, Points: []chart.Anchor{{Timestamp: ts, Value: v}}}); err != nil {
					t.Fatal(err)
				}
				want := host.c.SnapshotOverlays()
				if !host.c.Undo() || len(host.c.SnapshotOverlays().Overlays) != 0 || !host.c.CanRedo() {
					t.Fatal("fixture needs a redo-only reference")
				}
				disable()
				if !host.c.CanRedo() {
					t.Fatal("disabled display pruned redo-only reference")
				}
				enable()
				if !host.c.Redo() || !reflect.DeepEqual(host.c.SnapshotOverlays(), want) {
					t.Fatal("reopening did not retain redo-only drawing")
				}
			})
			app.Settle()
		})
	}
}

func TestDisplayToggleRemovesUnusedCoordinateSpace(t *testing.T) {
	host, app := drawingSpaceHost(t, "")
	app.Post(func() {
		host.setExtraIndicator("RSI")
		host.setExtraIndicator("")
		if workstationHasPane(host.c, "extra") {
			t.Fatal("unused indicator pane should still be removed")
		}
		host.toggleCompare()
		host.toggleCompare()
		dp := chart.DataPoint{Pane: chart.PricePane, Axis: "left", Timestamp: host.curBars[host.end-10].Timestamp, Value: 3500}
		if _, ok := host.c.DataToScreen(dp); ok {
			t.Fatal("unused comparison axis should still be removed")
		}
	})
	app.Settle()
}

// Saving while optional series are disabled must also survive a fresh process
// with no optional indicators or comparison enabled.
func TestDisabledDrawingSpacesSurviveRestart(t *testing.T) {
	bars := demoBars()
	path := filepath.Join(t.TempDir(), "drawing-spaces.json")
	var host *workstationApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		host, node = newWorkstation(cx, bars, demoDataID, path, hostOptions{})
		return node
	}, nsgotest.Size(1190, 760))
	app.Settle()
	var want chart.OverlayDocument
	app.Post(func() {
		host.setExtraIndicator("RSI")
		host.toggleCompare()
		ts := host.curBars[host.end-10].Timestamp
		for _, ov := range []chart.Overlay{
			{ID: "extra-drawing", Kind: chart.OverlayHorizontalLine, Pane: "extra", Points: []chart.Anchor{{Timestamp: ts, Value: 50}}},
			{ID: "compare-drawing", Kind: chart.OverlayHorizontalLine, Pane: chart.PricePane, Axis: "left", Points: []chart.Anchor{{Timestamp: ts, Value: 3500}}},
		} {
			if err := host.c.AddOverlay(ov); err != nil {
				t.Fatal(err)
			}
		}
		want = host.c.SnapshotOverlays()
		host.setExtraIndicator("")
		host.toggleCompare()
		host.saveDrawings()
	})
	app.Settle()
	onDisk, err := readDrawings(path)
	if err != nil || !reflect.DeepEqual(onDisk, want) {
		t.Fatalf("disabled display save: %v %v", onDisk, err)
	}
	var fresh *workstationApp
	restarted := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		fresh, node = newWorkstation(cx, bars, demoDataID, path, hostOptions{})
		return node
	}, nsgotest.Size(1190, 760))
	restarted.Settle()
	restarted.Post(func() {
		if !fresh.savedOK || !reflect.DeepEqual(fresh.c.SnapshotOverlays(), want) ||
			!fresh.c.PaneCollapsed("extra") || fresh.extraInd.Get() != "" || fresh.compareOn.Get() {
			t.Fatal("restart failed to restore hidden drawing coordinate spaces")
		}
		fresh.setExtraIndicator("RSI")
		fresh.toggleCompare()
		if fresh.c.PaneCollapsed("extra") || !reflect.DeepEqual(fresh.c.SnapshotOverlays(), want) {
			t.Fatal("reopening after restart changed persisted drawings")
		}
	})
	restarted.Settle()
}

func TestStartupDrawingSpacesRollbackOnInvalidDocument(t *testing.T) {
	bars := demoBars()
	ts := bars[len(bars)/2].Timestamp
	path := filepath.Join(t.TempDir(), "invalid-spaces.json")
	doc := chart.OverlayDocument{Version: chart.OverlayDocumentVersion, Symbol: demoDataID.Symbol, Interval: demoDataID.Interval,
		Overlays: []chart.Overlay{
			{ID: "extra-valid", Kind: chart.OverlayHorizontalLine, Pane: "extra", Points: []chart.Anchor{{Timestamp: ts, Value: 50}}},
			{ID: "left-valid", Kind: chart.OverlayHorizontalLine, Pane: chart.PricePane, Axis: "left", Points: []chart.Anchor{{Timestamp: ts, Value: 3500}}},
			{ID: "invalid-space", Kind: chart.OverlayHorizontalLine, Pane: "unregistered", Points: []chart.Anchor{{Timestamp: ts, Value: 10}}},
		}}
	if err := writeDrawings(path, doc); err != nil {
		t.Fatal(err)
	}
	var host *workstationApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		host, node = newWorkstation(cx, bars, demoDataID, path, hostOptions{})
		return node
	}, nsgotest.Size(1190, 760))
	app.Settle()
	app.Post(func() {
		dp := chart.DataPoint{Pane: chart.PricePane, Axis: "left", Timestamp: ts, Value: 3500}
		_, hasLeft := host.c.DataToScreen(dp)
		if host.savedOK || len(host.c.SnapshotOverlays().Overlays) != 0 || workstationHasPane(host.c, "extra") || hasLeft {
			t.Fatal("invalid document leaked partial drawing space or overlay")
		}
	})
	app.Settle()
}
