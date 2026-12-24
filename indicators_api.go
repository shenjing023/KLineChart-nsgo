package klinechart

import (
	"fmt"
	"strings"

	"github.com/shenjing023/KLineChart-nsgo/internal/compute"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

// NewMA builds a parameterized simple moving average spec for Chart.RegisterIndicator.
func NewMA(periods ...int) (ComputeNodeSpec, error) {
	return ComputeMA("", ComputeInput{Kind: ComputeInputClose}, periods...)
}

// NewEMA builds a parameterized exponential moving average spec for Chart.RegisterIndicator.
func NewEMA(periods ...int) (ComputeNodeSpec, error) {
	return ComputeEMA("", ComputeInput{Kind: ComputeInputClose}, periods...)
}

// NewBOLL builds a parameterized Bollinger Bands spec for Chart.RegisterIndicator.
func NewBOLL(period int, mult float64) (ComputeNodeSpec, error) {
	return ComputeBOLL("", ComputeInput{Kind: ComputeInputClose}, period, mult)
}

// NewMACD builds a parameterized MACD spec for Chart.RegisterIndicator.
func NewMACD(fast, slow, signal int) (ComputeNodeSpec, error) {
	return ComputeMACD("", ComputeInput{Kind: ComputeInputClose}, fast, slow, signal)
}

// NewRSI builds a parameterized rolling RSI spec for Chart.RegisterIndicator.
func NewRSI(periods ...int) (ComputeNodeSpec, error) {
	return ComputeRSI("", ComputeInput{Kind: ComputeInputClose}, periods...)
}

// NewRSIWilder builds a parameterized Wilder-smoothed RSI spec for Chart.RegisterIndicator.
func NewRSIWilder(periods ...int) (ComputeNodeSpec, error) {
	return ComputeRSIWilder("", ComputeInput{Kind: ComputeInputClose}, periods...)
}

// NewKDJ builds a parameterized KDJ spec for Chart.RegisterIndicator.
func NewKDJ(period, kSmooth, dSmooth int) (ComputeNodeSpec, error) {
	return ComputeKDJ("", period, kSmooth, dSmooth)
}

// NewVOLMA builds a parameterized volume moving average spec for Chart.RegisterIndicator.
func NewVOLMA(periods ...int) (ComputeNodeSpec, error) {
	return ComputeVOLMA("", periods...)
}

// NewSAR builds a parameterized Parabolic SAR spec for Chart.RegisterIndicator.
func NewSAR(step, maxStep float64) (ComputeNodeSpec, error) {
	return ComputeSAR("", step, maxStep)
}

// NewOBV builds a parameterized On-Balance Volume spec for Chart.RegisterIndicator.
func NewOBV(emaPeriod int) (ComputeNodeSpec, error) {
	return ComputeOBV("", emaPeriod)
}

// NewCCI builds a parameterized Commodity Channel Index spec for Chart.RegisterIndicator.
func NewCCI(period int) (ComputeNodeSpec, error) {
	return ComputeCCI("", period)
}

// NewWR builds a parameterized Williams %R spec for Chart.RegisterIndicator.
func NewWR(periods ...int) (ComputeNodeSpec, error) {
	return ComputeWR("", periods...)
}

// NewATR builds a parameterized Average True Range spec for Chart.RegisterIndicator.
func NewATR(period int) (ComputeNodeSpec, error) {
	return ComputeATR("", period)
}

// NewDMI builds a parameterized Directional Movement Index spec for Chart.RegisterIndicator.
func NewDMI(period, adxPeriod int) (ComputeNodeSpec, error) {
	return ComputeDMI("", period, adxPeriod)
}

func (c *Chart) registerBuiltinIndicators() {
	reg := func(name string, spec ComputeNodeSpec, err error) {
		if err == nil {
			c.indicatorRegistry[name] = indicatorRegistration{spec: spec}
		}
	}
	s, err := NewMA(5, 10, 20)
	reg("MA", s, err)
	s, err = NewEMA(12, 26)
	reg("EMA", s, err)
	s, err = NewBOLL(20, 2)
	reg("BOLL", s, err)
	s, err = NewMACD(12, 26, 9)
	reg("MACD", s, err)
	s, err = NewRSI(6, 12, 24)
	reg("RSI", s, err)
	s, err = NewRSIWilder(6, 12, 24)
	reg("RSI-WILDER", s, err)
	s, err = NewKDJ(9, 3, 3)
	reg("KDJ", s, err)
	s, err = NewVOLMA(5, 10)
	reg("VOL-MA", s, err)
	s, err = NewSAR(0.02, 0.2)
	reg("SAR", s, err)
	s, err = NewOBV(30)
	reg("OBV", s, err)
	s, err = NewCCI(14)
	reg("CCI", s, err)
	s, err = NewWR(6, 10)
	reg("WR", s, err)
	s, err = NewATR(14)
	reg("ATR", s, err)
	s, err = NewDMI(14, 6)
	reg("DMI", s, err)
	c.indicatorRegistry["VWAP"] = indicatorRegistration{spec: ComputeVWAP("")}
}

func (c *Chart) attachDefaultAverages() {
	spec, err := compute.NewMA(defaultMANodeID, compute.InputRef{}, 5, 10, 20)
	if err != nil {
		return
	}
	if err := c.compute.AddNode(spec); err != nil {
		return
	}
	labels := [3]string{"MA5", "MA10", "MA20"}
	rt := toRenderTheme(c.theme)
	for i, lbl := range labels {
		sid := scene.SeriesID("__builtin_ma_" + lbl)
		_ = c.scene.AddSeries(scene.SeriesSpec{
			ID:     sid,
			Pane:   scene.PricePane,
			Axis:   scene.DefaultAxis,
			Kind:   scene.SeriesLine,
			Source: scene.SeriesSource{Kind: scene.SourceComputeNode, Node: defaultMANodeID, Output: i},
			ZIndex: 1,
			Hidden: c.hideDefaultAverages,
		})
		c.seriesStyles[sid] = render.SeriesStyle{
			Color:     rt.Average[i],
			LineWidth: 1.3,
			Label:     lbl,
		}
	}
}

func (c *Chart) refreshDefaultAverageColors() {
	rt := toRenderTheme(c.theme)
	for i, lbl := range [3]string{"MA5", "MA10", "MA20"} {
		sid := scene.SeriesID("__builtin_ma_" + lbl)
		if st, ok := c.seriesStyles[sid]; ok {
			st.Color = rt.Average[i]
			c.seriesStyles[sid] = st
		}
	}
	if st, ok := c.seriesStyles["__builtin_vwap"]; ok {
		st.Color = rt.Average[0]
		c.seriesStyles["__builtin_vwap"] = st
	}
}

// SetDefaultAveragesVisible toggles the built-in MA5/MA10/MA20 lines on PricePane.
func (c *Chart) SetDefaultAveragesVisible(visible bool) {
	hide := !visible
	if c.hideDefaultAverages == hide {
		return
	}
	c.hideDefaultAverages = hide
	for _, lbl := range [3]string{"MA5", "MA10", "MA20"} {
		sid := scene.SeriesID("__builtin_ma_" + lbl)
		_ = c.scene.RemoveSeries(sid)
		if visible {
			idx := 0
			if lbl == "MA10" {
				idx = 1
			} else if lbl == "MA20" {
				idx = 2
			}
			_ = c.scene.AddSeries(scene.SeriesSpec{
				ID:     sid,
				Pane:   scene.PricePane,
				Axis:   scene.DefaultAxis,
				Kind:   scene.SeriesLine,
				Source: scene.SeriesSource{Kind: scene.SourceComputeNode, Node: defaultMANodeID, Output: idx},
				ZIndex: 1,
			})
		}
	}
	if visible {
		_ = c.compute.Acquire(defaultMANodeID)
	} else {
		_ = c.compute.Release(defaultMANodeID)
	}
	c.reconcile(gfx.DirtyTheme|gfx.DirtyScale, reconcileClearPanSlab)
}

// SetAveragePriceLineVisible toggles the intraday timezone-aware VWAP line on PricePane.
func (c *Chart) SetAveragePriceLineVisible(visible bool) {
	if c.showVWAP == visible {
		return
	}
	c.showVWAP = visible
	const sid = scene.SeriesID("__builtin_vwap")
	if visible {
		if _, exists := c.compute.Spec(defaultVWAPNodeID); !exists {
			_ = c.compute.AddNode(compute.NewVWAP(defaultVWAPNodeID))
		} else {
			_ = c.compute.Acquire(defaultVWAPNodeID)
		}
		_ = c.scene.AddSeries(scene.SeriesSpec{
			ID:     sid,
			Pane:   scene.PricePane,
			Axis:   scene.DefaultAxis,
			Kind:   scene.SeriesLine,
			Source: scene.SeriesSource{Kind: scene.SourceComputeNode, Node: defaultVWAPNodeID, Output: 0},
			ZIndex: 2,
		})
		c.seriesStyles[sid] = render.SeriesStyle{
			Color:     toRenderTheme(c.theme).Average[0],
			LineWidth: 1.3,
			Dash:      []float64{5, 3},
			Label:     "VWAP",
		}
	} else {
		c.scene.RemoveSeries(sid)
		_ = c.compute.Release(defaultVWAPNodeID)
	}
	c.reconcile(gfx.DirtyTheme|gfx.DirtyScale, reconcileClearPanSlab)
}

// RegisterIndicator registers a named reusable indicator ComputeNodeSpec on this Chart.
func (c *Chart) RegisterIndicator(name string, spec ComputeNodeSpec) error {
	if name == "" {
		return ErrIndicator
	}
	testSpec := spec
	testSpec.ID = "__validate_" + name
	intSpec, err := toInternalNodeSpec(testSpec)
	if err != nil {
		return mapComputeError(err)
	}
	if err := compute.ValidateSpec(intSpec); err != nil {
		return mapComputeError(err)
	}
	c.indicatorRegistry[name] = indicatorRegistration{spec: spec}
	return nil
}

// AddIndicator instantiates a registered indicator onto (pane, DefaultAxis).
func (c *Chart) AddIndicator(instanceID, name string, pane PaneID) error {
	return c.AddIndicatorOnAxis(instanceID, name, pane, DefaultAxis)
}

const maxActiveIndicators = 16

// AddIndicatorOnAxis instantiates a registered indicator onto (pane, axis).
func (c *Chart) AddIndicatorOnAxis(instanceID, name string, pane PaneID, axis AxisID) error {
	if instanceID == "" || name == "" {
		return ErrIndicator
	}
	if len(c.indicators) >= maxActiveIndicators {
		return ErrIndicator
	}
	if _, dup := c.indicators[instanceID]; dup {
		return ErrIndicator
	}
	reg, ok := c.indicatorRegistry[name]
	if !ok {
		return ErrIndicator
	}
	if axis == "" {
		axis = DefaultAxis
	}
	if !c.hasPaneAxis(scene.PaneID(pane), scene.AxisID(axis)) {
		return ErrPane
	}
	nodeID := compute.NodeID("ind:" + instanceID)
	spec := reg.spec
	spec.ID = string(nodeID)
	intSpec, err := toInternalNodeSpec(spec)
	if err != nil {
		return mapComputeError(err)
	}
	if err := c.compute.AddNode(intSpec); err != nil {
		return mapComputeError(err)
	}
	rt := toRenderTheme(c.theme)
	seriesIDs := make([]scene.SeriesID, 0, len(intSpec.Outputs))
	for i, out := range intSpec.Outputs {
		sid := scene.SeriesID(fmt.Sprintf("%s#%d", instanceID, i))
		sk := scene.SeriesLine
		switch out.Kind {
		case compute.PlotHistogram:
			sk = scene.SeriesHistogram
		case compute.PlotDot:
			sk = scene.SeriesDot
		case compute.PlotLine:
			sk = scene.SeriesLine
		}
		if err := c.scene.AddSeries(scene.SeriesSpec{
			ID:     sid,
			Pane:   scene.PaneID(pane),
			Axis:   scene.AxisID(axis),
			Kind:   sk,
			Source: scene.SeriesSource{Kind: scene.SourceComputeNode, Node: nodeID, Output: i},
			ZIndex: 1,
		}); err != nil {
			for _, prev := range seriesIDs {
				c.scene.RemoveSeries(prev)
				delete(c.seriesStyles, prev)
			}
			_ = c.compute.RemoveNode(nodeID)
			return mapSceneError(err)
		}
		col := gfx.Color(out.DefaultColor)
		if col == 0 {
			if sk == scene.SeriesHistogram {
				col = rt.Rising
			} else {
				col = render.DefaultSeriesPalette[i%len(render.DefaultSeriesPalette)]
			}
		}
		negCol := gfx.Color(out.NegativeColor)
		if negCol == 0 {
			negCol = rt.Falling
		}
		var dash []float64
		if out.Dashed {
			dash = []float64{5, 3}
		}
		c.seriesStyles[sid] = render.SeriesStyle{
			Color:        col,
			FallingColor: negCol,
			LineWidth:    out.LineWidth,
			Dash:         dash,
			Label:        out.Name,
		}
		seriesIDs = append(seriesIDs, sid)
	}
	c.indicators[instanceID] = &indicatorAttachment{
		id:      instanceID,
		nodeID:  nodeID,
		pane:    scene.PaneID(pane),
		axis:    scene.AxisID(axis),
		series:  seriesIDs,
		outputs: len(intSpec.Outputs),
	}
	c.reconcile(gfx.DirtyData|gfx.DirtyScale, reconcileClearPanSlab)
	return nil
}

// RemoveIndicator removes an instantiated indicator and frees its compute node.
// Returns false without mutating state if another compute node still depends on it.
func (c *Chart) RemoveIndicator(instanceID string) bool {
	att, ok := c.indicators[instanceID]
	if !ok {
		return false
	}
	if err := c.compute.RemoveNode(att.nodeID); err != nil {
		return false
	}
	for _, sid := range att.series {
		c.scene.RemoveSeries(sid)
		delete(c.seriesStyles, sid)
	}
	delete(c.indicators, instanceID)
	c.reconcile(gfx.DirtyData|gfx.DirtyScale, reconcileClearPanSlab)
	return true
}

// IndicatorValue returns the computed value of instanceID at exact bar timestamp and output column.
func (c *Chart) IndicatorValue(instanceID string, timestamp int64, plot int) (float64, bool) {
	att, ok := c.indicators[instanceID]
	if !ok {
		return 0, false
	}
	idx, ok := c.store.Index(timestamp)
	if !ok {
		return 0, false
	}
	return c.compute.Value(att.nodeID, idx, plot)
}

// AddComputeNode registers a custom or composite compute DAG node directly on Chart.
func (c *Chart) AddComputeNode(spec ComputeNodeSpec) error {
	if strings.HasPrefix(spec.ID, "__builtin_") {
		return ErrIndicator
	}
	s, err := toInternalNodeSpec(spec)
	if err != nil {
		return mapComputeError(err)
	}
	return mapComputeError(c.compute.AddNode(s))
}

// ComputeValue returns a compute DAG node output at exact bar timestamp and output column.
func (c *Chart) ComputeValue(nodeID string, timestamp int64, output int) (float64, bool) {
	idx, ok := c.store.Index(timestamp)
	if !ok {
		return 0, false
	}
	return c.compute.Value(compute.NodeID(nodeID), idx, output)
}
