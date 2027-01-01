package diag

import (
	"encoding/binary"
	"syscall"
	"unsafe"
)

// DWM_TIMING_INFO is packed to one byte. Windows 8.1+ requires a null
// HWND, so only the desktop fields preceding cFrameDisplayed are used.
type timingInfo [292]byte

type composition struct {
	Result      uint32 `json:"result"`
	Period      int64  `json:"refresh_period_qpc"`
	VBlank      int64  `json:"vblank_qpc"`
	Refresh     uint64 `json:"refresh"`
	Compose     int64  `json:"compose_qpc"`
	Frame       uint64 `json:"frame"`
	Confirmed   uint64 `json:"frame_confirmed"`
	Late        uint64 `json:"frames_late"`
	Outstanding uint32 `json:"frames_outstanding"`
	ReadQPC     int64  `json:"read_qpc"`
}

var timingProc uintptr

func preparePresentation() {
	proc := syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmGetCompositionTimingInfo")
	if proc.Find() == nil {
		timingProc = proc.Addr()
	}
}

func (b *timingInfo) decode() composition {
	le := binary.LittleEndian
	return composition{
		Period: int64(le.Uint64(b[12:])), VBlank: int64(le.Uint64(b[28:])),
		Refresh: le.Uint64(b[36:]), Compose: int64(le.Uint64(b[48:])),
		Frame: le.Uint64(b[56:]), Confirmed: le.Uint64(b[88:]),
		Late: le.Uint64(b[112:]), Outstanding: le.Uint32(b[120:]),
	}
}

func sampleComposition(id int) {
	if id < 0 {
		return
	}
	var b timingInfo
	binary.LittleEndian.PutUint32(b[:], uint32(len(b)))
	hr := uintptr(0x8007007f) // HRESULT_FROM_WIN32(ERROR_PROC_NOT_FOUND)
	if timingProc != 0 {
		hr, _, _ = syscall.SyscallN(timingProc, 0, uintptr(unsafe.Pointer(&b)))
	}
	s := composition{Result: uint32(hr)}
	if s.Result == 0 {
		s = b.decode()
	}
	ok, _, _ := syscall.SyscallN(recorder.counter, uintptr(unsafe.Pointer(&s.ReadQPC)))
	recorder.Lock()
	defer recorder.Unlock()
	if id < len(recorder.trace.Events) {
		if ok == 0 {
			recorder.trace.Dropped++
			return
		}
		recorder.desktop = append(recorder.desktop, s)
		recorder.trace.Events[id].DWM = &recorder.desktop[len(recorder.desktop)-1]
	}
}

// DXGI_FRAME_STATISTICS has four bytes of padding before the LARGE_INTEGERs.
type frameStats struct {
	ID          uint32 `json:"present_count"`
	Refresh     uint32 `json:"present_refresh_count"`
	SyncRefresh uint32 `json:"sync_refresh_count"`
	_           uint32
	SyncQPC     int64 `json:"sync_qpc"`
	_           int64
}

type presentation struct {
	Chain        int         `json:"chain"`
	ID           uint32      `json:"present_id,omitempty"`
	IDResult     uint32      `json:"id_result,omitempty"`
	StatsResult  uint32      `json:"stats_result"`
	Latest       frameStats  `json:"latest"`
	Displayed    *frameStats `json:"displayed,omitempty"`
	EstimatedQPC int64       `json:"estimated_display_qpc,omitempty"`
}

// SwapChain identifies a single lifetime of NSGo's primary DXGI swap chain.
type SwapChain struct{ first int }

// Presented runs on the window thread immediately after the swap call.
func (s *SwapChain) Presented(seq uint64, result, self uintptr, vtbl *[128]uintptr) {
	id := record(Event{Stage: "present.end", Index: -1, Seq: seq, Result: uint32(result)})
	if id < 0 || uint32(result) != 0 {
		return
	}
	if s.first == 0 {
		s.first = id + 1
	}
	sampleComposition(id)
	s.read(id, self, vtbl, true)
}

// Release reads the final frame before NSGo releases the COM object.
func (s *SwapChain) Release(self uintptr, vtbl *[128]uintptr) {
	if s.first != 0 {
		s.read(record(Event{Stage: "dxgi.final", Index: -1}), self, vtbl, false)
		s.first = 0
	}
}

func (s *SwapChain) read(id int, self uintptr, vtbl *[128]uintptr, submitted bool) {
	if id < 0 {
		return
	}
	p := presentation{Chain: s.first}
	if submitted {
		hr, _, _ := syscall.SyscallN(vtbl[17], self, uintptr(unsafe.Pointer(&p.ID))) // GetLastPresentCount
		p.IDResult = uint32(hr)
	}
	hr, _, _ := syscall.SyscallN(vtbl[16], self, uintptr(unsafe.Pointer(&p.Latest))) // GetFrameStatistics
	p.StatsResult = uint32(hr)
	recorder.Lock()
	defer recorder.Unlock()
	if id < len(recorder.trace.Events) {
		recorder.presents = append(recorder.presents, p)
		recorder.trace.Events[id].DXGI = &recorder.presents[len(recorder.presents)-1]
	}
}

// GetFrameStatistics often describes an earlier Present. Resolve the ID
// after capture instead of synchronizing the compositor in the measured path.
func (t *Trace) linkPresentations() {
	type key struct {
		chain int
		id    uint32
	}
	pending := make(map[key]*Event)
	for i := range t.Events {
		e := &t.Events[i]
		p := e.DXGI
		if p == nil {
			continue
		}
		if p.StatsResult == 0x887a000b { // DXGI_ERROR_FRAME_STATISTICS_DISJOINT
			clear(pending)
		}
		if p.IDResult == 0 && p.ID != 0 {
			pending[key{p.Chain, p.ID}] = e
		}
		f := &p.Latest
		k := key{p.Chain, f.ID}
		target := pending[k]
		if p.StatsResult != 0 || target == nil || f.Refresh == 0 {
			continue
		}
		delete(pending, k)
		target.DXGI.Displayed = f
		if d := target.DWM; d != nil && d.Result == 0 && d.Period > 0 && f.SyncQPC > 0 {
			target.DXGI.EstimatedQPC = f.SyncQPC + int64(int32(f.Refresh-f.SyncRefresh))*d.Period
		}
	}
}
