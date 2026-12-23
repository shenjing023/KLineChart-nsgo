package klinechart

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// ErrDrawing reports an invalid, duplicate, or unknown drawing.
var ErrDrawing = errors.New("invalid, duplicate, or unknown drawing")

// PlotPoint is a screen position in logical points relative to the chart.
type PlotPoint struct{ X, Y float64 }

// DataPoint is a persistent chart anchor. Timestamp is an exact bar opening
// in Unix milliseconds, not a nearest-date search or a serialized screen X.
type DataPoint struct {
	Pane      PaneID  `json:"pane"`
	Timestamp int64   `json:"timestamp"`
	Value     float64 `json:"value"`
}

// DrawingKind is the geometry of a chart drawing.
type DrawingKind string

// Drawing kinds supported by the drawing tools and JSON v1 documents.
const (
	HorizontalLine       DrawingKind = "horizontal-line"
	TrendLine            DrawingKind = "trend-line"
	VerticalLine         DrawingKind = "vertical-line"
	Rectangle            DrawingKind = "rectangle"
	FibonacciRetracement DrawingKind = "fibonacci-retracement"
	StraightLine         DrawingKind = "straight-line"
	RayLine              DrawingKind = "ray-line"
	HorizontalRay        DrawingKind = "horizontal-ray"
	ParallelChannel      DrawingKind = "parallel-channel"
	TextAnnotation       DrawingKind = "text"
)

// DrawingStyle customizes the visual appearance and interactivity of a single drawing.
// Zero values fall back to theme defaults so v1 JSON documents remain backward compatible.
type DrawingStyle struct {
	Color     core.Color `json:"color,omitempty"`     // 0 falls back to theme default line color
	FillColor core.Color `json:"fillColor,omitempty"` // 0 reuses line color
	FillAlpha float64    `json:"fillAlpha,omitempty"` // 0 uses default fill alpha; range [0, 1]
	LineWidth float64    `json:"lineWidth,omitempty"` // 0 defaults to 1.5; range [0, 12]
	Dashed    bool       `json:"dashed,omitempty"`
	Locked    bool       `json:"locked,omitempty"`
	Hidden    bool       `json:"hidden,omitempty"`
}

// Drawing describes one annotation. A single-point tool has Start only;
// a two-point tool needs Start and End in the same pane; a parallel channel
// needs Start, End, and Third in the same pane.
type Drawing struct {
	ID    string        `json:"id"`
	Kind  DrawingKind   `json:"kind"`
	Start DataPoint     `json:"start"`
	End   *DataPoint    `json:"end,omitempty"`
	Third *DataPoint    `json:"third,omitempty"` // ParallelChannel only
	Text  string        `json:"text,omitempty"`  // TextAnnotation only (<= 120 runes)
	Style *DrawingStyle `json:"style,omitempty"`
}

// DrawingDocument is a JSON-compatible, versioned document for one series.
// Save it through the host; the chart never writes to disk itself.
type DrawingDocument struct {
	Version  int       `json:"version"`
	Series   Series    `json:"series"`
	Drawings []Drawing `json:"drawings"`
}

func (k DrawingKind) onePoint() bool {
	switch k {
	case HorizontalLine, VerticalLine, HorizontalRay, TextAnnotation:
		return true
	default:
		return false
	}
}

func (k DrawingKind) twoPoints() bool {
	switch k {
	case TrendLine, Rectangle, FibonacciRetracement, StraightLine, RayLine:
		return true
	default:
		return false
	}
}

func (k DrawingKind) threePoints() bool {
	return k == ParallelChannel
}

func (k DrawingKind) valid() bool { return k.onePoint() || k.twoPoints() || k.threePoints() }

func (d Drawing) isLocked() bool { return d.Style != nil && d.Style.Locked }
func (d Drawing) isHidden() bool { return d.Style != nil && d.Style.Hidden }

func validDrawingText(text string) bool {
	return utf8.RuneCountInString(text) <= 120 && !hasControlRune(text)
}

func validDrawingStyle(s *DrawingStyle) bool {
	if s == nil {
		return true
	}
	if !chartcore.Finite(s.LineWidth) || s.LineWidth < 0 || s.LineWidth > 12 {
		return false
	}
	if !chartcore.Finite(s.FillAlpha) || s.FillAlpha < 0 || s.FillAlpha > 1 {
		return false
	}
	return true
}

func normalizeDrawingStyle(s *DrawingStyle) *DrawingStyle {
	if s == nil || *s == (DrawingStyle{}) {
		return nil
	}
	cp := *s
	return &cp
}

func drawingStyleEqual(a, b *DrawingStyle) bool {
	na, nb := normalizeDrawingStyle(a), normalizeDrawingStyle(b)
	if na == nil && nb == nil {
		return true
	}
	if na == nil || nb == nil {
		return false
	}
	return *na == *nb
}

type textBoxRect struct {
	w, h float64
}

type drawingState struct {
	revision    *core.Signal[uint64]
	seq         uint64
	items       []Drawing
	selected    string
	tool        DrawingKind
	start       *DataPoint
	second      *DataPoint
	draft       *DataPoint
	pendingText string
	drag        *drawingDrag
	textBoxes   map[string]textBoxRect
	undoStack   []drawingSnapshot
	redoStack   []drawingSnapshot
}

type drawingDrag struct {
	orig         Drawing
	prevSelected string
	start        PlotPoint
	handle       int
	active       bool
}

func (s *drawingState) touch() { s.revision.Update(func(i uint64) uint64 { return i + 1 }) }

func (s *drawingState) cancel() {
	s.tool, s.start, s.second, s.draft, s.drag, s.pendingText = "", nil, nil, nil, nil, ""
	s.selected = ""
	s.touch()
}

func (s *drawingState) replace(items []Drawing) {
	s.items = items
	s.textBoxes = nil
	s.cancel()
}

func cloneDrawing(d Drawing) Drawing {
	if d.End != nil {
		e := *d.End
		d.End = &e
	}
	if d.Third != nil {
		t := *d.Third
		d.Third = &t
	}
	if d.Style != nil {
		st := *d.Style
		d.Style = &st
	}
	return d
}

func (c *Chart) overlayUsesPane(id PaneID) bool {
	if c.drawing.start != nil && c.drawing.start.Pane == id {
		return true
	}
	if c.drawing.second != nil && c.drawing.second.Pane == id {
		return true
	}
	return slices.ContainsFunc(c.drawing.items, func(d Drawing) bool { return d.Start.Pane == id })
}

func (c *Chart) validatesDrawing(d Drawing) bool {
	validPoint := func(p DataPoint) bool {
		return c.hasPane(p.Pane) && chartcore.Finite(p.Value) && math.Abs(p.Value) <= 1e200
	}
	if !validID(d.ID) || !validPoint(d.Start) || !validDrawingStyle(d.Style) {
		return false
	}
	if d.Kind == TextAnnotation {
		if !validDrawingText(d.Text) {
			return false
		}
	} else if d.Text != "" {
		return false
	}
	switch d.Kind {
	case HorizontalLine, VerticalLine, HorizontalRay, TextAnnotation:
		return d.End == nil && d.Third == nil
	case TrendLine, Rectangle, FibonacciRetracement, StraightLine, RayLine:
		return d.End != nil && d.Third == nil && validPoint(*d.End) && d.Start.Pane == d.End.Pane && d.Start != *d.End
	case ParallelChannel:
		return d.End != nil && d.Third != nil &&
			validPoint(*d.End) && validPoint(*d.Third) &&
			d.Start.Pane == d.End.Pane && d.Start.Pane == d.Third.Pane &&
			d.Start != *d.End
	}
	return false
}

func (c *Chart) drawingIndex(id string) int {
	return slices.IndexFunc(c.drawing.items, func(d Drawing) bool { return d.ID == id })
}

// AddDrawing adds data-coordinate geometry. Missing timestamps are allowed;
// time-based drawings need loaded anchor bars; a horizontal line needs
// only its pane and value when the chart has data.
func (c *Chart) AddDrawing(d Drawing) error {
	if !c.validatesDrawing(d) || c.drawingIndex(d.ID) >= 0 || len(c.drawing.items) >= 512 {
		return ErrDrawing
	}
	c.recordDrawingHistory()
	cloned := cloneDrawing(d)
	cloned.Style = normalizeDrawingStyle(cloned.Style)
	c.drawing.items = append(c.drawing.items, cloned)
	c.drawing.touch()
	return nil
}

// RemoveDrawing deletes an annotation by ID. Locked drawings cannot be removed
// until unlocked.
func (c *Chart) RemoveDrawing(id string) bool {
	i := c.drawingIndex(id)
	if i < 0 || c.drawing.items[i].isLocked() {
		return false
	}
	c.recordDrawingHistory()
	c.drawing.items = slices.Delete(c.drawing.items, i, i+1)
	if c.drawing.textBoxes != nil {
		delete(c.drawing.textBoxes, id)
	}
	if c.drawing.selected == id {
		c.drawing.selected = ""
	}
	if c.drawing.drag != nil && c.drawing.drag.orig.ID == id {
		c.drawing.drag = nil
	}
	c.drawing.touch()
	return true
}

// SnapshotDrawings returns a caller-owned copy suitable for JSON encoding.
func (c *Chart) SnapshotDrawings() DrawingDocument {
	c.drawing.revision.Get()
	doc := DrawingDocument{Version: 1, Series: c.series, Drawings: make([]Drawing, 0, len(c.drawing.items))}
	for _, d := range c.drawing.items {
		doc.Drawings = append(doc.Drawings, cloneDrawing(d))
	}
	return doc
}

// RestoreDrawings validates and atomically replaces the drawing list.
// A named series must match exactly; time-based anchors remain dormant
// until their timestamps are loaded.
func (c *Chart) RestoreDrawings(doc DrawingDocument) error {
	if doc.Version != 1 || doc.Series != c.series || len(doc.Drawings) > 512 {
		return ErrDrawing
	}
	result := make([]Drawing, 0, len(doc.Drawings))
	seen := make(map[string]struct{}, len(doc.Drawings))
	for _, d := range doc.Drawings {
		if _, duplicate := seen[d.ID]; duplicate || !c.validatesDrawing(d) {
			return ErrDrawing
		}
		seen[d.ID] = struct{}{}
		cloned := cloneDrawing(d)
		cloned.Style = normalizeDrawingStyle(cloned.Style)
		result = append(result, cloned)
	}
	if !drawingsEqual(c.drawing.items, result) {
		c.recordDrawingHistory()
	}
	c.drawing.replace(result)
	return nil
}

// BeginDrawing arms a tool. Click one bar in a pane for single-point tools,
// two distinct points for two-point tools, or three points for ParallelChannel.
// BeginDrawing(TextAnnotation) is equivalent to BeginTextDrawing("").
func (c *Chart) BeginDrawing(kind DrawingKind) error {
	if !kind.valid() {
		return ErrDrawing
	}
	c.beginTool(toolDrawing, kind, "")
	return nil
}

// BeginTextDrawing arms the TextAnnotation tool with the given label text.
// An empty text displays the anchor price automatically.
func (c *Chart) BeginTextDrawing(text string) error {
	if !validDrawingText(text) {
		return ErrDrawing
	}
	c.beginTool(toolDrawing, TextAnnotation, text)
	return nil
}

// UpdateDrawingStyle replaces the optional style of an existing drawing.
// Passing nil or a zero DrawingStyle resets the drawing to theme defaults.
func (c *Chart) UpdateDrawingStyle(id string, style *DrawingStyle) error {
	i := c.drawingIndex(id)
	if i < 0 || !validDrawingStyle(style) {
		return ErrDrawing
	}
	next := normalizeDrawingStyle(style)
	if drawingStyleEqual(c.drawing.items[i].Style, next) {
		return nil
	}
	c.recordDrawingHistory()
	c.drawing.items[i].Style = next
	if c.drawing.items[i].isHidden() {
		if c.drawing.selected == id {
			c.drawing.selected = ""
		}
		if c.drawing.drag != nil && c.drawing.drag.orig.ID == id {
			c.drawing.drag = nil
		}
	}
	c.drawing.touch()
	return nil
}

// UpdateDrawingText updates the text label of an existing TextAnnotation.
func (c *Chart) UpdateDrawingText(id string, text string) error {
	i := c.drawingIndex(id)
	if i < 0 || c.drawing.items[i].Kind != TextAnnotation || !validDrawingText(text) {
		return ErrDrawing
	}
	if c.drawing.items[i].Text == text {
		return nil
	}
	c.recordDrawingHistory()
	c.drawing.items[i].Text = text
	if c.drawing.textBoxes != nil {
		delete(c.drawing.textBoxes, id)
	}
	c.drawing.touch()
	return nil
}

// SetDrawingLocked locks or unlocks an existing drawing. Locked drawings can
// still be selected, unlocked, or toggled hidden, but cannot be dragged or deleted.
func (c *Chart) SetDrawingLocked(id string, locked bool) bool {
	i := c.drawingIndex(id)
	if i < 0 {
		return false
	}
	if c.drawing.items[i].isLocked() == locked {
		return true
	}
	c.recordDrawingHistory()
	var next DrawingStyle
	if c.drawing.items[i].Style != nil {
		next = *c.drawing.items[i].Style
	}
	next.Locked = locked
	c.drawing.items[i].Style = normalizeDrawingStyle(&next)
	if locked && c.drawing.drag != nil && c.drawing.drag.orig.ID == id {
		c.drawing.drag = nil
	}
	c.drawing.touch()
	return true
}

// SetDrawingHidden hides or shows an existing drawing. Hiding a selected
// drawing clears the selection automatically.
func (c *Chart) SetDrawingHidden(id string, hidden bool) bool {
	i := c.drawingIndex(id)
	if i < 0 {
		return false
	}
	if c.drawing.items[i].isHidden() == hidden {
		return true
	}
	c.recordDrawingHistory()
	var next DrawingStyle
	if c.drawing.items[i].Style != nil {
		next = *c.drawing.items[i].Style
	}
	next.Hidden = hidden
	c.drawing.items[i].Style = normalizeDrawingStyle(&next)
	if hidden {
		if c.drawing.selected == id {
			c.drawing.selected = ""
		}
		if c.drawing.drag != nil && c.drawing.drag.orig.ID == id {
			c.drawing.drag = nil
		}
	}
	c.drawing.touch()
	return true
}

// CancelDrawing cancels the active tool and clears selection. If a drawing is
// being dragged, it restores the drawing to where the drag began.
func (c *Chart) CancelDrawing() bool {
	changed := c.cancelDrawingEdit()
	if c.drawing.selected != "" {
		c.drawing.selected = ""
		changed = true
	}
	if changed {
		c.drawing.touch()
	}
	return changed
}

// SelectedDrawing returns the currently selected drawing's ID, or "".
func (c *Chart) SelectedDrawing() string { c.drawing.revision.Get(); return c.drawing.selected }

// ActiveDrawingTool returns the currently armed drawing tool, or "" when idle.
func (c *Chart) ActiveDrawingTool() DrawingKind {
	c.drawing.revision.Get()
	return c.drawing.tool
}

// DeleteSelectedDrawing deletes the selected drawing, if any.
func (c *Chart) DeleteSelectedDrawing() bool { return c.RemoveDrawing(c.drawing.selected) }

func plotPoint(p core.Point) PlotPoint { return PlotPoint{float64(p.X), float64(p.Y)} }

type coordinateFrame struct {
	geometry chartcore.Geometry
	price    chartcore.PriceScale
	volume   float64
	scales   paneScaleSet
}

func (c *Chart) coordinateFrameFor(size core.Size) coordinateFrame {
	g := c.geometry(size)
	if tile := c.slide.Get(); tile != nil {
		return coordinateFrame{g, tile.price, tile.volume, tile.panes}
	}
	p, v, s := c.paneScales(g, g.Time.Visible())
	return coordinateFrame{g, p, v, s}
}

func (f coordinateFrame) axis(id PaneID) (chartcore.PaneBounds, chartcore.PriceScale, bool) {
	p, ok := f.geometry.Bounds(string(id))
	return p, scaleForPane(id, f.price, f.volume, f.scales), ok
}

func (c *Chart) dataAt(f coordinateFrame, p PlotPoint) (DataPoint, bool) {
	i, ok := f.geometry.Time.Pick(p.X)
	pane := PaneID(f.geometry.Pane(p.Y))
	axis, scale, visible := f.axis(pane)
	if !ok || !visible {
		return DataPoint{}, false
	}
	return DataPoint{Pane: pane, Timestamp: c.data.Bar(i).Timestamp, Value: scale.ValueAt(p.Y, axis.Top, axis.Bottom)}, true
}

// ScreenToData returns the real bar and pane at a logical point. Gaps, axes
// and leading whitespace are not data. X is quantized to the bar's timestamp.
func (c *Chart) ScreenToData(p PlotPoint) (DataPoint, bool) {
	c.revision.Get()
	c.tailRevision.Get()
	return c.dataAt(c.coordinateFrameFor(c.bounds), p)
}

func (c *Chart) screenAt(f coordinateFrame, p DataPoint) (PlotPoint, bool) {
	i, ok := c.data.Index(p.Timestamp)
	axis, scale, visible := f.axis(p.Pane)
	if !ok || !visible || !chartcore.Finite(p.Value) {
		return PlotPoint{}, false
	}
	y := scale.Y(p.Value, axis.Top, axis.Bottom)
	return PlotPoint{f.geometry.Time.Center(i), y}, chartcore.Finite(y)
}

// DataToScreen resolves an exact loaded timestamp and its pane. It may return
// an offscreen position; the flag describes convertibility, not visibility.
func (c *Chart) DataToScreen(p DataPoint) (PlotPoint, bool) {
	c.revision.Get()
	c.tailRevision.Get()
	return c.screenAt(c.coordinateFrameFor(c.bounds), p)
}

func (c *Chart) previewOverlay(p PlotPoint) {
	if c.previewMeasure(p) {
		return
	}
	if c.activeTool() != toolDrawing {
		return
	}
	s := &c.drawing
	f := c.coordinateFrameFor(c.bounds)
	next, snapped, ok := c.snapDataAt(f, p)
	if ok && snapped && (s.start == nil || next.Pane == s.start.Pane) {
		c.setMagnetSnap(&next)
	} else {
		c.clearMagnetSnap()
	}
	if s.start == nil {
		return
	}
	if !ok || next.Pane != s.start.Pane {
		if s.draft != nil {
			s.draft = nil
			s.touch()
		}
		return
	}
	if s.draft == nil || *s.draft != next {
		s.draft = &next
		s.touch()
	}
}

func (c *Chart) pressOverlay(p PlotPoint) {
	s := &c.drawing
	s.drag = nil
	if c.activeTool() == toolDrawing {
		anchor, _, ok := c.snapDataAt(c.coordinateFrameFor(c.bounds), p)
		if !ok || (s.start != nil && s.start.Pane != anchor.Pane) {
			return
		}
		if s.tool.twoPoints() && s.start == nil {
			s.start = &anchor
			s.touch()
			return
		}
		if s.tool.threePoints() {
			if s.start == nil {
				s.start = &anchor
				s.touch()
				return
			}
			if s.second == nil {
				if *s.start == anchor {
					return
				}
				s.second = &anchor
				s.draft = nil
				s.touch()
				return
			}
		} else if s.start != nil && *s.start == anchor {
			return
		}
		var id string
		for {
			s.seq++
			id = fmt.Sprintf("drawing-%d", s.seq)
			if c.drawingIndex(id) < 0 {
				break
			}
		}
		d := Drawing{ID: id, Kind: s.tool, Start: anchor}
		switch {
		case s.tool.twoPoints():
			d.Start = *s.start
			d.End = &anchor
		case s.tool.threePoints():
			end := *s.second
			d.Start = *s.start
			d.End = &end
			d.Third = &anchor
		case s.tool == TextAnnotation:
			d.Text = s.pendingText
		}
		if c.AddDrawing(d) != nil {
			return
		}
		c.magnetSnap = nil
		s.tool, s.start, s.second, s.draft, s.pendingText = "", nil, nil, nil, ""
		s.selected = id
		s.touch()
		return
	}
	i, _ := c.hitDrawing(p)
	id := ""
	if i >= 0 {
		id = s.items[i].ID
	} else if c.measure.start != nil {
		c.CancelMeasure()
	}
	if id != s.selected {
		s.selected = id
		s.touch()
	}
}

func (c *Chart) prepareDrawingDrag(p PlotPoint) {
	s := &c.drawing
	s.drag = nil
	if s.tool != "" {
		return
	}
	i, h := c.hitDrawing(p)
	if i >= 0 && !s.items[i].isLocked() {
		s.drag = &drawingDrag{orig: cloneDrawing(s.items[i]), prevSelected: s.selected, start: p, handle: h}
	}
}

func (c *Chart) dragDrawing(e core.PanEvent) bool {
	s := &c.drawing
	if s.tool != "" {
		// The view suppresses a press after pan activation. Drop only the
		// pointer preview; the tool and its confirmed data anchors survive.
		if e.Phase == core.GestureBegan && s.draft != nil {
			s.draft = nil
			s.touch()
		}
		return false
	}
	p := plotPoint(e.Position)
	if e.Phase == core.GestureBegan && s.drag == nil {
		c.prepareDrawingDrag(PlotPoint{p.X - float64(e.Translation.X), p.Y - float64(e.Translation.Y)})
	}
	d := s.drag
	if d == nil {
		return false
	}
	switch e.Phase {
	case core.GestureBegan:
		d.active = true
		s.selected = d.orig.ID
		s.touch()
	case core.GestureCancelled:
		c.magnetSnap = nil
		if d.active {
			if i := c.drawingIndex(d.orig.ID); i >= 0 {
				s.items[i] = d.orig
			}
			s.touch()
		}
		s.drag = nil
		return true
	case core.GestureEnded:
		defer func() {
			s.drag = nil
			c.clearMagnetSnap()
		}()
	default:
		// GestureChanged moves the drawing below.
	}
	if !d.active {
		return false
	}
	f := c.coordinateFrameFor(c.bounds)
	axis, scale, ok := f.axis(d.orig.Start.Pane)
	if !ok {
		return true
	}
	result := cloneDrawing(d.orig)
	switch {
	case d.orig.Kind == HorizontalLine:
		val, snap := c.snapHorizontalValue(f, p, axis, scale, d.orig.Start.Pane)
		result.Start.Value = val
		if e.Phase != core.GestureEnded {
			c.setMagnetSnap(snap)
		}
	case d.orig.Kind == VerticalLine:
		c.clearMagnetSnap()
		if i, ok := f.geometry.Time.Pick(p.X); ok {
			result.Start.Timestamp = c.data.Bar(i).Timestamp
		}
	case d.orig.Kind == HorizontalRay && d.handle == 0:
		c.clearMagnetSnap()
		shiftY := p.Y - d.start.Y
		result.Start.Value = scale.ValueAt(scale.Y(d.orig.Start.Value, axis.Top, axis.Bottom)+shiftY, axis.Top, axis.Bottom)
	case d.orig.Kind == TextAnnotation:
		c.clearMagnetSnap()
		first, ok := c.data.Index(d.orig.Start.Timestamp)
		if !ok {
			return true
		}
		dx := int(math.Round((p.X - d.start.X) / f.geometry.Time.Space()))
		dx = max(-first, min(c.data.Len()-1-first, dx))
		shiftY := p.Y - d.start.Y
		result.Start.Timestamp = c.data.Bar(first + dx).Timestamp
		result.Start.Value = scale.ValueAt(scale.Y(d.orig.Start.Value, axis.Top, axis.Bottom)+shiftY, axis.Top, axis.Bottom)
	case d.handle != 0:
		clamped := PlotPoint{p.X, min(axis.Bottom-1e-6, max(axis.Top, p.Y))}
		if a, snapped, ok := c.snapDataAt(f, clamped); ok && a.Pane == d.orig.Start.Pane {
			switch d.handle {
			case 1:
				result.Start = a
			case 2:
				result.End = &a
			case 3:
				result.Third = &a
			}
			if e.Phase != core.GestureEnded {
				if snapped {
					c.setMagnetSnap(&a)
				} else {
					c.clearMagnetSnap()
				}
			}
		}
	case d.orig.Kind == ParallelChannel:
		c.clearMagnetSnap()
		first, ok1 := c.data.Index(d.orig.Start.Timestamp)
		second, ok2 := c.data.Index(d.orig.End.Timestamp)
		third, ok3 := c.data.Index(d.orig.Third.Timestamp)
		if !ok1 || !ok2 || !ok3 {
			return true
		}
		minIdx := min(first, min(second, third))
		maxIdx := max(first, max(second, third))
		dx := int(math.Round((p.X - d.start.X) / f.geometry.Time.Space()))
		dx = max(-minIdx, min(c.data.Len()-1-maxIdx, dx))
		shiftY := p.Y - d.start.Y
		result.Start.Timestamp = c.data.Bar(first + dx).Timestamp
		result.End.Timestamp = c.data.Bar(second + dx).Timestamp
		result.Third.Timestamp = c.data.Bar(third + dx).Timestamp
		result.Start.Value = scale.ValueAt(scale.Y(d.orig.Start.Value, axis.Top, axis.Bottom)+shiftY, axis.Top, axis.Bottom)
		result.End.Value = scale.ValueAt(scale.Y(d.orig.End.Value, axis.Top, axis.Bottom)+shiftY, axis.Top, axis.Bottom)
		result.Third.Value = scale.ValueAt(scale.Y(d.orig.Third.Value, axis.Top, axis.Bottom)+shiftY, axis.Top, axis.Bottom)
	default:
		c.clearMagnetSnap()
		first, ok := c.data.Index(d.orig.Start.Timestamp)
		second, ok2 := c.data.Index(d.orig.End.Timestamp)
		if !ok || !ok2 {
			return true
		}
		dx := int(math.Round((p.X - d.start.X) / f.geometry.Time.Space()))
		dx = max(-min(first, second), min(c.data.Len()-1-max(first, second), dx))
		shiftY := p.Y - d.start.Y
		result.Start.Timestamp = c.data.Bar(first + dx).Timestamp
		result.End.Timestamp = c.data.Bar(second + dx).Timestamp
		result.Start.Value = scale.ValueAt(scale.Y(d.orig.Start.Value, axis.Top, axis.Bottom)+shiftY, axis.Top, axis.Bottom)
		result.End.Value = scale.ValueAt(scale.Y(d.orig.End.Value, axis.Top, axis.Bottom)+shiftY, axis.Top, axis.Bottom)
	}
	if i := c.drawingIndex(d.orig.ID); i >= 0 {
		if c.validatesDrawing(result) {
			s.items[i] = result
		}
		if e.Phase == core.GestureEnded && !drawingEqual(s.items[i], d.orig) {
			before := cloneDrawings(s.items)
			before[i] = cloneDrawing(d.orig)
			c.pushDrawingHistory(drawingSnapshot{items: before, selected: d.prevSelected})
		}
		s.touch()
	}
	return true
}
