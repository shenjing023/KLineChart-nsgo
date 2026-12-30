package klinechart

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

type noopKernel struct{}

func (noopKernel) ComputeRange(*time.Location, ComputeBarView, []ComputeSeriesView, ComputeOutputWriter, int, int, bool) {
}

func (noopKernel) UpdateTail(*time.Location, ComputeBarView, []ComputeSeriesView, ComputeOutputWriter, bool) {
}

func TestSemanticColorsResolveAtPublicBoundaries(t *testing.T) {
	bars := makeTestBars(120)
	var c *Chart
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		theme := DarkTheme()
		theme.Background = core.ColorBackground
		theme.Rising = core.ColorAccent
		mixed, err := core.ParseColor("color-mix(in srgb, #ff0000 50%, #0000ff)")
		if err != nil {
			t.Fatal(err)
		}
		theme.Grid = mixed
		c = New(cx, Options{Height: 500, TestID: "semantic", Theme: &theme})
		if err := c.SetData(bars); err != nil {
			t.Fatal(err)
		}
		if err := c.AddCompareSeries("sem-cmp", PricePane, DefaultAxis, AlignExact, core.ColorText, "CMP", bars); err != nil {
			t.Fatal(err)
		}
		if err := c.AddOverlay(Overlay{
			ID:     "sem-line",
			Kind:   OverlayHorizontalLine,
			Pane:   PricePane,
			Points: []Anchor{{Timestamp: bars[60].Timestamp, Value: bars[60].Close}},
			Style:  &OverlayStyle{Color: core.ColorAccent},
		}); err != nil {
			t.Fatal(err)
		}
		if err := c.AddOverlay(Overlay{
			ID:     "sem-current",
			Kind:   OverlayHorizontalLine,
			Pane:   PricePane,
			Points: []Anchor{{Timestamp: bars[62].Timestamp, Value: bars[62].Close}},
			Style:  &OverlayStyle{Color: core.CurrentColor},
		}); err != nil {
			t.Fatal(err)
		}
		c.SetMarkers([]BarMarker{{Timestamp: bars[61].Timestamp, Shape: MarkerCircle, Color: core.ColorText, Text: "m"}})
		c.SetVolumeStyle(func(Bar, int) VolumeStyle { return VolumeStyle{Color: core.ColorAccent, Custom: true} })
		return c.View()
	}, nsgotest.Size(1000, 500), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop, Dark: true}))
	app.Settle()

	var accent, text, background core.Color
	app.Post(func() {
		accent = c.scope.ResolveColor(core.ColorAccent)
		text = c.scope.ResolveColor(core.ColorText)
		background = c.scope.ResolveColor(core.ColorBackground)
		if accent.IsDeferred() || text.IsDeferred() || background.IsDeferred() {
			t.Fatal("fixture semantic colors did not resolve")
		}
		if got := core.Color(c.renderTheme().Background); got != background {
			t.Fatalf("theme background = %#x, want %#x", got, background)
		}
		if got := core.Color(c.renderTheme().Rising); got != accent {
			t.Fatalf("theme rising = %#x, want %#x", got, accent)
		}
		mixed, err := core.ParseColor("color-mix(in srgb, #ff0000 50%, #0000ff)")
		if err != nil {
			t.Fatal(err)
		}
		if got, want := core.Color(c.renderTheme().Grid), c.scope.ResolveColor(mixed); got != want || got.IsDeferred() {
			t.Fatalf("theme grid = %#x, want %#x", got, want)
		}
		if got := core.Color(c.seriesStyles["sem-cmp"].Color); got != text {
			t.Fatalf("compare color = %#x, want %#x", got, text)
		}
		if got := core.Color(c.markers[0].Color); got != text {
			t.Fatalf("marker color = %#x, want %#x", got, text)
		}
		if col, _, _ := c.volumeStyleFn(bars[0], 0); core.Color(col) != accent {
			t.Fatalf("volume color = %#x, want %#x", col, accent)
		}

		doc := c.SnapshotOverlays()
		if got := doc.Overlays[0].Style.Color; got != accent {
			t.Fatalf("overlay color = %#x, want %#x", got, accent)
		}
		if got, want := doc.Overlays[1].Style.Color, c.scope.ResolveColor(core.CurrentColor); got != want || got != text {
			t.Fatalf("currentColor overlay = %#x, want %#x (text %#x)", got, want, text)
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var decoded OverlayDocument
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		if got := decoded.Overlays[0].Style.Color; got != accent {
			t.Fatalf("round-tripped overlay color = %#x, want %#x", got, accent)
		}

		spec := ComputeNodeSpec{
			ID:      "sem-node",
			Factory: func() ComputeKernel { return noopKernel{} },
			Outputs: []ComputePlotSpec{{Name: "v", Kind: PlotLine, Color: core.ColorAccent, NegativeColor: core.ColorText}},
		}
		intSpec, err := toInternalNodeSpec(spec, c.resolveColor)
		if err != nil {
			t.Fatal(err)
		}
		if core.Color(intSpec.Outputs[0].DefaultColor) != accent || core.Color(intSpec.Outputs[0].NegativeColor) != text {
			t.Fatalf("compute output colors = (%#x, %#x), want (%#x, %#x)", intSpec.Outputs[0].DefaultColor, intSpec.Outputs[0].NegativeColor, accent, text)
		}
		if _, err := toInternalNodeSpec(spec, nil); !errors.Is(err, ErrIndicator) {
			t.Fatalf("scope-less compute spec err = %v, want ErrIndicator", err)
		}
	})
	app.Settle()

	filled := false
	if d := app.Find("id:semantic-plot").Drawing; d != nil {
		for _, op := range d.Ops {
			if op.Kind == core.DrawFillColor && op.Color == background {
				filled = true
				break
			}
		}
	}
	if !filled {
		t.Fatal("rendered plot did not paint the resolved background color")
	}
}
