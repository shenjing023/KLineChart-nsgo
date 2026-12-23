package chartcore

import "math"

// Built-in pane IDs.
const (
	PricePane  = "price"
	VolumePane = "volume"
)

// Pane describes one custom pane by stable ID and weight.
type Pane struct {
	ID     string
	Weight float64
}

// PaneBounds is the vertical extent of one visible pane.
type PaneBounds struct {
	ID          string
	Top, Bottom float64
}

// Geometry is the laid-out plot width, pane bounds and time projection.
type Geometry struct {
	Width, PriceTop, PriceBottom, VolumeTop, VolumeBottom float64
	Time                                                  Projection
	Extra                                                 []PaneBounds
}

// PlotWidth returns the usable plot width after the right gutter.
func PlotWidth(w, h float64, precision int) float64 {
	if !Finite(w) || !Finite(h) || w < 136 || h < 140 {
		return 0
	}
	return max(0, w-(70+5*float64(max(0, precision-2))))
}

// Default pane weights and minimum heights.
const (
	DefaultPriceWeight  = 3.6
	DefaultVolumeWeight = 1.1
	PaneMinPrice        = 40.0
	PaneMinVolume       = 24.0
	PaneMinExtra        = 33.0
	PaneGap             = 10.0
)

// LayoutConfig customizes pane weights, collapsing and maximization.
type LayoutConfig struct {
	PriceWeight     float64
	VolumeWeight    float64
	VolumeCollapsed bool
	Maximized       string
	Extra           []Pane
}

// Layout positions multi-pane geometry with default configuration.
func Layout(w, h float64, precision int, view Viewport) Geometry {
	return LayoutPanes(w, h, precision, view, nil)
}

// LayoutPanes positions geometry with extra custom panes.
func LayoutPanes(w, h float64, precision int, view Viewport, extra []Pane) Geometry {
	return LayoutPanesConfig(w, h, precision, view, LayoutConfig{
		PriceWeight:  DefaultPriceWeight,
		VolumeWeight: DefaultVolumeWeight,
		Extra:        extra,
	})
}

// LayoutPanesConfig positions geometry using cfg.
func LayoutPanesConfig(w, h float64, precision int, view Viewport, cfg LayoutConfig) Geometry {
	width := PlotWidth(w, h, precision)
	if width == 0 {
		return Geometry{}
	}
	const top = 43.0
	bottom := h - 27.0
	g := Geometry{Width: width, Time: view.Projection(width)}

	if cfg.Maximized != "" {
		switch cfg.Maximized {
		case PricePane:
			g.PriceTop, g.PriceBottom = top, bottom
			return g
		case VolumePane:
			g.VolumeTop, g.VolumeBottom = top, bottom
			return g
		default:
			for _, p := range cfg.Extra {
				if p.ID == cfg.Maximized {
					g.Extra = []PaneBounds{{ID: p.ID, Top: top, Bottom: bottom}}
					return g
				}
			}
		}
	}

	pw := cfg.PriceWeight
	if !Finite(pw) || pw <= 0 {
		pw = DefaultPriceWeight
	}
	vw := cfg.VolumeWeight
	if !Finite(vw) || vw <= 0 {
		vw = DefaultVolumeWeight
	}

	baseMin := 144.0
	if cfg.VolumeCollapsed {
		baseMin = 110.0
	}
	count := min(len(cfg.Extra), max(0, int((h-baseMin)/43)))
	extra := cfg.Extra[:count]

	if len(extra) == 0 {
		if cfg.VolumeCollapsed {
			g.PriceTop, g.PriceBottom = top, bottom
			return g
		}
		g.PriceTop = top
		g.VolumeBottom = bottom
		if pw == DefaultPriceWeight && vw == DefaultVolumeWeight {
			g.VolumeTop = g.VolumeBottom - max(PaneMinVolume, (g.VolumeBottom-g.PriceTop)*.20)
			g.PriceBottom = g.VolumeTop - PaneGap
			return g
		}
		remaining := max(0, bottom-top-PaneGap-PaneMinPrice-PaneMinVolume)
		g.PriceBottom = top + PaneMinPrice + remaining*pw/(pw+vw)
		g.VolumeTop = g.PriceBottom + PaneGap
		return g
	}

	fixed := PaneMinPrice + float64(count)*(PaneGap+PaneMinExtra)
	totalWeight := pw
	if !cfg.VolumeCollapsed {
		fixed += PaneGap + PaneMinVolume
		totalWeight += vw
	}
	for _, p := range extra {
		totalWeight += p.Weight
	}
	remaining := max(0, bottom-top-fixed)
	g.PriceTop = top
	g.PriceBottom = top + PaneMinPrice + remaining*pw/totalWeight
	last := g.PriceBottom
	if !cfg.VolumeCollapsed {
		g.VolumeTop = last + PaneGap
		g.VolumeBottom = g.VolumeTop + PaneMinVolume + remaining*vw/totalWeight
		last = g.VolumeBottom
	}
	g.Extra = make([]PaneBounds, 0, count)
	for _, p := range extra {
		etop := last + PaneGap
		last = etop + PaneMinExtra + remaining*p.Weight/totalWeight
		g.Extra = append(g.Extra, PaneBounds{p.ID, etop, last})
	}
	return g
}

// VisiblePanes returns visible panes in top-to-bottom order.
func (g Geometry) VisiblePanes() []PaneBounds {
	if g.Width <= 0 {
		return nil
	}
	out := make([]PaneBounds, 0, 2+len(g.Extra))
	if g.PriceBottom > g.PriceTop {
		out = append(out, PaneBounds{PricePane, g.PriceTop, g.PriceBottom})
	}
	if g.VolumeBottom > g.VolumeTop {
		out = append(out, PaneBounds{VolumePane, g.VolumeTop, g.VolumeBottom})
	}
	for _, p := range g.Extra {
		if p.Bottom > p.Top {
			out = append(out, p)
		}
	}
	return out
}

// Pane returns the pane ID covering logical y, or "".
func (g Geometry) Pane(y float64) string {
	if g.PriceBottom > g.PriceTop && y >= g.PriceTop && y < g.PriceBottom {
		return PricePane
	}
	if g.VolumeBottom > g.VolumeTop && y >= g.VolumeTop && y < g.VolumeBottom {
		return VolumePane
	}
	for _, p := range g.Extra {
		if p.Bottom > p.Top && y >= p.Top && y < p.Bottom {
			return p.ID
		}
	}
	return ""
}

// Bounds returns the vertical extent of pane id when visible.
func (g Geometry) Bounds(id string) (PaneBounds, bool) {
	switch id {
	case PricePane:
		return PaneBounds{PricePane, g.PriceTop, g.PriceBottom}, g.Width > 0 && g.PriceBottom > g.PriceTop
	case VolumePane:
		return PaneBounds{VolumePane, g.VolumeTop, g.VolumeBottom}, g.Width > 0 && g.VolumeBottom > g.VolumeTop
	}
	for _, p := range g.Extra {
		if p.ID == id && p.Bottom > p.Top {
			return p, true
		}
	}
	return PaneBounds{}, false
}

// Top returns the top of the plot area.
func (g Geometry) Top() float64 {
	if g.PriceBottom > g.PriceTop {
		return g.PriceTop
	}
	if g.VolumeBottom > g.VolumeTop {
		return g.VolumeTop
	}
	if len(g.Extra) > 0 {
		return g.Extra[0].Top
	}
	return 0
}

// Bottom returns the bottom of the plot area.
func (g Geometry) Bottom() float64 {
	if n := len(g.Extra); n > 0 {
		return g.Extra[n-1].Bottom
	}
	if g.VolumeBottom > g.VolumeTop {
		return g.VolumeBottom
	}
	if g.PriceBottom > g.PriceTop {
		return g.PriceBottom
	}
	return 0
}

// Price axis scale modes.
const (
	ScaleModeLinear  uint8 = 0
	ScaleModeLog     uint8 = 1
	ScaleModePercent uint8 = 2
)

// PriceScale maps prices into a pane and back.
type PriceScale struct {
	Low, High float64
	Mode      uint8
	Base      float64
}

func (p PriceScale) isLog() bool {
	return p.Mode == ScaleModeLog && p.Low > 0 && p.High > p.Low && Finite(p.Low) && Finite(p.High)
}

func (p PriceScale) isPercent() bool {
	return p.Mode == ScaleModePercent && p.Base > 0 && Finite(p.Base)
}

// RawPriceScale returns the unpadded visible price extrema.
func RawPriceScale(s *Store, r Range) PriceScale {
	p, _ := VisibleScales(s, r, true)
	return p
}

// VisibleScales returns visible price extrema and maximum volume.
func VisibleScales(s *Store, r Range, averages bool) (PriceScale, float64) {
	p := PriceScale{Low: math.Inf(1), High: math.Inf(-1)}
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

// ScaleFor returns the padded automatic scale and maximum volume.
func ScaleFor(s *Store, r Range, precision int) (p PriceScale, volume float64) {
	p, volume = VisibleScales(s, r, true)
	if !Finite(p.Low) {
		return PriceScale{Low: 0, High: 1}, 0
	}
	pad := (p.High - p.Low) * .08
	if pad == 0 {
		pad = max(math.Abs(p.Low)*.01, math.Pow10(-max(0, min(12, precision))))
	}
	p.Low, p.High = p.Low-pad, p.High+pad
	return p, volume
}

// Y maps value to a logical y coordinate between top and bottom.
func (p PriceScale) Y(v, top, bottom float64) float64 {
	if p.isLog() {
		if v <= 0 {
			v = p.Low * 1e-6
			if v <= 0 {
				v = math.SmallestNonzeroFloat64
			}
		}
		logLow, logHigh := math.Log10(p.Low), math.Log10(p.High)
		return top + ((logHigh-math.Log10(v))/(logHigh-logLow))*(bottom-top)
	}
	return top + ((p.High-v)/(p.High-p.Low))*(bottom-top)
}

// ValueAt maps a logical y coordinate between top and bottom to a value.
func (p PriceScale) ValueAt(y, top, bottom float64) float64 {
	if p.isLog() {
		logLow, logHigh := math.Log10(p.Low), math.Log10(p.High)
		logV := logHigh - ((y-top)/(bottom-top))*(logHigh-logLow)
		return math.Pow(10, logV)
	}
	return p.High - ((y-top)/(bottom-top))*(p.High-p.Low)
}
