package klinechart

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestChartPreservesHistoricalRangeWhileUpdating(t *testing.T) {
	data := bars(152)
	var c *Chart
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = New(cx, Options{})
		if err := c.SetData(data[:150]); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(600, 400))
	var old, updated, followed Range
	var err1, err2 error
	a.Post(func() {
		c.PanBars(-10)
		old = c.VisibleRange()
		err1 = c.UpdateBar(data[150])
		updated = c.VisibleRange()
		c.ScrollToLatest()
		err2 = c.UpdateBar(data[151])
		followed = c.VisibleRange()
	})
	a.Settle()
	if err1 != nil || err2 != nil {
		t.Fatalf("UpdateBar: %v %v", err1, err2)
	}
	if old.To != 140 || updated != old || followed.To != 152 {
		t.Fatalf("range before=%v after=%v latest=%v", old, updated, followed)
	}
}
