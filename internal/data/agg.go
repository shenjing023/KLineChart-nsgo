package data

// RangeSummary holds aggregated OHLCV statistics over a contiguous logical range.
type RangeSummary struct {
	MinLow                       float64
	MaxHigh                      float64
	MaxVolume                    float64
	SumVolume                    float64
	FirstOpen                    float64
	LastClose                    float64
	MinClose, MaxClose           float64
	MinCloseIndex, MaxCloseIndex int
	MinIndex                     int
	MaxIndex                     int
	Valid                        bool
}

func mergeAggNode(a, b AggNode) AggNode {
	if !a.Valid {
		return b
	}
	if !b.Valid {
		return a
	}
	if b.MinLow < a.MinLow {
		a.MinLow = b.MinLow
		a.MinPos = b.MinPos
	}
	if b.MaxHigh > a.MaxHigh {
		a.MaxHigh = b.MaxHigh
		a.MaxPos = b.MaxPos
	}
	if b.MinClose < a.MinClose {
		a.MinClose = b.MinClose
		a.MinCloseOff = b.MinCloseOff
	}
	if b.MaxClose > a.MaxClose {
		a.MaxClose = b.MaxClose
		a.MaxCloseOff = b.MaxCloseOff
	}
	if b.MaxVolume > a.MaxVolume {
		a.MaxVolume = b.MaxVolume
	}
	a.SumVolume += b.SumVolume
	a.LastClose = b.LastClose
	return a
}

func mergeSummaryNode(dst *RangeSummary, node AggNode, chunkLogicalBase int) {
	if !node.Valid {
		return
	}
	minIdx := chunkLogicalBase + int(node.MinPos)
	maxIdx := chunkLogicalBase + int(node.MaxPos)
	if !dst.Valid {
		dst.MinLow = node.MinLow
		dst.MaxHigh = node.MaxHigh
		dst.MaxVolume = node.MaxVolume
		dst.SumVolume = node.SumVolume
		dst.FirstOpen = node.FirstOpen
		dst.LastClose = node.LastClose
		dst.MinClose, dst.MaxClose = node.MinClose, node.MaxClose
		dst.MinCloseIndex, dst.MaxCloseIndex = chunkLogicalBase+int(node.MinCloseOff), chunkLogicalBase+int(node.MaxCloseOff)
		dst.MinIndex = minIdx
		dst.MaxIndex = maxIdx
		dst.Valid = true
		return
	}
	if node.MinLow < dst.MinLow {
		dst.MinLow = node.MinLow
		dst.MinIndex = minIdx
	}
	if node.MaxHigh > dst.MaxHigh {
		dst.MaxHigh = node.MaxHigh
		dst.MaxIndex = maxIdx
	}
	if node.MinClose < dst.MinClose {
		dst.MinClose = node.MinClose
		dst.MinCloseIndex = chunkLogicalBase + int(node.MinCloseOff)
	}
	if node.MaxClose > dst.MaxClose {
		dst.MaxClose = node.MaxClose
		dst.MaxCloseIndex = chunkLogicalBase + int(node.MaxCloseOff)
	}
	if node.MaxVolume > dst.MaxVolume {
		dst.MaxVolume = node.MaxVolume
	}
	dst.SumVolume += node.SumVolume
	dst.LastClose = node.LastClose
}

func scanChunkAgg(c *chunk, lo, hi int) AggNode {
	if lo >= hi {
		return AggNode{}
	}
	minLow := c.lows[lo]
	maxHigh := c.highs[lo]
	maxVol := c.volumes[lo]
	sumVol := c.volumes[lo]
	minPos := uint16(lo)
	maxPos := uint16(lo)
	minClose, maxClose := c.closes[lo], c.closes[lo]
	minCloseOff, maxCloseOff := uint16(lo), uint16(lo)
	for p := lo + 1; p < hi; p++ {
		if l := c.lows[p]; l < minLow {
			minLow = l
			minPos = uint16(p)
		}
		if h := c.highs[p]; h > maxHigh {
			maxHigh = h
			maxPos = uint16(p)
		}
		cv := c.closes[p]
		if cv < minClose {
			minClose, minCloseOff = cv, uint16(p)
		}
		if cv > maxClose {
			maxClose, maxCloseOff = cv, uint16(p)
		}
		v := c.volumes[p]
		if v > maxVol {
			maxVol = v
		}
		sumVol += v
	}
	return AggNode{
		MinLow:    minLow,
		MaxHigh:   maxHigh,
		MaxVolume: maxVol,
		SumVolume: sumVol,
		FirstOpen: c.opens[lo],
		LastClose: c.closes[hi-1],
		MinClose:  minClose, MaxClose: maxClose, MinCloseOff: minCloseOff, MaxCloseOff: maxCloseOff,
		MinPos: minPos,
		MaxPos: maxPos,
		Valid:  true,
	}
}

// replaceValidated fuses column transposition and L0 aggregation after
// Store.Replace has validated the entire input. No source or chunk is
// published until all builders have completed.
func (c *chunk) replaceValidated(bars []Bar) {
	c.start, c.end = 0, len(bars)
	groups := (len(bars) + AggL0Size - 1) >> AggL0Shift
	for g := range groups {
		lo, hi := g<<AggL0Shift, min(len(bars), (g+1)<<AggL0Shift)
		b := bars[lo]
		c.setBar(lo, b)
		node := AggNode{MinLow: b.Low, MaxHigh: b.High, MaxVolume: b.Volume, SumVolume: b.Volume, FirstOpen: b.Open, LastClose: b.Close, MinClose: b.Close, MaxClose: b.Close, MinPos: uint16(lo), MaxPos: uint16(lo), MinCloseOff: uint16(lo), MaxCloseOff: uint16(lo), Valid: true}
		for i, b := range bars[lo+1 : hi] {
			pos := lo + 1 + i
			c.setBar(pos, b)
			if b.Low < node.MinLow {
				node.MinLow, node.MinPos = b.Low, uint16(pos)
			}
			if b.High > node.MaxHigh {
				node.MaxHigh, node.MaxPos = b.High, uint16(pos)
			}
			if b.Close < node.MinClose {
				node.MinClose, node.MinCloseOff = b.Close, uint16(pos)
			}
			if b.Close > node.MaxClose {
				node.MaxClose, node.MaxCloseOff = b.Close, uint16(pos)
			}
			if b.Volume > node.MaxVolume {
				node.MaxVolume = b.Volume
			}
			node.SumVolume += b.Volume
			node.LastClose = b.Close
		}
		c.l0[g] = node
	}
	clear(c.l0[groups:])
	blocks := (groups + 7) >> 3
	for b := range blocks {
		c.rebuildL1(b)
	}
	clear(c.l1[blocks:])
	c.rebuildL2()
}

func (c *chunk) rebuildL0(g int) {
	lo := max(c.start, g<<AggL0Shift)
	hi := min(c.end, (g+1)<<AggL0Shift)
	c.l0[g] = scanChunkAgg(c, lo, hi)
}

func (c *chunk) rebuildL1(b int) {
	var acc AggNode
	base := b << 3
	for k := range 8 {
		acc = mergeAggNode(acc, c.l0[base+k])
	}
	c.l1[b] = acc
}

func (c *chunk) rebuildL2() {
	var acc AggNode
	for b := range len(c.l1) {
		acc = mergeAggNode(acc, c.l1[b])
	}
	c.l2 = acc
}

func (c *chunk) rebuildAggAt(off int) {
	g := off >> AggL0Shift
	b := off >> AggL1Shift
	c.rebuildL0(g)
	c.rebuildL1(b)
	c.rebuildL2()
}

func (c *chunk) rebuildAggRange(lo, hi int) {
	if lo >= hi {
		return
	}
	gFirst := lo >> AggL0Shift
	gLast := (hi - 1) >> AggL0Shift
	for g := gFirst; g <= gLast; g++ {
		c.rebuildL0(g)
	}
	bFirst := lo >> AggL1Shift
	bLast := (hi - 1) >> AggL1Shift
	for b := bFirst; b <= bLast; b++ {
		c.rebuildL1(b)
	}
	c.rebuildL2()
}

func (c *chunk) rebuildAllAgg() {
	clear(c.l0[:])
	clear(c.l1[:])
	c.l2 = AggNode{}
	if c.start >= c.end {
		return
	}
	c.rebuildAggRange(c.start, c.end)
}

func mergeChunkRaw(dst *RangeSummary, c *chunk, lo, hi, chunkLogicalBase int) {
	mergeSummaryNode(dst, scanChunkAgg(c, lo, hi), chunkLogicalBase)
}

func mergeChunkRange(dst *RangeSummary, c *chunk, lo, hi, chunkLogicalBase int) {
	if lo == c.start && hi == c.end {
		mergeSummaryNode(dst, c.l2, chunkLogicalBase)
		return
	}
	bFirst := lo >> AggL1Shift
	bLast := (hi - 1) >> AggL1Shift
	for b := bFirst; b <= bLast; b++ {
		bStart := max(c.start, b<<AggL1Shift)
		bEnd := min(c.end, (b+1)<<AggL1Shift)
		subLo := max(lo, bStart)
		subHi := min(hi, bEnd)
		if subLo >= subHi {
			continue
		}
		if subLo == bStart && subHi == bEnd {
			mergeSummaryNode(dst, c.l1[b], chunkLogicalBase)
			continue
		}
		gFirst := subLo >> AggL0Shift
		gLast := (subHi - 1) >> AggL0Shift
		for g := gFirst; g <= gLast; g++ {
			gStart := max(c.start, g<<AggL0Shift)
			gEnd := min(c.end, (g+1)<<AggL0Shift)
			rawLo := max(subLo, gStart)
			rawHi := min(subHi, gEnd)
			if rawLo >= rawHi {
				continue
			}
			if rawLo == gStart && rawHi == gEnd {
				mergeSummaryNode(dst, c.l0[g], chunkLogicalBase)
			} else {
				mergeChunkRaw(dst, c, rawLo, rawHi, chunkLogicalBase)
			}
		}
	}
}

// RangeAgg summarizes bars in half-open logical range [from, to).
// Spanning B full chunks takes O(B) time by reading chunk-level summaries.
func (s *Store) RangeAgg(from, to int) RangeSummary {
	if from < 0 {
		from = 0
	}
	if to > s.count {
		to = s.count
	}
	if from >= to {
		return RangeSummary{}
	}
	baseStart := s.chunks[0].start
	pFrom := from + baseStart
	pTo := to + baseStart
	cFirst := pFrom >> ChunkShift
	cLast := (pTo - 1) >> ChunkShift

	var out RangeSummary
	for ci := cFirst; ci <= cLast; ci++ {
		ch := s.chunks[ci]
		lo := ch.start
		if ci == cFirst {
			lo = pFrom & ChunkMask
		}
		hi := ch.end
		if ci == cLast {
			hi = ((pTo - 1) & ChunkMask) + 1
		}
		chunkLogicalBase := (ci << ChunkShift) - baseStart
		mergeChunkRange(&out, ch, lo, hi, chunkLogicalBase)
	}
	return out
}

// OHLCSummary is the exact price-only projection of RangeSummary.
type OHLCSummary struct {
	MinLow, MaxHigh, FirstOpen, LastClose float64
	Valid                                 bool
}

func mergeOHLCNode(out *OHLCSummary, n *AggNode) {
	if n.MinLow < out.MinLow {
		out.MinLow = n.MinLow
	}
	if n.MaxHigh > out.MaxHigh {
		out.MaxHigh = n.MaxHigh
	}
}
func mergeChunkOHLC(out *OHLCSummary, c *chunk, lo, hi int) {
	if lo == c.start && hi == c.end {
		mergeOHLCNode(out, &c.l2)
		return
	}
	for lo < hi {
		b := lo >> AggL1Shift
		bEnd := min(c.end, (b+1)<<AggL1Shift)
		if lo == max(c.start, b<<AggL1Shift) && bEnd <= hi {
			mergeOHLCNode(out, &c.l1[b])
			lo = bEnd
			continue
		}
		g := lo >> AggL0Shift
		gEnd := min(c.end, (g+1)<<AggL0Shift)
		if lo == max(c.start, g<<AggL0Shift) && gEnd <= hi {
			mergeOHLCNode(out, &c.l0[g])
			lo = gEnd
			continue
		}
		end := min(hi, gEnd)
		lows, highs := c.lows[lo:end], c.highs[lo:end]
		low, high := out.MinLow, out.MaxHigh
		_ = highs[len(lows)-1]
		for i, l := range lows {
			if l < low {
				low = l
			}
			if h := highs[i]; h > high {
				high = h
			}
		}
		out.MinLow, out.MaxHigh = low, high
		lo = end
	}
}

// RangeOHLC reads only the price fields needed by comparison-series windows,
// retaining the precise half-open range and first-occurrence extrema semantics.
func (s *Store) RangeOHLC(from, to int) OHLCSummary {
	from = max(0, from)
	to = min(s.count, to)
	if from >= to {
		return OHLCSummary{}
	}
	base := s.chunks[0].start
	pFrom, pTo := from+base, to+base
	first, last := pFrom>>ChunkShift, (pTo-1)>>ChunkShift
	a, z := s.chunks[first], s.chunks[last]
	start, end := pFrom&ChunkMask, (pTo-1)&ChunkMask
	out := OHLCSummary{MinLow: a.lows[start], MaxHigh: a.highs[start], FirstOpen: a.opens[start], LastClose: z.closes[end], Valid: true}
	for i := first; i <= last; i++ {
		c := s.chunks[i]
		lo, hi := c.start, c.end
		if i == first {
			lo = start
		}
		if i == last {
			hi = end + 1
		}
		mergeChunkOHLC(&out, c, lo, hi)
	}
	return out
}
