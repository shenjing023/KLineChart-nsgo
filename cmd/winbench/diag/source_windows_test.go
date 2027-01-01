package diag

import (
	"runtime"
	"testing"
)

func TestInputProvenanceDuringPreCapture(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := Start(); err != nil {
		t.Fatal(err)
	}
	tag := TagMouse(312, 420, 1)
	record(Event{Stage: "drag.before", Index: 4})
	Native("bitblt.begin", 0, 0)
	outer := BeginMouse("WM_MOUSEMOVE", 0x002afffd, tag, 1)
	superseded := Enqueue("EventMouseMove", 45)
	ch := make(chan int)
	go func() { ch <- Enqueue("callback", 0) }()
	other := <-ch
	nested := BeginMouse("WM_MOUSELEAVE", 0, 0, 0)
	leave := Enqueue("EventMouseLeave", 45)
	EndMouse(nested)
	move := Enqueue("EventMouseMove", 45)
	EndMouse(outer)
	Native("engine.wake", 0, 0)
	Dispatch(leave)
	Dispatch(move)
	Native("commit.begin", 0, 0)
	Native("mount.queue", 19, 0)
	Native("bitblt.end", 0, 0)
	Native("commit.end", 0, 0)
	Invalidate(19, 46, "bench-chart-tail")
	DrawEnd(19, 0, Frame{ChangedPixels: 1800, DrawnPixels: 3600, CanvasCalls: 4, PlotBitmapCalls: 2, ListRecordings: 1})
	Native("engine.carry", 0, 0)
	Dispatch(other)
	Native("commit.end", 0, 0)
	events := Stop().Events
	if events[superseded-1].Seq != 0 || events[other-1].Cause != 0 || events[other-1].Seq != 0 {
		t.Fatal("coalesced or unrelated thread inherited a commit")
	}
	if events[leave-1].Cause == events[move-1].Cause || events[leave-1].Seq != 19 || events[move-1].Seq != 19 {
		t.Fatal("nested message or shared commit lost")
	}
	msg := events[events[move-1].Cause-1]
	if msg.Mouse.Source != "winbench" || msg.Mouse.X != -3 || msg.Mouse.Y != 42 || msg.Cause != 1 {
		t.Fatalf("wrong injected source or client coordinates: %+v", msg.Mouse)
	}
	if events[13].Before != 2 || events[13].Stage != "mount.queue" || events[13].Index != -1 {
		t.Fatalf("missing pre-input commit: %+v", events[13])
	}
	if e := events[11]; e.Kind != "EventMouseMove" || e.Seq != 19 || e.View != 45 || e.Cause != move {
		t.Fatalf("wrong dispatch: %+v", e)
	}
	if e := events[16]; e.Before != 0 || e.Seq != 19 || e.TestID != "bench-chart-tail" || e.View != 46 {
		t.Fatalf("wrong canvas attribution: %+v", e)
	}
	if e := events[17]; e.Seq != 19 || e.Frame.DrawnPixels != 3600 || e.Frame.ListRecordings != 1 || e.Frame.PlotBitmapCalls != 2 {
		t.Fatalf("lost draw metrics: %+v", e)
	}
	if e := events[19]; e.Seq != 0 || e.Kind != "callback" {
		t.Fatalf("dispatch without mount inherited previous commit: %+v", e)
	}
}

func TestUnknownMouseTags(t *testing.T) {
	if err := Start(); err != nil {
		t.Fatal(err)
	}
	for _, extra := range []uintptr{0, 0xff515780, inputTag | 1, inputTag | 0xffff} {
		EndMouse(BeginMouse("WM_MOUSEMOVE", 0, extra, 0))
	}
	for _, e := range Stop().Events {
		if e.Cause != 0 || e.Mouse.Source == "winbench" {
			t.Fatalf("unrecognized input accepted: %+v", e)
		}
	}
}

func TestSourceTraceCapacity(t *testing.T) {
	if err := Start(); err != nil {
		t.Fatal(err)
	}
	// Two rounds of 300 interaction and 300 live targets. Exercise the
	// recorder with a split pass, eight invalidations and three readbacks.
	for i := range 2 * (300 + 300) {
		seq := uint64(i + 1)
		record(Event{Stage: "live.wake", Index: i})
		record(Event{Stage: "live.submit", Index: i})
		for pass := range 2 {
			q := Enqueue("callback", 0)
			Native("engine.wake", 0, 0)
			Dispatch(q)
			if pass == 1 {
				record(Event{Stage: "engine.received", Index: i})
				record(Event{Stage: "update.done", Index: i})
			}
			Native("post.callback.end", 0, 0)
			Native("commit.begin", 0, 0)
			if pass == 1 {
				Native("mount.queue", seq, 0)
			}
			Native("commit.end", 0, 0)
		}
		Native("apply.begin", seq, 0)
		for view := range uint32(8) {
			Invalidate(seq, view, "")
		}
		Native("apply.end", seq, 0)
		Native("frame.begin", seq, 0)
		Native("draw.begin", seq, 0)
		for view := range uint32(8) {
			var c Canvas
			c.Begin()
			c.End(seq, view, "bench-chart-cursor")
		}
		Native("enddraw.begin", seq, 0)
		Native("enddraw.end", seq, 0)
		DrawEnd(seq, 0, Frame{})
		Native("present.begin", seq, 0)
		Native("present.end", seq, 0)
		for range 3 {
			Native("bitblt.begin", 0, 0)
			Native("bitblt.end", 0, 0)
			Native("probe.miss", 0, 0)
		}
		record(Event{Stage: "live.refresh", Index: i})
		Native("bitblt.begin", 0, 0)
		Native("bitblt.end", 0, 0)
	}
	tr := Stop()
	t.Logf("%d events, capacity %d", len(tr.Events), cap(tr.Events))
	if tr.Dropped != 0 {
		t.Fatalf("dropped %d events", tr.Dropped)
	}
}
