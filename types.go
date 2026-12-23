package klinechart

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/interact"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

// Bar is one OHLCV row. Timestamp is the opening time in Unix milliseconds.
type Bar struct {
	Timestamp                      int64
	Open, High, Low, Close, Volume float64
}

// Range is a zero-based half-open index interval [From, To).
type Range struct {
	From int
	To   int
}

// PaneID identifies a chart pane.
type PaneID string

// AxisID identifies a Y axis within a pane.
type AxisID string

// SeriesID identifies a rendered series attached to a pane and axis.
type SeriesID string

// Built-in pane and axis identifiers.
const (
	PricePane   PaneID = PaneID(scene.PricePane)
	VolumePane  PaneID = PaneID(scene.VolumePane)
	DefaultAxis AxisID = AxisID(scene.DefaultAxis)
)

// AxisSide selects where an axis renders its tick gutter.
type AxisSide uint8

const (
	// AxisRight places the Y axis on the right gutter.
	AxisRight AxisSide = AxisSide(scene.AxisRight)
	// AxisLeft places the Y axis on the left gutter.
	AxisLeft AxisSide = AxisSide(scene.AxisLeft)
	// AxisOverlay shares a pane with an independent vertical fraction and no gutter.
	AxisOverlay AxisSide = AxisSide(scene.AxisOverlay)
)

// ScaleMode selects vertical value projection.
type ScaleMode uint8

const (
	// ScaleLinear maps values linearly.
	ScaleLinear ScaleMode = ScaleMode(scene.ScaleLinear)
	// ScaleLog maps positive values logarithmically.
	ScaleLog ScaleMode = ScaleMode(scene.ScaleLog)
	// ScalePercent displays percentage change relative to the first visible value.
	ScalePercent ScaleMode = ScaleMode(scene.ScalePercent)
)

// AlignMode selects how a comparison symbol maps timestamps onto the primary timeline.
type AlignMode uint8

const (
	// AlignExact draws only exact timestamp matches; gaps break the line.
	AlignExact AlignMode = AlignMode(scene.AlignExact)
	// AlignFloor selects the latest comparison bar with timestamp <= primary timestamp.
	AlignFloor AlignMode = AlignMode(scene.AlignFloor)
)

// Bounds holds an explicit vertical scale interval [Low, High].
type Bounds struct {
	Low  float64
	High float64
}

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

// MagnetMode controls OHLC magnetic snapping while placing or dragging anchors.
type MagnetMode uint8

const (
	// MagnetOff disables OHLC snapping.
	MagnetOff MagnetMode = MagnetMode(interact.MagnetOff)
	// MagnetWeak snaps within 12 logical points of an OHLC price.
	MagnetWeak MagnetMode = MagnetMode(interact.MagnetWeak)
	// MagnetStrong always snaps to the nearest OHLC price on the hovered bar.
	MagnetStrong MagnetMode = MagnetMode(interact.MagnetStrong)
)

// ToolMode selects the active interactive chart tool.
type ToolMode uint8

const (
	// ToolIdle browses, hovers, selects, and drags overlays or viewport.
	ToolIdle ToolMode = ToolMode(interact.ToolIdle)
	// ToolDrawing places anchors for the armed overlay kind.
	ToolDrawing ToolMode = ToolMode(interact.ToolDrawing)
	// ToolMeasure places a 2-anchor measurement ruler.
	ToolMeasure ToolMode = ToolMode(interact.ToolMeasure)
	// ToolBoxZoom drags a horizontal zoom box.
	ToolBoxZoom ToolMode = ToolMode(interact.ToolBoxZoom)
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
func DarkTheme() Theme {
	t := render.DarkTheme()
	return fromRenderTheme(t)
}

// LightTheme returns the default light palette.
func LightTheme() Theme {
	t := render.LightTheme()
	return fromRenderTheme(t)
}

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

func toRenderTheme(t Theme) render.Theme {
	return render.Theme{
		Background: gfx.Color(t.Background),
		Grid:       gfx.Color(t.Grid),
		Text:       gfx.Color(t.Text),
		Muted:      gfx.Color(t.Muted),
		Rising:     gfx.Color(t.Rising),
		Falling:    gfx.Color(t.Falling),
		Unchanged:  gfx.Color(t.Unchanged),
		Cursor:     gfx.Color(t.Cursor),
		Tooltip:    gfx.Color(t.Tooltip),
		Average: [3]gfx.Color{
			gfx.Color(t.Average[0]),
			gfx.Color(t.Average[1]),
			gfx.Color(t.Average[2]),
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

// PlotPoint is a chart-local logical coordinate in points.
type PlotPoint struct {
	X float64
	Y float64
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

// MarkerPosition places a BarMarker above or below a candle.
type MarkerPosition uint8

const (
	// MarkerAboveBar places the marker above Bar.High.
	MarkerAboveBar MarkerPosition = iota
	// MarkerBelowBar places the marker below Bar.Low.
	MarkerBelowBar
)

// MarkerShape selects a BarMarker glyph.
type MarkerShape uint8

const (
	// MarkerArrowUp renders an upward triangle.
	MarkerArrowUp MarkerShape = MarkerShape(gfx.MarkerArrowUp)
	// MarkerArrowDown renders a downward triangle.
	MarkerArrowDown MarkerShape = MarkerShape(gfx.MarkerArrowDown)
	// MarkerCircle renders a circular dot.
	MarkerCircle MarkerShape = MarkerShape(gfx.MarkerCircle)
	// MarkerSquare renders a square marker.
	MarkerSquare MarkerShape = MarkerShape(gfx.MarkerSquare)
	// MarkerText renders text only.
	MarkerText MarkerShape = MarkerShape(gfx.MarkerText)
)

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
