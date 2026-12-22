package klinechart

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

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
	cursorIndicatorReadout
)

type cursorContent struct {
	shown          bool
	bar            Bar
	priorChange    float64
	hasPriorChange bool
	width, height  float64
}

type cursorFrame struct {
	index                                    int
	pane                                     PaneID
	shown                                    bool
	x, y, plotWidth, top, bottom, tipX, tipY float64
	content                                  cursorContent
	readout                                  indicatorReadout
	readoutY                                 float64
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
	bar := c.data.Bar(i)
	top := g.Top()
	tipY := top + 4
	boxH := min(84.0, g.Bottom()-tipY)
	change, hasChange := 0.0, false
	if i > 0 {
		if prior := c.data.Bar(i - 1).Close; prior > 0 {
			if percent := 100 * ((bar.Close - prior) / prior); chartcore.Finite(percent) {
				change, hasChange = percent, true
			}
		}
	}
	// Prefer the hovered pane. Fit actual reserved rows in that pane
	// and leave the OHLC box and time ruler untouched.
	readoutY := tipY + boxH + 4
	var readout indicatorReadout
	if axis, found := g.Bounds(pane); found && !c.paneLegendsVisible() {
		firstY := max(readoutY, axis.Top)
		room := min(maxReadoutRows, int((axis.Bottom-firstY-readoutMargin)/readoutRowHeight))
		readout = c.cursorIndicators(PaneID(pane), i, room, boxW)
		if readout.count > 0 {
			readoutY = min(max(firstY, axis.Top+4), axis.Bottom-readout.height)
		}
	}
	return cursorFrame{
		shown: true, pane: PaneID(pane), index: i, x: x, y: cur.y, plotWidth: g.Width, top: top, bottom: g.Bottom(),
		tipX: tx, tipY: tipY,
		content: cursorContent{true, bar, change, hasChange, boxW, boxH},
		readout: readout, readoutY: readoutY,
	}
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
			case cursorIndicatorReadout:
				x, y, w, h = f.tipX, f.readoutY, f.readout.width, f.readout.height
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
			switch part {
			case cursorTooltip:
				c.drawCursorTooltip(d)
				return
			case cursorIndicatorReadout:
				c.drawCursorReadout(d)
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
	// Keep all five rows as the plot approaches its 140pt minimum.
	// At standard height this is the original 16pt spacing.
	step := (v.height - 4) / 5
	rowY := func(i int) float64 { return 2 + (float64(i)+.5)*step }
	text(d, c.date(b.Timestamp, "2006-01-02 15:04"), 8, rowY(0))
	text(d, "O "+c.price(b.Open)+"   H "+c.price(b.High), 8, rowY(1))
	text(d, "L "+c.price(b.Low)+"   C "+c.price(b.Close), 8, rowY(2))
	text(d, "VOL "+briefVolume(b.Volume), 8, rowY(3))
	change := "—"
	if v.hasPriorChange {
		if math.Abs(v.priorChange) < 10_000 {
			change = fmt.Sprintf("%+.2f%%", v.priorChange)
		} else {
			change = shortNumber(v.priorChange) + "%"
		}
	}
	text(d, "Prev "+change, 8, rowY(4))
	d.Restore()
}

// Keep a separate retained readout so changing panes doesn't repaint the
// OHLC box, price plot, or crosshair strips. Values remain right-aligned.
func (c *Chart) drawCursorReadout(d *core.Drawing) {
	r := c.cursorReadout.Get()
	if r.count == 0 {
		return
	}
	c.appearance.Get()
	d.SetFillColor(c.theme.Tooltip)
	fill(d, 0, 0, r.width, r.height)
	d.SetTextBaseline(core.BaselineMiddle).SetFillColor(c.theme.Text)
	clip(d, 6, 2, r.width-12, r.height-4)
	for i := 0; i < r.count; i++ {
		row := r.labels[i]
		y := 11 + readoutRowHeight*float64(i)
		name := row.name
		available := r.width - 24 - float64(d.MeasureText(row.value, smallFont))
		if r.omitted > 0 && r.height < 24 {
			// At the minimum height give the single visible row priority.
			name += " …"
		}
		if available > 0 && float64(d.MeasureText(name, smallFont)) > available {
			runes := []rune(name)
			for len(runes) > 0 {
				runes = runes[:len(runes)-1]
				name = string(runes) + "…"
				if float64(d.MeasureText(name, smallFont)) <= available {
					break
				}
			}
		}
		d.SetTextAlign(core.TextAlignStart)
		text(d, name, 8, y)
		d.SetTextAlign(core.TextAlignEnd)
		text(d, row.value, r.width-8, y)
	}
	if r.omitted > 0 && r.height >= 24 {
		d.SetTextAlign(core.TextAlignStart)
		text(d, fmt.Sprintf("+%d more", r.omitted), 8, 11+readoutRowHeight*float64(r.count))
	}
	d.Restore()
}
