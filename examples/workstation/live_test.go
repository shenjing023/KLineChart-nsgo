package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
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
	defer func() { _ = w.Close() }()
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

func TestWorkstationLiveCountSeparatesNewBarsAndEdits(t *testing.T) {
	bars := demoBars()
	last := bars[len(bars)-1]
	nextTS := last.Timestamp + (last.Timestamp - bars[len(bars)-2].Timestamp)
	var rows strings.Builder
	for i, ts := range []int64{last.Timestamp, last.Timestamp, nextTS, nextTS, last.Timestamp} {
		fmt.Fprintf(&rows, "%d,%.9f,%.9f,%.9f,%.9f,%.9f\n", ts, last.Open, last.High, last.Low, last.Close, last.Volume+float64(i+1))
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return makeWorkstation(cx, bars, demoDataID, "", hostOptions{
			skin: skinStudio, feed: io.NopCloser(strings.NewReader(rows.String())), externalData: true,
		})
	}, nsgotest.Size(1190, 760))
	app.Settle()
	var state string
	for until := time.Now().Add(2 * time.Second); time.Now().Before(until); {
		app.Settle()
		state = app.Find("id:work-state").Text
		if strings.Contains(state, "feed row 5") {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !strings.Contains(state, "feed row 5") || !strings.Contains(state, fmt.Sprintf(",%d)", len(bars)+1)) {
		t.Fatalf("expected two replaces, one append, one replace, then rejected old edit: %q", state)
	}
	want := fmt.Sprintf("%d / %d 根", len(bars)+1, len(bars)+1)
	var hasText func(*nsgotest.View) bool
	hasText = func(v *nsgotest.View) bool {
		if v.Drawing != nil {
			for i := range v.Drawing.Ops {
				if v.Drawing.OpText(&v.Drawing.Ops[i]) == want {
					return true
				}
			}
		}
		for _, child := range v.Children {
			if hasText(child) {
				return true
			}
		}
		return false
	}
	if !hasText(app.Find("id:work-root")) {
		t.Fatalf("expected real K-line count %q in inspector; status = %q", want, state)
	}
}
