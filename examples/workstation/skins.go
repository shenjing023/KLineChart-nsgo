package main

import (
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

type skinID string

const (
	skinObsidian skinID = "obsidian"
	skinPaper    skinID = "paper"
	skinStudio   skinID = "studio"
	skinTerminal skinID = "terminal"
)

var skinOrder = [...]skinID{skinObsidian, skinPaper, skinStudio, skinTerminal}

type skinSpec struct {
	id              skinID
	name            string
	shortName       string
	radius          float64
	appBG           core.Color
	chromeBG        core.Color
	trackBG         core.Color
	cardBG          core.Color
	border          core.Color
	subtleBorder    core.Color
	text            core.Color
	muted           core.Color
	accent          core.Color
	btnBG           core.Color
	btnHoverBG      core.Color
	btnBorder       core.Color
	btnActiveBG     core.Color
	btnActiveBorder core.Color
	btnActiveText   core.Color
	badgeBG         core.Color
	theme           chart.Theme
}

func rgb(hex uint32) core.Color { return core.RGBA(hex, 1) }

func parseSkinID(raw string) (skinID, bool) {
	id := skinID(strings.ToLower(strings.TrimSpace(raw)))
	if id == "" {
		return skinObsidian, true
	}
	if slices.Contains(skinOrder[:], id) {
		return id, true
	}
	return "", false
}

func nextSkin(cur skinID) skinID {
	idx := slices.Index(skinOrder[:], cur)
	if idx < 0 {
		return skinOrder[0]
	}
	return skinOrder[(idx+1)%len(skinOrder)]
}

func lookupSkin(id skinID) skinSpec {
	switch id {
	case skinPaper:
		return skinSpec{
			id: skinPaper, name: "纸墨工作台", shortName: "纸墨", radius: 7,
			appBG: rgb(0xf3efe7), chromeBG: rgb(0xf8f6f1), trackBG: rgb(0xece7dd),
			cardBG: rgb(0xffffff), border: rgb(0xdad3c6), subtleBorder: rgb(0xe6e0d5),
			text: rgb(0x1c232b), muted: rgb(0x6b7480), accent: rgb(0xb45309),
			btnBG: rgb(0xf6f3ec), btnHoverBG: rgb(0xece7dd), btnBorder: rgb(0xd5cdc0),
			btnActiveBG: rgb(0xffffff), btnActiveBorder: core.RGBA(0xb45309, 0.55), btnActiveText: rgb(0x9a3412),
			badgeBG: rgb(0xebe5da),
			theme: chart.Theme{
				Background: rgb(0xfbf9f5), Grid: rgb(0xeae5db), Text: rgb(0x1c232b), Muted: rgb(0x6e7782),
				Rising: rgb(0xc0392b), Falling: rgb(0x157a5e), Unchanged: rgb(0x7c858e),
				Cursor: rgb(0x4b5563), Tooltip: rgb(0xeeeae1),
				Average: [3]core.Color{rgb(0xb45309), rgb(0x1d4ed8), rgb(0x7e22ce)},
			},
		}
	case skinStudio:
		return skinSpec{
			id: skinStudio, name: "双栏复盘室", shortName: "复盘", radius: 6,
			appBG: rgb(0x0e1015), chromeBG: rgb(0x151821), trackBG: rgb(0x0f121a),
			cardBG: rgb(0x1a1e2a), border: rgb(0x272e3e), subtleBorder: rgb(0x1f2533),
			text: rgb(0xedf1f7), muted: rgb(0x8894a8), accent: rgb(0x6366f1),
			btnBG: rgb(0x212736), btnHoverBG: rgb(0x2a3145), btnBorder: rgb(0x313a4f),
			btnActiveBG: core.RGBA(0x6366f1, 0.22), btnActiveBorder: core.RGBA(0x818cf8, 0.65), btnActiveText: rgb(0xc7d2fe),
			badgeBG: rgb(0x23293a),
			theme: chart.Theme{
				Background: rgb(0x12141a), Grid: rgb(0x202533), Text: rgb(0xedf1f7), Muted: rgb(0x8a95a8),
				Rising: rgb(0xf47578), Falling: rgb(0x38bc95), Unchanged: rgb(0x94a3b8),
				Cursor: rgb(0x818cf8), Tooltip: rgb(0x222736),
				Average: [3]core.Color{rgb(0xf59e0b), rgb(0x38bdf8), rgb(0xa78bfa)},
			},
		}
	case skinTerminal:
		return skinSpec{
			id: skinTerminal, name: "极客紧凑屏", shortName: "极客", radius: 2,
			appBG: rgb(0x05070a), chromeBG: rgb(0x0a0d12), trackBG: rgb(0x06080c),
			cardBG: rgb(0x0e131b), border: rgb(0x1d2633), subtleBorder: rgb(0x151c26),
			text: rgb(0xdce6f2), muted: rgb(0x707e91), accent: rgb(0x10b981),
			btnBG: rgb(0x0e131b), btnHoverBG: rgb(0x161f2b), btnBorder: rgb(0x222e3e),
			btnActiveBG: core.RGBA(0x10b981, 0.16), btnActiveBorder: core.RGBA(0x10b981, 0.72), btnActiveText: rgb(0x6ee7b7),
			badgeBG: rgb(0x121923),
			theme: chart.Theme{
				Background: rgb(0x090b0e), Grid: rgb(0x151b24), Text: rgb(0xdce6f2), Muted: rgb(0x6d7b8e),
				Rising: rgb(0xff5c5c), Falling: rgb(0x22c55e), Unchanged: rgb(0x8a95a5),
				Cursor: rgb(0x10b981), Tooltip: rgb(0x131922),
				Average: [3]core.Color{rgb(0xfacc15), rgb(0x38bdf8), rgb(0xe879f9)},
			},
		}
	default:
		return skinSpec{
			id: skinObsidian, name: "暗夜终端", shortName: "暗夜", radius: 6,
			appBG: rgb(0x080b12), chromeBG: rgb(0x0e131d), trackBG: rgb(0x090d14),
			cardBG: rgb(0x131a27), border: rgb(0x1c2536), subtleBorder: rgb(0x151d2b),
			text: rgb(0xe8effc), muted: rgb(0x8192ab), accent: rgb(0x3b82f6),
			btnBG: rgb(0x151d2b), btnHoverBG: rgb(0x1d283b), btnBorder: rgb(0x26344a),
			btnActiveBG: core.RGBA(0x3b82f6, 0.20), btnActiveBorder: core.RGBA(0x60a5fa, 0.65), btnActiveText: rgb(0x93c5fd),
			badgeBG: rgb(0x192233),
			theme: chart.Theme{
				Background: rgb(0x0b0f17), Grid: rgb(0x17202f), Text: rgb(0xe8effc), Muted: rgb(0x8192ab),
				Rising: rgb(0xef5350), Falling: rgb(0x26a69a), Unchanged: rgb(0x9aaac0),
				Cursor: rgb(0x64748b), Tooltip: rgb(0x182233),
				Average: [3]core.Color{rgb(0xf4bb67), rgb(0x60a5fa), rgb(0xc084fc)},
			},
		}
	}
}

type rect struct {
	x, y, w, h float64
}

type layoutRects struct {
	top, left, right, bottom, chart rect
	narrow                          bool
	showInspector                   bool
	showBottomDock                  bool
}

func computeLayout(id skinID, w, h float64, inspectorOpen bool) layoutRects {
	w = max(320, w)
	h = max(280, h)
	narrow := w < 1100

	var out layoutRects
	out.narrow = narrow
	var topH, leftW, rightW, bottomH float64

	switch id {
	case skinPaper:
		topH, bottomH = 48, 110
		if narrow {
			topH = 82
		}
		out.showBottomDock = true
	case skinStudio:
		topH, leftW = 44, 46
		if narrow {
			topH = 78
		}
		out.showInspector = inspectorOpen && w >= 780
		if out.showInspector {
			rightW, bottomH = 280, 28
		} else {
			bottomH = 74
			if narrow {
				bottomH = 106
			}
			out.showBottomDock = true
		}
	case skinTerminal:
		topH, bottomH = 106, 26
		if narrow {
			topH, bottomH = 136, 42
		}
	default: // skinObsidian
		topH, leftW, bottomH = 44, 46, 28
		if w < 1340 {
			topH = 78
		}
	}

	chartH := max(140, h-topH-bottomH)
	chartW := max(136, w-leftW-rightW)

	out.top = rect{0, 0, w, topH}
	if leftW > 0 {
		out.left = rect{0, topH, leftW, chartH}
	}
	if rightW > 0 {
		out.right = rect{w - rightW, topH, rightW, chartH}
	}
	out.chart = rect{leftW, topH, chartW, chartH}
	out.bottom = rect{0, topH + chartH, w, bottomH}
	return out
}

func splitRects(total rect, split bool) (mainR, subR, divR rect) {
	if !split {
		return total, rect{}, rect{}
	}
	const gap = 1.0
	mainW := math.Floor((total.w - gap) * 0.55)
	subW := max(0, total.w-mainW-gap)
	mainR = rect{total.x, total.y, mainW, total.h}
	divR = rect{total.x + mainW, total.y, gap, total.h}
	subR = rect{total.x + mainW + gap, total.y, subW, total.h}
	return mainR, subR, divR
}

func rectStyle(r rect, bg core.Color) core.Style {
	if r.w <= 0 || r.h <= 0 {
		return core.Style{
			Position: core.Absolute,
			Left:     core.Pt(0),
			Top:      core.Pt(0),
			Width:    core.Pt(0),
			Height:   core.Pt(0),
			Overflow: core.Hidden,
		}
	}
	return core.Style{
		Position:   core.Absolute,
		Left:       core.Pt(core.Points(r.x)),
		Top:        core.Pt(core.Points(r.y)),
		Width:      core.Pt(core.Points(r.w)),
		Height:     core.Pt(core.Points(r.h)),
		Overflow:   core.Hidden,
		Background: bg,
	}
}

func dividerH(color core.Color, y, w float64) core.Node {
	return core.View{
		PointerEvents: core.PointerEventsNone,
		Style: core.Style{
			Position:   core.Absolute,
			Left:       core.Pt(0),
			Top:        core.Pt(core.Points(y)),
			Width:      core.Pt(core.Points(w)),
			Height:     core.Pt(1),
			Background: color,
		},
	}
}

func dividerV(color core.Color, x, h float64) core.Node {
	return core.View{
		PointerEvents: core.PointerEventsNone,
		Style: core.Style{
			Position:   core.Absolute,
			Left:       core.Pt(core.Points(x)),
			Top:        core.Pt(0),
			Width:      core.Pt(1),
			Height:     core.Pt(core.Points(h)),
			Background: color,
		},
	}
}
