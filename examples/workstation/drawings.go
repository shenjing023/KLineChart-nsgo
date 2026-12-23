package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	chart "github.com/shenjing023/KLineChart-nsgo"
)

var demoDataID = chart.Series{Symbol: "DEMO", Interval: "1d"}

func readDrawings(path string) (chart.DrawingDocument, error) {
	var doc chart.DrawingDocument
	f, err := os.Open(path)
	if err != nil {
		return doc, err
	}
	defer func() { _ = f.Close() }()
	const maxFile int64 = 512 * 1024
	raw, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return doc, err
	}
	if int64(len(raw)) > maxFile {
		return doc, errors.New("drawing document exceeds 512 KiB")
	}
	err = json.Unmarshal(raw, &doc)
	return doc, err
}

func writeDrawings(path string, doc chart.DrawingDocument) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".kline-drawings-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	encoder := json.NewEncoder(f)
	encoder.SetIndent("", "  ")
	err = encoder.Encode(doc)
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
