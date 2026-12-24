package main

import (
	"encoding/json"
	"fmt"
	"math"

	"github.com/nsgo-dev/nsgo/core"
	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

const kindRiskRewardBox = "workstation_risk_reward"

type riskRewardProps struct {
	StopRatio float64 `json:"stopRatio,omitempty"`
}

// riskRewardBoxSpec is a host-defined custom OverlaySpec plugin rendering a
// 2-anchor entry/stop/target risk-reward box using only the public klinechart API.
type riskRewardBoxSpec struct{}

func (riskRewardBoxSpec) Kind() string        { return kindRiskRewardBox }
func (riskRewardBoxSpec) MinPoints() int      { return 2 }
func (riskRewardBoxSpec) MaxPoints() int      { return 2 }
func (riskRewardBoxSpec) UnboundedTime() bool { return false }

func (riskRewardBoxSpec) stopRatio(ov klinechart.Overlay) float64 {
	r := 0.35
	if len(ov.Props) > 0 {
		var pr riskRewardProps
		if err := json.Unmarshal(ov.Props, &pr); err == nil && pr.StopRatio > 0.05 && pr.StopRatio < 0.95 {
			r = pr.StopRatio
		}
	}
	return r
}

func (s riskRewardBoxSpec) Paint(p klinechart.OverlayPainter, ov klinechart.Overlay, f klinechart.OverlayFrame, selected, hovered, draft bool) {
	if len(ov.Points) == 0 {
		return
	}
	p0, ok0 := f.AnchorToScreen(ov.Points[0])
	if !ok0 {
		return
	}
	if len(ov.Points) == 1 {
		if draft || selected {
			p.RoundRectPanel(klinechart.OverlayRect{X: p0.X - 3.5, Y: p0.Y - 3.5, W: 7, H: 7}, 3.5, core.RGBA(0x101722, 1), core.RGBA(0x38bc95, 1), 1.5)
		}
		return
	}
	p1, ok1 := f.AnchorToScreen(ov.Points[1])
	if !ok1 {
		return
	}
	x0, x1 := min(p0.X, p1.X), max(p0.X, p1.X)
	yTop, yBot := min(p0.Y, p1.Y), max(p0.Y, p1.Y)
	w := max(4.0, x1-x0)
	h := max(4.0, yBot-yTop)

	stopFrac := s.stopRatio(ov)
	entryY := yBot - h*stopFrac
	rewardH := max(1.0, entryY-yTop)
	riskH := max(1.0, yBot-entryY)
	rr := rewardH / riskH

	lw := 1.2
	if hovered {
		lw = 1.8
	}
	p.RoundRectPanel(klinechart.OverlayRect{X: x0, Y: yTop, W: w, H: rewardH}, 0, core.RGBA(0x38bc95, 0.18), core.RGBA(0x38bc95, 0.9), lw)
	p.RoundRectPanel(klinechart.OverlayRect{X: x0, Y: entryY, W: w, H: riskH}, 0, core.RGBA(0xf47578, 0.18), core.RGBA(0xf47578, 0.9), lw)
	p.StrokeSegments(core.RGBA(0x64748b, 0.9), 1.0, []float64{4, 3}, []klinechart.OverlaySegment{{X1: x0, Y1: entryY, X2: x0 + w, Y2: entryY}})
	label := fmt.Sprintf("盈亏比 %.2f:1", rr)
	pillW := max(72.0, f.MeasureTextWidth(label, 10.5)+12)
	p.RoundRectPanel(klinechart.OverlayRect{X: x0 + 4, Y: yTop + 3, W: pillW, H: 16}, 3, core.RGBA(0x0f172a, 0.86), core.RGBA(0x38bc95, 0.9), 1)
	p.DrawText(label, klinechart.PlotPoint{X: x0 + 10, Y: yTop + 11}, 10.5, core.RGBA(0xf8fafc, 1))

	if selected || draft {
		for _, pt := range [2]klinechart.PlotPoint{p0, p1} {
			p.RoundRectPanel(klinechart.OverlayRect{X: pt.X - 3.5, Y: pt.Y - 3.5, W: 7, H: 7}, 3.5, core.RGBA(0x101722, 1), core.RGBA(0xf4bb67, 1), 1.5)
		}
	}
}

func (riskRewardBoxSpec) HitTest(ov klinechart.Overlay, f klinechart.OverlayFrame, pt klinechart.PlotPoint) (int, bool) {
	if len(ov.Points) < 2 {
		return -1, false
	}
	p0, ok0 := f.AnchorToScreen(ov.Points[0])
	p1, ok1 := f.AnchorToScreen(ov.Points[1])
	if !ok0 || !ok1 {
		return -1, false
	}
	if math.Hypot(pt.X-p0.X, pt.Y-p0.Y) <= 7 {
		return 0, true
	}
	if math.Hypot(pt.X-p1.X, pt.Y-p1.Y) <= 7 {
		return 1, true
	}
	if pt.X >= min(p0.X, p1.X)-4 && pt.X <= max(p0.X, p1.X)+4 &&
		pt.Y >= min(p0.Y, p1.Y)-4 && pt.Y <= max(p0.Y, p1.Y)+4 {
		return -1, true
	}
	return -1, false
}

func (riskRewardBoxSpec) ApplyDrag(ov klinechart.Overlay, f klinechart.OverlayFrame, handle int, startOv klinechart.Overlay, startPt, curPt klinechart.PlotPoint) (klinechart.Overlay, klinechart.SnapResult) {
	out := ov
	out.Points = append([]klinechart.Anchor(nil), ov.Points...)
	if handle >= 0 && handle < len(out.Points) {
		snap := f.SnapPoint(curPt)
		if snap.Anchor.Timestamp > 0 || snap.Anchor.Value != 0 {
			out.Points[handle] = snap.Anchor
		}
		return out, snap
	}
	startA, ok1 := f.ScreenToAnchor(startPt)
	curA, ok2 := f.ScreenToAnchor(curPt)
	if !ok1 || !ok2 {
		return out, klinechart.SnapResult{}
	}
	deltaVal := curA.Value - startA.Value
	deltaBars := int(math.Round((curPt.X - startPt.X) / 10.0))
	for i := range out.Points {
		if i < len(startOv.Points) {
			out.Points[i] = f.ShiftAnchor(startOv.Points[i], deltaBars, deltaVal)
		}
	}
	return out, klinechart.SnapResult{}
}
