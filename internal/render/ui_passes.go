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

func placeBadge(p gfx.Painter, x, y float64, b BadgePaint) {
	if b.Label == "" || b.Width < 12 || b.Height < 10 {
		return
	}
	p.Save()
	p.Translate(x, y)
	PaintBadge(p, b)
	p.Restore()
}

// TextSpan is one colored text item shared by pane legends, fixed strips, and floating tooltips.
type TextSpan struct {
	Text  string
	Color gfx.Color
}

// LegendPaint describes a local-origin pane legend bar.
type LegendPaint struct {
	Title  string
	Tokens []TextSpan
	FG     gfx.Color
	MaxW   float64
}

func drawSpanRow(p gfx.Painter, m gfx.TextMeasurer, spans []TextSpan, startX, y, maxW float64) {
	x := startX
	for _, tok := range spans {
		if maxW > 0 && x > maxW-24 {
			break
		}
		p.DrawText(tok.Text, gfx.Point{X: x, Y: y}, FontSmall, tok.Color, gfx.AlignLeft, gfx.BaselineMiddle)
		x += measureWidth(m, tok.Text, FontSmall) + 10
	}
}

// PaintLegend draws a single-row pane legend at local origin (0, 0).
func PaintLegend(p gfx.Painter, l LegendPaint, m gfx.TextMeasurer) {
	if l.Title == "" && len(l.Tokens) == 0 {
		return
	}
	x := 8.0
	const y = 9.0
	if l.Title != "" {
		p.DrawText(l.Title, gfx.Point{X: x, Y: y}, FontSmall, l.FG, gfx.AlignLeft, gfx.BaselineMiddle)
		x += measureWidth(m, l.Title, FontSmall) + 10
	}
	drawSpanRow(p, m, l.Tokens, x, y, l.MaxW)
}

// TooltipPaint describes a local-origin floating tooltip panel.
type TooltipPaint struct {
	Lines  []TextSpan
	BG     gfx.Color
	Border gfx.Color
	Width  float64
	Height float64
}

// MeasureTooltip computes the tight panel dimensions for a floating tooltip.
func MeasureTooltip(lines []TextSpan, m gfx.TextMeasurer) (w, h float64) {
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
	Tokens []TextSpan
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
	drawSpanRow(p, m, fp.Tokens, 10.0, fp.Height/2, fp.Width)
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
		lines := make([]TextSpan, len(m.Lines))
		for i, s := range m.Lines {
			lines[i] = TextSpan{Text: s, Color: m.LabelFG}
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

// HoverUIPaint holds transient interactive feedback (box zoom, divider guide, magnet ring).
type HoverUIPaint struct {
	BoxZoom       *gfx.Rect
	BoxZoomFill   gfx.Color
	BoxZoomStroke gfx.Color
	DividerGuideY float64
	DividerLeft   float64
	DividerRight  float64
	DividerColor  gfx.Color
	MagnetPoint   *gfx.Point
	MagnetColor   gfx.Color
}

// PaintHoverUI draws transient interaction feedback without touching base or overlay layers.
func PaintHoverUI(p gfx.Painter, h HoverUIPaint, px gfx.PixelAlign) {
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

// lastPricePosition is shared by the full export pass and the live raster band.
// Keeping the projection in one place avoids subtle clipping when the badge
// clamps to the top/bottom of the price pane.
func lastPricePosition(req *FrameRequest) (scene.AxisLayout, scene.PriceScale, float64, bool) {
	g := req.Layout
	store := req.Primary
	if store == nil || store.Len() == 0 {
		return scene.AxisLayout{}, scene.PriceScale{}, 0, false
	}
	pane, ok := g.PaneByID(scene.PricePane)
	if !ok {
		return scene.AxisLayout{}, scene.PriceScale{}, 0, false
	}
	ax, ok := primaryAxisForPane(pane)
	if !ok {
		return scene.AxisLayout{}, scene.PriceScale{}, 0, false
	}
	scale, ok := req.Scales[scene.AxisKey{Pane: scene.PricePane, Axis: ax.Spec.ID}]
	if !ok {
		return scene.AxisLayout{}, scene.PriceScale{}, 0, false
	}
	y := scale.Y(store.Close(store.Len()-1), ax.Top, ax.Bottom)
	if !data.Finite(y) || y < ax.Top || y > ax.Bottom {
		return scene.AxisLayout{}, scene.PriceScale{}, 0, false
	}
	return ax, scale, req.Pixel.StrokeY(y), true
}

// LastPriceRegion covers both the stroke and badge, with margin for text
// ink and native antialiasing. The caller clips to the original chart bounds.
func LastPriceRegion(req *FrameRequest) gfx.Rect {
	if !hasUI(req) || !req.ShowLastPrice {
		return gfx.Rect{}
	}
	ax, _, sy, ok := lastPricePosition(req)
	if !ok {
		return gfx.Rect{}
	}
	bh := min(badgeHeight, ax.Bottom-ax.Top)
	by := min(ax.Bottom-bh, max(ax.Top, sy-bh/2))
	const pad = 4.0
	top := min(sy, by) - pad
	return gfx.Rect{X: 0, Y: top, W: req.Layout.Width, H: max(sy, by+bh) + pad - top}
}

func (pl *Pipeline) passLastPrice(p gfx.Painter, req *FrameRequest) {
	g := req.Layout
	store := req.Primary
	ax, scale, sy, ok := lastPricePosition(req)
	if !ok {
		return
	}
	n := store.Len()
	bar := store.Bar(n - 1)
	ink := req.Theme.Unchanged
	if n > 1 {
		prior := store.Close(n - 2)
		if bar.Close > prior {
			ink = req.Theme.Rising
		} else if bar.Close < prior {
			ink = req.Theme.Falling
		}
	}
	p.StrokeSegments(ink, req.Pixel.Width(), []float64{4, 3}, []gfx.Segment{
		{X1: g.PlotLeft, Y1: sy, X2: g.PlotRight(), Y2: sy},
	})
	bw := g.RightAxisW - 2
	bh := min(badgeHeight, ax.Bottom-ax.Top)
	by := min(ax.Bottom-bh, max(ax.Top, sy-bh/2))
	placeBadge(p, g.PlotRight()+1, by, BadgePaint{
		Label:  FormatAxisValue(scale, bar.Close, ax.Spec.Precision, ax.Spec.UnitSuffix),
		Width:  bw,
		Height: bh,
		FG:     req.Theme.Background,
		BG:     ink,
		Border: req.Theme.Grid,
	})
}

// BuildOHLCVLines builds the 5-line tooltip text for bar index (shared by floating tooltip and tests).
func BuildOHLCVLines(store *data.Store, index int, precision int, loc *time.Location, theme Theme) []TextSpan {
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
	return []TextSpan{
		{Text: FormatDate(b.Timestamp, loc, "2006-01-02 15:04"), Color: theme.Muted},
		{Text: "O " + FormatPrice(b.Open, precision) + "  H " + FormatPrice(b.High, precision), Color: theme.Text},
		{Text: "L " + FormatPrice(b.Low, precision) + "  C " + FormatPrice(b.Close, precision), Color: theme.Text},
		{Text: "V " + FormatVolume(b.Volume), Color: theme.Muted},
		{Text: "Chg " + chgText, Color: chgColor},
	}
}

// hasUI matches the early guards on Pipeline.Execute.
func hasUI(req *FrameRequest) bool {
	g := req.Layout
	r := g.Time.Visible()
	return g.PlotWidth > 0 && len(g.Panes) > 0 && r.From < r.To && req.Primary != nil && req.Primary.Len() > 0
}

// LegendRegion reserves only the measured legend ink, rounded up in horizontal
// blocks to avoid changing canvas size whenever a digit gains/loses its width.
func LegendRegion(req *FrameRequest, id scene.PaneID, legend LegendPaint) gfx.Rect {
	if !hasUI(req) || !req.ShowLegends || (legend.Title == "" && len(legend.Tokens) == 0) {
		return gfx.Rect{}
	}
	pane, ok := req.Layout.PaneByID(id)
	if !ok || pane.HideLegend || pane.Bottom <= pane.Top+14 {
		return gfx.Rect{}
	}
	x := 8.0
	if legend.Title != "" {
		x += measureWidth(req.Measurer, legend.Title, FontSmall) + 10
	}
	for _, tok := range legend.Tokens {
		if legend.MaxW > 0 && x > legend.MaxW-24 {
			break
		}
		x += measureWidth(req.Measurer, tok.Text, FontSmall) + 10
	}
	// Do not clip a long last token or title at PlotRight. Preserve
	// the original full-chart clipping and allow ample glyph overhang.
	const pad = 16.0
	left := max(0, req.Layout.PlotLeft-pad)
	width := math.Ceil((req.Layout.PlotLeft-left+x+pad)/128) * 128
	return gfx.Rect{X: left, Y: pane.Top + legendTopOffset - 12, W: width, H: 36}
}

// FixedTooltipRegion covers the fixed OHLCV row and its text ink margin.
func FixedTooltipRegion(req *FrameRequest) gfx.Rect {
	if !hasUI(req) || req.TooltipMode != TooltipFixed {
		return gfx.Rect{}
	}
	return gfx.Rect{X: 0, Y: fixedTooltipY - 8, W: req.Layout.Width, H: fixedTooltipH + 16}
}

func (pl *Pipeline) passLegends(p gfx.Painter, req *FrameRequest) {
	if req.Model == nil || req.Primary == nil || req.Primary.Len() == 0 {
		return
	}
	for _, pane := range req.Layout.Panes {
		pl.PaintPaneLegend(p, req, pane.ID)
	}
}

// PaneLegend returns the text shared by screen and export. The live view can
// calculate its raster bounds without formatting the same tokens a second time.
func (pl *Pipeline) PaneLegend(req *FrameRequest, id scene.PaneID) (LegendPaint, bool) {
	if !hasUI(req) || !req.ShowLegends || req.Model == nil {
		return LegendPaint{}, false
	}
	g := req.Layout
	pane, ok := g.PaneByID(id)
	if !ok || pane.HideLegend || pane.Bottom <= pane.Top+14 {
		return LegendPaint{}, false
	}
	idx := req.Primary.Len() - 1
	if req.Cursor.Shown && req.Cursor.Index >= 0 && req.Cursor.Index < req.Primary.Len() {
		idx = req.Cursor.Index
	}
	pl.seriesBuf = req.Model.SeriesInto(pl.seriesBuf)
	series := pl.seriesBuf
	var tokens []TextSpan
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
				v := out.Value(idx, spec.Source.Output)
				if data.Finite(v) {
					lbl := style.Label
					if lbl == "" {
						lbl = string(spec.ID)
					}
					tokens = append(tokens, TextSpan{
						Text:  fmt.Sprintf("%s %s", lbl, FormatShortNumber(v)),
						Color: col,
					})
				}
			}
		case scene.SourcePrimaryVolume:
			tokens = append(tokens, TextSpan{
				Text:  "VOL " + FormatVolume(req.Primary.Volume(idx)),
				Color: req.Theme.Muted,
			})
		case scene.SourcePrimaryOHLC, scene.SourceCompareStore:
		}
	}
	return LegendPaint{Title: pane.Label, Tokens: tokens, FG: req.Theme.Muted, MaxW: g.PlotWidth}, true
}

// PaintPaneLegend records a single pane with the same text/layout as export.
func (pl *Pipeline) PaintPaneLegend(p gfx.Painter, req *FrameRequest, id scene.PaneID) {
	legend, ok := pl.PaneLegend(req, id)
	if !ok {
		return
	}
	PaintLegendInBand(p, req, id, legend)
}

// PaintLegendInBand translates a previously prepared legend to its chart origin.
func PaintLegendInBand(p gfx.Painter, req *FrameRequest, id scene.PaneID, legend LegendPaint) {
	pane, ok := req.Layout.PaneByID(id)
	if !ok {
		return
	}
	p.Save()
	p.Translate(req.Layout.PlotLeft, pane.Top+legendTopOffset)
	PaintLegend(p, legend, req.Measurer)
	p.Restore()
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
		tokens := []TextSpan{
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
	if !cur.Remote && !cur.TimeOnly && cur.Y >= g.Top() && cur.Y <= g.Bottom() {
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
		placeBadge(p, bx, g.Bottom()+3, BadgePaint{
			Label:  lbl,
			Width:  bw,
			Height: badgeHeight,
			FG:     req.Theme.Text,
			BG:     req.Theme.Tooltip,
			Border: req.Theme.Grid,
		})
	}
	// Value badge on the active pane's primary axis.
	if cur.Remote || cur.TimeOnly {
		return
	}
	pane, ok := g.PaneByID(cur.Pane)
	if !ok {
		return
	}
	ax, ok := primaryAxisForPane(pane)
	if cur.Axis != "" {
		ok = false
		for _, a := range pane.Axes {
			if a.Spec.ID == cur.Axis {
				ax, ok = a, true
				break
			}
		}
	}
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
	by := min(ax.Bottom-bh, max(ax.Top, cur.Y-bh/2))
	placeBadge(p, bx, by, BadgePaint{
		Label:  lbl,
		Width:  bw,
		Height: bh,
		FG:     req.Theme.Text,
		BG:     req.Theme.Tooltip,
		Border: req.Theme.Grid,
	})
}

func fallbackTextWidth(text string, size float64) float64 {
	if size <= 0 {
		size = 11
	}
	return float64(len([]rune(text))) * size * 0.6
}

func measureWidth(m gfx.TextMeasurer, text string, font gfx.FontSpec) float64 {
	if text == "" {
		return 0
	}
	if m != nil {
		return m.MeasureText(text, font).Width
	}
	return fallbackTextWidth(text, font.Size)
}
