package klinechart

import (
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

const badgeHeight = 18.0

type displayBadge struct {
	x, y  float64
	paint badgePaint
}

type badgeGeom struct {
	x, y, width, height float64
}

type badgePaint struct {
	label         string
	width, height float64
	fg, bg        core.Color
	border        core.Color
}

func (c *Chart) normalDisplayFrame(size core.Size) coordinateFrame {
	g := c.geometry(size)
	p, v, scales := c.paneScales(g, g.Time.Visible())
	return coordinateFrame{g, p, v, scales}
}

// Axis labels must agree with the retained price drawing. A translated
// drag strip can retain a wider scale than the columns currently visible.
func (c *Chart) displayFrame() coordinateFrame {
	if tile := c.slide.Get(); tile != nil {
		return coordinateFrame{tile.geometry, tile.price, tile.volume, tile.panes}
	}
	return c.baseDisplay.Get()
}

// SetCursorAxisBadgesVisible toggles cursor value and time labels. The
// marker is independent from the existing crosshair and OHLCV tooltip.
func (c *Chart) SetCursorAxisBadgesVisible(visible bool) { c.cursorBadges.Set(visible) }

// CursorAxisBadgesVisible reports whether cursor axis labels are enabled.
func (c *Chart) CursorAxisBadgesVisible() bool { return c.cursorBadges.Get() }

func (c *Chart) makeCursorValueBadge() displayBadge {
	if !c.cursorBadges.Get() {
		return displayBadge{}
	}
	f := c.cursorFrame.Get()
	if !f.shown || f.remote {
		return displayBadge{}
	}
	axis, scale, ok := c.displayFrame().axis(f.pane)
	if !ok {
		return displayBadge{}
	}
	value := scale.ValueAt(f.y, axis.Top, axis.Bottom)
	if !chartcore.Finite(value) {
		return displayBadge{}
	}
	c.appearance.Get()
	var label string
	switch f.pane {
	case PricePane:
		label = c.axisPriceLabel(scale, value)
	case VolumePane:
		label = briefVolume(value)
	default:
		label = shortNumber(value)
	}
	return c.rightBadge(f.plotWidth, axis, f.y, label, c.theme.Tooltip, c.theme.Text)
}

func (c *Chart) rightBadge(width float64, axis chartcore.PaneBounds, y float64, label string, bg, fg core.Color) displayBadge {
	w := float64(c.bounds.Width) - width - 2
	h := min(badgeHeight, axis.Bottom-axis.Top)
	if w < 12 || h < 10 || !chartcore.Finite(y) {
		return displayBadge{}
	}
	return displayBadge{width + 1, min(axis.Bottom-h, max(axis.Top, y-h/2)), badgePaint{label, w, h, fg, bg, c.theme.Grid}}
}

func (c *Chart) makeCursorTimeBadge() displayBadge {
	if !c.cursorBadges.Get() {
		return displayBadge{}
	}
	f := c.cursorFrame.Get()
	if !f.shown {
		return displayBadge{}
	}
	c.appearance.Get()
	format, clock := "2006-01-02 15:04", true
	switch strings.ToLower(c.series.Interval) {
	case "1d", "d", "1w", "w", "1mo":
		format, clock = "2006-01-02", false
	}
	if f.plotWidth < 115 && clock {
		format = "01-02 15:04"
	}
	if f.plotWidth < 75 {
		if clock {
			format = "15:04"
		} else {
			format = "01-02"
		}
	}
	w, y := min(f.plotWidth, 108), f.bottom+5
	h := min(badgeHeight, float64(c.bounds.Height)-y)
	if w < 24 || h < 10 {
		return displayBadge{}
	}
	return displayBadge{min(f.plotWidth-w, max(0, f.x-w/2)), y,
		badgePaint{c.date(f.barTS, format), w, h, c.theme.Text, c.theme.Tooltip, c.theme.Grid}}
}

// Each badge separates geometry from paint: a position-only change is a native
// transform without re-recording Draw, and a text-only change skips StyleFunc.
func (c *Chart) badgeLayer(sc *core.Scope, id string, b *core.Memo[displayBadge]) core.Node {
	geom := core.NewMemo(sc, func() badgeGeom {
		v := b.Get()
		return badgeGeom{v.x, v.y, v.paint.width, v.paint.height}
	})
	paint := core.NewMemo(sc, func() badgePaint { return b.Get().paint })
	return core.Canvas{
		TestID: id,
		StyleFunc: func() core.Style {
			v := geom.Get()
			return core.Style{PointerEvents: core.PointerEventsNone, Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0),
				Width: core.Pt(core.Points(v.width)), Height: core.Pt(core.Points(v.height)),
				Transform: core.Transform{TranslateX: core.Points(v.x), TranslateY: core.Points(v.y)}}
		},
		Draw: func(d *core.Drawing, _ core.Size) {
			drawBadge(d, paint.Get())
		},
	}
}

func drawBadge(d *core.Drawing, v badgePaint) {
	if v.label == "" || v.width <= 0 || v.height <= 0 {
		return
	}
	roundedPanel(d, 0, 0, v.width, v.height, v.bg, v.border, 1, uiBorderWidth)
	clip(d, 1, 0, v.width-2, v.height)
	d.SetFillColor(v.fg).SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignCenter)
	text(d, v.label, v.width/2, v.height/2)
	d.Restore()
}
