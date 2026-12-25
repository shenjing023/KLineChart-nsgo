package data

import "math"

// OHLCVBucket summarizes one contiguous sub-range of bars for panoramic LOD rendering.
type OHLCVBucket struct {
	From                         int
	To                           int
	StartTime                    int64
	EndTime                      int64
	Open                         float64
	High                         float64
	Low                          float64
	Close                        float64
	MaxVolume                    float64
	SumVolume                    float64
	MinClose, MaxClose           float64
	MinCloseIndex, MaxCloseIndex int
}

// QueryLOD compresses [from, to) into at most maxBuckets contiguous OHLCV buckets.
func (s *Store) QueryLOD(from, to, maxBuckets int) []OHLCVBucket {
	return s.QueryLODInto(from, to, maxBuckets, nil)
}

// QueryLODInto compresses [from, to) into dst (reusing its capacity) and returns the slice.
func (s *Store) QueryLODInto(from, to, maxBuckets int, dst []OHLCVBucket) []OHLCVBucket {
	dst = dst[:0]
	if maxBuckets <= 0 {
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
		dst = make([]OHLCVBucket, 0, buckets)
	}
	baseStart := s.chunks[0].start
	cIndex := (from + baseStart) >> ChunkShift
	c := s.chunks[cIndex]
	off := (from + baseStart) & ChunkMask
	for k := range buckets {
		bFrom := from + (k*n)/buckets
		bTo := from + ((k+1)*n)/buckets
		if bFrom >= bTo {
			continue
		}
		// Walk the blocks monotonically, preserving the exact logical bucket
		// edges and the same pyramid merging order as RangeAgg.
		close0 := c.closes[off]
		bk := OHLCVBucket{
			From: bFrom, To: bTo, StartTime: c.timestamps[off], Open: c.opens[off],
			High: c.highs[off], Low: c.lows[off], MaxVolume: c.volumes[off], SumVolume: math.Copysign(0, -1),
			MinClose: close0, MaxClose: close0, MinCloseIndex: bFrom, MaxCloseIndex: bFrom,
		}
		remaining := bTo - bFrom
		for remaining > 0 {
			take := min(remaining, c.end-off)
			mergeChunkLOD(&bk, c, off, off+take, (cIndex<<ChunkShift)-baseStart)
			bk.EndTime, bk.Close = c.timestamps[off+take-1], c.closes[off+take-1]
			off += take
			remaining -= take
			if off == c.end && (remaining > 0 || bTo < to) {
				cIndex++
				c = s.chunks[cIndex]
				off = c.start
			}
		}
		dst = append(dst, bk)
	}
	return dst
}

// mergeLODNode omits the high/low positions and open/close bookkeeping used
// by range-scale queries. All callers have verified a nonempty physical range.
func mergeLODNode(dst *OHLCVBucket, node *AggNode, base int) {
	if node.MinLow < dst.Low {
		dst.Low = node.MinLow
	}
	if node.MaxHigh > dst.High {
		dst.High = node.MaxHigh
	}
	if node.MaxVolume > dst.MaxVolume {
		dst.MaxVolume = node.MaxVolume
	}
	dst.SumVolume += node.SumVolume
	if node.MinClose < dst.MinClose {
		dst.MinClose, dst.MinCloseIndex = node.MinClose, base+int(node.MinCloseOff)
	}
	if node.MaxClose > dst.MaxClose {
		dst.MaxClose, dst.MaxCloseIndex = node.MaxClose, base+int(node.MaxCloseOff)
	}
}

func mergeLODRaw(dst *OHLCVBucket, c *chunk, lo, hi, base int) {
	lows, highs, closes, vols := c.lows[lo:hi], c.highs[lo:hi], c.closes[lo:hi], c.volumes[lo:hi]
	low, high, maxVol := dst.Low, dst.High, dst.MaxVolume
	minClose, maxClose := dst.MinClose, dst.MaxClose
	minIdx, maxIdx := dst.MinCloseIndex, dst.MaxCloseIndex
	sumVol := vols[0]
	// Keep the same grouping of volume as the range pyramid.
	_ = highs[len(lows)-1]
	_ = closes[len(lows)-1]
	_ = vols[len(lows)-1]
	for i, l := range lows {
		if l < low {
			low = l
		}
		if h := highs[i]; h > high {
			high = h
		}
		cv := closes[i]
		if cv < minClose {
			minClose, minIdx = cv, base+lo+i
		}
		if cv > maxClose {
			maxClose, maxIdx = cv, base+lo+i
		}
		if v := vols[i]; v > maxVol {
			maxVol = v
		}
		if i != 0 {
			sumVol += vols[i]
		}
	}
	dst.Low, dst.High, dst.MaxVolume = low, high, maxVol
	dst.MinClose, dst.MaxClose, dst.MinCloseIndex, dst.MaxCloseIndex = minClose, maxClose, minIdx, maxIdx
	dst.SumVolume += sumVol
}

func mergeChunkLOD(dst *OHLCVBucket, c *chunk, lo, hi, base int) {
	if lo == c.start && hi == c.end {
		mergeLODNode(dst, &c.l2, base)
		return
	}
	for lo < hi {
		b := lo >> AggL1Shift
		bEnd := min(c.end, (b+1)<<AggL1Shift)
		if lo == max(c.start, b<<AggL1Shift) && bEnd <= hi {
			mergeLODNode(dst, &c.l1[b], base)
			lo = bEnd
			continue
		}
		g := lo >> AggL0Shift
		gEnd := min(c.end, (g+1)<<AggL0Shift)
		if lo == max(c.start, g<<AggL0Shift) && gEnd <= hi {
			mergeLODNode(dst, &c.l0[g], base)
			lo = gEnd
		} else {
			rawEnd := min(gEnd, hi)
			mergeLODRaw(dst, c, lo, rawEnd, base)
			lo = rawEnd
		}
	}
}

// LODCache is a single-owner, bounded primary LOD snapshot. It is used by
// the engine-thread render/scale paths only; Store.QueryLODInto itself
// remains a read-only computation and does not mutate a global cache.
type LODCache struct {
	store                *Store
	rev                  uint64
	from, to, maxBuckets int
	buckets              []OHLCVBucket
	valid                bool
}

// Query returns borrowed exact buckets valid until the next query or Clear.
func (c *LODCache) Query(store *Store, from, to, maxBuckets int) []OHLCVBucket {
	if store == nil || store.Len() == 0 || from >= to || maxBuckets <= 0 {
		c.Clear()
		return nil
	}
	if c.valid && c.store == store && c.rev == store.Rev() && c.from == from && c.to == to && c.maxBuckets == maxBuckets {
		return c.buckets
	}
	c.store, c.rev = store, store.Rev()
	c.from, c.to, c.maxBuckets, c.valid = from, to, maxBuckets, true
	c.buckets = store.QueryLODInto(from, to, maxBuckets, c.buckets)
	return c.buckets
}

// Clear releases the store reference and preserves only value scratch storage.
func (c *LODCache) Clear() { c.store = nil; c.valid = false; c.buckets = c.buckets[:0] }
