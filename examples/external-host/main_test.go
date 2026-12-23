package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

func TestExternalHostPublicAPIRegression(t *testing.T) {
	var h *hostHandle
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var node core.Node
		h, node = buildExternalHost(cx)
		return node
	}, nsgotest.Size(1280, 720), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))

	// 1. Both charts mounted in SyncGroup + TooltipFixed active.
	app.Find("id:ext-primary-plot")
	app.Find("id:ext-primary-tooltip-fixed")
	app.Find("id:ext-secondary-plot")
	if got := len(h.syncGroup.Charts()); got != 2 {
		t.Fatalf("SyncGroup chart count = %d, want 2", got)
	}

	// 2. Parameterized indicators compute finite values.
	vrBefore := h.primary.VisibleRange()
	if vrBefore.To <= vrBefore.From {
		t.Fatalf("expected non-empty visible range, got %+v", vrBefore)
	}

	waitHistory := func(label string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			app.Settle()
			select {
			case err := <-h.historyDone:
				if err != nil {
					t.Fatalf("%s failed: %v", label, err)
				}
				app.Settle()
				return
			default:
				time.Sleep(5 * time.Millisecond)
			}
		}
		t.Fatalf("timed out waiting for %s callback", label)
	}

	// 3. Background goroutine async history failure + retry + pagination via Scope.Post.
	h.mu.Lock()
	h.failNext = true
	h.mu.Unlock()
	if !h.primary.RequestHistory() {
		t.Fatal("RequestHistory() returned false before first fetch")
	}
	waitHistory("FailHistory")

	if !h.primary.RequestHistory() {
		t.Fatal("RequestHistory() returned false after FailHistory")
	}
	waitHistory("ApplyHistoryPage")

	// Stale request ID is rejected with ErrHistoryRequest.
	if err := h.primary.ApplyHistoryPage(999999, nil, false); !errors.Is(err, chart.ErrHistoryRequest) {
		t.Fatalf("stale ApplyHistoryPage error = %v, want ErrHistoryRequest", err)
	}

	// 4. Real-time bar update on current generation.
	loc := shanghaiLocation()
	lastDay := time.Date(2026, time.May, 1, 0, 0, 0, 0, loc)
	liveBar := chart.Bar{
		Timestamp: lastDay.UnixMilli(),
		Open:      130.0,
		High:      134.5,
		Low:       128.8,
		Close:     133.2,
		Volume:    185000,
	}
	if err := h.primary.UpdateSeries(h.epoch, liveBar); err != nil {
		t.Fatalf("UpdateSeries live append failed: %v", err)
	}
	if val, ok := h.primary.IndicatorValue("ma-host", liveBar.Timestamp, 0); !ok || math.IsNaN(val) {
		t.Fatalf("expected finite MA-HOST value at live bar, got (%v, %v)", val, ok)
	}
	if val, ok := h.primary.IndicatorValue("rsi-host", liveBar.Timestamp, 0); !ok || math.IsNaN(val) {
		t.Fatalf("expected finite RSI-HOST value at live bar, got (%v, %v)", val, ok)
	}

	// 5. Drawings JSON v1 snapshot -> marshal -> unmarshal -> restore round-trip.
	if err := h.primary.AddDrawing(chart.Drawing{
		ID:    "ext-hline",
		Kind:  chart.HorizontalLine,
		Start: chart.DataPoint{Pane: chart.PricePane, Timestamp: liveBar.Timestamp, Value: 131.5},
		Style: &chart.DrawingStyle{Dashed: true, LineWidth: 1.5},
	}); err != nil {
		t.Fatalf("AddDrawing failed: %v", err)
	}
	doc := h.primary.SnapshotDrawings()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("json.Marshal(DrawingDocument) failed: %v", err)
	}
	var decoded chart.DrawingDocument
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(DrawingDocument) failed: %v", err)
	}
	if decoded.Version != 1 || len(decoded.Drawings) != 1 || decoded.Drawings[0].ID != "ext-hline" {
		t.Fatalf("unexpected decoded DrawingDocument: %+v", decoded)
	}
	if err := h.primary.RestoreDrawings(decoded); err != nil {
		t.Fatalf("RestoreDrawings failed: %v", err)
	}

	// 6. ExportPNG produces valid decodable PNG with zero side effects on VisibleRange.
	vrExportBefore := h.primary.VisibleRange()
	var buf bytes.Buffer
	if err := h.primary.ExportPNG(&buf, chart.ExportOptions{Width: 900, Height: 540, PixelRatio: 1.5}); err != nil {
		t.Fatalf("ExportPNG failed: %v", err)
	}
	img, err := png.Decode(&buf)
	if err != nil {
		t.Fatalf("png.Decode failed: %v", err)
	}
	if img.Bounds().Dx() != 1350 || img.Bounds().Dy() != 810 {
		t.Fatalf("exported PNG size = %dx%d, want 1350x810", img.Bounds().Dx(), img.Bounds().Dy())
	}
	if vrExportAfter := h.primary.VisibleRange(); vrExportAfter != vrExportBefore {
		t.Fatalf("ExportPNG mutated VisibleRange: %+v -> %+v", vrExportBefore, vrExportAfter)
	}

	// 7. Dual-chart SyncGroup crosshair broadcast + dynamic unmount auto-detach.
	app.HoverAt("id:ext-primary", core.Point{X: 350, Y: 200})
	secCharts := h.syncGroup.Charts()
	if len(secCharts) != 2 {
		t.Fatalf("expected 2 charts in SyncGroup, got %d", len(secCharts))
	}
	if _, ok := secCharts[1].SyncedTimestamp(); !ok {
		t.Fatal("expected secondary chart to receive SyncedTimestamp from primary hover")
	}
	h.showSecond.Set(false)
	app.Settle()
	if got := len(h.syncGroup.Charts()); got != 1 {
		t.Fatalf("SyncGroup chart count after secondary unmount = %d, want 1", got)
	}

	// 8. SetSeries symbol switch increments generation & rejects stale epoch writes.
	oldEpoch := h.epoch
	newBars := generateBars(time.Date(2026, time.January, 5, 0, 0, 0, 0, loc), 80, 0, 50.0)
	newEpoch, err := h.primary.SetSeries(chart.Series{Symbol: "000001.SZ", Interval: "1d"}, newBars)
	if err != nil {
		t.Fatalf("SetSeries switch failed: %v", err)
	}
	if newEpoch <= oldEpoch {
		t.Fatalf("expected generation to advance: %d -> %d", oldEpoch, newEpoch)
	}
	if err := h.primary.UpdateSeries(oldEpoch, newBars[len(newBars)-1]); !errors.Is(err, chart.ErrSeries) {
		t.Fatalf("stale UpdateSeries error = %v, want ErrSeries", err)
	}
	if len(h.primary.SnapshotDrawings().Drawings) != 0 {
		t.Fatal("switching symbol should clear previous series drawings")
	}
}

func TestPublicOptionsRemainComparableAndDocumentedIndicatorCompiles(t *testing.T) {
	prec := 0
	opts := chart.Options{PriceDecimals: &prec}
	// Preserve real host uses: comparison and map keys on public options.
	if empty := (chart.Options{}); empty == opts || !map[chart.Options]bool{opts: true}[opts] {
		t.Fatal("Options unexpectedly lost value/key semantics")
	}
	var registration error
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c := chart.New(cx, opts)
		registration = c.AddIndicator("vol-ma-host", "VOL-MA", chart.VolumePane)
		return c.View()
	}, nsgotest.Size(640, 350))
	app.Settle()
	if registration != nil {
		t.Fatalf("documented AddIndicator failed: %v", registration)
	}
}

func TestThemeCompatibility(t *testing.T) {
	dark := chart.DarkTheme()
	light := chart.LightTheme()
	if dark != chart.DarkTheme() || light != chart.LightTheme() {
		t.Fatal("built-in themes lost value comparability")
	}
	index := map[chart.Theme]string{dark: "dark", light: "light"}
	if index[dark] != "dark" || index[light] != "light" {
		t.Fatal("Theme is no longer usable as a map key")
	}
	transparent := chart.Theme{
		Background: core.RGBA(0x000000, 0),
		Grid:       core.RGBA(0x000000, 0),
		Text:       core.RGBA(0xffffff, 1),
		Muted:      core.RGBA(0x808080, 1),
		Rising:     core.RGBA(0xf47578, 1),
		Falling:    core.RGBA(0x38bc95, 1),
		Unchanged:  core.RGBA(0x9aaac0, 1),
		Cursor:     core.RGBA(0x000000, 0),
		Tooltip:    core.RGBA(0x000000, 0),
		Average:    [3]core.Color{core.RGBA(0xf4bb67, 1), core.RGBA(0x73b7fa, 1), core.RGBA(0xc9a4f7, 1)},
	}
	same := transparent
	if same != transparent || !map[chart.Theme]bool{transparent: true}[transparent] {
		t.Fatal("a theme with transparent black fields lost comparability")
	}
	var zero core.Color
	if transparent.Background != zero || transparent.Cursor != zero || transparent.Tooltip != zero {
		t.Fatal("transparent black was not preserved as a field value")
	}

	// The positional literal is compiled in its own package so host vet keeps
	// checking production code for non-keyed struct literals.
	bin := filepath.Join(t.TempDir(), "themelayout.exe")
	cmd := exec.Command("go", "build", "-o", bin, "./testdata/themelayout")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("legacy positional Theme literal no longer compiles: %v\n%s", err, out)
	}

	var c *chart.Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = chart.New(cx, chart.Options{Theme: &transparent})
		return c.View()
	}, nsgotest.Size(640, 350))
	app.Settle()
	plot := app.Find("id:klinechart-plot").Drawing
	app.Post(func() {
		c.SetTheme(transparent)
		c.SetTheme(dark)
		c.SetTheme(dark)
	})
	app.Settle()
	if app.Find("id:klinechart-plot").Drawing == plot {
		t.Fatal("switching to a different theme did not re-record the plot")
	}
	after := app.Find("id:klinechart-plot").Drawing
	app.Post(func() { c.SetTheme(dark) })
	app.Settle()
	if app.Find("id:klinechart-plot").Drawing != after {
		t.Fatal("setting the same theme twice re-recorded the plot")
	}
}
