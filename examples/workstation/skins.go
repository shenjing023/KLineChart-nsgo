package main

import (
	"github.com/nsgo-dev/nsgo/core"
	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

type workstationSkin struct {
	ID         string
	Name       string
	WindowBG   core.Color
	SurfaceBG  core.Color
	ControlBG  core.Color
	ActiveBG   core.Color
	Border     core.Color
	Text       core.Color
	Muted      core.Color
	Accent     core.Color
	CompareCol core.Color
	ChartTheme klinechart.Theme
}

func rgb(hex uint32) core.Color { return core.RGBA(hex, 1) }

func allSkins() []workstationSkin {
	dark := klinechart.DarkTheme()
	light := klinechart.LightTheme()

	studioChart := dark
	studioChart.Background = rgb(0x181a1f)
	studioChart.Grid = rgb(0x2b303a)
	studioChart.Tooltip = rgb(0x252a34)
	studioChart.Average = [3]core.Color{rgb(0xf59e0b), rgb(0x60a5fa), rgb(0xc084fc)}

	termChart := dark
	termChart.Background = rgb(0x090d11)
	termChart.Grid = rgb(0x1b2631)
	termChart.Text = rgb(0xdcfce7)
	termChart.Muted = rgb(0x7c97a8)
	termChart.Rising = rgb(0xff5b6e)
	termChart.Falling = rgb(0x10d48e)
	termChart.Tooltip = rgb(0x131d27)
	termChart.Average = [3]core.Color{rgb(0xfacc15), rgb(0x22d3ee), rgb(0xe879f9)}

	return []workstationSkin{
		{
			ID:         "obsidian",
			Name:       "曜石",
			WindowBG:   rgb(0x0b111a),
			SurfaceBG:  rgb(0x121a27),
			ControlBG:  rgb(0x1b2638),
			ActiveBG:   rgb(0x2563eb),
			Border:     rgb(0x283548),
			Text:       rgb(0xe8effc),
			Muted:      rgb(0x94a3b8),
			Accent:     rgb(0x60a5fa),
			CompareCol: rgb(0x38bdf8),
			ChartTheme: dark,
		},
		{
			ID:         "paper",
			Name:       "宣纸",
			WindowBG:   rgb(0xf1f5f9),
			SurfaceBG:  rgb(0xffffff),
			ControlBG:  rgb(0xe2e8f0),
			ActiveBG:   rgb(0x1d4ed8),
			Border:     rgb(0xcbd5e1),
			Text:       rgb(0x0f172a),
			Muted:      rgb(0x475569),
			Accent:     rgb(0x2563eb),
			CompareCol: rgb(0x0284c7),
			ChartTheme: light,
		},
		{
			ID:         "studio",
			Name:       "暗灰",
			WindowBG:   rgb(0x111317),
			SurfaceBG:  rgb(0x1b1e24),
			ControlBG:  rgb(0x272c35),
			ActiveBG:   rgb(0xd97706),
			Border:     rgb(0x333945),
			Text:       rgb(0xf1f5f9),
			Muted:      rgb(0x9ca3af),
			Accent:     rgb(0xf59e0b),
			CompareCol: rgb(0x38bdf8),
			ChartTheme: studioChart,
		},
		{
			ID:         "terminal",
			Name:       "终端",
			WindowBG:   rgb(0x05080b),
			SurfaceBG:  rgb(0x0c1218),
			ControlBG:  rgb(0x13202b),
			ActiveBG:   rgb(0x0891b2),
			Border:     rgb(0x1e3242),
			Text:       rgb(0xdcfce7),
			Muted:      rgb(0x7c97a8),
			Accent:     rgb(0x22d3ee),
			CompareCol: rgb(0xfacc15),
			ChartTheme: termChart,
		},
	}
}

func skinByID(id string) workstationSkin {
	skins := allSkins()
	for _, s := range skins {
		if s.ID == id {
			return s
		}
	}
	return skins[0]
}
