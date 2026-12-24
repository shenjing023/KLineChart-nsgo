// Package interact implements the orthogonal interaction HSM, unified HitTest,
// open OverlaySpec plugin registry, 10 built-in drawings, incremental Command
// undo stack, and Version 2 OverlayDocument codec using only the Go stdlib.
package interact

import (
	"encoding/json"
	"errors"
	"math"
	"sort"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

const (
	// OverlayDocumentVersion is the sole accepted schema version for OverlayDocument.
	OverlayDocumentVersion = 2
	// MaxOverlayPropsBytes bounds serialized custom plugin properties per overlay.
	MaxOverlayPropsBytes = 16 * 1024
	// MaxOverlays caps persistent overlays per chart to keep hit-testing and rendering bounded.
	MaxOverlays = 512
	// MaxUndoDepth caps the incremental Command stack depth.
	MaxUndoDepth = 200
)

var (
	// ErrOverlay reports invalid overlay definitions, duplicate IDs, or unknown kinds.
	ErrOverlay = errors.New("invalid overlay operation")
	// ErrInvalidDocument reports an unsupported document version, cross-symbol mismatch, or malformed payload.
	ErrInvalidDocument = errors.New("invalid overlay document")
)

// MagnetMode controls OHLC magnetic snapping while placing or dragging anchors.
type MagnetMode uint8

const (
	// MagnetOff disables OHLC snapping.
	MagnetOff MagnetMode = iota
	// MagnetWeak snaps when the pointer is within threshold distance of an OHLC price.
	MagnetWeak
	// MagnetStrong always snaps to the nearest OHLC price on the hovered bar.
	MagnetStrong
)

// OverlayStyle overrides default colors and stroke parameters for an overlay.
type OverlayStyle struct {
	Color     gfx.Color `json:"color,omitempty"`
	LineWidth float64   `json:"lineWidth,omitempty"`
	Dashed    bool      `json:"dashed,omitempty"`
	FillAlpha float64   `json:"fillAlpha,omitempty"`
	FontSize  float64   `json:"fontSize,omitempty"`
}

// Overlay is a persistent or draft user drawing anchored in data coordinates.
// Pane and Axis belong to the overlay itself so all points share one coordinate scale.
type Overlay struct {
	ID     string          `json:"id"`
	Kind   string          `json:"kind"`
	Pane   scene.PaneID    `json:"pane"`
	Axis   scene.AxisID    `json:"axis,omitempty"`
	Points []scene.Anchor  `json:"points"`
	Text   string          `json:"text,omitempty"`
	Style  *OverlayStyle   `json:"style,omitempty"`
	Props  json.RawMessage `json:"props,omitempty"`
	Locked bool            `json:"locked,omitempty"`
	Hidden bool            `json:"hidden,omitempty"`
}

// Clone returns a deep copy of o with independent Points, Style, and Props backing slices.
func (o Overlay) Clone() Overlay {
	out := o
	if len(o.Points) > 0 {
		out.Points = append([]scene.Anchor(nil), o.Points...)
	} else {
		out.Points = nil
	}
	if o.Style != nil {
		st := *o.Style
		out.Style = &st
	}
	if len(o.Props) > 0 {
		out.Props = append(json.RawMessage(nil), o.Props...)
	} else {
		out.Props = nil
	}
	return out
}

// HasFutureAnchor reports whether any anchor uses OffsetBars > 0.
func (o Overlay) HasFutureAnchor() bool {
	for _, pt := range o.Points {
		if pt.OffsetBars > 0 {
			return true
		}
	}
	return false
}

// ValidateProps checks JSON syntax and byte size limits on plugin Props.
func ValidateProps(props json.RawMessage) error {
	if len(props) == 0 {
		return nil
	}
	if len(props) > MaxOverlayPropsBytes || !json.Valid(props) {
		return ErrOverlay
	}
	return nil
}

// ValidateAnchor delegates to scene.ValidateAnchor for unified value magnitude and OffsetBars bounds.
func ValidateAnchor(a scene.Anchor) error {
	if err := scene.ValidateAnchor(a); err != nil {
		return ErrOverlay
	}
	return nil
}

// ValidateStyle checks finite bounded numeric fields on an optional OverlayStyle.
func ValidateStyle(st *OverlayStyle) error {
	if st == nil {
		return nil
	}
	if !data.Finite(st.LineWidth) || st.LineWidth < 0 || st.LineWidth > 64 {
		return ErrOverlay
	}
	if !data.Finite(st.FillAlpha) || st.FillAlpha < 0 || st.FillAlpha > 1 {
		return ErrOverlay
	}
	if !data.Finite(st.FontSize) || st.FontSize < 0 || st.FontSize > 128 {
		return ErrOverlay
	}
	return nil
}

// SnapResult reports whether an anchor drag snapped to a bar OHLC level.
type SnapResult struct {
	Valid   bool
	Snapped bool
	Anchor  scene.Anchor
	Screen  gfx.Point
}

// OverlayFrame provides read-only coordinate projection and snapping helpers to OverlaySpec.
type OverlayFrame struct {
	Layout    scene.LayoutSnapshot
	Pane      scene.PaneLayout
	Axis      scene.AxisLayout
	Scale     scene.PriceScale
	Primary   *data.Store
	Pixel     gfx.PixelAlign
	Measurer  gfx.TextMeasurer
	Precision int
	OffsetX   float64
	Magnet    MagnetMode
	Accent    gfx.Color
	TextColor gfx.Color
	BGColor   gfx.Color
	GridColor gfx.Color
}

// AnchorToScreen projects a hybrid data anchor to logical screen coordinates.
func (f OverlayFrame) AnchorToScreen(a scene.Anchor) (gfx.Point, bool) {
	if f.Primary == nil || f.Primary.Len() == 0 || !data.Finite(a.Value) {
		return gfx.Point{}, false
	}
	idx, _, ok := scene.ResolveAnchor(f.Primary, a)
	if !ok {
		return gfx.Point{}, false
	}
	x := f.Layout.PlotLeft - f.OffsetX + f.Layout.Time.Center(idx)
	y := f.Scale.Y(a.Value, f.Axis.Top, f.Axis.Bottom)
	if !data.Finite(x) || !data.Finite(y) {
		return gfx.Point{}, false
	}
	return gfx.Point{X: x, Y: y}, true
}

// ScreenToAnchor converts a logical screen point to a hybrid data anchor,
// transparently encoding future whitespace slots via OffsetBars > 0.
func (f OverlayFrame) ScreenToAnchor(pt gfx.Point) (scene.Anchor, bool) {
	if f.Primary == nil || f.Primary.Len() == 0 || f.Layout.PlotWidth <= 0 {
		return scene.Anchor{}, false
	}
	localX := pt.X - (f.Layout.PlotLeft - f.OffsetX)
	u := f.Layout.Time.U(localX)
	if !data.Finite(u) {
		return scene.Anchor{}, false
	}
	slot := max(0, int(math.Floor(u)))
	val := f.Scale.ValueAt(pt.Y, f.Axis.Top, f.Axis.Bottom)
	if !data.Finite(val) {
		return scene.Anchor{}, false
	}
	return scene.NormalizeAnchor(f.Primary, slot, val)
}

// ShiftAnchor translates anchor a by deltaBars along the ordinal timeline and
// deltaVal along the vertical axis, normalizing back to (realTS, 0) when landing
// on a real bar or (lastTS, offset) when landing in future whitespace.
func (f OverlayFrame) ShiftAnchor(a scene.Anchor, deltaBars int, deltaVal float64) scene.Anchor {
	if f.Primary == nil || f.Primary.Len() == 0 {
		a.Value += deltaVal
		return a
	}
	idx, _, ok := scene.ResolveAnchor(f.Primary, a)
	if !ok {
		a.Value += deltaVal
		return a
	}
	nextIdx := max(0, idx+deltaBars)
	nextVal := a.Value + deltaVal
	if !data.Finite(nextVal) {
		nextVal = a.Value
	}
	if norm, ok := scene.NormalizeAnchor(f.Primary, nextIdx, nextVal); ok {
		return norm
	}
	return a
}

// SnapPoint optionally snaps pt to the nearest OHLC price on the underlying bar
// according to f.Magnet (or strong override).
func (f OverlayFrame) SnapPoint(pt gfx.Point, forceStrong bool) SnapResult {
	mode := f.Magnet
	if forceStrong && mode == MagnetOff {
		mode = MagnetWeak
	}
	a, ok := f.ScreenToAnchor(pt)
	if !ok {
		return SnapResult{}
	}
	if mode == MagnetOff || f.Pane.ID != scene.PricePane || a.OffsetBars > 0 || f.Primary == nil {
		return SnapResult{Valid: true, Snapped: false, Anchor: a, Screen: pt}
	}
	idx, ok := f.Primary.Index(a.Timestamp)
	if !ok {
		return SnapResult{Valid: true, Snapped: false, Anchor: a, Screen: pt}
	}
	b := f.Primary.Bar(idx)
	levels := [4]float64{b.Open, b.High, b.Low, b.Close}
	bestDist := math.Inf(1)
	bestVal := a.Value
	bestY := pt.Y
	for _, lv := range levels {
		y := f.Scale.Y(lv, f.Axis.Top, f.Axis.Bottom)
		d := math.Abs(y - pt.Y)
		if d < bestDist {
			bestDist = d
			bestVal = lv
			bestY = y
		}
	}
	const weakRadius = 16.0
	if mode == MagnetStrong || bestDist <= weakRadius {
		a.Value = bestVal
		sx := f.Layout.PlotLeft - f.OffsetX + f.Layout.Time.Center(idx)
		return SnapResult{Valid: true, Snapped: true, Anchor: a, Screen: gfx.Point{X: sx, Y: bestY}}
	}
	return SnapResult{Valid: true, Snapped: false, Anchor: a, Screen: pt}
}

// OverlaySpec defines the rendering, hit-testing, and drag behavior for one overlay kind.
type OverlaySpec interface {
	Kind() string
	MinPoints() int
	MaxPoints() int
	UnboundedTime() bool
	Paint(p gfx.Painter, ov Overlay, f OverlayFrame, selected, hovered, draft bool)
	HitTest(ov Overlay, f OverlayFrame, pt gfx.Point) (handle int, hit bool)
	ApplyDrag(ov Overlay, f OverlayFrame, handle int, startOv Overlay, startPt, curPt gfx.Point) (Overlay, SnapResult)
}

// Registry maps overlay kind names to OverlaySpec implementations.
type Registry struct {
	specs map[string]OverlaySpec
}

// NewRegistry returns a Registry preloaded with all 10 built-in overlay specs.
func NewRegistry() *Registry {
	r := &Registry{specs: make(map[string]OverlaySpec, 16)}
	registerBuiltins(r)
	return r
}

// Register registers spec under its Kind(). Rejects nil, empty kind, duplicate kind, or invalid point bounds.
func (r *Registry) Register(spec OverlaySpec) error {
	if spec == nil || spec.Kind() == "" || spec.MinPoints() <= 0 || spec.MaxPoints() < spec.MinPoints() {
		return ErrOverlay
	}
	if _, exists := r.specs[spec.Kind()]; exists {
		return ErrOverlay
	}
	r.specs[spec.Kind()] = spec
	return nil
}

// Get returns the OverlaySpec registered for kind.
func (r *Registry) Get(kind string) (OverlaySpec, bool) {
	if r == nil {
		return nil, false
	}
	s, ok := r.specs[kind]
	return s, ok
}

// Kinds returns sorted registered overlay kind identifiers.
func (r *Registry) Kinds() []string {
	if r == nil {
		return nil
	}
	out := make([]string, 0, len(r.specs))
	for k := range r.specs {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// OverlayDocument is the Version 2 JSON persistence container for chart overlays.
type OverlayDocument struct {
	Version  int       `json:"version"`
	Symbol   string    `json:"symbol,omitempty"`
	Interval string    `json:"interval,omitempty"`
	Overlays []Overlay `json:"overlays"`
}

// Command represents one reversible O(1) mutation on OverlayStore.
type Command interface {
	apply(s *OverlayStore)
	undo(s *OverlayStore)
	prunePane(pane scene.PaneID) (Command, bool)
	pruneAxis(pane scene.PaneID, axis scene.AxisID) (Command, bool)
}

type addOverlayCmd struct {
	item Overlay
}

func (c addOverlayCmd) apply(s *OverlayStore) {
	s.items = append(s.items, c.item.Clone())
}

func (c addOverlayCmd) undo(s *OverlayStore) {
	s.removeByIDRaw(c.item.ID)
}

func (c addOverlayCmd) prunePane(pane scene.PaneID) (Command, bool) {
	if c.item.Pane == pane {
		return nil, false
	}
	return c, true
}

func (c addOverlayCmd) pruneAxis(pane scene.PaneID, axis scene.AxisID) (Command, bool) {
	if c.item.Pane == pane && c.item.Axis == axis {
		return nil, false
	}
	return c, true
}

type deleteOverlayCmd struct {
	item  Overlay
	index int
}

func (c deleteOverlayCmd) apply(s *OverlayStore) {
	s.removeByIDRaw(c.item.ID)
}

func (c deleteOverlayCmd) undo(s *OverlayStore) {
	idx := max(0, min(len(s.items), c.index))
	s.items = append(s.items, Overlay{})
	copy(s.items[idx+1:], s.items[idx:])
	s.items[idx] = c.item.Clone()
}

func (c deleteOverlayCmd) prunePane(pane scene.PaneID) (Command, bool) {
	if c.item.Pane == pane {
		return nil, false
	}
	return c, true
}

func (c deleteOverlayCmd) pruneAxis(pane scene.PaneID, axis scene.AxisID) (Command, bool) {
	if c.item.Pane == pane && c.item.Axis == axis {
		return nil, false
	}
	return c, true
}

type updateOverlayCmd struct {
	before Overlay
	after  Overlay
}

func (c updateOverlayCmd) apply(s *OverlayStore) {
	s.replaceByIDRaw(c.after.Clone())
}

func (c updateOverlayCmd) undo(s *OverlayStore) {
	s.replaceByIDRaw(c.before.Clone())
}

func (c updateOverlayCmd) prunePane(pane scene.PaneID) (Command, bool) {
	if c.before.Pane == pane || c.after.Pane == pane {
		return nil, false
	}
	return c, true
}

func (c updateOverlayCmd) pruneAxis(pane scene.PaneID, axis scene.AxisID) (Command, bool) {
	if (c.before.Pane == pane && c.before.Axis == axis) || (c.after.Pane == pane && c.after.Axis == axis) {
		return nil, false
	}
	return c, true
}

type batchCmd struct {
	cmds []Command
}

func (c batchCmd) apply(s *OverlayStore) {
	for _, sub := range c.cmds {
		sub.apply(s)
	}
}

func (c batchCmd) undo(s *OverlayStore) {
	for i := len(c.cmds) - 1; i >= 0; i-- {
		c.cmds[i].undo(s)
	}
}

func (c batchCmd) prunePane(pane scene.PaneID) (Command, bool) {
	kept := make([]Command, 0, len(c.cmds))
	for _, sub := range c.cmds {
		if k, ok := sub.prunePane(pane); ok {
			kept = append(kept, k)
		}
	}
	if len(kept) == 0 {
		return nil, false
	}
	return batchCmd{cmds: kept}, true
}

func (c batchCmd) pruneAxis(pane scene.PaneID, axis scene.AxisID) (Command, bool) {
	kept := make([]Command, 0, len(c.cmds))
	for _, sub := range c.cmds {
		if k, ok := sub.pruneAxis(pane, axis); ok {
			kept = append(kept, k)
		}
	}
	if len(kept) == 0 {
		return nil, false
	}
	return batchCmd{cmds: kept}, true
}

// OverlayStore owns persistent overlays and an incremental O(1) Command undo/redo stack.
type OverlayStore struct {
	items     []Overlay
	undoStack []Command
	redoStack []Command
}

func (s *OverlayStore) indexByID(id string) int {
	for i := range s.items {
		if s.items[i].ID == id {
			return i
		}
	}
	return -1
}

func (s *OverlayStore) removeByIDRaw(id string) bool {
	idx := s.indexByID(id)
	if idx < 0 {
		return false
	}
	s.items = append(s.items[:idx], s.items[idx+1:]...)
	return true
}

func (s *OverlayStore) replaceByIDRaw(ov Overlay) bool {
	idx := s.indexByID(ov.ID)
	if idx < 0 {
		return false
	}
	s.items[idx] = ov
	return true
}

func (s *OverlayStore) pushCmd(cmd Command) {
	s.undoStack = append(s.undoStack, cmd)
	if len(s.undoStack) > MaxUndoDepth {
		s.undoStack = s.undoStack[len(s.undoStack)-MaxUndoDepth:]
	}
	s.redoStack = s.redoStack[:0]
}

// ValidateOverlay checks kind, points count, anchor ranges, props syntax/size, and pane/axis existence.
func ValidateOverlay(ov Overlay, reg *Registry, hasPaneAxis func(scene.PaneID, scene.AxisID) bool) (Overlay, error) {
	if ov.ID == "" {
		return Overlay{}, ErrOverlay
	}
	spec, ok := reg.Get(ov.Kind)
	if !ok {
		return Overlay{}, ErrOverlay
	}
	if ov.Pane == "" {
		ov.Pane = scene.PricePane
	}
	if ov.Axis == "" {
		ov.Axis = scene.DefaultAxis
	}
	if hasPaneAxis != nil && !hasPaneAxis(ov.Pane, ov.Axis) {
		return Overlay{}, ErrOverlay
	}
	if len(ov.Points) < spec.MinPoints() || len(ov.Points) > spec.MaxPoints() {
		return Overlay{}, ErrOverlay
	}
	for _, a := range ov.Points {
		if err := ValidateAnchor(a); err != nil {
			return Overlay{}, err
		}
	}
	if err := ValidateStyle(ov.Style); err != nil {
		return Overlay{}, err
	}
	if err := ValidateProps(ov.Props); err != nil {
		return Overlay{}, err
	}
	return ov.Clone(), nil
}

// Add validates and appends ov, pushing an O(1) AddOverlayCmd onto the undo stack.
func (s *OverlayStore) Add(ov Overlay, reg *Registry, hasPaneAxis func(scene.PaneID, scene.AxisID) bool) error {
	if len(s.items) >= MaxOverlays {
		return ErrOverlay
	}
	clean, err := ValidateOverlay(ov, reg, hasPaneAxis)
	if err != nil {
		return err
	}
	if s.indexByID(clean.ID) >= 0 {
		return ErrOverlay
	}
	cmd := addOverlayCmd{item: clean}
	cmd.apply(s)
	s.pushCmd(cmd)
	return nil
}

// Update validates and replaces an existing overlay by ID, pushing an UpdateOverlayCmd.
func (s *OverlayStore) Update(ov Overlay, reg *Registry, hasPaneAxis func(scene.PaneID, scene.AxisID) bool) error {
	idx := s.indexByID(ov.ID)
	if idx < 0 {
		return ErrOverlay
	}
	clean, err := ValidateOverlay(ov, reg, hasPaneAxis)
	if err != nil {
		return err
	}
	cmd := updateOverlayCmd{before: s.items[idx].Clone(), after: clean}
	cmd.apply(s)
	s.pushCmd(cmd)
	return nil
}

// CommitDrag records an already-applied drag from before to after on the undo stack.
func (s *OverlayStore) CommitDrag(before, after Overlay) {
	if s.replaceByIDRaw(after.Clone()) {
		s.pushCmd(updateOverlayCmd{before: before.Clone(), after: after.Clone()})
	}
}

// PreviewReplace updates an overlay in-place during an active drag without touching undo history.
func (s *OverlayStore) PreviewReplace(ov Overlay) {
	s.replaceByIDRaw(ov.Clone())
}

// Remove deletes overlay id and pushes a DeleteOverlayCmd.
func (s *OverlayStore) Remove(id string) bool {
	idx := s.indexByID(id)
	if idx < 0 {
		return false
	}
	cmd := deleteOverlayCmd{item: s.items[idx].Clone(), index: idx}
	cmd.apply(s)
	s.pushCmd(cmd)
	return true
}

// Clear removes all overlays and pushes one BatchCmd when non-empty.
func (s *OverlayStore) Clear() bool {
	if len(s.items) == 0 {
		return false
	}
	cmds := make([]Command, len(s.items))
	for i := len(s.items) - 1; i >= 0; i-- {
		cmds[len(s.items)-1-i] = deleteOverlayCmd{item: s.items[i].Clone(), index: i}
	}
	bc := batchCmd{cmds: cmds}
	bc.apply(s)
	s.pushCmd(bc)
	return true
}

// Reset clears overlays and undo/redo history (used on series switch).
func (s *OverlayStore) Reset() {
	s.items = nil
	s.undoStack = nil
	s.redoStack = nil
}

// Undo reverses the most recent Command.
func (s *OverlayStore) Undo() bool {
	if len(s.undoStack) == 0 {
		return false
	}
	cmd := s.undoStack[len(s.undoStack)-1]
	s.undoStack = s.undoStack[:len(s.undoStack)-1]
	cmd.undo(s)
	s.redoStack = append(s.redoStack, cmd)
	return true
}

// Redo reapplies the most recently undone Command.
func (s *OverlayStore) Redo() bool {
	if len(s.redoStack) == 0 {
		return false
	}
	cmd := s.redoStack[len(s.redoStack)-1]
	s.redoStack = s.redoStack[:len(s.redoStack)-1]
	cmd.apply(s)
	s.undoStack = append(s.undoStack, cmd)
	return true
}

// CanUndo reports whether Undo has an available entry.
func (s *OverlayStore) CanUndo() bool { return len(s.undoStack) > 0 }

// CanRedo reports whether Redo has an available entry.
func (s *OverlayStore) CanRedo() bool { return len(s.redoStack) > 0 }

// HasPane reports whether any stored overlay currently belongs to pane.
func (s *OverlayStore) HasPane(pane scene.PaneID) bool {
	for _, ov := range s.items {
		if ov.Pane == pane {
			return true
		}
	}
	return false
}

// HasAxis reports whether any stored overlay currently belongs to (pane, axis).
func (s *OverlayStore) HasAxis(pane scene.PaneID, axis scene.AxisID) bool {
	if axis == "" {
		axis = scene.DefaultAxis
	}
	for _, ov := range s.items {
		ovAx := ov.Axis
		if ovAx == "" {
			ovAx = scene.DefaultAxis
		}
		if ov.Pane == pane && ovAx == axis {
			return true
		}
	}
	return false
}

// PrunePane removes all overlays on pane and prunes undo/redo commands referencing pane
// while preserving unrelated sub-commands inside batchCmd.
func (s *OverlayStore) PrunePane(pane scene.PaneID) bool {
	changed := false
	kept := s.items[:0]
	for _, ov := range s.items {
		if ov.Pane == pane {
			changed = true
			continue
		}
		kept = append(kept, ov)
	}
	s.items = kept
	s.undoStack = pruneCmds(s.undoStack, func(c Command) (Command, bool) { return c.prunePane(pane) })
	s.redoStack = pruneCmds(s.redoStack, func(c Command) (Command, bool) { return c.prunePane(pane) })
	return changed
}

// PruneAxis removes all overlays on (pane, axis) and prunes matching undo/redo commands
// while preserving unrelated sub-commands inside batchCmd.
func (s *OverlayStore) PruneAxis(pane scene.PaneID, axis scene.AxisID) bool {
	changed := false
	kept := s.items[:0]
	for _, ov := range s.items {
		if ov.Pane == pane && ov.Axis == axis {
			changed = true
			continue
		}
		kept = append(kept, ov)
	}
	s.items = kept
	s.undoStack = pruneCmds(s.undoStack, func(c Command) (Command, bool) { return c.pruneAxis(pane, axis) })
	s.redoStack = pruneCmds(s.redoStack, func(c Command) (Command, bool) { return c.pruneAxis(pane, axis) })
	return changed
}

func pruneCmds(in []Command, fn func(Command) (Command, bool)) []Command {
	if len(in) == 0 {
		return in
	}
	out := in[:0]
	for _, c := range in {
		if kept, ok := fn(c); ok {
			out = append(out, kept)
		}
	}
	return out
}

// Items returns deep copies of all stored overlays.
func (s *OverlayStore) Items() []Overlay {
	out := make([]Overlay, len(s.items))
	for i, ov := range s.items {
		out[i] = ov.Clone()
	}
	return out
}

// Len returns the number of stored overlays.
func (s *OverlayStore) Len() int { return len(s.items) }

// Get returns a deep copy of overlay id if present.
func (s *OverlayStore) Get(id string) (Overlay, bool) {
	idx := s.indexByID(id)
	if idx < 0 {
		return Overlay{}, false
	}
	return s.items[idx].Clone(), true
}

// Snapshot builds a Version 2 OverlayDocument containing deep copies of all overlays.
func (s *OverlayStore) Snapshot(symbol, interval string) OverlayDocument {
	return OverlayDocument{
		Version:  OverlayDocumentVersion,
		Symbol:   symbol,
		Interval: interval,
		Overlays: s.Items(),
	}
}

// Restore atomically validates doc (strictly requiring Version: 2) and replaces stored overlays.
// Any validation error leaves existing overlays and undo history completely untouched.
func (s *OverlayStore) Restore(
	doc OverlayDocument,
	expectedSymbol string,
	reg *Registry,
	hasPaneAxis func(scene.PaneID, scene.AxisID) bool,
) error {
	if doc.Version != OverlayDocumentVersion || doc.Overlays == nil {
		return ErrInvalidDocument
	}
	if expectedSymbol != "" && doc.Symbol != "" && doc.Symbol != expectedSymbol {
		return ErrInvalidDocument
	}
	if len(doc.Overlays) > MaxOverlays {
		return ErrInvalidDocument
	}
	validated := make([]Overlay, 0, len(doc.Overlays))
	seen := make(map[string]struct{}, len(doc.Overlays))
	for _, raw := range doc.Overlays {
		clean, err := ValidateOverlay(raw, reg, hasPaneAxis)
		if err != nil {
			return ErrInvalidDocument
		}
		if _, dup := seen[clean.ID]; dup {
			return ErrInvalidDocument
		}
		seen[clean.ID] = struct{}{}
		validated = append(validated, clean)
	}
	s.items = validated
	s.undoStack = nil
	s.redoStack = nil
	return nil
}
