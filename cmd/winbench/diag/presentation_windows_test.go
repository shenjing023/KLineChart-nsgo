package diag

import (
	"encoding/binary"
	"testing"
	"unsafe"
)

func TestPresentationLayout(t *testing.T) {
	var f frameStats
	if unsafe.Sizeof(f) != 32 || unsafe.Offsetof(f.SyncQPC) != 16 {
		t.Fatal("DXGI_FRAME_STATISTICS layout changed")
	}
	var b timingInfo
	for i := range b {
		b[i] = byte(i)
	}
	s := b.decode()
	for offset, value := range map[int]uint64{
		12: uint64(s.Period), 28: uint64(s.VBlank), 36: s.Refresh, 48: uint64(s.Compose),
		56: s.Frame, 88: s.Confirmed, 112: s.Late,
	} {
		if value != binary.LittleEndian.Uint64(b[offset:]) {
			t.Errorf("DWM_TIMING_INFO field at byte %d", offset)
		}
	}
	if len(b) != 292 || s.Outstanding != binary.LittleEndian.Uint32(b[120:]) {
		t.Fatal("unexpected DWM_TIMING_INFO layout")
	}
}

func TestDesktopTimingReadOnly(t *testing.T) {
	if err := Start(); err != nil {
		t.Fatal(err)
	}
	sampleComposition(record(Event{Stage: "bitblt.end", Index: -1}))
	trace := Stop()
	e := trace.Events[0]
	if e.DWM == nil || e.DWM.ReadQPC < e.QPC {
		t.Fatalf("missing DWM query: %+v", e)
	}
	t.Logf("DWM result=%#x period=%d vblank=%d compose=%d", e.DWM.Result, e.DWM.Period, e.DWM.VBlank, e.DWM.Compose)
	if e.DWM.Result != 0 && (e.DWM.Period != 0 || e.DWM.Compose != 0) {
		t.Fatal("failed DWM query yielded frame data")
	}
}

func TestDelayedPresentationStatistics(t *testing.T) {
	tr := Trace{Events: []Event{
		{DWM: &composition{Period: 100}, DXGI: &presentation{Chain: 1, ID: 7}},
		{DXGI: &presentation{Chain: 2, ID: 7}},
		{DXGI: &presentation{Chain: 1, ID: 8, Latest: frameStats{ID: 7, Refresh: 102, SyncRefresh: 100, SyncQPC: 5000}}},
		{DXGI: &presentation{Chain: 1, ID: 9, StatsResult: 0x887a000b}},
		{DXGI: &presentation{Chain: 1, ID: 10, Latest: frameStats{ID: 8, Refresh: 103}}},
		{Stage: "dxgi.final", DXGI: &presentation{Chain: 1, Latest: frameStats{ID: 10, Refresh: 105}}},
	}}
	tr.linkPresentations()
	if got := tr.Events[0].DXGI; got.Displayed == nil || got.Displayed.Refresh != 102 || got.EstimatedQPC != 5200 {
		t.Fatalf("late statistics: %+v", got)
	}
	for _, i := range []int{1, 2, 3, 5} {
		if tr.Events[i].DXGI.Displayed != nil {
			t.Errorf("event %d inherited unrelated statistics", i)
		}
	}
	if got := tr.Events[4].DXGI; got.Displayed == nil || got.EstimatedQPC != 0 {
		t.Fatalf("missing final observation or invented timestamp: %+v", got)
	}
}
