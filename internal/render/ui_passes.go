package render

import (
	"fmt"
	"math"
	"time"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

// BadgePaint describes a compact axis price or time badge drawn at local origin (0, 0).
type BadgePaint struct {
	Label  string
	Width  float64
	Height float64
	FG     gfx.Color
	BG     gfx.Color
	Border gfx.Color
}

// PaintBadge draws a local-origin axis badge (shared by screen Transform layer and export).
func PaintBadge(p gfx.Painter, b BadgePaint) {
	if b.Label == "" || b.Width <= 0 || b.Height <= 0 {
		return
	}
	p.RoundRectPanel(gfx.Rect{X: 0, Y: 0, W: b.Width, H: b.Height}, 3, b.BG, b.Border, 1)
	p.DrawText(b.Label, gfx.Point{X: b.Width / 2, Y: b.Height / 2}, FontBadge, b.FG, gfx.AlignCenter, gfx.BaselineMiddle)
}

// LegendToken is one colored label/value segment in a pane legend row.
type LegendToken struct {
	Text  string
	Color gfx.Color
}

// LegendPaint describes a local-origin pane legend bar.
type LegendPaint struct {
	Title  string
	Tokens []LegendToken
	FG     gfx.Color
	BG     gfx.Color
	Border gfx.Color
	MaxW   float64
}

// PaintLegend draws a single-row pane legend at local origin (0, 0).
func PaintLegend(p gfx.Painter, l LegendPaint, m gfx.TextMeasurer) {
	if l.Title == "" && len(l.Tokens) == 0 {
		return
	}
	x := 8.0
	y := 9.0
	if l.Title != "" {
		p.DrawText(l.Title, gfx.Point{X: x, Y: y}, FontSmall, l.FG, gfx.AlignLeft, gfx.BaselineMiddle)
		x += measureWidth(m, l.Title, FontSmall) + 10
	}
	for _, tok := range l.Tokens {
		if l.MaxW > 0 && x > l.MaxW-24 {
			break
		}
		p.DrawText(tok.Text, gfx.Point{X: x, Y: y}, FontSmall, tok.Color, gfx.AlignLeft, gfx.BaselineMiddle)
		x += measureWidth(m, tok.Text, FontSmall) + 10
	}
}

// TooltipLine is one line in the floating OHLCV tooltip card.
type TooltipLine struct {
	Text  string
	Color gfx.Color
}

// TooltipPaint describes a local-origin floating tooltip panel.
type TooltipPaint struct {
	Lines  []TooltipLine
	BG     gfx.Color
	Border gfx.Color
	Width  float64
	Height float64
}

// MeasureTooltip computes the tight panel dimensions for a floating tooltip.
func MeasureTooltip(lines []TooltipLine, m gfx.TextMeasurer) (w, h float64) {
	if len(lines) == 0 {
		return 0, 0
	}
	maxW := 0.0
	for _, ln := range lines {
		maxW = max(maxW, measureWidth(m, ln.Text, FontSmall))
	}
	w = math.Ceil(maxW) + 18
	h = float64(len(lines))*16 + 12
	return w, h
}

// PaintTooltip draws a floating OHLCV card at local origin (0, 0).
func PaintTooltip(p gfx.Painter, tp TooltipPaint) {
	if len(tp.Lines) == 0 || tp.Width <= 0 || tp.Height <= 0 {
		return
	}
	p.RoundRectPanel(gfx.Rect{X: 0, Y: 0, W: tp.Width, H: tp.Height}, 4, tp.BG, tp.Border, 1)
	for i, ln := range tp.Lines {
		p.DrawText(ln.Text, gfx.Point{X: 9, Y: 14 + float64(i)*16}, FontSmall, ln.Color, gfx.AlignLeft, gfx.BaselineMiddle)
	}
}

// FixedTooltipPaint describes the fixed top OHLCV strip drawn at local origin (0, 0).
type FixedTooltipPaint struct {
	Tokens []LegendToken
	BG     gfx.Color
	Width  float64
	Height float64
}

// PaintFixedTooltip draws a single-row fixed top OHLCV bar at local origin (0, 0).
func PaintFixedTooltip(p gfx.Painter, fp FixedTooltipPaint, m gfx.TextMeasurer) {
	if len(fp.Tokens) == 0 || fp.Width <= 0 || fp.Height <= 0 {
		return
	}
	if fp.BG.Alpha() > 0 {
		p.FillRects(fp.BG, []gfx.Rect{{X: 0, Y: 0, W: fp.Width, H: fp.Height}})
	}
	x := 10.0
	y := fp.Height / 2
	for _, tok := range fp.Tokens {
		if x > fp.Width-24 {
			break
		}
		p.DrawText(tok.Text, gfx.Point{X: x, Y: y}, FontSmall, tok.Color, gfx.AlignLeft, gfx.BaselineMiddle)
		x += measureWidth(m, tok.Text, FontSmall) + 10
	}
}

// MeasurePaint describes an active or settled measure ruler overlay.
type MeasurePaint struct {
	Visible bool
	X1, Y1  float64
	X2, Y2  float64
	Clip    gfx.Rect
	Fill    gfx.Color
	Stroke  gfx.Color
	LabelBG gfx.Color
	LabelFG gfx.Color
	Lines   []string
}

// PaintMeasure draws the measure rectangle, diagonal dashed line, and stats card.
func PaintMeasure(p gfx.Painter, m MeasurePaint, px gfx.PixelAlign, measurer gfx.TextMeasurer) {
	if !m.Visible {
		return
	}
	p.Save()
	if !m.Clip.Empty() {
		p.ClipRect(m.Clip)
	}
	x0, x1 := min(m.X1, m.X2), max(m.X1, m.X2)
	y0, y1 := min(m.Y1, m.Y2), max(m.Y1, m.Y2)
	p.RoundRectPanel(gfx.Rect{X: x0, Y: y0, W: max(1, x1-x0), H: max(1, y1-y0)}, 0, m.Fill, m.Stroke, px.Width())
	p.StrokeSegments(m.Stroke, px.Width(), []float64{4, 3}, []gfx.Segment{{X1: m.X1, Y1: m.Y1, X2: m.X2, Y2: m.Y2}})
	if len(m.Lines) > 0 {
		lines := make([]TooltipLine, len(m.Lines))
		for i, s := range m.Lines {
			lines[i] = TooltipLine{Text: s, Color: m.LabelFG}
		}
		tw, th := MeasureTooltip(lines, measurer)
		lx := (x0 + x1 - tw) / 2
		ly := y0 - th - 6
		if !m.Clip.Empty() {
			lx = max(m.Clip.X+4, min(m.Clip.Right()-tw-4, lx))
			if ly < m.Clip.Y+4 {
				ly = min(m.Clip.Bottom()-th-4, y1+6)
			}
		}
		p.Save()
		p.Translate(lx, ly)
		PaintTooltip(p, TooltipPaint{Lines: lines, BG: m.LabelBG, Border: m.Stroke, Width: tw, Height: th})
		p.Restore()
	}
	p.Restore()
}

// HoverUIPaint holds transient interactive highlights (box zoom, divider guide, magnet ring, hover outline).
type HoverUIPaint struct {
	BoxZoom        *gfx.Rect
	BoxZoomFill    gfx.Color
	BoxZoomStroke  gfx.Color
	DividerGuideY  float64
	DividerLeft    float64
	DividerRight   float64
	DividerColor   gfx.Color
	MagnetPoint    *gfx.Point
	MagnetColor    gfx.Color
	HoverHighlight *gfx.Rect
	HoverColor     gfx.Color
}

// PaintHoverUI draws transient interaction feedback without touching base or overlay layers.
func PaintHoverUI(p gfx.Painter, h HoverUIPaint, px gfx.PixelAlign) {
	if h.HoverHighlight != nil && !h.HoverHighlight.Empty() {
		p.RoundRectPanel(*h.HoverHighlight, 2, 0, h.HoverColor, 1.5)
	}
	if h.BoxZoom != nil && !h.BoxZoom.Empty() {
		p.RoundRectPanel(*h.BoxZoom, 0, h.BoxZoomFill, h.BoxZoomStroke, px.Width())
	}
	if h.DividerGuideY > 0 && h.DividerRight > h.DividerLeft {
		y := px.StrokeY(h.DividerGuideY)
		p.StrokeSegments(h.DividerColor, 2.0, nil, []gfx.Segment{{X1: h.DividerLeft, Y1: y, X2: h.DividerRight, Y2: y}})
	}
	if h.MagnetPoint != nil {
		r := 5.0
		p.RoundRectPanel(gfx.Rect{X: h.MagnetPoint.X - r, Y: h.MagnetPoint.Y - r, W: 2 * r, H: 2 * r}, r, 0, h.MagnetColor, 1.5)
	}
}

func (pl *Pipeline) passLastPrice(p gfx.Painter, req *FrameRequest) {
	g := req.Layout
	store := req.Primary
	if store == nil || store.Len() == 0 {
		return
	}
	pane, ok := g.PaneByID(scene.PricePane)
	if !ok {
		return
	}
	ax, ok := primaryAxisForPane(pane)
	if !ok {
		return
	}
	scale, ok := req.Scales[scene.AxisKey{Pane: scene.PricePane, Axis: ax.Spec.ID}]
	if !ok {
		return
	}
	n := store.Len()
	bar := store.Bar(n - 1)
	y := scale.Y(bar.Close, ax.Top, ax.Bottom)
	if !data.Finite(y) || y < ax.Top || y > ax.Bottom {
		return
	}
	ink := req.Theme.Unchanged
	if n > 1 {
		prior := store.Close(n - 2)
		if bar.Close > prior {
			ink = req.Theme.Rising
		} else if bar.Close < prior {
			ink = req.Theme.Falling
		}
	}
	sy := req.Pixel.StrokeY(y)
	p.StrokeSegments(ink, req.Pixel.Width(), []float64{4, 3}, []gfx.Segment{
		{X1: g.PlotLeft, Y1: sy, X2: g.PlotRight(), Y2: sy},
	})
	bw := g.RightAxisW - 2
	bh := min(badgeHeight, ax.Bottom-ax.Top)
	if bw >= 12 && bh >= 10 {
		by := min(ax.Bottom-bh, max(ax.Top, sy-bh/2))
		p.Save()
		p.Translate(g.PlotRight()+1, by)
		PaintBadge(p, BadgePaint{
			Label:  FormatAxisValue(scale, bar.Close, ax.Spec.Precision, ax.Spec.UnitSuffix),
			Width:  bw,
			Height: bh,
			FG:     req.Theme.Background,
			BG:     ink,
			Border: req.Theme.Grid,
		})
		p.Restore()
	}
}

// BuildOHLCVLines builds the 5-line tooltip text for bar index (shared by floating tooltip and tests).
func BuildOHLCVLines(store *data.Store, index int, precision int, loc *time.Location, theme Theme) []TooltipLine {
	if store == nil || index < 0 || index >= store.Len() {
		return nil
	}
	b := store.Bar(index)
	chgColor := theme.Unchanged
	chgText := "0.00%"
	if index > 0 {
		prior := store.Close(index - 1)
		chgText = FormatSignedChange(prior, b.Close)
		if b.Close > prior {
			chgColor = theme.Rising
		} else if b.Close < prior {
			chgColor = theme.Falling
		}
	}
	return []TooltipLine{
		{Text: FormatDate(b.Timestamp, loc, "2006-01-02 15:04"), Color: theme.Muted},
		{Text: "O " + FormatPrice(b.Open, precision) + "  H " + FormatPrice(b.High, precision), Color: theme.Text},
		{Text: "L " + FormatPrice(b.Low, precision) + "  C " + FormatPrice(b.Close, precision), Color: theme.Text},
		{Text: "V " + FormatVolume(b.Volume), Color: theme.Muted},
		{Text: "Chg " + chgText, Color: chgColor},
	}
}

func (pl *Pipeline) passLegends(p gfx.Painter, req *FrameRequest) {
	if req.Model == nil || req.Primary == nil || req.Primary.Len() == 0 {
		return
	}
	g := req.Layout
	idx := req.Primary.Len() - 1
	if req.Cursor.Shown && req.Cursor.Index >= 0 && req.Cursor.Index < req.Primary.Len() {
		idx = req.Cursor.Index
	}
	series := req.Model.Series()
	for _, pane := range g.Panes {
		if pane.Bottom <= pane.Top+14 {
			continue
		}
		var tokens []LegendToken
		paletteIdx := 0
		for _, spec := range series {
			if spec.Hidden || spec.Pane != pane.ID {
				continue
			}
			style := req.SeriesStyles[spec.ID]
			col := style.Color
			if col == 0 {
				col = DefaultSeriesPalette[paletteIdx%len(DefaultSeriesPalette)]
			}
			paletteIdx++
			if style.HideInLegend {
				continue
			}
			switch spec.Source.Kind {
			case scene.SourceComputeNode:
				if req.Compute == nil {
					continue
				}
				if out := req.Compute.Output(spec.Source.Node); out != nil && idx < out.Len() {
					v := out.Value(spec.Source.Output, idx)
					if data.Finite(v) {
						lbl := style.Label
						if lbl == "" {
							lbl = string(spec.ID)
						}
						tokens = append(tokens, LegendToken{
							Text:  fmt.Sprintf("%s %s", lbl, FormatShortNumber(v)),
							Color: col,
						})
					}
				}
			case scene.SourcePrimaryVolume:
				tokens = append(tokens, LegendToken{
					Text:  "VOL " + FormatVolume(req.Primary.Volume(idx)),
					Color: req.Theme.Muted,
				})
			case scene.SourcePrimaryOHLC, scene.SourceCompareStore:
			}
		}
		p.Save()
		p.Translate(g.PlotLeft, pane.Top+legendTopOffset)
		PaintLegend(p, LegendPaint{
			Title:  pane.Label,
			Tokens: tokens,
			FG:     req.Theme.Muted,
			MaxW:   g.PlotWidth,
		}, req.Measurer)
		p.Restore()
	}
}

func (pl *Pipeline) passTooltip(p gfx.Painter, req *FrameRequest) {
	if req.TooltipMode == TooltipNone || req.Primary == nil || req.Primary.Len() == 0 {
		return
	}
	g := req.Layout
	idx := req.Primary.Len() - 1
	if req.Cursor.Shown && req.Cursor.Index >= 0 && req.Cursor.Index < req.Primary.Len() {
		idx = req.Cursor.Index
	}
	if req.TooltipMode == TooltipFixed {
		b := req.Primary.Bar(idx)
		tokens := []LegendToken{
			{Text: FormatDate(b.Timestamp, req.Timezone, "2006-01-02 15:04"), Color: req.Theme.Muted},
			{Text: "O " + FormatPrice(b.Open, req.Precision), Color: req.Theme.Text},
			{Text: "H " + FormatPrice(b.High, req.Precision), Color: req.Theme.Text},
			{Text: "L " + FormatPrice(b.Low, req.Precision), Color: req.Theme.Text},
			{Text: "C " + FormatPrice(b.Close, req.Precision), Color: req.Theme.Text},
			{Text: "V " + FormatVolume(b.Volume), Color: req.Theme.Muted},
		}
		p.Save()
		p.Translate(g.PlotLeft, fixedTooltipY)
		PaintFixedTooltip(p, FixedTooltipPaint{
			Tokens: tokens,
			Width:  g.PlotWidth,
			Height: fixedTooltipH,
		}, req.Measurer)
		p.Restore()
		return
	}

	if !req.Cursor.Shown {
		return
	}
	lines := BuildOHLCVLines(req.Primary, idx, req.Precision, req.Timezone, req.Theme)
	tw, th := MeasureTooltip(lines, req.Measurer)
	if tw <= 0 || th <= 0 {
		return
	}
	cx := g.PlotLeft + g.Time.Center(idx)
	tx := cx + 12
	if tx+tw > g.PlotRight()-4 {
		tx = max(g.PlotLeft+4, cx-tw-12)
	}
	ty := g.Top() + 8
	p.Save()
	p.Translate(tx, ty)
	PaintTooltip(p, TooltipPaint{
		Lines:  lines,
		BG:     req.Theme.Tooltip,
		Border: req.Theme.Grid,
		Width:  tw,
		Height: th,
	})
	p.Restore()
}

func (pl *Pipeline) passCrosshair(p gfx.Painter, req *FrameRequest) {
	g := req.Layout
	cur := req.Cursor
	if !cur.Shown || req.Primary == nil || cur.Index < 0 || cur.Index >= req.Primary.Len() {
		return
	}
	cx := g.PlotLeft + g.Time.Center(cur.Index)
	if cx < g.PlotLeft || cx > g.PlotRight() {
		return
	}
	sx := req.Pixel.StrokeX(cx)
	pl.segs = pl.segs[:0]
	pl.segs = append(pl.segs, gfx.Segment{X1: sx, Y1: g.Top(), X2: sx, Y2: g.Bottom()})
	if !cur.Remote && cur.Y >= g.Top() && cur.Y <= g.Bottom() {
		sy := req.Pixel.StrokeY(cur.Y)
		pl.segs = append(pl.segs, gfx.Segment{X1: g.PlotLeft, Y1: sy, X2: g.PlotRight(), Y2: sy})
	}
	p.StrokeSegments(req.Theme.Cursor, req.Pixel.Width(), []float64{4, 4}, pl.segs)
}

func (pl *Pipeline) passCursorBadges(p gfx.Painter, req *FrameRequest) {
	g := req.Layout
	cur := req.Cursor
	if !cur.Shown || req.Primary == nil || cur.Index < 0 || cur.Index >= req.Primary.Len() {
		return
	}
	// Time badge on bottom time axis.
	cx := g.PlotLeft + g.Time.Center(cur.Index)
	if cx >= g.PlotLeft && cx <= g.PlotRight() {
		lbl := FormatDate(req.Primary.Timestamp(cur.Index), req.Timezone, "2006-01-02 15:04")
		bw := max(64.0, measureWidth(req.Measurer, lbl, FontBadge)+12)
		bx := max(g.PlotLeft, min(g.PlotRight()-bw, cx-bw/2))
		p.Save()
		p.Translate(bx, g.Bottom()+3)
		PaintBadge(p, BadgePaint{
			Label:  lbl,
			Width:  bw,
			Height: badgeHeight,
			FG:     req.Theme.Text,
			BG:     req.Theme.Tooltip,
			Border: req.Theme.Grid,
		})
		p.Restore()
	}
	// Value badge on the active pane's primary axis.
	if cur.Remote {
		return
	}
	pane, ok := g.PaneByID(cur.Pane)
	if !ok {
		return
	}
	ax, ok := primaryAxisForPane(pane)
	if !ok {
		return
	}
	scale, ok := req.Scales[scene.AxisKey{Pane: pane.ID, Axis: ax.Spec.ID}]
	if !ok {
		return
	}
	if cur.Y < ax.Top || cur.Y > ax.Bottom {
		return
	}
	val := scale.ValueAt(cur.Y, ax.Top, ax.Bottom)
	if !data.Finite(val) {
		return
	}
	var lbl string
	if pane.ID == scene.VolumePane && ax.Spec.ID == scene.DefaultAxis {
		lbl = FormatVolume(val)
	} else {
		lbl = FormatAxisValue(scale, val, ax.Spec.Precision, ax.Spec.UnitSuffix)
	}
	bw := g.RightAxisW - 2
	bx := g.PlotRight() + 1
	if ax.Spec.Side == scene.AxisLeft {
		bw = g.LeftAxisW - 2
		bx = 1
	}
	bh := min(badgeHeight, ax.Bottom-ax.Top)
	if bw >= 12 && bh >= 10 {
		by := min(ax.Bottom-bh, max(ax.Top, cur.Y-bh/2))
		p.Save()
		p.Translate(bx, by)
		PaintBadge(p, BadgePaint{
			Label:  lbl,
			Width:  bw,
			Height: bh,
			FG:     req.Theme.Text,
			BG:     req.Theme.Tooltip,
			Border: req.Theme.Grid,
		})
		p.Restore()
	}
}

func measureWidth(m gfx.TextMeasurer, text string, font gfx.FontSpec) float64 {
	if text == "" {
		return 0
	}
	if m != nil {
		return m.MeasureText(text, font).Width
	}
	size := font.Size
	if size <= 0 {
		size = 11
	}
	return float64(len([]rune(text))) * size * 0.6
}
