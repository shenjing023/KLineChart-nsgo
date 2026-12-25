// Package data provides Chunked SoA OHLCV storage, per-chunk aggregate pyramids, and LOD sampling.
package data

import (
	"errors"
	"math"
	"runtime"
	"slices"
	"sync"

	"github.com/shenjing023/KLineChart-nsgo/model"
)

const (
	// ChunkShift is log2(ChunkSize).
	ChunkShift = 12
	// ChunkSize is the strict capacity of internal chunks (4096 bars).
	ChunkSize = 1 << ChunkShift
	// ChunkMask masks the within-chunk bar offset.
	ChunkMask = ChunkSize - 1

	// AggL0Shift is log2(AggL0Size).
	AggL0Shift = 6
	// AggL0Size is the number of bars per level-0 aggregate node.
	AggL0Size = 1 << AggL0Shift
	// AggL1Shift is log2(AggL1Size).
	AggL1Shift = 9
	// AggL1Size is the number of bars per level-1 aggregate node.
	AggL1Size = 1 << AggL1Shift

	// MaxMagnitude caps OHLCV numeric magnitudes to prevent overflow in scales and indicators.
	MaxMagnitude = 1e100

	// singleChunkTailReserve leaves room for O(1) appends when promoting a small single chunk.
	singleChunkTailReserve = 256
)

var (
	// ErrInvalidBar reports non-finite, out-of-range, or inconsistent OHLCV fields.
	ErrInvalidBar = errors.New("invalid OHLCV bar")
	// ErrBarOrder reports non-increasing or overlapping bar timestamps.
	ErrBarOrder = errors.New("bar timestamps must be strictly increasing")
)

// Bar is one OHLCV bar anchored by its open Unix millisecond timestamp.
type Bar = model.Bar

// Finite reports whether v is neither NaN nor infinite.
func Finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func finiteBounded(v float64) bool {
	return v >= -MaxMagnitude && v <= MaxMagnitude
}

// ValidateBar checks a single bar's numeric invariants.
func ValidateBar(b Bar) error {
	if !finiteBounded(b.Open) || !finiteBounded(b.High) || !finiteBounded(b.Low) ||
		!finiteBounded(b.Close) || !finiteBounded(b.Volume) {
		return ErrInvalidBar
	}
	if b.Volume < 0 || b.High < max(b.Open, b.Close) || b.Low > min(b.Open, b.Close) {
		return ErrInvalidBar
	}
	return nil
}

// Validate checks an entire slice of bars for OHLCV validity and strict timestamp order.
func Validate(bars []Bar) error {
	for i, b := range bars {
		if err := ValidateBar(b); err != nil {
			return err
		}
		if i > 0 && b.Timestamp <= bars[i-1].Timestamp {
			return ErrBarOrder
		}
	}
	return nil
}

// AggNode summarizes a contiguous slice of bars inside one chunk.
type AggNode struct {
	MinLow                   float64
	MaxHigh                  float64
	MaxVolume                float64
	SumVolume                float64
	FirstOpen                float64
	LastClose                float64
	MinClose, MaxClose       float64
	MinCloseOff, MaxCloseOff uint16
	MinPos                   uint16
	MaxPos                   uint16
	Valid                    bool
}

type chunk struct {
	start int
	end   int

	timestamps []int64
	opens      []float64
	highs      []float64
	lows       []float64
	closes     []float64
	volumes    []float64

	l0 [ChunkSize / AggL0Size]AggNode
	l1 [ChunkSize / AggL1Size]AggNode
	l2 AggNode
}

func newChunk(size int) *chunk {
	return &chunk{
		timestamps: make([]int64, size),
		opens:      make([]float64, size),
		highs:      make([]float64, size),
		lows:       make([]float64, size),
		closes:     make([]float64, size),
		volumes:    make([]float64, size),
	}
}

func (c *chunk) setBar(off int, b Bar) {
	c.timestamps[off] = b.Timestamp
	c.opens[off] = b.Open
	c.highs[off] = b.High
	c.lows[off] = b.Low
	c.closes[off] = b.Close
	c.volumes[off] = b.Volume
}

func (c *chunk) barAt(off int) Bar {
	return Bar{
		Timestamp: c.timestamps[off],
		Open:      c.opens[off],
		High:      c.highs[off],
		Low:       c.lows[off],
		Close:     c.closes[off],
		Volume:    c.volumes[off],
	}
}

func (c *chunk) writeBars(dstOff int, bars []Bar) {
	for i, b := range bars {
		c.setBar(dstOff+i, b)
	}
}

func (c *chunk) grow(minSize int) {
	cur := len(c.timestamps)
	if minSize <= cur {
		return
	}
	next := cur * 2
	if next < 256 {
		next = 256
	}
	if next < minSize {
		next = minSize
	}
	if next > ChunkSize {
		next = ChunkSize
	}
	growInt64 := func(src []int64) []int64 {
		dst := make([]int64, next)
		copy(dst, src)
		return dst
	}
	growFloat := func(src []float64) []float64 {
		dst := make([]float64, next)
		copy(dst, src)
		return dst
	}
	c.timestamps = growInt64(c.timestamps)
	c.opens = growFloat(c.opens)
	c.highs = growFloat(c.highs)
	c.lows = growFloat(c.lows)
	c.closes = growFloat(c.closes)
	c.volumes = growFloat(c.volumes)
}

// Store holds OHLCV bars in Chunked SoA layout with an embedded 3-level
// aggregate pyramid per chunk.
//
// Invariants:
//   - Empty store: len(chunks) == 0 && count == 0.
//   - Single chunk: 0 <= chunks[0].start < chunks[0].end <= len(timestamps) <= ChunkSize.
//   - Multi chunk: chunks[0].end == ChunkSize, all middle chunks are [0, ChunkSize),
//     and chunks[last].start == 0 && 1 <= chunks[last].end <= ChunkSize.
type Store struct {
	chunks  []*chunk
	count   int
	minTS   []int64
	maxTS   []int64
	rev     uint64
	timeRev uint64
}

// Len returns the total number of stored bars.
func (s *Store) Len() int { return s.count }

// Rev returns the monotonically increasing write revision.
func (s *Store) Rev() uint64 { return s.rev }

// TimeRev changes only when the timestamp-to-index mapping changes.
func (s *Store) TimeRev() uint64 { return s.timeRev }

func (s *Store) locate(i int) (*chunk, int) {
	phys := i + s.chunks[0].start
	return s.chunks[phys>>ChunkShift], phys & ChunkMask
}

// Bar returns the bar at logical index i.
func (s *Store) Bar(i int) Bar {
	c, off := s.locate(i)
	return c.barAt(off)
}

// Timestamp returns the timestamp at logical index i.
func (s *Store) Timestamp(i int) int64 {
	c, off := s.locate(i)
	return c.timestamps[off]
}

// Open returns the open price at logical index i.
func (s *Store) Open(i int) float64 {
	c, off := s.locate(i)
	return c.opens[off]
}

// High returns the high price at logical index i.
func (s *Store) High(i int) float64 {
	c, off := s.locate(i)
	return c.highs[off]
}

// Low returns the low price at logical index i.
func (s *Store) Low(i int) float64 {
	c, off := s.locate(i)
	return c.lows[off]
}

// Close returns the close price at logical index i.
func (s *Store) Close(i int) float64 {
	c, off := s.locate(i)
	return c.closes[off]
}

// Volume returns the volume at logical index i.
func (s *Store) Volume(i int) float64 {
	c, off := s.locate(i)
	return c.volumes[off]
}

// Replace atomically validates and replaces the entire series.
func (s *Store) Replace(bars []Bar) error {
	// No write, reuse, or worker launch until the entire input is valid.
	if err := Validate(bars); err != nil {
		return err
	}
	if len(bars) == 0 {
		s.chunks = nil
		s.count = 0
		s.minTS = nil
		s.maxTS = nil
		s.rev++
		s.timeRev++
		return nil
	}
	nChunks := (len(bars) + ChunkSize - 1) / ChunkSize
	if len(s.chunks) > nChunks {
		clear(s.chunks[nChunks:])
	}
	chunks := slices.Grow(s.chunks[:0], nChunks)[:nChunks]
	build := func(ci int) {
		from := ci * ChunkSize
		to := min(len(bars), from+ChunkSize)
		size := ChunkSize
		if nChunks == 1 {
			size = len(bars)
		}
		c := chunks[ci]
		if c == nil {
			c = newChunk(size)
		} else if len(c.timestamps) < size {
			c.grow(size)
		}
		c.start = 0
		c.end = to - from
		c.writeBars(0, bars[from:to])
		c.rebuildAllAgg()
		chunks[ci] = c
	}
	workers := min(runtime.GOMAXPROCS(0), nChunks)
	if len(bars) >= 16384 && workers > 1 {
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				for ci := w; ci < nChunks; ci += workers {
					build(ci)
				}
			}(w)
		}
		wg.Wait()
	} else {
		for ci := range nChunks {
			build(ci)
		}
	}
	s.chunks = chunks
	s.count = len(bars)
	s.syncChunkBounds()
	s.rev++
	s.timeRev++
	return nil
}

// SameTimeline confirms exact time-axis equality without assuming hash equality
// implies identity. Callers cache the result against both TimeRev values.
func (s *Store) SameTimeline(other *Store) bool {
	if s == other {
		return true
	}
	if other == nil || s.count != other.count {
		return false
	}
	if s.count == 0 {
		return true
	}
	i, j := 0, 0
	a, b := s.chunks[i], other.chunks[j]
	ai, bi := a.start, b.start
	for left := s.count; left > 0; {
		n := min(a.end-ai, b.end-bi)
		if !slices.Equal(a.timestamps[ai:ai+n], b.timestamps[bi:bi+n]) {
			return false
		}
		left -= n
		ai += n
		bi += n
		if left == 0 {
			return true
		}
		if ai == a.end {
			i++
			a = s.chunks[i]
			ai = a.start
		}
		if bi == b.end {
			j++
			b = other.chunks[j]
			bi = b.start
		}
	}
	return true
}

// Prepend atomically validates and inserts an older history page before bar 0.
func (s *Store) Prepend(page []Bar) error {
	if err := Validate(page); err != nil {
		return err
	}
	if len(page) == 0 {
		return nil
	}
	if s.count == 0 {
		return s.Replace(page)
	}
	if page[len(page)-1].Timestamp >= s.Timestamp(0) {
		return ErrBarOrder
	}

	added := len(page)
	if len(s.chunks) == 1 && s.chunks[0].end < ChunkSize {
		s.prependSingleChunk(page)
	} else {
		s.prependRightAligned(page)
	}
	s.count += added
	s.syncChunkBounds()
	s.rev++
	s.timeRev++
	return nil
}

func (s *Store) prependSingleChunk(page []Bar) {
	c := s.chunks[0]
	added := len(page)
	if added <= c.start {
		newStart := c.start - added
		c.writeBars(newStart, page)
		oldStart := c.start
		c.start = newStart
		c.rebuildAggRange(newStart, oldStart)
		return
	}

	oldCount := c.end - c.start
	total := oldCount + added
	if total <= ChunkSize {
		nc := newChunk(ChunkSize)
		newEnd := ChunkSize
		if total <= ChunkSize-singleChunkTailReserve {
			newEnd = ChunkSize - singleChunkTailReserve
		}
		newStart := newEnd - total
		nc.start = newStart
		nc.end = newEnd
		nc.writeBars(newStart, page)
		copy(nc.timestamps[newStart+added:], c.timestamps[c.start:c.end])
		copy(nc.opens[newStart+added:], c.opens[c.start:c.end])
		copy(nc.highs[newStart+added:], c.highs[c.start:c.end])
		copy(nc.lows[newStart+added:], c.lows[c.start:c.end])
		copy(nc.closes[newStart+added:], c.closes[c.start:c.end])
		copy(nc.volumes[newStart+added:], c.volumes[c.start:c.end])
		nc.rebuildAllAgg()
		s.chunks[0] = nc
		return
	}

	// Normalize the existing single chunk to left-aligned [0, oldCount) so it
	// satisfies the tail-chunk invariant, then pack page into right-aligned prefix chunks.
	tail := c
	if len(tail.timestamps) < ChunkSize {
		tail.grow(ChunkSize)
	}
	if tail.start > 0 {
		copy(tail.timestamps[0:oldCount], tail.timestamps[tail.start:tail.end])
		copy(tail.opens[0:oldCount], tail.opens[tail.start:tail.end])
		copy(tail.highs[0:oldCount], tail.highs[tail.start:tail.end])
		copy(tail.lows[0:oldCount], tail.lows[tail.start:tail.end])
		copy(tail.closes[0:oldCount], tail.closes[tail.start:tail.end])
		copy(tail.volumes[0:oldCount], tail.volumes[tail.start:tail.end])
		tail.start = 0
		tail.end = oldCount
		tail.rebuildAllAgg()
	}
	prefix := buildRightAlignedChunks(page)
	next := make([]*chunk, 0, len(prefix)+1)
	next = append(next, prefix...)
	next = append(next, tail)
	s.chunks = next
}

func (s *Store) prependRightAligned(page []Bar) {
	first := s.chunks[0]
	rem := len(page)
	if first.start > 0 {
		fill := min(rem, first.start)
		newStart := first.start - fill
		first.writeBars(newStart, page[rem-fill:rem])
		oldStart := first.start
		first.start = newStart
		first.rebuildAggRange(newStart, oldStart)
		rem -= fill
	}
	if rem == 0 {
		return
	}
	prefix := buildRightAlignedChunks(page[:rem])
	next := make([]*chunk, 0, len(prefix)+len(s.chunks))
	next = append(next, prefix...)
	next = append(next, s.chunks...)
	s.chunks = next
}

// buildRightAlignedChunks packs bars from the back into ChunkSize chunks so that
// every chunk except chunks[0] is full [0, ChunkSize) and chunks[0] ends at ChunkSize.
func buildRightAlignedChunks(bars []Bar) []*chunk {
	nChunks := (len(bars) + ChunkSize - 1) / ChunkSize
	out := make([]*chunk, nChunks)
	end := len(bars)
	for ci := nChunks - 1; ci >= 0; ci-- {
		take := min(ChunkSize, end)
		from := end - take
		c := newChunk(ChunkSize)
		c.start = ChunkSize - take
		c.end = ChunkSize
		c.writeBars(c.start, bars[from:end])
		c.rebuildAllAgg()
		out[ci] = c
		end = from
	}
	return out
}

// Update replaces the latest bar when timestamps match, or appends a newer bar.
// It reports whether the bar was appended and whether any stored value changed.
func (s *Store) Update(b Bar) (appended, changed bool, err error) {
	if err := ValidateBar(b); err != nil {
		return false, false, err
	}
	if s.count == 0 {
		if err := s.Replace([]Bar{b}); err != nil {
			return false, false, err
		}
		return true, true, nil
	}

	last := s.chunks[len(s.chunks)-1]
	lastOff := last.end - 1
	lastTS := last.timestamps[lastOff]
	if b.Timestamp < lastTS {
		return false, false, ErrBarOrder
	}
	if b.Timestamp == lastTS {
		if last.barAt(lastOff) == b {
			return false, false, nil
		}
		last.setBar(lastOff, b)
		last.rebuildAggAt(lastOff)
		s.rev++
		return false, true, nil
	}

	if last.end < ChunkSize {
		if last.end == len(last.timestamps) {
			last.grow(last.end + 1)
		}
		off := last.end
		last.setBar(off, b)
		last.end++
		last.rebuildAggAt(off)
		s.maxTS[len(s.maxTS)-1] = b.Timestamp
		s.count++
		s.rev++
		s.timeRev++
		return true, true, nil
	}

	nc := newChunk(ChunkSize)
	nc.start = 0
	nc.end = 1
	nc.setBar(0, b)
	nc.rebuildAggAt(0)
	s.chunks = append(s.chunks, nc)
	s.minTS = append(s.minTS, b.Timestamp)
	s.maxTS = append(s.maxTS, b.Timestamp)
	s.count++
	s.rev++
	s.timeRev++
	return true, true, nil
}

func (s *Store) syncChunkBounds() {
	if len(s.chunks) == 0 {
		s.minTS = nil
		s.maxTS = nil
		return
	}
	if cap(s.minTS) < len(s.chunks) {
		s.minTS = make([]int64, len(s.chunks))
		s.maxTS = make([]int64, len(s.chunks))
	} else {
		s.minTS = s.minTS[:len(s.chunks)]
		s.maxTS = s.maxTS[:len(s.chunks)]
	}
	for i, c := range s.chunks {
		s.minTS[i] = c.timestamps[c.start]
		s.maxTS[i] = c.timestamps[c.end-1]
	}
}

// Index returns the logical index of the bar with exact timestamp ts.
func (s *Store) Index(ts int64) (int, bool) {
	if s.count == 0 || ts < s.minTS[0] || ts > s.maxTS[len(s.maxTS)-1] {
		return -1, false
	}
	ci, found := slices.BinarySearch(s.maxTS, ts)
	if ci >= len(s.chunks) {
		return -1, false
	}
	c := s.chunks[ci]
	if found {
		return (ci << ChunkShift) + (c.end - 1) - s.chunks[0].start, true
	}
	if ts < s.minTS[ci] {
		return -1, false
	}
	rel, ok := slices.BinarySearch(c.timestamps[c.start:c.end], ts)
	if !ok {
		return -1, false
	}
	return (ci << ChunkShift) + c.start + rel - s.chunks[0].start, true
}

// FloorIndex returns the largest logical index whose timestamp is <= ts.
func (s *Store) FloorIndex(ts int64) (int, bool) {
	if s.count == 0 || ts < s.minTS[0] {
		return -1, false
	}
	if ts >= s.maxTS[len(s.maxTS)-1] {
		return s.count - 1, true
	}
	ci, found := slices.BinarySearch(s.maxTS, ts)
	c := s.chunks[ci]
	if found {
		return (ci << ChunkShift) + (c.end - 1) - s.chunks[0].start, true
	}
	if ts < s.minTS[ci] {
		prev := s.chunks[ci-1]
		return ((ci - 1) << ChunkShift) + (prev.end - 1) - s.chunks[0].start, true
	}
	rel, ok := slices.BinarySearch(c.timestamps[c.start:c.end], ts)
	if !ok {
		rel--
	}
	return (ci << ChunkShift) + c.start + rel - s.chunks[0].start, true
}

// RangeByTime returns the half-open logical index range [from, to) of bars
// with startTS <= Timestamp <= endTS.
func (s *Store) RangeByTime(startTS, endTS int64) (from, to int) {
	if s.count == 0 || endTS < startTS || endTS < s.minTS[0] || startTS > s.maxTS[len(s.maxTS)-1] {
		return 0, 0
	}
	if startTS <= s.minTS[0] {
		from = 0
	} else {
		f, ok := s.FloorIndex(startTS)
		switch {
		case !ok:
			from = 0
		case s.Timestamp(f) < startTS:
			from = f + 1
		default:
			from = f
		}
	}
	t, ok := s.FloorIndex(endTS)
	if !ok {
		return 0, 0
	}
	to = t + 1
	if from >= to {
		return 0, 0
	}
	return from, to
}

// ReadBlock returns the contiguous column slices starting at logical row i and
// ending at that physical chunk boundary. Borrowed slices are strictly read-only
// and valid only until the next Store mutation (internal compute/scene use).
type ReadBlock struct {
	Timestamps                     []int64
	Open, High, Low, Close, Volume []float64
}

// ReadBlock returns a borrowed read-only suffix of the physical chunk at i.
func (s *Store) ReadBlock(i int) ReadBlock {
	if i < 0 || i >= s.count {
		return ReadBlock{}
	}
	c, off := s.locate(i)
	return ReadBlock{c.timestamps[off:c.end], c.opens[off:c.end], c.highs[off:c.end], c.lows[off:c.end], c.closes[off:c.end], c.volumes[off:c.end]}
}
