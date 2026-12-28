package main

import (
	"bytes"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

func startLab(t testing.TB, n int) (*nsgotest.App, *lab) {
	t.Helper()
	var a *lab
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node { var node core.Node; a, node = newLab(cx, n, t.TempDir()); return node }, nsgotest.Size(windowW, windowH))
	app.Settle()
	return app, a
}
func TestDenseLabHistoryAndUpdateWorkflow(t *testing.T) {
	app, a := startLab(t, 1000)
	initial := a.c.Len()
	if len(a.c.Panes()) != 5 || len(a.c.SnapshotOverlays().Overlays) != 16 {
		t.Fatal("dense chart not configured")
	}
	app.Press("id:older")
	if a.c.FollowingLatest() {
		t.Fatal("did not enter history")
	}
	r := a.c.VisibleRange()
	absolute := a.head + r.From
	app.Press("id:prepend")
	if a.c.Len() != initial+256 || a.head+a.c.VisibleRange().From != absolute {
		t.Fatal("prepend changed viewport anchor")
	}
	for range 10 {
		app.Press("id:tail")
	}
	if a.c.Len() != initial+257 || a.c.FollowingLatest() {
		t.Fatal("live update changed historical viewport or lost append")
	}
	app.Press("id:latest")
	if !a.c.FollowingLatest() {
		t.Fatal("latest action did not recover following")
	}
}
func TestDenseLabPersistenceAndOffscreenExport(t *testing.T) {
	app, a := startLab(t, 1000)
	app.Press("id:save")
	app.Press("id:clear")
	if len(a.c.SnapshotOverlays().Overlays) != 0 {
		t.Fatal("clear did not work")
	}
	app.Press("id:restore")
	if len(a.c.SnapshotOverlays().Overlays) != 16 {
		t.Fatal("restore lost overlays")
	}
	app.Press("id:collapse")
	if !a.c.PaneCollapsed("rsi") {
		t.Fatal("RSI did not collapse")
	}
	app.Press("id:collapse")
	app.Press("id:legend")
	if !a.legendHidden {
		t.Fatal("legend not toggled")
	}
	app.Press("id:max")
	if a.c.MaximizedPane() != "macd" {
		t.Fatal("MACD not maximized")
	}
	app.Press("id:max")
	if a.c.MaximizedPane() != "" {
		t.Fatal("MACD not restored")
	}
	var prepared func(io.Writer) error
	var err error
	app.Post(func() { prepared, err = a.c.PreparePNG(chart.ExportOptions{Width: 640, Height: 480, PixelRatio: 1}) })
	app.Settle()
	if err != nil {
		t.Fatal(err)
	}
	var first, second bytes.Buffer
	if err := prepared(&first); err != nil {
		t.Fatal(err)
	}
	app.Press("id:tail")
	app.Press("id:theme")
	if err := prepared(&second); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Fatal("prepared snapshot changed after live updates")
	}
	cfg, err := png.DecodeConfig(&second)
	if err != nil || cfg.Width != 640 || cfg.Height != 480 {
		t.Fatalf("invalid exported image: %+v %v", cfg, err)
	}
}
func TestBurstIsBoundedAndStoppable(t *testing.T) {
	app, a := startLab(t, 1000)
	app.Press("id:mixed")
	for range 130 {
		app.Advance(25 * time.Millisecond)
	}
	if a.busy.Get() || a.events != burstSize || len(a.samples) != burstSize {
		t.Fatalf("unbounded burst: %d events, %d samples", a.events, len(a.samples))
	}
	if !strings.Contains(a.status.Get(), "本轮完成") {
		t.Fatal(a.status.Get())
	}
	if a.c.Len() != 1012 {
		t.Fatalf("append count %d", a.c.Len())
	}
	app.Press("id:burst")
	app.Advance(100 * time.Millisecond)
	app.Press("id:stop")
	done := a.events
	app.Advance(time.Second)
	if a.events != done || a.busy.Get() {
		t.Fatal("stopped burst kept running")
	}
}

// BenchmarkMixed100k reports headless NSGo engine interactions and allocations.
// It does not measure native window presentation or substitute for winbench.
func BenchmarkMixed100k(b *testing.B) {
	app, a := startLab(b, 100000)
	b.ReportAllocs()
	for b.Loop() {
		app.Post(func() { a.event(true) })
		app.Settle()
	}
}

func TestNativeHostExportButtonWritesReadableSnapshot(t *testing.T) {
	app, a := startLab(t, 1000)
	app.Press("id:export")
	deadline := time.Now().Add(3 * time.Second)
	for a.exporting.Get() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		app.Settle()
	}
	if a.exporting.Get() || !strings.Contains(a.status.Get(), "已导出") {
		t.Fatalf("PNG export did not complete: %s", a.status.Get())
	}
	files, err := filepath.Glob(filepath.Join(a.outDir, "stresslab-*.png"))
	if err != nil || len(files) != 1 {
		t.Fatalf("PNG files: %v %v", files, err)
	}
	f, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			t.Errorf("close PNG: %v", err)
		}
	}()
	cfg, err := png.DecodeConfig(f)
	if err != nil || cfg.Width != 1280 || cfg.Height != 760 {
		t.Fatalf("PNG: %+v %v", cfg, err)
	}
}
