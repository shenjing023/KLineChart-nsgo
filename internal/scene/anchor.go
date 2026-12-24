package scene

import (
	"errors"
	"math"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
)

// MaxOffsetBars caps future whitespace offsets to prevent coordinate overflow
// from malformed overlay documents.
const MaxOffsetBars = 10_000

// ErrInvalidAnchor reports an invalid hybrid data anchor.
var ErrInvalidAnchor = errors.New("invalid anchor")

// Anchor persists a data coordinate supporting future whitespace via OffsetBars >= 0.
// Pane and Axis belong to the owning Overlay to avoid cross-axis ambiguity.
type Anchor struct {
	Timestamp  int64   `json:"timestamp"`
	OffsetBars int     `json:"offsetBars,omitempty"`
	Value      float64 `json:"value"`
}

// ValidateAnchor enforces finite bounded Value and 0 <= OffsetBars <= MaxOffsetBars.
func ValidateAnchor(a Anchor) error {
	if !data.Finite(a.Value) || math.Abs(a.Value) > data.MaxMagnitude {
		return ErrInvalidAnchor
	}
	if a.OffsetBars < 0 || a.OffsetBars > MaxOffsetBars {
		return ErrInvalidAnchor
	}
	return nil
}

// ResolveAnchor resolves a read-only ordinal bar index without mutating a.
// When a.Timestamp is found exactly, it returns (baseIdx + OffsetBars, true, true).
// When exact match is absent:
//   - If OffsetBars == 0 and Timestamp lies within [firstTS, lastTS], falls back
//     to FloorIndex with exact=false, ok=true.
//   - Otherwise (unloaded history before firstTS or non-exact future offset) returns ok=false.
func ResolveAnchor(store *data.Store, a Anchor) (idx int, exact, ok bool) {
	if store == nil || store.Len() == 0 {
		return -1, false, false
	}
	if err := ValidateAnchor(a); err != nil {
		return -1, false, false
	}
	floorIdx, found := store.FloorIndex(a.Timestamp)
	if !found {
		return -1, false, false
	}
	if store.Timestamp(floorIdx) == a.Timestamp {
		return floorIdx + a.OffsetBars, true, true
	}
	if a.OffsetBars > 0 || a.Timestamp > store.Timestamp(store.Len()-1) {
		return -1, false, false
	}
	return floorIdx, false, true
}

// NormalizeAnchor converts an ordinal bar slot (real or future whitespace) and
// value into a canonical Anchor. Slots inside [0, store.Len()) produce OffsetBars == 0;
// slots >= store.Len() anchor to the latest bar with positive OffsetBars.
func NormalizeAnchor(store *data.Store, slot int, value float64) (Anchor, bool) {
	if store == nil || store.Len() == 0 || slot < 0 {
		return Anchor{}, false
	}
	n := store.Len()
	var a Anchor
	if slot < n {
		a = Anchor{Timestamp: store.Timestamp(slot), OffsetBars: 0, Value: value}
	} else {
		a = Anchor{Timestamp: store.Timestamp(n - 1), OffsetBars: slot - (n - 1), Value: value}
	}
	if err := ValidateAnchor(a); err != nil {
		return Anchor{}, false
	}
	return a, true
}
