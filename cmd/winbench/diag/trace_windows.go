// Package diag records a single Windows benchmark on a shared QPC timeline.
package diag

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

// Enabled is set by the same build overlay that instruments NSGo.
const Enabled = false

// Event uses a zero-based sample index or -1 for unassociated operations.
type Event struct {
	Stage  string        `json:"stage"`
	QPC    int64         `json:"qpc"`
	Ms     float64       `json:"ms"`
	Phase  string        `json:"phase,omitempty"`
	Index  int           `json:"index"`
	Seq    uint64        `json:"seq,omitempty"`
	Result uint32        `json:"result,omitempty"`
	Pixels *PixelDelta   `json:"pixels,omitempty"`
	DWM    *composition  `json:"dwm,omitempty"`
	DXGI   *presentation `json:"dxgi,omitempty"`
	Cause  int           `json:"cause,omitempty"`  // one-based event reference
	Before int           `json:"before,omitempty"` // pre-input probe marker, also one-based
	Kind   string        `json:"kind,omitempty"`
	View   uint32        `json:"view,omitempty"`
	TestID string        `json:"test_id,omitempty"`
	Mouse  *mouse        `json:"mouse,omitempty"`
	Frame  *Frame        `json:"frame,omitempty"`
	Canvas *Canvas       `json:"canvas,omitempty"`
}

// Trace retains raw counter values as well as milliseconds since Start.
type Trace struct {
	Frequency int64   `json:"qpc_hz"`
	Origin    int64   `json:"origin_qpc"`
	Dropped   int     `json:"dropped"`
	Events    []Event `json:"events"`
}

var recorder struct {
	sync.Mutex
	trace    Trace
	counter  uintptr
	desktop  []composition
	presents []presentation
	misses   []PixelDelta
	canvases []Canvas
}

// Start prepares a bounded buffer before starting the window.
func Start() error {
	dll := syscall.NewLazyDLL("kernel32.dll")
	var hz int64
	ok, _, err := dll.NewProc("QueryPerformanceFrequency").Call(uintptr(unsafe.Pointer(&hz)))
	if ok == 0 || hz <= 0 {
		return fmt.Errorf("QueryPerformanceFrequency: %w", err)
	}
	recorder.Lock()
	defer recorder.Unlock()
	recorder.counter = dll.NewProc("QueryPerformanceCounter").Addr()
	preparePresentation()
	prepareInput()
	recorder.desktop = make([]composition, 0, 4096)
	recorder.presents = make([]presentation, 0, 1024)
	recorder.misses = make([]PixelDelta, 0, 1024)
	recorder.canvases = make([]Canvas, 0, 16384)
	recorder.trace = Trace{Frequency: hz, Events: make([]Event, 0, 65535)}
	ok, _, err = syscall.SyscallN(recorder.counter, uintptr(unsafe.Pointer(&recorder.trace.Origin)))
	if ok == 0 {
		return fmt.Errorf("QueryPerformanceCounter: %w", err)
	}
	return nil
}

// Mark disappears from the ordinary benchmark at compile time.
func Mark(stage string, index int) int {
	if Enabled {
		id := record(Event{Stage: stage, Index: index})
		if stage == "bitblt.end" {
			sampleComposition(id)
		}
		return id
	}
	return -1
}

// Native records a window operation with its NSGo commit and HRESULT.
func Native(stage string, seq uint64, result uintptr) {
	record(Event{Stage: stage, Index: -1, Seq: seq, Result: uint32(result)})
}

func record(e Event) int {
	recorder.Lock()
	defer recorder.Unlock()
	return recordLocked(e)
}

func recordLocked(e Event) int {
	t := &recorder.trace
	if t.Events == nil {
		return -1
	}
	if len(t.Events) == cap(t.Events) {
		t.Dropped++
		return -1
	}
	t.Events = append(t.Events, e)
	last := &t.Events[len(t.Events)-1]
	ok, _, _ := syscall.SyscallN(recorder.counter, uintptr(unsafe.Pointer(&last.QPC)))
	if ok == 0 {
		t.Events = t.Events[:len(t.Events)-1]
		t.Dropped++
		return -1
	}
	return len(t.Events) - 1
}

// AttachPixels fills in the original miss after the timed probe has ended.
func AttachPixels(id int, delta PixelDelta) {
	recorder.Lock()
	defer recorder.Unlock()
	if id >= 0 && id < len(recorder.trace.Events) {
		recorder.misses = append(recorder.misses, delta)
		recorder.trace.Events[id].Pixels = &recorder.misses[len(recorder.misses)-1]
	}
}

// Stop detaches the buffer before associating events across threads.
func Stop() Trace {
	recorder.Lock()
	t := recorder.trace
	recorder.trace = Trace{}
	recorder.desktop, recorder.presents, recorder.misses, recorder.canvases = nil, nil, nil, nil
	recorder.Unlock()
	t.linkEvents()
	t.linkSources()
	t.linkInputs()
	t.linkPresentations()
	return t
}

// Link only equal commit sequences. A later frame may coalesce several
// commits, so a nearby timestamp alone cannot identify a tick.
func (t *Trace) linkEvents() {
	probe, pending := -1, -1
	ticks := make(map[uint64]int)
	for i := range t.Events {
		e := &t.Events[i]
		e.Ms = float64(e.QPC-t.Origin) * 1000 / float64(t.Frequency)
		switch e.Stage {
		case "drag.before", "hover.before", "live.before", "live.refresh", "live.submit":
			probe = e.Index
		case "bitblt.begin", "bitblt.end", "probe.miss", "probe.match", "probe.timeout":
			e.Index = probe
		case "engine.received":
			pending = e.Index
		case "post.callback.end", "commit.begin", "commit.end", "mount.queue":
			e.Index = pending
			if e.Stage == "mount.queue" && pending >= 0 && e.Seq != 0 {
				ticks[e.Seq] = pending
			}
			if e.Stage == "commit.end" {
				pending = -1
			}
		default:
			if index, ok := ticks[e.Seq]; ok {
				e.Index = index
			}
		}
	}
}
