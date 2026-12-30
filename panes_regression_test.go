package klinechart

import (
	"errors"
	"reflect"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
)

// Deleting a coordinate space clears only its markers. Recreating the same
// ID must not resurrect an earlier signal, even after the rendering cache runs.
func TestRemoveAxisAndPaneCascadePruneMarkers(t *testing.T) {
	bars := makeTestBars(300)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 600, TestID: "marker-prune"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1280, 600))
	app.Settle()

	axis := AxisOptions{ID: "left", Side: AxisLeft, Mode: ScaleLinear}
	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "aux", Label: "aux"}); err != nil {
			t.Fatal(err)
		}
		for _, pane := range []PaneID{PricePane, "aux"} {
			if err := c.AddAxis(pane, axis); err != nil {
				t.Fatal(err)
			}
			if err := c.SetAxisManualScale(pane, "left", &Bounds{Low: 0, High: 1}); err != nil {
				t.Fatal(err)
			}
		}
		c.SetMarkers([]BarMarker{
			{Pane: PricePane, Axis: "left", Timestamp: bars[290].Timestamp, Position: MarkerAboveBar, Shape: MarkerSquare, Text: "orphan"},
			{Timestamp: bars[291].Timestamp, Shape: MarkerSquare, Text: "keep-price"},
			{Pane: "aux", Axis: "left", Timestamp: bars[292].Timestamp, Shape: MarkerSquare, Text: "keep-aux-left"},
			{Pane: "aux", Timestamp: bars[293].Timestamp, Shape: MarkerSquare, Text: "keep-aux-default"},
		})
	})
	app.Settle()

	contains := func(s string) bool {
		t.Helper()
		if nodes := app.Query("id:marker-prune-drawings"); len(nodes) != 0 {
			d := nodes[0].Drawing
			for i := range d.Ops {
				if d.OpText(&d.Ops[i]) == s {
					return true
				}
			}
		}
		return false
	}
	if !contains("orphan") {
		t.Fatal("initial axis marker was not drawn")
	}
	app.Post(func() {
		before := append([]render.MarkerItem(nil), c.markers...)
		if err := c.AddCompareSeries("axis-series", PricePane, "left", AlignExact, core.RGBA(0x44bbcc, 1), "compare", bars); err != nil {
			t.Fatal(err)
		}
		if err := c.RemoveAxis(PricePane, "left"); !errors.Is(err, ErrAxis) {
			t.Fatalf("axis still in use: %v", err)
		}
		if !reflect.DeepEqual(c.markers, before) {
			t.Fatal("rejected delete modified markers")
		}
		if !c.RemoveCompareSeries("axis-series") {
			t.Fatal("compare wasn't removed")
		}
		if err := c.RemoveAxis(PricePane, "left"); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(c.markers, before[1:]) {
			t.Fatalf("removed wrong axis markers: %+v", c.markers)
		}
		// The old last item in the reused backing slice must not retain text.
		if cap(c.markers) >= len(before) && c.markers[:len(before)][len(before)-1] != (render.MarkerItem{}) {
			t.Fatal("pruned backing slice retained a stale marker")
		}
	})
	app.Settle()
	if contains("orphan") {
		t.Fatal("deleted axis marker still drawn")
	}
	app.Post(func() {
		if err := c.AddAxis(PricePane, axis); err != nil {
			t.Fatal(err)
		}
		if err := c.SetAxisManualScale(PricePane, "left", &Bounds{Low: 0, High: 1}); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()
	if contains("orphan") {
		t.Fatal("old marker reappeared on same-ID axis")
	}
	app.Post(func() {
		if err := c.RemovePane("aux"); err != nil {
			t.Fatal(err)
		}
		if len(c.markers) != 1 || c.markers[0].Text != "keep-price" {
			t.Fatalf("pane pruning affected unrelated markers: %+v", c.markers)
		}
	})
	app.Settle()
}
