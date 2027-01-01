package diag

import (
	"encoding/json"
	"runtime"
	"testing"
)

func TestCanvasAttribution(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := Start(); err != nil {
		t.Fatal(err)
	}
	send := func(phase string, index int) int {
		record(Event{Stage: phase + ".submit", Index: index})
		prev := BeginMouse("WM_MOUSEMOVE", 0, TagMouse(42, 64, 1), 1)
		q := Enqueue("EventMouseMove", 9)
		EndMouse(prev)
		return q
	}
	skipped := send("hover", 0)
	move := send("drag", 0)
	Native("engine.wake", 0, 0)
	Dispatch(move)
	Native("mount.queue", 22, 0)
	Native("commit.end", 0, 0)
	Native("draw.begin", 22, 0)
	ids := []string{"bench-chart-plot", "bench-chart-pan", "bench-chart-cursor", "bench-chart-cursor-2", "bench-chart-pan"}
	for i, id := range ids {
		if !TrackCanvas(id) {
			t.Fatal(id)
		}
		c := Canvas{Pixels: 100, Ops: 5, Bitmap: i == 1, ListDraws: 1, Recordings: i % 2}
		c.Begin()
		c.End(22, uint32(i+1), id)
	}
	Native("enddraw.begin", 22, 0)
	Native("enddraw.end", 22, 0)
	DrawEnd(22, 0, Frame{CanvasCalls: len(ids)})
	Native("draw.begin", 23, 0)
	trace := Stop()
	raw, err := json.Marshal(trace)
	if err != nil {
		t.Fatal(err)
	}
	var tr Trace
	if err := json.Unmarshal(raw, &tr); err != nil {
		t.Fatal(err)
	}
	if tr.Dropped != 0 || tr.Events[skipped-1].Seq != 0 || tr.Events[len(tr.Events)-1].Index != -1 || TrackCanvas("bench-chart-tail") {
		t.Fatal("unexpected attribution or dropped events")
	}
	var start int64
	n := 0
	for _, e := range tr.Events {
		if e.Seq != 22 {
			continue
		}
		if e.Phase != "drag" || e.Index != 0 {
			t.Fatalf("lost target: %+v", e)
		}
		switch e.Stage {
		case "draw.begin":
			start = e.QPC
		case "canvas.end":
			c := e.Canvas
			if start == 0 || c == nil || c.StartQPC < start || c.StartQPC > e.QPC || e.View != uint32(n+1) || e.TestID != ids[n] || c.Pixels != 100 || c.Ops != 5 || c.Bitmap != (n == 1) || c.ListDraws != 1 || c.Recordings != n%2 {
				t.Fatalf("wrong canvas: %+v", e)
			}
			n++
		case "enddraw.begin":
			if n != len(ids) {
				t.Fatalf("got %d canvas calls", n)
			}
		}
	}
	if n != len(ids) {
		t.Fatal(n)
	}
}
