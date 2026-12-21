package klinechart

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestPlotRecordingStaysWithin2000CommandsAt250VisibleBars(t *testing.T) {
	chart := plotFixture(t)
	d := core.NewDrawing(nil)
	chart.recordPlot(d, core.Size{Width: 1280, Height: 640})
	// Candle and volume batches reduce the former 4,872 commands.
	// Use a budget, rather than pinning unrelated grid or font details.
	if n := len(d.Ops); n == 0 || n > 2000 {
		t.Fatalf("250-bar command budget: got %d, want 1–2000", n)
	}
}
