// Command workstation is temporarily reduced to a minimal compiling placeholder
// during the M2-M3 kernel cutover and will be rewritten in M4.
package main

import (
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

func main() {
	nsgo.Run(Root, nsgo.WindowSize(1280, 720))
}

// Root builds the minimal workstation placeholder view.
func Root(cx *core.Scope) core.Node {
	c := klinechart.New(cx, klinechart.Options{Height: 640, TestID: "workstation-chart"})
	return core.View{
		Style:    core.Style{Width: core.Pct(100), Height: core.Pct(100)},
		Children: []core.Node{c.View()},
	}
}
