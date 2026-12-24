package scene

import "github.com/shenjing023/KLineChart-nsgo/internal/data"

// AlignVisibleInto maps each visible primary index i in [visible.From, visible.To)
// to a bar index in secondary (or -1 if unmatched) in O(V + log N) time using
// a two-pointer merge.
func AlignVisibleInto(primary, secondary *data.Store, visible Range, mode AlignMode, dst []int) []int {
	n := visible.To - visible.From
	dst = dst[:0]
	if primary == nil || secondary == nil || n <= 0 || secondary.Len() == 0 {
		return dst
	}
	if cap(dst) < n {
		dst = make([]int, 0, n)
	}
	secLen := secondary.Len()
	secIdx, ok := secondary.FloorIndex(primary.Timestamp(visible.From))
	if !ok {
		secIdx = -1
	}

	for i := visible.From; i < visible.To; i++ {
		pts := primary.Timestamp(i)
		for secIdx+1 < secLen && secondary.Timestamp(secIdx+1) <= pts {
			secIdx++
		}
		if secIdx < 0 {
			dst = append(dst, -1)
			continue
		}
		if mode == AlignExact {
			if secondary.Timestamp(secIdx) == pts {
				dst = append(dst, secIdx)
			} else {
				dst = append(dst, -1)
			}
		} else {
			dst = append(dst, secIdx)
		}
	}
	return dst
}

// AlignedBucket holds aggregated secondary-symbol OHLCV stats aligned to one
// primary panoramic LOD bucket.
type AlignedBucket struct {
	Open  float64
	High  float64
	Low   float64
	Close float64
	Valid bool
}

// AlignLODInto aligns a secondary store onto primary panoramic buckets.
// When primary is available, callers should prefer AlignLODForPrimaryInto so
// AlignExact checks every primary bar timestamp inside each bucket.
func AlignLODInto(secondary *data.Store, primaryBuckets []data.OHLCVBucket, mode AlignMode, dst []AlignedBucket) []AlignedBucket {
	return AlignLODForPrimaryInto(nil, secondary, primaryBuckets, mode, dst)
}

// AlignLODForPrimaryInto aligns a secondary store onto primary panoramic buckets.
// For AlignExact, only secondary bars whose timestamp exactly matches a primary bar
// inside the bucket are aggregated; for AlignFloor, bucket windows query the pyramid.
func AlignLODForPrimaryInto(primary, secondary *data.Store, primaryBuckets []data.OHLCVBucket, mode AlignMode, dst []AlignedBucket) []AlignedBucket {
	dst = dst[:0]
	if secondary == nil || secondary.Len() == 0 || len(primaryBuckets) == 0 {
		return dst
	}
	if cap(dst) < len(primaryBuckets) {
		dst = make([]AlignedBucket, 0, len(primaryBuckets))
	}
	if mode == AlignExact {
		secLen := secondary.Len()
		secIdx := 0
		if primary != nil && primary.Len() > 0 {
			if idx, ok := secondary.FloorIndex(primary.Timestamp(primaryBuckets[0].From)); ok {
				secIdx = idx
			}
		}
		for _, bk := range primaryBuckets {
			var out AlignedBucket
			if primary != nil && bk.From < bk.To && bk.To <= primary.Len() {
				for i := bk.From; i < bk.To; i++ {
					pts := primary.Timestamp(i)
					for secIdx < secLen && secondary.Timestamp(secIdx) < pts {
						secIdx++
					}
					if secIdx < secLen && secondary.Timestamp(secIdx) == pts {
						b := secondary.Bar(secIdx)
						if !out.Valid {
							out = AlignedBucket{Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Valid: true}
						} else {
							out.High = max(out.High, b.High)
							out.Low = min(out.Low, b.Low)
							out.Close = b.Close
						}
					}
				}
			} else {
				// Fallback when primary store is unavailable: check bucket boundary timestamps.
				check := func(ts int64) {
					if idx, ok := secondary.Index(ts); ok {
						b := secondary.Bar(idx)
						if !out.Valid {
							out = AlignedBucket{Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Valid: true}
						} else {
							out.High = max(out.High, b.High)
							out.Low = min(out.Low, b.Low)
							out.Close = b.Close
						}
					}
				}
				check(bk.StartTime)
				if bk.EndTime != bk.StartTime {
					check(bk.EndTime)
				}
			}
			dst = append(dst, out)
		}
		return dst
	}
	for _, bk := range primaryBuckets {
		sFrom, sTo := secondary.RangeByTime(bk.StartTime, bk.EndTime)
		if sFrom < sTo {
			sum := secondary.RangeAgg(sFrom, sTo)
			dst = append(dst, AlignedBucket{
				Open:  sum.FirstOpen,
				High:  sum.MaxHigh,
				Low:   sum.MinLow,
				Close: sum.LastClose,
				Valid: sum.Valid,
			})
			continue
		}
		if mode == AlignFloor {
			if idx, ok := secondary.FloorIndex(bk.EndTime); ok {
				b := secondary.Bar(idx)
				dst = append(dst, AlignedBucket{
					Open:  b.Open,
					High:  b.High,
					Low:   b.Low,
					Close: b.Close,
					Valid: true,
				})
				continue
			}
		}
		dst = append(dst, AlignedBucket{})
	}
	return dst
}
