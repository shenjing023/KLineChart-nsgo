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
}

// NewIndicatorSeries creates an empty series for a definition.
func NewIndicatorSeries(plots, state, lookback int, calculate Calculator) *IndicatorSeries {
	s := &IndicatorSeries{plots: plots, state: state, lookback: lookback, calculate: calculate, initial: make([]float64, state)}
	for i := range s.initial {
		s.initial[i] = math.NaN()
	}
	return s
}

func (s *IndicatorSeries) active() []float64 {
	return s.points[s.head*(s.plots+s.state):]
}

// Value returns the cached plot output for a row.
func (s *IndicatorSeries) Value(row, plot int) float64 {
	return s.active()[row*(s.plots+s.state)+plot]
}

// Reset recalculates every row from store.
func (s *IndicatorSeries) Reset(store *Store) {
	stride := s.plots + s.state
	n := store.Len() * stride
	if n == 0 {
		s.points, s.head = nil, 0
		return
	}
	if s.state == 0 {
		// Every row will be recalculated, so the active prefix can be
		// repositioned without preserving the old rows.
		s.head = historyReserve(store.Len())
		n += s.head * stride
	} else {
		s.head = 0
	}
	if cap(s.points) < n {
		spare := 0
		if s.state > 0 {
			// Prepending still recalculates recursive values from their
			// new seed. Keep modest room to avoid allocating a second
			// full series when the next history page is small.
			spare = min(1024, max(128, store.Len()/16)) * stride
		}
		s.points = make([]float64, n, n+spare)
	} else {
		s.points = s.points[:n]
	}
	for index := range store.Len() {
		s.row(store, index)
	}
}

// Update recalculates the latest row after a tail change or append.
func (s *IndicatorSeries) Update(store *Store) {
	i := store.Len() - 1
	stride := s.plots + s.state
	n := (i + 1 + s.head) * stride
	s.points = slices.Grow(s.points, n-len(s.points))[:n]
	s.row(store, i)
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
}

func (s *IndicatorSeries) row(store *Store, index int) {
	stride := s.plots + s.state
	start, end := index*stride, (index+1)*stride
	p := s.active()
	previous := s.initial
	if index > 0 {
		previous = p[start-s.state : start : start]
	}
	for j := start; j < end; j++ {
		p[j] = math.NaN()
	}
	values, state := p[start:start+s.plots:start+s.plots], p[start+s.plots:end:end]
	s.calculate(IndicatorInput{store: store, end: index + 1, maxBars: s.lookback, state: previous}, values, state)
	for j := range values {
		if !Finite(values[j]) || math.Abs(values[j]) > 1e200 {
			values[j] = math.NaN()
		}
	}
	for j := range state {
		if !Finite(state[j]) || math.Abs(state[j]) > 1e200 {
			state[j] = math.NaN()
		}
	}
}
