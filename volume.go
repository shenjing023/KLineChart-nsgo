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
	x, y, w, h float64
	color      core.Color
	alpha      float32
	bucket     int8
	hollow     bool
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

func addHollowVolumePath(d *core.Drawing, x, y, w, h float64, px pixelAlign) {
	left, right := px.strokeX(x), px.strokeX(x+w)
	if right <= left {
		right = left + px.width()
	}
	top, bottom := px.strokeY(y), px.strokeY(y+h)
	if h < 1 || w <= 1 {
		d.MoveTo(float32(left), float32(top)).LineTo(float32(right), float32(top))
		return
	}
	if bottom <= top {
		bottom = top + px.width()
	}
	d.Rect(float32(left), float32(top), float32(right-left), float32(bottom-top))
}

func recordStyledVolume(d *core.Drawing, bars *chartcore.Store, g chartcore.Geometry, r Range, body float64, volume chartcore.PriceScale, colors [3]core.Color, fn VolumeStyleFunc, px pixelAlign) {
	const (
		maxBuckets = 12
		chunkSize  = 512
	)
	bottom := volume.Y(0, g.VolumeTop, g.VolumeBottom)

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
				x:      g.Time.Center(i) - body/2,
				y:      y,
				w:      body,
				h:      h,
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
					left, width := px.spanX(it.x, it.w)
					top, height := px.spanY(it.y, it.y+it.h)
					d.Rect(float32(left), float32(top), float32(width), float32(height))
				}
			}
			d.Fill()
		}
		if hasSolidOverflow {
			for m := range count {
				it := items[m]
				if !it.hollow && it.bucket < 0 {
					left, width := px.spanX(it.x, it.w)
					top, height := px.spanY(it.y, it.y+it.h)
					d.SetAlpha(it.alpha).SetFillColor(it.color).FillRect(float32(left), float32(top), float32(width), float32(height))
				}
			}
		}

		for j := range hollowCount {
			bk := hollowBuckets[j]
			d.SetAlpha(bk.alpha).SetStrokeColor(bk.color).SetLineWidth(float32(px.width())).BeginPath()
			for m := range count {
				it := items[m]
				if it.hollow && it.bucket == int8(j) {
					addHollowVolumePath(d, it.x, it.y, it.w, it.h, px)
				}
			}
			d.Stroke()
		}
		if hasHollowOverflow {
			d.SetLineWidth(float32(px.width()))
			for m := range count {
				it := items[m]
				if it.hollow && it.bucket < 0 {
					d.SetAlpha(it.alpha).SetStrokeColor(it.color).BeginPath()
					addHollowVolumePath(d, it.x, it.y, it.w, it.h, px)
					d.Stroke()
				}
			}
		}
	}
}

func drawTailVolume(d *core.Drawing, bars *chartcore.Store, i int, localX, body, y, bottom float64, defaultInk core.Color, fn VolumeStyleFunc, px pixelAlign) {
	color, alpha, hollow := resolveVolumeBarStyle(bars, i, defaultInk, fn)
	x := localX - body/2
	h := max(0, bottom-y)
	if !hollow {
		left, width := px.spanX(x, body)
		top, height := px.spanY(y, bottom)
		d.SetAlpha(alpha).SetFillColor(color).FillRect(float32(left), float32(top), float32(width), float32(height))
		return
	}
	d.SetAlpha(alpha).SetStrokeColor(color).SetLineWidth(float32(px.width())).BeginPath()
	addHollowVolumePath(d, x, y, body, h, px)
	d.Stroke()
}
