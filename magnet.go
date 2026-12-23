package klinechart

import (
	"errors"
	"math"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// MagnetMode controls how drawing anchors snap to OHLC prices on PricePane.
type MagnetMode string

// Magnet modes for drawing anchors and the range ruler.
const (
	MagnetOff    MagnetMode = "off"
	MagnetWeak   MagnetMode = "weak"   // Snaps when within 16 logical pt of nearest OHLC price.
	MagnetStrong MagnetMode = "strong" // Always snaps to nearest OHLC price of the hit bar.
)

const magnetWeakThreshold = 16.0

// ErrMagnet reports an unsupported MagnetMode.
var ErrMagnet = errors.New("invalid magnet mode")

// Valid reports whether m is a recognized MagnetMode.
func (m MagnetMode) Valid() bool {
	return m == MagnetOff || m == MagnetWeak || m == MagnetStrong
}

// MagnetMode returns the active OHLC magnet mode (default MagnetOff).
func (c *Chart) MagnetMode() MagnetMode {
	if c.magnetMode == "" {
		return MagnetOff
	}
	return c.magnetMode
}

// SetMagnetMode updates the OHLC magnet mode for drawing and measurement tools.
func (c *Chart) SetMagnetMode(mode MagnetMode) error {
	if !mode.Valid() {
		return ErrMagnet
	}
	c.magnetMode = mode
	if c.effectiveMagnetMode() == MagnetOff {
		c.clearMagnetSnap()
	}
	return nil
}

func isControlKey(key string) bool {
	k := strings.ToLower(key)
	return strings.HasPrefix(k, "control") || k == "ctrl"
}

func (c *Chart) effectiveMagnetMode() MagnetMode {
	m := c.MagnetMode()
	if !c.ctrlHeld {
		return m
	}
	if m == MagnetOff {
		return MagnetWeak
	}
	return MagnetOff
}

func (c *Chart) setMagnetSnap(dp *DataPoint) {
	if dp == nil {
		c.clearMagnetSnap()
		return
	}
	if c.magnetSnap != nil && *c.magnetSnap == *dp {
		return
	}
	v := *dp
	c.magnetSnap = &v
	c.drawing.touch()
}

func (c *Chart) clearMagnetSnap() {
	if c.magnetSnap == nil {
		return
	}
	c.magnetSnap = nil
	c.drawing.touch()
}

// snapDataAt resolves p to a DataPoint and applies OHLC magnet snapping on PricePane.
// The second return value reports whether magnet snapping modified the price.
func (c *Chart) snapDataAt(f coordinateFrame, p PlotPoint) (DataPoint, bool, bool) {
	dp, ok := c.dataAt(f, p)
	if !ok {
		return DataPoint{}, false, false
	}
	mode := c.effectiveMagnetMode()
	if mode == MagnetOff || dp.Pane != PricePane {
		return dp, false, true
	}
	i, found := f.geometry.Time.Pick(p.X)
	axis, scale, visible := f.axis(PricePane)
	if !found || !visible {
		return dp, false, true
	}
	bar := c.data.Bar(i)
	candidates := [4]float64{bar.Open, bar.High, bar.Low, bar.Close}
	bestDist := math.Inf(1)
	bestVal := dp.Value
	foundBest := false
	for _, val := range candidates {
		if !chartcore.Finite(val) {
			continue
		}
		y := scale.Y(val, axis.Top, axis.Bottom)
		if !chartcore.Finite(y) {
			continue
		}
		dist := math.Abs(p.Y - y)
		if dist < bestDist {
			bestDist = dist
			bestVal = val
			foundBest = true
		}
	}
	if !foundBest {
		return dp, false, true
	}
	if mode == MagnetStrong || (mode == MagnetWeak && bestDist <= magnetWeakThreshold) {
		dp.Value = bestVal
		return dp, true, true
	}
	return dp, false, true
}

func (c *Chart) snapHorizontalValue(f coordinateFrame, p PlotPoint, axis chartcore.PaneBounds, scale chartcore.PriceScale, pane PaneID) (float64, *DataPoint) {
	y := min(axis.Bottom, max(axis.Top, p.Y))
	val := scale.ValueAt(y, axis.Top, axis.Bottom)
	if pane != PricePane || c.effectiveMagnetMode() == MagnetOff {
		return val, nil
	}
	clamped := PlotPoint{p.X, min(axis.Bottom-1e-6, max(axis.Top, p.Y))}
	dp, snapped, ok := c.snapDataAt(f, clamped)
	if ok && snapped {
		return dp.Value, &dp
	}
	return val, nil
}

// paintMagnetRing draws a 4 pt octagonal highlight ring using verified path commands.
func paintMagnetRing(d *core.Drawing, center PlotPoint, ink core.Color) {
	const r = 4.0
	const k = r * 0.7071067811865476
	pts := [8]PlotPoint{
		{center.X + r, center.Y},
		{center.X + k, center.Y + k},
		{center.X, center.Y + r},
		{center.X - k, center.Y + k},
		{center.X - r, center.Y},
		{center.X - k, center.Y - k},
		{center.X, center.Y - r},
		{center.X + k, center.Y - k},
	}
	d.SetStrokeColor(ink).SetLineWidth(1.5).BeginPath()
	d.MoveTo(float32(pts[0].X), float32(pts[0].Y))
	for i := 1; i < len(pts); i++ {
		d.LineTo(float32(pts[i].X), float32(pts[i].Y))
	}
	d.LineTo(float32(pts[0].X), float32(pts[0].Y))
	d.Stroke()
}
