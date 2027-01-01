package klinechart

import (
	"errors"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"math"
	"testing"
)

func TestTimeNavigationAtomicAndStable(t *testing.T) {
	var c *Chart
	bars := makeTestBars(300)
	for i := range bars {
		bars[i].Timestamp = int64(i * 10)
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 400})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1100, 400))
	app.Settle()
	app.Post(func() {
		target := CursorTarget{PricePane, DefaultAxis, bars[150].Close}
		req := FocusRequest{Generation: c.Generation(), OpenTimeMS: 1500, SpanBars: 101, AnchorRatio: 0.5, Cursor: &target}
		res, err := c.FocusBar(req)
		if err != nil || res.Range != (Range{From: 100, To: 201}) || !res.PriceVisible || !res.Changed || !res.Exact {
			t.Fatalf("focus %+v %v", res, err)
		}
		before := c.baseRev.GetUntracked()
		res, err = c.FocusBar(req)
		if err != nil || res.Changed || c.baseRev.GetUntracked() != before {
			t.Fatal("not idempotent", res, err)
		}
		s, ok := c.Crosshair()
		if !ok || s.Source != CursorProgram || s.Value != target.Value {
			t.Fatal(s)
		}
		invalid := req
		invalid.AnchorRatio = math.NaN()
		if _, err = c.FocusBar(invalid); !errors.Is(err, ErrNavigation) {
			t.Fatal(err)
		}
		invalid = req
		invalid.Generation++
		if _, err = c.FocusBar(invalid); !errors.Is(err, ErrSeries) {
			t.Fatal(err)
		}
		invalid = req
		invalid.OpenTimeMS++
		if _, err = c.FocusBar(invalid); !errors.Is(err, ErrBarNotFound) {
			t.Fatal(err)
		}
		if s2, _ := c.Crosshair(); s2 != s || c.baseRev.GetUntracked() != before {
			t.Fatal("failed focus changed chart")
		}
		invalid.OpenTimeMS = 1505
		invalid.Match = MatchNearest
		if r, e := c.FocusBar(invalid); e != nil || r.OpenTimeMS != 1500 || r.Exact {
			t.Fatal(r, e)
		}
		invalid.OpenTimeMS = -1
		if _, e := c.FocusBar(invalid); !errors.Is(e, ErrRangeNotLoaded) {
			t.Fatal(e)
		}
		if err := c.SetAxisManualScale(PricePane, DefaultAxis, &Bounds{Low: 1, High: 2}); err != nil {
			t.Fatal(err)
		}
		if s2, ok := c.Crosshair(); !ok || s2.ValueValid || !c.cursor.TimeOnly {
			t.Fatal("horizontal for out-of-range price", s2)
		}
		if err := c.SetAxisManualScale(PricePane, DefaultAxis, nil); err != nil {
			t.Fatal(err)
		}
		if s2, ok := c.Crosshair(); !ok || !s2.ValueValid || s2.Value != target.Value {
			t.Fatal("price not recovered", s2)
		}
		r, e := c.SetVisibleTimeRange(c.Generation(), 0, 10)
		if e != nil || r.Matched != (Range{From: 0, To: 1}) {
			t.Fatal("half-open", r, e)
		}
		if _, e = c.SetVisibleTimeRange(c.Generation(), 10, 10); !errors.Is(e, ErrNavigation) {
			t.Fatal(e)
		}
		c.ClearCrosshair()
		c.ClearCrosshair()
		if _, ok := c.Crosshair(); ok {
			t.Fatal("clear")
		}
	})
	app.Settle()
}

func BenchmarkFocusBar100K(b *testing.B) {
	var c *Chart
	bars := makeTestBars(100000)
	app := nsgotest.Start(b, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 400})
		if err := c.SetData(bars); err != nil {
			b.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1100, 400))
	app.Settle()
	for _, repeat := range []bool{false, true} {
		name := "alternate"
		if repeat {
			name = "repeat"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			r := FocusRequest{Generation: c.Generation(), SpanBars: 101, AnchorRatio: .5}
			for i := 0; b.Loop(); i++ {
				j := i % 100
				if repeat {
					j = 0
				}
				r.OpenTimeMS = bars[1000+j*900].Timestamp
				if _, err := c.FocusBar(r); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
