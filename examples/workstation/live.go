package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	chart "github.com/shenjing023/KLineChart-nsgo"
)

// Input is deliberately a small fixed six-column protocol: no network access,
// account or market-data provider is implied. One posted operation is in flight.
func streamBars(ctx context.Context, r io.ReadCloser, post func(func()), accept func(chart.Bar) error, report func(int, int64, error)) {
	stop := context.AfterFunc(ctx, func() { _ = r.Close() })
	defer stop()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024), 65536)
	count, line := 0, 0
	var last int64
	for sc.Scan() {
		line++
		if ctx.Err() != nil {
			return
		}
		row := strings.TrimSpace(sc.Text())
		if row == "" {
			continue
		}
		fields := strings.Split(row, ",")
		if line == 1 && strings.ToLower(row) == "timestamp,open,high,low,close,volume" {
			continue
		}
		var b chart.Bar
		var err error
		if len(fields) != 6 {
			err = errors.New("expected six OHLCV columns")
		} else {
			b.Timestamp, err = strconv.ParseInt(strings.TrimSpace(fields[0]), 10, 64)
			vals := []*float64{&b.Open, &b.High, &b.Low, &b.Close, &b.Volume}
			for k, dst := range vals {
				if err != nil {
					break
				}
				*dst, err = strconv.ParseFloat(strings.TrimSpace(fields[k+1]), 64)
			}
		}
		done := make(chan error, 1)
		// err and b remain immutable in this goroutine until the posted work completes.
		post(func() {
			e := err
			if e == nil {
				e = accept(b)
			}
			if e != nil {
				report(count, last, fmt.Errorf("feed row %d: %w", line, e))
			} else {
				report(count+1, b.Timestamp, nil)
			}
			done <- e
		})
		select {
		case <-ctx.Done():
			return
		case e := <-done:
			if e != nil {
				return
			}
		}
		count++
		last = b.Timestamp
	}
	if e := sc.Err(); e != nil && ctx.Err() == nil {
		post(func() { report(count, last, fmt.Errorf("feed input: %w", e)) })
	}
}
