package chartcore

import (
	"math"
	"math/rand/v2"
	"testing"
)

func TestFractionalAnchorAfterTwoPrependsAndLiveAppend(t *testing.T) {
	var v Viewport
	v.Reset(300)
	v.Resize(782)
	v.Pan(-70.375)
	p := v.Projection(v.Width())
	i, ok := p.Pick(317.125)
	if !ok {
		t.Fatal("fixture lacks center anchor")
	}
	x := p.Center(i)
	for _, n := range []int{15, 30} {
		v.Prepend(n)
		i += n
		q := v.Projection(v.Width())
		got, ok := q.Pick(x)
		if !ok || got != i || math.Abs(q.Center(i)-x) > 1e-9 {
			t.Fatalf("prepend anchor = index %d (want %d), x %g (want %g)", got, i, q.Center(i), x)
		}
	}
	v.Append()
	if q := v.Projection(v.Width()); v.Following() || math.Abs(q.Center(i)-x) > 1e-9 {
		t.Fatal("live append moved historical viewport")
	}
	v.Latest()
	v.Append()
	if r := v.Projection(v.Width()).Visible(); !v.Following() || r.To != 347 {
		t.Fatalf("did not follow tail: %+v", r)
	}
}

func TestResizeClampingDoesNotSilentlyEnableFollow(t *testing.T) {
	var v Viewport
	v.Reset(100)
	v.Resize(400)
	v.Pan(-30)
	v.Resize(1100)
	if v.Following() {
		t.Fatal("resize should not implicitly follow")
	}
	v.Resize(400)
	v.Pan(-10)
	v.Append()
	if v.Following() {
		t.Fatal("historical state was lost")
	}
}

func TestZoomUsesPointerAnchorAndProjectionRoundTrips(t *testing.T) {
	random := rand.New(rand.NewPCG(29, 81))
	for trial := 0; trial < 500; trial++ {
		width := 300 + random.Float64()*1000
		pos := random.Float64() * width
		var v Viewport
		v.Reset(2000)
		v.Resize(width)
		v.Pan(-300)
		old := v.Projection(width)
		u := old.U(pos)
		v.Zoom(11+random.Float64()*19, pos)
		z := v.Projection(width)
		if math.Abs(z.X(u)-pos) > 1e-9 {
			t.Fatalf("zoom moved the pointer: %g != %g", z.X(u), pos)
		}
		for i := z.Visible().From; i < z.Visible().To; i++ {
			x := z.Center(i)
			if x < 0 || x >= width {
				continue
			} // A partially clipped edge has no visible center.
			if got, ok := z.Pick(x); !ok || got != i {
				t.Fatalf("pick(%g) = %v,%v want %d", x, got, ok, i)
			}
		}
	}
}

func TestEmptyAndShortHistory(t *testing.T) {
	var v Viewport
	v.Reset(0)
	v.Resize(500)
	empty := v.Projection(500)
	if empty.Visible() != (Range{}) {
		t.Fatal("empty range")
	}
	if _, ok := empty.Pick(450); ok {
		t.Fatal("pick in empty series")
	}
	v.Prepend(2)
	p := v.Projection(500)
	if p.Visible() != (Range{0, 2}) || p.Center(1) != 495 {
		t.Fatalf("short history: %+v %g", p.Visible(), p.Center(1))
	}
	if _, ok := p.Pick(23); ok {
		t.Fatal("left padding is not a candle")
	}
	if _, ok := p.Pick(500); ok {
		t.Fatal("right axis is not a candle")
	}
	if i, ok := p.Pick(499.25); !ok || i != 1 {
		t.Fatalf("last candle boundary: %v %v", i, ok)
	}
}

func TestScaleFlatNegativeAndZeroVolume(t *testing.T) {
	var s Store
	if err := s.Replace([]Bar{{Timestamp: 1, Open: -5, High: -5, Low: -5, Close: -5}}); err != nil {
		t.Fatal(err)
	}
	p, volume := ScaleFor(&s, Range{0, 1}, 0)
	if p.Low != -6 || p.High != -4 || volume != 0 {
		t.Fatalf("flat scale %+v volume %g", p, volume)
	}
	for _, v := range []float64{-6, -5.2, -5, -4.9, -4} {
		if got := p.ValueAt(p.Y(v, 45, 315), 45, 315); math.Abs(got-v) > 1e-9 {
			t.Fatalf("price round trip %g = %g", v, got)
		}
	}
	if err := s.Replace([]Bar{
		{Timestamp: 1, Open: 10, High: 100, Low: 10, Close: 10},
		{Timestamp: 2, Open: 10, High: 10.5, Low: 9.5, Close: 10, Volume: 15},
	}); err != nil {
		t.Fatal(err)
	}
	p, volume = ScaleFor(&s, Range{1, 2}, 2)
	if p.Low != 9.42 || p.High != 10.58 || volume != 15 {
		t.Fatalf("screen-off data affected scale: %+v, volume %g", p, volume)
	}
}
