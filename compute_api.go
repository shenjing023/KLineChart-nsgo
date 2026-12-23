package klinechart

import (
	"errors"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/compute"
	"github.com/shenjing023/KLineChart-nsgo/internal/data"
)

// ComputeInputKind selects a scalar input stream for a compute DAG node.
type ComputeInputKind uint8

const (
	// ComputeInputClose reads Bar.Close.
	ComputeInputClose ComputeInputKind = iota
	// ComputeInputOpen reads Bar.Open.
	ComputeInputOpen
	// ComputeInputHigh reads Bar.High.
	ComputeInputHigh
	// ComputeInputLow reads Bar.Low.
	ComputeInputLow
	// ComputeInputVolume reads Bar.Volume.
	ComputeInputVolume
	// ComputeInputTypicalPrice reads (High + Low + Close) / 3.
	ComputeInputTypicalPrice
	// ComputeInputNodeOutput reads an upstream compute node's output column.
	ComputeInputNodeOutput
)

// ComputeInput references either a primary OHLCV field or an upstream node output.
type ComputeInput struct {
	Kind   ComputeInputKind
	Node   string
	Output int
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
}

// ComputeEngine exposes the synchronous compute DAG and chunked OHLCV store
// through the public klinechart package without leaking internal types.
type ComputeEngine struct {
	store  data.Store
	engine *compute.Engine
}

// NewComputeEngine creates a ComputeEngine using timezone tz (defaults to UTC).
func NewComputeEngine(tz *time.Location) *ComputeEngine {
	return &ComputeEngine{
		engine: compute.NewEngine(tz),
	}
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

func toDataBars(bars []Bar) []data.Bar {
	out := make([]data.Bar, len(bars))
	for i, b := range bars {
		out[i] = data.Bar{
			Timestamp: b.Timestamp,
			Open:      b.Open,
			High:      b.High,
			Low:       b.Low,
			Close:     b.Close,
			Volume:    b.Volume,
		}
	}
	return out
}

func toDataBar(b Bar) data.Bar {
	return data.Bar{
		Timestamp: b.Timestamp,
		Open:      b.Open,
		High:      b.High,
		Low:       b.Low,
		Close:     b.Close,
		Volume:    b.Volume,
	}
}

func toInternalInput(in ComputeInput) compute.InputRef {
	return compute.InputRef{
		Kind:   compute.InputKind(in.Kind),
		Node:   compute.NodeID(in.Node),
		Output: in.Output,
	}
}

type barViewAdapter struct {
	src *data.Store
}

func (a barViewAdapter) Len() int { return a.src.Len() }
func (a barViewAdapter) Bar(i int) Bar {
	b := a.src.Bar(i)
	return Bar{
		Timestamp: b.Timestamp,
		Open:      b.Open,
		High:      b.High,
		Low:       b.Low,
		Close:     b.Close,
		Volume:    b.Volume,
	}
}

type seriesViewAdapter struct {
	view compute.SeriesView
}

func (a seriesViewAdapter) Len() int         { return a.view.Len() }
func (a seriesViewAdapter) At(i int) float64 { return a.view.At(i) }

type customKernelAdapter struct {
	kernel ComputeKernel
}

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

func toInternalPlotKind(k PlotKind) compute.PlotKind {
	switch k {
	case PlotHistogram:
		return compute.PlotHistogram
	case PlotDot:
		return compute.PlotDot
	case PlotLine:
		return compute.PlotLine
	default:
		return compute.PlotLine
	}
}

func toInternalNodeSpec(spec ComputeNodeSpec) (compute.NodeSpec, error) {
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
		outputs[i] = compute.OutputSpec{
			Name:          o.Name,
			Kind:          toInternalPlotKind(o.Kind),
			DefaultColor:  uint32(o.Color),
			NegativeColor: uint32(o.NegativeColor),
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

// Len returns the number of bars stored in the compute engine.
func (e *ComputeEngine) Len() int { return e.store.Len() }

// ReplaceBars atomically replaces all bars and recomputes active DAG nodes.
func (e *ComputeEngine) ReplaceBars(bars []Bar) error {
	if err := e.store.Replace(toDataBars(bars)); err != nil {
		return mapComputeError(err)
	}
	e.engine.Reset(&e.store)
	return nil
}

// PrependBars atomically prepends an older history page and propagates updates through the DAG.
func (e *ComputeEngine) PrependBars(page []Bar) error {
	if err := e.store.Prepend(toDataBars(page)); err != nil {
		return mapComputeError(err)
	}
	e.engine.Prepend(&e.store, len(page))
	return nil
}

// UpdateBar replaces the latest bar or appends a newer bar and updates active DAG nodes.
func (e *ComputeEngine) UpdateBar(b Bar) (appended, changed bool, err error) {
	appended, changed, err = e.store.Update(toDataBar(b))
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
	s, err := toInternalNodeSpec(spec)
	if err != nil {
		return mapComputeError(err)
	}
	return mapComputeError(e.engine.AddNode(s))
}

// UpdateNode atomically replaces an existing node spec and recomputes affected downstream nodes.
func (e *ComputeEngine) UpdateNode(spec ComputeNodeSpec) error {
	s, err := toInternalNodeSpec(spec)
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

func wrapInternalSpec(s compute.NodeSpec, err error) (ComputeNodeSpec, error) {
	if err != nil {
		return ComputeNodeSpec{}, mapComputeError(err)
	}
	cp := s
	return ComputeNodeSpec{
		ID:                 string(s.ID),
		Label:              s.Label,
		Lookback:           s.Lookback,
		Stateful:           s.Stateful,
		IncrementalPrepend: s.IncrementalPrepend,
		TimezoneSensitive:  s.TimezoneSensitive,
		internalSpec:       &cp,
	}, nil
}

// ComputeMA constructs a public DAG node spec for a multi-period SMA on input.
func ComputeMA(id string, input ComputeInput, periods ...int) (ComputeNodeSpec, error) {
	s, err := compute.NewMA(compute.NodeID(id), toInternalInput(input), periods...)
	return wrapInternalSpec(s, err)
}

// ComputeEMA constructs a public DAG node spec for a multi-period EMA on input.
func ComputeEMA(id string, input ComputeInput, periods ...int) (ComputeNodeSpec, error) {
	s, err := compute.NewEMA(compute.NodeID(id), toInternalInput(input), periods...)
	return wrapInternalSpec(s, err)
}

// ComputeMACD constructs a public DAG node spec for MACD on input.
func ComputeMACD(id string, input ComputeInput, fast, slow, signal int) (ComputeNodeSpec, error) {
	s, err := compute.NewMACD(compute.NodeID(id), toInternalInput(input), fast, slow, signal)
	return wrapInternalSpec(s, err)
}

// ComputeBOLL constructs a public DAG node spec for Bollinger Bands on input.
func ComputeBOLL(id string, input ComputeInput, period int, mult float64) (ComputeNodeSpec, error) {
	s, err := compute.NewBOLL(compute.NodeID(id), toInternalInput(input), period, mult)
	return wrapInternalSpec(s, err)
}

// ComputeRSI constructs a public DAG node spec for rolling-window RSI on input.
func ComputeRSI(id string, input ComputeInput, periods ...int) (ComputeNodeSpec, error) {
	s, err := compute.NewRSI(compute.NodeID(id), toInternalInput(input), periods...)
	return wrapInternalSpec(s, err)
}

// ComputeRSIWilder constructs a public DAG node spec for Wilder-smoothed RSI on input.
func ComputeRSIWilder(id string, input ComputeInput, periods ...int) (ComputeNodeSpec, error) {
	s, err := compute.NewRSIWilder(compute.NodeID(id), toInternalInput(input), periods...)
	return wrapInternalSpec(s, err)
}

// ComputeKDJ constructs a public DAG node spec for KDJ.
func ComputeKDJ(id string, period, kSmooth, dSmooth int) (ComputeNodeSpec, error) {
	s, err := compute.NewKDJ(compute.NodeID(id), period, kSmooth, dSmooth)
	return wrapInternalSpec(s, err)
}

// ComputeVOLMA constructs a public DAG node spec for volume MA.
func ComputeVOLMA(id string, periods ...int) (ComputeNodeSpec, error) {
	s, err := compute.NewVOLMA(compute.NodeID(id), periods...)
	return wrapInternalSpec(s, err)
}

// ComputeSAR constructs a public DAG node spec for Parabolic SAR.
func ComputeSAR(id string, step, maxStep float64) (ComputeNodeSpec, error) {
	s, err := compute.NewSAR(compute.NodeID(id), step, maxStep)
	return wrapInternalSpec(s, err)
}

// ComputeOBV constructs a public DAG node spec for OBV.
func ComputeOBV(id string, emaPeriod int) (ComputeNodeSpec, error) {
	s, err := compute.NewOBV(compute.NodeID(id), emaPeriod)
	return wrapInternalSpec(s, err)
}

// ComputeCCI constructs a public DAG node spec for CCI.
func ComputeCCI(id string, period int) (ComputeNodeSpec, error) {
	s, err := compute.NewCCI(compute.NodeID(id), period)
	return wrapInternalSpec(s, err)
}

// ComputeWR constructs a public DAG node spec for Williams %R.
func ComputeWR(id string, periods ...int) (ComputeNodeSpec, error) {
	s, err := compute.NewWR(compute.NodeID(id), periods...)
	return wrapInternalSpec(s, err)
}

// ComputeATR constructs a public DAG node spec for ATR.
func ComputeATR(id string, period int) (ComputeNodeSpec, error) {
	s, err := compute.NewATR(compute.NodeID(id), period)
	return wrapInternalSpec(s, err)
}

// ComputeDMI constructs a public DAG node spec for DMI.
func ComputeDMI(id string, period, adxPeriod int) (ComputeNodeSpec, error) {
	s, err := compute.NewDMI(compute.NodeID(id), period, adxPeriod)
	return wrapInternalSpec(s, err)
}

// ComputeVWAP constructs a public DAG node spec for timezone-aware intraday VWAP.
func ComputeVWAP(id string) ComputeNodeSpec {
	s := compute.NewVWAP(compute.NodeID(id))
	out, _ := wrapInternalSpec(s, nil)
	return out
}
