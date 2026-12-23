package klinechart

import (
	"errors"
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// PaneID identifies a pane independently of its screen position.
type PaneID string

// Built-in panes present in every chart layout.
const (
	PricePane  PaneID = "price"
	VolumePane PaneID = "volume"
)

// ErrPane reports an invalid, duplicate, reserved, occupied, or unknown pane.
var ErrPane = errors.New("invalid, duplicate, reserved, occupied, or unknown pane")

// PaneOptions describes a pane appended under the built-in price and volume panes.
type PaneOptions struct {
	ID     PaneID
	Label  string
	Weight float64 // Zero defaults to one.
}

func (c *Chart) hasPane(id PaneID) bool {
	return id == PricePane || id == VolumePane || slices.ContainsFunc(c.panes, func(p PaneOptions) bool { return p.ID == id })
}

// AddPane appends an independent indicator pane. A layout must have at least
// 43 points per added pane beyond a base height of 144 points to display them all.
func (c *Chart) AddPane(options PaneOptions) error {
	if options.Weight == 0 {
		options.Weight = 1
	}
	if !validID(string(options.ID)) || !validLabel(options.Label) || c.hasPane(options.ID) ||
		!chartcore.Finite(options.Weight) || options.Weight < .1 || options.Weight > 10 || len(c.panes) >= 8 {
		return ErrPane
	}
	c.panes = append(c.panes, options)
	c.invalidate()
	return nil
}

// RemovePane removes an empty custom pane, preserving all other pane IDs.
func (c *Chart) RemovePane(id PaneID) error {
	if slices.ContainsFunc(c.indicators, func(in indicatorInstance) bool { return in.pane == id }) || c.overlayUsesPane(id) {
		return ErrPane
	}
	for i, p := range c.panes {
		if p.ID == id {
			c.panes = slices.Delete(c.panes, i, i+1)
			c.clearManualScale(id)
			delete(c.collapsed, id)
			if c.maximized == id {
				c.maximized = ""
			}
			c.pruneMarkersForPane(id)
			c.pruneDrawingHistoryForPane(id)
			if c.measure.start != nil && c.measure.start.Pane == id {
				c.CancelMeasure()
			}
			c.invalidate()
			return nil
		}
	}
	return ErrPane
}

// Panes lists the configured panes in top-to-bottom order. The returned
// slice belongs to the caller, including built-in panes.
func (c *Chart) Panes() []PaneOptions {
	c.revision.Get()
	return append([]PaneOptions{{ID: PricePane, Label: "Price"}, {ID: VolumePane, Label: "Volume"}}, c.panes...)
}

// SetHeight resizes the mounted component in logical points, preserving its X
// viewport under the same rules as a native window resize.
func (c *Chart) SetHeight(height float64) bool {
	if !chartcore.Finite(height) || height < 140 || height > 32768 || float64(c.options.Height) == height {
		return false
	}
	c.options.Height = core.Points(height)
	c.layoutRevision.Update(func(i uint64) uint64 { return i + 1 })
	return true
}

func paddedRange(low, high, precision float64) chartcore.PriceScale {
	if !chartcore.Finite(low) || !chartcore.Finite(high) {
		return chartcore.PriceScale{Low: 0, High: 1}
	}
	padding := (high - low) * .08
	if padding == 0 {
		padding = max(math.Abs(low)*.01, precision)
	}
	return chartcore.PriceScale{Low: low - padding, High: high + padding}
}

func (c *Chart) percentBaseFor(r Range) float64 {
	if c.priceScaleMode != ScalePercent {
		return 0
	}
	if tile := c.slide.Get(); tile != nil && tile.price.Mode == chartcore.ScaleModePercent && tile.price.Base > 0 {
		return tile.price.Base
	}
	if r.From < r.To && r.From >= 0 && r.From < c.data.Len() {
		if base := c.data.Bar(r.From).Close; base > 0 && chartcore.Finite(base) {
			return base
		}
	}
	return 0
}

const maxPaneScales = 9

type paneScaleEntry struct {
	id    PaneID
	scale chartcore.PriceScale
}

// paneScaleSet stores the special volume axis and up to eight custom pane axes
// by stable slot. Its zero value is empty, value copies isolate snapshots, and
// a slot holds a real zero scale distinct from an empty slot.
type paneScaleSet struct {
	n     int
	items [maxPaneScales]paneScaleEntry
}

func (s paneScaleSet) get(id PaneID) (chartcore.PriceScale, bool) {
	for i := 0; i < s.n; i++ {
		if s.items[i].id == id {
			return s.items[i].scale, true
		}
	}
	return chartcore.PriceScale{}, false
}

func (s *paneScaleSet) set(id PaneID, scale chartcore.PriceScale) {
	for i := 0; i < s.n; i++ {
		if s.items[i].id == id {
			s.items[i].scale = scale
			return
		}
	}
	if s.n < len(s.items) {
		s.items[s.n] = paneScaleEntry{id: id, scale: scale}
		s.n++
	}
}

func (s *paneScaleSet) remove(id PaneID) {
	for i := 0; i < s.n; i++ {
		if s.items[i].id == id {
			copy(s.items[i:s.n-1], s.items[i+1:s.n])
			s.n--
			s.items[s.n] = paneScaleEntry{}
			return
		}
	}
}

func indicatorExtents(in indicatorInstance, r Range) (low, high float64) {
	low, high = math.Inf(1), math.Inf(-1)
	for k, plot := range in.def.Plots {
		if plot.Kind == PlotHistogram {
			low, high = min(0, low), max(0, high)
		}
		for i := r.From; i < r.To; i++ {
			if v := in.series.Value(i, k); chartcore.Finite(v) {
				low, high = min(low, v), max(high, v)
			}
		}
	}
	return low, high
}

func (c *Chart) paneScales(g chartcore.Geometry, r Range) (chartcore.PriceScale, float64, paneScaleSet) {
	base, volume := chartcore.VisibleScales(&c.data, r, !c.hideDefaultAverages)
	precision := math.Pow10(-c.precision)
	percentBase := c.percentBaseFor(r)
	var raw paneScaleSet
	if len(c.indicators) > 0 {
		// Main-pane extrema merge into base directly: the fixed set keeps only
		// the signed volume axis and up to eight custom panes.
		mainLow, mainHigh := math.Inf(1), math.Inf(-1)
		for _, in := range c.indicators {
			if _, ok := g.Bounds(string(in.pane)); !ok {
				continue
			}
			low, high := indicatorExtents(in, r)
			if in.pane == PricePane {
				mainLow, mainHigh = min(mainLow, low), max(mainHigh, high)
				continue
			}
			cur, ok := raw.get(in.pane)
			if !ok {
				cur = chartcore.PriceScale{Low: low, High: high}
			} else {
				cur.Low, cur.High = min(cur.Low, low), max(cur.High, high)
			}
			raw.set(in.pane, cur)
		}
		if mainLow <= mainHigh {
			base = chartcore.PriceScale{Low: min(mainLow, base.Low), High: max(mainHigh, base.High)}
		}
		for _, p := range c.panes {
			if cur, ok := raw.get(p.ID); ok {
				raw.set(p.ID, paddedRange(cur.Low, cur.High, 1e-6))
			}
		}
		if cur, ok := raw.get(VolumePane); ok {
			if cur.Low >= 0 {
				volume = max(volume, cur.High)
				raw.remove(VolumePane)
			} else {
				raw.set(VolumePane, paddedRange(cur.Low, max(volume, cur.High), 1e-6))
			}
		}
	}
	// VWAP may depend on bars to the left of the viewport. Only its
	// visible values belong to the automatic scale (like a price indicator).
	// A user-defined manual price range must continue to clip overlays.
	if _, manual := c.manualScales[PricePane]; c.averagePriceLineVisible && !manual {
		c.vwap.ensure(&c.data, c.options.Timezone)
		low, high := c.vwap.visibleExtents(r)
		base.Low, base.High = min(base.Low, low), max(base.High, high)
	}
	price := paddedPriceRange(base.Low, base.High, precision, c.priceScaleMode, percentBase)
	if len(c.manualScales) > 0 {
		if ms, ok := c.manualScales[PricePane]; ok {
			price = ms
		}
		if ms, ok := c.manualScales[VolumePane]; ok {
			if ms.Low == 0 {
				volume = ms.High
				raw.remove(VolumePane)
			} else {
				raw.set(VolumePane, ms)
				volume = max(1e-9, math.Abs(ms.High))
			}
		}
		for _, p := range c.panes {
			if ms, ok := c.manualScales[p.ID]; ok {
				raw.set(p.ID, ms)
			}
		}
	}
	return visiblePaneScales(g, price, volume, raw)
}

// visiblePaneScales drops axes of panes that are not drawn in g so tail and
// slab comparisons only observe effective visible ranges.
func visiblePaneScales(g chartcore.Geometry, price chartcore.PriceScale, volume float64, scales paneScaleSet) (chartcore.PriceScale, float64, paneScaleSet) {
	if _, ok := g.Bounds(string(PricePane)); !ok {
		price = chartcore.PriceScale{}
	}
	if _, ok := g.Bounds(string(VolumePane)); !ok {
		volume = 0
		scales.remove(VolumePane)
	}
	n := 0
	for i := 0; i < scales.n; i++ {
		entry := scales.items[i]
		if _, ok := g.Bounds(string(entry.id)); ok {
			scales.items[n] = entry
			n++
		}
	}
	for i := n; i < scales.n; i++ {
		scales.items[i] = paneScaleEntry{}
	}
	scales.n = n
	return price, volume, scales
}

// PaneAutoScale reports whether pane currently auto-fits its vertical scale.
func (c *Chart) PaneAutoScale(pane PaneID) bool {
	c.revision.Get()
	if !c.hasPane(pane) {
		return false
	}
	_, manual := c.manualScales[pane]
	return !manual
}

// ResetPaneScale restores automatic vertical scaling for pane.
func (c *Chart) ResetPaneScale(pane PaneID) bool {
	if _, ok := c.manualScales[pane]; !ok {
		return false
	}
	delete(c.manualScales, pane)
	if c.axisDrag != nil && c.axisDrag.pane == pane {
		c.axisDrag = nil
	}
	c.invalidate()
	return true
}

// ResetAllPaneScales restores automatic vertical scaling for every pane.
func (c *Chart) ResetAllPaneScales() bool {
	if len(c.manualScales) == 0 {
		return false
	}
	c.clearAllManualScales()
	c.invalidate()
	return true
}

func (c *Chart) clearManualScale(pane PaneID) {
	delete(c.manualScales, pane)
	if c.axisDrag != nil && c.axisDrag.pane == pane {
		c.axisDrag = nil
	}
	if c.axisClick.pane == pane {
		c.axisClick = axisClickState{}
	}
}

func (c *Chart) clearAllManualScales() {
	clear(c.manualScales)
	c.axisDrag = nil
	c.axisClick = axisClickState{}
}

type axisDragState struct {
	pane      PaneID
	startY    float64
	orig      chartcore.PriceScale
	hadManual bool
	active    bool
}

type axisClickState struct {
	pane PaneID
	at   time.Time
	pos  PlotPoint
}

func (c *Chart) axisPaneAt(g chartcore.Geometry, size core.Size, p PlotPoint) (PaneID, chartcore.PaneBounds, bool) {
	if g.Width <= 0 || p.X < g.Width || p.X >= float64(size.Width) {
		return "", chartcore.PaneBounds{}, false
	}
	if b, ok := g.Bounds(string(PricePane)); ok && p.Y >= b.Top && p.Y <= b.Bottom {
		return PricePane, b, true
	}
	if b, ok := g.Bounds(string(VolumePane)); ok && p.Y >= b.Top && p.Y <= b.Bottom {
		return VolumePane, b, true
	}
	for _, extra := range g.Extra {
		if p.Y >= extra.Top && p.Y <= extra.Bottom {
			return PaneID(extra.ID), extra, true
		}
	}
	return "", chartcore.PaneBounds{}, false
}

func (c *Chart) prepareAxisDrag(p PlotPoint) bool {
	c.axisDrag = nil
	f := c.coordinateFrameFor(c.bounds)
	pane, _, ok := c.axisPaneAt(f.geometry, c.bounds, p)
	if !ok {
		return false
	}
	_, scale, ok := f.axis(pane)
	if !ok || !chartcore.Finite(scale.Low) || !chartcore.Finite(scale.High) || scale.High <= scale.Low {
		return false
	}
	_, hadManual := c.manualScales[pane]
	c.axisDrag = &axisDragState{
		pane:      pane,
		startY:    p.Y,
		orig:      scale,
		hadManual: hadManual,
	}
	return true
}

func scaleAxis(orig chartcore.PriceScale, pane PaneID, dy float64) (chartcore.PriceScale, bool) {
	if !chartcore.Finite(dy) || !chartcore.Finite(orig.Low) || !chartcore.Finite(orig.High) || orig.High <= orig.Low {
		return chartcore.PriceScale{}, false
	}
	factor := math.Exp(min(3, max(-3, dy/140)))
	if pane == VolumePane && orig.Low == 0 {
		high := min(1e18, max(1e-6, orig.High*factor))
		if !chartcore.Finite(high) || high <= 0 {
			return chartcore.PriceScale{}, false
		}
		return chartcore.PriceScale{Low: 0, High: high}, true
	}
	if orig.Mode == chartcore.ScaleModeLog && orig.Low > 0 && orig.High > orig.Low {
		logLow, logHigh := math.Log10(orig.Low), math.Log10(orig.High)
		mid := (logLow + logHigh) / 2
		half := min(15, max(1e-4, (logHigh-logLow)/2*factor))
		lo, hi := math.Pow(10, mid-half), math.Pow(10, mid+half)
		if lo > 0 && hi > lo && chartcore.Finite(lo) && chartcore.Finite(hi) {
			return chartcore.PriceScale{Low: lo, High: hi, Mode: chartcore.ScaleModeLog}, true
		}
		return chartcore.PriceScale{}, false
	}
	mid := (orig.Low + orig.High) / 2
	span := orig.High - orig.Low
	minHalf := max(1e-9, math.Abs(mid)*1e-7)
	maxHalf := max(1e12, span*1e4)
	half := min(maxHalf, max(minHalf, span/2*factor))
	lo, hi := mid-half, mid+half
	if !chartcore.Finite(lo) || !chartcore.Finite(hi) || hi <= lo {
		return chartcore.PriceScale{}, false
	}
	return chartcore.PriceScale{Low: lo, High: hi, Mode: orig.Mode, Base: orig.Base}, true
}

func (c *Chart) dragAxis(e core.PanEvent) bool {
	p := plotPoint(e.Position)
	if e.Phase == core.GestureBegan && c.axisDrag == nil {
		c.prepareAxisDrag(PlotPoint{p.X - float64(e.Translation.X), p.Y - float64(e.Translation.Y)})
	}
	d := c.axisDrag
	if d == nil {
		return false
	}
	switch e.Phase {
	case core.GestureBegan:
		d.active = true
	case core.GestureCancelled:
		if d.active {
			if d.hadManual {
				c.manualScales[d.pane] = d.orig
			} else {
				delete(c.manualScales, d.pane)
			}
			c.invalidate()
		}
		c.axisDrag = nil
		return true
	case core.GestureEnded:
		defer func() { c.axisDrag = nil }()
	default:
		// GestureChanged rescales the manual axis below.
	}
	if !d.active {
		return false
	}
	if next, ok := scaleAxis(d.orig, d.pane, p.Y-d.startY); ok {
		if c.manualScales == nil {
			c.manualScales = make(map[PaneID]chartcore.PriceScale)
		}
		c.manualScales[d.pane] = next
		c.invalidate()
	}
	return true
}

func (c *Chart) pressAxis(p PlotPoint, now time.Time) bool {
	c.axisDrag = nil
	pane, _, ok := c.axisPaneAt(c.geometry(c.bounds), c.bounds, p)
	if !ok {
		c.axisClick = axisClickState{}
		return false
	}
	const doubleClickWindow = 350 * time.Millisecond
	const doubleClickDist = 6.0
	if c.axisClick.pane == pane && !c.axisClick.at.IsZero() &&
		now.Sub(c.axisClick.at) <= doubleClickWindow &&
		math.Hypot(p.X-c.axisClick.pos.X, p.Y-c.axisClick.pos.Y) <= doubleClickDist {
		c.axisClick = axisClickState{}
		c.ResetPaneScale(pane)
		return true
	}
	c.axisClick = axisClickState{pane: pane, at: now, pos: p}
	return true
}

// PaneWeight returns the current layout weight for pane.
func (c *Chart) PaneWeight(pane PaneID) (float64, bool) {
	c.revision.Get()
	return c.paneWeightRaw(pane)
}

func (c *Chart) paneWeightRaw(pane PaneID) (float64, bool) {
	switch pane {
	case PricePane:
		if c.priceWeight <= 0 {
			return chartcore.DefaultPriceWeight, true
		}
		return c.priceWeight, true
	case VolumePane:
		if c.volumeWeight <= 0 {
			return chartcore.DefaultVolumeWeight, true
		}
		return c.volumeWeight, true
	default:
		for _, p := range c.panes {
			if p.ID == pane {
				return p.Weight, true
			}
		}
	}
	return 0, false
}

func (c *Chart) setPaneWeightRaw(pane PaneID, weight float64) bool {
	switch pane {
	case PricePane:
		c.priceWeight = weight
		return true
	case VolumePane:
		c.volumeWeight = weight
		return true
	default:
		for i := range c.panes {
			if c.panes[i].ID == pane {
				c.panes[i].Weight = weight
				return true
			}
		}
	}
	return false
}

// SetPaneWeight updates the relative height weight for pane in [0.1, 10].
func (c *Chart) SetPaneWeight(pane PaneID, weight float64) error {
	if !c.hasPane(pane) || !chartcore.Finite(weight) || weight < .1 || weight > 10 {
		return ErrPane
	}
	if cur, ok := c.paneWeightRaw(pane); ok && cur == weight {
		return nil
	}
	c.setPaneWeightRaw(pane, weight)
	c.invalidate()
	return nil
}

// PaneCollapsed reports whether pane is currently collapsed.
func (c *Chart) PaneCollapsed(pane PaneID) bool {
	c.revision.Get()
	return c.collapsed[pane]
}

// SetPaneCollapsed collapses or expands a non-price pane while preserving its
// indicators, drawings, and data.
func (c *Chart) SetPaneCollapsed(pane PaneID, collapsed bool) error {
	if !c.hasPane(pane) || (pane == PricePane && collapsed) {
		return ErrPane
	}
	if c.collapsed[pane] == collapsed {
		return nil
	}
	if collapsed {
		if c.collapsed == nil {
			c.collapsed = make(map[PaneID]bool)
		}
		c.collapsed[pane] = true
		if c.maximized == pane {
			c.maximized = ""
		}
	} else {
		delete(c.collapsed, pane)
	}
	c.invalidate()
	return nil
}

// MaximizedPane returns the maximized pane ID, or "" in multi-pane mode.
func (c *Chart) MaximizedPane() PaneID {
	c.revision.Get()
	return c.maximized
}

// SetMaximizedPane expands pane to fill the full plot height, or pass "" to
// restore the multi-pane layout.
func (c *Chart) SetMaximizedPane(pane PaneID) error {
	if pane != "" && !c.hasPane(pane) {
		return ErrPane
	}
	if c.maximized == pane {
		return nil
	}
	c.maximized = pane
	c.invalidate()
	return nil
}

type dividerGuideFrame struct {
	shown    bool
	y, width float64
}

type dividerDragState struct {
	upperID, lowerID                 PaneID
	startY                           float64
	origUpperBot                     float64
	upperNet, lowerNet               float64
	origUpperWeight, origLowerWeight float64
	active                           bool
}

func paneMinHeight(id PaneID) float64 {
	switch id {
	case PricePane:
		return chartcore.PaneMinPrice
	case VolumePane:
		return chartcore.PaneMinVolume
	default:
		return chartcore.PaneMinExtra
	}
}

func (c *Chart) dividerAt(g chartcore.Geometry, p PlotPoint) (upper, lower chartcore.PaneBounds, gapMid float64, ok bool) {
	if c.maximized != "" || g.Width <= 0 || p.X < 0 || p.X >= g.Width {
		return chartcore.PaneBounds{}, chartcore.PaneBounds{}, 0, false
	}
	vis := g.VisiblePanes()
	for i := 0; i < len(vis)-1; i++ {
		if p.Y >= vis[i].Bottom-2 && p.Y <= vis[i+1].Top+2 {
			return vis[i], vis[i+1], (vis[i].Bottom + vis[i+1].Top) / 2, true
		}
	}
	return chartcore.PaneBounds{}, chartcore.PaneBounds{}, 0, false
}

func (c *Chart) prepareDividerDrag(p PlotPoint) bool {
	c.dividerDrag = nil
	g := c.geometry(c.bounds)
	upper, lower, _, ok := c.dividerAt(g, p)
	if !ok {
		return false
	}
	uID, lID := PaneID(upper.ID), PaneID(lower.ID)
	uW, ok1 := c.paneWeightRaw(uID)
	lW, ok2 := c.paneWeightRaw(lID)
	if !ok1 || !ok2 {
		return false
	}
	c.dividerDrag = &dividerDragState{
		upperID:         uID,
		lowerID:         lID,
		startY:          p.Y,
		origUpperBot:    upper.Bottom,
		upperNet:        max(0, (upper.Bottom-upper.Top)-paneMinHeight(uID)),
		lowerNet:        max(0, (lower.Bottom-lower.Top)-paneMinHeight(lID)),
		origUpperWeight: uW,
		origLowerWeight: lW,
	}
	return true
}

func (c *Chart) dragDivider(e core.PanEvent) bool {
	p := plotPoint(e.Position)
	if e.Phase == core.GestureBegan && c.dividerDrag == nil {
		c.prepareDividerDrag(PlotPoint{p.X - float64(e.Translation.X), p.Y - float64(e.Translation.Y)})
	}
	d := c.dividerDrag
	if d == nil {
		return false
	}
	switch e.Phase {
	case core.GestureBegan:
		d.active = true
	case core.GestureCancelled:
		if d.active {
			c.setPaneWeightRaw(d.upperID, d.origUpperWeight)
			c.setPaneWeightRaw(d.lowerID, d.origLowerWeight)
			c.dividerGuide.Set(dividerGuideFrame{})
			c.invalidate()
		}
		c.dividerDrag = nil
		return true
	case core.GestureEnded:
		defer func() {
			c.dividerDrag = nil
			c.dividerGuide.Set(dividerGuideFrame{})
		}()
	default:
		// GestureChanged moves the divider guide below.
	}
	if !d.active {
		return false
	}
	dy := min(d.lowerNet, max(-d.upperNet, p.Y-d.startY))
	sumNet := d.upperNet + d.lowerNet
	sumW := d.origUpperWeight + d.origLowerWeight
	if sumNet > 0 && sumW > 0 {
		wMin := min(0.1, sumW/2)
		lo := max(wMin, sumW-10.0)
		hi := min(10.0, sumW-wMin)
		var newUpperW, newLowerW float64
		if lo <= hi {
			newUpperW = min(hi, max(lo, sumW*(d.upperNet+dy)/sumNet))
			newLowerW = sumW - newUpperW
		} else {
			newUpperW = min(10.0, max(wMin, sumW*(d.upperNet+dy)/sumNet))
			newLowerW = min(10.0, max(wMin, sumW-newUpperW))
		}
		c.setPaneWeightRaw(d.upperID, newUpperW)
		c.setPaneWeightRaw(d.lowerID, newLowerW)
	}
	g := c.geometry(c.bounds)
	if e.Phase != core.GestureEnded {
		guideY := d.origUpperBot + dy + chartcore.PaneGap/2
		if upperB, ok := g.Bounds(string(d.upperID)); ok {
			guideY = upperB.Bottom + chartcore.PaneGap/2
		}
		c.dividerGuide.Set(dividerGuideFrame{shown: true, y: guideY, width: g.Width})
	}
	c.invalidate()
	return true
}
