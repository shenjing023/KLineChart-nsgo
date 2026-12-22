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

func TestRightOffsetEffectiveGapKeepsLatestAtRightZoom(t *testing.T) {
	var v Viewport
	v.Resize(100)
	v.Reset(100)
	v.SetRightOffset(10)
	v.Zoom(20, 100)
	if got := v.Projection(100).Visible(); got != (Range{99, 100}) || !v.Following() {
		t.Fatalf("narrow zoom lost its real bar or follow mode: %+v", got)
	}
	v.Zoom(10, 100) // the gap changes from four slots to nine
	p := v.Projection(100)
	if !v.Following() || p.Visible() != (Range{99, 100}) || p.Center(99) != 5 {
		t.Fatalf("right-edge zoom dropped follow or shifted past the last candle: %+v", p)
	}
	if _, ok := p.Pick(15); ok {
		t.Fatal("blank future slot is pickable")
	}
	v.Append()
	if p := v.Projection(100); p.Visible() != (Range{100, 101}) || p.Center(100) != 5 {
		t.Fatalf("append after right zoom failed to follow: %+v", p)
	}
}

func TestRightOffsetHistoryAnchorAndReset(t *testing.T) {
	var v Viewport
	v.Resize(300)
	v.Reset(500)
	v.SetRightOffset(8)
	v.Pan(-200)
	old := v.Projection(300)
	i, ok := old.Pick(150)
	if !ok {
		t.Fatal("fixture has no anchor")
	}
	x := old.Center(i)
	v.Zoom(12, x)
	v.Prepend(40)
	v.Append()
	if got := v.Projection(300).Center(i + 40); math.Abs(got-x) > 1e-9 || v.Following() {
		t.Fatalf("historical anchor drifted: want %g got %g, following %v", x, got, v.Following())
	}
	v.Resize(60)
	if v.Following() {
		t.Fatal("resize made history follow")
	}
	v.Reset(0)
	if v.RightOffset() != 8 || v.Projection(60).Visible() != (Range{}) {
		t.Fatal("empty chart lost retained configuration or invented bars")
	}
	v.Reset(1)
	p := v.Projection(60)
	if p.Visible() != (Range{0, 1}) {
		t.Fatal("narrow chart hid the only bar")
	}
	if v.SetRightOffset(math.NaN()) || v.SetRightOffset(math.Inf(1)) || v.RightOffset() != 8 {
		t.Fatal("accepted a non-finite offset")
	}
	if !v.SetRightOffset(-1) || v.RightOffset() != 0 ||
		!v.SetRightOffset(1000) || v.RightOffset() != 200 {
		t.Fatal("invalid offset clamp")
	}
}

func TestWheelZoomInsideTrailingWhitespaceCannotLoseFollow(t *testing.T) {
	var v Viewport
	v.Resize(1000)
	v.Reset(300)
	v.SetRightOffset(8)
	if _, ok := v.Projection(1000).Pick(980); ok {
		t.Fatal("fixture must be in the gap")
	}
	v.Zoom(15, 980)
	if !v.Following() {
		t.Fatal("wheel zoom inside blank space lost live following")
	}
	v.Pan(-100)
	v.Zoom(20, 980)
	if v.Following() {
		t.Fatal("historical wheel zoom unexpectedly re-entered live following")
	}
}
