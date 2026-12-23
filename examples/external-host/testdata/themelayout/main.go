package main

import (
	"github.com/nsgo-dev/nsgo/core"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

// Compile-only fixture: legacy hosts may still construct Theme positionally.
func main() {
	c := core.RGBA(0x808080, 1)
	_ = chart.Theme{c, c, c, c, c, c, c, c, c, [3]core.Color{c, c, c}}
}
