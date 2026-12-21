// Package chartcore owns market data, viewport math, and plot geometry.
// It does not depend on NSGo, native graphics, or an external data feed.
package chartcore

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// Bar is one OHLCV record. Timestamp is the opening time in Unix milliseconds.
type Bar struct {
	Timestamp                      int64
	Open, High, Low, Close, Volume float64
}

var (
	ErrInvalidBar = errors.New("invalid OHLCV bar")
	ErrBarOrder   = errors.New("bar timestamps must strictly increase without overlap")
)

const (
	AverageCount   = 3
	longestAverage = 20
	// Bound finite input to a range where the price projection and
	// bounded moving-average sums cannot overflow.
	maxMagnitude = 1e100
)

func AveragePeriods() [AverageCount]int { return [AverageCount]int{5, 10, longestAverage} }
func Finite(v float64) bool             { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func (b Bar) validate() error {
	for _, v := range [...]float64{b.Open, b.High, b.Low, b.Close, b.Volume} {
		if !Finite(v) || math.Abs(v) > maxMagnitude {
			return ErrInvalidBar
		}
	}
	if b.High < max(b.Open, b.Close) || b.Low > min(b.Open, b.Close) || b.Volume < 0 {
		return ErrInvalidBar
	}
	return nil
}

func validateBatch(bars []Bar) error {
	for i, b := range bars {
		if err := b.validate(); err != nil {
			return fmt.Errorf("bar %d: %w", i, err)
		}
		if i > 0 && b.Timestamp <= bars[i-1].Timestamp {
			return fmt.Errorf("bar %d: %w", i, ErrBarOrder)
		}
	}
	return nil
}

// Store alone owns its history and indicator arrays. No operation mutates
// either until validation succeeds.
type Store struct {
	bars     []Bar
	averages [][AverageCount]float64
}

func (s *Store) Len() int                            { return len(s.bars) }
func (s *Store) Bar(i int) Bar                       { return s.bars[i] }
func (s *Store) Average(i int) [AverageCount]float64 { return s.averages[i] }

func (s *Store) Replace(bars []Bar) error {
	if err := validateBatch(bars); err != nil {
		return err
	}
	s.bars = slices.Clone(bars)
	s.averages = make([][AverageCount]float64, len(bars))
	for i := range s.bars {
		s.calculate(i)
	}
	return nil
}

func (s *Store) Prepend(bars []Bar) error {
	if len(bars) == 0 {
		return nil
	}
	if err := validateBatch(bars); err != nil {
		return err
	}
	if len(s.bars) > 0 && bars[len(bars)-1].Timestamp >= s.bars[0].Timestamp {
		return ErrBarOrder
	}

	added := len(bars)
	combined := make([]Bar, added+len(s.bars))
	copy(combined, bars)
	copy(combined[added:], s.bars)
	averages := make([][AverageCount]float64, len(combined))
	copy(averages[added:], s.averages)
	s.bars, s.averages = combined, averages
	// Only the inserted rows and the old indicator warm-up prefix
	// can acquire newly available inputs.
	for i := 0; i < min(len(s.bars), added+longestAverage-1); i++ {
		s.calculate(i)
	}
	return nil
}

// Update returns changed and appended separately. Repeating an identical
// last row does not invalidate the UI; a replacement recalculates only it.
func (s *Store) Update(b Bar) (changed, appended bool, err error) {
	if err := b.validate(); err != nil {
		return false, false, err
	}
	n := len(s.bars)
	if n > 0 {
		switch last := s.bars[n-1]; {
		case b.Timestamp < last.Timestamp:
			return false, false, ErrBarOrder
		case b == last:
			return false, false, nil
		case b.Timestamp == last.Timestamp:
			s.bars[n-1] = b
			s.calculate(n - 1)
			return true, false, nil
		}
	}
	s.bars = append(s.bars, b)
	s.averages = append(s.averages, [AverageCount]float64{})
	s.calculate(n)
	return true, true, nil
}

func (s *Store) calculate(i int) {
	// Bounded direct sums avoid accumulated drift and make a tail update
	// or prepend produce the same values as a clean full load.
	for j, p := range AveragePeriods() {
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

// Index resolves an exact timestamp; missing sessions are not synthesized.
func (s *Store) Index(ts int64) (int, bool) {
	return slices.BinarySearchFunc(s.bars, ts, func(b Bar, t int64) int {
		if b.Timestamp < t {
			return -1
		}
		if b.Timestamp > t {
			return 1
		}
		return 0
	})
}

// Validate checks a history batch without taking ownership.
func Validate(bars []Bar) error { return validateBatch(bars) }
