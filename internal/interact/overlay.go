// Package interact implements the orthogonal interaction HSM, unified HitTest,
// open OverlaySpec plugin registry, 10 built-in drawings, CoW immutable snapshot
// undo stack, and Version 2 OverlayDocument codec using only the Go stdlib.
package interact

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"sort"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
	"github.com/shenjing023/KLineChart-nsgo/model"
)

const (
	// OverlayDocumentVersion is the sole accepted schema version for OverlayDocument.
	OverlayDocumentVersion = 2
	// MaxOverlayPropsBytes bounds serialized custom plugin properties per overlay.
	MaxOverlayPropsBytes = 16 * 1024
	// MaxOverlays caps persistent overlays per chart to keep hit-testing and rendering bounded.
	MaxOverlays = 512
	// MaxUndoDepth caps the snapshot undo stack depth.
	MaxUndoDepth = 200
	// MaxUndoBytes caps retained heap bytes across unique historical overlays in undo/redo stacks.
	MaxUndoBytes = 4 * 1024 * 1024
)

var (
	// ErrOverlay reports invalid overlay definitions, duplicate IDs, cross-pane updates, or unknown kinds.
	ErrOverlay = errors.New("invalid overlay operation")
	// ErrInvalidDocument reports an unsupported document version, cross-symbol mismatch, or malformed payload.
	ErrInvalidDocument = errors.New("invalid overlay document")
)

// MagnetMode controls OHLC magnetic snapping while placing or dragging anchors.
type MagnetMode = model.MagnetMode

const (
	// MagnetOff disables OHLC snapping.
	MagnetOff = model.MagnetOff
	// MagnetWeak snaps when the pointer is within threshold distance of an OHLC price.
	MagnetWeak = model.MagnetWeak
	// MagnetStrong always snaps to the nearest OHLC price on the hovered bar.
	MagnetStrong = model.MagnetStrong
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
	resolved  *resolvedAnchors
}

// AnchorToScreen projects a hybrid data anchor to logical screen coordinates.
func (f OverlayFrame) AnchorToScreen(a scene.Anchor) (gfx.Point, bool) {
	if f.Primary == nil || f.Primary.Len() == 0 || !data.Finite(a.Value) {
		return gfx.Point{}, false
	}
	if f.resolved != nil && f.OffsetX == 0 {
		return f.resolved.lookup(a)
	}
	idx, _, ok := scene.ResolveAnchor(f.Primary, a)
	if !ok {
		return gfx.Point{}, false
	}
	return f.projectAnchor(a, idx)
}

func (f *OverlayFrame) projectAnchor(a scene.Anchor, idx int) (gfx.Point, bool) {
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
	slot, ok := f.Layout.Time.SlotAt(localX)
	if !ok {
		return scene.Anchor{}, false
	}
	val := f.Scale.ValueAt(pt.Y, f.Axis.Top, f.Axis.Bottom)
	if !data.Finite(val) {
		return scene.Anchor{}, false
	}
	return scene.NormalizeAnchor(f.Primary, slot, val)
}

// DeltaBars returns the difference between ordinal slots for two logical
// points, including future whitespace. Invalid or unrepresentable coordinates
// return zero. Both points use the same projection and pan-slab offset.
func (f OverlayFrame) DeltaBars(startPt, curPt gfx.Point) int {
	p := f.Layout.Time
	if f.Layout.PlotWidth <= 0 || p.Space() <= 0 ||
		!data.Finite(startPt.X) || !data.Finite(startPt.Y) ||
		!data.Finite(curPt.X) || !data.Finite(curPt.Y) {
		return 0
	}
	origin := f.Layout.PlotLeft - f.OffsetX
	x0, x1 := startPt.X-origin, curPt.X-origin
	u0, u1 := p.U(x0), p.U(x1)
	limit := float64(int(^uint(0) >> 1))
	if !data.Finite(u0) || !data.Finite(u1) || u0 >= limit || u1 >= limit || u0 <= -limit || u1 <= -limit {
		return 0
	}
	s0, ok0 := p.SlotAt(x0)
	s1, ok1 := p.SlotAt(x1)
	if !ok0 || !ok1 {
		return 0
	}
	return s1 - s0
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
// according to f.Magnet.
func (f OverlayFrame) SnapPoint(pt gfx.Point) SnapResult {
	a, ok := f.ScreenToAnchor(pt)
	if !ok {
		return SnapResult{}
	}
	if f.Magnet == MagnetOff || f.Pane.ID != scene.PricePane || a.OffsetBars > 0 || f.Primary == nil {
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
	if f.Magnet == MagnetStrong || bestDist <= weakRadius {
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

// OverlayStore owns persistent overlays and a CoW immutable []*Overlay snapshot
// undo/redo stack bounded by MaxUndoDepth and MaxUndoBytes.
type OverlayStore struct {
	items                       []*Overlay
	undoStack                   [][]*Overlay
	redoStack                   [][]*Overlay
	byID                        map[string]int
	rev                         uint64
	historyRefs                 map[*Overlay]int
	historyUnique, historySlots int
}

func (s *OverlayStore) indexByID(id string) int {
	if s.byID == nil && len(s.items) > 0 {
		s.changed()
	}
	if i, ok := s.byID[id]; ok {
		return i
	}
	return -1
}

func (s *OverlayStore) changed() {
	if s.byID == nil {
		s.byID = make(map[string]int, len(s.items))
	}
	clear(s.byID)
	for i, ov := range s.items {
		s.byID[ov.ID] = i
	}
	s.rev++
}

func (s *OverlayStore) peekByID(id string) (*Overlay, bool) {
	i := s.indexByID(id)
	if i < 0 {
		return nil, false
	}
	return s.items[i], true
}

func overlayApproxBytes(o *Overlay) int {
	if o == nil {
		return 0
	}
	return 200 + len(o.Points)*24 + len(o.Props) + len(o.Text) + len(o.ID) + len(o.Kind)
}

func (s *OverlayStore) retainedHistoryBytes() int {
	live := make(map[*Overlay]struct{}, len(s.items))
	for _, ov := range s.items {
		live[ov] = struct{}{}
	}
	seen := make(map[*Overlay]struct{})
	total := 0
	countStack := func(stack [][]*Overlay) {
		for _, snap := range stack {
			total += len(snap) * 8
			for _, ov := range snap {
				if _, isLive := live[ov]; isLive {
					continue
				}
				if _, dup := seen[ov]; dup {
					continue
				}
				seen[ov] = struct{}{}
				total += overlayApproxBytes(ov)
			}
		}
	}
	countStack(s.undoStack)
	countStack(s.redoStack)
	return total
}

// Ref counts represent all snapshots (including currently active overlays).
// Subtract live unique entries before enforcing the inactive budget, eliminating
// the per-pointer-move map allocations of a full deduplicating traversal.
func (s *OverlayStore) addHistory(snap []*Overlay) {
	if s.historyRefs == nil {
		s.historyRefs = make(map[*Overlay]int)
	}
	s.historySlots += len(snap) * 8
	for _, o := range snap {
		if s.historyRefs[o] == 0 {
			s.historyUnique += overlayApproxBytes(o)
		}
		s.historyRefs[o]++
	}
}
func (s *OverlayStore) removeHistory(snap []*Overlay) {
	s.historySlots -= len(snap) * 8
	for _, o := range snap {
		n := s.historyRefs[o] - 1
		if n <= 0 {
			delete(s.historyRefs, o)
			s.historyUnique -= overlayApproxBytes(o)
		} else {
			s.historyRefs[o] = n
		}
	}
}
func (s *OverlayStore) inactiveBytes() int {
	n := s.historyUnique + s.historySlots
	for _, o := range s.items {
		if s.historyRefs[o] > 0 {
			n -= overlayApproxBytes(o)
		}
	}
	return n
}
func (s *OverlayStore) rebuildHistoryAccounting() {
	clear(s.historyRefs)
	s.historyUnique, s.historySlots = 0, 0
	for _, v := range s.undoStack {
		s.addHistory(v)
	}
	for _, v := range s.redoStack {
		s.addHistory(v)
	}
}
func (s *OverlayStore) trimHistory() {
	for len(s.undoStack) > MaxUndoDepth {
		s.removeHistory(s.undoStack[0])
		s.undoStack[0] = nil
		s.undoStack = s.undoStack[1:]
	}
	for s.inactiveBytes() > MaxUndoBytes {
		switch {
		case len(s.undoStack) != 0:
			s.removeHistory(s.undoStack[0])
			s.undoStack[0] = nil
			s.undoStack = s.undoStack[1:]
		case len(s.redoStack) != 0:
			s.removeHistory(s.redoStack[0])
			s.redoStack[0] = nil
			s.redoStack = s.redoStack[1:]
		default:
			return
		}
	}
}

func (s *OverlayStore) pushSnapshot(prev []*Overlay) {
	s.changed()
	s.undoStack = append(s.undoStack, prev)
	s.addHistory(prev)
	for _, v := range s.redoStack {
		s.removeHistory(v)
	}
	clear(s.redoStack)
	s.redoStack = s.redoStack[:0]
	s.trimHistory()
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

// validateOverlayReplacement allows an existing drawing to change its contents,
// never its identity or normalized coordinate space. Drag preview and commit
// use the same invariant as the public Update operation.
func validateOverlayReplacement(ov, existing Overlay, reg *Registry, hasPaneAxis func(scene.PaneID, scene.AxisID) bool) (Overlay, error) {
	clean, err := ValidateOverlay(ov, reg, hasPaneAxis)
	if err != nil {
		return Overlay{}, err
	}
	if clean.ID != existing.ID || clean.Kind != existing.Kind || clean.Pane != existing.Pane || clean.Axis != existing.Axis {
		return Overlay{}, ErrOverlay
	}
	return clean, nil
}

// Add validates and appends ov, recording the prior immutable snapshot on the undo stack.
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
	old := s.items
	next := make([]*Overlay, len(old)+1)
	copy(next, old)
	next[len(old)] = &clean
	s.items = next
	s.pushSnapshot(old)
	return nil
}

// Update validates and replaces an existing overlay by ID, preserving kind, pane and axis.
func (s *OverlayStore) Update(ov Overlay, reg *Registry, hasPaneAxis func(scene.PaneID, scene.AxisID) bool) error {
	idx := s.indexByID(ov.ID)
	if idx < 0 {
		return ErrOverlay
	}
	existing := s.items[idx]
	clean, err := validateOverlayReplacement(ov, *existing, reg, hasPaneAxis)
	if err != nil {
		return err
	}
	// Share unchanged Props backing slice across CoW snapshots to keep retained heap bounded.
	if len(existing.Props) > 0 && bytes.Equal(existing.Props, clean.Props) {
		clean.Props = existing.Props
	}
	old := s.items
	next := slices.Clone(old)
	next[idx] = &clean
	s.items = next
	s.pushSnapshot(old)
	return nil
}

// CommitDrag records a drag from before to after as one undo step without preserving preview frames.
func (s *OverlayStore) CommitDrag(before, after Overlay) {
	idx := s.indexByID(after.ID)
	if idx < 0 {
		return
	}
	beforeCopy := before.Clone()
	afterCopy := after.Clone()
	if len(beforeCopy.Props) > 0 && bytes.Equal(beforeCopy.Props, afterCopy.Props) {
		afterCopy.Props = beforeCopy.Props
	}
	prev := slices.Clone(s.items)
	prev[idx] = &beforeCopy
	next := slices.Clone(s.items)
	next[idx] = &afterCopy
	s.items = next
	s.pushSnapshot(prev)
}

// PreviewReplace replaces an overlay during an active drag without touching undo history
// or mutating any existing *Overlay referenced by historical snapshots.
func (s *OverlayStore) PreviewReplace(ov Overlay) {
	idx := s.indexByID(ov.ID)
	if idx < 0 {
		return
	}
	cp := ov.Clone()
	if cur := s.items[idx]; len(cur.Props) > 0 && bytes.Equal(cur.Props, cp.Props) {
		cp.Props = cur.Props
	}
	next := slices.Clone(s.items)
	next[idx] = &cp
	s.items = next
	s.rev++
	s.trimHistory()
}

// Remove deletes overlay id and pushes the prior snapshot onto the undo stack.
func (s *OverlayStore) Remove(id string) bool {
	idx := s.indexByID(id)
	if idx < 0 {
		return false
	}
	old := s.items
	next := make([]*Overlay, 0, len(old)-1)
	next = append(next, old[:idx]...)
	next = append(next, old[idx+1:]...)
	s.items = next
	s.pushSnapshot(old)
	return true
}

// Clear removes all overlays and pushes one undo snapshot when non-empty.
func (s *OverlayStore) Clear() bool {
	if len(s.items) == 0 {
		return false
	}
	old := s.items
	s.items = nil
	s.pushSnapshot(old)
	return true
}

// Reset clears overlays and undo/redo history (used on series switch).
func (s *OverlayStore) Reset() {
	s.items = nil
	s.undoStack = nil
	s.redoStack = nil
	clear(s.historyRefs)
	s.historyUnique, s.historySlots = 0, 0
	s.changed()
}

// Undo swaps to the previous immutable snapshot in O(1).
func (s *OverlayStore) Undo() bool {
	if len(s.undoStack) == 0 {
		return false
	}
	prev := s.undoStack[len(s.undoStack)-1]
	s.removeHistory(prev)
	s.undoStack[len(s.undoStack)-1] = nil
	s.undoStack = s.undoStack[:len(s.undoStack)-1]
	s.redoStack = append(s.redoStack, s.items)
	s.addHistory(s.items)
	s.items = prev
	s.changed()
	s.trimHistory()
	return true
}

// Redo swaps to the next immutable snapshot in O(1).
func (s *OverlayStore) Redo() bool {
	if len(s.redoStack) == 0 {
		return false
	}
	next := s.redoStack[len(s.redoStack)-1]
	s.removeHistory(next)
	s.redoStack[len(s.redoStack)-1] = nil
	s.redoStack = s.redoStack[:len(s.redoStack)-1]
	s.undoStack = append(s.undoStack, s.items)
	s.addHistory(s.items)
	s.items = next
	s.changed()
	s.trimHistory()
	return true
}

// CanUndo reports whether Undo has an available entry.
func (s *OverlayStore) CanUndo() bool { return len(s.undoStack) > 0 }

// CanRedo reports whether Redo has an available entry.
func (s *OverlayStore) CanRedo() bool { return len(s.redoStack) > 0 }

// PrunePane removes all overlays on pane from live state and all undo/redo snapshots,
// collapsing adjacent identical snapshots so Undo/Redo never no-ops or corrupts z-order.
func (s *OverlayStore) PrunePane(pane scene.PaneID) bool {
	return s.prune(func(ov *Overlay) bool { return ov.Pane == pane })
}

// PruneAxis removes all overlays on (pane, axis) from live state and all undo/redo snapshots.
func (s *OverlayStore) PruneAxis(pane scene.PaneID, axis scene.AxisID) bool {
	if axis == "" {
		axis = scene.DefaultAxis
	}
	return s.prune(func(ov *Overlay) bool {
		ovAx := ov.Axis
		if ovAx == "" {
			ovAx = scene.DefaultAxis
		}
		return ov.Pane == pane && ovAx == axis
	})
}

func (s *OverlayStore) prune(drop func(*Overlay) bool) bool {
	nextItems, liveChanged := filterOverlaySlice(s.items, drop)
	if liveChanged {
		s.items = nextItems
	}
	nextUndo, undoChanged := pruneSnapshotStack(s.undoStack, drop, s.items)
	nextRedo, redoChanged := pruneSnapshotStack(s.redoStack, drop, s.items)
	s.undoStack = nextUndo
	s.redoStack = nextRedo
	s.rebuildHistoryAccounting()
	if liveChanged {
		s.changed()
	}
	s.trimHistory()
	return liveChanged || undoChanged || redoChanged
}

func filterOverlaySlice(in []*Overlay, drop func(*Overlay) bool) ([]*Overlay, bool) {
	if len(in) == 0 {
		return nil, false
	}
	changed := false
	for _, ov := range in {
		if drop(ov) {
			changed = true
			break
		}
	}
	if !changed {
		return in, false
	}
	out := make([]*Overlay, 0, len(in))
	for _, ov := range in {
		if !drop(ov) {
			out = append(out, ov)
		}
	}
	if len(out) == 0 {
		return nil, true
	}
	return out, true
}

func pruneSnapshotStack(stack [][]*Overlay, drop func(*Overlay) bool, current []*Overlay) ([][]*Overlay, bool) {
	if len(stack) == 0 {
		return stack, false
	}
	changed := false
	out := make([][]*Overlay, 0, len(stack))
	for _, snap := range stack {
		filtered, c := filterOverlaySlice(snap, drop)
		if c {
			changed = true
		}
		if len(out) > 0 && slices.Equal(out[len(out)-1], filtered) {
			changed = true
			continue
		}
		out = append(out, filtered)
	}
	for len(out) > 0 && slices.Equal(out[len(out)-1], current) {
		out = out[:len(out)-1]
		changed = true
	}
	return out, changed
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

func (s *OverlayStore) validateRestore(
	doc OverlayDocument,
	expectedSymbol string,
	reg *Registry,
	hasPaneAxis func(scene.PaneID, scene.AxisID) bool,
) ([]*Overlay, error) {
	if doc.Version != OverlayDocumentVersion || doc.Overlays == nil {
		return nil, ErrInvalidDocument
	}
	if expectedSymbol != "" && doc.Symbol != "" && doc.Symbol != expectedSymbol {
		return nil, ErrInvalidDocument
	}
	if len(doc.Overlays) > MaxOverlays {
		return nil, ErrInvalidDocument
	}
	validated := make([]*Overlay, 0, len(doc.Overlays))
	seen := make(map[string]struct{}, len(doc.Overlays))
	for _, raw := range doc.Overlays {
		clean, err := ValidateOverlay(raw, reg, hasPaneAxis)
		if err != nil {
			return nil, ErrInvalidDocument
		}
		if _, dup := seen[clean.ID]; dup {
			return nil, ErrInvalidDocument
		}
		seen[clean.ID] = struct{}{}
		validated = append(validated, &clean)
	}
	return validated, nil
}

func (s *OverlayStore) commitRestore(validated []*Overlay) {
	if len(s.items) == 0 && len(validated) == 0 {
		return
	}
	old := s.items
	s.items = validated
	s.pushSnapshot(old)
}

// Restore atomically validates doc (strictly requiring Version: 2) and replaces stored overlays,
// recording the replacement as one undoable step (empty-over-empty is an idempotent no-op).
func (s *OverlayStore) Restore(
	doc OverlayDocument,
	expectedSymbol string,
	reg *Registry,
	hasPaneAxis func(scene.PaneID, scene.AxisID) bool,
) error {
	validated, err := s.validateRestore(doc, expectedSymbol, reg, hasPaneAxis)
	if err != nil {
		return err
	}
	s.commitRestore(validated)
	return nil
}
