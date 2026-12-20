package klinechart

import (
	"errors"
	"math"
	"testing"
)

func bars(n int) []Bar {
	out := make([]Bar, n)
	for i := range out {
		p := float64(i + 1)
		out[i] = Bar{int64(i) * 60_000, p - 0.5, p + 0.5, p - 1, p, p * 100}
	}
	return out
}

func TestHistoryReplacementIsAtomic(t *testing.T) {
	var s store
	data := bars(20)
	if err := s.replace(data); err != nil {
		t.Fatal(err)
	}
	data[0].Close = 1000
	if s.bars[0].Close != 1 {
		t.Fatal("store aliases caller's history")
	}
	order := bars(5)
	order[3].Timestamp = order[2].Timestamp
	if err := s.replace(order); !errors.Is(err, ErrBarOrder) {
		t.Fatalf("order error = %v", err)
	}
	invalid := bars(2)
	invalid[1].High = math.Inf(1)
	if err := s.replace(invalid); !errors.Is(err, ErrInvalidBar) {
		t.Fatalf("validation error = %v", err)
	}
	if len(s.bars) != 20 || s.bars[19].Close != 20 {
		t.Fatal("invalid replacement changed existing history")
	}
	if !math.IsNaN(s.averages[3][0]) || s.averages[4][0] != 3 || s.averages[19][2] != 10.5 {
		t.Fatalf("invalid average values: %+v", s.averages)
	}
}

func TestUpdateLastOrAppend(t *testing.T) {
	data := bars(21)
	var s store
	if err := s.replace(data[:20]); err != nil {
		t.Fatal(err)
	}
	last := data[19]
	last.Close = 20.5
	if appended, err := s.update(last); appended || err != nil {
		t.Fatalf("replace last: appended=%v err=%v", appended, err)
	}
	if s.bars[19].Close != 20.5 || s.averages[19][0] != 18.1 {
		t.Fatalf("last record / MA not refreshed: %+v %v", s.bars[19], s.averages[19][0])
	}
	if appended, err := s.update(data[20]); !appended || err != nil {
		t.Fatalf("append: appended=%v err=%v", appended, err)
	}
	if appended, err := s.update(data[15]); appended || !errors.Is(err, ErrBarOrder) {
		t.Fatalf("older bar: appended=%v err=%v", appended, err)
	}
}

func TestViewportAnchorAndBounds(t *testing.T) {
	var v viewport
	v.reset(200)
	v.pan(-40, 200)
	if r := v.visible(200); r != (Range{80, 160}) {
		t.Fatal(r)
	}
	v.zoom(40, .25, 200)
	if r := v.visible(200); r != (Range{90, 130}) {
		t.Fatal(r)
	}
	v.pan(-math.MaxInt, 200)
	if r := v.visible(200); r != (Range{0, 40}) {
		t.Fatal(r)
	}
	v.pan(math.MaxInt, 200)
	if r := v.visible(200); r != (Range{160, 200}) {
		t.Fatal(r)
	}
	v.zoom(0, 1, 200)
	if r := v.visible(200); r != (Range{192, 200}) {
		t.Fatal(r)
	}
}

func TestFlatScaleAndPick(t *testing.T) {
	var s store
	if err := s.replace([]Bar{{0, 5, 5, 5, 5, 0}}); err != nil {
		t.Fatal(err)
	}
	g := layout(540, 300, Range{0, 1})
	p, v := scaleFor(&s, g.r)
	if p.lo >= 5 || p.hi <= 5 || v != 1 || !finite(float64(p.y(5, g))) {
		t.Fatalf("flat range: %v %v", p, v)
	}
	if picked, ok := g.pick(g.x(0)); !ok || picked != 0 {
		t.Fatalf("pick: %d %v", picked, ok)
	}
	if _, ok := g.pick(g.plotW); ok {
		t.Fatal("y axis is not a candle")
	}
}
