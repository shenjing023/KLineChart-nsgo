package gfx

import (
	"reflect"
	"testing"
)

func TestTapeRecordIsolatesCallerSlicesAndReplays(t *testing.T) {
	var src Tape
	rects := []Rect{{X: 1, Y: 2, W: 10, H: 20}}
	segs := []Segment{{X1: 0, Y1: 0, X2: 5, Y2: 5}}
	pts := []Point{{X: 0, Y: 0}, {X: 5, Y: 10}, {X: 10, Y: 0}}
	dash := []float64{4, 3}

	src.Save()
	src.Translate(12, 8)
	src.ClipRect(Rect{X: 0, Y: 0, W: 100, H: 80})
	src.FillRects(RGB(0x11, 0x22, 0x33), rects)
	src.StrokeSegments(RGB(0x44, 0x55, 0x66), 1.5, dash, segs)
	src.StrokePolyline(RGB(0x77, 0x88, 0x99), 2, dash, JoinRound, pts)
	src.FillPolygon(RGBA(0xaa, 0xbb, 0xcc, 0x80), pts)
	src.RoundRectPanel(Rect{X: 4, Y: 4, W: 30, H: 18}, 4, RGB(0x10, 0x17, 0x22), RGB(0x28, 0x33, 0x45), 1)
	src.DrawText("123.45", Point{X: 20, Y: 12}, FontSpec{Size: 11, Weight: WeightMedium}, RGB(0xe8, 0xef, 0xfc), AlignRight, BaselineMiddle)
	src.Restore()

	// No-op transparent / empty calls must be skipped.
	src.FillRects(RGBA(0xff, 0, 0, 0), rects)
	src.StrokePolyline(RGB(0xff, 0, 0), 1, nil, JoinMiter, pts[:1])
	src.DrawText("", Point{}, FontSpec{Size: 11}, RGB(0xff, 0xff, 0xff), AlignLeft, BaselineTop)

	// Mutate caller slices to verify Tape copied all geometry defensively.
	rects[0] = Rect{}
	segs[0] = Segment{}
	pts[1] = Point{}
	dash[0] = 99

	if src.Len() != 10 {
		t.Fatalf("Tape.Len() = %d, want 10", src.Len())
	}

	var dst Tape
	src.Replay(&dst)
	if !reflect.DeepEqual(src, dst) {
		t.Fatalf("replayed tape differs from source:\nsrc=%+v\ndst=%+v", src, dst)
	}
	if dst.Rects[0].W != 10 || dst.Dashes[0] != 4 || dst.Pts[1].Y != 10 {
		t.Fatalf("caller mutation leaked into recorded tape: rects=%+v dashes=%+v pts=%+v", dst.Rects, dst.Dashes, dst.Pts)
	}

	dst.Reset()
	if dst.Len() != 0 || len(dst.Rects) != 0 || len(dst.Texts) != 0 {
		t.Fatalf("Reset did not clear tape: %+v", dst)
	}
}
