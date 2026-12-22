package klinechart

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// VolumeBarContext describes one volume bar when computing a custom style.
type VolumeBarContext struct {
	Index   int
	Bar     Bar
	Prev    Bar
	HasPrev bool
}

// VolumeBarStyle customizes one volume bar's color and fill mode.
// When Color is 0, the chart falls back to the theme's rising/falling/unchanged
// color (with 0.68 alpha for solid bars). A non-zero Color uses its own alpha.
// Hollow draws a 1 px inset outline instead of a filled bar.
type VolumeBarStyle struct {
	Color  core.Color
	Hollow bool
}

// VolumeStyleFunc computes per-bar styling for the volume pane.
// It runs synchronously on the chart thread and must be fast and side-effect free.
type VolumeStyleFunc func(VolumeBarContext) VolumeBarStyle

// SetVolumeStyleFunc sets a custom volume bar styler. Passing nil restores the
// default 3-color batched fast path.
func (c *Chart) SetVolumeStyleFunc(fn VolumeStyleFunc) {
	c.volumeStyleFn = fn
	c.invalidate()
}

type volumeBucket struct {
	color core.Color
	alpha float32
}

type styledVolBar struct {
	x, y, h float32
	color   core.Color
	alpha   float32
	bucket  int8
	hollow  bool
}

func resolveVolumeBarStyle(bars *chartcore.Store, i int, defaultInk core.Color, fn VolumeStyleFunc) (color core.Color, alpha float32, hollow bool) {
	ctx := VolumeBarContext{Index: i, Bar: bars.Bar(i)}
	if i > 0 {
		ctx.Prev = bars.Bar(i - 1)
		ctx.HasPrev = true
	}
	st := fn(ctx)
	hollow = st.Hollow
	if st.Color != 0 {
		return st.Color, 1, hollow
	}
	if hollow {
		return defaultInk, 1, true
	}
	return defaultInk, 0.68, false
}

func addHollowVolumePath(d *core.Drawing, x, y, w, h float32) {
	if h < 1 || w <= 1 {
		d.MoveTo(x, y+0.5).LineTo(x+w, y+0.5)
		return
	}
	d.Rect(x+0.5, y+0.5, w-1, h-1)
}

func recordStyledVolume(d *core.Drawing, bars *chartcore.Store, g chartcore.Geometry, r Range, body float64, volume chartcore.PriceScale, colors [3]core.Color, fn VolumeStyleFunc) {
	const (
		maxBuckets = 12
		chunkSize  = 512
	)
	bottom := volume.Y(0, g.VolumeTop, g.VolumeBottom)
	w := float32(body)

	var items [chunkSize]styledVolBar
	var solidBuckets [maxBuckets]volumeBucket
	var hollowBuckets [maxBuckets]volumeBucket

	for chunkStart := r.From; chunkStart < r.To; chunkStart += chunkSize {
		chunkEnd := min(r.To, chunkStart+chunkSize)
		count := 0
		solidCount, hollowCount := 0, 0
		hasSolidOverflow, hasHollowOverflow := false, false

		for i := chunkStart; i < chunkEnd; i++ {
			b := bars.Bar(i)
			if b.Volume == 0 {
				continue
			}
			y := volume.Y(b.Volume, g.VolumeTop, g.VolumeBottom)
			h := max(0, bottom-y)
			color, alpha, hollow := resolveVolumeBarStyle(bars, i, colors[paintFor(b)], fn)
			key := volumeBucket{color: color, alpha: alpha}
			bIdx := int8(-1)
			if hollow {
				for j := range hollowCount {
					if hollowBuckets[j] == key {
						bIdx = int8(j)
						break
					}
				}
				if bIdx < 0 {
					if hollowCount < maxBuckets {
						bIdx = int8(hollowCount)
						hollowBuckets[hollowCount] = key
						hollowCount++
					} else {
						hasHollowOverflow = true
					}
				}
			} else {
				for j := range solidCount {
					if solidBuckets[j] == key {
						bIdx = int8(j)
						break
					}
				}
				if bIdx < 0 {
					if solidCount < maxBuckets {
						bIdx = int8(solidCount)
						solidBuckets[solidCount] = key
						solidCount++
					} else {
						hasSolidOverflow = true
					}
				}
			}
			items[count] = styledVolBar{
				x:      float32(g.Time.Center(i) - body/2),
				y:      float32(y),
				h:      float32(h),
				color:  color,
				alpha:  alpha,
				bucket: bIdx,
				hollow: hollow,
			}
			count++
		}

		for j := range solidCount {
			bk := solidBuckets[j]
			d.SetAlpha(bk.alpha).SetFillColor(bk.color).BeginPath()
			for m := range count {
				it := items[m]
				if !it.hollow && it.bucket == int8(j) {
					d.Rect(it.x, it.y, w, it.h)
				}
			}
			d.Fill()
		}
		if hasSolidOverflow {
			for m := range count {
				it := items[m]
				if !it.hollow && it.bucket < 0 {
					d.SetAlpha(it.alpha).SetFillColor(it.color).FillRect(it.x, it.y, w, it.h)
				}
			}
		}

		for j := range hollowCount {
			bk := hollowBuckets[j]
			d.SetAlpha(bk.alpha).SetStrokeColor(bk.color).SetLineWidth(1).BeginPath()
			for m := range count {
				it := items[m]
				if it.hollow && it.bucket == int8(j) {
					addHollowVolumePath(d, it.x, it.y, w, it.h)
				}
			}
			d.Stroke()
		}
		if hasHollowOverflow {
			d.SetLineWidth(1)
			for m := range count {
				it := items[m]
				if it.hollow && it.bucket < 0 {
					d.SetAlpha(it.alpha).SetStrokeColor(it.color).BeginPath()
					addHollowVolumePath(d, it.x, it.y, w, it.h)
					d.Stroke()
				}
			}
		}
	}
}

func drawTailVolume(d *core.Drawing, bars *chartcore.Store, i int, localX, body, y, bottom float64, defaultInk core.Color, fn VolumeStyleFunc) {
	color, alpha, hollow := resolveVolumeBarStyle(bars, i, defaultInk, fn)
	x := float32(localX - body/2)
	w := float32(body)
	h := float32(max(0, bottom-y))
	if !hollow {
		d.SetAlpha(alpha).SetFillColor(color).FillRect(x, float32(y), w, h)
		return
	}
	d.SetAlpha(alpha).SetStrokeColor(color).SetLineWidth(1).BeginPath()
	addHollowVolumePath(d, x, float32(y), w, h)
	d.Stroke()
}
