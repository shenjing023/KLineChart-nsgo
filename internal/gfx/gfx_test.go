package gfx

import (
	"math"
	"testing"
)

func TestColorAndRectPrimitives(t *testing.T) {
	c := RGBA(0x12, 0x34, 0x56, 0x80)
	r, g, b, a := c.RGBA8()
	if r != 0x12 || g != 0x34 || b != 0x56 || a != 0x80 {
		t.Fatalf("RGBA8 = (%x,%x,%x,%x), want (12,34,56,80)", r, g, b, a)
	}
	if _, _, _, a2 := c.WithAlpha(0xff).RGBA8(); a2 != 0xff {
		t.Fatalf("WithAlpha = %x, want ff", a2)
	}
	if _, _, _, a3 := RGB(10, 20, 30).WithAlphaFrac(0.5).RGBA8(); a3 != 128 {
		t.Fatalf("WithAlphaFrac(0.5) alpha = %d, want 128", a3)
	}

	rect := Rect{X: 10, Y: 20, W: 30, H: 40}
	if !rect.Contains(Point{X: 10, Y: 20}) || rect.Contains(Point{X: 40, Y: 20}) {
		t.Fatalf("Contains boundary check failed for %+v", rect)
	}
	inter := rect.Intersect(Rect{X: 25, Y: 30, W: 50, H: 15})
	if inter != (Rect{X: 25, Y: 30, W: 15, H: 15}) {
		t.Fatalf("Intersect = %+v", inter)
	}
	if !rect.Intersect(Rect{X: 100, Y: 100, W: 10, H: 10}).Empty() {
		t.Fatal("disjoint intersect should be empty")
	}
	if !DirtyAll.Has(DirtyCursor) || (DirtyData | DirtyTail).Has(DirtyCursor) {
		t.Fatal("DirtyMask.Has check failed")
	}
}

func TestPixelAlignDPIAndDisabled(t *testing.T) {
	for _, ratio := range []float64{1.0, 1.25, 1.5, 2.0} {
		px := NewPixelAlign(ratio, 32.25)
		if math.Abs(px.Width()-1/ratio) > 1e-12 {
			t.Fatalf("ratio %v width = %v", ratio, px.Width())
		}
		sx := px.StrokeX(10.3)
		physX := (sx + px.OffsetX) * ratio
		if math.Abs(physX-math.Floor(physX)-0.5) > 1e-9 {
			t.Fatalf("ratio %v StrokeX not at pixel center: phys=%v", ratio, physX)
		}
		sy := px.StrokeY(17.7)
		physY := sy * ratio
		if math.Abs(physY-math.Floor(physY)-0.5) > 1e-9 {
			t.Fatalf("ratio %v StrokeY not at pixel center: phys=%v", ratio, physY)
		}
		_, w := px.SpanX(5.1, 0.01)
		if w < px.Width()-1e-12 {
			t.Fatalf("ratio %v SpanX min width = %v < %v", ratio, w, px.Width())
		}
		_, h := px.SpanY(12.2, 12.2)
		if h < px.Width()-1e-12 {
			t.Fatalf("ratio %v SpanY min height = %v < %v", ratio, h, px.Width())
		}
	}

	off := DisabledPixelAlign()
	if off.StrokeX(12.34) != 12.34 || off.StrokeY(56.78) != 56.78 {
		t.Fatal("DisabledPixelAlign should pass coordinates through")
	}
	if top, h := off.SpanY(30.5, 10.25); top != 10.25 || h != 20.25 {
		t.Fatalf("DisabledPixelAlign SpanY = (%v,%v)", top, h)
	}
	if px := NewPixelAlign(math.NaN(), math.Inf(1)); px.Ratio != 1 || px.OffsetX != 0 {
		t.Fatalf("invalid align inputs not sanitized: %+v", px)
	}
}
