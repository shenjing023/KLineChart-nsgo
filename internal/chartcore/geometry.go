package chartcore

import "math"

const (
	PricePane  = "price"
	VolumePane = "volume"
)

type Pane struct {
	ID     string
	Weight float64
}
type PaneBounds struct {
	ID          string
	Top, Bottom float64
}
type Geometry struct {
	Width, PriceTop, PriceBottom, VolumeTop, VolumeBottom float64
	Time                                                  Projection
	Extra                                                 []PaneBounds
}

func PlotWidth(w, h float64, precision int) float64 {
	if !Finite(w) || !Finite(h) || w < 136 || h < 140 {
		return 0
	}
	return max(0, w-(70+5*float64(max(0, precision-2))))
}

func Layout(w, h float64, precision int, view Viewport) Geometry {
	return LayoutPanes(w, h, precision, view, nil)
}

func LayoutPanes(w, h float64, precision int, view Viewport, extra []Pane) Geometry {
	width := PlotWidth(w, h, precision)
	if width == 0 {
		return Geometry{}
	}
	g := Geometry{Width: width, PriceTop: 43, VolumeBottom: h - 27, Time: view.Projection(width)}
	g.VolumeTop = g.VolumeBottom - max(24, (g.VolumeBottom-g.PriceTop)*.20)
	g.PriceBottom = g.VolumeTop - 10
	if len(extra) == 0 {
		return g
	}
	count := min(len(extra), max(0, int((h-144)/43)))
	if count == 0 {
		return g
	}
	extra = extra[:count]
	remaining := g.VolumeBottom - g.PriceTop - 10*float64(count+1) - 40 - 24 - 33*float64(count)
	totalWeight := 4.7
	for _, p := range extra {
		totalWeight += p.Weight
	}
	g.PriceBottom = g.PriceTop + 40 + remaining*3.6/totalWeight
	g.VolumeTop = g.PriceBottom + 10
	g.VolumeBottom = g.VolumeTop + 24 + remaining*1.1/totalWeight
	g.Extra = make([]PaneBounds, 0, count)
	last := g.VolumeBottom
	for _, p := range extra {
		top := last + 10
		last = top + 33 + remaining*p.Weight/totalWeight
		g.Extra = append(g.Extra, PaneBounds{p.ID, top, last})
	}
	return g
}

func (g Geometry) Pane(y float64) string {
	if y >= g.PriceTop && y < g.PriceBottom {
		return PricePane
	}
	if y >= g.VolumeTop && y < g.VolumeBottom {
		return VolumePane
	}
	for _, p := range g.Extra {
		if y >= p.Top && y < p.Bottom {
			return p.ID
		}
	}
	return ""
}
func (g Geometry) Bounds(id string) (PaneBounds, bool) {
	switch id {
	case PricePane:
		return PaneBounds{PricePane, g.PriceTop, g.PriceBottom}, g.Width > 0
	case VolumePane:
		return PaneBounds{VolumePane, g.VolumeTop, g.VolumeBottom}, g.Width > 0
	}
	for _, p := range g.Extra {
		if p.ID == id {
			return p, true
		}
	}
	return PaneBounds{}, false
}
func (g Geometry) Bottom() float64 {
	if n := len(g.Extra); n > 0 {
		return g.Extra[n-1].Bottom
	}
	return g.VolumeBottom
}

type PriceScale struct{ Low, High float64 }

func RawPriceScale(s *Store, r Range) PriceScale {
	p, _ := VisibleScales(s, r, true)
	return p
}
func VisibleScales(s *Store, r Range, averages bool) (PriceScale, float64) {
	p := PriceScale{math.Inf(1), math.Inf(-1)}
	volume := 0.0
	for i := r.From; i < r.To; i++ {
		b := s.Bar(i)
		p.Low, p.High = min(p.Low, b.Low), max(p.High, b.High)
		volume = max(volume, b.Volume)
		if averages {
			for _, a := range s.Average(i) {
				if !math.IsNaN(a) {
					p.Low, p.High = min(p.Low, a), max(p.High, a)
				}
			}
		}
	}
	return p, volume
}
func ScaleFor(s *Store, r Range, precision int) (p PriceScale, volume float64) {
	p, volume = VisibleScales(s, r, true)
	if !Finite(p.Low) {
		return PriceScale{0, 1}, 0
	}
	pad := (p.High - p.Low) * .08
	if pad == 0 {
		pad = max(math.Abs(p.Low)*.01, math.Pow10(-max(0, min(12, precision))))
	}
	p.Low, p.High = p.Low-pad, p.High+pad
	return p, volume
}

func (p PriceScale) Y(v, top, bottom float64) float64 {
	return top + ((p.High-v)/(p.High-p.Low))*(bottom-top)
}
func (p PriceScale) ValueAt(y, top, bottom float64) float64 {
	return p.High - ((y-top)/(bottom-top))*(p.High-p.Low)
}
