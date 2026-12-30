package klinechart

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
	"github.com/shenjing023/KLineChart-nsgo/model"
)

// Pure value types re-exported as zero-copy aliases from the zero-dependency model leaf package.
type (
	// Bar is one OHLCV row. Timestamp is the opening time in Unix milliseconds.
	Bar = model.Bar
	// Range is a zero-based half-open index interval [From, To).
	Range = model.Range
	// Bounds holds an explicit vertical scale interval [Low, High].
	Bounds = model.Bounds
	// Anchor persists one overlay vertex in data coordinates, supporting future whitespace via OffsetBars > 0.
	Anchor = model.Anchor
	// PlotPoint is a chart-local logical coordinate in points.
	PlotPoint = model.Point
	// OverlayRect is an axis-aligned rectangle in logical points for plugin painting.
	OverlayRect = model.Rect
	// OverlaySegment is a line segment in logical points for plugin painting.
	OverlaySegment = model.Segment
	// PaneID identifies a chart pane.
	PaneID = model.PaneID
	// AxisID identifies a Y axis within a pane.
	AxisID = model.AxisID
	// SeriesID identifies a rendered series attached to a pane and axis.
	SeriesID = model.SeriesID
	// AxisSide selects where an axis renders its tick gutter.
	AxisSide = model.AxisSide
	// ScaleMode selects vertical value projection.
	ScaleMode = model.ScaleMode
	// AlignMode selects how a comparison symbol maps timestamps onto the primary timeline.
	AlignMode = model.AlignMode
	// MagnetMode controls OHLC magnetic snapping while placing or dragging anchors.
	MagnetMode = model.MagnetMode
	// ToolMode selects the active interactive chart tool.
	ToolMode = model.ToolMode
	// ComputeInputKind selects a scalar input stream for a compute DAG node.
	ComputeInputKind = model.InputKind
	// MarkerPosition places a BarMarker above or below a candle.
	MarkerPosition = model.MarkerPosition
	// MarkerShape selects a BarMarker glyph.
	MarkerShape = model.MarkerGlyph
)

// Built-in pane and axis identifiers.
const (
	PricePane   = model.PricePane
	VolumePane  = model.VolumePane
	DefaultAxis = model.DefaultAxis
)

// AxisSide constants.
const (
	AxisRight   = model.AxisRight
	AxisLeft    = model.AxisLeft
	AxisOverlay = model.AxisOverlay
)

// ScaleMode constants.
const (
	ScaleLinear  = model.ScaleLinear
	ScaleLog     = model.ScaleLog
	ScalePercent = model.ScalePercent
)

// AlignMode constants.
const (
	AlignExact = model.AlignExact
	AlignFloor = model.AlignFloor
)

// MagnetMode constants.
const (
	MagnetOff    = model.MagnetOff
	MagnetWeak   = model.MagnetWeak
	MagnetStrong = model.MagnetStrong
)

// ToolMode constants.
const (
	ToolIdle    = model.ToolIdle
	ToolDrawing = model.ToolDrawing
	ToolMeasure = model.ToolMeasure
	ToolBoxZoom = model.ToolBoxZoom
)

// ComputeInputKind constants.
const (
	ComputeInputClose        = model.InputClose
	ComputeInputOpen         = model.InputOpen
	ComputeInputHigh         = model.InputHigh
	ComputeInputLow          = model.InputLow
	ComputeInputVolume       = model.InputVolume
	ComputeInputTypicalPrice = model.InputTypicalPrice
	ComputeInputNodeOutput   = model.InputNodeOutput
)

// MarkerPosition constants.
const (
	MarkerAboveBar = model.MarkerAboveBar
	MarkerBelowBar = model.MarkerBelowBar
)

// MarkerShape constants.
const (
	MarkerArrowUp   = model.MarkerArrowUp
	MarkerArrowDown = model.MarkerArrowDown
	MarkerCircle    = model.MarkerCircle
	MarkerSquare    = model.MarkerSquare
	MarkerText      = model.MarkerText
)

// PriceStyle selects how the primary OHLC series renders.
type PriceStyle string

const (
	// PriceCandles renders filled candlesticks.
	PriceCandles PriceStyle = "candles"
	// PriceHollow renders hollow rising and filled falling candlesticks.
	PriceHollow PriceStyle = "hollow"
	// PriceOHLC renders classic OHLC tick bars.
	PriceOHLC PriceStyle = "ohlc"
	// PriceLine renders a continuous close-price line.
	PriceLine PriceStyle = "line"
	// PriceArea renders a close-price line with area fill.
	PriceArea PriceStyle = "area"
)

// TooltipMode controls cursor OHLCV readout presentation.
type TooltipMode string

const (
	// TooltipFloating renders a floating card following the crosshair.
	TooltipFloating TooltipMode = "floating"
	// TooltipFixed renders a fixed single-line readout along the top edge.
	TooltipFixed TooltipMode = "fixed"
	// TooltipNone disables the OHLCV tooltip.
	TooltipNone TooltipMode = "none"
)

// PlotKind identifies how an indicator output column renders.
type PlotKind string

const (
	// PlotLine draws a continuous polyline.
	PlotLine PlotKind = "line"
	// PlotHistogram draws zero-anchored histogram bars.
	PlotHistogram PlotKind = "histogram"
	// PlotDot draws discrete dots.
	PlotDot PlotKind = "dot"
)

// Options customizes a Chart. Comparable for host state/map keys.
type Options struct {
	Height        core.Points
	TestID        string
	Label         string
	Timezone      *time.Location
	PriceDecimals *int
	Theme         *Theme
}

// Theme contains chart colors. Preserves positional layout and comparability.
type Theme struct {
	Background, Grid, Text, Muted, Rising, Falling, Unchanged, Cursor, Tooltip core.Color
	Average                                                                    [3]core.Color
}

// DarkTheme returns the default dark palette.
func DarkTheme() Theme { return fromRenderTheme(render.DarkTheme()) }

// LightTheme returns the default light palette.
func LightTheme() Theme { return fromRenderTheme(render.LightTheme()) }

func fromRenderTheme(t render.Theme) Theme {
	return Theme{
		Background: core.Color(t.Background),
		Grid:       core.Color(t.Grid),
		Text:       core.Color(t.Text),
		Muted:      core.Color(t.Muted),
		Rising:     core.Color(t.Rising),
		Falling:    core.Color(t.Falling),
		Unchanged:  core.Color(t.Unchanged),
		Cursor:     core.Color(t.Cursor),
		Tooltip:    core.Color(t.Tooltip),
		Average: [3]core.Color{
			core.Color(t.Average[0]),
			core.Color(t.Average[1]),
			core.Color(t.Average[2]),
		},
	}
}

// colorResolver converts a public NSGo color into the internal RGBA color.
type colorResolver func(core.Color) gfx.Color

// resolveColor resolves NSGo semantic colors against the chart's scope palette
// before truncating the uint64 representation to the internal RGBA layout.
func (c *Chart) resolveColor(col core.Color) gfx.Color {
	if col.IsDeferred() {
		col = c.scope.ResolveColor(col)
	}
	return gfx.Color(col)
}

func (c *Chart) renderTheme() render.Theme {
	return render.Theme{
		Background: c.resolveColor(c.theme.Background),
		Grid:       c.resolveColor(c.theme.Grid),
		Text:       c.resolveColor(c.theme.Text),
		Muted:      c.resolveColor(c.theme.Muted),
		Rising:     c.resolveColor(c.theme.Rising),
		Falling:    c.resolveColor(c.theme.Falling),
		Unchanged:  c.resolveColor(c.theme.Unchanged),
		Cursor:     c.resolveColor(c.theme.Cursor),
		Tooltip:    c.resolveColor(c.theme.Tooltip),
		Average: [3]gfx.Color{
			c.resolveColor(c.theme.Average[0]),
			c.resolveColor(c.theme.Average[1]),
			c.resolveColor(c.theme.Average[2]),
		},
	}
}

// Series identifies the active symbol and interval loaded in a Chart.
type Series struct {
	Symbol   string
	Interval string
}

// DataPoint addresses one point in chart data coordinates (supporting future OffsetBars).
type DataPoint struct {
	Pane       PaneID
	Axis       AxisID
	Timestamp  int64
	OffsetBars int
	Value      float64
}

// PaneOptions configures a custom sub-pane.
type PaneOptions struct {
	ID     PaneID
	Label  string
	Weight float64
}

// AxisOptions configures an additional Y axis (AxisLeft or AxisOverlay) on a pane.
type AxisOptions struct {
	ID               AxisID
	Side             AxisSide
	Mode             ScaleMode
	PinZero          bool
	Precision        int
	UnitSuffix       string
	TopMarginFrac    float64
	BottomMarginFrac float64
}

// BarMarker attaches an annotation glyph/text to a bar timestamp.
type BarMarker struct {
	Pane      PaneID
	Axis      AxisID
	Timestamp int64
	Position  MarkerPosition
	Shape     MarkerShape
	Color     core.Color
	Text      string
}

// VolumeStyle customizes one volume bar's color and fill mode.
type VolumeStyle struct {
	Color  core.Color
	Hollow bool
	Custom bool
}

// VolumeStyleFunc optionally styles individual volume bars.
type VolumeStyleFunc func(bar Bar, index int) VolumeStyle

func toRenderPriceStyle(s PriceStyle) render.PriceStyle {
	switch s {
	case PriceHollow:
		return render.PriceHollow
	case PriceOHLC:
		return render.PriceOHLC
	case PriceLine:
		return render.PriceLine
	case PriceArea:
		return render.PriceArea
	default:
		return render.PriceCandles
	}
}

func toRenderTooltipMode(m TooltipMode) render.TooltipMode {
	switch m {
	case TooltipFixed:
		return render.TooltipFixed
	case TooltipNone:
		return render.TooltipNone
	default:
		return render.TooltipFloating
	}
}
