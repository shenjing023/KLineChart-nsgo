package render

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/shenjing023/KLineChart-nsgo/internal/compute"
	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

// Scope selects which passes execute in one Pipeline.Execute invocation.
type Scope uint32

// Bitmask flags selecting individual render passes.
const (
	ScopeBackground Scope = 1 << iota
	ScopeGrid
	ScopeSeries
	ScopeMarkers
	ScopeDrawings
	ScopeLastPrice
	ScopeMeasure
	ScopeAxes
	ScopeTimeAxis
	ScopeLegends
	ScopeTooltip
	ScopeHover
	ScopeCrosshair
	ScopeBadges

	// ScopeBasePlot renders the retained static plot layer.
	ScopeBasePlot = ScopeBackground | ScopeGrid | ScopeSeries | ScopeAxes | ScopeTimeAxis
	// ScopeBasePlotPanning renders fixed chrome (background, grid, Y axes) while PanSlab slides.
	ScopeBasePlotPanning = ScopeBackground | ScopeGrid | ScopeAxes
	// ScopePanSlab renders the sliding retained strip contents.
	ScopePanSlab = ScopeSeries | ScopeTimeAxis | ScopeDrawings | ScopeMeasure | ScopeMarkers
	// ScopeTail renders the narrow tail update tile.
	ScopeTail = ScopeSeries
	// ScopeFullExport composites every exportable layer in strict Z-order.
	ScopeFullExport = ScopeBackground | ScopeGrid | ScopeSeries | ScopeMarkers | ScopeDrawings |
		ScopeLastPrice | ScopeMeasure | ScopeAxes | ScopeTimeAxis | ScopeLegends | ScopeTooltip | ScopeCrosshair | ScopeBadges
)

// Has reports whether s includes any flag bit from f.
func (s Scope) Has(f Scope) bool { return s&f != 0 }

// SeriesStyle customizes visual styling for a non-primary series.
type SeriesStyle struct {
	Color        gfx.Color
	FallingColor gfx.Color
	LineWidth    float64
	Dash         []float64
	FillAlpha    float64
	Label        string
	HideInLegend bool
}

// VolumeStyleFunc optionally overrides per-bar volume fill/hollow styling.
type VolumeStyleFunc func(bar data.Bar, index int) (color gfx.Color, hollow bool, custom bool)

// MarkerItem is an immutable render-ready bar marker.
type MarkerItem struct {
	Pane      scene.PaneID
	Axis      scene.AxisID
	Timestamp int64
	Above     bool
	Glyph     gfx.MarkerGlyph
	Color     gfx.Color
	Text      string
}

// OverlayPaintContext supplies read-only coordinates and helpers to DrawingsPass.
type OverlayPaintContext struct {
	Layout    scene.LayoutSnapshot
	Scales    map[scene.AxisKey]scene.PriceScale
	Primary   *data.Store
	Theme     Theme
	Pixel     gfx.PixelAlign
	Measurer  gfx.TextMeasurer
	Precision int
	OffsetX   float64
	ForExport bool
}

// OverlayDrawer renders persistent and draft overlays into DrawingsPass.
type OverlayDrawer interface {
	PaintOverlays(p gfx.Painter, ctx OverlayPaintContext)
}

// FrameRequest bundles all read-only inputs required by Pipeline.Execute.
type FrameRequest struct {
	Layout           scene.LayoutSnapshot
	Scales           map[scene.AxisKey]scene.PriceScale
	Model            *scene.Model
	Primary          *data.Store
	Compute          *compute.Engine
	Theme            Theme
	PriceStyle       PriceStyle
	TooltipMode      TooltipMode
	Timezone         *time.Location
	Precision        int
	Pixel            gfx.PixelAlign
	Measurer         gfx.TextMeasurer
	Tail             TailContext
	SeriesStyles     map[scene.SeriesID]SeriesStyle
	VolumeStyleFn    VolumeStyleFunc
	Markers          []MarkerItem
	OverlayDrawer    OverlayDrawer
	ShowLastPrice    bool
	ShowLegends      bool
	ShowCursorBadges bool
	Measure          *MeasurePaint
	HoverUI          *HoverUIPaint
	Cursor           CursorSnapshot
	ForExport        bool
}

type markerLODKey struct {
	pane   scene.PaneID
	axis   scene.AxisID
	above  bool
	glyph  gfx.MarkerGlyph
	color  gfx.Color
	column int
}

type markerStackKey struct {
	axis  scene.AxisID
	index int
}

// Each side reserves a contiguous interval; start and edge encode stacking
// direction. A zero-length interval denotes an unoccupied side.
type markerExtent struct{ start, edge float64 }
type markerStack [2]markerExtent

// Pipeline executes the single-track pass sequence selected by Scope while
// reusing scratch buffers to keep steady-state recording near zero-allocation.
type Pipeline struct {
	labels        labelCache
	wicks         [3][]gfx.Rect
	bodies        [3][]gfx.Rect
	rectsA        []gfx.Rect
	rectsB        []gfx.Rect
	segs          []gfx.Segment
	pts           []gfx.Point
	poly          []gfx.Point
	lodBuf        []data.OHLCVBucket
	primaryLOD    data.LODCache
	m4Buf         []compute.OutputBucket
	cmpLodBuf     []scene.AlignedBucket
	cmpCaches     map[scene.SeriesID]*scene.AlignedLODCache
	cmpIdxBuf     []int
	seriesBuf     []scene.SeriesSpec
	markerSeen    map[markerLODKey]struct{}
	markerRects   map[gfx.Color][]gfx.Rect
	markerStack   map[markerStackKey]markerStack
	markerColors  []gfx.Color
	markerPrimary *data.Store
	markerTimeRev uint64
	markerTS      []int64
	markerIndices []int
}

// ForgetComparison drops any cached references to an explicitly detached
// comparison store immediately, including an unmounted chart.
func (pl *Pipeline) ForgetComparison(id scene.SeriesID) {
	delete(pl.cmpCaches, id)
	clear(pl.seriesBuf)
	pl.seriesBuf = pl.seriesBuf[:0]
}

// Execute runs all passes selected by scope in canonical Z-order.
func (pl *Pipeline) Execute(p gfx.Painter, scope Scope, req *FrameRequest) {
	if p == nil || req == nil {
		return
	}
	g := req.Layout
	if scope.Has(ScopeBackground) {
		pl.passBackground(p, req)
	}
	if g.PlotWidth <= 0 || len(g.Panes) == 0 {
		if scope.Has(ScopeSeries) {
			pl.clearPrimaryLOD()
		}
		return
	}
	vis := g.Time.Visible()
	if vis.From >= vis.To {
		if scope.Has(ScopeSeries) {
			pl.clearPrimaryLOD()
		}
		return
	}
	if scope.Has(ScopeGrid) {
		pl.passGrid(p, req)
	}
	// Live axis text lives outside the plot clip. Record it before paths,
	// avoiding Drawing.FillText's replay of the accumulated path history.
	// Preserve the export/PanSlab pass order, including overlay labels.
	earlyAxes := !req.ForExport && scope&ScopeBasePlot == ScopeBasePlot
	if earlyAxes {
		pl.passAxisLabels(p, req, true, true)
		pl.passTimeAxis(p, req)
	}
	if scope.Has(ScopeSeries) {
		pl.passSeries(p, req)
	}
	if scope.Has(ScopeMarkers) && len(req.Markers) > 0 {
		pl.passMarkers(p, req)
	}
	if scope.Has(ScopeDrawings) && req.OverlayDrawer != nil {
		pl.passDrawings(p, req)
	}
	if scope.Has(ScopeLastPrice) && req.ShowLastPrice {
		pl.passLastPrice(p, req)
	}
	if scope.Has(ScopeMeasure) && req.Measure != nil && req.Measure.Visible {
		PaintMeasure(p, *req.Measure, req.Pixel, req.Measurer)
	}
	if scope.Has(ScopeAxes) {
		pl.passAxisDividers(p, req)
		pl.passAxisLabels(p, req, false, !earlyAxes)
	}
	if scope.Has(ScopeTimeAxis) && !earlyAxes {
		pl.passTimeAxis(p, req)
	}
	if scope.Has(ScopeLegends) && req.ShowLegends {
		pl.passLegends(p, req)
	}
	if scope.Has(ScopeTooltip) {
		pl.passTooltip(p, req)
	}
	if scope.Has(ScopeHover) && req.HoverUI != nil {
		PaintHoverUI(p, *req.HoverUI, req.Pixel)
	}
	if scope.Has(ScopeCrosshair) && req.Cursor.Shown {
		pl.passCrosshair(p, req)
	}
	if scope.Has(ScopeBadges) && req.ShowCursorBadges && req.Cursor.Shown {
		pl.passCursorBadges(p, req)
	}
}

func (pl *Pipeline) passBackground(p gfx.Painter, req *FrameRequest) {
	g := req.Layout
	t := req.Theme
	p.FillRects(t.Background, []gfx.Rect{{X: 0, Y: 0, W: g.Width, H: g.Height}})
	if g.PlotWidth <= 0 {
		return
	}
	vis := g.Time.Visible()
	empty := vis.From >= vis.To
	if (!req.ShowLegends && req.TooltipMode != TooltipFixed) || empty {
		p.DrawText("OHLC  /  VOL", gfx.Point{X: g.PlotLeft + 10, Y: 13}, FontHeader, t.Text, gfx.AlignLeft, gfx.BaselineMiddle)
	}
	if empty {
		p.DrawText("No data", gfx.Point{X: g.Width / 2, Y: g.Height / 2}, FontSmall, t.Muted, gfx.AlignCenter, gfx.BaselineMiddle)
	}
}

func (pl *Pipeline) passGrid(p gfx.Painter, req *FrameRequest) {
	g := req.Layout
	px := req.Pixel
	pl.segs = pl.segs[:0]
	plotLeft, plotRight := g.PlotLeft, g.PlotRight()

	for _, pane := range g.Panes {
		// Horizontal tick grid lines come from the price pane's primary axis; sub-panes draw top/bottom dividers.
		if pane.ID != scene.PricePane {
			topY := px.StrokeY(pane.Top)
			botY := px.StrokeY(pane.Bottom)
			pl.segs = append(pl.segs,
				gfx.Segment{X1: plotLeft, Y1: topY, X2: plotRight, Y2: topY},
				gfx.Segment{X1: plotLeft, Y1: botY, X2: plotRight, Y2: botY},
			)
			continue
		}
		ax, ok := primaryAxisForPane(pane)
		if !ok {
			continue
		}
		scale, ok := req.Scales[scene.AxisKey{Pane: pane.ID, Axis: ax.Spec.ID}]
		if !ok {
			continue
		}
		limit := min(5, max(2, int((ax.Bottom-ax.Top)/20)))
		for _, tick := range pl.labels.axis(scale, limit, ax.Spec.Precision, ax.Spec.UnitSuffix) {
			y := px.StrokeY(scale.Y(tick.value, ax.Top, ax.Bottom))
			pl.segs = append(pl.segs, gfx.Segment{X1: plotLeft, Y1: y, X2: plotRight, Y2: y})
		}
	}
	if len(pl.segs) > 0 {
		p.StrokeSegments(req.Theme.Grid, px.Width(), nil, pl.segs)
	}
}

func primaryAxisForPane(pane scene.PaneLayout) (scene.AxisLayout, bool) {
	for _, a := range pane.Axes {
		if a.Spec.Side == scene.AxisRight {
			return a, true
		}
	}
	for _, a := range pane.Axes {
		if a.Spec.Side == scene.AxisLeft {
			return a, true
		}
	}
	if len(pane.Axes) > 0 {
		return pane.Axes[0], true
	}
	return scene.AxisLayout{}, false
}

func (pl *Pipeline) passAxisDividers(p gfx.Painter, req *FrameRequest) {
	g := req.Layout
	px := req.Pixel
	t := req.Theme
	pl.segs = pl.segs[:0]

	// Right axis divider line.
	if g.RightAxisW > 0 {
		rx := px.StrokeX(g.PlotRight())
		pl.segs = append(pl.segs, gfx.Segment{X1: rx, Y1: g.Top(), X2: rx, Y2: g.Bottom()})
	}
	// Left axis divider line (when any pane uses AxisLeft).
	if g.LeftAxisW > 0 {
		lx := px.StrokeX(g.PlotLeft)
		pl.segs = append(pl.segs, gfx.Segment{X1: lx, Y1: g.Top(), X2: lx, Y2: g.Bottom()})
	}
	if len(pl.segs) > 0 {
		p.StrokeSegments(t.Grid, px.Width(), nil, pl.segs)
	}

}

func (pl *Pipeline) passAxisLabels(p gfx.Painter, req *FrameRequest, skipTitles, drawAxisValues bool) {
	g, px, t := req.Layout, req.Pixel, req.Theme

	for _, pane := range g.Panes {
		if !skipTitles && !req.ShowLegends && pane.ID != scene.PricePane && pane.Label != "" {
			p.DrawText(pane.Label, gfx.Point{X: g.PlotLeft + 8, Y: pane.Top + 8}, FontSmall, t.Muted, gfx.AlignLeft, gfx.BaselineMiddle)
		}
		if !drawAxisValues {
			continue
		}
		for _, ax := range pane.Axes {
			if ax.Spec.Side == scene.AxisOverlay {
				continue
			}
			scale, ok := req.Scales[scene.AxisKey{Pane: pane.ID, Axis: ax.Spec.ID}]
			if !ok {
				continue
			}
			var tx float64
			var align gfx.TextAlign
			if ax.Spec.Side == scene.AxisLeft {
				tx = g.PlotLeft - 5
				align = gfx.AlignRight
			} else {
				tx = g.PlotRight() + 5
				align = gfx.AlignLeft
			}
			if pane.ID == scene.VolumePane && ax.Spec.ID == scene.DefaultAxis {
				p.DrawText(FormatVolume(scale.High), gfx.Point{X: tx, Y: ax.Top + 4}, FontSmall, t.Muted, align, gfx.BaselineMiddle)
				if scale.Low != 0 {
					p.DrawText(FormatVolume(scale.Low), gfx.Point{X: tx, Y: ax.Bottom - 5}, FontSmall, t.Muted, align, gfx.BaselineMiddle)
				}
				continue
			}
			limit := min(5, max(2, int((ax.Bottom-ax.Top)/20)))
			for _, tick := range pl.labels.axis(scale, limit, ax.Spec.Precision, ax.Spec.UnitSuffix) {
				lbl := tick.label
				y := px.StrokeY(scale.Y(tick.value, ax.Top, ax.Bottom))
				if y < ax.Top+4 || y > ax.Bottom-4 {
					continue
				}
				p.DrawText(lbl, gfx.Point{X: tx, Y: y}, FontSmall, t.Muted, align, gfx.BaselineMiddle)
			}
		}
	}
}

// passTimeAxis uses unified bar-spacing ticks across normal, PanSlab, and FitAll
// modes so releasing a pan never causes time ticks to jump.
func (pl *Pipeline) passTimeAxis(p gfx.Painter, req *FrameRequest) {
	g := req.Layout
	store := req.Primary
	if store == nil || store.Len() == 0 {
		return
	}
	r := g.Time.Visible()
	if r.From >= r.To {
		return
	}
	at := g.Bottom()
	px := req.Pixel
	spanMs := float64(store.Timestamp(r.To-1)) - float64(store.Timestamp(r.From))
	fmtStr := TimeAxisFormat(spanMs)
	pl.segs = pl.segs[:0]

	// In PanSlab mode, coordinates are already slab-local (PlotLeft == 0 in canvas).
	// In normal/export mode, plot X starts at g.PlotLeft - req.Tail.OffsetX.
	originX := g.PlotLeft - req.Tail.OffsetX
	if g.Time.FitAll() {
		// Show evenly spaced ticks anchored cleanly at first and last timestamps.
		maxTicks := max(2, min(8, int(g.PlotWidth/110)+1))
		lastIdx := -1
		for k := 0; k < maxTicks; k++ {
			var idx int
			if k == maxTicks-1 {
				idx = r.To - 1
			} else {
				idx = r.From + k*(r.To-1-r.From)/(maxTicks-1)
			}
			if idx == lastIdx {
				continue
			}
			lastIdx = idx
			x := originX + g.Time.Center(idx)
			tx := px.StrokeX(x)
			pl.segs = append(pl.segs, gfx.Segment{X1: tx, Y1: at, X2: tx, Y2: at + 4})
			align := gfx.AlignCenter
			if k == 0 {
				align = gfx.AlignLeft
				x = max(originX+2, x)
			} else if k == maxTicks-1 {
				align = gfx.AlignRight
				x = min(originX+g.PlotWidth-2, x)
			}
			p.DrawText(pl.labels.date(store.Timestamp(idx), req.Timezone, fmtStr), gfx.Point{X: x, Y: at + 14}, FontSmall, req.Theme.Muted, align, gfx.BaselineMiddle)
		}
		if len(pl.segs) > 0 {
			p.StrokeSegments(req.Theme.Grid, px.Width(), nil, pl.segs)
		}
		return
	}

	step := max(1, int(math.Ceil(104.0/max(0.001, g.Time.Space()))))
	first := r.From + (step-r.From%step)%step
	for i := first; i < r.To; i += step {
		localX := g.Time.Center(i)
		if localX < 28 || localX > g.PlotWidth-28 {
			continue
		}
		x := originX + localX
		tx := px.StrokeX(x)
		pl.segs = append(pl.segs, gfx.Segment{X1: tx, Y1: at, X2: tx, Y2: at + 4})
		p.DrawText(pl.labels.date(store.Timestamp(i), req.Timezone, fmtStr), gfx.Point{X: x, Y: at + 14}, FontSmall, req.Theme.Muted, gfx.AlignCenter, gfx.BaselineMiddle)
	}
	if len(pl.segs) > 0 {
		p.StrokeSegments(req.Theme.Grid, px.Width(), nil, pl.segs)
	}
}

type barTone uint8

const (
	toneRising barTone = iota
	toneFalling
	toneUnchanged
)

func toneFor(open, closeVal float64) barTone {
	switch {
	case closeVal > open:
		return toneRising
	case closeVal < open:
		return toneFalling
	default:
		return toneUnchanged
	}
}

func (pl *Pipeline) clearPrimaryLOD() {
	pl.primaryLOD.Clear()
	pl.lodBuf = nil
}

func (pl *Pipeline) passSeries(p gfx.Painter, req *FrameRequest) {
	if req.Model == nil || req.Primary == nil {
		pl.clearPrimaryLOD()
		return
	}
	g := req.Layout
	vis := g.Time.Visible()
	if vis.From >= vis.To {
		pl.clearPrimaryLOD()
		return
	}
	lodActive := g.Time.LODActive() && !req.Tail.Active
	if lodActive {
		maxB := scene.LODBucketCount(g.PlotWidth)
		pl.lodBuf = pl.primaryLOD.Query(req.Primary, vis.From, vis.To, maxB)
	} else {
		pl.clearPrimaryLOD()
	}

	// Copy and sort series by ZIndex stably into reusable buffer.
	pl.seriesBuf = req.Model.SeriesInto(pl.seriesBuf)
	slices.SortStableFunc(pl.seriesBuf, func(a, b scene.SeriesSpec) int { return cmp.Compare(a.ZIndex, b.ZIndex) })

	// Determine effective horizontal range for discrete vs continuous series.
	barR := vis
	connR := vis
	if req.Tail.Active {
		barR = req.Tail.BarRange
		connR = req.Tail.ConnectRange
	} else if req.Tail.BaseTailClipActive || req.Tail.BaseTailClipX > 0 {
		barR = scene.Range{From: vis.From, To: max(vis.From, vis.To-1)}
		connR = barR
	}

	originX := g.PlotLeft - req.Tail.OffsetX
	clipLeft := g.PlotLeft
	clipW := g.PlotWidth
	if req.Tail.Active {
		clipLeft = 0
		clipW = g.PlotWidth
	}

	for _, pane := range g.Panes {
		if pane.Bottom <= pane.Top {
			continue
		}
		// One ClipRect per pane to avoid Windows Direct2D pushLayer overhead.
		p.Save()
		clip := gfx.Rect{X: clipLeft, Y: pane.Top, W: clipW, H: pane.Bottom - pane.Top}
		if np, ok := p.(*NSGoPainter); ok && req.Tail.Active && !req.ForExport {
			np.deferTailClip(clip, req.Pixel.Width())
		} else {
			p.ClipRect(clip)
		}

		paletteIdx := 0
		for _, spec := range pl.seriesBuf {
			if spec.Hidden || spec.Pane != pane.ID {
				continue
			}
			axisID := spec.Axis
			if axisID == "" {
				axisID = scene.DefaultAxis
			}
			aTop, aBot, ok := pane.AxisRect(axisID)
			if !ok || aBot <= aTop {
				continue
			}
			scale, ok := req.Scales[scene.AxisKey{Pane: pane.ID, Axis: axisID}]
			if !ok {
				continue
			}
			style := req.SeriesStyles[spec.ID]
			if style.Color == 0 {
				style.Color = DefaultSeriesPalette[paletteIdx%len(DefaultSeriesPalette)]
			}
			paletteIdx++

			switch spec.Source.Kind {
			case scene.SourcePrimaryOHLC:
				if lodActive {
					pl.drawPrimaryOHLCLOD(p, req, aTop, aBot, scale, originX)
				} else {
					pl.drawPrimaryOHLC(p, req, aTop, aBot, scale, barR, connR, originX)
				}
			case scene.SourcePrimaryVolume:
				if lodActive {
					pl.drawPrimaryVolumeLOD(p, req, aTop, aBot, scale, originX)
				} else {
					pl.drawPrimaryVolume(p, req, aTop, aBot, scale, barR, originX)
				}
			case scene.SourceComputeNode:
				if req.Compute == nil {
					continue
				}
				out := req.Compute.Output(spec.Source.Node)
				if out == nil {
					continue
				}
				if lodActive {
					pl.drawComputeLOD(p, req, spec, style, out, aTop, aBot, scale, vis, originX)
				} else {
					pl.drawComputeNormal(p, req, spec, style, out, aTop, aBot, scale, barR, connR, originX)
				}
			case scene.SourceCompareStore:
				if spec.Source.Store == nil {
					continue
				}
				if lodActive {
					pl.drawCompareLOD(p, req, spec, style, aTop, aBot, scale, originX)
				} else {
					pl.drawCompareNormal(p, req, spec, style, aTop, aBot, scale, connR, originX)
				}
			}
		}

		p.Restore()
	}
}

// hollowStrokeRect aligns stroke centers within the snapped body. With no
// interior physical pixel left, use a solid body rather than double-stroking.
func hollowStrokeRect(r gfx.Rect, pw float64) (gfx.Rect, bool) {
	limit := 2*pw + 1e-9*pw
	if r.W <= limit || r.H <= limit {
		return r, false
	}
	r.X += pw / 2
	r.Y += pw / 2
	r.W -= pw
	r.H -= pw
	return r, true
}

func (pl *Pipeline) drawPrimaryOHLC(p gfx.Painter, req *FrameRequest, top, bottom float64, scale scene.PriceScale, barR, connR scene.Range, originX float64) {
	project := scale.ProjectY(top, bottom)
	g := req.Layout
	store := req.Primary
	px := req.Pixel
	t := req.Theme
	colors := [3]gfx.Color{t.Rising, t.Falling, t.Unchanged}
	bodyW := CandleWidth(g.Time.Space())

	switch req.PriceStyle {
	case PriceCandles:
		if barR.From >= barR.To {
			return
		}
		for s := range 3 {
			pl.wicks[s] = pl.wicks[s][:0]
			pl.bodies[s] = pl.bodies[s][:0]
		}
		pw := px.Width()
		for i := barR.From; i < barR.To; i++ {
			b := store.Bar(i)
			slot := toneFor(b.Open, b.Close)
			x := originX + g.Time.Center(i)
			if b.High != b.Low {
				lx, w := px.SpanX(x-pw/2, pw)
				ty, h := px.SpanY(project.At(b.High), project.At(b.Low))
				pl.wicks[slot] = append(pl.wicks[slot], gfx.Rect{X: lx, Y: ty, W: w, H: h})
			}
			lx, w := px.SpanX(x-bodyW/2, bodyW)
			ty, h := px.SpanY(project.At(b.Open), project.At(b.Close))
			pl.bodies[slot] = append(pl.bodies[slot], gfx.Rect{X: lx, Y: ty, W: w, H: h})
		}
		// Keep wicks and bodies in separate fills so translucent themes retain compositing.
		for slot := range 3 {
			if len(pl.wicks[slot]) > 0 {
				p.FillRects(colors[slot], pl.wicks[slot])
			}
			if len(pl.bodies[slot]) > 0 {
				p.FillRects(colors[slot], pl.bodies[slot])
			}
		}

	case PriceHollow:
		if barR.From >= barR.To {
			return
		}
		pw := px.Width()
		for slot := range 3 {
			pl.wicks[slot] = pl.wicks[slot][:0]
			pl.bodies[slot] = pl.bodies[slot][:0]
		}
		pl.segs = pl.segs[:0]
		for i := barR.From; i < barR.To; i++ {
			b := store.Bar(i)
			slot := toneFor(b.Open, b.Close)
			x := originX + g.Time.Center(i)
			yO := project.At(b.Open)
			yC := project.At(b.Close)
			yH := project.At(b.High)
			yL := project.At(b.Low)
			if slot == toneRising {
				hiBody, loBody := min(yO, yC), max(yO, yC)
				wx := px.StrokeX(x)
				if yH < hiBody {
					pl.segs = append(pl.segs, gfx.Segment{X1: wx, Y1: yH, X2: wx, Y2: hiBody})
				}
				if yL > loBody {
					pl.segs = append(pl.segs, gfx.Segment{X1: wx, Y1: loBody, X2: wx, Y2: yL})
				}
				lx, w := px.SpanX(x-bodyW/2, bodyW)
				ty, h := px.SpanY(yO, yC)
				pl.bodies[toneRising] = append(pl.bodies[toneRising], gfx.Rect{X: lx, Y: ty, W: w, H: h})
			} else {
				if b.High != b.Low {
					lx, w := px.SpanX(x-pw/2, pw)
					ty, h := px.SpanY(yH, yL)
					pl.wicks[slot] = append(pl.wicks[slot], gfx.Rect{X: lx, Y: ty, W: w, H: h})
				}
				lx, w := px.SpanX(x-bodyW/2, bodyW)
				ty, h := px.SpanY(yO, yC)
				pl.bodies[slot] = append(pl.bodies[slot], gfx.Rect{X: lx, Y: ty, W: w, H: h})
			}
		}
		// Only batch live native strokes with enough empty physical-pixel
		// separation; the export Tape and overlapping/transparent paths
		// retain individual rectangle strokes and the same Z order.
		hollow := pl.bodies[toneRising]
		pl.rectsA = pl.rectsA[:0]
		if np, ok := p.(*NSGoPainter); ok && colors[toneRising].Alpha() == 255 && disjointStrokeRects(hollow, pw) {
			for _, r := range hollow {
				inner, stroke := hollowStrokeRect(r, pw)
				if !stroke {
					break
				}
				pl.rectsA = append(pl.rectsA, inner)
			}
			if len(pl.rectsA) == len(hollow) {
				np.strokeRects(colors[toneRising], pw, pl.rectsA)
			}
		}
		if len(pl.rectsA) != len(hollow) {
			for _, r := range hollow {
				inner, stroke := hollowStrokeRect(r, pw)
				if stroke {
					p.RoundRectPanel(inner, 0, 0, colors[toneRising], pw)
				} else {
					p.FillRects(colors[toneRising], []gfx.Rect{r})
				}
			}
		}
		if len(pl.segs) > 0 {
			p.StrokeSegments(colors[toneRising], pw, nil, pl.segs)
		}
		for slot := 1; slot < 3; slot++ {
			if len(pl.wicks[slot]) > 0 {
				p.FillRects(colors[slot], pl.wicks[slot])
			}
			if len(pl.bodies[slot]) > 0 {
				p.FillRects(colors[slot], pl.bodies[slot])
			}
		}

	case PriceOHLC:
		if barR.From >= barR.To {
			return
		}
		pw := px.Width()
		tickHalf := max(1.5, bodyW/2)
		for slot := range 3 {
			pl.segs = pl.segs[:0]
			for i := barR.From; i < barR.To; i++ {
				b := store.Bar(i)
				if toneFor(b.Open, b.Close) != barTone(slot) {
					continue
				}
				x := px.StrokeX(originX + g.Time.Center(i))
				yH := project.At(b.High)
				yL := project.At(b.Low)
				yO := px.StrokeY(project.At(b.Open))
				yC := px.StrokeY(project.At(b.Close))
				pl.segs = append(pl.segs,
					gfx.Segment{X1: x, Y1: yH, X2: x, Y2: yL},
					gfx.Segment{X1: x - tickHalf, Y1: yO, X2: x, Y2: yO},
					gfx.Segment{X1: x, Y1: yC, X2: x + tickHalf, Y2: yC},
				)
			}
			if len(pl.segs) > 0 {
				p.StrokeSegments(colors[slot], pw, nil, pl.segs)
			}
		}

	case PriceLine, PriceArea:
		r := connR
		clipBase := !req.Tail.Active && (req.Tail.BaseTailClipActive || req.Tail.BaseTailClipX > 0) && req.PriceStyle == PriceArea
		if clipBase {
			r = g.Time.Visible()
			clipW := req.Tail.BaseTailClipX
			if r.To-r.From >= 2 {
				clipW = max(clipW, g.Time.Center(r.To-2))
			}
			p.Save()
			p.ClipRect(gfx.Rect{X: g.PlotLeft, Y: top, W: clipW, H: bottom - top})
		}
		if r.To-r.From >= 2 {
			pl.pts = pl.pts[:0]
			for i := r.From; i < r.To; i++ {
				pl.pts = append(pl.pts, gfx.Point{
					X: originX + g.Time.Center(i),
					Y: project.At(store.Close(i)),
				})
			}
			pl.fillAreaAndStroke(p, t.Average[1], 1.5, nil, gfx.JoinMiter, req.PriceStyle == PriceArea, 0.18, bottom)
		}
		if clipBase {
			p.Restore()
		}
	}
}

func (pl *Pipeline) fillAreaAndStroke(p gfx.Painter, col gfx.Color, lineW float64, dash []float64, join gfx.LineJoin, fillArea bool, fillAlpha, bottom float64) {
	if len(pl.pts) < 2 {
		return
	}
	if fillArea {
		if fillAlpha <= 0 {
			fillAlpha = 0.16
		}
		pl.poly = append(pl.poly[:0], pl.pts...)
		pl.poly = append(pl.poly,
			gfx.Point{X: pl.pts[len(pl.pts)-1].X, Y: bottom},
			gfx.Point{X: pl.pts[0].X, Y: bottom},
		)
		p.FillPolygon(col.WithAlphaFrac(fillAlpha), pl.poly)
	}
	p.StrokePolyline(col, lineW, dash, join, pl.pts)
}

func (pl *Pipeline) flushPolyline(p gfx.Painter, col gfx.Color, lineW float64, dash []float64, join gfx.LineJoin) {
	if len(pl.pts) >= 2 {
		p.StrokePolyline(col, lineW, dash, join, pl.pts)
	}
	pl.pts = pl.pts[:0]
}

func (pl *Pipeline) appendLODExtrema(xm, yMin, yMax float64, minFirst bool) {
	if math.Abs(yMin-yMax) < 1.0 {
		pl.appendMergedPt(gfx.Point{X: xm, Y: (yMin + yMax) * 0.5})
		return
	}
	if minFirst {
		pl.appendMergedPt(gfx.Point{X: xm, Y: yMin})
		pl.appendMergedPt(gfx.Point{X: xm, Y: yMax})
		return
	}
	pl.appendMergedPt(gfx.Point{X: xm, Y: yMax})
	pl.appendMergedPt(gfx.Point{X: xm, Y: yMin})
}

func flushToneRects(p gfx.Painter, colors [3]gfx.Color, buckets *[3][]gfx.Rect) {
	for slot := range 3 {
		if len(buckets[slot]) > 0 {
			p.FillRects(colors[slot], buckets[slot])
		}
	}
}

func (pl *Pipeline) drawPrimaryOHLCLOD(p gfx.Painter, req *FrameRequest, top, bottom float64, scale scene.PriceScale, originX float64) {
	project := scale.ProjectY(top, bottom)
	if len(pl.lodBuf) == 0 {
		return
	}
	g := req.Layout
	px := req.Pixel
	t := req.Theme
	colors := [3]gfx.Color{t.Rising, t.Falling, t.Unchanged}

	if req.PriceStyle == PriceLine || req.PriceStyle == PriceArea {
		pl.pts = pl.pts[:0]
		for _, bk := range pl.lodBuf {
			if bk.From >= bk.To {
				continue
			}
			xm := originX + g.Time.X(float64(bk.From+bk.To)*0.5)
			pl.appendLODExtrema(xm, project.At(bk.MinClose), project.At(bk.MaxClose), bk.MinCloseIndex <= bk.MaxCloseIndex)
		}
		pl.fillAreaAndStroke(p, t.Average[1], 1.3, nil, gfx.JoinBevel, req.PriceStyle == PriceArea, 0.18, bottom)
		return
	}

	for s := range 3 {
		pl.wicks[s] = pl.wicks[s][:0]
	}
	pw := px.Width()
	for _, bk := range pl.lodBuf {
		slot := toneFor(bk.Open, bk.Close)
		x0 := originX + g.Time.X(float64(bk.From))
		x1 := originX + g.Time.X(float64(bk.To))
		cx := (x0 + x1) * 0.5
		bw := max(pw, min(2.0, (x1-x0)*0.7))
		lx, w := px.SpanX(cx-bw/2, bw)
		ty, h := px.SpanY(project.At(bk.High), project.At(bk.Low))
		pl.wicks[slot] = append(pl.wicks[slot], gfx.Rect{X: lx, Y: ty, W: w, H: h})
	}
	flushToneRects(p, colors, &pl.wicks)
}

func (pl *Pipeline) drawPrimaryVolume(p gfx.Painter, req *FrameRequest, top, bottom float64, scale scene.PriceScale, barR scene.Range, originX float64) {
	project := scale.ProjectY(top, bottom)
	if barR.From >= barR.To {
		return
	}
	g := req.Layout
	store := req.Primary
	px := req.Pixel
	t := req.Theme
	colors := [3]gfx.Color{
		t.Rising.WithAlphaFrac(0.68),
		t.Falling.WithAlphaFrac(0.68),
		t.Unchanged.WithAlphaFrac(0.68),
	}
	bodyW := CandleWidth(g.Time.Space())
	zeroY := project.At(0)

	if req.VolumeStyleFn == nil {
		for s := range 3 {
			pl.bodies[s] = pl.bodies[s][:0]
		}
		for i := barR.From; i < barR.To; i++ {
			b := store.Bar(i)
			if b.Volume <= 0 {
				continue
			}
			y := project.At(b.Volume)
			if zeroY <= y {
				continue
			}
			slot := toneFor(b.Open, b.Close)
			lx, w := px.SpanX(originX+g.Time.Center(i)-bodyW/2, bodyW)
			ty, h := px.SpanY(y, zeroY)
			pl.bodies[slot] = append(pl.bodies[slot], gfx.Rect{X: lx, Y: ty, W: w, H: h})
		}
		flushToneRects(p, colors, &pl.bodies)
		return
	}

	// Custom per-bar volume styling with full PixelAlign (preserves v1.0.1 fix).
	pw := px.Width()
	for i := barR.From; i < barR.To; i++ {
		b := store.Bar(i)
		if b.Volume <= 0 {
			continue
		}
		y := project.At(b.Volume)
		if zeroY <= y {
			continue
		}
		col, hollow, custom := req.VolumeStyleFn(b, i)
		if !custom {
			col = colors[toneFor(b.Open, b.Close)]
		}
		lx, w := px.SpanX(originX+g.Time.Center(i)-bodyW/2, bodyW)
		ty, h := px.SpanY(y, zeroY)
		r := gfx.Rect{X: lx, Y: ty, W: w, H: h}
		if hollow {
			if inner, stroke := hollowStrokeRect(r, pw); stroke {
				p.RoundRectPanel(inner, 0, 0, col, pw)
				continue
			}
		}
		p.FillRects(col, []gfx.Rect{r})
	}
}

func (pl *Pipeline) drawPrimaryVolumeLOD(p gfx.Painter, req *FrameRequest, top, bottom float64, scale scene.PriceScale, originX float64) {
	project := scale.ProjectY(top, bottom)
	if len(pl.lodBuf) == 0 {
		return
	}
	g := req.Layout
	px := req.Pixel
	t := req.Theme
	colors := [3]gfx.Color{
		t.Rising.WithAlphaFrac(0.68),
		t.Falling.WithAlphaFrac(0.68),
		t.Unchanged.WithAlphaFrac(0.68),
	}
	zeroY := project.At(0)
	for s := range 3 {
		pl.bodies[s] = pl.bodies[s][:0]
	}
	pw := px.Width()
	for _, bk := range pl.lodBuf {
		if bk.SumVolume <= 0 {
			continue
		}
		y := project.At(bk.SumVolume)
		if zeroY <= y {
			continue
		}
		slot := toneFor(bk.Open, bk.Close)
		x0 := originX + g.Time.X(float64(bk.From))
		x1 := originX + g.Time.X(float64(bk.To))
		bw := max(pw, (x1-x0)*0.75)
		cx := (x0 + x1) * 0.5
		lx, w := px.SpanX(cx-bw/2, bw)
		ty, h := px.SpanY(y, zeroY)
		pl.bodies[slot] = append(pl.bodies[slot], gfx.Rect{X: lx, Y: ty, W: w, H: h})
	}
	flushToneRects(p, colors, &pl.bodies)
}

func (pl *Pipeline) drawComputeNormal(p gfx.Painter, req *FrameRequest, spec scene.SeriesSpec, style SeriesStyle, out *compute.OutputStore, top, bottom float64, scale scene.PriceScale, barR, connR scene.Range, originX float64) {
	project := scale.ProjectY(top, bottom)
	g := req.Layout
	px := req.Pixel
	colIdx := spec.Source.Output
	lineW := style.LineWidth
	if lineW <= 0 {
		lineW = 1.3
	}

	switch spec.Kind {
	case scene.SeriesHistogram:
		if barR.From >= barR.To {
			return
		}
		zeroY := project.At(0)
		bodyW := max(px.Width(), CandleWidth(g.Time.Space())*0.75)
		posCol := style.Color
		negCol := style.FallingColor
		if negCol == 0 {
			negCol = req.Theme.Falling
		}
		pl.rectsA = pl.rectsA[:0]
		pl.rectsB = pl.rectsB[:0]
		for i := barR.From; i < barR.To; i++ {
			v := out.Value(i, colIdx)
			if !data.Finite(v) {
				continue
			}
			y := project.At(v)
			lx, w := px.SpanX(originX+g.Time.Center(i)-bodyW/2, bodyW)
			ty, h := px.SpanY(y, zeroY)
			if v >= 0 {
				pl.rectsA = append(pl.rectsA, gfx.Rect{X: lx, Y: ty, W: w, H: h})
			} else {
				pl.rectsB = append(pl.rectsB, gfx.Rect{X: lx, Y: ty, W: w, H: h})
			}
		}
		if len(pl.rectsA) > 0 {
			p.FillRects(posCol, pl.rectsA)
		}
		if len(pl.rectsB) > 0 {
			p.FillRects(negCol, pl.rectsB)
		}

	case scene.SeriesDot:
		if barR.From >= barR.To {
			return
		}
		dot := max(2.0, min(4.0, g.Time.Space()*0.35))
		pl.rectsA = pl.rectsA[:0]
		for i := barR.From; i < barR.To; i++ {
			v := out.Value(i, colIdx)
			if !data.Finite(v) {
				continue
			}
			x := originX + g.Time.Center(i)
			y := project.At(v)
			pl.rectsA = append(pl.rectsA, gfx.Rect{X: x - dot/2, Y: y - dot/2, W: dot, H: dot})
		}
		if len(pl.rectsA) > 0 {
			p.FillRects(style.Color, pl.rectsA)
		}

	default: // SeriesLine, SeriesArea
		if connR.From >= connR.To {
			return
		}
		pl.pts = pl.pts[:0]
		flush := func() {
			pl.fillAreaAndStroke(p, style.Color, lineW, style.Dash, gfx.JoinMiter, spec.Kind == scene.SeriesArea, style.FillAlpha, bottom)
			pl.pts = pl.pts[:0]
		}
		for i := connR.From; i < connR.To; i++ {
			v := out.Value(i, colIdx)
			if !data.Finite(v) {
				flush()
				continue
			}
			pl.pts = append(pl.pts, gfx.Point{
				X: originX + g.Time.Center(i),
				Y: project.At(v),
			})
		}
		flush()
	}
}

func (pl *Pipeline) drawComputeLOD(p gfx.Painter, req *FrameRequest, spec scene.SeriesSpec, style SeriesStyle, out *compute.OutputStore, top, bottom float64, scale scene.PriceScale, vis scene.Range, originX float64) {
	project := scale.ProjectY(top, bottom)
	g := req.Layout
	px := req.Pixel
	maxB := scene.LODBucketCount(g.PlotWidth)
	pl.m4Buf = out.QueryM4Into(spec.Source.Output, vis.From, vis.To, maxB, pl.m4Buf)
	if len(pl.m4Buf) == 0 {
		return
	}
	lineW := style.LineWidth
	if lineW <= 0 {
		lineW = 1.2
	}

	if spec.Kind == scene.SeriesHistogram {
		zeroY := project.At(0)
		posCol := style.Color
		negCol := style.FallingColor
		if negCol == 0 {
			negCol = req.Theme.Falling
		}
		pl.rectsA = pl.rectsA[:0]
		pl.rectsB = pl.rectsB[:0]
		pw := px.Width()
		for _, bk := range pl.m4Buf {
			if !bk.Valid {
				continue
			}
			v := bk.Max
			if math.Abs(bk.Min) > math.Abs(bk.Max) {
				v = bk.Min
			}
			x0 := originX + g.Time.X(float64(bk.From))
			x1 := originX + g.Time.X(float64(bk.To))
			bw := max(pw, (x1-x0)*0.75)
			cx := (x0 + x1) * 0.5
			lx, w := px.SpanX(cx-bw/2, bw)
			ty, h := px.SpanY(project.At(v), zeroY)
			if v >= 0 {
				pl.rectsA = append(pl.rectsA, gfx.Rect{X: lx, Y: ty, W: w, H: h})
			} else {
				pl.rectsB = append(pl.rectsB, gfx.Rect{X: lx, Y: ty, W: w, H: h})
			}
		}
		if len(pl.rectsA) > 0 {
			p.FillRects(posCol, pl.rectsA)
		}
		if len(pl.rectsB) > 0 {
			p.FillRects(negCol, pl.rectsB)
		}
		return
	}

	pl.pts = pl.pts[:0]
	for _, bk := range pl.m4Buf {
		if !bk.Valid {
			pl.flushPolyline(p, style.Color, lineW, style.Dash, gfx.JoinBevel)
			continue
		}
		xm := originX + g.Time.X(float64(bk.From+bk.To)*0.5)
		if bk.HasNaN {
			// Break polyline across NaN gaps while still plotting valid extrema inside the bucket.
			pl.flushPolyline(p, style.Color, lineW, style.Dash, gfx.JoinBevel)
		}
		pl.appendLODExtrema(xm, project.At(bk.Min), project.At(bk.Max), bk.MinIndex <= bk.MaxIndex)
	}
	pl.flushPolyline(p, style.Color, lineW, style.Dash, gfx.JoinBevel)
}

func (pl *Pipeline) drawCompareNormal(p gfx.Painter, req *FrameRequest, spec scene.SeriesSpec, style SeriesStyle, top, bottom float64, scale scene.PriceScale, connR scene.Range, originX float64) {
	project := scale.ProjectY(top, bottom)
	if connR.From >= connR.To {
		return
	}
	g := req.Layout
	lineW := style.LineWidth
	if lineW <= 0 {
		lineW = 1.4
	}
	pl.cmpIdxBuf = scene.AlignVisibleInto(req.Primary, spec.Source.Store, connR, spec.Align, pl.cmpIdxBuf)
	pl.pts = pl.pts[:0]
	for off, secIdx := range pl.cmpIdxBuf {
		if secIdx < 0 {
			pl.flushPolyline(p, style.Color, lineW, style.Dash, gfx.JoinMiter)
			continue
		}
		v := spec.Source.Store.Close(secIdx)
		if !data.Finite(v) {
			pl.flushPolyline(p, style.Color, lineW, style.Dash, gfx.JoinMiter)
			continue
		}
		pl.pts = append(pl.pts, gfx.Point{
			X: originX + g.Time.Center(connR.From+off),
			Y: project.At(v),
		})
	}
	pl.flushPolyline(p, style.Color, lineW, style.Dash, gfx.JoinMiter)
}

func (pl *Pipeline) drawCompareLOD(p gfx.Painter, req *FrameRequest, spec scene.SeriesSpec, style SeriesStyle, top, bottom float64, scale scene.PriceScale, originX float64) {
	project := scale.ProjectY(top, bottom)
	if len(pl.lodBuf) == 0 {
		return
	}
	g := req.Layout
	lineW := style.LineWidth
	if lineW <= 0 {
		lineW = 1.3
	}
	pl.cmpLodBuf = scene.AlignCached(&pl.cmpCaches, spec.ID, req.Primary, spec.Source.Store, pl.lodBuf, spec.Align)
	pl.pts = pl.pts[:0]
	for i, bk := range pl.cmpLodBuf {
		if !bk.Valid {
			pl.flushPolyline(p, style.Color, lineW, style.Dash, gfx.JoinBevel)
			continue
		}
		src := pl.lodBuf[i]
		xm := originX + g.Time.X(float64(src.From+src.To)*0.5)
		pl.appendMergedPt(gfx.Point{X: xm, Y: project.At(bk.Close)})
	}
	pl.flushPolyline(p, style.Color, lineW, style.Dash, gfx.JoinBevel)
}

func (pl *Pipeline) appendMergedPt(pt gfx.Point) {
	n := len(pl.pts)
	if n > 0 {
		last := pl.pts[n-1]
		if math.Abs(pt.X-last.X) < 0.75 && math.Abs(pt.Y-last.Y) < 0.75 {
			return
		}
	}
	pl.pts = append(pl.pts, pt)
}

// markerIndicesFor resolves timestamps once per timeline/marker sequence.
func (pl *Pipeline) markerIndicesFor(store *data.Store, markers []MarkerItem) []int {
	same := pl.markerPrimary == store && pl.markerTimeRev == store.TimeRev() && len(pl.markerTS) == len(markers)
	if same {
		for i, m := range markers {
			if pl.markerTS[i] != m.Timestamp {
				same = false
				break
			}
		}
	}
	if same {
		return pl.markerIndices
	}
	pl.markerPrimary, pl.markerTimeRev = store, store.TimeRev()
	pl.markerTS = pl.markerTS[:0]
	pl.markerIndices = pl.markerIndices[:0]
	for _, m := range markers {
		idx, ok := store.Index(m.Timestamp)
		if !ok {
			idx = -1
		}
		pl.markerTS = append(pl.markerTS, m.Timestamp)
		pl.markerIndices = append(pl.markerIndices, idx)
	}
	return pl.markerIndices
}

func (pl *Pipeline) passMarkers(p gfx.Painter, req *FrameRequest) {
	g := req.Layout
	store := req.Primary
	if store == nil || store.Len() == 0 {
		return
	}
	vis := g.Time.Visible()
	if vis.From >= vis.To {
		return
	}
	originX := g.PlotLeft - req.Tail.OffsetX
	lodActive := g.Time.LODActive()

	if lodActive {
		if pl.markerSeen == nil {
			pl.markerSeen = make(map[markerLODKey]struct{}, 256)
		} else {
			clear(pl.markerSeen)
		}
	}
	if pl.markerRects == nil {
		pl.markerRects = make(map[gfx.Color][]gfx.Rect, 4)
	}
	if pl.markerStack == nil {
		pl.markerStack = make(map[markerStackKey]markerStack, 32)
	}
	firstTS := store.Timestamp(vis.From)
	lastTS := store.Timestamp(vis.To - 1)
	indices := pl.markerIndicesFor(store, req.Markers)

	// Group markers per pane so each pane issues only one ClipRect.
	for _, pane := range g.Panes {
		if pane.Bottom <= pane.Top {
			continue
		}
		p.Save()
		p.ClipRect(gfx.Rect{X: g.PlotLeft, Y: pane.Top, W: g.PlotWidth, H: pane.Bottom - pane.Top})

		clear(pl.markerStack)
		for col, s := range pl.markerRects {
			pl.markerRects[col] = s[:0]
		}
		pl.markerColors = pl.markerColors[:0]
		// Dense, time-ordered markers often repeat the exact same LOD
		// key in consecutive entries. Avoid rehashing that key; the map
		// still handles arbitrary interleaving and nonadjacent duplicates.
		var previousLOD markerLODKey
		hasPreviousLOD := false
		for mi, m := range req.Markers {
			if m.Pane != pane.ID || m.Timestamp < firstTS || m.Timestamp > lastTS {
				continue
			}
			idx := indices[mi]
			if idx < vis.From || idx >= vis.To {
				continue
			}
			x := originX + g.Time.Center(idx)
			col := m.Color
			if col == 0 {
				if m.Above {
					col = req.Theme.Falling
				} else {
					col = req.Theme.Rising
				}
			}
			axisID := m.Axis
			if axisID == "" {
				axisID = scene.DefaultAxis
			}
			if lodActive {
				mk := markerLODKey{
					pane:   pane.ID,
					axis:   axisID,
					above:  m.Above,
					glyph:  m.Glyph,
					color:  col,
					column: int(math.Floor(x / 6.0)),
				}
				if hasPreviousLOD && mk == previousLOD {
					continue
				}
				previousLOD, hasPreviousLOD = mk, true
				if _, dup := pl.markerSeen[mk]; dup {
					continue
				}
				pl.markerSeen[mk] = struct{}{}
			}
			aTop, aBot, ok := pane.AxisRect(axisID)
			if !ok {
				continue
			}
			scale, ok := req.Scales[scene.AxisKey{Pane: pane.ID, Axis: axisID}]
			if !ok {
				continue
			}
			// OHLC values only belong to the primary price axis. Volume
			// markers use the volume pillar and zero baseline. Other axes
			// have no marker-specific numeric value, so pack inward from
			// their corresponding edges instead of projecting OHLC.
			anchored := axisID == scene.DefaultAxis && (pane.ID == scene.PricePane || pane.ID == scene.VolumePane)
			direction := 1.0
			if m.Above == anchored {
				direction = -1
			}
			anchor := aTop
			if !m.Above {
				anchor = aBot
			}
			if anchored {
				b := store.Bar(idx)
				value := b.Low
				if pane.ID == scene.VolumePane {
					value = 0
					if m.Above {
						value = b.Volume
					}
				} else if m.Above {
					value = b.High
				}
				anchor = scale.Y(value, aTop, aBot) + direction*10
			}
			// Reserve the total vertical extent of the glyph and its
			// optional label. Omit overflowing labels before dropping
			// glyphs; do not clamp multiple stacked centers together.
			glyphHalf := 4.0
			showText := m.Text != "" && !lodActive
			textOnly := m.Glyph == gfx.MarkerText && !lodActive
			if textOnly && !showText {
				continue
			}
			if textOnly {
				glyphHalf = 0
			}
			key := markerStackKey{axis: axisID, index: idx}
			stack := pl.markerStack[key]
			side := 0
			if m.Above {
				side = 1
			}
			own, other := stack[side], stack[1-side]
			stacked := own.start != own.edge
			edge := own.edge
			if stacked {
				// Reuse the direction chosen for the first visible marker,
				// including groups mixing plain glyphs and text-only markers.
				direction = 1
				if own.edge < own.start {
					direction = -1
				}
			} else if anchored {
				minHalf := glyphHalf
				if textOnly {
					minHalf = 6
				}
				// If the displaced anchor cannot fit even the bare glyph
				// on its intended side, pack inward from that boundary.
				// Use projected space, not the sign of the domain value.
				if direction < 0 && anchor-minHalf < aTop {
					direction, anchored = 1, false
				} else if direction > 0 && anchor+minHalf > aBot {
					direction, anchored = -1, false
				}
			}
			otherTop, otherBottom := min(other.start, other.edge), max(other.start, other.edge)
			var y, low, high float64
			for {
				low, high = glyphHalf, glyphHalf
				if showText {
					switch {
					case textOnly:
						low, high = 6, 6
					case m.Above:
						low = 15
					default:
						high = 15
					}
				}
				y = anchor
				switch {
				case stacked:
					if direction > 0 {
						y = edge + low + 2
					} else {
						y = edge - high - 2
					}
				case !anchored:
					if direction > 0 {
						y = aTop + low
					} else {
						y = aBot - high
					}
				case aBot-aTop >= low+high:
					y = min(max(y, aTop+low), aBot-high)
				}
				// Opposite sides can now share a boundary. Keep the
				// already accepted interval, and try the next free
				// position in this group's direction; otherwise omit.
				if otherTop != otherBottom && y-low < otherBottom && y+high > otherTop {
					if direction > 0 {
						y = otherBottom + low + 2
					} else {
						y = otherTop - high - 2
					}
				}
				if y-low >= aTop && y+high <= aBot {
					break
				}
				if !showText || textOnly {
					break
				}
				showText = false
			}
			if y-low < aTop || y+high > aBot {
				continue
			}
			if direction > 0 {
				if !stacked {
					own.start = y - low
				}
				own.edge = y + high
			} else {
				if !stacked {
					own.start = y + high
				}
				own.edge = y - low
			}

			stack[side] = own
			pl.markerStack[key] = stack

			if lodActive {
				if len(pl.markerRects[col]) == 0 {
					pl.markerColors = append(pl.markerColors, col)
				}
				pl.markerRects[col] = append(pl.markerRects[col], gfx.Rect{X: x - 2.5, Y: y - 2.5, W: 5, H: 5})
				continue
			}

			switch m.Glyph {
			case gfx.MarkerSquare:
				if len(pl.markerRects[col]) == 0 {
					pl.markerColors = append(pl.markerColors, col)
				}
				pl.markerRects[col] = append(pl.markerRects[col], gfx.Rect{X: x - 2.5, Y: y - 2.5, W: 5, H: 5})
			case gfx.MarkerCircle:
				p.RoundRectPanel(gfx.Rect{X: x - 3, Y: y - 3, W: 6, H: 6}, 3, col, 0, 0)
			case gfx.MarkerArrowUp:
				pl.poly = append(pl.poly[:0], gfx.Point{X: x, Y: y - 4}, gfx.Point{X: x - 4, Y: y + 3}, gfx.Point{X: x + 4, Y: y + 3})
				p.FillPolygon(col, pl.poly)
			case gfx.MarkerArrowDown:
				pl.poly = append(pl.poly[:0], gfx.Point{X: x, Y: y + 4}, gfx.Point{X: x - 4, Y: y - 3}, gfx.Point{X: x + 4, Y: y - 3})
				p.FillPolygon(col, pl.poly)
			case gfx.MarkerText:
			}
			if showText {
				ty := y - 9
				if !m.Above {
					ty = y + 9
				}
				if textOnly {
					ty = y
				}
				p.DrawText(m.Text, gfx.Point{X: x, Y: ty}, FontSmall, col, gfx.AlignCenter, gfx.BaselineMiddle)
			}
		}
		slices.Sort(pl.markerColors)
		for _, col := range pl.markerColors {
			if rects := pl.markerRects[col]; len(rects) > 0 {
				p.FillRects(col, rects)
			}
		}
		p.Restore()
	}
}

func (pl *Pipeline) passDrawings(p gfx.Painter, req *FrameRequest) {
	ctx := OverlayPaintContext{
		Layout:    req.Layout,
		Scales:    req.Scales,
		Primary:   req.Primary,
		Theme:     req.Theme,
		Pixel:     req.Pixel,
		Measurer:  req.Measurer,
		Precision: req.Precision,
		OffsetX:   req.Tail.OffsetX,
		ForExport: req.ForExport,
	}
	req.OverlayDrawer.PaintOverlays(p, ctx)
}
