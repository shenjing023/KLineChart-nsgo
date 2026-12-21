package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	chart "github.com/shenjing023/KLineChart-nsgo"
)

func TestExternalCSVFeed(t *testing.T) {
	for _, tc := range []struct {
		rows    string
		wantN   int
		wantErr bool
	}{
		{"timestamp,open,high,low,close,volume\n10,1,2,1,2,123\n10,1,3,1,3,200\n20,3,4,2,2,10\n", 3, false},
		{"10,1,2,1,2,123\n5,1,2,1,2,123\n20,1,2,1,2,123", 1, true},
		{"bad,1,2,1,2,123", 0, true}, {"1,2,3", 0, true}, {"1,1,2,1,2,NaN", 0, true},
	} {
		n := 0
		var last int64
		var failed bool
		streamBars(context.Background(), io.NopCloser(strings.NewReader(tc.rows)), func(f func()) { f() }, func(b chart.Bar) error {
			if e := chart.ValidateData([]chart.Bar{b}); e != nil {
				return e
			}
			if b.Timestamp < last {
				return fmt.Errorf("out of order")
			}
			last = b.Timestamp
			return nil
		}, func(count int, _ int64, err error) { n = count; failed = err != nil })
		if n != tc.wantN || failed != tc.wantErr {
			t.Fatalf("got %v,%v want %+v", n, failed, tc)
		}
	}
}
func TestBlockedReaderStopsOnWindowClose(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		streamBars(ctx, r, func(f func()) { f() }, func(chart.Bar) error { return nil }, func(int, int64, error) {})
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("reader leaked")
	}
}
