package klinechart

import (
	"cmp"
	"errors"
	"slices"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
)

// MarkerPosition controls where a BarMarker anchors relative to its bar.
type MarkerPosition string

// Marker positions relative to the anchored bar.
const (
	MarkerAboveBar MarkerPosition = "above"
	MarkerBelowBar MarkerPosition = "below"
	MarkerInBar    MarkerPosition = "in"
)

// MarkerShape controls the glyph drawn for a BarMarker.
type MarkerShape string

// Marker glyph shapes.
const (
	MarkerText      MarkerShape = "text"
	MarkerArrowUp   MarkerShape = "arrow-up"
	MarkerArrowDown MarkerShape = "arrow-down"
	MarkerCircle    MarkerShape = "circle"
	MarkerSquare    MarkerShape = "square"
)

// BarMarker describes an event or signal marker anchored to an exact bar timestamp.
type BarMarker struct {
	ID        string
	Pane      PaneID
	Timestamp int64
	Position  MarkerPosition
	Shape     MarkerShape
	Text      string
	Color     core.Color
	TextColor core.Color
}

// ErrMarker reports an invalid bar marker or an exceeded marker limit.
var ErrMarker = errors.New("invalid bar marker")

const maxBarMarkers = 4096

type markerState struct {
	revision *core.Signal[uint64]
	items    []BarMarker
}

func (s *markerState) touch() {
	s.revision.Update(func(n uint64) uint64 { return n + 1 })
}

func (s *markerState) clear() {
	if len(s.items) == 0 {
		return
	}
	s.items = nil
	s.touch()
}

func hasControlRune(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func validMarkerPosition(p MarkerPosition) bool {
	return p == MarkerAboveBar || p == MarkerBelowBar || p == MarkerInBar
}

func validMarkerShape(s MarkerShape) bool {
	return s == MarkerText || s == MarkerArrowUp || s == MarkerArrowDown || s == MarkerCircle || s == MarkerSquare
}

// SetMarkers atomically validates and replaces all bar markers (up to 4096).
// On error, existing markers remain unchanged.
func (c *Chart) SetMarkers(markers []BarMarker) error {
	if len(markers) > maxBarMarkers {
		return ErrMarker
	}
	if len(markers) == 0 {
		c.ClearMarkers()
		return nil
	}
	next := make([]BarMarker, len(markers))
	for i, m := range markers {
		if m.Pane == "" {
			m.Pane = PricePane
		}
		if m.Position == "" {
			m.Position = MarkerAboveBar
		}
		if m.Shape == "" {
			m.Shape = MarkerText
		}
		if !c.hasPane(m.Pane) || !validMarkerPosition(m.Position) || !validMarkerShape(m.Shape) ||
			len(m.ID) > 64 || hasControlRune(m.ID) ||
			utf8.RuneCountInString(m.Text) > 24 || hasControlRune(m.Text) {
			return ErrMarker
		}
		next[i] = m
	}
	slices.SortStableFunc(next, func(a, b BarMarker) int {
		return cmp.Compare(a.Timestamp, b.Timestamp)
	})
	c.markers.items = next
	c.markers.touch()
	return nil
}

// ClearMarkers removes all bar markers and unmounts the idle marker layer.
func (c *Chart) ClearMarkers() {
	c.markers.clear()
}

// Markers returns a caller-owned copy of the current bar markers sorted by Timestamp.
func (c *Chart) Markers() []BarMarker {
	c.markers.revision.Get()
	if len(c.markers.items) == 0 {
		return nil
	}
	return slices.Clone(c.markers.items)
}

func (c *Chart) pruneMarkersForPane(pane PaneID) {
	if len(c.markers.items) == 0 {
		return
	}
	n := 0
	for _, m := range c.markers.items {
		if m.Pane != pane {
			c.markers.items[n] = m
			n++
		}
	}
	if n == len(c.markers.items) {
		return
	}
	if n == 0 {
		c.markers.items = nil
	} else {
		c.markers.items = c.markers.items[:n]
	}
	c.markers.touch()
}
