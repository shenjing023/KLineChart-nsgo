package main

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/nsgo/core"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

type btnVariant uint8

const (
	btnGhost btnVariant = iota
	btnSegment
	btnCard
)

type btnOpts struct {
	id         string
	label      string
	labelFunc  func() string
	icon       string
	w, h       float64
	variant    btnVariant
	active     func() bool
	disabled   func() bool
	onClick    func()
	onHover    func(bool)
	skin       skinSpec
	fontSize   core.Points
	railAccent bool
}

type quoteSnap struct {
	bar       chart.Bar
	prevClose float64
	hasPrev   bool
	valid     bool
}

// roundRectPath approximates a smooth rounded rectangle using only MoveTo/LineTo.
func roundRectPath(d *core.Drawing, x, y, w, h, r float64) {
	if w <= 0 || h <= 0 {
		return
	}
	r = min(r, min(w/2, h/2))
	d.BeginPath()
	if r <= 0.5 {
		d.Rect(float32(x), float32(y), float32(w), float32(h))
		return
	}
	const steps = 4
	corners := [4]struct{ cx, cy, a0 float64 }{
		{x + w - r, y + r, -math.Pi / 2},
		{x + w - r, y + h - r, 0},
		{x + r, y + h - r, math.Pi / 2},
		{x + r, y + r, math.Pi},
	}
	first := true
	for _, c := range corners {
		for s := 0; s <= steps; s++ {
			a := c.a0 + (math.Pi/2)*float64(s)/steps
			px := float32(c.cx + r*math.Cos(a))
			py := float32(c.cy + r*math.Sin(a))
			if first {
				d.MoveTo(px, py)
				first = false
			} else {
				d.LineTo(px, py)
			}
		}
	}
	d.LineTo(float32(x+w-r), float32(y))
}

func fillRoundRect(d *core.Drawing, x, y, w, h, r float64, fill core.Color) {
	roundRectPath(d, x, y, w, h, r)
	d.SetFillColor(fill).Fill()
}

func strokeRoundRect(d *core.Drawing, x, y, w, h, r float64, stroke core.Color) {
	roundRectPath(d, x, y, w, h, r)
	d.SetStrokeColor(stroke).SetLineWidth(1).Stroke()
}

// drawBrandLogo paints the KLineChart-nsgo miniature candlestick emblem.
func drawBrandLogo(d *core.Drawing, x, y, size float64) {
	r := size * 0.24
	fillRoundRect(d, x, y, size, size, r, rgb(0x101a2e))
	strokeRoundRect(d, x+0.5, y+0.5, size-1, size-1, r, rgb(0x476496))

	u := size / 24.0
	// Left teal candle
	d.SetFillColor(rgb(0x26a69a))
	d.FillRect(float32(x+6.0*u), float32(y+8.2*u), float32(1.2*u), float32(10.0*u))
	d.FillRect(float32(x+4.8*u), float32(y+11.2*u), float32(3.6*u), float32(4.8*u))
	// Middle coral candle
	d.SetFillColor(rgb(0xef5350))
	d.FillRect(float32(x+11.4*u), float32(y+6.2*u), float32(1.2*u), float32(10.6*u))
	d.FillRect(float32(x+10.2*u), float32(y+8.8*u), float32(3.6*u), float32(5.4*u))
	// Right breakout candle
	d.SetFillColor(rgb(0xf47578))
	d.FillRect(float32(x+16.8*u), float32(y+4.4*u), float32(1.2*u), float32(9.8*u))
	d.FillRect(float32(x+15.6*u), float32(y+6.2*u), float32(3.6*u), float32(5.4*u))
	// Golden rising trend curve
	d.SetStrokeColor(rgb(0xf4bb67)).SetLineWidth(float32(max(1.2, 1.5*u))).BeginPath().
		MoveTo(float32(x+4.2*u), float32(y+17.6*u)).
		LineTo(float32(x+11.8*u), float32(y+13.4*u)).
		LineTo(float32(x+19.4*u), float32(y+6.0*u)).
		Stroke()
}

func flatButton(cx *core.Scope, o btnOpts) core.Node {
	hovered := core.NewSignal(cx, false)
	if o.h <= 0 {
		o.h = 26
	}
	if o.fontSize <= 0 {
		o.fontSize = 11
	}
	isDisabled := func() bool {
		return o.disabled != nil && o.disabled()
	}
	isActive := func() bool {
		return o.active != nil && o.active()
	}

	return core.View{
		TestID: o.id,
		Style: core.Style{
			Width:  core.Pt(core.Points(o.w)),
			Height: core.Pt(core.Points(o.h)),
		},
		OnMouseMove: func(core.MouseEvent) {
			if !isDisabled() {
				if !hovered.Get() {
					hovered.Set(true)
					if o.onHover != nil {
						o.onHover(true)
					}
				}
			}
		},
		OnMouseLeave: func(core.MouseEvent) {
			if hovered.Get() {
				hovered.Set(false)
				if o.onHover != nil {
					o.onHover(false)
				}
			}
		},
		OnPress: func(core.PressEvent) {
			if !isDisabled() && o.onClick != nil {
				o.onClick()
			}
		},
		Children: []core.Node{
			core.Canvas{
				Style: core.Style{
					Width:         core.Pct(100),
					Height:        core.Pct(100),
					PointerEvents: core.PointerEventsNone,
				},
				Draw: func(d *core.Drawing, size core.Size) {
					w, h := float64(size.Width), float64(size.Height)
					if w <= 0 || h <= 0 {
						return
					}
					hov := hovered.Get()
					off := isDisabled()
					act := isActive()
					r := o.skin.radius
					if o.variant == btnSegment {
						r = max(1, r-1)
					}

					var drawBG, drawBorder bool
					var bg, bd, fg core.Color

					switch o.variant {
					case btnGhost:
						fg = o.skin.muted
						if o.icon == "" {
							fg = o.skin.text
						}
						if act {
							drawBG, drawBorder = true, true
							bg, bd, fg = o.skin.btnActiveBG, o.skin.btnActiveBorder, o.skin.btnActiveText
						} else if hov && !off {
							drawBG = true
							bg = o.skin.btnHoverBG
							fg = o.skin.text
						}
					case btnSegment:
						fg = o.skin.muted
						if act {
							drawBG, drawBorder = true, true
							bg, bd, fg = o.skin.btnActiveBG, o.skin.btnActiveBorder, o.skin.btnActiveText
						} else if hov && !off {
							drawBG = true
							bg = o.skin.btnHoverBG
							fg = o.skin.text
						}
					case btnCard:
						drawBG, drawBorder = true, true
						bg, bd, fg = o.skin.btnBG, o.skin.btnBorder, o.skin.text
						if act {
							bg, bd, fg = o.skin.btnActiveBG, o.skin.btnActiveBorder, o.skin.btnActiveText
						} else if hov && !off {
							bg, bd = o.skin.btnHoverBG, o.skin.accent
						}
					}

					if off {
						d.SetAlpha(0.38)
					}
					if drawBG {
						fillRoundRect(d, 0.5, 0.5, w-1, h-1, r, bg)
					}
					if drawBorder {
						strokeRoundRect(d, 0.5, 0.5, w-1, h-1, r, bd)
					}
					if o.railAccent && act {
						d.SetFillColor(o.skin.accent).FillRect(0, 5, 2.5, float32(h-10))
					}

					if o.icon != "" {
						drawToolIcon(d, o.icon, w, h, fg)
						return
					}
					text := o.label
					if o.labelFunc != nil {
						text = o.labelFunc()
					}
					font := core.Font{Size: o.fontSize, Weight: 400}
					if act {
						font.Weight = 600
					}
					d.SetFillColor(fg).
						SetTextBaseline(core.BaselineMiddle).
						SetTextAlign(core.TextAlignCenter).
						FillText(text, float32(w/2), float32(h/2), font)
				},
			},
		},
	}
}

func segmentedTrack(s skinSpec, w, h float64, children []core.Node) core.Node {
	return core.View{
		Style: core.Style{
			Width:  core.Pt(core.Points(w)),
			Height: core.Pt(core.Points(h)),
		},
		Children: []core.Node{
			core.Canvas{
				Style: core.Style{
					Position:      core.Absolute,
					Top:           core.Pt(0),
					Left:          core.Pt(0),
					Width:         core.Pct(100),
					Height:        core.Pct(100),
					PointerEvents: core.PointerEventsNone,
				},
				Draw: func(d *core.Drawing, size core.Size) {
					cw, ch := float64(size.Width), float64(size.Height)
					if cw <= 0 || ch <= 0 {
						return
					}
					fillRoundRect(d, 0.5, 0.5, cw-1, ch-1, s.radius, s.trackBG)
					strokeRoundRect(d, 0.5, 0.5, cw-1, ch-1, s.radius, s.border)
				},
			},
			core.View{
				Style: core.Style{
					Width:     core.Pct(100),
					Height:    core.Pct(100),
					Padding:   core.All(2),
					Direction: core.Row,
					Gap:       2,
				},
				Children: children,
			},
		},
	}
}

func cardBox(s skinSpec, title string, children []core.Node) core.Node {
	content := make([]core.Node, 0, len(children)+2)
	content = append(content,
		core.Text{Content: title, Style: core.Style{FontSize: 11, FontWeight: 600, Color: s.accent}},
		core.Canvas{
			Style: core.Style{Width: core.Pct(100), Height: core.Pt(1), PointerEvents: core.PointerEventsNone},
			Draw: func(d *core.Drawing, size core.Size) {
				d.SetFillColor(s.subtleBorder).FillRect(0, 0, float32(size.Width), 1)
			},
		},
	)
	content = append(content, children...)
	return core.View{
		Style: core.Style{Width: core.Pct(100)},
		Children: []core.Node{
			core.Canvas{
				Style: core.Style{
					Position:      core.Absolute,
					Top:           core.Pt(0),
					Left:          core.Pt(0),
					Width:         core.Pct(100),
					Height:        core.Pct(100),
					PointerEvents: core.PointerEventsNone,
				},
				Draw: func(d *core.Drawing, size core.Size) {
					w, h := float64(size.Width), float64(size.Height)
					if w <= 0 || h <= 0 {
						return
					}
					fillRoundRect(d, 0.5, 0.5, w-1, h-1, s.radius, s.cardBG)
					strokeRoundRect(d, 0.5, 0.5, w-1, h-1, s.radius, s.border)
				},
			},
			core.View{
				Style:    core.Style{Width: core.Pct(100), Padding: core.All(10), Gap: 7},
				Children: content,
			},
		},
	}
}

func floatingDock(s skinSpec, w, h float64, children []core.Node) core.Node {
	return core.View{
		Style: core.Style{
			Width:  core.Pt(core.Points(w)),
			Height: core.Pt(core.Points(h)),
		},
		Children: []core.Node{
			core.Canvas{
				Style: core.Style{
					Position:      core.Absolute,
					Top:           core.Pt(0),
					Left:          core.Pt(0),
					Width:         core.Pct(100),
					Height:        core.Pct(100),
					PointerEvents: core.PointerEventsNone,
				},
				Draw: func(d *core.Drawing, size core.Size) {
					cw, ch := float64(size.Width), float64(size.Height)
					if cw <= 0 || ch <= 0 {
						return
					}
					fillRoundRect(d, 1, 2, cw-2, ch-2, s.radius+2, core.RGBA(0x000000, 0.08))
					fillRoundRect(d, 0.5, 0.5, cw-1, ch-2, s.radius+2, s.cardBG)
					strokeRoundRect(d, 0.5, 0.5, cw-1, ch-2, s.radius+2, s.border)
				},
			},
			core.View{
				Style: core.Style{
					Width:     core.Pct(100),
					Height:    core.Pct(100),
					Padding:   core.All(5),
					Direction: core.Row,
					Gap:       3,
					Wrap:      core.Wrap,
				},
				Children: children,
			},
		},
	}
}

func intervalLabel(iv string) string {
	switch iv {
	case "15m":
		return "15分"
	case "1h":
		return "1时"
	case "4h":
		return "4时"
	case "1d":
		return "日线"
	case "1w":
		return "周线"
	default:
		return iv
	}
}

func symbolHeader(c *chart.Chart, s skinSpec, latest *core.Signal[quoteSnap], w, h float64) core.Node {
	return core.Canvas{
		Style: core.Style{
			Width:         core.Pt(core.Points(w)),
			Height:        core.Pt(core.Points(h)),
			PointerEvents: core.PointerEventsNone,
		},
		Draw: func(d *core.Drawing, size core.Size) {
			cw, ch := float64(size.Width), float64(size.Height)
			if cw <= 0 || ch <= 0 {
				return
			}
			cur := c.Series()
			q := latest.Get()
			cy := float32(ch / 2)

			logoSize := min(22.0, ch-4)
			drawBrandLogo(d, 1, (ch-logoSize)/2, logoSize)

			symFont := core.Font{Size: 13, Weight: 600}
			badgeFont := core.Font{Size: 10, Weight: 600}
			priceFont := core.Font{Size: 12, Weight: 600}
			pctFont := core.Font{Size: 11, Weight: 400}

			x := logoSize + 8
			d.SetFillColor(s.text).SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignStart).
				FillText(cur.Symbol, float32(x), cy, symFont)
			x += float64(d.MeasureText(cur.Symbol, symFont)) + 6

			if iv := intervalLabel(cur.Interval); iv != "" {
				bw := float64(d.MeasureText(iv, badgeFont)) + 10
				bh := 18.0
				by := (ch - bh) / 2
				fillRoundRect(d, x, by, bw, bh, max(2, s.radius-2), s.badgeBG)
				d.SetFillColor(s.muted).SetTextAlign(core.TextAlignCenter).
					FillText(iv, float32(x+bw/2), cy, badgeFont)
				x += bw + 7
			}

			if q.valid {
				ink := s.theme.Unchanged
				pctStr := ""
				switch {
				case q.hasPrev && q.prevClose > 0:
					pct := 100 * (q.bar.Close - q.prevClose) / q.prevClose
					if !math.IsNaN(pct) && !math.IsInf(pct, 0) {
						switch {
						case pct > 0:
							ink = s.theme.Rising
						case pct < 0:
							ink = s.theme.Falling
						}
						pctStr = fmt.Sprintf("%+.2f%%", pct)
					}
				case q.bar.Close > q.bar.Open:
					ink = s.theme.Rising
				case q.bar.Close < q.bar.Open:
					ink = s.theme.Falling
				}

				pStr := fmt.Sprintf("%.2f", q.bar.Close)
				d.SetFillColor(ink).SetTextAlign(core.TextAlignStart).
					FillText(pStr, float32(x), cy, priceFont)
				x += float64(d.MeasureText(pStr, priceFont)) + 5

				if pctStr != "" && x+float64(d.MeasureText(pctStr, pctFont)) <= cw {
					d.SetFillColor(ink).FillText(pctStr, float32(x), cy, pctFont)
				}
			}
		},
	}
}

func quoteSummaryCard(s skinSpec, latest *core.Signal[quoteSnap], progress func() (loaded, total int)) core.Node {
	return core.Canvas{
		Style: core.Style{
			Width:         core.Pct(100),
			Height:        core.Pt(44),
			PointerEvents: core.PointerEventsNone,
		},
		Draw: func(d *core.Drawing, size core.Size) {
			cw, ch := float64(size.Width), float64(size.Height)
			if cw <= 0 || ch <= 0 {
				return
			}
			q := latest.Get()
			loaded, total := progress()
			ratio := 0.0
			if total > 0 {
				ratio = min(1, max(0, float64(loaded)/float64(total)))
			}

			bigFont := core.Font{Size: 17, Weight: 600}
			subFont := core.Font{Size: 11, Weight: 400}
			d.SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignStart)

			if q.valid {
				ink := s.theme.Unchanged
				pctStr := "—"
				if q.hasPrev && q.prevClose > 0 {
					pct := 100 * (q.bar.Close - q.prevClose) / q.prevClose
					if !math.IsNaN(pct) && !math.IsInf(pct, 0) {
						if pct > 0 {
							ink = s.theme.Rising
						} else if pct < 0 {
							ink = s.theme.Falling
						}
						pctStr = fmt.Sprintf("%+.2f%%", pct)
					}
				}
				pStr := fmt.Sprintf("%.2f", q.bar.Close)
				d.SetFillColor(ink).FillText(pStr, 0, 12, bigFont)
				x := float64(d.MeasureText(pStr, bigFont)) + 8
				d.SetFillColor(ink).FillText(pctStr, float32(x), 13, subFont)
			}

			countStr := fmt.Sprintf("%d / %d 根", loaded, total)
			d.SetFillColor(s.muted).SetTextAlign(core.TextAlignEnd).FillText(countStr, float32(cw), 13, subFont)

			// Progress bar track
			barY := ch - 10
			barH := 5.0
			fillRoundRect(d, 0, barY, cw, barH, 2.5, s.trackBG)
			if ratio > 0 {
				fillRoundRect(d, 0, barY, max(5, cw*ratio), barH, 2.5, s.accent)
			}
		},
	}
}

func ohlcvCanvas(_ *chart.Chart, s skinSpec, latest *core.Signal[quoteSnap], w, h float64, alignRight bool) core.Node {
	return core.Canvas{
		Style: core.Style{
			Width:         core.Pt(core.Points(w)),
			Height:        core.Pt(core.Points(h)),
			PointerEvents: core.PointerEventsNone,
		},
		Draw: func(d *core.Drawing, size core.Size) {
			cw, ch := float64(size.Width), float64(size.Height)
			if cw <= 0 || ch <= 0 {
				return
			}
			var bar chart.Bar
			var ok bool
			if q := latest.Get(); q.valid {
				bar, ok = q.bar, true
			}
			if !ok {
				return
			}

			valColor := s.theme.Unchanged
			if bar.Close > bar.Open {
				valColor = s.theme.Rising
			} else if bar.Close < bar.Open {
				valColor = s.theme.Falling
			}

			parts := [5]struct {
				k, v string
				col  core.Color
			}{
				{"开 ", fmt.Sprintf("%.2f", bar.Open), s.text},
				{"高 ", fmt.Sprintf("%.2f", bar.High), s.text},
				{"低 ", fmt.Sprintf("%.2f", bar.Low), s.text},
				{"收 ", fmt.Sprintf("%.2f", bar.Close), valColor},
				{"量 ", formatVol(bar.Volume), s.muted},
			}
			font := core.Font{Size: 11, Weight: 400}
			total := 0.0
			for i, p := range parts {
				total += float64(d.MeasureText(p.k, font)) + float64(d.MeasureText(p.v, font))
				if i < len(parts)-1 {
					total += 10
				}
			}
			x := 0.0
			if alignRight {
				x = max(0, cw-total)
			}
			cy := float32(ch / 2)
			d.SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignStart)
			for i, p := range parts {
				d.SetFillColor(s.muted).FillText(p.k, float32(x), cy, font)
				x += float64(d.MeasureText(p.k, font))
				d.SetFillColor(p.col).FillText(p.v, float32(x), cy, font)
				x += float64(d.MeasureText(p.v, font))
				if i < len(parts)-1 {
					x += 10
				}
			}
		},
	}
}

func formatVol(v float64) string {
	switch {
	case v >= 1e9:
		return fmt.Sprintf("%.1fB", v/1e9)
	case v >= 1e6:
		return fmt.Sprintf("%.1fM", v/1e6)
	case v >= 1e3:
		return fmt.Sprintf("%.1fK", v/1e3)
	default:
		return fmt.Sprintf("%.0f", v)
	}
}

func inlineLabel(w, h float64, font core.Font, color core.Color, align core.TextAlign, read func() string) core.Node {
	return core.Canvas{
		Style: core.Style{
			Width:         core.Pt(core.Points(w)),
			Height:        core.Pt(core.Points(h)),
			PointerEvents: core.PointerEventsNone,
		},
		Draw: func(d *core.Drawing, size core.Size) {
			cw, ch := float64(size.Width), float64(size.Height)
			if cw <= 0 || ch <= 0 {
				return
			}
			x := float32(0)
			switch align {
			case core.TextAlignCenter:
				x = float32(cw / 2)
			case core.TextAlignEnd:
				x = float32(cw)
			default:
				// Start, Left, Right and Justify anchor at x = 0 here.
			}
			d.SetFillColor(color).
				SetTextBaseline(core.BaselineMiddle).
				SetTextAlign(align).
				FillText(read(), x, float32(ch/2), font)
		},
	}
}

func toolbarSep(h float64, color core.Color) core.Node {
	return core.Canvas{
		Style: core.Style{
			Width:         core.Pt(9),
			Height:        core.Pt(core.Points(h)),
			PointerEvents: core.PointerEventsNone,
		},
		Draw: func(d *core.Drawing, size core.Size) {
			cx := float32(size.Width) / 2
			d.SetStrokeColor(color).SetLineWidth(1).BeginPath().
				MoveTo(cx, 6).LineTo(cx, float32(size.Height)-6).Stroke()
		},
	}
}

func drawToolIcon(d *core.Drawing, name string, w, h float64, color core.Color) {
	cx, cy := float32(w/2), float32(h/2)
	d.SetStrokeColor(color).SetFillColor(color).SetLineWidth(1.3)

	dot := func(x, y float32) { d.FillRect(x-1.6, y-1.6, 3.2, 3.2) }
	seg := func(x1, y1, x2, y2 float32) {
		d.BeginPath().MoveTo(x1, y1).LineTo(x2, y2).Stroke()
	}

	switch name {
	case "horizontal":
		seg(cx-8, cy, cx+8, cy)
		dot(cx, cy)
	case "trend":
		seg(cx-7, cy+6, cx+7, cy-6)
		dot(cx-7, cy+6)
		dot(cx+7, cy-6)
	case "vertical":
		seg(cx, cy-8, cx, cy+8)
		dot(cx, cy)
	case "rect":
		d.BeginPath().Rect(cx-7, cy-5.5, 14, 11).Stroke()
		dot(cx-7, cy-5.5)
		dot(cx+7, cy+5.5)
	case "fib":
		seg(cx-7.5, cy-6.5, cx+7.5, cy-6.5)
		seg(cx-7.5, cy-2, cx+7.5, cy-2)
		seg(cx-7.5, cy+2.5, cx+7.5, cy+2.5)
		seg(cx-7.5, cy+6.5, cx+7.5, cy+6.5)
	case "ray":
		seg(cx-7, cy+6, cx+8, cy-6.5)
		dot(cx-7, cy+6)
	case "straight":
		seg(cx-8.5, cy+7, cx+8.5, cy-7)
		dot(cx-3.5, cy+2.8)
		dot(cx+3.5, cy-2.8)
	case "channel":
		seg(cx-7.5, cy+3.5, cx+6.5, cy-6.5)
		seg(cx-6.5, cy+7.5, cx+7.5, cy-2.5)
		d.SetLineDash(2, 2)
		seg(cx-7, cy+5.5, cx+7, cy-4.5)
		d.SetLineDash()
		dot(cx-7.5, cy+3.5)
		dot(cx+6.5, cy-6.5)
	case "hray":
		seg(cx-6.5, cy, cx+8, cy)
		dot(cx-6.5, cy)
	case "note":
		d.BeginPath().Rect(cx-7.5, cy-5.5, 15, 11).Stroke()
		seg(cx-4, cy-2, cx+4, cy-2)
		seg(cx, cy-2, cx, cy+3.5)
	case "riskreward":
		d.BeginPath().Rect(cx-7, cy-6, 14, 7).Stroke()
		d.BeginPath().Rect(cx-7, cy+1, 14, 5).Stroke()
		seg(cx-7, cy+1, cx+7, cy+1)
	case "measure":
		d.BeginPath().Rect(cx-7.5, cy-4.5, 15, 9).Stroke()
		seg(cx-4, cy-4.5, cx-4, cy-1)
		seg(cx, cy-4.5, cx, cy+0.5)
		seg(cx+4, cy-4.5, cx+4, cy-1)
	case "delete":
		seg(cx-6.5, cy-4.5, cx+6.5, cy-4.5)
		seg(cx-2.5, cy-6.8, cx+2.5, cy-6.8)
		d.BeginPath().Rect(cx-4.8, cy-4.5, 9.6, 11.5).Stroke()
		seg(cx-1.8, cy-1.5, cx-1.8, cy+4.2)
		seg(cx+1.8, cy-1.5, cx+1.8, cy+4.2)
	}
}
