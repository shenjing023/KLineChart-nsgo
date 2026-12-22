package klinechart

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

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

const (
	HorizontalLine       DrawingKind = "horizontal-line"
	TrendLine            DrawingKind = "trend-line"
	VerticalLine         DrawingKind = "vertical-line"
	Rectangle            DrawingKind = "rectangle"
	FibonacciRetracement DrawingKind = "fibonacci-retracement"
	StraightLine         DrawingKind = "straight-line"
	RayLine              DrawingKind = "ray-line"
)

// Drawing describes one annotation. A horizontal line has a Start only;
// a trend line needs Start and End in the same pane.
type Drawing struct {
	ID    string      `json:"id"`
	Kind  DrawingKind `json:"kind"`
	Start DataPoint   `json:"start"`
	End   *DataPoint  `json:"end,omitempty"`
}

// DrawingDocument is a JSON-compatible, versioned document for one series.
// Save it through the host; the chart never writes to disk itself.
type DrawingDocument struct {
	Version  int       `json:"version"`
	Series   Series    `json:"series"`
	Drawings []Drawing `json:"drawings"`
}

func (k DrawingKind) twoPoints() bool {
	switch k {
	case TrendLine, Rectangle, FibonacciRetracement, StraightLine, RayLine:
		return true
	}
	return false
}
func (k DrawingKind) valid() bool { return k == VerticalLine || k == HorizontalLine || k.twoPoints() }

type drawingState struct {
	revision *core.Signal[uint64]
	seq      uint64
	items    []Drawing
	selected string
	tool     DrawingKind
	start    *DataPoint
	draft    *DataPoint
	drag     *drawingDrag
}

type drawingDrag struct {
	orig   Drawing
	start  PlotPoint
	handle int
	active bool
}

func (s *drawingState) touch() { s.revision.Update(func(i uint64) uint64 { return i + 1 }) }

func (s *drawingState) cancel() {
	s.tool, s.start, s.draft, s.drag = "", nil, nil, nil
	s.selected = ""
	s.touch()
}
func (s *drawingState) replace(items []Drawing) {
	s.items = items
	s.cancel()
}

func cloneDrawing(d Drawing) Drawing {
	if d.End != nil {
		e := *d.End
		d.End = &e
	}
	return d
}

func (c *Chart) overlayUsesPane(id PaneID) bool {
	if c.drawing.start != nil && c.drawing.start.Pane == id {
		return true
	}
	return slices.ContainsFunc(c.drawing.items, func(d Drawing) bool { return d.Start.Pane == id })
}

func (c *Chart) validatesDrawing(d Drawing) bool {
	validPoint := func(p DataPoint) bool {
		return c.hasPane(p.Pane) && chartcore.Finite(p.Value) && math.Abs(p.Value) <= 1e200
	}
	if !validID(d.ID) || !validPoint(d.Start) {
		return false
	}
	switch d.Kind {
	case HorizontalLine, VerticalLine:
		return d.End == nil
	case TrendLine, Rectangle, FibonacciRetracement, StraightLine, RayLine:
		return d.End != nil && validPoint(*d.End) && d.Start.Pane == d.End.Pane && d.Start != *d.End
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
	c.drawing.items = append(c.drawing.items, cloneDrawing(d))
	c.drawing.touch()
	return nil
}

// RemoveDrawing deletes an annotation by ID.
func (c *Chart) RemoveDrawing(id string) bool {
	i := c.drawingIndex(id)
	if i < 0 {
		return false
	}
	c.drawing.items = slices.Delete(c.drawing.items, i, i+1)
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
		result = append(result, cloneDrawing(d))
	}
	c.drawing.replace(result)
	return nil
}

// BeginDrawing arms a tool. Click one bar in a pane for a horizontal line,
// or click two distinct points in the same pane for a trend line.
func (c *Chart) BeginDrawing(kind DrawingKind) error {
	if !kind.valid() {
		return ErrDrawing
	}
	c.CancelBoxZoom()
	c.drawing.cancel()
	c.drawing.tool = kind
	return nil
}

// CancelDrawing cancels the active tool and clears selection. If a drawing is
// being dragged, it restores the drawing to where the drag began.
func (c *Chart) CancelDrawing() bool {
	s := &c.drawing
	if s.tool == "" && s.selected == "" && s.drag == nil {
		return false
	}
	if s.drag != nil && s.drag.active {
		if i := c.drawingIndex(s.drag.orig.ID); i >= 0 {
			s.items[i] = s.drag.orig
		}
	}
	s.cancel()
	return true
}

// SelectedDrawing returns the currently selected drawing's ID, or "".
func (c *Chart) SelectedDrawing() string { c.drawing.revision.Get(); return c.drawing.selected }

// DeleteSelectedDrawing deletes the selected drawing, if any.
func (c *Chart) DeleteSelectedDrawing() bool { return c.RemoveDrawing(c.drawing.selected) }

func plotPoint(p core.Point) PlotPoint { return PlotPoint{float64(p.X), float64(p.Y)} }

type coordinateFrame struct {
	geometry chartcore.Geometry
	price    chartcore.PriceScale
	volume   float64
	scales   map[PaneID]chartcore.PriceScale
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
	if c.drawing.start == nil {
		return
	}
	s := &c.drawing
	next, ok := c.ScreenToData(p)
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
	if s.tool != "" {
		anchor, ok := c.ScreenToData(p)
		if !ok || (s.start != nil && s.start.Pane != anchor.Pane) {
			return
		}
		if s.tool.twoPoints() && s.start == nil {
			s.start = &anchor
			s.touch()
			return
		}
		if s.start != nil && *s.start == anchor {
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
		if s.tool.twoPoints() {
			d.Start = *s.start
			d.End = &anchor
		}
		if c.AddDrawing(d) != nil {
			return
		}
		s.tool, s.start, s.draft = "", nil, nil
		s.selected = id
		s.touch()
		return
	}
	i, _ := c.hitDrawing(p)
	id := ""
	if i >= 0 {
		id = s.items[i].ID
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
	if i >= 0 {
		s.drag = &drawingDrag{orig: cloneDrawing(s.items[i]), start: p, handle: h}
	}
}

func (c *Chart) dragDrawing(e core.PanEvent) bool {
	s := &c.drawing
	if s.tool != "" {
		// The view suppresses a press after pan activation. Drop only the
		// pointer preview; the tool and its first data anchor survive.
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
		if d.active {
			if i := c.drawingIndex(d.orig.ID); i >= 0 {
				s.items[i] = d.orig
			}
			s.touch()
		}
		s.drag = nil
		return true
	case core.GestureEnded:
		defer func() { s.drag = nil }()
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
	if d.orig.Kind == HorizontalLine {
		y := min(axis.Bottom, max(axis.Top, p.Y))
		result.Start.Value = scale.ValueAt(y, axis.Top, axis.Bottom)
	} else if d.orig.Kind == VerticalLine {
		i, ok := f.geometry.Time.Pick(p.X)
		if ok {
			result.Start.Timestamp = c.data.Bar(i).Timestamp
		}
	} else if d.handle != 0 {
		if a, ok := c.dataAt(f, PlotPoint{p.X, min(axis.Bottom-1e-6, max(axis.Top, p.Y))}); ok && a.Pane == d.orig.Start.Pane {
			if d.handle == 1 {
				result.Start = a
			} else {
				result.End = &a
			}
		}
	} else {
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
	if i := c.drawingIndex(d.orig.ID); i >= 0 && c.validatesDrawing(result) {
		s.items[i] = result
		s.touch()
	}
	return true
}
