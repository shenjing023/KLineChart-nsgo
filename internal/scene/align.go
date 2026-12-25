package scene

import (
	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"slices"
)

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

func mergeAlignedBar(out *AlignedBucket, b data.Bar) {
	if !out.Valid {
		*out = AlignedBucket{Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Valid: true}
		return
	}
	out.High = max(out.High, b.High)
	out.Low = min(out.Low, b.Low)
	out.Close = b.Close
}

// alignedRows borrows a contiguous physical block. It only moves forward
// and never holds a read block across a Store mutation.
type alignedRows struct {
	store     *data.Store
	block     data.ReadBlock
	base, off int
}

func newAlignedRows(s *data.Store, row int) alignedRows {
	return alignedRows{store: s, block: s.ReadBlock(row), base: row}
}
func (c *alignedRows) valid() bool { return c.off < len(c.block.Timestamps) }
func (c *alignedRows) index() int  { return c.base + c.off }
func (c *alignedRows) ts() int64   { return c.block.Timestamps[c.off] }
func (c *alignedRows) nextBlock() {
	c.base += len(c.block.Timestamps)
	c.block = c.store.ReadBlock(c.base)
	c.off = 0
}
func (c *alignedRows) next() {
	c.off++
	if c.off == len(c.block.Timestamps) {
		c.nextBlock()
	}
}
func (c *alignedRows) merge(out *AlignedBucket) {
	b, i := c.block, c.off
	mergeAlignedBar(out, data.Bar{Open: b.Open[i], High: b.High[i], Low: b.Low[i], Close: b.Close[i]})
}

// seek finds the first timestamp >= ts (or > ts when strict), skipping
// complete blocks then performing a local search in the current block only.
func (c *alignedRows) seek(ts int64, strict bool) int {
	for c.valid() {
		times := c.block.Timestamps[c.off:]
		last := times[len(times)-1]
		if last < ts || (strict && last == ts) {
			c.nextBlock()
			continue
		}
		i, exact := slices.BinarySearch(times, ts)
		if strict && exact {
			i++
		}
		c.off += i
		if c.off == len(c.block.Timestamps) {
			c.nextBlock()
		}
		return c.index()
	}
	return c.store.Len()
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
		secIdx := 0
		if primary != nil && primaryBuckets[0].From >= 0 && primaryBuckets[0].From < primary.Len() {
			if idx, ok := secondary.FloorIndex(primary.Timestamp(primaryBuckets[0].From)); ok {
				secIdx = idx
			}
		}
		cur := newAlignedRows(secondary, secIdx)
		for _, bk := range primaryBuckets {
			var out AlignedBucket
			if primary != nil && bk.From >= 0 && bk.From < bk.To && bk.To <= primary.Len() {
				for i := bk.From; i < bk.To; {
					block := primary.ReadBlock(i)
					take := min(len(block.Timestamps), bk.To-i)
					for _, ts := range block.Timestamps[:take] {
						for cur.valid() && cur.ts() < ts {
							cur.next()
						}
						if cur.valid() && cur.ts() == ts {
							cur.merge(&out)
						}
					}
					i += take
				}
			} else {
				// Fallback when primary store is unavailable: check bucket boundary timestamps.
				if idx, ok := secondary.Index(bk.StartTime); ok {
					mergeAlignedBar(&out, secondary.Bar(idx))
				}
				if bk.EndTime != bk.StartTime {
					if idx, ok := secondary.Index(bk.EndTime); ok {
						mergeAlignedBar(&out, secondary.Bar(idx))
					}
				}
			}
			dst = append(dst, out)
		}
		return dst
	}
	ordered := true
	for i, b := range primaryBuckets {
		if b.StartTime > b.EndTime || (i > 0 && b.StartTime <= primaryBuckets[i-1].EndTime) {
			ordered = false
			break
		}
	}
	if ordered {
		first, ok := secondary.FloorIndex(primaryBuckets[0].StartTime)
		if !ok {
			first = 0
		}
		cur := newAlignedRows(secondary, first)
		for _, b := range primaryBuckets {
			from, to := cur.seek(b.StartTime, false), cur.seek(b.EndTime, true)
			var out AlignedBucket
			if from < to {
				sum := secondary.RangeOHLC(from, to)
				out = AlignedBucket{Open: sum.FirstOpen, High: sum.MaxHigh, Low: sum.MinLow, Close: sum.LastClose, Valid: sum.Valid}
			} else if to > 0 {
				mergeAlignedBar(&out, secondary.Bar(to-1))
			}
			dst = append(dst, out)
		}
		return dst
	}

	for _, bk := range primaryBuckets {
		sFrom, sTo := secondary.RangeByTime(bk.StartTime, bk.EndTime)
		if sFrom < sTo {
			sum := secondary.RangeOHLC(sFrom, sTo)
			dst = append(dst, AlignedBucket{
				Open:  sum.FirstOpen,
				High:  sum.MaxHigh,
				Low:   sum.MinLow,
				Close: sum.LastClose,
				Valid: sum.Valid,
			})
			continue
		}
		if idx, ok := secondary.FloorIndex(bk.EndTime); ok {
			var out AlignedBucket
			mergeAlignedBar(&out, secondary.Bar(idx))
			dst = append(dst, out)
			continue
		}
		dst = append(dst, AlignedBucket{})
	}
	return dst
}

// AlignedLODCache owns per-comparison results. A caller retains one cache per
// SeriesID. Timeline identity is proved by direct timestamp equality, never a hash.
type alignedBounds struct {
	from, to   int
	start, end int64
}

// AlignedLODCache owns one comparison stream and its confirmed timeline identity.
type AlignedLODCache struct {
	primary, secondary                                   *data.Store
	primaryTime, secondaryTime, primaryRev, secondaryRev uint64
	mode                                                 AlignMode
	identical                                            bool
	bounds                                               []alignedBounds
	buckets                                              []AlignedBucket
}

// Align returns read-only results valid until the next call on this cache.
func (c *AlignedLODCache) Align(primary, secondary *data.Store, buckets []data.OHLCVBucket, mode AlignMode) []AlignedBucket {
	if primary == nil || secondary == nil || len(buckets) == 0 {
		return AlignLODForPrimaryInto(primary, secondary, buckets, mode, c.buckets)
	}
	sameAxis := c.primary == primary && c.secondary == secondary && c.primaryTime == primary.TimeRev() && c.secondaryTime == secondary.TimeRev()
	if !sameAxis {
		c.identical = primary.SameTimeline(secondary)
	}
	sameBounds := len(c.bounds) == len(buckets)
	if sameBounds {
		for i, b := range buckets {
			if c.bounds[i] != (alignedBounds{b.From, b.To, b.StartTime, b.EndTime}) {
				sameBounds = false
				break
			}
		}
	}
	if sameAxis && sameBounds && c.primaryRev == primary.Rev() && c.secondaryRev == secondary.Rev() && c.mode == mode {
		return c.buckets
	}
	c.primary, c.secondary = primary, secondary
	c.primaryTime, c.secondaryTime = primary.TimeRev(), secondary.TimeRev()
	c.primaryRev, c.secondaryRev = primary.Rev(), secondary.Rev()
	c.mode = mode
	c.bounds = c.bounds[:0]
	valid := c.identical
	for _, b := range buckets {
		c.bounds = append(c.bounds, alignedBounds{b.From, b.To, b.StartTime, b.EndTime})
		if b.From < 0 || b.To > primary.Len() || b.From >= b.To || primary.Timestamp(b.From) != b.StartTime || primary.Timestamp(b.To-1) != b.EndTime {
			valid = false
		}
	}
	if valid {
		c.buckets = c.buckets[:0]
		for _, b := range buckets {
			a := secondary.RangeOHLC(b.From, b.To)
			c.buckets = append(c.buckets, AlignedBucket{Open: a.FirstOpen, High: a.MaxHigh, Low: a.MinLow, Close: a.LastClose, Valid: a.Valid})
		}
	} else {
		c.buckets = AlignLODForPrimaryInto(primary, secondary, buckets, mode, c.buckets)
	}
	return c.buckets
}

// AlignCached isolates cache entries by series ID and bounds retained storage.
// Recreating an ID with another store is safe because pointer and time revision
// are checked before any cached output can be returned.
func AlignCached(caches *map[SeriesID]*AlignedLODCache, id SeriesID, primary, secondary *data.Store, buckets []data.OHLCVBucket, mode AlignMode) []AlignedBucket {
	if *caches == nil {
		*caches = make(map[SeriesID]*AlignedLODCache)
	}
	c := (*caches)[id]
	if c == nil {
		if len(*caches) >= 32 {
			clear(*caches)
		}
		c = &AlignedLODCache{}
		(*caches)[id] = c
	}
	return c.Align(primary, secondary, buckets, mode)
}
