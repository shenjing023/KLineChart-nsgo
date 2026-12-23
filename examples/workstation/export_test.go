package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestWritePNGExclusivePreservesPriorSnapshotAndCleansFailure(t *testing.T) {
	dir := t.TempDir()
	write := func(body string) func(io.Writer) error {
		return func(w io.Writer) error { _, err := io.WriteString(w, body); return err }
	}
	first, err := writePNGExclusive(dir, "same-second", write("first"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := writePNGExclusive(dir, "same-second", write("second"))
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("overwrote previous snapshot")
	}
	failure := errors.New("encode failed")
	if _, err := writePNGExclusive(dir, "same-second", func(w io.Writer) error {
		_, _ = io.WriteString(w, "partial")
		return failure
	}); !errors.Is(err, failure) {
		t.Fatalf("wanted original error, got %v", err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := writePNGExclusive(dir, "same-second", write("concurrent")); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 10 {
		t.Fatalf("files = %d, err = %v", len(entries), err)
	}
	b, err := os.ReadFile(filepath.Join(dir, first))
	if err != nil || string(b) != "first" {
		t.Fatalf("prior snapshot changed: %q (%v)", b, err)
	}
}
