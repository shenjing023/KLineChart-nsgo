package klinechart

import (
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

var ErrIndicator = errors.New("invalid, duplicate, or unknown indicator")

// IndicatorInput exposes the current bar, a bounded lookback, and the
// previous row's optional calculation state. It is valid only during Calculate.
type IndicatorInput = chartcore.IndicatorInput

// PlotKind defines how to render an output series.
type PlotKind string

const (
	PlotLine      PlotKind = "line"
	PlotHistogram PlotKind = "histogram"
)

// IndicatorPlot describes one value emitted by a definition, in order.
// NegativeColor is optional and applies only to histograms below zero.
type IndicatorPlot struct {
	Name                 string
	Kind                 PlotKind
	Color, NegativeColor core.Color
}

// IndicatorDefinition describes a deterministic, reusable indicator. Calculate
// runs synchronously on the chart thread and must not reenter the chart, retain
// arguments, or rely on external mutable state. NaN is an absent value.
// With StateSize=0 the result must depend only on the provided lookback.
type IndicatorDefinition struct {
	Name      string
	Plots     []IndicatorPlot
	Lookback  int
	StateSize int
	Calculate func(input IndicatorInput, values, nextState []float64)
}

type indicatorInstance struct {
	id     string
	pane   PaneID
	def    IndicatorDefinition
	series *chartcore.IndicatorSeries
}

func validID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

func validLabel(s string) bool {
	return len(s) <= 80 && strings.TrimSpace(s) != "" && !strings.ContainsAny(s, "\r\n\x00")
}

// RegisterIndicator adds a definition to this chart's isolated registry.
func (c *Chart) RegisterIndicator(id string, def IndicatorDefinition) error {
	if !validID(id) || !validLabel(def.Name) || def.Calculate == nil || len(def.Plots) == 0 || len(def.Plots) > 8 ||
		def.Lookback < 1 || def.Lookback > 10_000 || def.StateSize < 0 || def.StateSize > 16 {
		return ErrIndicator
	}
	if _, exists := c.registry[id]; exists {
		return ErrIndicator
	}
	for _, p := range def.Plots {
		if !validLabel(p.Name) || (p.Kind != PlotLine && p.Kind != PlotHistogram) {
			return ErrIndicator
		}
	}
	def.Plots = slices.Clone(def.Plots)
	c.registry[id] = def
	return nil
}

// AddIndicator begins rendering a registered definition in an existing pane.
// instanceID identifies this installation independently of definitionID.
func (c *Chart) AddIndicator(instanceID, definitionID string, pane PaneID) error {
	def, ok := c.registry[definitionID]
	if !ok || !validID(instanceID) || c.indicator(instanceID) != nil || len(c.indicators) >= 16 || !c.hasPane(pane) {
		return ErrIndicator
	}
	series := chartcore.NewIndicatorSeries(len(def.Plots), def.StateSize, def.Lookback, def.Calculate)
	series.Reset(&c.data)
	c.indicators = append(c.indicators, indicatorInstance{instanceID, pane, def, series})
	c.invalidate()
	return nil
}

// RemoveIndicator removes an instance without removing its definition or pane.
func (c *Chart) RemoveIndicator(id string) bool {
	for i, instance := range c.indicators {
		if instance.id == id {
			c.indicators = slices.Delete(c.indicators, i, i+1)
			c.invalidate()
			return true
		}
	}
	return false
}

func (c *Chart) indicator(id string) *indicatorInstance {
	for i := range c.indicators {
		if c.indicators[i].id == id {
			return &c.indicators[i]
		}
	}
	return nil
}

// IndicatorValue reads a cached value for an exact bar timestamp.
// Unknown rows, instances, outputs or warm-up values return false.
func (c *Chart) IndicatorValue(instanceID string, timestamp int64, output int) (float64, bool) {
	c.revision.Get()
	c.dataRevision.Get()
	i, exists := c.data.Index(timestamp)
	instance := c.indicator(instanceID)
	if !exists || instance == nil || output < 0 || output >= len(instance.def.Plots) {
		return 0, false
	}
	v := instance.series.Value(i, output)
	if !chartcore.Finite(v) {
		return 0, false
	}
	return v, true
}

func macdDefinition() IndicatorDefinition {
	return IndicatorDefinition{
		Name: "MACD (12,26,9)", Lookback: 1, StateSize: 4,
		Plots: []IndicatorPlot{
			{Name: "DIF", Kind: PlotLine, Color: core.RGBA(0xf4bb67, 1)},
			{Name: "DEA", Kind: PlotLine, Color: core.RGBA(0x73b7fa, 1)},
			{Name: "MACD", Kind: PlotHistogram, Color: core.RGBA(0xf47578, .8), NegativeColor: core.RGBA(0x38bc95, .8)},
		},
		Calculate: func(in IndicatorInput, values, state []float64) {
			close := in.Current().Close
			fast, slow, signal, count := in.PreviousState(0), in.PreviousState(1), in.PreviousState(2), in.PreviousState(3)
			if math.IsNaN(count) {
				fast, slow, signal, count = close, close, 0, 0
			}
			fast += (close - fast) * (2.0 / 13)
			slow += (close - slow) * (2.0 / 27)
			diff := fast - slow
			signal += (diff - signal) * (2.0 / 10)
			state[0], state[1], state[2], state[3] = fast, slow, signal, min(34, count+1)
			if count >= 25 {
				values[0] = diff
			}
			if count >= 33 {
				values[1], values[2] = signal, 2*(diff-signal)
			}
		},
	}
}
