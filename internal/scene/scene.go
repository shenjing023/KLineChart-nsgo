package scene

import (
	"errors"
	"math"
	"slices"

	"github.com/shenjing023/KLineChart-nsgo/internal/compute"
	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/model"
)

// Built-in pane and axis identifiers.
const (
	PricePane   = model.PricePane
	VolumePane  = model.VolumePane
	DefaultAxis = model.DefaultAxis
)

// Default layout constants.
const (
	DefaultPriceWeight  = 3.6
	DefaultVolumeWeight = 1.1
	DefaultExtraWeight  = 1.0
	PaneMinPrice        = 40.0
	PaneMinVolume       = 24.0
	PaneMinExtra        = 33.0
	PaneGap             = 10.0
	PaneHeaderReserve   = 22.0
	PaneBottomInset     = 4.0
	TopMargin           = 43.0
	BottomMargin        = 27.0
	MinChartWidth       = 136.0
	MinChartHeight      = 140.0
	MaxCustomPanes      = 8
)

var (
	// ErrPane reports invalid, duplicate, reserved, non-empty, or over-limit pane operations.
	ErrPane = errors.New("invalid pane operation")
	// ErrAxis reports invalid, duplicate, unknown, or referenced axis operations.
	ErrAxis = errors.New("invalid axis operation")
	// ErrSeries reports invalid, duplicate, or unknown series operations.
	ErrSeries = errors.New("invalid series operation")
)

// PaneID identifies a pane.
type PaneID = model.PaneID

// AxisID identifies a Y axis within a pane.
type AxisID = model.AxisID

// SeriesID identifies a visual series attached to a pane and axis.
type SeriesID = model.SeriesID

// AxisKey uniquely addresses one axis within a pane.
type AxisKey struct {
	Pane PaneID
	Axis AxisID
}

// AxisSide selects where an axis renders its gutter.
type AxisSide = model.AxisSide

const (
	// AxisRight places the Y axis on the right gutter.
	AxisRight = model.AxisRight
	// AxisLeft places the Y axis on the left gutter.
	AxisLeft = model.AxisLeft
	// AxisOverlay shares the pane with an independent vertical fraction and no gutter.
	AxisOverlay = model.AxisOverlay
)

// AlignMode selects how a comparison symbol maps timestamps onto the primary timeline.
type AlignMode = model.AlignMode

const (
	// AlignExact draws only exact timestamp matches; gaps produce NaN breaks.
	AlignExact = model.AlignExact
	// AlignFloor selects the latest secondary bar with timestamp <= primary timestamp.
	AlignFloor = model.AlignFloor
)

// SeriesKind identifies the visual representation of a series.
type SeriesKind uint8

const (
	// SeriesCandles draws filled/hollow OHLC candlesticks.
	SeriesCandles SeriesKind = iota
	// SeriesHollow draws hollow rising / filled falling candlesticks.
	SeriesHollow
	// SeriesOHLC draws OHLC tick bars.
	SeriesOHLC
	// SeriesLine draws a continuous line.
	SeriesLine
	// SeriesArea draws a line with area fill.
	SeriesArea
	// SeriesHistogram draws zero-anchored vertical bars.
	SeriesHistogram
	// SeriesDot draws discrete dot markers.
	SeriesDot
)

// SeriesSourceKind selects where a series reads data.
type SeriesSourceKind uint8

const (
	// SourcePrimaryOHLC reads the primary OHLC store.
	SourcePrimaryOHLC SeriesSourceKind = iota
	// SourcePrimaryVolume reads the primary volume column.
	SourcePrimaryVolume
	// SourceComputeNode reads a compute DAG node output column.
	SourceComputeNode
	// SourceCompareStore reads an external comparison data.Store.
	SourceCompareStore
)

// SeriesSource binds a series to its underlying data stream.
type SeriesSource struct {
	Kind   SeriesSourceKind
	Node   compute.NodeID
	Output int
	Store  *data.Store
}

// AxisSpec configures one Y axis inside a pane.
type AxisSpec struct {
	ID               AxisID
	Side             AxisSide
	Mode             ScaleMode
	PinZero          bool
	ManualScale      *Bounds
	Precision        int
	UnitSuffix       string
	TopMarginFrac    float64
	BottomMarginFrac float64
}

// PaneSpec configures one horizontal pane.
type PaneSpec struct {
	ID         PaneID
	Label      string
	Weight     float64
	MinHeight  float64
	Collapsed  bool
	HideLegend bool
	Axes       []AxisSpec
}

// SeriesSpec binds one visual series to a pane and axis.
type SeriesSpec struct {
	ID     SeriesID
	Pane   PaneID
	Axis   AxisID
	Kind   SeriesKind
	Source SeriesSource
	Align  AlignMode
	ZIndex int
	Hidden bool
}

// AxisLayout holds resolved vertical bounds of one axis inside its pane.
type AxisLayout struct {
	Spec   AxisSpec
	Top    float64
	Bottom float64
}

// PaneLayout holds resolved vertical bounds and axes of one visible pane.
type PaneLayout struct {
	ID         PaneID
	Label      string
	HideLegend bool
	Top        float64
	Bottom     float64
	Axes       []AxisLayout
}

// AxisRect returns the vertical bounds [Top, Bottom] for axisID inside p.
// An empty axisID resolves to DefaultAxis (falling back to p.Axes[0] when present);
// an explicit unknown axisID returns ok=false.
func (p PaneLayout) AxisRect(axisID AxisID) (top, bottom float64, ok bool) {
	explicit := axisID != ""
	if !explicit {
		axisID = DefaultAxis
	}
	for _, a := range p.Axes {
		if a.Spec.ID == axisID {
			return a.Top, a.Bottom, true
		}
	}
	if !explicit && len(p.Axes) > 0 {
		return p.Axes[0].Top, p.Axes[0].Bottom, true
	}
	return 0, 0, false
}

// LayoutSnapshot is an immutable laid-out multi-pane geometry with aligned dual-axis plot bounds.
type LayoutSnapshot struct {
	Width      float64
	Height     float64
	LeftAxisW  float64
	RightAxisW float64
	PlotLeft   float64
	PlotWidth  float64
	Time       Projection
	Panes      []PaneLayout
	Maximized  PaneID
}

// PlotRight returns the logical X right edge of the aligned plot area.
func (l LayoutSnapshot) PlotRight() float64 { return l.PlotLeft + l.PlotWidth }

// Top returns the top logical Y of the first visible pane.
func (l LayoutSnapshot) Top() float64 {
	if len(l.Panes) == 0 {
		return 0
	}
	return l.Panes[0].Top
}

// Bottom returns the bottom logical Y of the last visible pane.
func (l LayoutSnapshot) Bottom() float64 {
	if len(l.Panes) == 0 {
		return 0
	}
	return l.Panes[len(l.Panes)-1].Bottom
}

// PaneAt returns the visible pane covering logical y.
func (l LayoutSnapshot) PaneAt(y float64) (PaneLayout, bool) {
	for _, p := range l.Panes {
		if p.Bottom > p.Top && y >= p.Top && y < p.Bottom {
			return p, true
		}
	}
	return PaneLayout{}, false
}

// PaneByID returns the visible pane layout for id.
func (l LayoutSnapshot) PaneByID(id PaneID) (PaneLayout, bool) {
	for _, p := range l.Panes {
		if p.ID == id {
			return p, true
		}
	}
	return PaneLayout{}, false
}

// Model manages panes, axes, series, and unified multi-axis layout/scaling.
type Model struct {
	panes     []PaneSpec
	series    []SeriesSpec
	maximized PaneID

	// Reusable scratch buffers for ComputeScales to avoid per-commit slice allocations.
	lodCache  data.LODCache
	cmpCaches map[SeriesID]*AlignedLODCache
	cmpIdxBuf []int
}

// DefaultStockPreset builds the standard price + volume two-pane scene.
func DefaultStockPreset(priceDecimals int) *Model {
	prec := max(0, min(12, priceDecimals))
	return &Model{
		panes: []PaneSpec{
			{
				ID:        PricePane,
				Label:     "Price",
				Weight:    DefaultPriceWeight,
				MinHeight: PaneMinPrice,
				Axes: []AxisSpec{
					{ID: DefaultAxis, Side: AxisRight, Mode: ScaleLinear, Precision: prec},
				},
			},
			{
				ID:        VolumePane,
				Label:     "Volume",
				Weight:    DefaultVolumeWeight,
				MinHeight: PaneMinVolume,
				Axes: []AxisSpec{
					{ID: DefaultAxis, Side: AxisRight, Mode: ScaleLinear, PinZero: true, Precision: 0},
				},
			},
		},
		series: []SeriesSpec{
			{
				ID:     "primary-price",
				Pane:   PricePane,
				Axis:   DefaultAxis,
				Kind:   SeriesCandles,
				Source: SeriesSource{Kind: SourcePrimaryOHLC},
				ZIndex: 0,
			},
			{
				ID:     "primary-volume",
				Pane:   VolumePane,
				Axis:   DefaultAxis,
				Kind:   SeriesHistogram,
				Source: SeriesSource{Kind: SourcePrimaryVolume},
				ZIndex: 0,
			},
		},
	}
}

func validAxisSide(s AxisSide) bool {
	return s == AxisRight || s == AxisLeft || s == AxisOverlay
}

func validScaleMode(m ScaleMode) bool {
	return m == ScaleLinear || m == ScaleLog || m == ScalePercent
}

func validAlignMode(m AlignMode) bool {
	return m == AlignExact || m == AlignFloor
}

func validManualBounds(b Bounds, mode ScaleMode) bool {
	if !data.Finite(b.Low) || !data.Finite(b.High) || b.Low >= b.High {
		return false
	}
	if mode == ScaleLog {
		if b.Low <= 0 {
			return false
		}
		if math.Log10(b.High) <= math.Log10(b.Low) {
			return false
		}
	}
	return true
}

func sanitizeAxisSpec(a AxisSpec) (AxisSpec, error) {
	if a.ID == "" || !validAxisSide(a.Side) || !validScaleMode(a.Mode) {
		return AxisSpec{}, ErrAxis
	}
	if a.Precision < 0 {
		a.Precision = 0
	}
	if a.Precision > 12 {
		a.Precision = 12
	}
	if a.ManualScale != nil {
		b := *a.ManualScale
		if !validManualBounds(b, a.Mode) {
			return AxisSpec{}, ErrAxis
		}
		a.ManualScale = &b
	}
	if a.Side == AxisOverlay {
		if a.TopMarginFrac == 0 && a.BottomMarginFrac == 0 {
			a.TopMarginFrac = 0.80
		}
		if !data.Finite(a.TopMarginFrac) || !data.Finite(a.BottomMarginFrac) ||
			a.TopMarginFrac < 0 || a.BottomMarginFrac < 0 || a.TopMarginFrac+a.BottomMarginFrac >= 1 {
			return AxisSpec{}, ErrAxis
		}
	}
	return a, nil
}

func (m *Model) paneIdx(id PaneID) int {
	for i := range m.panes {
		if m.panes[i].ID == id {
			return i
		}
	}
	return -1
}

func (m *Model) axisIdx(paneIndex int, axisID AxisID) int {
	axes := m.panes[paneIndex].Axes
	for i := range axes {
		if axes[i].ID == axisID {
			return i
		}
	}
	return -1
}

// AddPane appends a custom pane (up to MaxCustomPanes beyond price/volume).
func (m *Model) AddPane(spec PaneSpec) error {
	if spec.ID == "" || spec.ID == PricePane || spec.ID == VolumePane || m.paneIdx(spec.ID) >= 0 {
		return ErrPane
	}
	customCount := 0
	for _, p := range m.panes {
		if p.ID != PricePane && p.ID != VolumePane {
			customCount++
		}
	}
	if customCount >= MaxCustomPanes {
		return ErrPane
	}
	if !data.Finite(spec.Weight) || spec.Weight <= 0 {
		spec.Weight = DefaultExtraWeight
	}
	if !data.Finite(spec.MinHeight) || spec.MinHeight <= 0 {
		spec.MinHeight = PaneMinExtra
	}
	if len(spec.Axes) == 0 {
		spec.Axes = []AxisSpec{{ID: DefaultAxis, Side: AxisRight, Mode: ScaleLinear, Precision: 2}}
	} else {
		axes := make([]AxisSpec, len(spec.Axes))
		seen := make(map[AxisID]bool, len(spec.Axes))
		for i, a := range spec.Axes {
			clean, err := sanitizeAxisSpec(a)
			if err != nil || seen[clean.ID] {
				return ErrAxis
			}
			seen[clean.ID] = true
			axes[i] = clean
		}
		spec.Axes = axes
	}
	m.panes = append(m.panes, spec)
	return nil
}

// RemovePane removes an empty custom pane.
func (m *Model) RemovePane(id PaneID) error {
	if id == PricePane || id == VolumePane {
		return ErrPane
	}
	idx := m.paneIdx(id)
	if idx < 0 {
		return ErrPane
	}
	for _, s := range m.series {
		if s.Pane == id {
			return ErrPane
		}
	}
	m.panes = append(m.panes[:idx], m.panes[idx+1:]...)
	if m.maximized == id {
		m.maximized = ""
	}
	return nil
}

// SetPaneWeight updates the layout weight of pane id.
func (m *Model) SetPaneWeight(id PaneID, weight float64) error {
	idx := m.paneIdx(id)
	if idx < 0 || !data.Finite(weight) || weight <= 0 {
		return ErrPane
	}
	m.panes[idx].Weight = weight
	return nil
}

// SetPaneCollapsed toggles collapsed state (PricePane cannot be collapsed).
func (m *Model) SetPaneCollapsed(id PaneID, collapsed bool) error {
	if id == PricePane && collapsed {
		return ErrPane
	}
	idx := m.paneIdx(id)
	if idx < 0 {
		return ErrPane
	}
	m.panes[idx].Collapsed = collapsed
	return nil
}

// SetPaneLegendVisible toggles whether the built-in legend is rendered for pane id.
func (m *Model) SetPaneLegendVisible(id PaneID, visible bool) error {
	idx := m.paneIdx(id)
	if idx < 0 {
		return ErrPane
	}
	m.panes[idx].HideLegend = !visible
	return nil
}

// SetMaximizedPane maximizes pane id, or restores normal layout when id == "".
func (m *Model) SetMaximizedPane(id PaneID) error {
	if id != "" && m.paneIdx(id) < 0 {
		return ErrPane
	}
	m.maximized = id
	return nil
}

// MaximizedPane returns the maximized pane ID, or "".
func (m *Model) MaximizedPane() PaneID { return m.maximized }

// AddAxis adds an axis (e.g. AxisLeft or AxisOverlay) to an existing pane.
func (m *Model) AddAxis(pane PaneID, spec AxisSpec) error {
	pIdx := m.paneIdx(pane)
	if pIdx < 0 {
		return ErrPane
	}
	clean, err := sanitizeAxisSpec(spec)
	if err != nil {
		return err
	}
	if m.axisIdx(pIdx, clean.ID) >= 0 {
		return ErrAxis
	}
	m.panes[pIdx].Axes = append(m.panes[pIdx].Axes, clean)
	return nil
}

// RemoveAxis removes an unused non-default axis from pane.
func (m *Model) RemoveAxis(pane PaneID, axis AxisID) error {
	if axis == DefaultAxis {
		return ErrAxis
	}
	pIdx := m.paneIdx(pane)
	if pIdx < 0 {
		return ErrPane
	}
	aIdx := m.axisIdx(pIdx, axis)
	if aIdx < 0 {
		return ErrAxis
	}
	for _, s := range m.series {
		if s.Pane == pane && s.Axis == axis {
			return ErrAxis
		}
	}
	m.panes[pIdx].Axes = append(m.panes[pIdx].Axes[:aIdx], m.panes[pIdx].Axes[aIdx+1:]...)
	return nil
}

// SetAxisMode changes the scale mode of (pane, axis).
func (m *Model) SetAxisMode(pane PaneID, axis AxisID, mode ScaleMode) error {
	if !validScaleMode(mode) {
		return ErrAxis
	}
	pIdx := m.paneIdx(pane)
	if pIdx < 0 {
		return ErrPane
	}
	if axis == "" {
		axis = DefaultAxis
	}
	aIdx := m.axisIdx(pIdx, axis)
	if aIdx < 0 {
		return ErrAxis
	}
	m.panes[pIdx].Axes[aIdx].Mode = mode
	m.panes[pIdx].Axes[aIdx].ManualScale = nil
	return nil
}

// SetAxisManualScale pins an explicit scale range, or clears it when bounds == nil.
func (m *Model) SetAxisManualScale(pane PaneID, axis AxisID, bounds *Bounds) error {
	pIdx := m.paneIdx(pane)
	if pIdx < 0 {
		return ErrPane
	}
	if axis == "" {
		axis = DefaultAxis
	}
	aIdx := m.axisIdx(pIdx, axis)
	if aIdx < 0 {
		return ErrAxis
	}
	if bounds == nil {
		m.panes[pIdx].Axes[aIdx].ManualScale = nil
		return nil
	}
	b := *bounds
	if !validManualBounds(b, m.panes[pIdx].Axes[aIdx].Mode) {
		return ErrAxis
	}
	m.panes[pIdx].Axes[aIdx].ManualScale = &b
	return nil
}

// AddSeries attaches a series to an existing (pane, axis).
func (m *Model) AddSeries(spec SeriesSpec) error {
	if spec.ID == "" {
		return ErrSeries
	}
	if !validAlignMode(spec.Align) {
		return ErrSeries
	}
	for _, s := range m.series {
		if s.ID == spec.ID {
			return ErrSeries
		}
	}
	pIdx := m.paneIdx(spec.Pane)
	if pIdx < 0 {
		return ErrPane
	}
	if spec.Axis == "" {
		spec.Axis = DefaultAxis
	}
	if m.axisIdx(pIdx, spec.Axis) < 0 {
		return ErrAxis
	}
	m.series = append(m.series, spec)
	return nil
}

// RemoveSeries removes series id.
func (m *Model) RemoveSeries(id SeriesID) bool {
	delete(m.cmpCaches, id)
	for i := range m.series {
		if m.series[i].ID == id {
			m.series = slices.Delete(m.series, i, i+1)
			return true
		}
	}
	return false
}

// HasPaneAxis reports whether (pane, axis) exists without allocating defensive copies.
func (m *Model) HasPaneAxis(pane PaneID, axis AxisID) bool {
	pIdx := m.paneIdx(pane)
	if pIdx < 0 {
		return false
	}
	if axis == "" {
		axis = DefaultAxis
	}
	return m.axisIdx(pIdx, axis) >= 0
}

// HasCompareSeries reports whether id is registered as a comparison store series.
func (m *Model) HasCompareSeries(id SeriesID) bool {
	for _, s := range m.series {
		if s.ID == id && s.Source.Kind == SourceCompareStore {
			return true
		}
	}
	return false
}

// Panes returns a defensive copy of all configured panes.
func (m *Model) Panes() []PaneSpec {
	out := make([]PaneSpec, len(m.panes))
	for i, p := range m.panes {
		p.Axes = append([]AxisSpec(nil), p.Axes...)
		out[i] = p
	}
	return out
}

// Series returns a defensive copy of all configured series.
func (m *Model) Series() []SeriesSpec {
	return m.SeriesInto(nil)
}

// SeriesInto returns a defensive copy while reusing caller-owned storage.
func (m *Model) SeriesInto(dst []SeriesSpec) []SeriesSpec {
	if len(dst) > len(m.series) {
		clear(dst[len(m.series):])
	}
	return append(dst[:0], m.series...)
}

func axisGutterWidth(a AxisSpec) float64 {
	w := 70.0 + 5.0*float64(max(0, a.Precision-2))
	if len(a.UnitSuffix) > 0 {
		w += float64(len(a.UnitSuffix)) * 7.0
	}
	return w
}

func buildPaneAxes(spec PaneSpec, top, bottom float64) []AxisLayout {
	h := max(0, bottom-top)
	header := 0.0
	if h >= 60 {
		header = PaneHeaderReserve
	} else if h > 36 {
		header = min(PaneHeaderReserve, h-36)
	}
	botInset := 0.0
	if h-header >= 24 {
		botInset = PaneBottomInset
	}
	out := make([]AxisLayout, len(spec.Axes))
	for i, a := range spec.Axes {
		aTop, aBottom := top+header, bottom-botInset
		if a.Side == AxisOverlay {
			aTop = top + h*a.TopMarginFrac
			aBottom = bottom - h*a.BottomMarginFrac
		}
		out[i] = AxisLayout{Spec: a, Top: aTop, Bottom: aBottom}
	}
	return out
}

// Layout resolves multi-pane bounds and globally aligned left/right axis gutters.
func (m *Model) Layout(w, h float64, vp Viewport) LayoutSnapshot {
	if !data.Finite(w) || !data.Finite(h) || w < MinChartWidth || h < MinChartHeight {
		return LayoutSnapshot{}
	}

	visibleSpecs := m.selectVisiblePanes(h)
	if len(visibleSpecs) == 0 {
		return LayoutSnapshot{}
	}

	// Align all panes to the global maximum left and right gutter widths so
	// vertical crosshairs and shared time axes remain pixel-aligned across panes.
	leftW := 0.0
	rightW := 70.0
	for _, p := range visibleSpecs {
		for _, a := range p.Axes {
			switch a.Side {
			case AxisLeft:
				leftW = max(leftW, axisGutterWidth(a))
			case AxisRight:
				rightW = max(rightW, axisGutterWidth(a))
			case AxisOverlay:
			}
		}
	}
	plotW := max(0, w-leftW-rightW)
	if plotW <= 0 {
		return LayoutSnapshot{}
	}

	snap := LayoutSnapshot{
		Width:      w,
		Height:     h,
		LeftAxisW:  leftW,
		RightAxisW: rightW,
		PlotLeft:   leftW,
		PlotWidth:  plotW,
		Time:       vp.Projection(plotW),
		Maximized:  m.maximized,
	}

	top := TopMargin
	bottom := h - BottomMargin
	if bottom <= top {
		return LayoutSnapshot{}
	}

	if len(visibleSpecs) == 1 {
		p := visibleSpecs[0]
		snap.Panes = []PaneLayout{{
			ID:         p.ID,
			Label:      p.Label,
			HideLegend: p.HideLegend,
			Top:        top,
			Bottom:     bottom,
			Axes:       buildPaneAxes(p, top, bottom),
		}}
		return snap
	}

	fixed := float64(len(visibleSpecs)-1) * PaneGap
	totalWeight := 0.0
	for _, p := range visibleSpecs {
		fixed += p.MinHeight
		totalWeight += p.Weight
	}
	remaining := max(0, bottom-top-fixed)
	panes := make([]PaneLayout, 0, len(visibleSpecs))
	cursorY := top
	for i, p := range visibleSpecs {
		if i > 0 {
			cursorY += PaneGap
		}
		ph := p.MinHeight
		if totalWeight > 0 {
			ph += remaining * (p.Weight / totalWeight)
		}
		pBottom := cursorY + ph
		panes = append(panes, PaneLayout{
			ID:         p.ID,
			Label:      p.Label,
			HideLegend: p.HideLegend,
			Top:        cursorY,
			Bottom:     pBottom,
			Axes:       buildPaneAxes(p, cursorY, pBottom),
		})
		cursorY = pBottom
	}
	snap.Panes = panes
	return snap
}

func (m *Model) selectVisiblePanes(h float64) []PaneSpec {
	if m.maximized != "" {
		if idx := m.paneIdx(m.maximized); idx >= 0 {
			return []PaneSpec{m.panes[idx]}
		}
	}
	baseMin := TopMargin + BottomMargin + PaneMinPrice
	for _, p := range m.panes {
		if p.ID == VolumePane && !p.Collapsed {
			baseMin += PaneMinVolume + PaneGap
		}
	}
	extraStep := PaneMinExtra + PaneGap
	maxExtra := max(0, int((h-baseMin)/extraStep))
	out := make([]PaneSpec, 0, len(m.panes))
	extraUsed := 0
	for _, p := range m.panes {
		if p.Collapsed {
			continue
		}
		if p.ID != PricePane && p.ID != VolumePane {
			if extraUsed >= maxExtra {
				continue
			}
			extraUsed++
		}
		out = append(out, p)
	}
	return out
}

// LODBucketCount returns the bounded LOD bucket count for a logical plot width.
// Shared by ComputeScales and SeriesPass so volume/comparison scaling matches rendering.
func LODBucketCount(plotWidth float64) int {
	n := int(plotWidth / 3)
	if n < 160 {
		return 160
	}
	if n > 320 {
		return 320
	}
	return n
}

// ComputeScales computes vertical PriceScales for every visible axis using O(B)
// pyramid aggregation for primary bars/indicators and LOD-aware alignment for
// comparison stores.
func (m *Model) ComputeScales(primary *data.Store, eng *compute.Engine, layout LayoutSnapshot, visible Range) map[AxisKey]PriceScale {
	return m.ComputeScalesInto(primary, eng, layout, visible, nil)
}

// ComputeScalesInto writes into caller-owned scratch; a published Frame/PanSlab
// map must never be passed here because its snapshots must stay immutable.
func (m *Model) ComputeScalesInto(primary *data.Store, eng *compute.Engine, layout LayoutSnapshot, visible Range, result map[AxisKey]PriceScale) map[AxisKey]PriceScale {
	type accum struct {
		spec    AxisSpec
		low     float64
		high    float64
		base    float64
		hasBase bool
	}
	type entry struct {
		key AxisKey
		accum
	}
	var buf [16]entry
	acc := buf[:0]
	for _, p := range layout.Panes {
		for _, a := range p.Axes {
			acc = append(acc, entry{AxisKey{Pane: p.ID, Axis: a.Spec.ID}, accum{spec: a.Spec, low: math.Inf(1), high: math.Inf(-1)}})
		}
	}

	lodActive := layout.Time.LODActive() && visible.To > visible.From
	var primaryBuckets []data.OHLCVBucket
	if lodActive && primary != nil && primary.Len() > 0 {
		maxBuckets := LODBucketCount(layout.PlotWidth)
		primaryBuckets = m.lodCache.Query(primary, visible.From, visible.To, maxBuckets)
	} else {
		m.lodCache.Clear()
	}

	// Price and volume share the same OHLCV pyramid query. Resolve it once,
	// lazily, so manual axes and LOD volume-only layouts do not incur it.
	var primaryAgg data.RangeSummary
	primaryAggReady := false
	readPrimaryAgg := func() data.RangeSummary {
		if !primaryAggReady {
			primaryAgg = primary.RangeAgg(visible.From, visible.To)
			primaryAggReady = true
		}
		return primaryAgg
	}

	for _, s := range m.series {
		if s.Hidden {
			continue
		}
		key := AxisKey{Pane: s.Pane, Axis: s.Axis}
		var st *accum
		for i := range acc {
			if acc[i].key == key {
				st = &acc[i].accum
				break
			}
		}
		if st == nil {
			continue
		}
		manual := st.spec.ManualScale != nil
		switch s.Source.Kind {
		case SourcePrimaryOHLC:
			if primary != nil && visible.To > visible.From {
				if !st.hasBase {
					st.base = primary.Close(visible.From)
					st.hasBase = true
				}
				if !manual {
					sum := readPrimaryAgg()
					if sum.Valid {
						st.low = min(st.low, sum.MinLow)
						st.high = max(st.high, sum.MaxHigh)
					}
				}
			}
		case SourcePrimaryVolume:
			if !manual && primary != nil && visible.To > visible.From {
				if lodActive {
					for _, bk := range primaryBuckets {
						st.low = min(st.low, 0)
						st.high = max(st.high, bk.SumVolume)
					}
				} else {
					sum := readPrimaryAgg()
					if sum.Valid {
						st.low = min(st.low, 0)
						st.high = max(st.high, sum.MaxVolume)
					}
				}
			}
		case SourceComputeNode:
			if !manual && eng != nil && visible.To > visible.From {
				if out := eng.Output(s.Source.Node); out != nil {
					sum := out.RangeAgg(s.Source.Output, visible.From, visible.To)
					if sum.Valid {
						st.low = min(st.low, sum.Min)
						st.high = max(st.high, sum.Max)
					}
				}
			}
		case SourceCompareStore:
			if primary != nil && s.Source.Store != nil && visible.To > visible.From {
				if lodActive {
					aligned := AlignCached(&m.cmpCaches, s.ID, primary, s.Source.Store, primaryBuckets, s.Align)
					for _, bk := range aligned {
						if !bk.Valid {
							continue
						}
						if !st.hasBase {
							st.base = bk.Close
							st.hasBase = true
						}
						if !manual {
							st.low = min(st.low, bk.Low)
							st.high = max(st.high, bk.High)
						}
					}
				} else {
					m.cmpIdxBuf = AlignVisibleInto(primary, s.Source.Store, visible, s.Align, m.cmpIdxBuf)
					for _, secIdx := range m.cmpIdxBuf {
						if secIdx < 0 {
							continue
						}
						b := s.Source.Store.Bar(secIdx)
						if !st.hasBase {
							st.base = b.Close
							st.hasBase = true
						}
						if !manual {
							st.low = min(st.low, b.Low)
							st.high = max(st.high, b.High)
						}
					}
				}
			}
		}
	}

	if result == nil {
		result = make(map[AxisKey]PriceScale, len(acc))
	} else {
		clear(result)
	}
	for _, e := range acc {
		key, st := e.key, e.accum
		if st.spec.ManualScale != nil {
			result[key] = PriceScale{
				Low:  st.spec.ManualScale.Low,
				High: st.spec.ManualScale.High,
				Mode: st.spec.Mode,
				Base: st.base,
			}
			continue
		}
		lo, hi := PadBounds(st.low, st.high, st.spec.PinZero, st.spec.Precision)
		result[key] = PriceScale{
			Low:  lo,
			High: hi,
			Mode: st.spec.Mode,
			Base: st.base,
		}
	}
	return result
}
