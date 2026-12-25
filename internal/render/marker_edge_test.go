package render

import (
	"fmt"
	"math"
	"testing"

	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/raster"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

func TestMarkersProjectedEdgeFallback(t *testing.T) {
	for _, tc := range []struct {
		name          string
		lo, hi        float64
		manual, above bool
		count         int
		lod           bool
	}{
		{"volume-auto-below", 0, 0, false, false, 3, false},
		{"volume-auto-below-lod", 0, 0, false, false, 3, true},
		{"volume-manual-negative-baseline-near-bottom", -1000, 120000, true, false, 3, false},
		{"volume-manual-negative-baseline-middle", -120000, 120000, true, false, 3, false},
		{"volume-manual-top-edge", 0, 0, true, true, 3, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := 300
			if tc.lod {
				n = 10000
			}
			store, eng, model, vp, _, _ := setupFixture(t, n, false, tc.lod, false, 0)
			if tc.manual {
				hi := tc.hi
				if hi == 0 {
					hi = store.Volume(n - 1)
				}
				if err := model.SetAxisManualScale(scene.VolumePane, scene.DefaultAxis, &scene.Bounds{Low: tc.lo, High: hi}); err != nil {
					t.Fatal(err)
				}
			}
			var fs FrameState
			snap := fs.Commit(gfx.DirtyAll, CommitInput{Width: 1280, Height: 1000, Model: model, VP: vp, Primary: store, Compute: eng})
			req := FrameRequest{Layout: *snap.Layout, Scales: snap.Scales.Scales, Model: model, Primary: store, Compute: eng, Theme: DarkTheme(), Pixel: gfx.NewPixelAlign(1, 0)}
			var top, bot float64
			for _, p := range req.Layout.Panes {
				if p.ID == scene.VolumePane {
					top, bot, _ = p.AxisRect(scene.DefaultAxis)
				}
			}
			if bot-top < 60 {
				t.Fatalf("bad pane fixture [%g,%g]", top, bot)
			}
			for i := range tc.count {
				req.Markers = append(req.Markers, MarkerItem{Pane: scene.VolumePane, Axis: scene.DefaultAxis, Timestamp: store.Timestamp(n - 1), Above: tc.above, Glyph: gfx.MarkerSquare, Color: gfx.RGB(uint8(10+i*50), 150, 200), Text: "M"})
			}
			var pl Pipeline
			var tape gfx.Tape
			pl.Execute(&tape, ScopeMarkers, &req)
			sc := req.Scales[scene.AxisKey{Pane: scene.VolumePane, Axis: scene.DefaultAxis}]
			t.Logf("scale=[%g,%g] pane=[%g,%g] y0=%g LOD=%v; requested=%d recorded=%d rects=%+v", sc.Low, sc.High, top, bot, sc.Y(0, top, bot), req.Layout.Time.LODActive(), tc.count, len(tape.Rects), tape.Rects)
			if len(tape.Rects) != tc.count {
				t.Errorf("marker loss: %d/%d", len(tape.Rects), tc.count)
			}
			for i, r := range tape.Rects {
				if r.Y < top || r.Y+r.H > bot {
					t.Errorf("out of pane %+v", r)
				}
				for _, prev := range tape.Rects[:i] {
					if math.Abs(r.Y-prev.Y) < r.H {
						t.Fatalf("overlap %v vs %v", r, prev)
					}
				}
			}
			// The three distinct colors must each survive raster clipping at
			// physical scales 100%, 125%, 150%; Tape is in logical points.
			for _, dpi := range []float64{1, 1.25, 1.5} {
				img := raster.Rasterize(&tape, int(1280*dpi), int(1000*dpi), dpi, nil)
				for _, r := range tape.Rects {
					posX, posY := int((r.X+r.W/2)*dpi), int((r.Y+r.H/2)*dpi)
					if img.RGBAAt(posX, posY).A != 255 {
						t.Fatalf("dpi=%g marker clipped %v", dpi, r)
					}
				}
			}
		})
	}
}

// A narrow visible zero-volume pillar places both groups at the lower
// boundary. Interleaving opposite sides must never overpaint earlier glyphs.
func TestMarkersSharedBoundary(t *testing.T) {
	for _, lod := range []bool{false, true} {
		for _, reverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("lod=%v/reverse=%v", lod, reverse), func(t *testing.T) {
				n := 300
				if lod {
					n = 10000
				}
				store, eng, m, vp, _, _ := setupFixture(t, n, true, lod, true, 0)
				if err := m.SetAxisManualScale(scene.VolumePane, scene.DefaultAxis, &scene.Bounds{Low: 0, High: 1e10}); err != nil {
					t.Fatal(err)
				}
				var fs FrameState
				snap := fs.Commit(gfx.DirtyAll, CommitInput{Width: 1280, Height: 1000, Model: m, VP: vp, Primary: store, Compute: eng})
				req := FrameRequest{Layout: *snap.Layout, Scales: snap.Scales.Scales, Model: m, Primary: store, Compute: eng, Theme: DarkTheme(), Pixel: gfx.NewPixelAlign(1, 0)}
				for i := range 6 {
					req.Markers = append(req.Markers, MarkerItem{Pane: scene.VolumePane, Timestamp: store.Timestamp(n - 1), Above: (i%2 == 0) != reverse, Glyph: gfx.MarkerSquare, Color: gfx.RGB(uint8(i*30+5), 120, 200)})
				}
				var pl Pipeline
				var a, b gfx.Tape
				pl.Execute(&a, ScopeMarkers, &req)
				for i, r := range a.Rects {
					for _, prev := range a.Rects[:i] {
						if math.Abs(r.Y-prev.Y) < r.H {
							t.Fatalf("overlapping opposite-side glyphs: %v %v", r, prev)
						}
					}
				}
				if len(a.Rects) < 3 {
					t.Fatalf("discarded available edge positions: %d", len(a.Rects))
				}
				pl.Execute(&b, ScopeMarkers, &req)
				if len(a.Rects) != len(b.Rects) {
					t.Fatal("non-deterministic suppression")
				}
				for i, r := range a.Rects {
					if r != b.Rects[i] {
						t.Fatal("non-deterministic layout")
					}
				}
			})
		}
	}
}

func TestMarkersNarrowAxisLabelFallback(t *testing.T) {
	store, eng, m, vp, _, _ := setupFixture(t, 300, false, false, false, 0)
	var fs FrameState
	snap := fs.Commit(gfx.DirtyAll, CommitInput{Width: 1280, Height: 1000, Model: m, VP: vp, Primary: store, Compute: eng})
	req := FrameRequest{Layout: *snap.Layout, Scales: snap.Scales.Scales, Model: m, Primary: store, Compute: eng, Theme: DarkTheme(), Pixel: gfx.NewPixelAlign(1, 0)}
	// Make the axis itself only 12 logical points, allowing a glyph or
	// a readable pure-text marker, but not a glyph with attached text.
	for i := range req.Layout.Panes {
		p := &req.Layout.Panes[i]
		if p.ID == scene.VolumePane {
			p.Bottom = p.Top + 12
			p.Axes = append([]scene.AxisLayout(nil), p.Axes...)
			for j := range p.Axes {
				p.Axes[j].Top = p.Top
				p.Axes[j].Bottom = p.Bottom
			}
		}
	}
	for _, glyph := range []gfx.MarkerGlyph{gfx.MarkerSquare, gfx.MarkerText} {
		req.Markers = []MarkerItem{{Pane: scene.VolumePane, Timestamp: store.Timestamp(299), Glyph: glyph, Text: "M"}}
		var pl Pipeline
		var tape gfx.Tape
		pl.Execute(&tape, ScopeMarkers, &req)
		texts := 0
		for _, op := range tape.Ops {
			if op.Kind == gfx.OpDrawText {
				texts++
			}
		}
		if glyph == gfx.MarkerSquare && (len(tape.Rects) != 1 || texts != 0) {
			t.Fatalf("glyph priority violated: glyph=%d labels=%d", len(tape.Rects), texts)
		}
		if glyph == gfx.MarkerText && (len(tape.Rects) != 0 || texts != 1) {
			t.Fatalf("text-only priority violated: glyph=%d labels=%d", len(tape.Rects), texts)
		}
	}
}

func BenchmarkMarkerEdgeRecording(b *testing.B) {
	for _, lod := range []bool{false, true} {
		for _, count := range []int{0, 2000, 4096} {
			b.Run(fmt.Sprintf("LOD=%v/Markers=%d", lod, count), func(b *testing.B) {
				store, eng, m, vp, _, _ := setupFixture(b, 100000, true, lod, true, 0)
				var fs FrameState
				snap := fs.Commit(gfx.DirtyAll, CommitInput{Width: 1280, Height: 720, Model: m, VP: vp, Primary: store, Compute: eng})
				req := FrameRequest{Layout: *snap.Layout, Scales: snap.Scales.Scales, Model: m, Primary: store, Compute: eng, Theme: DarkTheme(), Pixel: gfx.NewPixelAlign(1, 0)}
				vis := req.Layout.Time.Visible()
				for i := range count {
					idx := vis.From + (i/4)%max(1, vis.To-vis.From)
					pane := scene.PricePane
					if i%4 >= 2 {
						pane = scene.VolumePane
					}
					req.Markers = append(req.Markers, MarkerItem{Pane: pane, Timestamp: store.Timestamp(idx), Above: i%2 == 0, Glyph: gfx.MarkerSquare, Text: "M", Color: gfx.RGB(uint8(i%4*50+10), 120, 200)})
				}
				var pl Pipeline
				var tape gfx.Tape
				pl.Execute(&tape, ScopeMarkers, &req)
				b.ReportAllocs()
				for b.Loop() {
					tape.Reset()
					pl.Execute(&tape, ScopeMarkers, &req)
				}
			})
		}
	}
}
