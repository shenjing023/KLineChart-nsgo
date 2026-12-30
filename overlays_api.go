package klinechart

import (
	"encoding/json"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/interact"
)

// Built-in overlay kind identifiers.
const (
	OverlayHorizontalLine       = interact.KindHorizontalLine
	OverlayVerticalLine         = interact.KindVerticalLine
	OverlayTrendLine            = interact.KindTrendLine
	OverlayRayLine              = interact.KindRayLine
	OverlayExtendedLine         = interact.KindExtendedLine
	OverlayHorizontalRay        = interact.KindHorizontalRay
	OverlayRectangle            = interact.KindRectangle
	OverlayParallelChannel      = interact.KindParallelChannel
	OverlayFibonacciRetracement = interact.KindFibonacciRetracement
	OverlayTextAnnotation       = interact.KindTextAnnotation
)

// OverlayDocumentVersion is the current JSON document schema version (Version 2).
const OverlayDocumentVersion = interact.OverlayDocumentVersion

// OverlayStyle customizes visual properties of an Overlay.
type OverlayStyle struct {
	Color     core.Color `json:"color,omitempty"`
	LineWidth float64    `json:"lineWidth,omitempty"`
	Dashed    bool       `json:"dashed,omitempty"`
	FillAlpha float64    `json:"fillAlpha,omitempty"`
	FontSize  float64    `json:"fontSize,omitempty"`
}

// Overlay is a persistent or draft user drawing.
type Overlay struct {
	ID     string          `json:"id"`
	Kind   string          `json:"kind"`
	Pane   PaneID          `json:"pane"`
	Axis   AxisID          `json:"axis,omitempty"`
	Points []Anchor        `json:"points"`
	Text   string          `json:"text,omitempty"`
	Style  *OverlayStyle   `json:"style,omitempty"`
	Props  json.RawMessage `json:"props,omitempty"`
	Locked bool            `json:"locked,omitempty"`
	Hidden bool            `json:"hidden,omitempty"`
}

// OverlayDocument is the Version 2 JSON persistence container for chart overlays.
type OverlayDocument struct {
	Version  int       `json:"version"`
	Symbol   string    `json:"symbol,omitempty"`
	Interval string    `json:"interval,omitempty"`
	Overlays []Overlay `json:"overlays"`
}

// SnapResult reports whether an anchor drag snapped to a bar OHLC level.
type SnapResult struct {
	Snapped bool
	Anchor  Anchor
	Screen  PlotPoint
}

// OverlayPainter exposes vector-friendly batched drawing primitives to external
// OverlaySpec plugins without leaking internal/gfx.
type OverlayPainter interface {
	Save()
	Restore()
	Translate(dx, dy float64)
	ClipRect(r OverlayRect)
	FillRects(color core.Color, rects []OverlayRect)
	StrokeSegments(color core.Color, width float64, dash []float64, segs []OverlaySegment)
	StrokePolyline(color core.Color, width float64, dash []float64, pts []PlotPoint)
	FillPolygon(color core.Color, pts []PlotPoint)
	RoundRectPanel(rect OverlayRect, radius float64, fill core.Color, stroke core.Color, strokeWidth float64)
	DrawText(text string, pos PlotPoint, fontSize float64, color core.Color)
}

// OverlayFrame provides read-only coordinate projection, snapping, and anchor
// shifting to external OverlaySpec plugins without leaking internal packages.
type OverlayFrame struct {
	inner interact.OverlayFrame
}

// PlotBounds returns the active pane's plot rectangle in logical coordinates.
func (f OverlayFrame) PlotBounds() OverlayRect {
	return OverlayRect{
		X: f.inner.Layout.PlotLeft - f.inner.OffsetX,
		Y: f.inner.Axis.Top,
		W: f.inner.Layout.PlotWidth,
		H: f.inner.Axis.Bottom - f.inner.Axis.Top,
	}
}

// Precision returns the active axis price decimal precision.
func (f OverlayFrame) Precision() int { return f.inner.Precision }

// AnchorToScreen projects a hybrid data anchor to logical screen coordinates.
func (f OverlayFrame) AnchorToScreen(a Anchor) (PlotPoint, bool) {
	return f.inner.AnchorToScreen(a)
}

// ScreenToAnchor converts a logical screen coordinate to a hybrid data anchor.
func (f OverlayFrame) ScreenToAnchor(pt PlotPoint) (Anchor, bool) {
	return f.inner.ScreenToAnchor(pt)
}

// DeltaBars returns the difference in ordinal bar slots between two logical
// screen points, including future whitespace. Invalid coordinates return zero.
func (f OverlayFrame) DeltaBars(startPt, curPt PlotPoint) int {
	return f.inner.DeltaBars(startPt, curPt)
}

// ShiftAnchor translates anchor a across real bars and future whitespace.
func (f OverlayFrame) ShiftAnchor(a Anchor, deltaBars int, deltaValue float64) Anchor {
	return f.inner.ShiftAnchor(a, deltaBars, deltaValue)
}

// SnapPoint optionally snaps pt to the nearest OHLC price according to active magnet mode.
func (f OverlayFrame) SnapPoint(pt PlotPoint) SnapResult {
	s := f.inner.SnapPoint(pt)
	return SnapResult{Snapped: s.Snapped, Anchor: s.Anchor, Screen: s.Screen}
}

// MeasureTextWidth returns the advance width of text at fontSize in logical points.
func (f OverlayFrame) MeasureTextWidth(text string, fontSize float64) float64 {
	if f.inner.Measurer == nil {
		return float64(len([]rune(text))) * fontSize * 0.6
	}
	return f.inner.Measurer.MeasureText(text, gfx.FontSpec{Size: fontSize}).Width
}

// OverlaySpec is the public plugin interface for host-defined custom overlays.
type OverlaySpec interface {
	Kind() string
	MinPoints() int
	MaxPoints() int
	UnboundedTime() bool
	Paint(p OverlayPainter, ov Overlay, f OverlayFrame, selected, hovered, draft bool)
	HitTest(ov Overlay, f OverlayFrame, pt PlotPoint) (handle int, hit bool)
	ApplyDrag(ov Overlay, f OverlayFrame, handle int, startOv Overlay, startPt, curPt PlotPoint) (Overlay, SnapResult)
}

type publicPainterAdapter struct {
	p       gfx.Painter
	resolve colorResolver
}

func (a publicPainterAdapter) Save()                    { a.p.Save() }
func (a publicPainterAdapter) Restore()                 { a.p.Restore() }
func (a publicPainterAdapter) Translate(dx, dy float64) { a.p.Translate(dx, dy) }
func (a publicPainterAdapter) ClipRect(r OverlayRect)   { a.p.ClipRect(r) }
func (a publicPainterAdapter) FillRects(c core.Color, rects []OverlayRect) {
	a.p.FillRects(a.resolve(c), rects)
}
func (a publicPainterAdapter) StrokeSegments(c core.Color, width float64, dash []float64, segs []OverlaySegment) {
	a.p.StrokeSegments(a.resolve(c), width, dash, segs)
}
func (a publicPainterAdapter) StrokePolyline(c core.Color, width float64, dash []float64, pts []PlotPoint) {
	a.p.StrokePolyline(a.resolve(c), width, dash, gfx.JoinRound, pts)
}
func (a publicPainterAdapter) FillPolygon(c core.Color, pts []PlotPoint) {
	a.p.FillPolygon(a.resolve(c), pts)
}
func (a publicPainterAdapter) RoundRectPanel(rect OverlayRect, radius float64, fill, stroke core.Color, strokeWidth float64) {
	a.p.RoundRectPanel(rect, radius, a.resolve(fill), a.resolve(stroke), strokeWidth)
}
func (a publicPainterAdapter) DrawText(text string, pos PlotPoint, fontSize float64, c core.Color) {
	if fontSize <= 0 {
		fontSize = 11
	}
	a.p.DrawText(text, pos, gfx.FontSpec{Size: fontSize}, a.resolve(c), gfx.AlignLeft, gfx.BaselineMiddle)
}

type publicOverlaySpecAdapter struct {
	spec    OverlaySpec
	resolve colorResolver
}

func (a publicOverlaySpecAdapter) Kind() string        { return a.spec.Kind() }
func (a publicOverlaySpecAdapter) MinPoints() int      { return a.spec.MinPoints() }
func (a publicOverlaySpecAdapter) MaxPoints() int      { return a.spec.MaxPoints() }
func (a publicOverlaySpecAdapter) UnboundedTime() bool { return a.spec.UnboundedTime() }

func (a publicOverlaySpecAdapter) Paint(p gfx.Painter, ov interact.Overlay, f interact.OverlayFrame, selected, hovered, draft bool) {
	a.spec.Paint(publicPainterAdapter{p: p, resolve: a.resolve}, fromInternalOverlay(ov), OverlayFrame{inner: f}, selected, hovered, draft)
}

func (a publicOverlaySpecAdapter) HitTest(ov interact.Overlay, f interact.OverlayFrame, pt gfx.Point) (int, bool) {
	return a.spec.HitTest(fromInternalOverlay(ov), OverlayFrame{inner: f}, pt)
}

func (a publicOverlaySpecAdapter) ApplyDrag(ov interact.Overlay, f interact.OverlayFrame, handle int, startOv interact.Overlay, startPt, curPt gfx.Point) (interact.Overlay, interact.SnapResult) {
	next, snap := a.spec.ApplyDrag(
		fromInternalOverlay(ov),
		OverlayFrame{inner: f},
		handle,
		fromInternalOverlay(startOv),
		startPt,
		curPt,
	)
	return toInternalOverlay(next, a.resolve), interact.SnapResult{
		Valid:   true,
		Snapped: snap.Snapped,
		Anchor:  snap.Anchor,
		Screen:  snap.Screen,
	}
}

func toInternalOverlay(o Overlay, resolve colorResolver) interact.Overlay {
	var pts []Anchor
	if len(o.Points) > 0 {
		pts = append([]Anchor(nil), o.Points...)
	}
	var st *interact.OverlayStyle
	if o.Style != nil {
		st = &interact.OverlayStyle{
			Color:     resolve(o.Style.Color),
			LineWidth: o.Style.LineWidth,
			Dashed:    o.Style.Dashed,
			FillAlpha: o.Style.FillAlpha,
			FontSize:  o.Style.FontSize,
		}
	}
	var props json.RawMessage
	if len(o.Props) > 0 {
		props = append(json.RawMessage(nil), o.Props...)
	}
	return interact.Overlay{
		ID:     o.ID,
		Kind:   o.Kind,
		Pane:   o.Pane,
		Axis:   o.Axis,
		Points: pts,
		Text:   o.Text,
		Style:  st,
		Props:  props,
		Locked: o.Locked,
		Hidden: o.Hidden,
	}
}

func fromInternalOverlay(o interact.Overlay) Overlay {
	var pts []Anchor
	if len(o.Points) > 0 {
		pts = append([]Anchor(nil), o.Points...)
	}
	var st *OverlayStyle
	if o.Style != nil {
		st = &OverlayStyle{
			Color:     core.Color(o.Style.Color),
			LineWidth: o.Style.LineWidth,
			Dashed:    o.Style.Dashed,
			FillAlpha: o.Style.FillAlpha,
			FontSize:  o.Style.FontSize,
		}
	}
	var props json.RawMessage
	if len(o.Props) > 0 {
		props = append(json.RawMessage(nil), o.Props...)
	}
	return Overlay{
		ID:     o.ID,
		Kind:   o.Kind,
		Pane:   o.Pane,
		Axis:   o.Axis,
		Points: pts,
		Text:   o.Text,
		Style:  st,
		Props:  props,
		Locked: o.Locked,
		Hidden: o.Hidden,
	}
}

// RegisterOverlay registers a host-defined OverlaySpec plugin on this Chart.
func (c *Chart) RegisterOverlay(spec OverlaySpec) error {
	if spec == nil {
		return ErrOverlay
	}
	return c.interact.Registry().Register(publicOverlaySpecAdapter{spec: spec, resolve: c.resolveColor})
}

// AddOverlay validates and adds a persistent overlay, recording an O(1) undo entry.
func (c *Chart) AddOverlay(ov Overlay) error {
	if err := c.interact.Store().Add(toInternalOverlay(ov, c.resolveColor), c.interact.Registry(), c.hasPaneAxis); err != nil {
		return err
	}
	bump(c.overlayMetaRev)
	c.commit(gfx.DirtyDrawings)
	return nil
}

// UpdateOverlay validates and replaces an existing overlay by ID.
func (c *Chart) UpdateOverlay(ov Overlay) error {
	if err := c.interact.Store().Update(toInternalOverlay(ov, c.resolveColor), c.interact.Registry(), c.hasPaneAxis); err != nil {
		return err
	}
	bump(c.overlayMetaRev)
	c.commit(gfx.DirtyDrawings)
	return nil
}

// RemoveOverlay deletes an overlay by ID.
func (c *Chart) RemoveOverlay(id string) bool {
	if !c.interact.Store().Remove(id) {
		return false
	}
	if c.interact.SelectedID() == id {
		c.interact.SelectOverlay("")
	}
	bump(c.overlayMetaRev)
	c.commit(gfx.DirtyDrawings)
	return true
}

// ClearOverlays removes all overlays as one undoable batch command.
func (c *Chart) ClearOverlays() {
	if !c.interact.Store().Clear() {
		return
	}
	c.interact.SelectOverlay("")
	bump(c.overlayMetaRev)
	c.commit(gfx.DirtyDrawings)
}

// SelectedOverlay returns the currently selected overlay ID (subscribes only to low-freq overlayMetaRev).
func (c *Chart) SelectedOverlay() string {
	c.overlayMetaRev.Get()
	return c.interact.SelectedID()
}

// SelectOverlay selects overlay id (or clears selection when empty).
func (c *Chart) SelectOverlay(id string) {
	res := c.interact.SelectOverlay(id)
	c.applyInteractResult(res)
}

// SnapshotOverlays exports all overlays in a Version 2 OverlayDocument (subscribes to low-freq overlayMetaRev).
func (c *Chart) SnapshotOverlays() OverlayDocument {
	c.overlayMetaRev.Get()
	doc := c.interact.Store().Snapshot(c.series.Symbol, c.series.Interval)
	out := make([]Overlay, len(doc.Overlays))
	for i, ov := range doc.Overlays {
		out[i] = fromInternalOverlay(ov)
	}
	return OverlayDocument{
		Version:  doc.Version,
		Symbol:   doc.Symbol,
		Interval: doc.Interval,
		Overlays: out,
	}
}

// RestoreOverlays atomically validates a Version 2 OverlayDocument and replaces overlays.
// Encountering Version 1, unknown versions, cross-symbol, missing pane/axis, or malformed props rejects atomically.
func (c *Chart) RestoreOverlays(doc OverlayDocument) error {
	if doc.Overlays == nil {
		return ErrInvalidDocument
	}
	intOvs := make([]interact.Overlay, len(doc.Overlays))
	for i, ov := range doc.Overlays {
		intOvs[i] = toInternalOverlay(ov, c.resolveColor)
	}
	intDoc := interact.OverlayDocument{
		Version:  doc.Version,
		Symbol:   doc.Symbol,
		Interval: doc.Interval,
		Overlays: intOvs,
	}
	res, err := c.interact.RestoreOverlays(intDoc, c.series.Symbol, c.hasPaneAxis)
	if err != nil {
		return err
	}
	c.reconcile(gfx.DirtyDrawings|res.Dirty, reconcileOverlayMeta)
	return nil
}

// Undo reverses the most recent overlay edit.
func (c *Chart) Undo() bool {
	if !c.interact.Store().Undo() {
		return false
	}
	c.reconcile(gfx.DirtyDrawings, reconcileSelection|reconcileOverlayMeta)
	return true
}

// Redo reapplies the most recently undone overlay edit.
func (c *Chart) Redo() bool {
	if !c.interact.Store().Redo() {
		return false
	}
	c.reconcile(gfx.DirtyDrawings, reconcileSelection|reconcileOverlayMeta)
	return true
}

// CanUndo reports whether Undo is available (subscribes only to low-freq overlayMetaRev).
func (c *Chart) CanUndo() bool {
	c.overlayMetaRev.Get()
	return c.interact.Store().CanUndo()
}

// CanRedo reports whether Redo is available (subscribes only to low-freq overlayMetaRev).
func (c *Chart) CanRedo() bool {
	c.overlayMetaRev.Get()
	return c.interact.Store().CanRedo()
}

// SetTool switches the active tool mode and optional drawing kind.
func (c *Chart) SetTool(mode ToolMode, drawingKind string) {
	res := c.interact.SetTool(mode, drawingKind)
	c.applyInteractResult(res)
}

// ActiveTool returns the current ToolMode (subscribes only to low-freq toolRev).
func (c *Chart) ActiveTool() ToolMode {
	c.toolRev.Get()
	return c.interact.ToolMode()
}

// ActiveDrawingKind returns the armed overlay kind when ToolDrawing is active (subscribes only to low-freq toolRev).
func (c *Chart) ActiveDrawingKind() string {
	c.toolRev.Get()
	return c.interact.ActiveDrawingKind()
}

// SetMagnetMode configures OHLC magnetic snapping.
func (c *Chart) SetMagnetMode(m MagnetMode) {
	c.interact.SetMagnetMode(m)
}

// MagnetMode returns the active OHLC magnet mode.
func (c *Chart) MagnetMode() MagnetMode {
	return c.interact.MagnetMode()
}

// CancelMeasure dismisses any active or settled measure ruler.
func (c *Chart) CancelMeasure() {
	res := c.interact.CancelMeasure()
	c.applyInteractResult(res)
}
