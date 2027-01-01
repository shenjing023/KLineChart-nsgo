package main

import (
	"fmt"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	chart "github.com/shenjing023/KLineChart-nsgo"
	"strings"
	"testing"
	"time"
)

func TestReviewSelectionAndLateDelivery(t *testing.T) {
	var h *reviewHost
	tasks := map[string][]func(){}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var n core.Node
		h, n = buildReview(cx, func(kind, id string, task func()) { k := kind + id; tasks[k] = append(tasks[k], task) })
		return n
	}, nsgotest.Size(1280, 720))
	app.Settle()
	run := func(k string) {
		t.Helper()
		if len(tasks[k]) == 0 {
			t.Fatal("missing callback", k)
		}
		f := tasks[k][0]
		tasks[k] = tasks[k][1:]
		app.Post(f)
		app.Settle()
	}
	choose := func(id string) { app.Press("id:trade-" + id); app.Settle() }
	choose("A")
	choose("B")
	run("detailB")
	run("detailA")
	if h.selected.Get() != "B" || h.detail.Get() != "B" || h.displayed.Get() != "B" {
		t.Fatal("stale detail/selection", h.selected.Get(), h.detail.Get(), h.displayed.Get())
	}
	s, ok := h.primary.Crosshair()
	if !ok || s.OpenTimeMS != h.rows[150].Timestamp || !s.ValueValid || s.Value != 12.55 {
		t.Fatal(s, ok)
	}
	if s2, ok := h.secondary.Crosshair(); !ok || s2.OpenTimeMS != hourSlot(s.OpenTimeMS, h.loc) || s2.ValueValid {
		t.Fatal("peer", s2, ok)
	}
	choose("C")
	choose("B")
	before := h.primary.ViewportState()
	run("pageC")
	if h.primary.ViewportState() != before || h.displayed.Get() != "B" {
		t.Fatal("late page displaced selection")
	}
	pt := core.Point{X: core.Points(s.X), Y: core.Points(s.Y)}
	app.MouseDownAt("id:review-main", pt, core.MouseButtonLeft)
	app.MouseUpAt("id:review-main", pt, core.MouseButtonLeft)
	app.Settle()
	if h.selected.Get() != "B" || !strings.Contains(h.matches.Get(), "A, B") {
		t.Fatal(h.matches.Get())
	}
	app.Press("id:review-fail")
	choose("C")
	run("pageC")
	if !strings.Contains(h.status.Get(), "失败") || h.displayed.Get() != "B" {
		t.Fatal("failure changed last good record")
	}
	app.Press("id:review-retry")
	run("pageC")
	run("pageC")
	if h.displayed.Get() != "C" {
		t.Fatal("serial paging", h.status.Get())
	}
	choose("A")
	if s, _ := h.primary.Crosshair(); s.OpenTimeMS != h.rows[150].Timestamp || s.Index != 150 {
		t.Fatal("time anchor after 60-row prepend", s)
	}
	choose("D")
	run("seriesD")
	if h.displayed.Get() != "D" {
		t.Fatal("later window not reloaded")
	}
	choose("X")
	choose("Y")
	run("seriesY")
	run("seriesX")
	if h.primary.Series().Symbol != "Y" || h.displayed.Get() != "Y" {
		t.Fatal("stale initial series")
	}
	choose("A")
	run("seriesA")
	choose("LUNCH")
	if h.displayed.Get() != "A" || !strings.Contains(h.status.Get(), "休市") {
		t.Fatal("misrepresented failure", h.status.Get())
	}
	choose("HALT")
	if !strings.Contains(h.status.Get(), "停牌") {
		t.Fatal(h.status.Get())
	}
	for range 50 {
		app.Press("id:review-peer")
		app.Settle()
		if len(h.group.Charts()) != 1 {
			t.Fatal("unmount")
		}
		app.Press("id:review-peer")
		app.Settle()
		if len(h.group.Charts()) != 2 {
			t.Fatal("remount")
		}
	}
}
func TestReviewSessionEdgesAndReplayHour(t *testing.T) {
	loc := shanghaiLocation()
	rows := reviewRows(loc)
	if len(rows) != 300 || time.UnixMilli(rows[150].Timestamp).In(loc).Format("2006-01-02 15:04") != "2026-10-15 10:35" {
		t.Fatal("fixture")
	}
	d := time.Date(2026, 10, 15, 10, 40, 0, 0, loc).UnixMilli()
	if ts, ok := reviewSlot(d, loc); !ok || ts != rows[151].Timestamp {
		t.Fatal(ts, ok)
	}
	end := rows[150].Timestamp + five
	coarse := reviewHours(rows, end, loc)
	last := coarse[len(coarse)-1]
	if last.Timestamp != hourSlot(rows[150].Timestamp, loc) || last.Close != rows[150].Close {
		t.Fatal(fmt.Sprint(last))
	}
	for _, ts := range []int64{d + 80*60000, d + 270*60000} {
		if _, ok := reviewSlot(ts, loc); ok {
			t.Fatal("closure mapped", ts)
		}
	}
}

func TestReviewPublicNavigation(t *testing.T) {
	var h *reviewHost
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var n core.Node
		h, n = buildReview(cx, func(_, _ string, _ func()) {})
		return n
	}, nsgotest.Size(1280, 720))
	app.Settle()
	app.Post(func() {
		c := h.primary
		gen := c.Generation()
		bar := h.rows[150]
		if got, ok := c.BarAtTime(bar.Timestamp); !ok || got != bar {
			t.Fatal(got)
		}
		r, e := c.SetVisibleTimeRange(gen, h.rows[120].Timestamp, h.rows[180].Timestamp)
		if e != nil || r.Matched.To-r.Matched.From != 60 {
			t.Fatal(r, e)
		}
		if ok, e := c.SetCrosshair(gen, bar.Timestamp, chart.CursorTarget{Pane: chart.PricePane, Axis: chart.DefaultAxis, Value: 12.55}); e != nil || !ok {
			t.Fatal(ok, e)
		}
		c.ClearCrosshair()
		if _, ok := c.Crosshair(); ok {
			t.Fatal("clear")
		}
		if v := c.ViewportState(); v.Range != c.VisibleRange() {
			t.Fatal(v)
		}
	})
	app.Settle()
}
