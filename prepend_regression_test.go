package klinechart

import (
	"errors"
	"fmt"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestPrependPublishesOneAnchoredViewportAndIndicator(t *testing.T) {
	bars := historyBars(400)
	const page = 50
	type snapshot struct {
		visible Range
		value   float64
	}
	var c *Chart
	var trace []snapshot
	read := func() snapshot {
		value, ready := c.IndicatorValue("boll", bars[240].Timestamp, 0)
		if !ready {
			t.Error("fixture needs a ready indicator")
		}
		return snapshot{c.VisibleRange(), value}
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{})
		if err := c.SetData(bars[page:]); err != nil {
			t.Error(err)
		}
		if err := c.AddIndicator("boll", "BOLL", PricePane); err != nil {
			t.Error(err)
		}
		return core.Stack{Children: []core.Node{c.View(), core.Dynamic(func(_ *core.Scope) core.Node {
			state := read()
			trace = append(trace, state)
			return core.Text{Content: fmt.Sprint(state)}
		})}}
	}, nsgotest.Size(950, 450))
	app.Settle()
	var want snapshot
	app.Post(func() {
		c.PanBars(-30)
		want = read()
		want.visible.From += page
		want.visible.To += page
		trace = nil
		if err := c.PrependHistory(bars[:page]); err != nil {
			t.Error(err)
		}
	})
	app.Settle()
	if len(trace) != 1 || trace[0] != want {
		t.Fatalf("expected one anchored snapshot %v; got %v", want, trace)
	}
	app.Post(func() {
		if err := c.PrependHistory(nil); err != nil {
			t.Error(err)
		}
		if err := c.PrependHistory(bars[:1]); !errors.Is(err, ErrBarOrder) {
			t.Errorf("overlapping page: %v", err)
		}
	})
	app.Settle()
	if len(trace) != 1 {
		t.Fatalf("empty or rejected page notified: %v", trace)
	}
}
