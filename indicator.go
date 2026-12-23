package klinechart

import (
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// ErrIndicator reports an invalid, duplicate, or unknown indicator definition or instance.
var ErrIndicator = errors.New("invalid, duplicate, or unknown indicator")

// IndicatorInput exposes the current bar, a bounded lookback, and the
// previous row's optional calculation state. It is valid only during Calculate.
type IndicatorInput = chartcore.IndicatorInput

// PlotKind defines how to render an output series.
type PlotKind string

// Plot kinds emitted by indicator definitions.
const (
	PlotLine      PlotKind = "line"
	PlotHistogram PlotKind = "histogram"
	PlotDot       PlotKind = "dot"
)

// IndicatorPlot describes one value emitted by a definition, in order.
// NegativeColor is optional and applies only to histograms below zero.
// LineWidth defaults to 1.3 when 0 (or scales dot size for PlotDot), in [0, 12].
// Dashed applies only to PlotLine.
type IndicatorPlot struct {
	Name                 string
	Kind                 PlotKind
	Color, NegativeColor core.Color
	LineWidth            float64
	Dashed               bool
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

func validateIndicatorDefinition(def IndicatorDefinition) error {
	if !validLabel(def.Name) || def.Calculate == nil || len(def.Plots) == 0 || len(def.Plots) > 8 ||
		def.Lookback < 1 || def.Lookback > 10_000 || def.StateSize < 0 || def.StateSize > 32 {
		return ErrIndicator
	}
	for _, p := range def.Plots {
		if !validLabel(p.Name) || (p.Kind != PlotLine && p.Kind != PlotHistogram && p.Kind != PlotDot) ||
			!chartcore.Finite(p.LineWidth) || p.LineWidth < 0 || p.LineWidth > 12 {
			return ErrIndicator
		}
	}
	return nil
}

// RegisterIndicator adds a definition to this chart's isolated registry.
func (c *Chart) RegisterIndicator(id string, def IndicatorDefinition) error {
	if !validID(id) || validateIndicatorDefinition(def) != nil {
		return ErrIndicator
	}
	if _, exists := c.registry[id]; exists {
		return ErrIndicator
	}
	def.Plots = slices.Clone(def.Plots)
	c.registry[id] = def
	return nil
}

// UnregisterIndicator removes a definition from the registry without affecting
// already-installed indicator instances. The ID can be registered again later.
func (c *Chart) UnregisterIndicator(id string) bool {
	if _, exists := c.registry[id]; !exists {
		return false
	}
	delete(c.registry, id)
	return true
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

// UpdateIndicator replaces an installed indicator's definition in place while
// preserving its pane and rendering order, then recalculates and redraws.
func (c *Chart) UpdateIndicator(instanceID string, def IndicatorDefinition) error {
	inst := c.indicator(instanceID)
	if inst == nil || validateIndicatorDefinition(def) != nil {
		return ErrIndicator
	}
	def.Plots = slices.Clone(def.Plots)
	series := chartcore.NewIndicatorSeries(len(def.Plots), def.StateSize, def.Lookback, def.Calculate)
	series.Reset(&c.data)
	inst.def = def
	inst.series = series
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

// NewMACD constructs a parameterized MACD indicator definition.
func NewMACD(fast, slow, signal int) (IndicatorDefinition, error) {
	if fast < 1 || slow <= fast || slow > 500 || signal < 1 || signal > 500 {
		return IndicatorDefinition{}, ErrIndicator
	}
	fastAlpha := 2.0 / float64(fast+1)
	slowAlpha := 2.0 / float64(slow+1)
	sigAlpha := 2.0 / float64(signal+1)
	diffWarm := float64(slow - 1)
	sigWarm := float64(slow + signal - 2)
	maxCount := float64(slow + signal - 1)
	return IndicatorDefinition{
		Name:      formatIndicatorName("MACD", fast, slow, signal),
		Lookback:  1,
		StateSize: 4,
		Plots: []IndicatorPlot{
			{Name: "DIF", Kind: PlotLine, Color: core.RGBA(0xf4bb67, 1)},
			{Name: "DEA", Kind: PlotLine, Color: core.RGBA(0x73b7fa, 1)},
			{Name: "MACD", Kind: PlotHistogram, Color: core.RGBA(0xf47578, .8), NegativeColor: core.RGBA(0x38bc95, .8)},
		},
		Calculate: func(in IndicatorInput, values, state []float64) {
			price := in.Current().Close
			f, sl, sig, count := in.PreviousState(0), in.PreviousState(1), in.PreviousState(2), in.PreviousState(3)
			if math.IsNaN(count) {
				f, sl, sig, count = price, price, 0, 0
			}
			f += (price - f) * fastAlpha
			sl += (price - sl) * slowAlpha
			diff := f - sl
			sig += (diff - sig) * sigAlpha
			state[0], state[1], state[2], state[3] = f, sl, sig, min(maxCount, count+1)
			if count >= diffWarm {
				values[0] = diff
			}
			if count >= sigWarm {
				values[1], values[2] = sig, 2*(diff-sig)
			}
		},
	}, nil
}

func macdDefinition() IndicatorDefinition {
	def, err := NewMACD(12, 26, 9)
	if err != nil {
		panic(err)
	}
	return def
}
