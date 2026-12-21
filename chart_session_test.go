package klinechart

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestTimeZoneChangesTooltipLabelWithoutMovingTheBar(t *testing.T) {
	data := historyBars(120)
	start := time.Date(2026, time.June, 18, 0, 0, 0, 0, time.UTC).UnixMilli()
	for i := range data {
		data[i].Timestamp += start
	}
	labels := func(t *testing.T, z *time.Location) (date string, values []string) {
		t.Helper()
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			c := New(cx, Options{Timezone: z})
			if err := c.SetData(data); err != nil {
				t.Error(err)
			}
			return c.View()
		}, nsgotest.Size(900, 400))
		app.HoverAt("id:klinechart", core.Point{X: 824, Y: 100})
		canvas := app.Find("id:klinechart-cursor")
		if canvas.Drawing == nil {
			t.Fatal("cursor did not draw")
		}
		var parsed []string
		for _, op := range canvas.Drawing.Ops {
			if op.Text != "" {
				parsed = append(parsed, op.Text)
			}
		}
		if len(parsed) != 5 {
			t.Fatalf("expected timestamp and 4 values rows: %q", parsed)
		}
		return parsed[0], parsed[1:]
	}
	utc, first := labels(t, time.UTC)
	china, second := labels(t, time.FixedZone("Asia/Shanghai", 8*60*60))
	if utc != "2026-06-18 01:59" || china != "2026-06-18 09:59" || strings.Join(first, "\n") != strings.Join(second, "\n") {
		t.Fatalf("timezone changed either the source row or the tooltip incorrectly: %q %q; %v %v", utc, china, first, second)
	}
}

func TestHostSessionIgnoresLateBarsAfterChartReplacement(t *testing.T) {
	var active *core.Signal[int]
	var priorScope, nextScope *core.Scope
	var cleanup int
	var incoming func(int, Bar) bool
	var next *Chart
	data := historyBars(121)

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		active = core.NewSignal(cx, 1)
		return core.Dynamic(func(branch *core.Scope) core.Node {
			id := active.Get()
			if id == 0 {
				incoming = nil
				return nil
			}
			testID := "old-series"
			if id == 2 {
				testID = "new-series"
			}
			c := New(branch, Options{TestID: testID})
			if err := c.SetData(data[:120]); err != nil {
				t.Error(err)
			}
			branch.Cleanup(func() { cleanup++ })
			if id == 1 {
				priorScope = branch
			} else {
				nextScope = branch
				next = c
			}
			incoming = func(epoch int, b Bar) bool {
				// The host checks the active generation after it queues a
				// callback on the engine. A newer old-feed bar could
				// otherwise look like a valid append to the new series.
				if epoch != active.Get() || branch.Disposed() {
					return false
				}
				if err := c.UpdateBar(b); err != nil {
					t.Error(err)
					return false
				}
				return true
			}
			return c.View()
		})
	}, nsgotest.Size(900, 400))

	app.Find("id:old-series-plot")
	app.Post(func() { active.Set(2) })
	app.Settle()
	app.Find("id:new-series-plot")
	if got := app.QueryMounted("id:old-series-plot"); len(got) > 0 {
		t.Fatal("old plot remains mounted")
	}

	var staleAccepted, validAccepted bool
	var oldClosed bool
	var afterStale, afterFresh Range
	app.Post(func() {
		oldClosed = priorScope.Disposed()
		staleAccepted = incoming(1, data[120])
		afterStale = next.VisibleRange()
		validAccepted = incoming(2, data[120])
		afterFresh = next.VisibleRange()
		active.Set(0)
	})
	app.Settle()

	var newClosed bool
	var cleaned int
	app.Post(func() { newClosed = nextScope.Disposed(); cleaned = cleanup })
	app.Settle()
	if !oldClosed || !newClosed || cleaned != 2 || len(app.QueryMounted("id:new-series-plot")) != 0 {
		t.Fatalf("chart scopes did not unmount cleanly: old=%v new=%v cleanups=%d", oldClosed, newClosed, cleaned)
	}
	if staleAccepted || !validAccepted || afterStale.To != 120 || afterFresh.To != 121 {
		t.Fatalf("late old-feed row intercepted=%v, current row accepted=%v, %v → %v", !staleAccepted, validAccepted, afterStale, afterFresh)
	}
}
