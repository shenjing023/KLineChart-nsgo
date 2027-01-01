// Command basic is the minimal KLineChart-nsgo embedding example.
package main

import (
	"flag"
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

var readout = flag.Bool("readout", false, "show host cursor and confirmed click readouts")

func main() { flag.Parse(); nsgo.Run(Root, nsgo.WindowSize(920, 610)) }

func Root(cx *core.Scope) core.Node {
	chart := klinechart.New(cx, klinechart.Options{Height: 440})
	bars := sampleBars()
	const initialOffset, initialEnd, pageSize = 60, 190, 30
	head := core.NewSignal(cx, initialOffset)
	end := core.NewSignal(cx, initialEnd)
	loadOlder := func() {
		to := head.Get()
		if to == 0 {
			return
		}
		from := max(0, to-pageSize)
		if err := chart.PrependHistory(bars[from:to]); err != nil {
			panic(err)
		}
		head.Set(from)
	}
	nextBar := func() {
		i := end.Get()
		if i == len(bars) {
			return
		}
		if err := chart.UpdateBar(bars[i]); err != nil {
			panic(err)
		}
		end.Set(i + 1)
	}
	if err := chart.SetData(bars[initialOffset:initialEnd]); err != nil {
		panic(err)
	}
	var read core.Node = core.View{}
	if *readout {
		clicks := core.NewSignal(cx, 0)
		chart.OnBarClick(func(e klinechart.BarClick) {
			cx.Post(func() {
				if chart.Generation() == e.Generation {
					clicks.Update(func(n int) int { return n + 1 })
				}
			})
		})
		read = core.Text{TestID: "host-readout", Style: core.Style{Color: core.RGBA(0xe8effc, 1)}, ContentFunc: func() string {
			n := clicks.Get()
			s, ok := chart.Crosshair()
			if !ok {
				return fmt.Sprintf("Clicks: %d", n)
			}
			return fmt.Sprintf("Clicks: %d | #%d  O %.2f H %.2f L %.2f C %.2f V %.0f | axis %.2f", n, s.Index, s.Bar.Open, s.Bar.High, s.Bar.Low, s.Bar.Close, s.Bar.Volume, s.Value)
		}}
	}
	return core.Scroll{
		Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: core.RGBA(0x0b111a, 1)},
		Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pct(100), Padding: core.All(14), Gap: 8}, Children: []core.Node{
				core.Text{Content: "KLineChart for NSGo", Style: core.Style{FontSize: 21, FontWeight: 600, Color: core.RGBA(0xe8effc, 1)}},
				core.Text{Content: "Simulated daily data · Hover for OHLCV · Drag to browse · Wheel to zoom", Style: core.Style{FontSize: 13, Color: core.RGBA(0xa5b3c8, 1)}},
				chart.View(), read,
				core.View{Style: core.Style{Direction: core.Row, Gap: 8, Wrap: core.Wrap}, Children: []core.Node{
					ui.Button{Text: "Older", TestID: "older", OnPress: func() { chart.PanBars(-15) }},
					ui.Button{Text: "Load history", TestID: "history", OnPress: loadOlder,
						Disabled: func() bool { return head.Get() == 0 }},
					ui.Button{Text: "Next live bar", TestID: "live", OnPress: nextBar,
						Disabled: func() bool { return end.Get() == len(bars) }},
					ui.Button{Text: "Zoom in", TestID: "zoom-in", OnPress: func() { r := chart.VisibleRange(); chart.ZoomAt((r.To-r.From)*3/4, 1) }},
					ui.Button{Text: "FitAll", TestID: "fit-all", OnPress: func() { chart.SetFitAll(!chart.FitAll()) }},
					ui.Button{Text: "Latest", TestID: "latest", OnPress: chart.ScrollToLatest},
					core.Text{TestID: "visible", ContentFunc: func() string {
						if chart.FollowingLatest() {
							return "Latest data"
						}
						return "History"
					}, Style: core.Style{Color: core.RGBA(0xa5b3c8, 1)}},
				}},
			}},
		},
	}
}

func sampleBars() []klinechart.Bar {
	const count = 205
	out := make([]klinechart.Bar, count)
	start := time.Date(2026, time.January, 5, 0, 0, 0, 0, time.UTC)
	lastClose := 104.0
	for i := range out {
		f := float64(i)
		open := lastClose + math.Sin(f*2.23)*1.4
		lastClose = open + math.Sin(f*.285)*2.7 + math.Cos(f*1.7)*1.9 + 0.20
		if i > 0 {
			start = start.AddDate(0, 0, 1)
			for start.Weekday() == time.Saturday || start.Weekday() == time.Sunday {
				start = start.AddDate(0, 0, 1)
			}
		}
		out[i] = klinechart.Bar{Timestamp: start.UnixMilli(),
			Open: open, High: max(open, lastClose) + .8 + math.Abs(math.Sin(f*1.3)),
			Low: min(open, lastClose) - .8 - math.Abs(math.Cos(f*.9)), Close: lastClose,
			Volume: 85000 + 28000*math.Abs(lastClose-open) + 50000*math.Abs(math.Sin(f*.81))}
	}
	return out
}
