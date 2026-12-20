package main

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

func main() { nsgo.Run(Root, nsgo.WindowSize(920, 610)) }

func Root(cx *core.Scope) core.Node {
	chart := klinechart.New(cx, klinechart.Options{Height: 440})
	bars := sampleBars()
	if err := chart.SetData(bars); err != nil {
		panic(err)
	}
	return core.Scroll{
		Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: core.RGBA(0x0b111a, 1)},
		Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pct(100), Padding: core.All(14), Gap: 8}, Children: []core.Node{
				core.Text{Content: "KLineChart for NSGo", Style: core.Style{FontSize: 21, FontWeight: 600, Color: core.RGBA(0xe8effc, 1)}},
				core.Text{Content: "Simulated daily data · Hover for OHLCV · Drag to pan · Wheel / pinch to zoom", Style: core.Style{FontSize: 13, Color: core.RGBA(0xa5b3c8, 1)}},
				chart.View(),
				core.View{Style: core.Style{Direction: core.Row, Gap: 8, Wrap: core.Wrap}, Children: []core.Node{
					ui.Button{Text: "Older", TestID: "older", OnPress: func() { chart.PanBars(-15) }},
					ui.Button{Text: "Zoom in", TestID: "zoom-in", OnPress: func() { r := chart.VisibleRange(); chart.ZoomAt((r.To-r.From)*3/4, 1) }},
					ui.Button{Text: "Latest", TestID: "latest", OnPress: chart.ScrollToLatest},
					core.Text{TestID: "visible", ContentFunc: func() string {
						r := chart.VisibleRange()
						if r.To == len(bars) {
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
	const count = 190
	out := make([]klinechart.Bar, count)
	start := time.Date(2026, time.January, 5, 0, 0, 0, 0, time.UTC)
	close := 104.0
	for i := range out {
		f := float64(i)
		open := close + math.Sin(f*2.23)*1.4
		close = open + math.Sin(f*.285)*2.7 + math.Cos(f*1.7)*1.9 + 0.20
		out[i] = klinechart.Bar{Timestamp: start.AddDate(0, 0, i).UnixMilli(),
			Open: open, High: max(open, close) + .8 + math.Abs(math.Sin(f*1.3)),
			Low: min(open, close) - .8 - math.Abs(math.Cos(f*.9)), Close: close,
			Volume: 85000 + 28000*math.Abs(close-open) + 50000*math.Abs(math.Sin(f*.81))}
	}
	return out
}
