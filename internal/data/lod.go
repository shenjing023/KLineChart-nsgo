package data

// OHLCVBucket summarizes one contiguous sub-range of bars for panoramic LOD rendering.
type OHLCVBucket struct {
	From      int
	To        int
	StartTime int64
	EndTime   int64
	Open      float64
	High      float64
	Low       float64
	Close     float64
	MaxVolume float64
	SumVolume float64
	MinIndex  int
	MaxIndex  int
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
	for k := range buckets {
		bFrom := from + (k*n)/buckets
		bTo := from + ((k+1)*n)/buckets
		if bFrom >= bTo {
			continue
		}
		sum := s.RangeAgg(bFrom, bTo)
		dst = append(dst, OHLCVBucket{
			From:      bFrom,
			To:        bTo,
			StartTime: s.Timestamp(bFrom),
			EndTime:   s.Timestamp(bTo - 1),
			Open:      sum.FirstOpen,
			High:      sum.MaxHigh,
			Low:       sum.MinLow,
			Close:     sum.LastClose,
			MaxVolume: sum.MaxVolume,
			SumVolume: sum.SumVolume,
			MinIndex:  sum.MinIndex,
			MaxIndex:  sum.MaxIndex,
		})
	}
	return dst
}
