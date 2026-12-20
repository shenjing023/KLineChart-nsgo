package klinechart

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// Bar is an OHLCV record. Timestamp is Unix milliseconds, as in KLineChart.
// A symbol and interval are chosen by the data source, not by the chart.
type Bar struct {
	Timestamp                      int64
	Open, High, Low, Close, Volume float64
}

var (
	ErrInvalidBar = errors.New("invalid OHLCV bar")
	ErrBarOrder   = errors.New("bar timestamps must increase")
)

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func (b Bar) validate() error {
	for _, v := range []float64{b.Open, b.High, b.Low, b.Close, b.Volume} {
		if !finite(v) || math.Abs(v) > 1e100 {
			return ErrInvalidBar
		}
	}
	if b.High < max(b.Open, b.Close) || b.Low > min(b.Open, b.Close) || b.Volume < 0 {
		return ErrInvalidBar
	}
	return nil
}

var maPeriods = [...]int{5, 10, 20}

// store owns sorted history and caches the current indicator values. It is
// deliberately independent of the view, drawing and input event types.
type store struct {
	bars     []Bar
	averages [][len(maPeriods)]float64
}

func (s *store) replace(bars []Bar) error {
	for i, b := range bars {
		if err := b.validate(); err != nil {
			return fmt.Errorf("bar %d: %w", i, err)
		}
		if i > 0 && b.Timestamp <= bars[i-1].Timestamp {
			return fmt.Errorf("bar %d: %w", i, ErrBarOrder)
		}
	}
	s.bars = slices.Clone(bars)
	s.averages = make([][len(maPeriods)]float64, len(bars))
	for i := range s.bars {
		s.calculate(i)
	}
	return nil
}

func (s *store) update(b Bar) (appended bool, err error) {
	if err := b.validate(); err != nil {
		return false, err
	}
	n := len(s.bars)
	if n > 0 {
		switch last := s.bars[n-1].Timestamp; {
		case b.Timestamp < last:
			return false, ErrBarOrder
		case b.Timestamp == last:
			s.bars[n-1] = b
			s.calculate(n - 1)
			return false, nil
		}
	}
	s.bars = append(s.bars, b)
	s.averages = append(s.averages, [len(maPeriods)]float64{})
	s.calculate(n)
	return true, nil
}

func (s *store) calculate(i int) {
	// Each period is small and fixed. Summing each window directly avoids
	// drift and guarantees a replacement gives the same results as SetData.
	for j, p := range maPeriods {
		if i+1 < p {
			s.averages[i][j] = math.NaN()
			continue
		}
		sum := 0.0
		for k := i + 1 - p; k <= i; k++ {
			sum += s.bars[k].Close
		}
		s.averages[i][j] = sum / float64(p)
	}
}
