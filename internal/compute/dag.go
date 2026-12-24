package compute

import (
	"errors"
	"math"
	"slices"
	"time"

	"github.com/shenjing023/KLineChart-nsgo/internal/data"
)

var (
	// ErrInvalidSpec reports an invalid node specification (ID, outputs, inputs, or params).
	ErrInvalidSpec = errors.New("invalid compute node spec")
	// ErrDuplicateNode reports registering an already existing NodeID.
	ErrDuplicateNode = errors.New("duplicate compute node")
	// ErrUnknownNode reports referencing a missing NodeID.
	ErrUnknownNode = errors.New("unknown compute node")
	// ErrCycle reports a cyclic dependency in the compute DAG.
	ErrCycle = errors.New("cyclic compute DAG dependency")
	// ErrNodeInUse reports removing or shrinking a node still referenced by downstream nodes.
	ErrNodeInUse = errors.New("compute node is referenced by downstream nodes")
)

// NodeID uniquely identifies a node in a compute Engine.
type NodeID string

// InputKind identifies a scalar input stream for a compute node.
type InputKind uint8

const (
	// InputClose reads Bar.Close from the primary store.
	InputClose InputKind = iota
	// InputOpen reads Bar.Open from the primary store.
	InputOpen
	// InputHigh reads Bar.High from the primary store.
	InputHigh
	// InputLow reads Bar.Low from the primary store.
	InputLow
	// InputVolume reads Bar.Volume from the primary store.
	InputVolume
	// InputTypicalPrice reads (High + Low + Close) / 3 from the primary store.
	InputTypicalPrice
	// InputNodeOutput reads an upstream compute node's output column.
	InputNodeOutput
)

// InputRef binds one scalar input stream.
type InputRef struct {
	Kind   InputKind
	Node   NodeID
	Output int
}

// PlotKind identifies how an output column is visualized.
type PlotKind uint8

const (
	// PlotLine draws a continuous line broken at NaN.
	PlotLine PlotKind = iota
	// PlotHistogram draws zero-based bars.
	PlotHistogram
	// PlotDot draws isolated markers (e.g. Parabolic SAR).
	PlotDot
)

// OutputSpec describes one output column of a compute node.
type OutputSpec struct {
	Name          string
	Kind          PlotKind
	DefaultColor  uint32
	NegativeColor uint32
	LineWidth     float64
	Dashed        bool
}

// SeriesView provides zero-interface-dispatch read access to an input stream.
type SeriesView struct {
	kind  InputKind
	store *data.Store
	out   *OutputStore
	plot  int
}

// Len returns the length of the backing series.
func (v SeriesView) Len() int {
	if v.kind == InputNodeOutput {
		if v.out == nil {
			return 0
		}
		return v.out.Len()
	}
	if v.store == nil {
		return 0
	}
	return v.store.Len()
}

// At returns the scalar value at logical row i.
func (v SeriesView) At(i int) float64 {
	switch v.kind {
	case InputClose:
		return v.store.Close(i)
	case InputOpen:
		return v.store.Open(i)
	case InputHigh:
		return v.store.High(i)
	case InputLow:
		return v.store.Low(i)
	case InputVolume:
		return v.store.Volume(i)
	case InputTypicalPrice:
		return (v.store.High(i) + v.store.Low(i) + v.store.Close(i)) / 3
	case InputNodeOutput:
		if v.out == nil {
			return math.NaN()
		}
		return v.out.Value(i, v.plot)
	default:
		return math.NaN()
	}
}

// Context carries runtime environment passed to kernels.
type Context struct {
	Timezone *time.Location
}

// Kernel executes one compute node over primary data and resolved upstream views.
type Kernel interface {
	ComputeRange(ctx Context, src *data.Store, inputs []SeriesView, out *OutputStore, from, to int, fullReset bool)
	UpdateTail(ctx Context, src *data.Store, inputs []SeriesView, out *OutputStore, appended bool)
}

// NodeSpec declaratively registers one node in the compute DAG.
type NodeSpec struct {
	ID                 NodeID
	Label              string
	Inputs             []InputRef
	Outputs            []OutputSpec
	Lookback           int
	Stateful           bool
	IncrementalPrepend bool
	TimezoneSensitive  bool
	Factory            func() Kernel
}

type dagNode struct {
	spec       NodeSpec
	kernel     Kernel
	out        *OutputStore
	directRefs int
	activeRefs int // directRefs + count of active downstream nodes depending on this node
	ready      bool
	inputsBuf  []SeriesView
}

// Engine manages a synchronous, cycle-free compute DAG over one primary data.Store.
type Engine struct {
	tz    *time.Location
	store *data.Store
	nodes map[NodeID]*dagNode
	order []NodeID // topological order (parents before children)
}

// NewEngine creates an empty compute DAG engine with timezone tz (defaults to UTC).
func NewEngine(tz *time.Location) *Engine {
	if tz == nil {
		tz = time.UTC
	}
	return &Engine{
		tz:    tz,
		nodes: make(map[NodeID]*dagNode),
	}
}

// Timezone returns the active timezone used by timezone-sensitive nodes (e.g. VWAP).
func (e *Engine) Timezone() *time.Location { return e.tz }

func (e *Engine) ctx() Context { return Context{Timezone: e.tz} }

func validateSpec(spec NodeSpec, nodes map[NodeID]*dagNode, allowSelf NodeID) error {
	if spec.ID == "" || len(spec.Outputs) == 0 || len(spec.Outputs) > 8 || spec.Factory == nil {
		return ErrInvalidSpec
	}
	if spec.Lookback < 1 || spec.Lookback > 10_000 {
		return ErrInvalidSpec
	}
	for _, in := range spec.Inputs {
		if in.Kind > InputNodeOutput {
			return ErrInvalidSpec
		}
		if in.Kind != InputNodeOutput {
			continue
		}
		if in.Node == "" || in.Node == spec.ID {
			return ErrCycle
		}
		parent, ok := nodes[in.Node]
		if !ok {
			return ErrUnknownNode
		}
		if in.Output < 0 || in.Output >= len(parent.spec.Outputs) {
			return ErrInvalidSpec
		}
	}
	_ = allowSelf
	return nil
}

// ValidateSpec validates standalone NodeSpec fields (output count, lookback, factory, input kinds).
func ValidateSpec(spec NodeSpec) error {
	if spec.ID == "" || len(spec.Outputs) == 0 || len(spec.Outputs) > 8 || spec.Factory == nil {
		return ErrInvalidSpec
	}
	if spec.Lookback < 1 || spec.Lookback > 10_000 {
		return ErrInvalidSpec
	}
	for _, in := range spec.Inputs {
		if in.Kind > InputNodeOutput {
			return ErrInvalidSpec
		}
		if in.Kind == InputNodeOutput && (in.Node == "" || in.Node == spec.ID || in.Output < 0) {
			return ErrInvalidSpec
		}
	}
	if spec.Factory() == nil {
		return ErrInvalidSpec
	}
	return nil
}

func topoSort(nodes map[NodeID]*dagNode) ([]NodeID, error) {
	inDeg := make(map[NodeID]int, len(nodes))
	children := make(map[NodeID][]NodeID, len(nodes))
	for id := range nodes {
		inDeg[id] = 0
	}
	for id, n := range nodes {
		seen := make(map[NodeID]bool, len(n.spec.Inputs))
		for _, in := range n.spec.Inputs {
			if in.Kind != InputNodeOutput || seen[in.Node] {
				continue
			}
			seen[in.Node] = true
			inDeg[id]++
			children[in.Node] = append(children[in.Node], id)
		}
	}

	ready := make([]NodeID, 0, len(nodes))
	for id, deg := range inDeg {
		if deg == 0 {
			ready = append(ready, id)
		}
	}
	slices.Sort(ready)

	order := make([]NodeID, 0, len(nodes))
	for len(ready) > 0 {
		cur := ready[0]
		ready = ready[1:]
		order = append(order, cur)
		kids := children[cur]
		slices.Sort(kids)
		for _, k := range kids {
			inDeg[k]--
			if inDeg[k] == 0 {
				ready = append(ready, k)
			}
		}
	}
	if len(order) != len(nodes) {
		return nil, ErrCycle
	}
	return order, nil
}

// AddNode validates and inserts a new node into the DAG with directRefs = 1 (active).
func (e *Engine) AddNode(spec NodeSpec) error {
	return e.addNodeWithRefs(spec, 1)
}

// AddDormantNode validates and inserts a node with directRefs = 0 (allocates nothing until acquired).
func (e *Engine) AddDormantNode(spec NodeSpec) error {
	return e.addNodeWithRefs(spec, 0)
}

func (e *Engine) addNodeWithRefs(spec NodeSpec, refs int) error {
	if _, exists := e.nodes[spec.ID]; exists {
		return ErrDuplicateNode
	}
	if err := validateSpec(spec, e.nodes, ""); err != nil {
		return err
	}
	k := spec.Factory()
	if k == nil {
		return ErrInvalidSpec
	}
	specCopy := cloneSpec(spec)
	node := &dagNode{
		spec:       specCopy,
		kernel:     k,
		out:        NewOutputStore(len(specCopy.Outputs)),
		directRefs: refs,
		inputsBuf:  make([]SeriesView, len(specCopy.Inputs)),
	}
	e.nodes[specCopy.ID] = node
	order, err := topoSort(e.nodes)
	if err != nil {
		delete(e.nodes, specCopy.ID)
		return err
	}
	e.order = order
	e.recomputeActiveRefs()
	e.materializeWokenNodes()
	return nil
}

// UpdateNode atomically replaces an existing node's specification and recomputes
// the updated node and all active downstream dependents.
func (e *Engine) UpdateNode(spec NodeSpec) error {
	old, exists := e.nodes[spec.ID]
	if !exists {
		return ErrUnknownNode
	}
	if err := validateSpec(spec, e.nodes, spec.ID); err != nil {
		return err
	}
	// Ensure existing downstream nodes remain within the new output column count.
	for id, n := range e.nodes {
		if id == spec.ID {
			continue
		}
		for _, in := range n.spec.Inputs {
			if in.Kind == InputNodeOutput && in.Node == spec.ID && in.Output >= len(spec.Outputs) {
				return ErrNodeInUse
			}
		}
	}
	k := spec.Factory()
	if k == nil {
		return ErrInvalidSpec
	}
	specCopy := cloneSpec(spec)
	replacement := &dagNode{
		spec:       specCopy,
		kernel:     k,
		out:        NewOutputStore(len(specCopy.Outputs)),
		directRefs: old.directRefs,
		inputsBuf:  make([]SeriesView, len(specCopy.Inputs)),
	}
	e.nodes[specCopy.ID] = replacement
	order, err := topoSort(e.nodes)
	if err != nil {
		e.nodes[specCopy.ID] = old
		return err
	}
	e.order = order
	e.recomputeActiveRefs()
	e.materializeWokenNodes()
	e.recomputeSubgraph(specCopy.ID)
	return nil
}

// RemoveNode removes id if no other node depends on it.
func (e *Engine) RemoveNode(id NodeID) error {
	if _, exists := e.nodes[id]; !exists {
		return ErrUnknownNode
	}
	for otherID, n := range e.nodes {
		if otherID == id {
			continue
		}
		for _, in := range n.spec.Inputs {
			if in.Kind == InputNodeOutput && in.Node == id {
				return ErrNodeInUse
			}
		}
	}
	delete(e.nodes, id)
	order, _ := topoSort(e.nodes)
	e.order = order
	e.recomputeActiveRefs()
	return nil
}

// Acquire increments the direct subscription count for id, waking it and its
// upstream dependencies if they were dormant.
func (e *Engine) Acquire(id NodeID) error {
	n, ok := e.nodes[id]
	if !ok {
		return ErrUnknownNode
	}
	n.directRefs++
	e.recomputeActiveRefs()
	e.materializeWokenNodes()
	return nil
}

// Release decrements the direct subscription count for id, releasing output
// memory for any node whose transitive active ref count reaches zero.
func (e *Engine) Release(id NodeID) error {
	n, ok := e.nodes[id]
	if !ok {
		return ErrUnknownNode
	}
	if n.directRefs > 0 {
		n.directRefs--
	}
	e.recomputeActiveRefs()
	return nil
}

// Active reports whether id currently has active subscribers (directly or transitively).
func (e *Engine) Active(id NodeID) bool {
	n, ok := e.nodes[id]
	return ok && n.activeRefs > 0
}

// Output returns the backing OutputStore for id, or nil if unknown or dormant.
func (e *Engine) Output(id NodeID) *OutputStore {
	n, ok := e.nodes[id]
	if !ok || n.activeRefs == 0 {
		return nil
	}
	return n.out
}

// Value returns the finite output value at (row, plot) for node id.
func (e *Engine) Value(id NodeID, row, plot int) (float64, bool) {
	out := e.Output(id)
	if out == nil {
		return 0, false
	}
	v := out.Value(row, plot)
	if !data.Finite(v) {
		return 0, false
	}
	return v, true
}

// Spec returns a copy of the registered NodeSpec for id.
func (e *Engine) Spec(id NodeID) (NodeSpec, bool) {
	n, ok := e.nodes[id]
	if !ok {
		return NodeSpec{}, false
	}
	return cloneSpec(n.spec), true
}

// Nodes returns all registered NodeIDs in topological order.
func (e *Engine) Nodes() []NodeID {
	return append([]NodeID(nil), e.order...)
}

func cloneSpec(s NodeSpec) NodeSpec {
	s.Inputs = append([]InputRef(nil), s.Inputs...)
	s.Outputs = append([]OutputSpec(nil), s.Outputs...)
	return s
}

func (e *Engine) recomputeActiveRefs() {
	for _, n := range e.nodes {
		n.activeRefs = n.directRefs
	}
	// Walk reverse topological order so downstream activity propagates to parents.
	for i := len(e.order) - 1; i >= 0; i-- {
		n := e.nodes[e.order[i]]
		if n.activeRefs == 0 {
			continue
		}
		seen := make(map[NodeID]bool, len(n.spec.Inputs))
		for _, in := range n.spec.Inputs {
			if in.Kind != InputNodeOutput || seen[in.Node] {
				continue
			}
			seen[in.Node] = true
			e.nodes[in.Node].activeRefs++
		}
	}
	for _, n := range e.nodes {
		if n.activeRefs == 0 && (n.ready || n.out.Len() > 0) {
			n.out.Clear()
			n.kernel = n.spec.Factory()
			n.ready = false
		}
	}
}

func (e *Engine) resolveInputs(n *dagNode) []SeriesView {
	for i, ref := range n.spec.Inputs {
		if ref.Kind == InputNodeOutput {
			n.inputsBuf[i] = SeriesView{
				kind: InputNodeOutput,
				out:  e.nodes[ref.Node].out,
				plot: ref.Output,
			}
		} else {
			n.inputsBuf[i] = SeriesView{
				kind:  ref.Kind,
				store: e.store,
			}
		}
	}
	return n.inputsBuf
}

func (e *Engine) computeFullNode(n *dagNode) {
	if e.store == nil || e.store.Len() == 0 {
		n.out.Clear()
		n.kernel = n.spec.Factory()
		n.ready = false
		return
	}
	count := e.store.Len()
	n.out.Reset(count)
	inputs := e.resolveInputs(n)
	n.kernel.ComputeRange(e.ctx(), e.store, inputs, n.out, 0, count, true)
	n.out.RebuildAllAgg()
	n.ready = true
}

func (e *Engine) materializeWokenNodes() {
	for _, id := range e.order {
		n := e.nodes[id]
		if n.activeRefs > 0 && !n.ready {
			e.computeFullNode(n)
		}
	}
}

func (e *Engine) recomputeSubgraph(root NodeID) {
	dirty := map[NodeID]bool{root: true}
	for _, id := range e.order {
		n := e.nodes[id]
		if !dirty[id] {
			for _, in := range n.spec.Inputs {
				if in.Kind == InputNodeOutput && dirty[in.Node] {
					dirty[id] = true
					break
				}
			}
		}
		if !dirty[id] {
			continue
		}
		if n.activeRefs > 0 {
			e.computeFullNode(n)
		} else {
			n.out.Clear()
			n.ready = false
		}
	}
}

// Reset binds src and recomputes all active nodes in topological order.
func (e *Engine) Reset(src *data.Store) {
	e.store = src
	for _, id := range e.order {
		n := e.nodes[id]
		if n.activeRefs == 0 {
			n.out.Clear()
			n.ready = false
			continue
		}
		e.computeFullNode(n)
	}
}

// Prepend propagates an added-bar history prepend through the DAG in topological
// order, expanding dirty prefixes across stateless windows and performing full
// recomputation for stateful, non-incremental, or stateful-dependent nodes.
func (e *Engine) Prepend(src *data.Store, added int) {
	e.store = src
	if added <= 0 {
		return
	}
	total := 0
	if src != nil {
		total = src.Len()
	}
	if total == 0 {
		e.Reset(src)
		return
	}

	dirtyEnd := make(map[NodeID]int, len(e.order))
	fullReset := make(map[NodeID]bool, len(e.order))

	for _, id := range e.order {
		n := e.nodes[id]
		if n.activeRefs == 0 {
			n.out.Clear()
			n.ready = false
			continue
		}
		needFull := !n.ready || n.spec.Stateful || !n.spec.IncrementalPrepend || n.out.Len()+added != total
		maxParentDirty := added
		for _, in := range n.spec.Inputs {
			if in.Kind != InputNodeOutput {
				continue
			}
			if fullReset[in.Node] {
				needFull = true
				break
			}
			if d := dirtyEnd[in.Node]; d > maxParentDirty {
				maxParentDirty = d
			}
		}
		if needFull {
			e.computeFullNode(n)
			fullReset[id] = true
			dirtyEnd[id] = total
			continue
		}

		end := min(total, maxParentDirty+n.spec.Lookback-1)
		n.out.PrependGrow(added)
		inputs := e.resolveInputs(n)
		n.kernel.ComputeRange(e.ctx(), src, inputs, n.out, 0, end, false)
		n.out.RebuildAggRange(0, end)
		dirtyEnd[id] = end
	}
}

// UpdateTail updates all active nodes for the latest bar (replacement or append).
func (e *Engine) UpdateTail(src *data.Store, appended bool) {
	e.store = src
	if src == nil || src.Len() == 0 {
		e.Reset(src)
		return
	}
	total := src.Len()
	for _, id := range e.order {
		n := e.nodes[id]
		if n.activeRefs == 0 {
			continue
		}
		if !n.ready {
			e.computeFullNode(n)
			continue
		}
		if appended {
			if n.out.Len() != total-1 {
				e.computeFullNode(n)
				continue
			}
			n.out.AppendRow()
		} else {
			if n.out.Len() != total {
				e.computeFullNode(n)
				continue
			}
			n.out.ClearRow(total - 1)
		}
		inputs := e.resolveInputs(n)
		n.kernel.UpdateTail(e.ctx(), src, inputs, n.out, appended)
		n.out.RebuildAggAt(total - 1)
	}
}

// SetTimezone updates the active timezone and recomputes only timezone-sensitive
// nodes and their downstream dependents.
func (e *Engine) SetTimezone(src *data.Store, tz *time.Location) {
	if tz == nil {
		tz = time.UTC
	}
	if src != nil {
		e.store = src
	}
	if e.tz == tz {
		return
	}
	e.tz = tz
	dirty := make(map[NodeID]bool)
	for _, id := range e.order {
		n := e.nodes[id]
		if n.spec.TimezoneSensitive {
			dirty[id] = true
		} else {
			for _, in := range n.spec.Inputs {
				if in.Kind == InputNodeOutput && dirty[in.Node] {
					dirty[id] = true
					break
				}
			}
		}
		if dirty[id] {
			if n.activeRefs > 0 {
				e.computeFullNode(n)
			} else {
				n.out.Clear()
				n.ready = false
			}
		}
	}
}
