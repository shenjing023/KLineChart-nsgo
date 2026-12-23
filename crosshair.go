package klinechart

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// TooltipMode controls how the chart displays the OHLCV readout.
type TooltipMode string

// Tooltip placement modes for the OHLCV readout.
const (
	TooltipFloating TooltipMode = "floating"
	TooltipFixed    TooltipMode = "fixed"
	TooltipHidden   TooltipMode = "hidden"
)

// ErrTooltipMode is returned when an unsupported TooltipMode is passed to SetTooltipMode.
var ErrTooltipMode = errors.New("invalid tooltip mode")

const (
	fixedTooltipY      = 4.0
	fixedTooltipHeight = 16.0
)

// Valid reports whether m is a supported TooltipMode.
func (m TooltipMode) Valid() bool {
	return m == TooltipFloating || m == TooltipFixed || m == TooltipHidden
}

func (c *Chart) tooltipModeValue() TooltipMode {
	if c.tooltipMode == nil {
		return TooltipFloating
	}
	return c.tooltipMode.Get()
}

// TooltipMode returns the current OHLCV tooltip display mode.
func (c *Chart) TooltipMode() TooltipMode { return c.tooltipModeValue() }

// SetTooltipMode switches between floating tooltip, fixed top bar, and hidden tooltip.
func (c *Chart) SetTooltipMode(mode TooltipMode) error {
	if !mode.Valid() {
		return ErrTooltipMode
	}
	prev := c.tooltipModeValue()
	if prev == mode {
		return nil
	}
	c.scope.Batch(func() {
		c.tooltipMode.Set(mode)
		if prev == TooltipFixed || mode == TooltipFixed {
			c.invalidate()
		}
	})
	return nil
}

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
	barTS                                    int64
	pane                                     PaneID
	shown                                    bool
	remote                                   bool
	x, y, plotWidth, top, bottom, tipX, tipY float64
	content                                  cursorContent
	readout                                  indicatorReadout
	readoutY                                 float64
}

func (c *Chart) makeCursorFrame() cursorFrame {
	cur := c.cursor.Get()
	if !cur.shown {
		if c.syncedCursor == nil {
			return cursorFrame{}
		}
		sc := c.syncedCursor.Get()
		if !sc.shown {
			return cursorFrame{}
		}
		c.revision.Get()
		g := c.geometry(c.bounds)
		i, ok := c.resolveSyncedIndex(sc)
		if !ok {
			return cursorFrame{}
		}
		x := g.Time.Center(i)
		if x < 0 || x > g.Width {
			return cursorFrame{}
		}
		if i == c.data.Len()-1 {
			c.tailRevision.Get()
		}
		return cursorFrame{
			shown: true, remote: true, index: i, barTS: c.data.Bar(i).Timestamp,
			x: x, plotWidth: g.Width, top: g.Top(), bottom: g.Bottom(),
		}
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
	mode := c.tooltipModeValue()
	var content cursorContent
	readoutY := tipY + boxH + 4
	switch mode {
	case TooltipFloating:
		content = cursorContent{true, bar, change, hasChange, boxW, boxH}
	case TooltipFixed:
		readoutY = max(tipY, fixedTooltipY+fixedTooltipHeight+2)
	case TooltipHidden:
		readoutY = tipY
	}
	// Prefer the hovered pane. Fit actual reserved rows in that pane
	// and leave the OHLC box and time ruler untouched.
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
		shown: true, pane: PaneID(pane), index: i, barTS: bar.Timestamp, x: x, y: cur.y, plotWidth: g.Width, top: top, bottom: g.Bottom(),
		tipX: tx, tipY: tipY,
		content: content,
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
			px := newPixelAlign(c.pixelRatio(), 0)
			switch part {
			case cursorVertical:
				x, y, w, h = px.strokeX(f.x)-thickness/2, f.top, thickness, f.bottom-f.top
			case cursorHorizontal:
				if f.remote {
					s.Opacity = core.Alpha(0)
					s.Width = core.Pt(0)
					s.Height = core.Pt(0)
					return s
				}
				x, y, w, h = 0, px.strokeY(f.y)-thickness/2, f.plotWidth, thickness
			case cursorTooltip:
				if f.remote || !f.content.shown || f.content.width <= 0 || f.content.height <= 0 {
					s.Opacity = core.Alpha(0)
					s.Width = core.Pt(0)
					s.Height = core.Pt(0)
					return s
				}
				x, y, w, h = f.tipX, f.tipY, f.content.width, f.content.height
			case cursorIndicatorReadout:
				if f.remote || f.readout.count == 0 {
					s.Opacity = core.Alpha(0)
					s.Width = core.Pt(0)
					s.Height = core.Pt(0)
					return s
				}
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
			default:
				// The crosshair lines share the stroke below.
			}
			d.SetLineWidth(float32(newPixelAlign(c.pixelRatio(), 0).width())).SetStrokeColor(c.cursorInk.Get()).SetLineDash(4, 4)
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
	roundedPanel(d, 0, 0, v.width, v.height, c.theme.Tooltip, c.theme.Grid, 1, 1)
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
	roundedPanel(d, 0, 0, r.width, r.height, c.theme.Tooltip, c.theme.Grid, 1, 1)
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

type fixedTooltipGeom struct {
	width, height float64
}

type fixedTooltipPaint struct {
	width, height  float64
	bar            Bar
	priorChange    float64
	hasPriorChange bool
	changeDir      int8
	bg             core.Color
	border         core.Color
	text           core.Color
	rising         core.Color
	falling        core.Color
	unchanged      core.Color
}

func (c *Chart) makeFixedTooltip(g chartcore.Geometry) fixedTooltipPaint {
	if g.Width < 26 {
		return fixedTooltipPaint{}
	}
	c.appearance.Get()
	c.plotRevision.Get()
	i := c.legendIndex.Get()
	n := c.data.Len()
	if i < 0 || i >= n {
		return fixedTooltipPaint{}
	}
	if i == n-1 {
		c.dataRevision.Get()
	}
	bar := c.data.Bar(i)
	change, hasChange := 0.0, false
	var dir int8
	if i > 0 {
		prior := c.data.Bar(i - 1).Close
		if bar.Close > prior {
			dir = 1
		} else if bar.Close < prior {
			dir = -1
		}
		if prior > 0 {
			if percent := 100 * ((bar.Close - prior) / prior); chartcore.Finite(percent) {
				change, hasChange = percent, true
			}
		}
	}
	t := c.theme
	return fixedTooltipPaint{
		width:          g.Width,
		height:         fixedTooltipHeight,
		bar:            bar,
		priorChange:    change,
		hasPriorChange: hasChange,
		changeDir:      dir,
		bg:             t.Background,
		border:         t.Grid,
		text:           t.Text,
		rising:         t.Rising,
		falling:        t.Falling,
		unchanged:      t.Unchanged,
	}
}

func (c *Chart) fixedTooltipLayer(id string) core.Node {
	return core.Dynamic(func(sc *core.Scope) core.Node {
		if c.tooltipModeValue() != TooltipFixed {
			return nil
		}
		geom := core.NewMemo(sc, func() fixedTooltipGeom {
			c.plotRevision.Get()
			g := c.geometry(c.bounds)
			if g.Width < 26 || c.data.Len() == 0 {
				return fixedTooltipGeom{}
			}
			return fixedTooltipGeom{width: g.Width, height: fixedTooltipHeight}
		})
		paint := core.NewMemo(sc, func() fixedTooltipPaint {
			c.plotRevision.Get()
			return c.makeFixedTooltip(c.geometry(c.bounds))
		})
		return core.Canvas{
			TestID: id,
			StyleFunc: func() core.Style {
				g := geom.Get()
				s := core.Style{
					PointerEvents: core.PointerEventsNone,
					Position:      core.Absolute,
					Top:           core.Pt(0),
					Left:          core.Pt(0),
				}
				if g.width <= 0 || g.height <= 0 {
					s.Opacity = core.Alpha(0)
					s.Width = core.Pt(0)
					s.Height = core.Pt(0)
					return s
				}
				s.Width = core.Pt(core.Points(g.width))
				s.Height = core.Pt(core.Points(g.height))
				s.Transform = core.Transform{TranslateY: core.Points(fixedTooltipY)}
				return s
			},
			Draw: func(d *core.Drawing, _ core.Size) {
				c.drawFixedTooltip(d, paint.Get())
			},
		}
	})
}

func (c *Chart) drawFixedTooltip(d *core.Drawing, p fixedTooltipPaint) {
	if p.width <= 0 || p.height <= 0 {
		return
	}
	changeInk := p.unchanged
	if p.changeDir > 0 {
		changeInk = p.rising
	} else if p.changeDir < 0 {
		changeInk = p.falling
	}
	changeText := "—"
	if p.hasPriorChange {
		if math.Abs(p.priorChange) < 10_000 {
			changeText = fmt.Sprintf("%+.2f%%", p.priorChange)
		} else {
			changeText = shortNumber(p.priorChange) + "%"
		}
	}
	var tokens [7]legendToken
	tokens[0] = legendToken{text: c.date(p.bar.Timestamp, "2006-01-02 15:04"), ink: p.text}
	tokens[1] = legendToken{text: "O " + c.price(p.bar.Open), ink: p.text}
	tokens[2] = legendToken{text: "H " + c.price(p.bar.High), ink: p.text}
	tokens[3] = legendToken{text: "L " + c.price(p.bar.Low), ink: p.text}
	tokens[4] = legendToken{text: "C " + c.price(p.bar.Close), ink: changeInk}
	tokens[5] = legendToken{text: "VOL " + briefVolume(p.bar.Volume), ink: p.text}
	tokens[6] = legendToken{text: changeText, ink: changeInk}

	clip(d, 0, 0, p.width, p.height)
	d.SetTextAlign(core.TextAlignStart).SetTextBaseline(core.BaselineMiddle)
	decimals := strings.Repeat("0", c.precision)
	if c.precision > 0 {
		decimals = "." + decimals
	}
	priceReserve := float64(d.MeasureText("O -0000"+decimals, smallFont))
	volumeReserve := float64(d.MeasureText("VOL 999.9T", smallFont))
	changeReserve := float64(d.MeasureText("-00000.00%", smallFont))
	var xs [len(tokens)]float64
	drawn := 0
	ellipsis := false
	x := 7.0
	endX := x
	for i, seg := range tokens {
		w := float64(d.MeasureText(seg.text, smallFont))
		switch i {
		case 1, 2, 3, 4:
			w = max(w, priceReserve)
		case 5:
			w = max(w, volumeReserve)
		case 6:
			w = max(w, changeReserve)
		}
		if x+w+6 > p.width {
			if i == 0 && p.width > 28 {
				xs[0] = x
				drawn = 1
				endX = p.width
			} else if x+13 <= p.width {
				ellipsis = true
				endX = x + 12
			}
			break
		}
		xs[i] = x
		drawn = i + 1
		endX = x + w + 5
		x += w + 10
	}
	if drawn > 0 || ellipsis {
		roundedPanel(d, 4, 0, min(p.width-4, endX-4), p.height, p.bg, p.border, .85, 1)
		midY := p.height / 2
		for i := 0; i < drawn; i++ {
			d.SetFillColor(tokens[i].ink)
			text(d, tokens[i].text, xs[i], midY)
		}
		if ellipsis {
			d.SetFillColor(p.text)
			text(d, "…", x, midY)
		}
	}
	d.Restore()
}
