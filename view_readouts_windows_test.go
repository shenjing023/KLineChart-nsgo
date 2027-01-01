package klinechart

import (
	"bytes"
	"image"
	"image/draw"
	"math"
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
)

func TestWindowsReadoutClips(t *testing.T) {
	engine := nsgotest.PlatformTextEngine()
	var c *Chart
	app := nsgotest.Start(t, func(sc *core.Scope) core.Node {
		c = New(sc, Options{Height: 720, TestID: "bands"})
		theme := c.Theme()
		theme.Cursor, theme.Tooltip = core.RGBA(0x6eace6, .6), core.RGBA(0x161f3c, .68)
		c.SetTheme(theme)
		if err := c.SetData(makeTestBars(300)); err != nil {
			t.Fatal(err)
		}
		c.SetLastPriceLineVisible(true)
		c.SetPaneLegendsVisible(true)
		c.SetCursorAxisBadgesVisible(true)
		return c.View()
	}, nsgotest.TextEngine(engine), nsgotest.Size(1280, 720))
	ids := []string{"cursor"}
	for i := 1; i < render.CursorRasterPartCount; i++ {
		ids = append(ids, "cursor-"+strconv.Itoa(i))
	}
	setTooltip := func(mode TooltipMode) {
		app.Post(func() {
			if err := c.SetTooltipMode(mode); err != nil {
				t.Fatal(err)
			}
		})
		app.Settle()
	}
	for _, ratio := range []float32{1, 1.25, 1.5, 2} {
		app.SetEnvironment(core.Environment{OS: core.OSWindows, PixelRatio: ratio, CanRenderDrawings: true})
		setTooltip(TooltipFloating)
		plot := app.Find("id:bands-plot").Drawing
		app.HoverAt("id:bands", core.Point{X: 600, Y: 200})
		if app.Find("id:bands-plot").Drawing != plot {
			t.Fatal("hover re-recorded the plot")
		}
		frame := app.Find("id:bands").WindowFrame()
		scale := float64(ratio)
		pixel := func(x core.Points) int { return int(math.Round(float64(x) * scale)) }
		check := func(scope render.Scope, ids ...string) int {
			t.Helper()
			full := core.NewDrawing(engine)
			app.Post(func() {
				req := c.readoutRequest(scope, render.ScopeTextMeasurer{Scope: c.scope, Untracked: true})
				var pl render.Pipeline
				pl.Execute(render.NewNSGoPainter(full), scope, &req)
			})
			app.Settle()
			want, err := nsgotest.Render(full, frame.Size, scale)
			if err != nil {
				t.Fatal(err)
			}
			got := image.NewRGBA(want.Bounds())
			area := 0
			regions := make([]image.Rectangle, 0, len(ids))
			for _, id := range ids {
				v := app.FindMounted("id:bands-" + id)
				if !v.Parent.Style.Clip {
					t.Fatalf("%s has no clipping parent", id)
				}
				clip := v.Parent.WindowFrame()
				if clip.Size.Width == 0 || clip.Size.Height == 0 {
					continue
				}
				if v.WindowFrame() != frame {
					t.Fatalf("%s at %g: canvas %v, chart %v", id, ratio, v.WindowFrame(), frame)
				}
				x, y := pixel(clip.Origin.X-frame.Origin.X), pixel(clip.Origin.Y-frame.Origin.Y)
				r := image.Rect(x, y, x+pixel(clip.Size.Width), y+pixel(clip.Size.Height))
				if r.Empty() || !r.In(want.Bounds()) {
					t.Fatalf("%s at %g: invalid clip %v", id, ratio, r)
				}
				for _, prev := range regions {
					if r.Overlaps(prev) {
						t.Fatalf("%s at %g: overlapping clips %v and %v", id, ratio, r, prev)
					}
				}
				regions = append(regions, r)
				area += r.Dx() * r.Dy()
				layer, err := nsgotest.Render(v.Drawing, frame.Size, scale)
				if err != nil {
					t.Fatal(err)
				}
				draw.Draw(got, r, layer, r.Min, draw.Over)
			}
			if area == 0 || !bytes.Equal(want.Pix, got.Pix) {
				t.Fatalf("%v at %g: mounted clips %v changed pixels", ids, ratio, regions)
			}
			return area
		}
		live := check(render.ScopeLegends, "chrome", "chrome-volume") + check(render.ScopeLastPrice, "last-price")
		cursor := check(render.ScopeTooltip|render.ScopeCrosshair|render.ScopeBadges, ids...)
		area := pixel(frame.Size.Width) * pixel(frame.Size.Height)
		if live*100 >= area*20 || cursor*100 >= area*30 {
			t.Fatalf("scale %g: live %d, cursor %d, chart %d", ratio, live, cursor, area)
		}
		app.HoverOut()
		if app.Exists("id:bands-cursor") {
			t.Fatal("cursor visible after pointer left chart")
		}
		setTooltip(TooltipFixed)
		check(render.ScopeTooltip, "tooltip-fixed")
	}
	app.Resize(960, 720)
	if app.Find("id:bands-chrome").WindowFrame() != app.Find("id:bands").WindowFrame() {
		t.Fatal("legend did not follow the resized chart")
	}
}
