package klinechart

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestOverlayDocumentVersion2AtomicAndRemovePanePrunesUndo(t *testing.T) {
	bars := makeTestBars(150)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 600, TestID: "ov"})
		if _, err := c.SetSeries(Series{Symbol: "600519.SH", Interval: "1d"}, bars); err != nil {
			t.Fatal(err)
		}
		if err := c.AddPane(PaneOptions{ID: "macd", Label: "MACD"}); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1000, 600))
	app.Settle()

	app.Post(func() {
		if err := c.AddOverlay(Overlay{
			ID:   "h1",
			Kind: OverlayHorizontalLine,
			Pane: PricePane,
			Points: []Anchor{
				{Timestamp: bars[100].Timestamp, Value: bars[100].Close},
			},
		}); err != nil {
			t.Fatalf("AddOverlay failed: %v", err)
		}

		// Version 1 rejected atomically without touching existing overlays.
		v1 := OverlayDocument{Version: 1, Symbol: "600519.SH"}
		if err := c.RestoreOverlays(v1); !errors.Is(err, ErrInvalidDocument) {
			t.Fatalf("RestoreOverlays v1 err = %v, want ErrInvalidDocument", err)
		}
		if got := len(c.SnapshotOverlays().Overlays); got != 1 {
			t.Fatalf("overlays mutated after rejected v1 restore: %d", got)
		}

		// Version 2 JSON round-trip succeeds.
		doc := c.SnapshotOverlays()
		if doc.Version != OverlayDocumentVersion {
			t.Fatalf("SnapshotOverlays version = %d, want %d", doc.Version, OverlayDocumentVersion)
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var decoded OverlayDocument
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		if err := c.RestoreOverlays(decoded); err != nil {
			t.Fatalf("RestoreOverlays v2 failed: %v", err)
		}

		// Add overlay on custom pane: RemovePane must reject while overlay exists,
		// then removing the overlay and pane must prune undo so Undo/Redo cannot resurrect it.
		if err := c.AddOverlay(Overlay{
			ID:     "macd-h1",
			Kind:   OverlayHorizontalLine,
			Pane:   "macd",
			Points: []Anchor{{Timestamp: bars[100].Timestamp, Value: 1}},
		}); err != nil {
			t.Fatal(err)
		}
		if err := c.RemovePane("macd"); err == nil {
			t.Fatal("RemovePane should reject pane still referenced by an overlay")
		}
		if !c.RemoveOverlay("macd-h1") {
			t.Fatal("RemoveOverlay failed")
		}
		if err := c.RemovePane("macd"); err != nil {
			t.Fatal(err)
		}
		c.Undo()
		c.Redo()
		for _, ov := range c.SnapshotOverlays().Overlays {
			if ov.ID == "macd-h1" {
				t.Fatal("RemovePane failed to prune undo history for macd overlay")
			}
		}
	})
	app.Settle()
}

func TestFutureWhitespaceDataScreenRoundTrip(t *testing.T) {
	bars := makeTestBars(150)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 600, TestID: "fut"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		c.SetRightOffsetBars(15)
		return c.View()
	}, nsgotest.Size(1000, 600))
	app.Settle()

	app.Post(func() {
		last := bars[len(bars)-1]
		dp := DataPoint{Pane: PricePane, Timestamp: last.Timestamp, OffsetBars: 6, Value: last.Close}
		pt, ok := c.DataToScreen(dp)
		if !ok {
			t.Fatal("DataToScreen failed for future whitespace point")
		}
		back, ok := c.ScreenToData(pt)
		if !ok || back.Timestamp != last.Timestamp || back.OffsetBars != 6 {
			t.Fatalf("ScreenToData round-trip = (%+v, %v), want OffsetBars=6", back, ok)
		}
	})
	app.Settle()
}
