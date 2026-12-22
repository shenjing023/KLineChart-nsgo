package klinechart

import (
	"sort"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

var markerFont = core.Font{Size: 10, Weight: 600}

func hasMarkerAt(items []BarMarker, ts int64) bool {
	idx := sort.Search(len(items), func(i int) bool { return items[i].Timestamp >= ts })
	return idx < len(items) && items[idx].Timestamp == ts
}

type markerStackSlot struct {
	pane   PaneID
	pos    MarkerPosition
	offset float64
}

func (c *Chart) paintMarkers(d *core.Drawing, f coordinateFrame) {
	items := c.markers.items
	g := f.geometry
	r := g.Time.Visible()
	if len(items) == 0 || r.From >= r.To || g.Width <= 0 || c.data.Len() == 0 {
		return
	}
	minTS := c.data.Bar(r.From).Timestamp
	maxTS := c.data.Bar(r.To - 1).Timestamp
	lo := sort.Search(len(items), func(i int) bool { return items[i].Timestamp >= minTS })
	hi := sort.Search(len(items), func(i int) bool { return items[i].Timestamp > maxTS })
	if lo >= hi {
		return
	}

	t := c.theme
	legendsOn := c.paneLegendsVisible()

	var stacks [16]markerStackSlot
	stackCount := 0
	lastTS := int64(0)
	hasLastTS := false
	lastBarIdx := -1

	d.SetTextBaseline(core.BaselineMiddle)

	for i := lo; i < hi; i++ {
		m := items[i]
		if !hasLastTS || m.Timestamp != lastTS {
			lastTS = m.Timestamp
			hasLastTS = true
			stackCount = 0
			idx, ok := c.data.Index(m.Timestamp)
			if !ok || idx < r.From || idx >= r.To {
				lastBarIdx = -1
			} else {
				lastBarIdx = idx
			}
		}
		if lastBarIdx < 0 {
			continue
		}

		bounds, scale, ok := f.axis(m.Pane)
		if !ok || bounds.Bottom <= bounds.Top {
			continue
		}

		topPad := 6.0
		if m.Pane != PricePane && legendsOn {
			topPad = legendRowHeight + 6
		}
		bar := c.data.Bar(lastBarIdx)
		var barY float64
		switch m.Pane {
		case PricePane:
			switch m.Position {
			case MarkerAboveBar:
				barY = scale.Y(bar.High, bounds.Top, bounds.Bottom)
			case MarkerBelowBar:
				barY = scale.Y(bar.Low, bounds.Top, bounds.Bottom)
			default:
				barY = scale.Y((bar.Open+bar.Close)/2, bounds.Top, bounds.Bottom)
			}
		case VolumePane:
			switch m.Position {
			case MarkerAboveBar:
				barY = scale.Y(bar.Volume, bounds.Top, bounds.Bottom)
			case MarkerBelowBar:
				barY = scale.Y(0, bounds.Top, bounds.Bottom)
			default:
				barY = scale.Y(bar.Volume/2, bounds.Top, bounds.Bottom)
			}
		default:
			switch m.Position {
			case MarkerAboveBar:
				barY = bounds.Top + topPad
			case MarkerBelowBar:
				barY = bounds.Bottom - 6
			default:
				barY = (bounds.Top + topPad + bounds.Bottom - 6) / 2
			}
		}

		if !chartcore.Finite(barY) || barY < bounds.Top-8 || barY > bounds.Bottom+8 {
			continue
		}

		// Find or allocate stack slot for (Pane, Position) on this bar.
		slotIdx := -1
		for j := range stackCount {
			if stacks[j].pane == m.Pane && stacks[j].pos == m.Position {
				slotIdx = j
				break
			}
		}
		offset := 0.0
		if slotIdx >= 0 {
			offset = stacks[slotIdx].offset
		} else if stackCount < len(stacks) {
			slotIdx = stackCount
			stacks[slotIdx] = markerStackSlot{pane: m.Pane, pos: m.Position}
			stackCount++
		}

		step := 14.0
		if m.Shape != MarkerText && m.Text != "" {
			step = 22.0
		}
		if slotIdx >= 0 {
			stacks[slotIdx].offset += step
		}

		var y float64
		switch m.Position {
		case MarkerAboveBar:
			y = barY - 10 - offset
		case MarkerBelowBar:
			y = barY + 10 + offset
		default:
			y = barY - offset
		}
		minY := bounds.Top + topPad
		maxY := bounds.Bottom - 6
		if minY > maxY {
			y = (bounds.Top + bounds.Bottom) / 2
		} else {
			y = min(maxY, max(minY, y))
		}

		x := g.Time.Center(lastBarIdx)
		ink := m.Color
		if ink == 0 {
			switch m.Shape {
			case MarkerArrowUp:
				ink = t.Rising
			case MarkerArrowDown:
				ink = t.Falling
			default:
				ink = t.Text
			}
		}
		textInk := m.TextColor
		if textInk == 0 {
			if m.Shape == MarkerText {
				textInk = ink
			} else {
				textInk = t.Text
			}
		}

		clip(d, 0, bounds.Top, g.Width, bounds.Bottom-bounds.Top)
		drawMarkerGlyph(d, m, x, y, ink, textInk)
		d.Restore()
	}
}

func drawMarkerGlyph(d *core.Drawing, m BarMarker, x, y float64, ink, textInk core.Color) {
	fx, fy := float32(x), float32(y)
	switch m.Shape {
	case MarkerArrowUp:
		d.SetFillColor(ink).BeginPath().
			MoveTo(fx, fy-5).
			LineTo(fx-4.5, fy+4).
			LineTo(fx+4.5, fy+4).
			ClosePath().Fill()
	case MarkerArrowDown:
		d.SetFillColor(ink).BeginPath().
			MoveTo(fx, fy+5).
			LineTo(fx-4.5, fy-4).
			LineTo(fx+4.5, fy-4).
			ClosePath().Fill()
	case MarkerSquare:
		d.SetFillColor(ink).FillRect(fx-3.5, fy-3.5, 7, 7)
	case MarkerCircle:
		const r, k = float32(4.0), float32(2.8)
		d.SetFillColor(ink).BeginPath().
			MoveTo(fx, fy-r).
			LineTo(fx+k, fy-k).
			LineTo(fx+r, fy).
			LineTo(fx+k, fy+k).
			LineTo(fx, fy+r).
			LineTo(fx-k, fy+k).
			LineTo(fx-r, fy).
			LineTo(fx-k, fy-k).
			ClosePath().Fill()
	case MarkerText:
		if m.Text != "" {
			d.SetFillColor(textInk).SetTextAlign(core.TextAlignCenter).FillText(m.Text, fx, fy, markerFont)
		}
		return
	}

	if m.Text != "" {
		d.SetFillColor(textInk)
		switch m.Position {
		case MarkerAboveBar:
			d.SetTextAlign(core.TextAlignCenter).FillText(m.Text, fx, fy-11, markerFont)
		case MarkerBelowBar:
			d.SetTextAlign(core.TextAlignCenter).FillText(m.Text, fx, fy+11, markerFont)
		default:
			d.SetTextAlign(core.TextAlignStart).FillText(m.Text, fx+7, fy, markerFont)
		}
	}
}
