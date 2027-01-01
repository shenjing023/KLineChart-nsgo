package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/shenjing023/KLineChart-nsgo/cmd/winbench/diag"
)

func TestDiagnosticReportIsolation(t *testing.T) {
	app, c, base := mountLiveFixture(t, true)
	if err := diag.Start(); err != nil {
		t.Fatal(err)
	}
	diag.Mark("live.submit", 0)
	app.Post(func() {
		diag.Mark("engine.received", 0)
		if err := c.UpdateBar(tailTickBar(base, 0)); err != nil {
			t.Fatal(err)
		}
		diag.Mark("update.done", 0)
	})
	app.Settle()
	report := runReport{OfficialFixture: true, Live10Hz: summarize([]float64{18, 34}, 2)}
	diagnostic := diagnosticResult(report, nil)
	want := 0
	if diag.Enabled {
		want = 3
	}
	if len(diagnostic.Diagnostic.Events) != want {
		t.Fatalf("enabled=%v events=%v", diag.Enabled, diagnostic.Diagnostic.Events)
	}
	normal, err := json.Marshal(report)
	if err != nil || bytes.Contains(normal, []byte(`"diagnostic"`)) {
		t.Fatalf("normal report changed: %s, %v", normal, err)
	}
	raw, err := json.Marshal(diagnostic)
	if err != nil {
		t.Fatal(err)
	}
	var got diagnosticReport
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.OfficialFixture || got.Diagnostic.Frequency <= 0 || got.Live10Hz.OnTimeSamples != 1 || !report.OfficialFixture {
		t.Fatalf("diagnostic report changed scoring or provenance: %s", raw)
	}
}

func TestDiagnosticOutputExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := startDiagnostic(path); !os.IsExist(err) {
		t.Fatalf("expected exclusive create, got %v", err)
	}
	diag.Stop()
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "original" {
		t.Fatalf("existing report changed: %q, %v", raw, err)
	}
}

func TestFirstMissSurvivesRetries(t *testing.T) {
	if !diag.Enabled {
		t.Skip("enabled by build_winbench_diagnostic.ps1")
	}
	if err := diag.Start(); err != nil {
		t.Fatal(err)
	}
	p := screenProbe{w: 3, h: 2, retry: make([]byte, 24)}
	before, first := make([]byte, 24), make([]byte, 24)
	first[4] = 100
	diag.Mark("hover.before", 7)
	retry := p.miss()
	for i := range retry {
		retry[i] = 255
	}
	p.miss()
	diag.Mark("probe.match", -1)
	p.finishProbe("hover", before, first, 1, 2)
	diag.Mark("drag.before", 8)
	p.miss()
	diag.Mark("probe.timeout", -1)
	p.finishProbe("drag", before, before, 12, 1)
	events := diag.Stop().Events
	if e := events[1]; e.Index != 7 || e.Pixels == nil || e.Pixels.ChangedPixels != 1 || e.Pixels.SampledChanges != 0 || e.Pixels.Phase != "hover" {
		t.Fatalf("first miss: %+v", e)
	}
	if events[2].Pixels != nil || events[3].Pixels != nil {
		t.Fatal("retries reused first-miss statistics")
	}
	if e := events[5]; e.Index != 8 || e.Pixels == nil || e.Pixels.ChangedPixels != 0 || e.Pixels.Phase != "drag" {
		t.Fatalf("zero changes on timeout: %+v", e)
	}
}
