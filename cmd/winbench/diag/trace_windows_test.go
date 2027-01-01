package diag

import (
	"encoding/json"
	"sync"
	"testing"
)

func TestCounterAcrossThreads(t *testing.T) {
	if err := Start(); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for n := range 4 {
		group.Go(func() {
			for i := range 500 {
				Native("draw.end", uint64(n*500+i+1), 0)
			}
		})
	}
	group.Wait()
	trace := Stop()
	if trace.Frequency <= 0 || trace.Dropped != 0 || len(trace.Events) != 2000 {
		t.Fatalf("frequency=%d, dropped=%d, events=%d", trace.Frequency, trace.Dropped, len(trace.Events))
	}
	prev := trace.Origin
	for _, e := range trace.Events {
		if e.QPC < prev || e.Ms != float64(e.QPC-trace.Origin)*1000/float64(trace.Frequency) {
			t.Fatalf("inconsistent time: %+v", e)
		}
		prev = e.QPC
	}
	Native("present.end", 1, 0)
	if len(Stop().Events) != 0 {
		t.Fatal("late events escaped into the next trace")
	}
}

func TestCommitAndCaptureAttribution(t *testing.T) {
	if err := Start(); err != nil {
		t.Fatal(err)
	}
	record(Event{Stage: "live.submit", Index: 0})
	record(Event{Stage: "engine.received", Index: 0})
	Native("mount.queue", 51, 0)
	Native("commit.end", 0, 0)
	Native("bitblt.begin", 0, 0)
	Native("draw.end", 50, 0)
	Native("bitblt.end", 0, 0)
	Native("probe.miss", 0, 0)
	record(Event{Stage: "live.submit", Index: 1})
	Native("present.end", 51, 0x887a0005)
	Native("probe.timeout", 0, 0)
	Native("mount.queue", 52, 0)
	Native("present.end", 52, 0)
	trace := Stop()
	for i, want := range []int{0, 0, 0, 0, 0, -1, 0, 0, 1, 0, 1, -1, -1} {
		if trace.Events[i].Index != want {
			t.Errorf("event %d = %+v, want index %d", i, trace.Events[i], want)
		}
	}
	raw, err := json.Marshal(trace)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Trace
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if e := decoded.Events[9]; e.Seq != 51 || e.Result != 0x887a0005 {
		t.Fatalf("lost presentation error: %+v", e)
	}
}

func TestDrawAndEndDrawTimingStages(t *testing.T) {
	if err := Start(); err != nil {
		t.Fatal(err)
	}
	Native("draw.begin", 41, 0)
	Native("enddraw.begin", 41, 0)
	Native("enddraw.end", 41, 0x80004005)
	Native("draw.end", 41, 0x80004005)
	trace := Stop()
	want := []string{"draw.begin", "enddraw.begin", "enddraw.end", "draw.end"}
	for i, stage := range want {
		if event := trace.Events[i]; event.Stage != stage || event.Seq != 41 {
			t.Fatalf("event %d = %+v, want %s", i, event, stage)
		}
	}
	if trace.Events[2].Result != 0x80004005 || trace.Events[3].Result != 0x80004005 {
		t.Fatal("EndDraw HRESULT was lost")
	}
}

func TestBoundedRecording(t *testing.T) {
	if err := Start(); err != nil {
		t.Fatal(err)
	}
	size := cap(recorder.trace.Events)
	for i := range size + 3 {
		Native("frame.begin", uint64(i+1), 0)
	}
	trace := Stop()
	if trace.Dropped != 3 || len(trace.Events) != size || trace.Events[0].Seq != 1 {
		t.Fatalf("size=%d, dropped=%d", len(trace.Events), trace.Dropped)
	}
}
