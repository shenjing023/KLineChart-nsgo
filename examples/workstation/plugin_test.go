package main

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	chart "github.com/shenjing023/KLineChart-nsgo"
)

type frameCaptureSpec struct {
	riskRewardBoxSpec
	frame *chart.OverlayFrame
}

func (s frameCaptureSpec) Paint(p chart.OverlayPainter, ov chart.Overlay, f chart.OverlayFrame, selected, hovered, draft bool) {
	*s.frame = f
	s.riskRewardBoxSpec.Paint(p, ov, f, selected, hovered, draft)
}

func TestRiskRewardBodyDragUsesCurrentSlots(t *testing.T) {
	bars := demoBars()
	var c *chart.Chart
	var frame chart.OverlayFrame
	ov := chart.Overlay{ID: "rr-test", Kind: kindRiskRewardBox, Pane: chart.PricePane, Points: []chart.Anchor{{Timestamp: bars[len(bars)-15].Timestamp, Value: bars[len(bars)-15].Close}, {Timestamp: bars[len(bars)-7].Timestamp, Value: bars[len(bars)-7].Close}}}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c = chart.New(cx, chart.Options{Height: 600, TestID: "risk-test"})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		if err := c.RegisterOverlay(frameCaptureSpec{frame: &frame}); err != nil {
			t.Fatal(err)
		}
		if err := c.AddOverlay(ov); err != nil {
			t.Fatal(err)
		}
		return c.View()
	}, nsgotest.Size(1000, 600))
	app.Settle()
	for _, fit := range []bool{false, true} {
		app.Post(func() {
			c.SetFitAll(fit)
			if !fit {
				c.ZoomAt(60, 1)
			}
		})
		app.Settle()
		app.Post(func() {
			i := len(bars) - 14
			p0, ok0 := frame.AnchorToScreen(chart.Anchor{Timestamp: bars[i].Timestamp, Value: ov.Points[0].Value})
			p1, ok1 := frame.AnchorToScreen(chart.Anchor{Timestamp: bars[i+1].Timestamp, Value: ov.Points[0].Value})
			if !ok0 || !ok1 {
				t.Fatal("no frame")
			}
			boundary := (p0.X + p1.X) / 2
			eps := (p1.X - p0.X) * 0.05
			a := chart.PlotPoint{X: boundary - eps, Y: p0.Y}
			b := chart.PlotPoint{X: boundary + eps, Y: p0.Y}
			for _, tc := range []struct {
				start, cur chart.PlotPoint
				delta      int
			}{{a, b, 1}, {b, a, -1}, {a, p0, 0}} {
				got, _ := (riskRewardBoxSpec{}).ApplyDrag(ov, frame, -1, ov, tc.start, tc.cur)
				for i, anchor := range ov.Points {
					want := frame.ShiftAnchor(anchor, tc.delta, 0)
					if got.Points[i] != want {
						t.Fatalf("fit=%v delta=%d got=%+v want=%+v", fit, tc.delta, got.Points[i], want)
					}
				}
			}
		})
		app.Settle()
	}
}
