package klinechart

import "github.com/nsgo-dev/nsgo/core"

// CrosshairState provides the current hovered bar independently of tooltip text.
type CrosshairState struct {
	Pane     PaneID
	Index    int
	Bar      Bar
	Position PlotPoint
}

// Crosshair returns the current hovered bar and pane, if any. This is a
// reactive read when used in an NSGo ContentFunc.
func (c *Chart) Crosshair() (CrosshairState, bool) {
	cursor := c.cursor.Get()
	if !cursor.shown {
		return CrosshairState{}, false
	}
	c.revision.Get()
	g := c.geometry(c.bounds)
	pane := g.Pane(cursor.y)
	i, ok := g.Time.Pick(cursor.x)
	if !ok || pane == "" {
		return CrosshairState{}, false
	}
	if i == c.data.Len()-1 {
		c.tailRevision.Get()
	}
	return CrosshairState{Pane: PaneID(pane), Index: i, Bar: c.data.Bar(i), Position: PlotPoint{min(g.Width, max(0, g.Time.Center(i))), cursor.y}}, true
}

type cursorPart uint8

const (
	cursorVertical cursorPart = iota
	cursorHorizontal
	cursorTooltip
)

type cursorContent struct {
	shown         bool
	bar           Bar
	summary       string
	width, height float64
}

type cursorFrame struct {
	shown                                    bool
	x, y, plotWidth, top, bottom, tipX, tipY float64
	content                                  cursorContent
}

func (c *Chart) makeCursorFrame() cursorFrame {
	cur := c.cursor.Get()
	if !cur.shown {
		return cursorFrame{}
	}
	c.revision.Get()
	g := c.geometry(c.bounds)
	i, ok := g.Time.Pick(cur.x)
	pane := g.Pane(cur.y)
	if !ok || pane == "" {
		return cursorFrame{}
	}
	if i == c.data.Len()-1 {
		c.tailRevision.Get()
	}
	x := min(g.Width, max(0, g.Time.Center(i)))
	width := float64(c.bounds.Width)
	boxW := min(181, width-8)
	tx := x + 11
	if tx+boxW > width-4 {
		tx = x - 11 - boxW
	}
	tx = max(4, min(width-boxW-4, tx))
	summary := c.cursorIndicators(PaneID(pane), i)
	boxH := 68.0
	if summary != "" && g.PriceTop+94 < g.Bottom() {
		boxH += 16
	} else {
		summary = ""
	}
	return cursorFrame{true, x, cur.y, g.Width, g.PriceTop, g.Bottom(), tx, g.PriceTop + 4,
		cursorContent{true, c.data.Bar(i), summary, boxW, boxH}}
}

// Neither a dashed line nor the tooltip needs a viewport-sized raster.
// Fixed-size line strips move by transform (not a layout change) so the
// native backend can reuse them, including when the mouse stays on one bar.
func (c *Chart) cursorLayer(id string, part cursorPart) core.Node {
	const thickness = 4.0
	return core.Canvas{
		TestID: id,
		StyleFunc: func() core.Style {
			f := c.cursorFrame.Get()
			s := core.Style{PointerEvents: core.PointerEventsNone, Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0)}
			if !f.shown {
				s.Opacity = core.Alpha(0)
				s.Width = core.Pt(0)
				s.Height = core.Pt(0)
				return s
			}
			var x, y, w, h float64
			switch part {
			case cursorVertical:
				x, y, w, h = f.x-thickness/2, f.top, thickness, f.bottom-f.top
			case cursorHorizontal:
				x, y, w, h = 0, f.y-thickness/2, f.plotWidth, thickness
			case cursorTooltip:
				x, y, w, h = f.tipX, f.tipY, f.content.width, f.content.height
			}
			s.Width, s.Height = core.Pt(core.Points(w)), core.Pt(core.Points(h))
			s.Transform = core.Transform{TranslateX: core.Points(x), TranslateY: core.Points(y)}
			return s
		},
		Draw: func(d *core.Drawing, size core.Size) {
			w, h := float64(size.Width), float64(size.Height)
			if w <= 0 || h <= 0 {
				return
			}
			if part == cursorTooltip {
				c.drawCursorTooltip(d)
				return
			}
			d.SetLineWidth(1).SetStrokeColor(c.cursorInk.Get()).SetLineDash(4, 4)
			if part == cursorVertical {
				line(d, w/2, 0, w/2, h)
			} else {
				line(d, 0, h/2, w, h/2)
			}
		},
	}
}
func (c *Chart) drawCursorTooltip(d *core.Drawing) {
	v := c.cursorDetails.Get()
	if !v.shown {
		return
	}
	c.appearance.Get()
	d.SetFillColor(c.theme.Tooltip)
	fill(d, 0, 0, v.width, v.height)
	d.SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignStart).SetFillColor(c.theme.Text)
	clip(d, 6, 2, v.width-12, v.height-4)
	b := v.bar
	text(d, c.date(b.Timestamp, "2006-01-02 15:04"), 8, 10)
	text(d, "O "+c.price(b.Open)+"   H "+c.price(b.High), 8, 26)
	text(d, "L "+c.price(b.Low)+"   C "+c.price(b.Close), 8, 42)
	text(d, "VOL "+briefVolume(b.Volume), 8, 58)
	if v.summary != "" {
		text(d, v.summary, 8, 74)
	}
	d.Restore()
}
