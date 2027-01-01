package render

import (
	"image"
	"image/draw"
	"math"
	"runtime"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

type nativeReadoutMeasurer struct{ d *core.Drawing }

func (m nativeReadoutMeasurer) MeasureText(s string, f gfx.FontSpec) gfx.TextMetrics {
	t := m.d.TextMetrics(s, core.Font{Size: core.Points(f.Size), Weight: core.FontWeight(f.Weight)})
	return gfx.TextMetrics{Width: float64(t.Width), Height: float64(t.LineHeight), Ascent: float64(t.Ascent), Descent: float64(t.Descent)}
}

func TestReadoutRasterCropsPreservePixels(t *testing.T) {
	engine := nsgotest.PlatformTextEngine()
	if engine == nil {
		t.Skip("native windowless canvas player unavailable")
	}
	base := legendFixture(t)
	base.ShowLastPrice, base.ShowCursorBadges = true, true
	base.Measurer = nativeReadoutMeasurer{core.NewDrawing(engine)}
	for _, scale := range []float64{1, 1.25, 1.5, 2} {
		for _, cursor := range []CursorSnapshot{
			{Shown: true, Index: base.Primary.Len() - 12, Y: base.Layout.Top() + 30.35, Pane: scene.PricePane},
			{Shown: true, Index: base.Primary.Len() - 26, Y: base.Layout.Bottom() - 4.1, Pane: scene.VolumePane},
			{Shown: true, Remote: true, Index: base.Primary.Len() - 2, Y: 0, Pane: scene.PricePane},
			{},
		} {
			req := base
			req.Pixel = gfx.NewPixelAlign(scale, 0)
			req.Cursor = cursor
			// Custom alpha forces us to preserve overlap as a single
			// batched crosshair path, not blend two independent lines.
			req.Theme.Cursor = gfx.RGBA(110, 172, 230, 151)
			req.Theme.Tooltip = gfx.RGBA(22, 31, 60, 173)
			var pl Pipeline
			full := gfx.Rect{W: req.Layout.Width, H: req.Layout.Height}
			renderRect := func(r gfx.Rect, paint func(gfx.Painter)) *image.RGBA {
				d := core.NewDrawing(engine)
				p := NewNSGoPainter(d)
				if r.X != 0 || r.Y != 0 {
					p.Translate(-r.X, -r.Y)
				}
				paint(p)
				im, err := nsgotest.Render(d, core.Size{Width: core.Points(r.W), Height: core.Points(r.H)}, scale)
				if err != nil {
					t.Fatal(err)
				}
				return im
			}
			testScope := func(scope Scope, crops func(*image.RGBA)) {
				t.Helper()
				want := renderRect(full, func(p gfx.Painter) { pl.Execute(p, scope, &req) })
				got := image.NewRGBA(want.Bounds())
				crops(got)
				var count, maxDelta int
				for i := range want.Pix {
					d := int(want.Pix[i]) - int(got.Pix[i])
					if d != 0 {
						count++
						maxDelta = max(maxDelta, int(math.Abs(float64(d))))
					}
				}
				if count != 0 {
					t.Errorf("scope=%v scale=%.2f cursor=%+v: %d differing channels, max delta %d", scope, scale, cursor, count, maxDelta)
				}
			}
			composite := func(dst *image.RGBA, r gfx.Rect, paint func(gfx.Painter)) {
				if r.Empty() {
					return
				}
				origin := image.Pt(int(math.Round(r.X*scale)), int(math.Round(r.Y*scale)))
				if runtime.GOOS == "windows" {
					// The Windows view clips a chart-sized canvas after recording.
					end := image.Pt(int(math.Round(r.Right()*scale)), int(math.Round(r.Bottom()*scale)))
					draw.Draw(dst, image.Rectangle{Min: origin, Max: end}, renderRect(full, paint), origin, draw.Over)
					return
				}
				im := renderRect(r, paint)
				draw.Draw(dst, im.Bounds().Add(origin), im, image.Point{}, draw.Over)
			}
			req.TooltipMode = TooltipFixed
			testScope(ScopeTooltip, func(dst *image.RGBA) {
				composite(dst, RasterRegion(FixedTooltipRegion(&req), full.W, full.H, scale), func(p gfx.Painter) { pl.Execute(p, ScopeTooltip, &req) })
			})
			testScope(ScopeLegends, func(dst *image.RGBA) {
				for _, pane := range req.Layout.Panes {
					legend, _ := pl.PaneLegend(&req, pane.ID)
					r := RasterRegion(LegendRegion(&req, pane.ID, legend), full.W, full.H, scale)
					composite(dst, r, func(p gfx.Painter) { pl.PaintPaneLegend(p, &req, pane.ID) })
				}
			})
			testScope(ScopeLastPrice, func(dst *image.RGBA) {
				composite(dst, RasterRegion(LastPriceRegion(&req), full.W, full.H, scale), func(p gfx.Painter) { pl.Execute(p, ScopeLastPrice, &req) })
			})
			req.TooltipMode = TooltipFloating
			testScope(ScopeTooltip|ScopeCrosshair|ScopeBadges, func(dst *image.RGBA) {
				for _, part := range CursorRasterParts(&req) {
					composite(dst, part.Bounds, func(p gfx.Painter) { pl.Execute(p, part.Scope, &req) })
				}
			})
		}
	}
}

func TestReadoutRasterAreaBudget(t *testing.T) {
	req := legendFixture(t)
	req.ShowLastPrice, req.ShowCursorBadges = true, true
	full := req.Layout.Width * req.Layout.Height
	var liveArea float64
	r := LastPriceRegion(&req)
	liveArea += r.W * r.H
	var pl Pipeline
	for _, pane := range req.Layout.Panes {
		legend, _ := pl.PaneLegend(&req, pane.ID)
		r := LegendRegion(&req, pane.ID, legend)
		liveArea += r.W * r.H
	}
	// Previous feature fixture regenerated two full transparent chart surfaces.
	if liveArea >= full*.20 {
		t.Fatalf("live readouts use %.1f%% of one full canvas; expected <20%% of one (previous: 200%%)", 100*liveArea/full)
	}
	req.TooltipMode = TooltipFloating
	req.Cursor = CursorSnapshot{Shown: true, Index: req.Primary.Len() - 15, Y: req.Layout.Top() + 125, Pane: scene.PricePane}
	var cursorArea float64
	for _, part := range CursorRasterParts(&req) {
		cursorArea += part.Bounds.W * part.Bounds.H
	}
	if cursorArea >= full*.30 {
		t.Fatalf("cursor uses %.1f%% of full canvas; expected <30%%", 100*cursorArea/full)
	}
	t.Logf("live readout area %.1f%% of one chart (%.1f%% of two original canvases); cursor %.1f%% of chart", 100*liveArea/full, 50*liveArea/full, 100*cursorArea/full)
}
