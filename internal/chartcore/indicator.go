package chartcore

import (
	"math"
	"slices"
)

// IndicatorInput gives a bounded, read-only history ending at the current bar.
// Bar(0) is the oldest available input; there is never a future bar.
type IndicatorInput struct {
	store   *Store
	end     int
	maxBars int
	state   []float64
}

// Len returns the number of available history bars.
func (i IndicatorInput) Len() int { return min(i.end, i.maxBars) }

// Bar returns the n-th available input, oldest first.
func (i IndicatorInput) Bar(n int) Bar {
	if n < 0 || n >= i.Len() {
		panic("indicator bar index out of bounds")
	}
	return i.store.Bar(i.end - i.Len() + n)
}

// Current returns the latest input bar.
func (i IndicatorInput) Current() Bar { return i.Bar(i.Len() - 1) }

// PreviousState returns the preceding row's state, or NaN on the first row.
func (i IndicatorInput) PreviousState(index int) float64 { return i.state[index] }

// Calculator writes values and optional next-row state into NaN-filled slices.
type Calculator func(input IndicatorInput, values, state []float64)

// IndicatorSeries caches computed plot values and recursive state.
type IndicatorSeries struct {
	plots, state, lookback int
	calculate              Calculator
	points, initial        []float64
	head                   int // reserved rows before row zero (only stateless)
	rows                   int
	prevState, curState    []float64
	nextState              []float64
}

// NewIndicatorSeries creates an empty series for a definition.
func NewIndicatorSeries(plots, state, lookback int, calculate Calculator) *IndicatorSeries {
	s := &IndicatorSeries{plots: plots, state: state, lookback: lookback, calculate: calculate, initial: make([]float64, state)}
	for i := range s.initial {
		s.initial[i] = math.NaN()
	}
	if state > 0 {
		s.prevState = make([]float64, state)
		s.curState = make([]float64, state)
		s.nextState = make([]float64, state)
		copy(s.prevState, s.initial)
		copy(s.curState, s.initial)
	}
	return s
}

func (s *IndicatorSeries) active() []float64 {
	return s.points[s.head*s.plots:]
}

// Value returns the cached plot output for a row.
func (s *IndicatorSeries) Value(row, plot int) float64 {
	return s.active()[row*s.plots+plot]
}

// Reset recalculates every row from store.
func (s *IndicatorSeries) Reset(store *Store) {
	n := store.Len()
	if n == 0 {
		s.points, s.head, s.rows = nil, 0, 0
		if s.state > 0 {
			copy(s.prevState, s.initial)
			copy(s.curState, s.initial)
		}
		return
	}
	if s.state == 0 {
		// Every row will be recalculated, so the active prefix can be
		// repositioned without preserving the old rows.
		s.head = historyReserve(n)
		total := (n + s.head) * s.plots
		if cap(s.points) < total {
			s.points = make([]float64, total)
		} else {
			s.points = s.points[:total]
		}
		for index := range n {
			s.row(store, index)
		}
		s.rows = n
		return
	}
	s.head = 0
	total := n * s.plots
	if cap(s.points) < total {
		s.points = make([]float64, total)
	} else {
		s.points = s.points[:total]
	}
	copy(s.curState, s.initial)
	copy(s.prevState, s.initial)
	for index := range n {
		if index == n-1 {
			copy(s.prevState, s.curState)
		}
		values := s.points[index*s.plots : (index+1)*s.plots]
		s.computeRow(store, index, values, s.curState, s.nextState)
		copy(s.curState, s.nextState)
	}
	s.rows = n
}

// Update recalculates the latest row after a tail change or append.
func (s *IndicatorSeries) Update(store *Store) {
	n := store.Len()
	if s.state > 0 {
		switch {
		case n == 0:
			s.Reset(store)
		case n == s.rows:
			index := n - 1
			s.growPoints(n * s.plots)
			values := s.points[index*s.plots : (index+1)*s.plots]
			s.computeRow(store, index, values, s.prevState, s.nextState)
			copy(s.curState, s.nextState)
		case n == s.rows+1:
			index := s.rows
			s.growPoints(n * s.plots)
			copy(s.prevState, s.curState)
			values := s.points[index*s.plots : (index+1)*s.plots]
			s.computeRow(store, index, values, s.prevState, s.nextState)
			copy(s.curState, s.nextState)
			s.rows = n
		default:
			s.Reset(store)
		}
		return
	}
	if n == 0 {
		s.Reset(store)
		return
	}
	index := n - 1
	s.growPoints((index + 1 + s.head) * s.plots)
	s.row(store, index)
	s.rows = n
}

func (s *IndicatorSeries) growPoints(total int) {
	if cap(s.points) < total {
		s.points = slices.Grow(s.points, total-len(s.points))
	}
	s.points = s.points[:total]
}

// Prepend recalculates rows affected by newly inserted history.
func (s *IndicatorSeries) Prepend(store *Store, added int) {
	if s.state > 0 {
		// Recursive indicators depend on the new starting point.
		s.Reset(store)
		return
	}
	if added <= 0 {
		return
	}
	if s.head < added {
		reserve := historyReserve(store.Len())
		head := reserve + added
		next := make([]float64, (reserve+store.Len())*s.plots)
		copy(next[head*s.plots:], s.active())
		s.points, s.head = next, head
	}
	s.head -= added
	for i := 0; i < min(store.Len(), added+s.lookback-1); i++ {
		s.row(store, i)
	}
	s.rows = store.Len()
}

func (s *IndicatorSeries) row(store *Store, index int) {
	values := s.active()[index*s.plots : (index+1)*s.plots]
	s.computeRow(store, index, values, s.initial, nil)
}

func (s *IndicatorSeries) computeRow(store *Store, index int, values, previous, next []float64) {
	for j := range values {
		values[j] = math.NaN()
	}
	for j := range next {
		next[j] = math.NaN()
	}
	s.calculate(IndicatorInput{store: store, end: index + 1, maxBars: s.lookback, state: previous}, values, next)
	sanitizeIndicator(values)
	sanitizeIndicator(next)
}

func sanitizeIndicator(values []float64) {
	for j := range values {
		if !Finite(values[j]) || math.Abs(values[j]) > 1e200 {
			values[j] = math.NaN()
		}
	}
}
