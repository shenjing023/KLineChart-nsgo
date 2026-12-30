package klinechart

import (
	"errors"
	"fmt"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/compute"
	"github.com/shenjing023/KLineChart-nsgo/internal/data"
)

// ComputeInput references either a primary OHLCV field or an upstream node output.
type ComputeInput struct {
	Kind   ComputeInputKind
	Node   string
	Output int
}

// NodeOutput returns a ComputeInput referencing output column col of upstream nodeID.
func NodeOutput(nodeID string, output int) ComputeInput {
	return ComputeInput{Kind: ComputeInputNodeOutput, Node: nodeID, Output: output}
}

// ComputePlotSpec describes one output column of a compute DAG node.
type ComputePlotSpec struct {
	Name          string
	Kind          PlotKind
	Color         core.Color
	NegativeColor core.Color
	LineWidth     float64
	Dashed        bool
}

// ComputeBarView provides read-only bar access to external custom compute kernels.
type ComputeBarView interface {
	Len() int
	Bar(i int) Bar
}

// ComputeSeriesView provides read-only scalar input access to external custom compute kernels.
type ComputeSeriesView interface {
	Len() int
	At(i int) float64
}

// ComputeOutputWriter writes calculated output values for an external custom compute kernel.
type ComputeOutputWriter interface {
	Set(row, plot int, v float64)
}

// ComputeKernel implements a host-defined compute DAG node without importing internal packages.
type ComputeKernel interface {
	ComputeRange(tz *time.Location, src ComputeBarView, inputs []ComputeSeriesView, out ComputeOutputWriter, from, to int, fullReset bool)
	UpdateTail(tz *time.Location, src ComputeBarView, inputs []ComputeSeriesView, out ComputeOutputWriter, appended bool)
}

// ComputeNodeSpec declaratively describes one compute DAG node registered through the public API.
type ComputeNodeSpec struct {
	ID                 string
	Label              string
	Inputs             []ComputeInput
	Outputs            []ComputePlotSpec
	Lookback           int
	Stateful           bool
	IncrementalPrepend bool
	TimezoneSensitive  bool
	Factory            func() ComputeKernel

	// internalSpec carries built-in fast-path kernels without exposing internal types.
	internalSpec *compute.NodeSpec
	fixedInputs  bool
	invalidInput bool
}

// WithID returns a copy of s with node ID set to id (for ComputeEngine chaining).
func (s ComputeNodeSpec) WithID(id string) ComputeNodeSpec {
	s.ID = id
	if s.internalSpec != nil {
		cp := *s.internalSpec
		cp.ID = compute.NodeID(id)
		s.internalSpec = &cp
	}
	return s
}

// WithInput returns a copy of s with its single scalar input rebound to in.
// Applying WithInput to multi-column or fixed-input specs (KDJ, SAR, OBV, CCI, WR,
// ATR, DMI, VWAP, VOL-MA) marks the spec invalid so AddNode/RegisterIndicator rejects it.
func (s ComputeNodeSpec) WithInput(in ComputeInput) ComputeNodeSpec {
	if s.fixedInputs || len(s.Inputs) != 1 {
		s.invalidInput = true
		return s
	}
	s.Inputs = []ComputeInput{in}
	if s.internalSpec != nil {
		cp := *s.internalSpec
		cp.Inputs = []compute.InputRef{toInternalInput(in)}
		s.internalSpec = &cp
	}
	return s
}

// Output returns a ComputeInput referencing output column col of s (using s.ID).
func (s ComputeNodeSpec) Output(col int) ComputeInput {
	return NodeOutput(s.ID, col)
}

// ComputeEngine exposes the synchronous compute DAG and chunked OHLCV store
// through the public klinechart package without leaking internal types.
type ComputeEngine struct {
	store  data.Store
	engine *compute.Engine
}

// NewComputeEngine creates a ComputeEngine using timezone tz (defaults to UTC).
func NewComputeEngine(tz *time.Location) *ComputeEngine {
	return &ComputeEngine{engine: compute.NewEngine(tz)}
}

func mapComputeError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, data.ErrInvalidBar):
		return ErrInvalidBar
	case errors.Is(err, data.ErrBarOrder):
		return ErrBarOrder
	case errors.Is(err, compute.ErrInvalidSpec),
		errors.Is(err, compute.ErrDuplicateNode),
		errors.Is(err, compute.ErrUnknownNode),
		errors.Is(err, compute.ErrCycle),
		errors.Is(err, compute.ErrNodeInUse):
		return errors.Join(ErrIndicator, err)
	default:
		return err
	}
}

func toInternalInput(in ComputeInput) compute.InputRef {
	return compute.InputRef{
		Kind:   in.Kind,
		Node:   compute.NodeID(in.Node),
		Output: in.Output,
	}
}

func fromInternalPlotKind(k compute.PlotKind) PlotKind {
	switch k {
	case compute.PlotHistogram:
		return PlotHistogram
	case compute.PlotDot:
		return PlotDot
	default:
		return PlotLine
	}
}

func toInternalPlotKind(k PlotKind) compute.PlotKind {
	switch k {
	case PlotHistogram:
		return compute.PlotHistogram
	case PlotDot:
		return compute.PlotDot
	default:
		return compute.PlotLine
	}
}

type barViewAdapter struct{ src *data.Store }

func (a barViewAdapter) Len() int      { return a.src.Len() }
func (a barViewAdapter) Bar(i int) Bar { return a.src.Bar(i) }

type seriesViewAdapter struct{ view compute.SeriesView }

func (a seriesViewAdapter) Len() int         { return a.view.Len() }
func (a seriesViewAdapter) At(i int) float64 { return a.view.At(i) }

type customKernelAdapter struct{ kernel ComputeKernel }

func (a *customKernelAdapter) ComputeRange(ctx compute.Context, src *data.Store, inputs []compute.SeriesView, out *compute.OutputStore, from, to int, fullReset bool) {
	views := make([]ComputeSeriesView, len(inputs))
	for i, in := range inputs {
		views[i] = seriesViewAdapter{view: in}
	}
	a.kernel.ComputeRange(ctx.Timezone, barViewAdapter{src: src}, views, out, from, to, fullReset)
}

func (a *customKernelAdapter) UpdateTail(ctx compute.Context, src *data.Store, inputs []compute.SeriesView, out *compute.OutputStore, appended bool) {
	views := make([]ComputeSeriesView, len(inputs))
	for i, in := range inputs {
		views[i] = seriesViewAdapter{view: in}
	}
	a.kernel.UpdateTail(ctx.Timezone, barViewAdapter{src: src}, views, out, appended)
}

func toInternalNodeSpec(spec ComputeNodeSpec, resolve colorResolver) (compute.NodeSpec, error) {
	if spec.invalidInput {
		return compute.NodeSpec{}, compute.ErrInvalidSpec
	}
	if spec.internalSpec != nil {
		s := *spec.internalSpec
		if spec.ID != "" {
			s.ID = compute.NodeID(spec.ID)
		}
		return s, nil
	}
	if spec.Factory == nil {
		return compute.NodeSpec{}, compute.ErrInvalidSpec
	}
	inputs := make([]compute.InputRef, len(spec.Inputs))
	for i, in := range spec.Inputs {
		inputs[i] = toInternalInput(in)
	}
	outputs := make([]compute.OutputSpec, len(spec.Outputs))
	for i, o := range spec.Outputs {
		col, err := computeSpecColor(o.Color, resolve)
		if err != nil {
			return compute.NodeSpec{}, err
		}
		neg, err := computeSpecColor(o.NegativeColor, resolve)
		if err != nil {
			return compute.NodeSpec{}, err
		}
		outputs[i] = compute.OutputSpec{
			Name:          o.Name,
			Kind:          toInternalPlotKind(o.Kind),
			DefaultColor:  col,
			NegativeColor: neg,
			LineWidth:     o.LineWidth,
			Dashed:        o.Dashed,
		}
	}
	factory := spec.Factory
	return compute.NodeSpec{
		ID:                 compute.NodeID(spec.ID),
		Label:              spec.Label,
		Inputs:             inputs,
		Outputs:            outputs,
		Lookback:           spec.Lookback,
		Stateful:           spec.Stateful,
		IncrementalPrepend: spec.IncrementalPrepend,
		TimezoneSensitive:  spec.TimezoneSensitive,
		Factory: func() compute.Kernel {
			k := factory()
			if k == nil {
				return nil
			}
			return &customKernelAdapter{kernel: k}
		},
	}, nil
}

func computeSpecColor(col core.Color, resolve colorResolver) (uint32, error) {
	if resolve != nil {
		return uint32(resolve(col)), nil
	}
	if col.IsDeferred() {
		return 0, fmt.Errorf("%w: semantic colors require a Chart scope", compute.ErrInvalidSpec)
	}
	return uint32(col), nil
}

// Len returns the number of bars stored in the compute engine.
func (e *ComputeEngine) Len() int { return e.store.Len() }

// ReplaceBars atomically replaces all bars and recomputes active DAG nodes.
func (e *ComputeEngine) ReplaceBars(bars []Bar) error {
	if err := e.store.Replace(bars); err != nil {
		return mapComputeError(err)
	}
	e.engine.Reset(&e.store)
	return nil
}

// PrependBars atomically prepends an older history page and propagates updates through the DAG.
func (e *ComputeEngine) PrependBars(page []Bar) error {
	if err := e.store.Prepend(page); err != nil {
		return mapComputeError(err)
	}
	e.engine.Prepend(&e.store, len(page))
	return nil
}

// UpdateBar replaces the latest bar or appends a newer bar and updates active DAG nodes.
func (e *ComputeEngine) UpdateBar(b Bar) (appended, changed bool, err error) {
	appended, changed, err = e.store.Update(b)
	if err != nil {
		return false, false, mapComputeError(err)
	}
	if changed {
		e.engine.UpdateTail(&e.store, appended)
	}
	return appended, changed, nil
}

// AddNode validates and registers an active compute DAG node.
func (e *ComputeEngine) AddNode(spec ComputeNodeSpec) error {
	s, err := toInternalNodeSpec(spec, nil)
	if err != nil {
		return mapComputeError(err)
	}
	return mapComputeError(e.engine.AddNode(s))
}

// UpdateNode atomically replaces an existing node spec and recomputes affected downstream nodes.
func (e *ComputeEngine) UpdateNode(spec ComputeNodeSpec) error {
	s, err := toInternalNodeSpec(spec, nil)
	if err != nil {
		return mapComputeError(err)
	}
	return mapComputeError(e.engine.UpdateNode(s))
}

// RemoveNode removes an unreferenced compute DAG node.
func (e *ComputeEngine) RemoveNode(id string) error {
	return mapComputeError(e.engine.RemoveNode(compute.NodeID(id)))
}

// Acquire increments the subscription count for id, waking dormant nodes as needed.
func (e *ComputeEngine) Acquire(id string) error {
	return mapComputeError(e.engine.Acquire(compute.NodeID(id)))
}

// Release decrements the subscription count for id, releasing memory when inactive.
func (e *ComputeEngine) Release(id string) error {
	return mapComputeError(e.engine.Release(compute.NodeID(id)))
}

// SetTimezone updates the timezone and recomputes timezone-sensitive nodes (such as VWAP).
func (e *ComputeEngine) SetTimezone(tz *time.Location) {
	e.engine.SetTimezone(&e.store, tz)
}

// Value returns the finite output value at logical row and output column.
func (e *ComputeEngine) Value(nodeID string, row, output int) (float64, bool) {
	return e.engine.Value(compute.NodeID(nodeID), row, output)
}

// ValueByTime returns the finite output value at the exact bar timestamp and output column.
func (e *ComputeEngine) ValueByTime(nodeID string, timestamp int64, output int) (float64, bool) {
	idx, ok := e.store.Index(timestamp)
	if !ok {
		return 0, false
	}
	return e.engine.Value(compute.NodeID(nodeID), idx, output)
}

func wrapInternalSpec(s compute.NodeSpec, err error, fixedInputs bool) (ComputeNodeSpec, error) {
	if err != nil {
		return ComputeNodeSpec{}, mapComputeError(err)
	}
	inputs := make([]ComputeInput, len(s.Inputs))
	for i, in := range s.Inputs {
		inputs[i] = ComputeInput{Kind: in.Kind, Node: string(in.Node), Output: in.Output}
	}
	outputs := make([]ComputePlotSpec, len(s.Outputs))
	for i, o := range s.Outputs {
		outputs[i] = ComputePlotSpec{
			Name:          o.Name,
			Kind:          fromInternalPlotKind(o.Kind),
			Color:         core.Color(o.DefaultColor),
			NegativeColor: core.Color(o.NegativeColor),
			LineWidth:     o.LineWidth,
			Dashed:        o.Dashed,
		}
	}
	cp := s
	return ComputeNodeSpec{
		ID:                 string(s.ID),
		Label:              s.Label,
		Inputs:             inputs,
		Outputs:            outputs,
		Lookback:           s.Lookback,
		Stateful:           s.Stateful,
		IncrementalPrepend: s.IncrementalPrepend,
		TimezoneSensitive:  s.TimezoneSensitive,
		internalSpec:       &cp,
		fixedInputs:        fixedInputs,
	}, nil
}

// Unified indicator factory family (usable directly in Chart.RegisterIndicator or chained
// via WithID / WithInput / Output in ComputeEngine).

// NewMA constructs a multi-period simple moving average spec (default Close input).
func NewMA(periods ...int) (ComputeNodeSpec, error) {
	s, err := compute.NewMA("", compute.InputRef{Kind: compute.InputClose}, periods...)
	return wrapInternalSpec(s, err, false)
}

// NewEMA constructs a multi-period exponential moving average spec (default Close input).
func NewEMA(periods ...int) (ComputeNodeSpec, error) {
	s, err := compute.NewEMA("", compute.InputRef{Kind: compute.InputClose}, periods...)
	return wrapInternalSpec(s, err, false)
}

// NewBOLL constructs a Bollinger Bands spec (default Close input).
func NewBOLL(period int, mult float64) (ComputeNodeSpec, error) {
	s, err := compute.NewBOLL("", compute.InputRef{Kind: compute.InputClose}, period, mult)
	return wrapInternalSpec(s, err, false)
}

// NewMACD constructs a parameterized MACD spec (default Close input).
func NewMACD(fast, slow, signal int) (ComputeNodeSpec, error) {
	s, err := compute.NewMACD("", compute.InputRef{Kind: compute.InputClose}, fast, slow, signal)
	return wrapInternalSpec(s, err, false)
}

// NewRSI constructs a rolling-window RSI spec (default Close input).
func NewRSI(periods ...int) (ComputeNodeSpec, error) {
	s, err := compute.NewRSI("", compute.InputRef{Kind: compute.InputClose}, periods...)
	return wrapInternalSpec(s, err, false)
}

// NewRSIWilder constructs a Wilder-smoothed RSI spec (default Close input).
func NewRSIWilder(periods ...int) (ComputeNodeSpec, error) {
	s, err := compute.NewRSIWilder("", compute.InputRef{Kind: compute.InputClose}, periods...)
	return wrapInternalSpec(s, err, false)
}

// NewKDJ constructs a parameterized KDJ stochastic spec.
func NewKDJ(period, kSmooth, dSmooth int) (ComputeNodeSpec, error) {
	s, err := compute.NewKDJ("", period, kSmooth, dSmooth)
	return wrapInternalSpec(s, err, true)
}

// NewVOLMA constructs a multi-period volume moving average spec.
func NewVOLMA(periods ...int) (ComputeNodeSpec, error) {
	s, err := compute.NewVOLMA("", periods...)
	return wrapInternalSpec(s, err, true)
}

// NewSAR constructs a Parabolic SAR spec.
func NewSAR(step, maxStep float64) (ComputeNodeSpec, error) {
	s, err := compute.NewSAR("", step, maxStep)
	return wrapInternalSpec(s, err, true)
}

// NewOBV constructs an On-Balance Volume spec with optional EMA smoothing.
func NewOBV(emaPeriod int) (ComputeNodeSpec, error) {
	s, err := compute.NewOBV("", emaPeriod)
	return wrapInternalSpec(s, err, true)
}

// NewCCI constructs a Commodity Channel Index spec.
func NewCCI(period int) (ComputeNodeSpec, error) {
	s, err := compute.NewCCI("", period)
	return wrapInternalSpec(s, err, true)
}

// NewWR constructs a multi-period Williams %R spec.
func NewWR(periods ...int) (ComputeNodeSpec, error) {
	s, err := compute.NewWR("", periods...)
	return wrapInternalSpec(s, err, true)
}

// NewATR constructs an Average True Range spec.
func NewATR(period int) (ComputeNodeSpec, error) {
	s, err := compute.NewATR("", period)
	return wrapInternalSpec(s, err, true)
}

// NewDMI constructs a Directional Movement Index spec.
func NewDMI(period, adxPeriod int) (ComputeNodeSpec, error) {
	s, err := compute.NewDMI("", period, adxPeriod)
	return wrapInternalSpec(s, err, true)
}

// NewVWAP constructs a timezone-aware intraday VWAP spec.
func NewVWAP() ComputeNodeSpec {
	out, _ := wrapInternalSpec(compute.NewVWAP(""), nil, true)
	return out
}
