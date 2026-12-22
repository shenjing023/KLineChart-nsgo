package klinechart

import (
	"errors"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

func TestV04MarkersValidationLazyMountAndLifecycle(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars[40:])

	// Idle chart must have zero marker canvas nodes.
	if len(app.Query("id:klinechart-markers")) != 0 {
		t.Fatal("idle chart should not mount klinechart-markers")
	}

	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "sub", Label: "Sub"}); err != nil {
			t.Fatal(err)
		}
		// Valid set with mixed panes, defaults, duplicate timestamps, and a dormant older timestamp.
		err := c.SetMarkers([]BarMarker{
			{ID: "second", Timestamp: bars[100].Timestamp, Position: MarkerAboveBar, Shape: MarkerArrowDown, Text: "S"},
			{ID: "dormant", Timestamp: bars[10].Timestamp, Text: "OLD"},
			{ID: "first-same-ts", Timestamp: bars[100].Timestamp, Position: MarkerAboveBar, Shape: MarkerText, Text: "9"},
			{ID: "vol", Pane: VolumePane, Timestamp: bars[95].Timestamp, Position: MarkerAboveBar, Shape: MarkerCircle, Text: "V"},
			{ID: "sub", Pane: "sub", Timestamp: bars[95].Timestamp, Position: MarkerBelowBar, Shape: MarkerSquare, Text: "X"},
		})
		if err != nil {
			t.Fatalf("SetMarkers valid err = %v", err)
		}

		got := c.Markers()
		if len(got) != 5 {
			t.Fatalf("Markers len = %d, want 5", len(got))
		}
		if got[0].ID != "dormant" || got[3].ID != "second" || got[4].ID != "first-same-ts" {
			t.Errorf("stable timestamp ordering broken: %+v", got)
		}
		if got[1].Pane != VolumePane || got[4].Pane != PricePane || got[4].Position != MarkerAboveBar || got[4].Shape != MarkerText {
			t.Errorf("marker defaults not normalized: %+v", got)
		}
		// Mutating returned slice must not affect internal state.
		got[0].Text = "MUTATED"
		if c.Markers()[0].Text != "OLD" {
			t.Error("Markers() returned aliased state")
		}

		// Atomic failure cases must preserve the existing 5 markers.
		if err := c.SetMarkers([]BarMarker{{Pane: "missing", Timestamp: bars[100].Timestamp}}); !errors.Is(err, ErrMarker) {
			t.Errorf("unknown pane err = %v, want ErrMarker", err)
		}
		if err := c.SetMarkers([]BarMarker{{Position: "sideways", Timestamp: bars[100].Timestamp}}); !errors.Is(err, ErrMarker) {
			t.Errorf("bad position err = %v, want ErrMarker", err)
		}
		if err := c.SetMarkers([]BarMarker{{Shape: "triangle", Timestamp: bars[100].Timestamp}}); !errors.Is(err, ErrMarker) {
			t.Errorf("bad shape err = %v, want ErrMarker", err)
		}
		if err := c.SetMarkers([]BarMarker{{ID: strings.Repeat("a", 65), Timestamp: bars[100].Timestamp}}); !errors.Is(err, ErrMarker) {
			t.Errorf("long ID err = %v, want ErrMarker", err)
		}
		if err := c.SetMarkers([]BarMarker{{Text: strings.Repeat("九", 25), Timestamp: bars[100].Timestamp}}); !errors.Is(err, ErrMarker) {
			t.Errorf("long rune text err = %v, want ErrMarker", err)
		}
		if err := c.SetMarkers([]BarMarker{{Text: "bad\nline", Timestamp: bars[100].Timestamp}}); !errors.Is(err, ErrMarker) {
			t.Errorf("control rune err = %v, want ErrMarker", err)
		}
		tooMany := make([]BarMarker, maxBarMarkers+1)
		if err := c.SetMarkers(tooMany); !errors.Is(err, ErrMarker) {
			t.Errorf("tooMany err = %v, want ErrMarker", err)
		}
		if len(c.Markers()) != 5 {
			t.Fatalf("failed SetMarkers mutated existing state: len = %d", len(c.Markers()))
		}
	})
	app.Settle()

	// Markers render on the existing drawings canvas without adding a new node slot.
	if len(app.Query("id:klinechart-markers")) != 0 {
		t.Fatal("markers should share klinechart-drawings without mounting a separate node")
	}
	md := app.Find("id:klinechart-drawings").Drawing
	if !hasDrawText(md, func(s string) bool { return s == "S" }) || !hasDrawText(md, func(s string) bool { return s == "9" }) {
		t.Error("expected stacked marker texts S and 9 on drawings canvas")
	}

	// RemovePane must not be blocked by markers and must prune markers on that pane.
	app.Post(func() {
		if err := c.RemovePane("sub"); err != nil {
			t.Fatalf("RemovePane(sub) blocked by markers: %v", err)
		}
		for _, m := range c.Markers() {
			if m.Pane == "sub" {
				t.Errorf("marker on removed pane was not pruned: %+v", m)
			}
		}
		// PrependHistory retains markers and surfaces dormant ones.
		if err := c.PrependHistory(bars[:40]); err != nil {
			t.Fatal(err)
		}
		if len(c.Markers()) != 4 {
			t.Fatalf("PrependHistory lost markers: len = %d", len(c.Markers()))
		}
		// Switching Series clears markers.
		if _, err := c.SetSeries(Series{Symbol: "NEW", Interval: "1D"}, bars); err != nil {
			t.Fatal(err)
		}
		if len(c.Markers()) != 0 {
			t.Errorf("SetSeries did not clear markers: len = %d", len(c.Markers()))
		}
	})
	app.Settle()

	mdCleared := app.Find("id:klinechart-drawings").Drawing
	if hasDrawText(mdCleared, func(s string) bool { return s == "S" || s == "9" || s == "OLD" }) {
		t.Error("drawings canvas should clear marker texts after SetSeries")
	}
}

func TestV04MarkersScalesPanAndOffscreenFilter(t *testing.T) {
	bars := historyBars(160)
	app, c := withChart(t, bars)

	app.Post(func() {
		c.SetPaneLegendsVisible(true)
		markers := []BarMarker{
			{Timestamp: bars[150].Timestamp, Position: MarkerAboveBar, Shape: MarkerArrowDown, Text: "SELL", Color: core.RGBA(0xf47578, 1)},
			{Timestamp: bars[150].Timestamp, Position: MarkerBelowBar, Shape: MarkerArrowUp, Text: "BUY", Color: core.RGBA(0x38bc95, 1)},
			{Timestamp: bars[150].Timestamp, Position: MarkerInBar, Shape: MarkerCircle, Text: "MID"},
			{Timestamp: bars[159].Timestamp, Position: MarkerAboveBar, Shape: MarkerText, Text: "LAST"},
		}
		if err := c.SetMarkers(markers); err != nil {
			t.Fatal(err)
		}
		// Verify rendering across ScaleLog, ScalePercent, panSlab, and live UpdateBar.
		for _, mode := range []PriceScaleMode{ScaleLinear, ScaleLog, ScalePercent} {
			if err := c.SetPriceScaleMode(mode); err != nil {
				t.Fatal(err)
			}
			c.pointerPan(-6)
			c.finishPan()
		}
		c.ScrollToLatest()
		last := bars[159]
		last.Close += 0.5
		if err := c.UpdateBar(last); err != nil {
			t.Fatal(err)
		}
		if err := c.SetMaximizedPane(PricePane); err != nil {
			t.Fatal(err)
		}
	})
	app.Settle()

	md := app.Find("id:klinechart-drawings").Drawing
	if !hasDrawText(md, func(s string) bool { return s == "LAST" }) {
		t.Error("expected LAST marker text on latest bar")
	}

	// Manually push bars off-screen via manual scale; off-screen markers must be skipped.
	app.Post(func() {
		if err := c.SetPriceScaleMode(ScaleLinear); err != nil {
			t.Fatal(err)
		}
		if c.manualScales == nil {
			c.manualScales = make(map[PaneID]chartcore.PriceScale)
		}
		c.manualScales[PricePane] = chartcore.PriceScale{Low: 9000, High: 10000}
		c.invalidate()
	})
	app.Settle()

	md2 := app.Find("id:klinechart-drawings").Drawing
	if hasDrawText(md2, func(s string) bool { return s == "SELL" || s == "BUY" }) {
		t.Error("off-screen markers should be skipped when pushed outside manual Y scale")
	}

	app.Post(func() {
		c.ClearMarkers()
	})
	app.Settle()
	md3 := app.Find("id:klinechart-drawings").Drawing
	if hasDrawText(md3, func(s string) bool { return s == "LAST" }) {
		t.Error("ClearMarkers did not clear marker texts from klinechart-drawings")
	}
}
