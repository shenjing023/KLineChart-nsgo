package data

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
		startTS := c.timestamps[off]
		var endTS int64
		var sum RangeSummary
		remaining := bTo - bFrom
		for remaining > 0 {
			take := min(remaining, c.end-off)
			mergeChunkRange(&sum, c, off, off+take, (cIndex<<ChunkShift)-baseStart)
			endTS = c.timestamps[off+take-1]
			off += take
			remaining -= take
			if off == c.end && (remaining > 0 || bTo < to) {
				cIndex++
				c = s.chunks[cIndex]
				off = c.start
			}
		}
		dst = append(dst, OHLCVBucket{
			From:      bFrom,
			To:        bTo,
			StartTime: startTS,
			EndTime:   endTS,
			Open:      sum.FirstOpen,
			High:      sum.MaxHigh,
			Low:       sum.MinLow,
			Close:     sum.LastClose,
			MaxVolume: sum.MaxVolume,
			SumVolume: sum.SumVolume,
			MinClose:  sum.MinClose, MaxClose: sum.MaxClose, MinCloseIndex: sum.MinCloseIndex, MaxCloseIndex: sum.MaxCloseIndex,
		})
	}
	return dst
}
