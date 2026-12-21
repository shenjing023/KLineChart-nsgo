// The workstation is a host app using only KLineChart's public API.
package main

import (
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

// The launch option and on-chart selector use the same indicator order.
var extraIndicators = [...]string{"", "RSI", "RSI-WILDER", "KDJ", "EMA", "BOLL"}

func main() {
	input := flag.String("csv", "", "CSV data source: timestamp,open,high,low,close,volume (Unix milliseconds)")
	drawingFile := flag.String("drawings", "", "Optional versioned JSON file for drawing persistence")
	symbol := flag.String("symbol", "", "Optional CSV series identity (default: filename)")
	interval := flag.String("interval", "source", "Optional CSV interval metadata")
	live := flag.Bool("live-stdin", false, "Load the complete CSV history, then read incremental OHLCV rows from stdin")
	styles := flag.String("style", "candle", "Price display: candle, hollow, ohlc or line")
	extra := flag.String("indicator", "", "Optional bottom pane: "+strings.Join(extraIndicators[1:], ", "))
	flag.Parse()
	sty := chart.PriceStyle(strings.ToLower(*styles))
	if !sty.Valid() {
		fmt.Fprintln(os.Stderr, "unknown -style:", *styles)
		os.Exit(2)
	}
	ind := strings.ToUpper(strings.TrimSpace(*extra))
	if !slices.Contains(extraIndicators[:], ind) {
		fmt.Fprintln(os.Stderr, "unknown -indicator:", *extra)
		os.Exit(2)
	}
	if *live && *input == "" {
		fmt.Fprintln(os.Stderr, "-live-stdin requires -csv history.csv")
		os.Exit(2)
	}
	var feed io.ReadCloser
	if *live {
		feed = os.Stdin
	}
	bars := demoBars()
	if *input != "" {
		f, err := os.Open(*input)
		if err == nil {
			bars, err = loadCSV(f)
			_ = f.Close()
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	data := demoDataID
	if *input != "" {
		if *symbol == "" {
			*symbol = filepath.Base(*input)
		}
		data = chart.Series{Symbol: *symbol, Interval: *interval}
	}
	nsgo.Run(func(cx *core.Scope) core.Node {
		return makeWorkstation(cx, bars, data, *drawingFile, hostOptions{feed: feed, style: sty, indicator: ind})
	}, nsgo.WindowSize(1190, 760))
}

func Workstation(cx *core.Scope, bars []chart.Bar) core.Node {
	return workstation(cx, bars, demoDataID, "")
}

func workstation(cx *core.Scope, bars []chart.Bar, meta chart.Series, drawingPath string) core.Node {
	return makeWorkstation(cx, bars, meta, drawingPath, hostOptions{})
}

type hostOptions struct {
	feed      io.ReadCloser
	style     chart.PriceStyle
	indicator string
}

func makeWorkstation(cx *core.Scope, bars []chart.Bar, meta chart.Series, drawingPath string, o hostOptions) core.Node {
	c := chart.New(cx, chart.Options{Height: 575, TestID: "work-chart"})
	if o.style != "" {
		_ = c.SetPriceStyle(o.style)
	}
	status := core.NewSignal(cx, "Ready")
	dark := true
	notify := func(message string, err error) {
		if err != nil {
			status.Set("Error: " + err.Error())
			return
		}
		status.Set(message)
	}
	setup := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	setup(c.AddPane(chart.PaneOptions{ID: "macd", Label: "MACD 12 / 26 / 9"}))
	setup(c.AddIndicator("macd-default", "MACD", "macd"))
	setup(c.AddPane(chart.PaneOptions{ID: "trend", Label: "Host indicator · 7-period range midpoint", Weight: .8}))
	setup(c.RegisterIndicator("MID7", chart.IndicatorDefinition{
		Name: "7-period range midpoint", Lookback: 7,
		Plots: []chart.IndicatorPlot{{Name: "MID7", Kind: chart.PlotLine, Color: core.RGBA(0xe5a451, 1)}},
		Calculate: func(in chart.IndicatorInput, values, _ []float64) {
			if in.Len() < 7 {
				return
			}
			hi, lo := in.Bar(0).High, in.Bar(0).Low
			for i := 1; i < in.Len(); i++ {
				b := in.Bar(i)
				hi = max(hi, b.High)
				lo = min(lo, b.Low)
			}
			values[0] = (hi + lo) * .5
		},
	}))
	setup(c.AddIndicator("midpoint-host", "MID7", "trend"))
	head, end := len(bars)/4, max(1, len(bars)*4/5)
	end = min(end, len(bars))
	if o.indicator != "" {
		setup(c.AddPane(chart.PaneOptions{ID: "extra", Label: "Selected indicator"}))
		setup(c.AddIndicator("extra", o.indicator, "extra"))
	}
	if o.feed != nil {
		head, end = 0, len(bars)
	}
	epoch, err := c.SetSeries(meta, bars[head:end])
	if err != nil {
		return core.Text{Content: "Cannot load data: " + err.Error()}
	}
	if o.feed != nil {
		// Capture the mounting scope once. Only the UI goroutine mutates the chart;
		// a producer cannot enqueue a second bar until the first has been accepted.
		ctx := cx.Context()
		go streamBars(ctx, o.feed, cx.Post, func(b chart.Bar) error { return c.UpdateSeries(epoch, b) }, func(n int, last int64, err error) {
			if err != nil {
				notify("", err)
				return
			}
			status.Set(fmt.Sprintf("Stream accepted %d · Last %d", n, last))
		})
	}
	var saved chart.DrawingDocument
	var savedOK bool
	if drawingPath != "" {
		doc, err := readDrawings(drawingPath)
		if err == nil {
			if err = c.RestoreDrawings(doc); err == nil {
				saved, savedOK = doc, true
			}
		}
		if err != nil && !os.IsNotExist(err) {
			notify("", err)
		}
	}
	load := func() {
		if head == 0 {
			status.Set("No older bars")
			return
		}
		next := max(0, head-48)
		if err := c.PrependSeries(epoch, bars[next:head]); err != nil {
			notify("", err)
			return
		}
		head = next
		status.Set("History loaded")
	}
	update := func() {
		if end >= len(bars) {
			status.Set("Feed complete")
			return
		}
		if err := c.UpdateSeries(epoch, bars[end]); err != nil {
			notify("", err)
			return
		}
		end++
		status.Set("Live bar accepted")
	}
	var stopReplay func() bool
	var replay func()
	replay = func() {
		if end >= len(bars) {
			stopReplay = nil
			status.Set("Feed complete")
			return
		}
		update()
		stopReplay = cx.AfterFunc(100*time.Millisecond, replay)
	}
	toggleReplay := func() {
		if stopReplay != nil {
			stopReplay()
			stopReplay = nil
			status.Set("Replay paused")
			return
		}
		stopReplay = cx.AfterFunc(100*time.Millisecond, replay)
	}
	cycleIndicator := func() {
		idx := max(0, slices.Index(extraIndicators[:], o.indicator))
		next := extraIndicators[(idx+1)%len(extraIndicators)]
		if o.indicator != "" {
			c.RemoveIndicator("extra")
		}
		// A pane with saved drawings must never be removed implicitly.
		if next != "" {
			present := false
			for _, p := range c.Panes() {
				if p.ID == "extra" {
					present = true
				}
			}
			if !present {
				if e := c.AddPane(chart.PaneOptions{ID: "extra", Label: "Selected indicator"}); e != nil {
					notify("", e)
					return
				}
			}
			if e := c.AddIndicator("extra", next, "extra"); e != nil {
				notify("", e)
				return
			}
		} else {
			_ = c.RemovePane("extra")
		}
		o.indicator = next
		if next == "" {
			status.Set("Extra indicator off")
		} else {
			status.Set("Extra indicator: " + next)
		}
	}
	button := func(id, name string, click func()) core.Node {
		return ui.Button{Text: name, TestID: id, OnPress: click, Disabled: func() bool { return o.feed != nil && (id == "replay" || id == "live" || id == "history") }}
	}
	muted := core.RGBA(0xa5b3c8, 1)
	return core.Scroll{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: core.RGBA(0x0b111a, 1)},
		Children: []core.Node{core.View{Style: core.Style{Width: core.Pct(100), Padding: core.All(14), Gap: 8}, Children: []core.Node{
			core.Text{Content: "KLineChart · Native NSGo Workstation", Style: core.Style{FontSize: 21, FontWeight: 600, Color: core.RGBA(0xe8effc, 1)}},
			core.Text{Content: "Drag candles to browse; wheel zooms at the pointer. Draw on any pane. Click a line to select it.", Style: core.Style{Color: muted}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 7, Wrap: core.Wrap}, Children: []core.Node{
				button("older", "Older", func() { c.PanBars(-36) }),
				button("history", "Load history", load),
				button("live", "Next bar", update),
				button("replay", "Replay", toggleReplay),
				button("latest", "Latest", c.ScrollToLatest),
				button("horizontal", "Horizontal", func() { notify("Click a bar to draw a level", c.BeginDrawing(chart.HorizontalLine)) }),
				button("trend", "Trend line", func() { notify("Click two points on one pane", c.BeginDrawing(chart.TrendLine)) }),
				button("delete", "Delete", func() {
					if c.DeleteSelectedDrawing() {
						status.Set("Drawing removed")
					}
				}),
				button("save", "Save drawings", func() {
					doc := c.SnapshotDrawings()
					if drawingPath != "" {
						if err := writeDrawings(drawingPath, doc); err != nil {
							notify("", err)
							return
						}
					}
					saved, savedOK = doc, true
					notify("Drawings saved", nil)
				}),
				button("restore", "Restore", func() {
					if !savedOK {
						status.Set("No saved drawings")
						return
					}
					notify("Drawings restored", c.RestoreDrawings(saved))
				}),
				button("theme", "Theme", func() {
					dark = !dark
					if dark {
						c.SetTheme(chart.DarkTheme())
					} else {
						c.SetTheme(chart.LightTheme())
					}
				}),
			}},
			c.View(),
			core.Text{TestID: "work-state", ContentFunc: func() string {
				r := c.VisibleRange()
				mode := "History"
				if c.FollowingLatest() {
					mode = "Latest"
				}
				return fmt.Sprintf("%s · Visible [%d,%d) · %s", mode, r.From, r.To, status.Get())
			}, Style: core.Style{Color: muted}},
			core.Text{TestID: "work-selection", ContentFunc: func() string {
				return fmt.Sprintf("Drawings %d · Selected %s", len(c.SnapshotDrawings().Drawings), c.SelectedDrawing())
			}, Style: core.Style{Color: muted}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 6, Wrap: core.Wrap}, Children: []core.Node{
				button("fib", "Fibonacci", func() { notify("Pick two Fibonacci anchors", c.BeginDrawing(chart.FibonacciRetracement)) }),
				button("rect", "Rectangle", func() { notify("Pick opposite corners", c.BeginDrawing(chart.Rectangle)) }),
				button("vertical", "Vertical", func() { notify("Pick a timestamp", c.BeginDrawing(chart.VerticalLine)) }),
				button("ray", "Ray", func() { notify("Pick a start and direction", c.BeginDrawing(chart.RayLine)) }),
				button("straight", "Straight", func() { notify("Pick two points", c.BeginDrawing(chart.StraightLine)) }),
				button("indicator-select", "Indicator", cycleIndicator),
				button("style", "Price style", func() {
					m := map[chart.PriceStyle]chart.PriceStyle{chart.PriceCandles: chart.PriceHollow, chart.PriceHollow: chart.PriceOHLC, chart.PriceOHLC: chart.PriceLine, chart.PriceLine: chart.PriceCandles}
					next := m[c.PriceStyle()]
					notify("Price: "+string(next), c.SetPriceStyle(next))
				}),
			}},
		}}},
	}
}

func demoBars() []chart.Bar {
	out := make([]chart.Bar, 320)
	start := time.Date(2026, time.January, 5, 0, 0, 0, 0, time.UTC)
	close := 104.0
	for i := range out {
		f := float64(i)
		open := close + math.Sin(f*2.23)*1.4
		close = open + math.Sin(f*.285)*2.7 + math.Cos(f*1.7)*1.9 + .20
		if i > 0 {
			for {
				start = start.AddDate(0, 0, 1)
				if start.Weekday() != time.Saturday && start.Weekday() != time.Sunday {
					break
				}
			}
		}
		out[i] = chart.Bar{Timestamp: start.UnixMilli(), Open: open, High: max(open, close) + .8 + math.Abs(math.Sin(f*1.3)), Low: min(open, close) - .8 - math.Abs(math.Cos(f*.9)), Close: close, Volume: 85000 + 28000*math.Abs(close-open) + 50000*math.Abs(math.Sin(f*.81))}
	}
	return out
}
