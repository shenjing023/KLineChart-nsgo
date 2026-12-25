package render

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/raster"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

// TestMarkerAxisCacheRecordParity exercises both ordinary and LOD paths with
// interleaved axes, panes and sides, duplicated slots, absent axes, and repeated
// recordings through a reused Pipeline. The digest also supports exact external
// comparisons of the same fixture across code revisions.
func TestMarkerAxisCacheRecordParity(t *testing.T) {
	for _, lod := range []bool{false, true} {
		t.Run(fmt.Sprint(lod), func(t *testing.T) {
			n := 300
			if lod {
				n = 10000
			}
			store, eng, model, vp, _, _ := setupFixture(t, n, true, lod, true, 0)
			var fs FrameState
			snap := fs.Commit(gfx.DirtyAll, CommitInput{Width: 1280, Height: 720, Model: model, VP: vp, Primary: store, Compute: eng})
			req := FrameRequest{Layout: *snap.Layout, Scales: snap.Scales.Scales, Primary: store, Model: model, Compute: eng, Theme: DarkTheme(), Pixel: gfx.NewPixelAlign(1, 0)}
			if req.Layout.Time.LODActive() != lod {
				t.Fatal("fixture projection mismatch")
			}
			vis := req.Layout.Time.Visible()
			for i := range 512 {
				// Same bar on all four axes; ID spelling alternates empty/default
				// and invalid explicit IDs. Mix side and glyph independently.
				idx := vis.From + (i/16)%max(1, vis.To-vis.From)
				pane, axis := scene.PricePane, scene.DefaultAxis
				switch i % 8 {
				case 0:
					axis = ""
				case 1:
					axis = "left"
				case 2:
					pane = scene.VolumePane
				case 3:
					pane = "macd"
				case 4:
					axis = "missing"
				case 5:
					axis = "left"
				case 6:
					pane = scene.VolumePane
				}
				glyph := gfx.MarkerSquare
				switch i % 5 {
				case 1:
					glyph = gfx.MarkerCircle
				case 2:
					glyph = gfx.MarkerArrowDown
				case 3:
					glyph = gfx.MarkerArrowUp
				case 4:
					glyph = gfx.MarkerText
				}
				req.Markers = append(req.Markers, MarkerItem{Pane: pane, Axis: axis, Timestamp: store.Timestamp(idx), Above: i%3 == 0, Glyph: glyph, Text: "M"})
			}
			var p Pipeline
			digest := func(tape *gfx.Tape) ([32]byte, [32]byte) {
				t.Helper()
				raw, err := json.Marshal(tape)
				if err != nil {
					t.Fatal(err)
				}
				img := raster.Rasterize(tape, 1280, 720, 1, nil)
				return sha256.Sum256(raw), sha256.Sum256(img.Pix)
			}
			var tape gfx.Tape
			p.Execute(&tape, ScopeMarkers, &req)
			if tape.Len() == 0 || len(tape.Rects) == 0 {
				t.Fatal("no marker geometry")
			}
			a, b := digest(&tape)
			// Reuse previously populated caches with a different request first.
			other := req
			other.Markers = req.Markers[1:29]
			var scratch gfx.Tape
			p.Execute(&scratch, ScopeMarkers, &other)
			tape.Reset()
			p.Execute(&tape, ScopeMarkers, &req)
			c, d := digest(&tape)
			if a != c || b != d {
				t.Fatalf("cache reuse changed marker tape/pixels: %x %x vs %x %x", a, b, c, d)
			}
			t.Logf("lod=%v tape=%x pixels=%x", lod, a, b)
		})
	}
}
