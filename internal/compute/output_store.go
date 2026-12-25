// Package compute implements the synchronous indicator DAG, 2-row tail
// checkpoints, and 2-level extreme-value output pyramids.
package compute

import (
	"math"
	"slices"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
)

const (
	outChunkShift = data.ChunkShift // 12 -> 4096 rows/chunk
	outChunkSize  = data.ChunkSize  // 4096
	outChunkMask  = data.ChunkMask  // 4095

	outAggL0Shift = 8                           // 256 rows per L0 node
	outAggL0Size  = 1 << outAggL0Shift          // 256
	outAggL0Count = outChunkSize / outAggL0Size // 16 nodes/chunk
)

// OutputAggNode summarizes a contiguous slice of one output column inside a chunk (24 B).
type OutputAggNode struct {
	Min    float64
	Max    float64
	MinPos uint16
	MaxPos uint16
	HasNaN bool
	Valid  bool
}

// OutputSummary holds aggregated statistics for one output column over [from, to).
type OutputSummary struct {
	Min      float64
	Max      float64
	MinIndex int
	MaxIndex int
	HasNaN   bool
	Valid    bool
}

// OutputBucket holds extreme-value decimation stats for one panoramic bucket.
type OutputBucket struct {
	From     int
	To       int
	Min      float64
	Max      float64
	MinIndex int
	MaxIndex int
	HasNaN   bool
	Valid    bool
}

type outputColumn struct {
	vals []float64
	l0   [outAggL0Count]OutputAggNode
	l1   OutputAggNode
}

type outputChunk struct {
	start int
	end   int
	cols  []outputColumn
}

func newOutputChunk(plots, size int) *outputChunk {
	cols := make([]outputColumn, plots)
	for p := range plots {
		vals := make([]float64, size)
		fillNaN(vals)
		cols[p].vals = vals
	}
	return &outputChunk{cols: cols}
}

func fillNaN(s []float64) {
	nan := math.NaN()
	for i := range s {
		s[i] = nan
	}
}

func (c *outputChunk) grow(minSize int) {
	if len(c.cols) == 0 {
		return
	}
	cur := len(c.cols[0].vals)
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
	if next > outChunkSize {
		next = outChunkSize
	}
	for p := range c.cols {
		dst := make([]float64, next)
		copy(dst, c.cols[p].vals)
		fillNaN(dst[cur:])
		c.cols[p].vals = dst
	}
}

func mergeOutNode(a, b OutputAggNode) OutputAggNode {
	hasNaN := a.HasNaN || b.HasNaN
	if !a.Valid {
		b.HasNaN = hasNaN
		return b
	}
	if !b.Valid {
		a.HasNaN = hasNaN
		return a
	}
	if b.Min < a.Min {
		a.Min = b.Min
		a.MinPos = b.MinPos
	}
	if b.Max > a.Max {
		a.Max = b.Max
		a.MaxPos = b.MaxPos
	}
	a.HasNaN = hasNaN
	return a
}

func mergeOutSummary(dst *OutputSummary, node OutputAggNode, chunkLogicalBase int) {
	dst.HasNaN = dst.HasNaN || node.HasNaN
	if !node.Valid {
		return
	}
	minIdx := chunkLogicalBase + int(node.MinPos)
	maxIdx := chunkLogicalBase + int(node.MaxPos)
	if !dst.Valid {
		dst.Min = node.Min
		dst.Max = node.Max
		dst.MinIndex = minIdx
		dst.MaxIndex = maxIdx
		dst.Valid = true
		return
	}
	if node.Min < dst.Min {
		dst.Min = node.Min
		dst.MinIndex = minIdx
	}
	if node.Max > dst.Max {
		dst.Max = node.Max
		dst.MaxIndex = maxIdx
	}
}

func scanOutAgg(vals []float64, lo, hi int) OutputAggNode {
	// Find the first finite value once. Interior finite values then need
	// no repeated validity check; infinities and NaN still mark a gap.
	var node OutputAggNode
	for p := lo; p < hi; p++ {
		v := vals[p]
		if v >= -math.MaxFloat64 && v <= math.MaxFloat64 {
			node.Min, node.Max = v, v
			node.MinPos, node.MaxPos = uint16(p), uint16(p)
			node.Valid = true
			lo = p + 1
			break
		}
		node.HasNaN = true
	}
	if !node.Valid {
		return node
	}
	minV, maxV := node.Min, node.Max
	minPos, maxPos := node.MinPos, node.MaxPos
	hasGap := node.HasNaN
	for i, v := range vals[lo:hi] {
		if v < minV {
			if v >= -math.MaxFloat64 {
				minV, minPos = v, uint16(lo+i)
			} else {
				hasGap = true
			}
		} else if v > maxV {
			if v <= math.MaxFloat64 {
				maxV, maxPos = v, uint16(lo+i)
			} else {
				hasGap = true
			}
		} else if math.IsNaN(v) {
			hasGap = true
		}
	}
	node.Min, node.Max = minV, maxV
	node.MinPos, node.MaxPos = minPos, maxPos
	node.HasNaN = hasGap
	return node
}

func (c *outputChunk) rebuildL0(plot, g int) {
	lo := max(c.start, g<<outAggL0Shift)
	hi := min(c.end, (g+1)<<outAggL0Shift)
	col := &c.cols[plot]
	if lo >= hi {
		col.l0[g] = OutputAggNode{}
		return
	}
	col.l0[g] = scanOutAgg(col.vals, lo, hi)
}

func (c *outputChunk) rebuildL1(plot int) {
	col := &c.cols[plot]
	var acc OutputAggNode
	for g := range outAggL0Count {
		acc = mergeOutNode(acc, col.l0[g])
	}
	col.l1 = acc
}

func (c *outputChunk) rebuildAggAt(off int) {
	g := off >> outAggL0Shift
	for p := range c.cols {
		c.rebuildL0(p, g)
		c.rebuildL1(p)
	}
}

func (c *outputChunk) rebuildAggRange(lo, hi int) {
	if lo >= hi {
		return
	}
	gFirst := lo >> outAggL0Shift
	gLast := (hi - 1) >> outAggL0Shift
	for p := range c.cols {
		for g := gFirst; g <= gLast; g++ {
			c.rebuildL0(p, g)
		}
		c.rebuildL1(p)
	}
}

func (c *outputChunk) rebuildAllAgg() {
	for p := range c.cols {
		clear(c.cols[p].l0[:])
		c.cols[p].l1 = OutputAggNode{}
	}
	if c.start < c.end {
		c.rebuildAggRange(c.start, c.end)
	}
}

// OutputStore stores multi-column indicator values in independent 4096-row
// chunks with a 2-level (256 / 4096) extreme-value pyramid per column.
type OutputStore struct {
	plots  int
	chunks []*outputChunk
	count  int

	writeChunk         *outputChunk
	writeFrom, writeTo int
}

// NewOutputStore creates an empty OutputStore with the given number of output plots.
func NewOutputStore(plots int) *OutputStore {
	return &OutputStore{plots: plots}
}

// Plots returns the number of output columns.
func (s *OutputStore) Plots() int { return s.plots }

// Len returns the number of rows currently stored.
func (s *OutputStore) Len() int { return s.count }

// Clear releases all chunk memory (used when a DAG node goes dormant).
func (s *OutputStore) Clear() {
	s.chunks = nil
	s.count = 0
	s.writeChunk = nil
	s.writeFrom, s.writeTo = 0, 0
}

func (s *OutputStore) locate(row int) (*outputChunk, int) {
	phys := row + s.chunks[0].start
	return s.chunks[phys>>outChunkShift], phys & outChunkMask
}

// Value returns the stored float64 at (row, plot), or NaN if out of bounds.
func (s *OutputStore) Value(row, plot int) float64 {
	if row < 0 || row >= s.count || plot < 0 || plot >= s.plots {
		return math.NaN()
	}
	c, off := s.locate(row)
	return c.cols[plot].vals[off]
}

// Set writes v at (row, plot). Call RebuildAggAt or RebuildAggRange after writes.
func (s *OutputStore) Set(row, plot int, v float64) {
	if s.writeChunk == nil || row < s.writeFrom || row >= s.writeTo {
		c, off := s.locate(row)
		s.writeChunk = c
		s.writeFrom = row - off
		s.writeTo = s.writeFrom + c.end
	}
	s.writeChunk.cols[plot].vals[row-s.writeFrom] = v
}

// ClearRow sets all plot columns at row to NaN.
func (s *OutputStore) ClearRow(row int) {
	c, off := s.locate(row)
	nan := math.NaN()
	for p := range c.cols {
		c.cols[p].vals[off] = nan
	}
}

// Reset resizes s to n rows filled with NaN.
func (s *OutputStore) Reset(n int) { s.reset(n, true) }

// reset reuses columns, initializing missing values for all partial-writing
// kernels. Only fully-writing, internally audited kernels can omit that pass.
func (s *OutputStore) reset(n int, initNaN bool) {
	s.writeChunk = nil
	s.writeFrom, s.writeTo = 0, 0
	if n <= 0 {
		s.Clear()
		return
	}
	nChunks := (n + outChunkSize - 1) / outChunkSize
	if len(s.chunks) > nChunks {
		clear(s.chunks[nChunks:])
	}
	chunks := slices.Grow(s.chunks[:0], nChunks)[:nChunks]
	for i := range nChunks {
		count := min(outChunkSize, n-i*outChunkSize)
		size := outChunkSize
		if nChunks == 1 {
			size = count
		}
		c := chunks[i]
		if c == nil {
			c = newOutputChunk(s.plots, size)
		} else {
			if len(c.cols[0].vals) < size {
				c.grow(size)
			}
			if initNaN {
				for j := range c.cols {
					fillNaN(c.cols[j].vals[:count])
				}
			}
		}
		c.start, c.end = 0, count
		for j := range c.cols {
			clear(c.cols[j].l0[:])
			c.cols[j].l1 = OutputAggNode{}
		}
		chunks[i] = c
	}
	s.chunks, s.count = chunks, n
}

// replaceTailAgg keeps preexisting NaN semantics and first-extremum ordering.
// If replacing an extreme with a smaller range might invalidate its index,
// or finite/missing status changes, fall back to the exact local scan.
func (s *OutputStore) replaceTailAgg(row int, old []float64) {
	c, off := s.locate(row)
	g := off >> outAggL0Shift
	for p := range c.cols {
		col := &c.cols[p]
		v := col.vals[off]
		prev := old[p]
		can := func(a OutputAggNode) bool {
			return data.Finite(prev) && data.Finite(v) && a.Valid && !(int(a.MinPos) == off && v > prev) && !(int(a.MaxPos) == off && v < prev)
		}
		adjust := func(a *OutputAggNode) {
			if v < a.Min {
				a.Min, a.MinPos = v, uint16(off)
			}
			if v > a.Max {
				a.Max, a.MaxPos = v, uint16(off)
			}
		}
		if can(col.l0[g]) && can(col.l1) {
			adjust(&col.l0[g])
			adjust(&col.l1)
		} else {
			c.rebuildL0(p, g)
			c.rebuildL1(p)
		}
	}
}

// PrependGrow inserts added NaN rows before logical index 0 without copying existing full chunks.
func (s *OutputStore) PrependGrow(added int) {
	s.writeChunk = nil
	s.writeFrom, s.writeTo = 0, 0
	if added <= 0 {
		return
	}
	if s.count == 0 {
		s.Reset(added)
		return
	}
	if len(s.chunks) == 1 && s.chunks[0].end < outChunkSize {
		s.prependSingle(added)
	} else {
		s.prependRightAligned(added)
	}
	s.count += added
}

func (s *OutputStore) prependSingle(added int) {
	c := s.chunks[0]
	if added <= c.start {
		newStart := c.start - added
		for p := range c.cols {
			fillNaN(c.cols[p].vals[newStart:c.start])
		}
		c.start = newStart
		return
	}

	oldCount := c.end - c.start
	total := oldCount + added
	if total <= outChunkSize {
		nc := newOutputChunk(s.plots, outChunkSize)
		newEnd := outChunkSize
		if total <= outChunkSize-256 {
			newEnd = outChunkSize - 256
		}
		newStart := newEnd - total
		nc.start = newStart
		nc.end = newEnd
		for p := range c.cols {
			copy(nc.cols[p].vals[newStart+added:], c.cols[p].vals[c.start:c.end])
		}
		nc.rebuildAllAgg()
		s.chunks[0] = nc
		return
	}

	tail := c
	if len(tail.cols) > 0 && len(tail.cols[0].vals) < outChunkSize {
		tail.grow(outChunkSize)
	}
	if tail.start > 0 {
		for p := range tail.cols {
			copy(tail.cols[p].vals[0:oldCount], tail.cols[p].vals[tail.start:tail.end])
			fillNaN(tail.cols[p].vals[oldCount:])
		}
		tail.start = 0
		tail.end = oldCount
		tail.rebuildAllAgg()
	}
	prefix := buildRightAlignedOutputChunks(s.plots, added)
	next := make([]*outputChunk, 0, len(prefix)+1)
	next = append(next, prefix...)
	next = append(next, tail)
	s.chunks = next
}

func (s *OutputStore) prependRightAligned(added int) {
	first := s.chunks[0]
	rem := added
	if first.start > 0 {
		fill := min(rem, first.start)
		newStart := first.start - fill
		for p := range first.cols {
			fillNaN(first.cols[p].vals[newStart:first.start])
		}
		first.start = newStart
		rem -= fill
	}
	if rem == 0 {
		return
	}
	prefix := buildRightAlignedOutputChunks(s.plots, rem)
	next := make([]*outputChunk, 0, len(prefix)+len(s.chunks))
	next = append(next, prefix...)
	next = append(next, s.chunks...)
	s.chunks = next
}

func buildRightAlignedOutputChunks(plots, n int) []*outputChunk {
	nChunks := (n + outChunkSize - 1) / outChunkSize
	out := make([]*outputChunk, nChunks)
	rem := n
	for ci := nChunks - 1; ci >= 0; ci-- {
		take := min(outChunkSize, rem)
		c := newOutputChunk(plots, outChunkSize)
		c.start = outChunkSize - take
		c.end = outChunkSize
		out[ci] = c
		rem -= take
	}
	return out
}

// AppendRow appends one NaN row at the tail in O(1) amortized time.
func (s *OutputStore) AppendRow() {
	s.writeChunk = nil
	s.writeFrom, s.writeTo = 0, 0
	if s.count == 0 {
		s.Reset(1)
		return
	}
	last := s.chunks[len(s.chunks)-1]
	if last.end < outChunkSize {
		if len(last.cols) > 0 && last.end == len(last.cols[0].vals) {
			last.grow(last.end + 1)
		}
		nan := math.NaN()
		for p := range last.cols {
			last.cols[p].vals[last.end] = nan
		}
		last.end++
		s.count++
		return
	}
	nc := newOutputChunk(s.plots, outChunkSize)
	nc.start = 0
	nc.end = 1
	s.chunks = append(s.chunks, nc)
	s.count++
}

// RebuildAggAt refreshes the pyramid nodes covering logical row.
func (s *OutputStore) RebuildAggAt(row int) {
	if row < 0 || row >= s.count {
		return
	}
	c, off := s.locate(row)
	c.rebuildAggAt(off)
}

// RebuildAggRange refreshes pyramid nodes covering half-open logical range [from, to).
func (s *OutputStore) RebuildAggRange(from, to int) {
	if from < 0 {
		from = 0
	}
	if to > s.count {
		to = s.count
	}
	if from >= to {
		return
	}
	baseStart := s.chunks[0].start
	pFrom := from + baseStart
	pTo := to + baseStart
	cFirst := pFrom >> outChunkShift
	cLast := (pTo - 1) >> outChunkShift
	for ci := cFirst; ci <= cLast; ci++ {
		ch := s.chunks[ci]
		lo := ch.start
		if ci == cFirst {
			lo = pFrom & outChunkMask
		}
		hi := ch.end
		if ci == cLast {
			hi = ((pTo - 1) & outChunkMask) + 1
		}
		ch.rebuildAggRange(lo, hi)
	}
}

// RebuildAllAgg rebuilds every chunk's 2-level pyramid.
func (s *OutputStore) RebuildAllAgg() {
	for _, ch := range s.chunks {
		ch.rebuildAllAgg()
	}
}

func mergeOutRaw(dst *OutputSummary, col *outputColumn, lo, hi, chunkLogicalBase int) {
	if lo >= hi {
		return
	}
	mergeOutSummary(dst, scanOutAgg(col.vals, lo, hi), chunkLogicalBase)
}

func mergeOutChunkRange(dst *OutputSummary, ch *outputChunk, plot, lo, hi, chunkLogicalBase int) {
	col := &ch.cols[plot]
	if lo == ch.start && hi == ch.end {
		mergeOutSummary(dst, col.l1, chunkLogicalBase)
		return
	}
	gFirst := lo >> outAggL0Shift
	gLast := (hi - 1) >> outAggL0Shift
	for g := gFirst; g <= gLast; g++ {
		gStart := max(ch.start, g<<outAggL0Shift)
		gEnd := min(ch.end, (g+1)<<outAggL0Shift)
		rawLo := max(lo, gStart)
		rawHi := min(hi, gEnd)
		if rawLo >= rawHi {
			continue
		}
		if rawLo == gStart && rawHi == gEnd {
			mergeOutSummary(dst, col.l0[g], chunkLogicalBase)
		} else {
			mergeOutRaw(dst, col, rawLo, rawHi, chunkLogicalBase)
		}
	}
}

// RangeAgg summarizes plot values over half-open logical range [from, to).
func (s *OutputStore) RangeAgg(plot, from, to int) OutputSummary {
	if plot < 0 || plot >= s.plots {
		return OutputSummary{}
	}
	if from < 0 {
		from = 0
	}
	if to > s.count {
		to = s.count
	}
	if from >= to {
		return OutputSummary{}
	}
	baseStart := s.chunks[0].start
	pFrom := from + baseStart
	pTo := to + baseStart
	cFirst := pFrom >> outChunkShift
	cLast := (pTo - 1) >> outChunkShift
	var out OutputSummary
	for ci := cFirst; ci <= cLast; ci++ {
		ch := s.chunks[ci]
		lo := ch.start
		if ci == cFirst {
			lo = pFrom & outChunkMask
		}
		hi := ch.end
		if ci == cLast {
			hi = ((pTo - 1) & outChunkMask) + 1
		}
		chunkLogicalBase := (ci << outChunkShift) - baseStart
		mergeOutChunkRange(&out, ch, plot, lo, hi, chunkLogicalBase)
	}
	return out
}

// QueryM4Into compresses plot [from, to) into at most maxBuckets M4 buckets in dst.
func (s *OutputStore) QueryM4Into(plot, from, to, maxBuckets int, dst []OutputBucket) []OutputBucket {
	dst = dst[:0]
	if maxBuckets <= 0 || plot < 0 || plot >= s.plots {
		return dst
	}
	if from < 0 {
		from = 0
	}
	if to > s.count {
		to = s.count
	}
	n := to - from
	if n <= 0 {
		return dst
	}
	buckets := min(n, maxBuckets)
	if cap(dst) < buckets {
		dst = make([]OutputBucket, 0, buckets)
	}
	baseStart := s.chunks[0].start
	alignL0 := n/buckets >= outAggL0Size
	bFrom := from
	for k := range buckets {
		var bTo int
		if k == buckets-1 {
			bTo = to
		} else {
			rawTo := from + ((k+1)*n)/buckets
			if alignL0 {
				// Snap interior bucket boundary to the nearest 256-row L0 block so
				// RangeAgg reads L0 pyramid nodes directly instead of scanning partial edges.
				phys := rawTo + baseStart
				snapped := ((phys + outAggL0Size/2) &^ (outAggL0Size - 1)) - baseStart
				if snapped > bFrom && snapped < to {
					rawTo = snapped
				}
			}
			bTo = rawTo
		}
		if bFrom >= bTo {
			continue
		}
		sum := s.RangeAgg(plot, bFrom, bTo)
		dst = append(dst, OutputBucket{
			From:     bFrom,
			To:       bTo,
			Min:      sum.Min,
			Max:      sum.Max,
			MinIndex: sum.MinIndex,
			MaxIndex: sum.MaxIndex,
			HasNaN:   sum.HasNaN,
			Valid:    sum.Valid,
		})
		bFrom = bTo
	}
	return dst
}
