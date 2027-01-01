package klinechart

import (
	"slices"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

// CursorSource identifies the owner of a crosshair.
type CursorSource uint8

// Cursor source kinds.
const (
	CursorPointer CursorSource = iota
	CursorProgram
	CursorLinked
)

// CrosshairSnapshot is a fixed-size-by-field value, never an alias to chart storage.
// ValueValid distinguishes an axis reading from a time-only cursor.
type CrosshairSnapshot struct {
	Series                                 Series
	Generation                             uint64
	OpenTimeMS, SourceStartMS, SourceEndMS int64
	Index                                  int
	Bar                                    Bar
	Pane                                   PaneID
	Axis                                   AxisID
	X, Y, Value                            float64
	ValueValid                             bool
	Source                                 CursorSource
}

// BarClick is the committed pointer snapshot at release.
type BarClick = CrosshairSnapshot

// BarAt reads the current row by ordinal. Do not retain ordinals across a prepend.
func (c *Chart) BarAt(i int) (Bar, bool) {
	if i < 0 || i >= c.store.Len() {
		return Bar{}, false
	}
	return c.store.Bar(i), true
}

// BarAtTime reads exactly one bar by opening timestamp.
func (c *Chart) BarAtTime(ts int64) (Bar, bool) {
	i, ok := c.store.Index(ts)
	if !ok {
		return Bar{}, false
	}
	return c.BarAt(i)
}

// Crosshair subscribes to cursor changes. A linked bar outside the current view
// is still available via SyncedTimestamp, but has no visible cursor snapshot.
func (c *Chart) Crosshair() (CrosshairSnapshot, bool) { c.cursorRev.Get(); return c.readCursor() }
func (c *Chart) readCursor() (CrosshairSnapshot, bool) {
	cur := c.cursor
	f := c.frame.Snapshot()
	if !cur.Shown || f.Layout == nil {
		return CrosshairSnapshot{}, false
	}
	b, ok := c.BarAt(cur.Index)
	if !ok {
		return CrosshairSnapshot{}, false
	}
	v := f.Layout.Time.Visible()
	if cur.Index < v.From || cur.Index >= v.To {
		return CrosshairSnapshot{}, false
	}
	x := f.Layout.Time.Center(cur.Index)
	if (cur.Remote || c.program.active) && (x < 0 || x >= f.Layout.PlotWidth) {
		return CrosshairSnapshot{}, false
	}
	s := CrosshairSnapshot{Series: c.series, Generation: c.generation, Bar: b, OpenTimeMS: b.Timestamp, Index: cur.Index, Pane: cur.Pane, Axis: cur.Axis, X: cur.X, Y: cur.Y, Source: CursorPointer}
	if cur.Remote {
		s.Source = CursorLinked
		s.X = x + f.Layout.PlotLeft
		s.SourceStartMS, s.SourceEndMS = c.sync.syncedTS, c.sync.syncedEndTS
		return s, true
	}
	if c.program.active {
		s.Source = CursorProgram
		s.Value = c.program.target.Value
		s.ValueValid = !cur.TimeOnly
		return s, true
	}
	if f.Scales == nil {
		return s, true
	}
	pane, ok := f.Layout.PaneByID(cur.Pane)
	if !ok {
		return CrosshairSnapshot{}, false
	}
	if s.Axis == "" {
		s.Axis = DefaultAxis
		if _, _, found := pane.AxisRect(DefaultAxis); !found && len(pane.Axes) > 0 {
			s.Axis = pane.Axes[0].Spec.ID
		}
	}
	top, bot, ok := pane.AxisRect(s.Axis)
	sc, found := f.Scales.Scales[scene.AxisKey{Pane: cur.Pane, Axis: s.Axis}]
	if ok && found && bot > top && cur.Y >= top && cur.Y <= bot {
		s.Value = sc.ValueAt(cur.Y, top, bot)
		s.ValueValid = data.Finite(s.Value)
	}
	return s, true
}

// ViewportSnapshot is the subscribable horizontal navigation state.
type ViewportSnapshot struct {
	Range                           Range
	Space, Left, Width, RightOffset float64
	Following, FitAll               bool
}

func (c *Chart) viewportSnapshot() ViewportSnapshot {
	p := c.vp.Projection(c.vp.Width())
	v := ViewportSnapshot{Range: p.Visible(), Space: c.vp.Space(), Width: c.vp.Width(), RightOffset: c.vp.RightOffset(), Following: c.vp.Following(), FitAll: c.vp.FitAll()}
	if v.Space > 0 {
		v.Left = p.U(0)
	}
	return v
}

// ViewportState changes only when at least one returned field changes.
func (c *Chart) ViewportState() ViewportSnapshot { return c.viewportState.Get() }

type barListener struct{ fn func(BarClick) }

// OnBarClick registers a committed local click. The cancel function is idempotent.
// Enqueue chart writes with Scope.Post and recheck the snapshot generation.
func (c *Chart) OnBarClick(fn func(BarClick)) func() {
	if fn == nil || c.sync.disposed {
		return func() {}
	}
	l := &barListener{fn}
	c.listeners = append(c.listeners, l)
	return func() {
		if l.fn != nil {
			l.fn = nil
			if c.dispatchDepth == 0 {
				c.compactListeners()
			}
		}
	}
}
func (c *Chart) compactListeners() {
	c.listeners = slices.DeleteFunc(c.listeners, func(l *barListener) bool { return l.fn == nil })
}
func (c *Chart) dispatchBarClick() {
	if len(c.listeners) == 0 {
		return
	}
	e, ok := c.readCursor()
	if !ok {
		return
	}
	c.dispatchDepth++
	defer func() {
		c.dispatchDepth--
		if c.dispatchDepth == 0 {
			c.compactListeners()
		}
	}()
	for _, l := range c.listeners {
		if l.fn != nil {
			l.fn(e)
		}
	}
}
