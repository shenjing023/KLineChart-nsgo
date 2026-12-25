package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	chart "github.com/shenjing023/KLineChart-nsgo"
)

const maxDrawingFileBytes int64 = 512 * 1024

var demoDataID = chart.Series{Symbol: "DEMO", Interval: "1d"}

func readDrawings(path string) (chart.OverlayDocument, error) {
	var doc chart.OverlayDocument
	f, err := os.Open(path)
	if err != nil {
		return doc, err
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxDrawingFileBytes+1))
	if err != nil {
		return doc, err
	}
	if int64(len(raw)) > maxDrawingFileBytes {
		return doc, errors.New("drawing document exceeds 512 KiB")
	}
	err = json.Unmarshal(raw, &doc)
	return doc, err
}

func writeDrawings(path string, doc chart.OverlayDocument) error {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(doc); err != nil {
		return err
	}
	if int64(buf.Len()) > maxDrawingFileBytes {
		return errors.New("drawing document exceeds 512 KiB")
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".kline-drawings-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(buf.Bytes())
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

// restoreStartupDrawings re-establishes only the workstation's known optional
// drawing spaces before letting Chart validate the entire document. A user
// can save with an indicator/comparison hidden and restart without those
// series enabled. Invalid documents still reject atomically; no arbitrary
// pane/axis IDs are invented to bypass the public document contract.
func (a *workstationApp) restoreStartupDrawings(doc chart.OverlayDocument) error {
	if doc.Version != chart.OverlayDocumentVersion || doc.Overlays == nil ||
		(doc.Symbol != "" && a.meta.Symbol != "" && doc.Symbol != a.meta.Symbol) {
		return a.c.RestoreOverlays(doc)
	}
	needExtra, needLeft := false, false
	for _, ov := range doc.Overlays {
		if ov.Pane == "extra" && (ov.Axis == "" || ov.Axis == chart.DefaultAxis) {
			needExtra = true
		}
		if (ov.Pane == "" || ov.Pane == chart.PricePane) && ov.Axis == "left" {
			needLeft = true
		}
	}
	for _, pane := range a.c.Panes() {
		if pane.ID == "extra" {
			needExtra = false
		}
	}

	addedExtra, addedLeft := false, false
	rollback := func() {
		if addedLeft {
			_ = a.c.RemoveAxis(chart.PricePane, "left")
		}
		if addedExtra {
			_ = a.c.RemovePane("extra")
		}
	}
	if needExtra {
		if err := a.c.AddPane(chart.PaneOptions{ID: "extra", Label: "附图指标"}); err != nil {
			return err
		}
		addedExtra = true
		if err := a.c.SetPaneCollapsed("extra", true); err != nil {
			rollback()
			return err
		}
	}
	// The comparison series is off at startup; its axis is rebuilt only to
	// make persisted drawing coordinates valid.
	if needLeft {
		if err := a.c.AddAxis(chart.PricePane, comparisonAxisOptions()); err != nil {
			rollback()
			return err
		}
		addedLeft = true
	}
	if err := a.c.RestoreOverlays(doc); err != nil {
		rollback()
		return err
	}
	return nil
}
