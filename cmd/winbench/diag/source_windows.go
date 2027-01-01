package diag

import (
	"sync/atomic"
	"syscall"
	"unsafe"
)

// The low 16 bits identify one of at most 65535 records. Keep the high
// bits distinct from the Windows synthesized pen and touch signatures.
const inputTag = 0x4b4c0000

type mouse struct {
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Flags  uint32 `json:"flags,omitempty"`
	Device uint32 `json:"device,omitempty"`
	Origin uint32 `json:"origin,omitempty"`
	Source string `json:"source,omitempty"`
}

var (
	inputSource, threadID uintptr
	currentMouse          atomic.Uint64
)

func prepareInput() {
	threadID = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentThreadId").Addr()
	inputSource = syscall.NewLazyDLL("user32.dll").NewProc("GetCurrentInputMessageSource").Addr()
	currentMouse.Store(0)
}

// TagMouse uses screen pixels. The receiving WM_MOUSE messages use client pixels.
func TagMouse(x, y int, flags uint32) uintptr {
	id := record(Event{Stage: "mouse.send", Index: -1, Mouse: &mouse{X: x, Y: y, Flags: flags}})
	if id < 0 {
		return 0
	}
	return inputTag | uintptr(id+1)
}

func mouseCause(extra uintptr) int {
	if extra&^0xffff != inputTag {
		return 0
	}
	return int(extra & 0xffff)
}

func mouseSource(cause int, origin uint32) string {
	if cause > 0 {
		return "winbench"
	}
	switch origin {
	case 1:
		return "hardware"
	case 2:
		return "injected"
	case 4:
		return "system"
	default:
		return "unknown"
	}
}

// BeginMouse binds only synchronous dispatches on the primary window thread.
func BeginMouse(kind string, param, extra uintptr, flags uint32) uint64 {
	var src struct{ Device, Origin uint32 }
	ok, _, _ := syscall.SyscallN(inputSource, uintptr(unsafe.Pointer(&src)))
	if ok == 0 {
		src.Device, src.Origin = 0, 0
	}
	m := mouse{X: int(int16(param)), Y: int(int16(param >> 16)), Flags: flags, Device: src.Device, Origin: src.Origin}
	id := record(Event{Stage: "mouse.message", Index: -1, Kind: kind, Mouse: &m, Cause: mouseCause(extra)})
	tid, _, _ := syscall.SyscallN(threadID)
	return currentMouse.Swap(uint64(tid)<<32 | uint64(id+1))
}

// EndMouse restores the outer message on reentrant window dispatch.
func EndMouse(previous uint64) { currentMouse.Store(previous) }

// Enqueue runs on any thread. Only the dispatch surviving coalescing will
// point back to this record.
func Enqueue(kind string, view uint32) int {
	e := Event{Stage: "engine.enqueue", Index: -1, Kind: kind, View: view}
	if active := currentMouse.Load(); active != 0 {
		if tid, _, _ := syscall.SyscallN(threadID); uint64(tid) == active>>32 {
			e.Cause = int(uint32(active))
		}
	}
	return record(e) + 1
}

// Dispatch records the queued message that the engine actually consumed.
func Dispatch(cause int) {
	record(Event{Stage: "engine.dispatch", Index: -1, Cause: cause})
}

// Invalidate records a replacement drawing, distinct from replay of an existing list.
func Invalidate(seq uint64, view uint32, testID string) {
	record(Event{Stage: "canvas.invalidate", Index: -1, Seq: seq, View: view, TestID: testID})
}

// Frame reports damage submitted to DXGI and work replayed into the back buffer.
type Frame struct {
	ChangedPixels   int64 `json:"changed_pixels"`
	DrawnPixels     int64 `json:"drawn_pixels"`
	ChangedAll      bool  `json:"changed_all"`
	DrawAll         bool  `json:"draw_all"`
	CanvasCalls     int   `json:"canvas_calls"`
	PlotBitmapCalls int   `json:"plot_bitmap_calls"`
	ListRecordings  int   `json:"list_recordings"`
}

// DrawEnd copies the counters so the trace never retains the painter.
func DrawEnd(seq uint64, result uintptr, frame Frame) {
	record(Event{Stage: "draw.end", Index: -1, Seq: seq, Result: uint32(result), Frame: &frame})
}

// The WinBench fixture has one engine and one surface. A pass may handle
// several messages or no visible changes. Only an actual mount supplies a seq.
func (t *Trace) linkSources() {
	pass, before, dispatch := -1, 0, 0
	var seq uint64
	for i := range t.Events {
		e := &t.Events[i]
		e.Before = before
		switch e.Stage {
		case "drag.before", "hover.before", "live.before", "live.refresh", "first.before":
			before = i + 1
		case "bitblt.end":
			before = 0
		case "mouse.message":
			if e.Cause > i || e.Cause > 0 && t.Events[e.Cause-1].Stage != "mouse.send" {
				e.Cause = 0
			}
			e.Mouse.Source = mouseSource(e.Cause, e.Mouse.Origin)
		case "engine.wake", "engine.carry":
			pass, seq, dispatch = i, 0, 0
		case "engine.dispatch":
			dispatch = i + 1
			if e.Cause > 0 && e.Cause <= i {
				q := &t.Events[e.Cause-1]
				e.Kind, e.View = q.Kind, q.View
			}
		case "cursor.unchanged":
			e.Cause = dispatch
		case "mount.queue":
			if pass >= 0 {
				seq = e.Seq
				t.linkPass(pass, i, seq)
			}
		case "commit.end":
			e.Seq = seq
			pass, seq, dispatch = -1, 0, 0
		}
	}
}

func (t *Trace) linkPass(start, end int, seq uint64) {
	for i := start; i < end; i++ {
		e := &t.Events[i]
		switch e.Stage {
		case "engine.wake", "engine.carry", "post.callback.end", "cursor.unchanged", "commit.begin":
			e.Seq = seq
		case "engine.dispatch":
			e.Seq = seq
			if e.Cause > 0 && e.Cause <= i {
				t.Events[e.Cause-1].Seq = seq
			}
		}
	}
}
