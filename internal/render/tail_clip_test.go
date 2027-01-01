package render

import (
	"bytes"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
)

func TestTailClipElisionConservativeBounds(t *testing.T) {
	r := gfx.Rect{X: 10, Y: 20, W: 30, H: 40}
	ink := gfx.RGB(20, 30, 40)
	for _, tc := range []struct {
		name  string
		paint func(*NSGoPainter)
		clips int
	}{
		{
			name: "interior primitive batches",
			paint: func(p *NSGoPainter) {
				p.FillRects(ink, []gfx.Rect{{X: 19, Y: 29, W: 4, H: 8}})
				p.StrokePolyline(ink, 1.3, nil, gfx.JoinMiter, []gfx.Point{{X: 19, Y: 30}, {X: 27, Y: 42}})
				p.FillPolygon(ink, []gfx.Point{{X: 18, Y: 30}, {X: 24, Y: 30}, {X: 21, Y: 38}})
			},
		},
		{
			name: "outside manual scale",
			paint: func(p *NSGoPainter) {
				p.FillRects(ink, []gfx.Rect{{X: 19, Y: 10, W: 4, H: 30}})
			},
			clips: 1,
		},
		{
			name: "subpixel edge guard",
			paint: func(p *NSGoPainter) {
				p.FillRects(ink, []gfx.Rect{{X: 10.2, Y: 30, W: 4, H: 8}})
			},
			clips: 1,
		},
		{
			name: "stroke reaches outside",
			paint: func(p *NSGoPainter) {
				p.StrokeSegments(ink, 5, nil, []gfx.Segment{{X1: 11, Y1: 30, X2: 20, Y2: 40}})
			},
			clips: 1,
		},
		{
			name: "unknown miter protrusion",
			paint: func(p *NSGoPainter) {
				p.StrokePolyline(ink, 1, nil, gfx.JoinMiter, []gfx.Point{{X: 19, Y: 30}, {X: 27, Y: 42}, {X: 25, Y: 32}})
			},
			clips: 1,
		},
		{
			name: "nested transform",
			paint: func(p *NSGoPainter) {
				p.Translate(2, 0)
				p.FillRects(ink, []gfx.Rect{{X: 19, Y: 29, W: 4, H: 8}})
			},
			clips: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := core.NewDrawing(nil)
			p := NewNSGoPainter(d)
			p.Save()
			p.deferTailClip(r, 1.0/1.5)
			tc.paint(p)
			p.Restore()
			n := 0
			for _, op := range d.Ops {
				if op.Kind == core.DrawClip {
					n++
				}
			}
			if n != tc.clips {
				t.Fatalf("clips=%d, want %d", n, tc.clips)
			}
		})
	}
}

func TestDeferredTailClipCoversWholePane(t *testing.T) {
	d := core.NewDrawing(nil)
	p := NewNSGoPainter(d)
	ink := gfx.RGB(20, 30, 40)
	p.Save()
	p.deferTailClip(gfx.Rect{W: 20, H: 40}, 1)
	p.FillRects(ink, []gfx.Rect{{X: 5, Y: 5, W: 3, H: 6}})
	p.FillRects(ink, []gfx.Rect{{X: 5, Y: 5, W: 3, H: 50}})
	p.FillRects(ink, []gfx.Rect{{X: 5, Y: 6, W: 3, H: 12}})
	p.Restore()
	// The next pane must not inherit the former pane's clip.
	p.Save()
	p.deferTailClip(gfx.Rect{W: 20, H: 40}, 1)
	p.FillRects(ink, []gfx.Rect{{X: 5, Y: 5, W: 3, H: 6}})
	p.Restore()

	var sequence []core.DrawKind
	for _, op := range d.Ops {
		if op.Kind == core.DrawSave || op.Kind == core.DrawRestore || op.Kind == core.DrawClip || op.Kind == core.DrawFill {
			sequence = append(sequence, op.Kind)
		}
	}
	want := []core.DrawKind{
		core.DrawSave, core.DrawClip, core.DrawFill, core.DrawFill, core.DrawFill, core.DrawRestore,
		core.DrawSave, core.DrawFill, core.DrawRestore,
	}
	if !slices.Equal(sequence, want) {
		t.Fatalf("draw sequence %v, want %v", sequence, want)
	}
}

func TestDeferredTailClipPixels(t *testing.T) {
	if nsgotest.PlatformTextEngine() == nil {
		t.Skip("native windowless canvas player unavailable")
	}
	for _, scale := range []float64{1, 1.25, 1.5, 1.75, 2} {
		for _, tc := range []struct {
			name   string
			y      float64
			nested bool
		}{
			{name: "inside"},
			{name: "crossing with overlap", y: 30},
			{name: "crossing without overlap", y: 33},
			{name: "nested transform", y: 30, nested: true},
		} {
			record := func(lazy bool) *core.Drawing {
				d := core.NewDrawing(nil)
				p := NewNSGoPainter(d)
				r := gfx.Rect{X: 4, Y: 6, W: 26, H: 36}
				p.Save()
				if lazy {
					p.deferTailClip(r, 1/scale)
				} else {
					p.ClipRect(r)
				}
				p.FillRects(gfx.RGBA(40, 190, 160, 173), []gfx.Rect{{X: 8, Y: 10, W: 5, H: 22}})
				p.StrokePolyline(gfx.RGB(130, 185, 250), 1.3, nil, gfx.JoinMiter, []gfx.Point{{X: 10, Y: 15}, {X: 21, Y: 20}})
				if tc.nested {
					p.Save()
					p.Translate(1, 0)
				}
				if tc.y != 0 {
					p.FillRects(gfx.RGBA(210, 90, 80, 173), []gfx.Rect{{X: 9, Y: tc.y, W: 7, H: 18}})
				}
				if tc.nested {
					p.Restore()
				}
				p.Restore()
				return d
			}
			size := core.Size{Width: 40, Height: 50}
			a, err := nsgotest.Render(record(false), size, scale)
			if err != nil {
				t.Fatal(err)
			}
			b, err := nsgotest.Render(record(true), size, scale)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(a.Pix, b.Pix) {
				t.Errorf("native playback changed pixels at scale %g (%s)", scale, tc.name)
			}
		}
	}
}
