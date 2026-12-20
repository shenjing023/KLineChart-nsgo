// Package klinechart is a native NSGo candlestick chart. It requires no WebView.
package klinechart

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// Options customizes a chart. Height defaults to 380 points, Timezone to UTC,
// and Theme to a dark palette. Set PriceDecimals to specify precision,
// including zero; a nil pointer uses two decimal places.
type Options struct {
	Height        core.Points
	TestID        string
	Label         string
	Timezone      *time.Location
	PriceDecimals *int
	Theme         *Theme
}

// Theme contains the drawing colors, including separate rising and falling bars.
type Theme struct {
	Background, Grid, Text, Muted, Rising, Falling, Unchanged, Cursor, Tooltip core.Color
	Average                                                                    [3]core.Color
}

// DarkTheme returns the default dark palette with red up and green down.
func DarkTheme() Theme {
	c := func(hex uint32) core.Color { return core.RGBA(hex, 1) }
	return Theme{c(0x101722), c(0x283345), c(0xe8effc), c(0xa5b3c8),
		c(0xf47578), c(0x38bc95), c(0x9aaac0), c(0xa5b3c8), c(0x27364b),
		[3]core.Color{c(0xf4bb67), c(0x73b7fa), c(0xc9a4f7)}}
}

type cursor struct {
	x, y  float32
	shown bool
}

// Chart owns its data and viewport; create one per mounted View. Call its
// methods on its NSGo engine thread, using Scope.Post for background feeds.
type Chart struct {
	options   Options
	theme     Theme
	precision int
	data      store
	window    viewport
	revision  *core.Signal[uint64]
	cursor    *core.Signal[cursor]
	bounds    core.Size
}

// New creates a chart that lives for the supplied NSGo scope.
func New(cx *core.Scope, options Options) *Chart {
	if options.Height <= 0 {
		options.Height = 380
	}
	if options.TestID == "" {
		options.TestID = "klinechart"
	}
	if options.Label == "" {
		options.Label = "Candlestick and volume chart"
	}
	if options.Timezone == nil {
		options.Timezone = time.UTC
	}
	theme := DarkTheme()
	if options.Theme != nil {
		theme = *options.Theme
	}
	precision := 2
	if options.PriceDecimals != nil {
		precision = min(12, max(0, *options.PriceDecimals))
	}
	c := &Chart{options: options, theme: theme, precision: precision, revision: core.NewSignal(cx, uint64(0)), cursor: core.NewSignal(cx, cursor{})}
	c.window.reset(0)
	return c
}

func (c *Chart) invalidate() { c.revision.Update(func(old uint64) uint64 { return old + 1 }) }

// SetData replaces history atomically and scrolls to the latest bar. bars
// must be ordered by timestamp. The caller retains ownership of the slice.
func (c *Chart) SetData(bars []Bar) error {
	if err := c.data.replace(bars); err != nil {
		return err
	}
	c.window.reset(len(c.data.bars))
	c.cursor.Set(cursor{})
	c.invalidate()
	return nil
}

// UpdateBar replaces the last timestamp or appends a newer bar. A viewport
// already at the latest bar follows the feed; a historical view stays put.
func (c *Chart) UpdateBar(b Bar) error {
	follow := c.window.right == len(c.data.bars)
	appended, err := c.data.update(b)
	if err != nil {
		return err
	}
	if appended && follow {
		c.window.right = len(c.data.bars)
	}
	c.invalidate()
	return nil
}

// VisibleRange exposes the currently visible half-open index range.
func (c *Chart) VisibleRange() Range { c.revision.Get(); return c.window.visible(len(c.data.bars)) }

// PanBars pans toward newer bars with positive deltas, older with negative.
func (c *Chart) PanBars(delta int) {
	before := c.window.right
	c.window.pan(delta, len(c.data.bars))
	if before != c.window.right {
		c.invalidate()
	}
}

// ZoomAt asks for the given number of visible bars and keeps the point
// indicated by anchor (0 left, 1 right) fixed where the history permits.
func (c *Chart) ZoomAt(bars int, anchor float64) {
	before := c.window
	c.window.zoom(bars, anchor, len(c.data.bars))
	if c.window != before {
		c.invalidate()
	}
}

// ScrollToLatest returns the viewport to the latest bar.
func (c *Chart) ScrollToLatest() { c.PanBars(len(c.data.bars)) }

// View returns the native chart node; mount it exactly once.
func (c *Chart) View() core.Node {
	id := c.options.TestID
	point := func(p core.Point) { c.cursor.Set(cursor{float32(p.X), float32(p.Y), true}) }
	hide := func() { c.cursor.Set(cursor{}) }
	geometry := func() geometry {
		return layout(float32(c.bounds.Width), float32(c.bounds.Height), c.window.visible(len(c.data.bars)))
	}
	ratio := func(x core.Points) float64 {
		w := geometry().plotW
		if w == 0 {
			return 0.5
		}
		return float64(x) / float64(w)
	}
	var panDelta int
	var pinchSpan int
	var wheelRemainder float64
	absolute := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Width: core.Pct(100), Height: core.Pct(100)}
	return core.View{
		TestID:   id,
		Style:    core.Style{Width: core.Pct(100), Height: core.Pt(c.options.Height)},
		OnLayout: func(b core.Bounds) { c.bounds = b.Size },
		OnMouseMove: func(e core.MouseEvent) {
			if e.PressedButton == core.MouseButtonNone {
				point(e.Position)
			}
		},
		OnMouseLeave: func(core.MouseEvent) { hide() },
		OnPress: func(e core.PressEvent) {
			if !e.Keyboard {
				point(e.Position)
			}
		},
		PanActivation: core.PanActivation{ActiveOffsetX: 6, FailOffsetY: 8},
		OnPan: func(e core.PanEvent) {
			if e.Phase == core.GestureBegan {
				panDelta = 0
				hide()
			}
			g := geometry()
			if g.step <= 0 {
				return
			}
			d := int(math.Round(-float64(e.Translation.X) / float64(g.step)))
			c.PanBars(d - panDelta)
			panDelta = d
		},
		OnPinch: func(e core.GestureEvent) {
			if e.Phase == core.GestureBegan || pinchSpan == 0 {
				pinchSpan = c.window.span
				hide()
			}
			if e.Phase == core.GestureChanged && e.Value > 0 {
				span := min(maxBars, max(minBars, float64(pinchSpan)/float64(e.Value)))
				c.ZoomAt(int(math.Round(span)), ratio(e.Position.X))
			}
		},
		OnWheel: func(e core.WheelEvent) {
			g := geometry()
			if g.step <= 0 || e.Position.X < 0 || float32(e.Position.X) >= g.plotW {
				return
			}
			if e.Touchpad {
				if e.Phase == core.GestureBegan {
					wheelRemainder = 0
				}
				wheelRemainder += float64(e.Delta.X) / float64(g.step)
				delta := int(wheelRemainder)
				wheelRemainder -= float64(delta)
				c.PanBars(delta)
				return
			}
			if e.Delta.Y == 0 {
				return
			}
			factor := math.Exp(min(2, max(-2, float64(e.Delta.Y)/240)))
			c.ZoomAt(int(math.Round(float64(c.window.span)*factor)), ratio(e.Position.X))
		},
		Children: []core.Node{
			core.View{PointerEvents: core.PointerEventsNone, Style: absolute, Children: []core.Node{
				core.Canvas{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, TestID: id + "-plot", Label: c.options.Label, Draw: c.drawPlot},
			}},
			core.View{PointerEvents: core.PointerEventsNone, Style: absolute, Children: []core.Node{
				core.Canvas{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, TestID: id + "-cursor", Draw: c.drawCursor},
			}},
		},
	}
}
