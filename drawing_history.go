package klinechart

const maxDrawingHistory = 100

type drawingSnapshot struct {
	items    []Drawing
	selected string
}

func cloneDrawings(items []Drawing) []Drawing {
	if len(items) == 0 {
		return nil
	}
	out := make([]Drawing, len(items))
	for i, d := range items {
		out[i] = cloneDrawing(d)
	}
	return out
}

func dataPointPtrEqual(a, b *DataPoint) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func drawingEqual(a, b Drawing) bool {
	return a.ID == b.ID &&
		a.Kind == b.Kind &&
		a.Start == b.Start &&
		dataPointPtrEqual(a.End, b.End) &&
		dataPointPtrEqual(a.Third, b.Third) &&
		a.Text == b.Text &&
		drawingStyleEqual(a.Style, b.Style)
}

func drawingsEqual(a, b []Drawing) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !drawingEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func (c *Chart) captureDrawingSnapshot() drawingSnapshot {
	return drawingSnapshot{
		items:    cloneDrawings(c.drawing.items),
		selected: c.drawing.selected,
	}
}

func (c *Chart) pushDrawingHistory(snap drawingSnapshot) {
	s := &c.drawing
	s.undoStack = append(s.undoStack, snap)
	if len(s.undoStack) > maxDrawingHistory {
		copy(s.undoStack, s.undoStack[len(s.undoStack)-maxDrawingHistory:])
		s.undoStack = s.undoStack[:maxDrawingHistory]
	}
	s.redoStack = nil
}

func (c *Chart) recordDrawingHistory() {
	c.pushDrawingHistory(c.captureDrawingSnapshot())
}

func (c *Chart) clearDrawingHistory() {
	c.drawing.undoStack = nil
	c.drawing.redoStack = nil
}

// cancelDrawingEdit drops every uncommitted drawing edit. An active drag first
// restores its original geometry; selection and history stay untouched.
func (c *Chart) cancelDrawingEdit() bool {
	s := &c.drawing
	if s.tool == "" && s.start == nil && s.second == nil && s.draft == nil && s.drag == nil && s.pendingText == "" && c.magnetSnap == nil {
		return false
	}
	if s.drag != nil && s.drag.active {
		if i := c.drawingIndex(s.drag.orig.ID); i >= 0 {
			s.items[i] = cloneDrawing(s.drag.orig)
		}
	}
	s.tool, s.start, s.second, s.draft, s.drag, s.pendingText = "", nil, nil, nil, nil, ""
	c.magnetSnap = nil
	return true
}

// CanUndoDrawing reports whether at least one drawing edit can be undone.
func (c *Chart) CanUndoDrawing() bool {
	c.drawing.revision.Get()
	return len(c.drawing.undoStack) > 0
}

// CanRedoDrawing reports whether at least one undone drawing edit can be redone.
func (c *Chart) CanRedoDrawing() bool {
	c.drawing.revision.Get()
	return len(c.drawing.redoStack) > 0
}

// UndoDrawing reverts the most recent drawing mutation (including style, lock,
// hide, drag, add, remove, or restore). Any in-progress draft or drag is
// cancelled first, and UndoDrawing is not blocked by Locked drawings.
func (c *Chart) UndoDrawing() bool {
	s := &c.drawing
	if len(s.undoStack) == 0 {
		return false
	}
	c.cancelDrawingEdit()
	current := c.captureDrawingSnapshot()
	prev := s.undoStack[len(s.undoStack)-1]
	s.undoStack = s.undoStack[:len(s.undoStack)-1]

	s.redoStack = append(s.redoStack, current)
	if len(s.redoStack) > maxDrawingHistory {
		copy(s.redoStack, s.redoStack[len(s.redoStack)-maxDrawingHistory:])
		s.redoStack = s.redoStack[:maxDrawingHistory]
	}

	s.items = cloneDrawings(prev.items)
	s.selected = prev.selected
	s.textBoxes = nil
	s.touch()
	return true
}

// RedoDrawing reapplies the most recently undone drawing mutation.
func (c *Chart) RedoDrawing() bool {
	s := &c.drawing
	if len(s.redoStack) == 0 {
		return false
	}
	c.cancelDrawingEdit()
	current := c.captureDrawingSnapshot()
	next := s.redoStack[len(s.redoStack)-1]
	s.redoStack = s.redoStack[:len(s.redoStack)-1]

	s.undoStack = append(s.undoStack, current)
	if len(s.undoStack) > maxDrawingHistory {
		copy(s.undoStack, s.undoStack[len(s.undoStack)-maxDrawingHistory:])
		s.undoStack = s.undoStack[:maxDrawingHistory]
	}

	s.items = cloneDrawings(next.items)
	s.selected = next.selected
	s.textBoxes = nil
	s.touch()
	return true
}

func pruneSnapshotForPane(snap drawingSnapshot, id PaneID) drawingSnapshot {
	if len(snap.items) == 0 {
		return snap
	}
	kept := make([]Drawing, 0, len(snap.items))
	selectedKept := false
	for _, d := range snap.items {
		if d.Start.Pane == id {
			continue
		}
		kept = append(kept, d)
		if d.ID == snap.selected {
			selectedKept = true
		}
	}
	if !selectedKept {
		snap.selected = ""
	}
	if len(kept) == 0 {
		snap.items = nil
	} else {
		snap.items = kept
	}
	return snap
}

func dedupeHistoryStack(stack []drawingSnapshot, current []Drawing) []drawingSnapshot {
	if len(stack) == 0 {
		return nil
	}
	out := stack[:0]
	for _, snap := range stack {
		if len(out) > 0 && drawingsEqual(out[len(out)-1].items, snap.items) {
			continue
		}
		out = append(out, snap)
	}
	for len(out) > 0 && drawingsEqual(out[len(out)-1].items, current) {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (c *Chart) pruneDrawingHistoryForPane(id PaneID) {
	s := &c.drawing
	if len(s.undoStack) == 0 && len(s.redoStack) == 0 {
		return
	}
	for i := range s.undoStack {
		s.undoStack[i] = pruneSnapshotForPane(s.undoStack[i], id)
	}
	for i := range s.redoStack {
		s.redoStack[i] = pruneSnapshotForPane(s.redoStack[i], id)
	}
	s.undoStack = dedupeHistoryStack(s.undoStack, s.items)
	s.redoStack = dedupeHistoryStack(s.redoStack, s.items)
	s.touch()
}
