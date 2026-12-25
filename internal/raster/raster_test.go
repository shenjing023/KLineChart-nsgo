package raster

import (
	"bytes"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
	"image"
	"image/draw"
	"math"
	"math/rand/v2"
	"sync"
	"testing"

	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/vector"
)

func TestResolveParamsValidation(t *testing.T) {
	w, h, r, err := ResolveParams(0, 0, 0, 0, 0)
	if err != nil || w != DefaultW || h != DefaultH || r != 1.0 {
		t.Fatalf("defaults = (%d,%d,%v,%v)", w, h, r, err)
	}
	w, h, r, err = ResolveParams(50, 60, 0, 0, 0.5)
	if err != nil || w != MinWidth || h != MinHeight || r != 1.0 {
		t.Fatalf("clamped = (%d,%d,%v,%v)", w, h, r, err)
	}
	for _, tc := range []struct {
		w, h int
		r    float64
	}{
		{MaxDim + 1, 720, 1},
		{1280, MaxDim + 1, 1},
		{1280, 720, -1},
		{1280, 720, 3.5},
		{1280, 720, math.NaN()},
		{4096, 4096, 1.0}, // 16,777,216 > 16,000,000
		{3000, 3000, 2.0}, // 36,000,000 > 16,000,000
	} {
		if _, _, _, err := ResolveParams(tc.w, tc.h, 0, 0, tc.r); err != ErrInvalidExport {
			t.Errorf("ResolveParams(%d,%d,%v) err=%v, want ErrInvalidExport", tc.w, tc.h, tc.r, err)
		}
	}
}

func TestRasterizePrimitivesAndJoins(t *testing.T) {
	fonts := NewFontEngine(gomono.TTF)
	var tape gfx.Tape
	tape.FillRects(gfx.RGB(0x10, 0x17, 0x22), []gfx.Rect{{X: 0, Y: 0, W: 200, H: 140}})
	tape.FillRects(gfx.RGB(0xf4, 0x75, 0x78), []gfx.Rect{{X: 10, Y: 10, W: 40, H: 30}})
	tape.RoundRectPanel(gfx.Rect{X: 60, Y: 10, W: 50, H: 30}, 6, gfx.RGBA(0x27, 0x36, 0x4b, 0xe0), gfx.RGB(0x73, 0xb7, 0xfa), 1.5)

	// Sharp L-bends comparing miter, round, and bevel joins.
	tape.StrokePolyline(gfx.RGB(0xff, 0xff, 0xff), 6, nil, gfx.JoinMiter, []gfx.Point{{X: 20, Y: 90}, {X: 50, Y: 60}, {X: 80, Y: 90}})
	tape.StrokePolyline(gfx.RGB(0x38, 0xbc, 0x95), 6, nil, gfx.JoinRound, []gfx.Point{{X: 90, Y: 90}, {X: 120, Y: 60}, {X: 150, Y: 90}})
	tape.StrokePolyline(gfx.RGB(0xf4, 0xbb, 0x67), 6, []float64{4, 2}, gfx.JoinBevel, []gfx.Point{{X: 20, Y: 120}, {X: 180, Y: 120}})
	tape.DrawText("123.45", gfx.Point{X: 100, Y: 25}, gfx.FontSpec{Size: 12}, gfx.RGB(0xe8, 0xef, 0xfc), gfx.AlignCenter, gfx.BaselineMiddle)

	img := Rasterize(&tape, 200, 140, 1.5, fonts)
	if img.Bounds() != image.Rect(0, 0, 300, 210) {
		t.Fatalf("bounds = %v, want 300x210", img.Bounds())
	}
	// Check background pixel and opaque red rect interior.
	bg := img.RGBAAt(2, 2)
	if bg.R != 0x10 || bg.G != 0x17 || bg.B != 0x22 || bg.A != 0xff {
		t.Fatalf("bg pixel = %+v", bg)
	}
	red := img.RGBAAt(30, 30)
	if red.R != 0xf4 || red.G != 0x75 || red.B != 0x78 || red.A != 0xff {
		t.Fatalf("rect pixel = %+v", red)
	}
	// Miter apex at (50*1.5=75, 60*1.5=90) and slightly above must be painted white.
	apex := img.RGBAAt(75, 86)
	if apex.R < 200 || apex.G < 200 || apex.B < 200 {
		t.Fatalf("miter join apex not filled: %+v", apex)
	}
}

func TestRasterizeConcurrentReplay(t *testing.T) {
	fonts := NewFontEngine(gomono.TTF)
	var tape gfx.Tape
	tape.FillRects(gfx.RGB(0x10, 0x17, 0x22), []gfx.Rect{{X: 0, Y: 0, W: 160, H: 140}})
	tape.DrawText("CONCURRENT", gfx.Point{X: 80, Y: 70}, gfx.FontSpec{Size: 12}, gfx.RGB(0xe8, 0xef, 0xfc), gfx.AlignCenter, gfx.BaselineMiddle)

	ref := Rasterize(&tape, 160, 140, 1.0, fonts)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got := Rasterize(&tape, 160, 140, 1.0, fonts)
			if string(got.Pix) != string(ref.Pix) {
				t.Errorf("concurrent raster output diverged from reference")
			}
		}()
	}
	wg.Wait()
}

func TestRasterizeClippedNegativeXTextAndExtremeDash(t *testing.T) {
	fonts := NewFontEngine(gomono.TTF)
	var tape gfx.Tape
	tape.FillRects(gfx.RGB(0x10, 0x17, 0x22), []gfx.Rect{{X: 0, Y: 0, W: 160, H: 140}})
	// Negative X text must clip cleanly without panicking and still paint visible suffix.
	tape.DrawText("LONG_CLIPPED_LABEL", gfx.Point{X: -40, Y: 40}, gfx.FontSpec{Size: 12}, gfx.RGB(0xff, 0xff, 0xff), gfx.AlignLeft, gfx.BaselineMiddle)
	// Extreme off-screen dashed segment must clip in O(1) without stalling.
	tape.StrokeSegments(gfx.RGB(0xf4, 0x75, 0x78), 1.5, []float64{4, 3}, []gfx.Segment{
		{X1: 20, Y1: 70, X2: 140, Y2: -2e13},
	})
	img := Rasterize(&tape, 160, 140, 1.0, fonts)
	if img.Bounds() != image.Rect(0, 0, 160, 140) {
		t.Fatalf("unexpected bounds: %v", img.Bounds())
	}
}

func TestTranslucentStrokeSingleCompositeAndRoundedBackground(t *testing.T) {
	var tape gfx.Tape
	tape.StrokePolyline(gfx.RGBA(255, 0, 0, 128), 4, nil, gfx.JoinMiter, []gfx.Point{{X: 10, Y: 30}, {X: 30, Y: 30}, {X: 30, Y: 50}})
	img := Rasterize(&tape, 100, 100, 1, nil)
	if a := img.RGBAAt(29, 31).A; a != 128 {
		t.Fatalf("inner corner alpha=%d, want 128", a)
	}
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] > 128 {
			t.Fatalf("stroke re-composited alpha %d", img.Pix[i])
		}
	}
	tape.Reset()
	tape.FillRects(gfx.RGB(1, 2, 3), []gfx.Rect{{W: 801, H: 401}})
	img = Rasterize(&tape, 801, 401, 1.5, nil)
	if img.Bounds() != image.Rect(0, 0, 1202, 602) || !img.Opaque() {
		t.Fatalf("rounded physical canvas not opaque: %v", img.Bounds())
	}
	tape.Reset()
	tape.FillRects(gfx.RGBA(200, 40, 30, 100), []gfx.Rect{{W: 801, H: 401}})
	img = Rasterize(&tape, 801, 401, 1.5, nil)
	if a := img.RGBAAt(1201, 601).A; a != 100 {
		t.Fatalf("rounded translucent edge alpha %d", a)
	}
}

func TestCachedASCIIIntegerGlyphMatchesFace(t *testing.T) {
	e := NewFontEngine(gomono.TTF)
	fs := e.acquireFaceSet()
	defer e.releaseFaceSet(fs)
	f, _ := e.faceFrom(fs, 12)
	c, ok := f.(*asciiFace)
	if !ok {
		t.Fatal("expected cached ASCII face")
	}
	for _, text := range []string{"123.45 OHLCV", "A股 100%", "12:34  +2.5%", "i j W"} {
		a, b := image.NewAlpha(image.Rect(0, 0, 200, 50)), image.NewAlpha(image.Rect(0, 0, 200, 50))
		da := font.Drawer{Dst: a, Src: image.Opaque, Face: c.Face, Dot: fixed.P(4, 20)}
		da.DrawString(text)
		db := font.Drawer{Dst: b, Src: image.Opaque, Face: c, Dot: fixed.P(4, 20)}
		db.DrawString(text)
		if !bytes.Equal(a.Pix, b.Pix) {
			t.Fatalf("cached face changed pixels for %q", text)
		}
	}
}

func TestFixedPolygonMaskSrcEqualsZeroOver(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 29))
	var reused image.Alpha
	for _, extent := range [][2]int{{3, 3}, {15, 17}, {84, 31}, {127, 64}, {512, 39}, {511, 512}} {
		w, h := extent[0], extent[1]
		for range 16 {
			pts := make([]gfx.Point, 4)
			for i := range pts {
				pts[i] = gfx.Point{X: rng.Float64()*float64(w+2) - 1, Y: rng.Float64()*float64(h+2) - 1}
			}
			build := func() *vector.Rasterizer {
				r := vector.NewRasterizer(w, h)
				r.MoveTo(float32(pts[0].X), float32(pts[0].Y))
				for _, p := range pts[1:] {
					r.LineTo(float32(p.X), float32(p.Y))
				}
				r.ClosePath()
				return r
			}
			a := image.NewAlpha(image.Rect(0, 0, w, h))
			build().Draw(a, a.Bounds(), image.Opaque, image.Point{})
			b := resizeAlpha(&reused, w, h, false)
			for i := range b.Pix {
				b.Pix[i] = byte(i%251 + 1)
			}
			r := build()
			r.DrawOp = draw.Src
			r.Draw(b, b.Bounds(), image.Opaque, image.Point{})
			if !bytes.Equal(a.Pix, b.Pix) {
				t.Fatalf("Src != zero Over at %dx%d", w, h)
			}
		}
	}
}

func TestOptimizedRectangleCoverageMatchesScalar(t *testing.T) {
	rng := rand.New(rand.NewPCG(4, 77))
	for range 300 {
		a, b := image.NewRGBA(image.Rect(0, 0, 35, 23)), image.NewRGBA(image.Rect(0, 0, 35, 23))
		for i := 0; i < len(a.Pix); i += 4 {
			alpha := byte(rng.IntN(256))
			a.Pix[i], a.Pix[i+1], a.Pix[i+2], a.Pix[i+3] = byte(int(alpha)/3), byte(int(alpha)/2), alpha, alpha
		}
		copy(b.Pix, a.Pix)
		x0, x1 := rng.Float64()*40-3, rng.Float64()*40-3
		y0, y1 := rng.Float64()*27-2, rng.Float64()*27-2
		if x0 > x1 {
			x0, x1 = x1, x0
		}
		if y0 > y1 {
			y0, y1 = y1, y0
		}
		col := rgba8{r: byte(rng.IntN(256)), g: byte(rng.IntN(256)), b: byte(rng.IntN(256)), a: byte(rng.IntN(256))}
		clip := image.Rect(2, 1, 34, 22)
		s := session{dst: a, cur: state{clip: clip}}
		s.fillRectPhysical(x0, y0, x1, y1, col)
		for y := clip.Min.Y; y < clip.Max.Y; y++ {
			for x := clip.Min.X; x < clip.Max.X; x++ {
				cx := min(float64(x+1), x1) - max(float64(x), x0)
				cy := min(float64(y+1), y1) - max(float64(y), y0)
				if cx > 0 && cy > 0 {
					blendPixelSlice(b.Pix[b.PixOffset(x, y):], col, uint8(math.Round(cx*cy*255)))
				}
			}
		}
		if !bytes.Equal(a.Pix, b.Pix) {
			t.Fatalf("rectangle coverage changed: %g,%g,%g,%g color=%+v", x0, y0, x1, y1, col)
		}
	}
}
func TestPooledRasterNoStalePixelsOrOwnershipLeak(t *testing.T) {
	var a, b gfx.Tape
	const w, h = 801, 401
	a.FillRects(gfx.RGB(10, 20, 30), []gfx.Rect{{W: w, H: h}})
	a.StrokePolyline(gfx.RGBA(100, 200, 40, 128), 2.7, nil, gfx.JoinMiter, []gfx.Point{{X: 20, Y: 100}, {X: 700, Y: 380}, {X: 5, Y: 30}})
	b.FillRects(gfx.RGBA(240, 200, 10, 115), []gfx.Rect{{W: w, H: h}})
	b.FillRects(gfx.RGBA(80, 30, 10, 50), []gfx.Rect{{X: 12.1, Y: 13.5, W: 11.5, H: 3.7}})
	refA, refB := Rasterize(&a, w, h, 1.5, nil), Rasterize(&b, w, h, 1.5, nil)
	orig := append([]byte(nil), refA.Pix...)
	for i := 0; i < 8; i++ {
		tape, ref := &a, refA
		if i%2 == 1 {
			tape, ref = &b, refB
		}
		if err := WithRasterized(tape, w, h, 1.5, nil, func(img *image.RGBA) error {
			if !bytes.Equal(img.Pix, ref.Pix) {
				t.Fatal("pooled image contained stale pixels")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(orig, refA.Pix) {
		t.Fatal("independent image mutated")
	}
}
