package klinechart

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/interact"
	"testing"
)

func TestBarClickSnapshotAndDispatch(t *testing.T) {
	var c *Chart
	bars := makeTestBars(300)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{Height: 400})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(904, 400))
	app.Settle()
	app.Post(func() {
		if b, ok := c.BarAtTime(bars[200].Timestamp); !ok || b != bars[200] {
			t.Fatal("exact lookup")
		}
		if _, ok := c.BarAt(-1); ok {
			t.Fatal("negative index")
		}
		var calls []int
		var cancel func()
		off := c.OnBarClick(func(e BarClick) {
			s, ok := c.Crosshair()
			if !ok || s != e || s.Bar != bars[s.Index] || !s.ValueValid || s.Source != CursorPointer {
				t.Fatalf("click: %+v current %+v", e, s)
			}
			calls = append(calls, 1)
			cancel()
			c.OnBarClick(func(BarClick) { calls = append(calls, 3) })
		})
		cancel = c.OnBarClick(func(BarClick) { t.Fatal("canceled listener ran") })
		p := gfx.Point{X: 110, Y: 110}
		press := func(p gfx.Point) {
			c.applyInteractResult(c.interact.OnMouseDown(c.interactContext(true), p, interact.Modifiers{}))
		}
		up := func(p gfx.Point) {
			c.applyInteractResult(c.interact.OnMouseUp(c.interactContext(true), p, interact.Modifiers{}))
		}
		press(p)
		up(p)
		if len(calls) != 1 || calls[0] != 1 {
			t.Fatal(calls)
		}
		off()
		off()
		press(p)
		up(p)
		if len(calls) != 2 || calls[1] != 3 {
			t.Fatal(calls)
		}
		press(p)
		up(gfx.Point{X: 125, Y: 110})
		if len(calls) != 2 {
			t.Fatal("cross-bar click")
		}
		press(p)
		c.applyInteractResult(c.interact.OnMouseMove(c.interactContext(true), gfx.Point{X: 135, Y: 110}, true, interact.Modifiers{}))
		up(p)
		if len(calls) != 2 {
			t.Fatal("drag emitted click")
		}
		c.applyInteractResult(c.interact.OnMouseLeave())
		if _, ok := c.Crosshair(); ok {
			t.Fatal("leave retains readout")
		}
		if v := c.ViewportState(); v.Range != c.VisibleRange() || v.Space <= 0 {
			t.Fatal(v)
		}
	})
	app.Settle()
}
