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
