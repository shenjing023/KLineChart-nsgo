package klinechart

import (
	"math"
	"testing"

	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

func TestDrawingsRejectDegenerateYWithoutRequiringYForVertical(t *testing.T) {
	bars := historyBars(140)
	app, c := withChart(t, bars)
	app.Post(func() {
		g := c.geometry(c.bounds)
		a := DataPoint{PricePane, bars[98].Timestamp, 100}
		b := DataPoint{PricePane, bars[103].Timestamp, 101}
		horizontal := Drawing{ID: "h", Kind: HorizontalLine, Start: a}
		trend := Drawing{ID: "t", Kind: TrendLine, Start: a, End: &b}
		vertical := Drawing{ID: "v", Kind: VerticalLine, Start: a}
		f := coordinateFrame{geometry: g, volume: 1}
		for _, scale := range []chartcore.PriceScale{
			{Low: 100, High: 100}, {Low: math.NaN(), High: 101}, {Low: 101, High: 100},
		} {
			f.price = scale
			for _, drawing := range []Drawing{horizontal, trend} {
				if _, ok := c.drawingSegment(f, drawing); ok {
					t.Errorf("%s accepted degenerate %v", drawing.Kind, scale)
				}
			}
			if v, ok := c.drawingSegment(f, vertical); !ok || v.a.X != v.b.X || !chartcore.Finite(v.a.X) {
				t.Errorf("vertical time line lost without an applicable Y scale: %v %v", v, ok)
			}
		}
		f.price = chartcore.PriceScale{Low: 0, High: math.SmallestNonzeroFloat64}
		if h, ok := c.drawingSegment(f, horizontal); !ok || h.a.Y != -1e12 || h.b.Y != -1e12 {
			t.Errorf("a valid far-offscreen level did not reach bounded clipping: %v %v", h, ok)
		}
	})
	app.Settle()
}
