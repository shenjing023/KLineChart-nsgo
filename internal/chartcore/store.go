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

// Validation errors.
var (
	ErrInvalidBar = errors.New("invalid OHLCV bar")
	ErrBarOrder   = errors.New("bar timestamps must strictly increase without overlap")
)

// Default moving-average configuration.
const (
	AverageCount   = 3
	longestAverage = 20
	// Bound finite input to a range where the price projection and
	// bounded moving-average sums cannot overflow.
	maxMagnitude = 1e100
)

// AveragePeriods returns the built-in moving-average periods.
func AveragePeriods() [AverageCount]int { return [AverageCount]int{5, 10, longestAverage} }

// Finite reports whether v is neither NaN nor infinite.
func Finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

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
	head     int // unused slots before logical bar 0
}

// Len returns the number of stored bars.
func (s *Store) Len() int { return len(s.bars) - s.head }

// Bar returns the i-th stored bar.
func (s *Store) Bar(i int) Bar { return s.bars[s.head:][i] }

// Average returns the built-in moving averages for bar i.
func (s *Store) Average(i int) [AverageCount]float64 { return s.averages[s.head:][i] }

// Replace validates and replaces the full history atomically.
func (s *Store) Replace(bars []Bar) error {
	if err := validateBatch(bars); err != nil {
		return err
	}
	if len(bars) == 0 {
		*s = Store{}
		return nil
	}
	// Reserve a prefix once so the first small history page, not just
	// later pages, avoids moving the loaded history.
	s.head = historyReserve(len(bars))
	s.bars = make([]Bar, s.head+len(bars))
	s.averages = make([][AverageCount]float64, len(s.bars))
	copy(s.bars[s.head:], bars)
	for i := range s.Len() {
		s.calculate(i)
	}
	return nil
}

// Reserve proportional headroom to amortize repeated prepends, with a
// small floor for demo-sized histories. Unused head slots are never exposed.
func historyReserve(rows int) int { return max(256, rows/8) }

// Prepend validates and inserts an older page atomically.
func (s *Store) Prepend(bars []Bar) error {
	if len(bars) == 0 {
		return nil
	}
	if err := validateBatch(bars); err != nil {
		return err
	}
	if s.Len() > 0 && bars[len(bars)-1].Timestamp >= s.Bar(0).Timestamp {
		return ErrBarOrder
	}

	added := len(bars)
	if s.head < added {
		count := s.Len() + added
		reserve := historyReserve(count)
		newBars := make([]Bar, count+reserve)
		newAverages := make([][AverageCount]float64, len(newBars))
		copy(newBars[reserve+added:], s.bars[s.head:])
		copy(newAverages[reserve+added:], s.averages[s.head:])
		s.bars, s.averages, s.head = newBars, newAverages, reserve+added
	}
	s.head -= added
	copy(s.bars[s.head:], bars)
	// Only the inserted rows and the old indicator warm-up prefix
	// can acquire newly available inputs.
	for i := 0; i < min(s.Len(), added+longestAverage-1); i++ {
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
	n := s.Len()
	if n > 0 {
		switch last := s.Bar(n - 1); {
		case b.Timestamp < last.Timestamp:
			return false, false, ErrBarOrder
		case b == last:
			return false, false, nil
		case b.Timestamp == last.Timestamp:
			s.bars[s.head+n-1] = b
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
			s.averages[s.head+i][j] = math.NaN()
			continue
		}
		sum := 0.0
		for k := i + 1 - p; k <= i; k++ {
			sum += s.Bar(k).Close
		}
		s.averages[s.head+i][j] = sum / float64(p)
	}
}

// Index resolves an exact timestamp; missing sessions are not synthesized.
func (s *Store) Index(ts int64) (int, bool) {
	return slices.BinarySearchFunc(s.bars[s.head:], ts, func(b Bar, t int64) int {
		if b.Timestamp < t {
			return -1
		}
		if b.Timestamp > t {
			return 1
		}
		return 0
	})
}

// FloorIndex returns the largest index whose timestamp is <= ts.
// It returns (0, false) when the store is empty or ts precedes the first bar.
func (s *Store) FloorIndex(ts int64) (int, bool) {
	n := s.Len()
	if n == 0 {
		return 0, false
	}
	i, found := s.Index(ts)
	if found {
		return i, true
	}
	if i == 0 {
		return 0, false
	}
	return i - 1, true
}

// Validate checks a history batch without taking ownership.
func Validate(bars []Bar) error { return validateBatch(bars) }
