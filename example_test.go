package klinechart_test

import (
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

func ExampleNewMA() {
	def, err := klinechart.NewMA(5, 10)
	fmt.Println(err, len(def.Plots))
	// Output: <nil> 2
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
