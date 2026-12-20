package klinechart

import "math"

const (
	minBars     = 8
	maxBars     = 420
	defaultBars = 80
)

// Range uses zero-based indices, with To excluded.
type Range struct{ From, To int }

type viewport struct {
	span  int
	right int
}

func (v viewport) visible(n int) Range {
	to := min(n, max(0, v.right))
	return Range{max(0, to-v.span), to}
}

func (v *viewport) reset(n int) { v.span = defaultBars; v.right = n }

func (v *viewport) setRight(right, n int) {
	v.right = min(n, max(min(n, v.span), right))
}

func (v *viewport) pan(bars, n int) {
	// Clamp the delta before adding so even public extreme ints cannot wrap.
	v.setRight(v.right+min(n-v.right, max(-v.right, bars)), n)
}

func (v *viewport) zoom(span int, ratio float64, n int) {
	if !finite(ratio) || n == 0 {
		return
	}
	old := v.visible(n)
	span = min(maxBars, max(minBars, span))
	if span == v.span {
		return
	}
	ratio = min(1, max(0, ratio))
	anchor := float64(old.From) + ratio*float64(old.To-old.From)
	v.span = span
	count := min(span, n)
	from := int(math.Round(anchor - ratio*float64(count)))
	v.setRight(min(n-count, max(0, from))+count, n)
}

type geometry struct {
	plotW, priceTop, priceBottom, volTop, volBottom float32
	r                                               Range
	step                                            float32
}

func layout(w, h float32, r Range) geometry {
	if w < 120 || h < 140 {
		return geometry{}
	}
	g := geometry{plotW: w - 64, priceTop: 43, volBottom: h - 27, r: r}
	g.volTop = g.volBottom - max(24, (g.volBottom-g.priceTop)*0.20)
	g.priceBottom = g.volTop - 10
	if n := r.To - r.From; n > 0 {
		g.step = g.plotW / float32(n)
	}
	return g
}
func (g geometry) x(i int) float32 { return (float32(i-g.r.From) + 0.5) * g.step }
func (g geometry) pick(x float32) (int, bool) {
	if x < 0 || x >= g.plotW || g.step <= 0 {
		return 0, false
	}
	return min(g.r.To-1, g.r.From+int(x/g.step)), true
}

type priceScale struct{ lo, hi float64 }

func scaleFor(s *store, r Range) (p priceScale, vol float64) {
	p = priceScale{math.Inf(1), math.Inf(-1)}
	for i := r.From; i < r.To; i++ {
		b := s.bars[i]
		p.lo, p.hi = min(p.lo, b.Low), max(p.hi, b.High)
		for _, a := range s.averages[i] {
			if !math.IsNaN(a) {
				p.lo, p.hi = min(p.lo, a), max(p.hi, a)
			}
		}
		vol = max(vol, b.Volume)
	}
	if !finite(p.lo) {
		return priceScale{0, 1}, 1
	}
	pad := (p.hi - p.lo) * 0.075
	if pad == 0 {
		pad = max(math.Abs(p.lo)*0.01, 0.01)
	}
	p.lo, p.hi = p.lo-pad, p.hi+pad
	if vol == 0 {
		vol = 1
	}
	return
}
func (p priceScale) y(v float64, g geometry) float32 {
	return g.priceTop + float32((p.hi-v)/(p.hi-p.lo))*(g.priceBottom-g.priceTop)
}
