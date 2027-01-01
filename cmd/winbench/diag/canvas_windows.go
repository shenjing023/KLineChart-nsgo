package diag

import (
	"strings"
	"syscall"
	"unsafe"
)

// Canvas measures one invocation, including command list preparation.
type Canvas struct {
	StartQPC   int64 `json:"start_qpc"`
	Pixels     int64 `json:"pixels"`
	Ops        int   `json:"ops"`
	ListDraws  int   `json:"list_draws"`
	Recordings int   `json:"recordings"`
	Bitmap     bool  `json:"bitmap"`
}

// TrackCanvas includes every cursor partition of the benchmark chart.
func TrackCanvas(id string) bool {
	return id == "bench-chart-plot" || id == "bench-chart-pan" || id == "bench-chart-cursor" || strings.HasPrefix(id, "bench-chart-cursor-")
}

// Begin samples the same counter as the frame markers.
func (c *Canvas) Begin() {
	ok, _, _ := syscall.SyscallN(recorder.counter, uintptr(unsafe.Pointer(&c.StartQPC)))
	if ok == 0 {
		c.StartQPC = 0
	}
}

// End attaches the completed call to the applied window commit.
func (c Canvas) End(seq uint64, view uint32, id string) {
	recorder.Lock()
	defer recorder.Unlock()
	if recorder.trace.Events == nil {
		return
	}
	if c.StartQPC == 0 || len(recorder.canvases) == cap(recorder.canvases) {
		recorder.trace.Dropped++
		return
	}
	i := recordLocked(Event{Stage: "canvas.end", Index: -1, Seq: seq, View: view, TestID: id})
	if i < 0 {
		return
	}
	recorder.canvases = append(recorder.canvases, c)
	recorder.trace.Events[i].Canvas = &recorder.canvases[len(recorder.canvases)-1]
}

// Only a tagged send surviving dispatch can identify a frame.
func (t *Trace) linkInputs() {
	type sample struct {
		phase string
		index int
	}
	inputs := make(map[uint64]sample)
	var next sample
	for i := range t.Events {
		e := &t.Events[i]
		switch e.Stage {
		case "drag.submit", "hover.submit":
			e.Phase = strings.TrimSuffix(e.Stage, ".submit")
			next = sample{e.Phase, e.Index}
		case "mouse.send":
			if next.phase != "" {
				e.Phase, e.Index = next.phase, next.index
				next = sample{}
			}
		case "mouse.message", "engine.enqueue", "engine.dispatch":
			if e.Cause <= 0 || e.Cause > i {
				continue
			}
			from := &t.Events[e.Cause-1]
			if from.Phase == "" {
				continue
			}
			e.Phase, e.Index = from.Phase, from.Index
			if e.Stage == "engine.dispatch" && e.Seq != 0 {
				current := sample{e.Phase, e.Index}
				if prev, ok := inputs[e.Seq]; ok && prev != current {
					current = sample{}
				}
				inputs[e.Seq] = current
			}
		}
	}
	for i := range t.Events {
		e := &t.Events[i]
		if s := inputs[e.Seq]; s.phase != "" && e.Index < 0 && e.Stage != "engine.dispatch" && e.Stage != "engine.enqueue" {
			e.Phase, e.Index = s.phase, s.index
		}
	}
}
