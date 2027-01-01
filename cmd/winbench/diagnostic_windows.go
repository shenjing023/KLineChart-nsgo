package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/shenjing023/KLineChart-nsgo/cmd/winbench/diag"
)

type diagnosticReport struct {
	runReport
	Diagnostic diag.Trace `json:"diagnostic"`
	Error      string     `json:"error,omitempty"`
}

var diagnosticOutput *os.File
var diagnosticFinish sync.Once

// Preserve the first read in its original buffer. A second scan before
// retrying would move the capture relative to the next refresh.
func (p *screenProbe) miss() []byte {
	id := diag.Mark("probe.miss", -1)
	if p.firstMiss == 0 {
		p.firstMiss = id + 1
	}
	return p.retry
}

func (p *screenProbe) finishProbe(phase string, before, first []byte, minRowPixels, stride int) {
	if p.firstMiss == 0 {
		return
	}
	d := measurePixelDelta(before, first, p.w, minRowPixels, stride)
	d.Phase, d.Width, d.Height = phase, p.w, p.h
	d.MinRowPixels, d.Stride = minRowPixels, stride
	diag.AttachPixels(p.firstMiss-1, d)
	p.firstMiss = 0
}

func startDiagnostic(path string) error {
	if path == "" {
		return errors.New("diagnostic build requires -out <new JSON file>")
	}
	if err := diag.Start(); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	diagnosticOutput = f
	fmt.Println("WinBench diagnostic only | NSGo v0.8.0 |", path)
	return nil
}

func diagnosticResult(report runReport, err error) diagnosticReport {
	report.OfficialFixture = false
	r := diagnosticReport{runReport: report, Diagnostic: diag.Stop()}
	if err != nil {
		r.Error = err.Error()
	} else if r.Diagnostic.Dropped > 0 {
		r.Error = fmt.Sprintf("incomplete trace: %d dropped events", r.Diagnostic.Dropped)
	}
	return r
}

func finishDiagnostic(report runReport, err error) {
	// Both window shutdown and the worker's fallback can reach this point.
	diagnosticFinish.Do(func() {
		r := diagnosticResult(report, err)
		encodeErr := json.NewEncoder(diagnosticOutput).Encode(r)
		if err := errors.Join(encodeErr, diagnosticOutput.Close()); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if r.Error != "" {
			fmt.Fprintln(os.Stderr, r.Error)
			os.Exit(1)
		}
		fmt.Printf("Diagnostic only | %d events | 10 Hz on time %d/%d | paired P95 %.2f ms\n",
			len(r.Diagnostic.Events), r.Live10Hz.OnTimeSamples, r.Live10Hz.TargetSamples, r.Live10Hz.P95Ms)
		os.Exit(0)
	})
}
