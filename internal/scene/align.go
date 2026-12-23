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

// AlignLODInto aligns a secondary store onto primary panoramic buckets in O(W)
// time by querying secondary's aggregate pyramid per bucket time window.
func AlignLODInto(secondary *data.Store, primaryBuckets []data.OHLCVBucket, mode AlignMode, dst []AlignedBucket) []AlignedBucket {
	dst = dst[:0]
	if secondary == nil || secondary.Len() == 0 || len(primaryBuckets) == 0 {
		return dst
	}
	if cap(dst) < len(primaryBuckets) {
		dst = make([]AlignedBucket, 0, len(primaryBuckets))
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
