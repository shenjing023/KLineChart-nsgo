package klinechart_test

import (
	"encoding/json"
	"errors"
	"fmt"

	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

func ExampleValidateData() {
	err := klinechart.ValidateData([]klinechart.Bar{
		{Timestamp: 1_790_000_000_000, Open: 10, High: 12, Low: 9, Close: 11, Volume: 100},
	})
	fmt.Println(err)
	// Output: <nil>
}

func ExampleValidateData_invalid() {
	err := klinechart.ValidateData([]klinechart.Bar{
		{Timestamp: 1_790_000_000_000, Open: 10, High: 9, Low: 8, Close: 11, Volume: 100},
	})
	fmt.Println(errors.Is(err, klinechart.ErrInvalidBar))
	// Output: true
}

func ExampleNewMA() {
	def, err := klinechart.NewMA(5, 10)
	fmt.Println(err, len(def.Plots))
	// Output: <nil> 2
}

func ExampleNewMACD() {
	def, err := klinechart.NewMACD(12, 26, 9)
	fmt.Println(err, def.Name, def.Plots[0].Name, len(def.Plots))
	// Output: <nil> MACD (12,26,9) DIF 3
}

func ExampleDrawingDocument() {
	doc := klinechart.DrawingDocument{
		Version: 1,
		Series:  klinechart.Series{Symbol: "DEMO", Interval: "1d"},
		Drawings: []klinechart.Drawing{{
			ID:   "h-1",
			Kind: klinechart.HorizontalLine,
			Start: klinechart.DataPoint{
				Pane:      klinechart.PricePane,
				Timestamp: 1_790_000_000_000,
				Value:     105.5,
			},
		}},
	}
	raw, err := json.Marshal(doc)
	fmt.Println(err, string(raw))
	// Output: <nil> {"version":1,"series":{"symbol":"DEMO","interval":"1d"},"drawings":[{"id":"h-1","kind":"horizontal-line","start":{"pane":"price","timestamp":1790000000000,"value":105.5}}]}
}

func ExampleDarkTheme() {
	theme := klinechart.DarkTheme()
	fmt.Println(theme == klinechart.DarkTheme())
	// Output: true
}

func ExamplePriceStyle_Valid() {
	fmt.Println(klinechart.PriceCandles.Valid(), klinechart.PriceStyle("bogus").Valid())
	// Output: true false
}
