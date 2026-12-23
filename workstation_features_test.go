package klinechart

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestExtendedDrawingGeometry(t *testing.T) {
	s := segment{PlotPoint{20, 30}, PlotPoint{80, 70}}
	piece := func(k DrawingKind) []segment {
		var a []segment
		drawingPieces(k, s, 100, 10, 90, func(seg segment, i int) {
			a = append(a, seg)
			if i >= 0 && (i >= len(retracementRatios) || seg.a.Y != seg.b.Y) {
				t.Fatal(seg, i)
			}
		})
		return a
	}
	if a := piece(Rectangle); len(a) != 4 || a[0].a != a[3].b {
		t.Fatal(a)
	}
	if a := piece(FibonacciRetracement); len(a) != 7 || a[3].a.Y != 50 {
		t.Fatal(a)
	}
	if a := piece(RayLine); len(a) != 1 || a[0].a != s.a || a[0].b.X != 100 {
		t.Fatal(a)
	}
	if a := piece(StraightLine); len(a) != 1 || a[0].a.X != 0 || a[0].b.X != 100 {
		t.Fatal(a)
	}
	rev := s
	s = segment{rev.b, rev.a}
	if a := piece(RayLine); len(a) != 1 || a[0].a != rev.b || a[0].b.X != 0 {
		t.Fatal(a)
	}
	s = segment{PlotPoint{30, 30}, PlotPoint{30, 60}}
	if a := piece(StraightLine); len(a) != 1 || a[0].a.Y != 10 || a[0].b.Y != 90 {
		t.Fatal(a)
	}
}
func TestStylesAndDataAnchoredTools(t *testing.T) {
	bars := historyBars(120)
	app, c := withChart(t, bars)
	app.Post(func() {
		vis := c.VisibleRange()
		if err := c.SetPriceStyle("missing"); err == nil {
			t.Fatal("accepted unknown style")
		}
		signatures := make([]any, 0, 4)
		for _, sty := range []PriceStyle{PriceCandles, PriceHollow, PriceOHLC, PriceLine} {
			if e := c.SetPriceStyle(sty); e != nil || c.PriceStyle() != sty {
				t.Fatal(sty, e)
			}
			d := core.NewDrawing(nil)
			c.recordPlot(d, c.bounds)
			if len(d.Ops) == 0 {
				t.Fatal(sty)
			}
			for _, old := range signatures {
				if reflect.DeepEqual(old, d.Ops) {
					t.Fatal("indistinguishable styles", sty)
				}
			}
			signatures = append(signatures, d.Ops)
			if c.VisibleRange() != vis {
				t.Fatal("style moved viewport")
			}
		}
		a, ok := c.ScreenToData(PlotPoint{280, 130})
		if !ok {
			t.Fatal("anchor1")
		}
		b, ok := c.ScreenToData(PlotPoint{650, 220})
		if !ok {
			t.Fatal("anchor2")
		}
		pa, _ := c.DataToScreen(a)
		pb, _ := c.DataToScreen(b)
		for _, k := range []DrawingKind{VerticalLine, Rectangle, FibonacciRetracement, StraightLine, RayLine} {
			if err := c.BeginDrawing(k); err != nil {
				t.Fatal(err)
			}
			c.pressOverlay(pa)
			if k.twoPoints() {
				c.pressOverlay(pb)
			}
			doc := c.SnapshotDrawings()
			if len(doc.Drawings) != 1 || doc.Drawings[0].Kind != k {
				t.Fatal(k, doc)
			}
			p := pa
			switch k {
			case Rectangle:
				p = PlotPoint{pa.X, (pa.Y + pb.Y) * .5}
			case FibonacciRetracement:
				p = PlotPoint{pa.X*.2 + pb.X*.8, (pa.Y + pb.Y) * .5}
			case VerticalLine:
				p.Y += 22
			default:
				p = PlotPoint{(pa.X + pb.X) / 2, (pa.Y + pb.Y) / 2}
			}
			if i, _ := c.hitDrawing(p); i != 0 {
				t.Fatal(k, p, "not hittable")
			}
			var round DrawingDocument
			raw, _ := json.Marshal(doc)
			if err := json.Unmarshal(raw, &round); err != nil {
				t.Fatal(err)
			}
			if !c.DeleteSelectedDrawing() {
				t.Fatal("not selected")
			}
			if err := c.RestoreDrawings(round); err != nil {
				t.Fatal(err)
			}
			if i, _ := c.hitDrawing(p); i != 0 {
				t.Fatal(k, "not restored")
			}
			c.RemoveDrawing(doc.Drawings[0].ID)
		}
		if math.IsNaN(pa.X) {
			t.Fatal(pa)
		}
	})
	app.Settle()
}
