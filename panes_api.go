package klinechart

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

func mapSceneError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, scene.ErrSeries) {
		return errors.Join(ErrSeries, err)
	}
	return err
}

// Panes returns a defensive copy of all configured panes.
func (c *Chart) Panes() []PaneOptions {
	src := c.scene.Panes()
	out := make([]PaneOptions, len(src))
	for i, p := range src {
		out[i] = PaneOptions{ID: PaneID(p.ID), Label: p.Label, Weight: p.Weight}
	}
	return out
}

// PaneCollapsed reports whether pane id is currently collapsed.
func (c *Chart) PaneCollapsed(id PaneID) bool {
	for _, p := range c.scene.Panes() {
		if p.ID == scene.PaneID(id) {
			return p.Collapsed
		}
	}
	return false
}

// AddPane appends a custom sub-pane.
func (c *Chart) AddPane(opts PaneOptions) error {
	if err := c.scene.AddPane(scene.PaneSpec{
		ID:     scene.PaneID(opts.ID),
		Label:  opts.Label,
		Weight: opts.Weight,
	}); err != nil {
		return err
	}
	c.reconcile(gfx.DirtyLayout|gfx.DirtyScale, reconcileViewportWidth|reconcileClearPanSlab)
	return nil
}

// RemovePane removes a custom pane (rejecting panes still holding active data series)
// and cascade-prunes overlays, undo entries, selection, and markers referencing it.
func (c *Chart) RemovePane(id PaneID) error {
	if err := c.scene.RemovePane(scene.PaneID(id)); err != nil {
		return err
	}
	flags := reconcileViewportWidth | reconcileClearPanSlab
	if c.interact.Store().PrunePane(scene.PaneID(id)) {
		flags |= reconcileSelection | reconcileOverlayMeta
	}
	if len(c.markers) > 0 {
		kept := c.markers[:0]
		for _, m := range c.markers {
			if m.Pane != scene.PaneID(id) {
				kept = append(kept, m)
			}
		}
		c.markers = kept
	}
	c.reconcile(gfx.DirtyLayout|gfx.DirtyScale|gfx.DirtyDrawings|gfx.DirtyMarkers, flags)
	return nil
}

// SetPaneWeight updates the relative vertical layout weight of pane id.
func (c *Chart) SetPaneWeight(id PaneID, weight float64) error {
	if err := c.scene.SetPaneWeight(scene.PaneID(id), weight); err != nil {
		return err
	}
	c.reconcile(gfx.DirtyLayout, reconcileClearPanSlab)
	return nil
}

// SetPaneCollapsed collapses or expands pane id (PricePane cannot be collapsed).
func (c *Chart) SetPaneCollapsed(id PaneID, collapsed bool) error {
	if err := c.scene.SetPaneCollapsed(scene.PaneID(id), collapsed); err != nil {
		return err
	}
	c.reconcile(gfx.DirtyLayout|gfx.DirtyScale, reconcileViewportWidth|reconcileClearPanSlab)
	return nil
}

// SetMaximizedPane maximizes pane id (or restores normal multi-pane layout when id == "").
func (c *Chart) SetMaximizedPane(id PaneID) error {
	if err := c.scene.SetMaximizedPane(scene.PaneID(id)); err != nil {
		return err
	}
	c.reconcile(gfx.DirtyLayout|gfx.DirtyScale, reconcileViewportWidth|reconcileClearPanSlab)
	return nil
}

// MaximizedPane returns the currently maximized pane ID, or "".
func (c *Chart) MaximizedPane() PaneID {
	return PaneID(c.scene.MaximizedPane())
}

// AddAxis attaches an additional Y axis (AxisLeft or AxisOverlay) to an existing pane.
func (c *Chart) AddAxis(pane PaneID, opts AxisOptions) error {
	if err := c.scene.AddAxis(scene.PaneID(pane), scene.AxisSpec{
		ID:               scene.AxisID(opts.ID),
		Side:             scene.AxisSide(opts.Side),
		Mode:             scene.ScaleMode(opts.Mode),
		PinZero:          opts.PinZero,
		Precision:        opts.Precision,
		UnitSuffix:       opts.UnitSuffix,
		TopMarginFrac:    opts.TopMarginFrac,
		BottomMarginFrac: opts.BottomMarginFrac,
	}); err != nil {
		return err
	}
	c.reconcile(gfx.DirtyLayout|gfx.DirtyViewport|gfx.DirtyScale, reconcileViewportWidth|reconcileClearPanSlab)
	return nil
}

// RemoveAxis removes an unused non-default axis (rejecting axes still holding active data series)
// and cascade-prunes overlays, undo entries, and selection referencing it.
func (c *Chart) RemoveAxis(pane PaneID, axis AxisID) error {
	if err := c.scene.RemoveAxis(scene.PaneID(pane), scene.AxisID(axis)); err != nil {
		return err
	}
	flags := reconcileViewportWidth | reconcileClearPanSlab
	if c.interact.Store().PruneAxis(scene.PaneID(pane), scene.AxisID(axis)) {
		flags |= reconcileSelection | reconcileOverlayMeta
	}
	c.reconcile(gfx.DirtyLayout|gfx.DirtyViewport|gfx.DirtyScale|gfx.DirtyDrawings, flags)
	return nil
}

// SetAxisMode changes the scale mode (Linear / Log / Percent) on (pane, axis).
func (c *Chart) SetAxisMode(pane PaneID, axis AxisID, mode ScaleMode) error {
	if err := c.scene.SetAxisMode(scene.PaneID(pane), scene.AxisID(axis), scene.ScaleMode(mode)); err != nil {
		return err
	}
	c.reconcile(gfx.DirtyLayout|gfx.DirtyScale, reconcileClearPanSlab)
	return nil
}

// SetAxisManualScale pins an explicit vertical scale interval, or clears it when bounds == nil.
func (c *Chart) SetAxisManualScale(pane PaneID, axis AxisID, bounds *Bounds) error {
	var b *scene.Bounds
	if bounds != nil {
		cp := scene.Bounds{Low: bounds.Low, High: bounds.High}
		b = &cp
	}
	if err := c.scene.SetAxisManualScale(scene.PaneID(pane), scene.AxisID(axis), b); err != nil {
		return err
	}
	c.reconcile(gfx.DirtyLayout|gfx.DirtyScale, reconcileClearPanSlab)
	return nil
}

func (c *Chart) clearAllManualScales() {
	for _, p := range c.scene.Panes() {
		for _, a := range p.Axes {
			if a.ManualScale != nil {
				_ = c.scene.SetAxisManualScale(p.ID, a.ID, nil)
			}
		}
	}
}

// AddCompareSeries attaches a comparison symbol line series on (pane, axis) with alignment mode.
func (c *Chart) AddCompareSeries(id SeriesID, pane PaneID, axis AxisID, align AlignMode, color core.Color, label string, bars []Bar) error {
	if id == "" || strings.HasPrefix(string(id), "__builtin_") {
		return fmt.Errorf("%w: reserved or empty series id %q", ErrSeries, id)
	}
	if align != AlignExact && align != AlignFloor {
		return fmt.Errorf("%w: invalid align mode %d", ErrSeries, align)
	}
	if _, dup := c.compareStores[id]; dup {
		return fmt.Errorf("%w: duplicate compare series %q", ErrSeries, id)
	}
	var st data.Store
	if err := st.Replace(toDataBars(bars)); err != nil {
		return err
	}
	if axis == "" {
		axis = DefaultAxis
	}
	if err := c.scene.AddSeries(scene.SeriesSpec{
		ID:     scene.SeriesID(id),
		Pane:   scene.PaneID(pane),
		Axis:   scene.AxisID(axis),
		Kind:   scene.SeriesLine,
		Source: scene.SeriesSource{Kind: scene.SourceCompareStore, Store: &st},
		Align:  scene.AlignMode(align),
		ZIndex: 2,
	}); err != nil {
		return mapSceneError(err)
	}
	c.compareStores[id] = &st
	c.seriesStyles[scene.SeriesID(id)] = render.SeriesStyle{
		Color:     gfx.Color(color),
		LineWidth: 1.4,
		Label:     label,
	}
	c.reconcile(gfx.DirtyData|gfx.DirtyScale, reconcileClearPanSlab)
	return nil
}

// RemoveCompareSeries detaches and removes a comparison series by ID.
func (c *Chart) RemoveCompareSeries(id SeriesID) bool {
	if _, ok := c.compareStores[id]; !ok {
		return false
	}
	c.scene.RemoveSeries(scene.SeriesID(id))
	delete(c.compareStores, id)
	delete(c.seriesStyles, scene.SeriesID(id))
	c.reconcile(gfx.DirtyData|gfx.DirtyScale, reconcileClearPanSlab)
	return true
}

// DataToScreen maps a DataPoint (including future OffsetBars and multi-axis selection)
// to chart-local logical screen coordinates.
func (c *Chart) DataToScreen(dp DataPoint) (PlotPoint, bool) {
	snap := c.frame.Snapshot()
	if snap.Layout == nil {
		snap = c.frame.Commit(gfx.DirtyAll, c.commitInput())
	}
	if snap.Layout == nil || snap.Scales == nil || c.store.Len() == 0 {
		return PlotPoint{}, false
	}
	paneID := scene.PaneID(dp.Pane)
	if paneID == "" {
		paneID = scene.PricePane
	}
	axisID := scene.AxisID(dp.Axis)
	if axisID == "" {
		axisID = scene.DefaultAxis
	}
	pane, ok := snap.Layout.PaneByID(paneID)
	if !ok {
		return PlotPoint{}, false
	}
	top, bot, ok := pane.AxisRect(axisID)
	if !ok {
		return PlotPoint{}, false
	}
	scale, ok := c.activeScales(snap)[scene.AxisKey{Pane: paneID, Axis: axisID}]
	if !ok {
		return PlotPoint{}, false
	}
	idx, _, ok := scene.ResolveAnchor(&c.store, scene.Anchor{
		Timestamp:  dp.Timestamp,
		OffsetBars: dp.OffsetBars,
		Value:      dp.Value,
	})
	if !ok {
		return PlotPoint{}, false
	}
	x := snap.Layout.PlotLeft + snap.Layout.Time.Center(idx)
	y := scale.Y(dp.Value, top, bot)
	if !data.Finite(x) || !data.Finite(y) {
		return PlotPoint{}, false
	}
	return PlotPoint{X: x, Y: y}, true
}

// ScreenToData maps chart-local logical coordinates inside the plot area back to a
// DataPoint on the pane's default axis (supporting future whitespace).
func (c *Chart) ScreenToData(pt PlotPoint) (DataPoint, bool) {
	return c.ScreenToDataOnAxis(pt, DefaultAxis)
}

// ScreenToDataOnAxis maps chart-local logical coordinates inside the plot area back to a
// DataPoint on the requested axis (falling back to DefaultAxis when axis == "").
func (c *Chart) ScreenToDataOnAxis(pt PlotPoint, axis AxisID) (DataPoint, bool) {
	snap := c.frame.Snapshot()
	if snap.Layout == nil {
		snap = c.frame.Commit(gfx.DirtyAll, c.commitInput())
	}
	if snap.Layout == nil || snap.Scales == nil || c.store.Len() == 0 {
		return DataPoint{}, false
	}
	if pt.X < snap.Layout.PlotLeft || pt.X > snap.Layout.PlotRight() {
		return DataPoint{}, false
	}
	pane, ok := snap.Layout.PaneAt(pt.Y)
	if !ok || len(pane.Axes) == 0 {
		return DataPoint{}, false
	}
	targetAxis := scene.AxisID(axis)
	if targetAxis == "" {
		targetAxis = scene.DefaultAxis
	}
	var ax scene.AxisLayout
	found := false
	for _, a := range pane.Axes {
		if a.Spec.ID == targetAxis {
			ax = a
			found = true
			break
		}
	}
	if !found {
		return DataPoint{}, false
	}
	scale, ok := c.activeScales(snap)[scene.AxisKey{Pane: pane.ID, Axis: ax.Spec.ID}]
	if !ok {
		return DataPoint{}, false
	}
	u := snap.Layout.Time.U(pt.X - snap.Layout.PlotLeft)
	if !data.Finite(u) {
		return DataPoint{}, false
	}
	slot := max(0, int(math.Floor(u)))
	val := scale.ValueAt(pt.Y, ax.Top, ax.Bottom)
	a, ok := scene.NormalizeAnchor(&c.store, slot, val)
	if !ok {
		return DataPoint{}, false
	}
	return DataPoint{
		Pane:       PaneID(pane.ID),
		Axis:       AxisID(ax.Spec.ID),
		Timestamp:  a.Timestamp,
		OffsetBars: a.OffsetBars,
		Value:      a.Value,
	}, true
}
