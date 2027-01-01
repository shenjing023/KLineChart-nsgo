package klinechart

import (
	"image"
	"io"
	"math"

	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/raster"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

// ExportOptions configures offscreen chart image rendering.
type ExportOptions struct {
	Width            int     // Logical width; <=0 uses layout width or 1280, clamped to [136, 4096]
	Height           int     // Logical height; <=0 uses layout height or 720, clamped to [140, 4096]
	PixelRatio       float64 // Output scale; 0 or (0,1) defaults to 1.0; <0, >3.0 or non-finite returns ErrExport; <= 16M physical px
	FontData         []byte  // Optional TTF/OTF/TTC bytes; nil falls back to system font then bitmap font
	HideDrawings     bool    // Omit user overlays and measure ruler
	HideMarkers      bool    // Omit bar markers
	HideLegends      bool    // Omit dynamic pane legends
	HideLastPrice    bool    // Omit latest price dashed line and badge
	IncludeCrosshair bool    // Include active crosshair (default false)
}

func (c *Chart) resolveExportParams(opts ExportOptions) (w, h int, ratio float64, err error) {
	if c == nil {
		return 0, 0, 0, ErrExport
	}
	fbW := int(math.Round(float64(c.bounds.Width)))
	fbH := int(math.Round(float64(c.bounds.Height)))
	w, h, ratio, err = raster.ResolveParams(opts.Width, opts.Height, fbW, fbH, opts.PixelRatio)
	if err != nil {
		return 0, 0, 0, err
	}
	vpCopy := c.vp
	prelim := c.scene.Layout(float64(w), float64(h), vpCopy)
	if prelim.PlotWidth <= 0 || len(prelim.Panes) == 0 {
		return 0, 0, 0, ErrExport
	}
	return w, h, ratio, nil
}

// recordExportTape records an immutable gfx.Tape on the engine thread using value copies
// of Viewport and FrameState so live chart state and signals stay untouched.
func (c *Chart) recordExportTape(w, h int, ratio float64, fonts *raster.FontEngine, opts ExportOptions) *gfx.Tape {
	vpCopy := c.vp
	prelim := c.scene.Layout(float64(w), float64(h), vpCopy)
	vpCopy.Resize(prelim.PlotWidth)
	layout := c.scene.Layout(float64(w), float64(h), vpCopy)
	scales := c.scene.ComputeScales(&c.store, c.compute, layout, layout.Time.Visible())

	scope := render.ScopeFullExport
	if opts.HideDrawings {
		scope &^= render.ScopeDrawings | render.ScopeMeasure
	}
	if opts.HideMarkers {
		scope &^= render.ScopeMarkers
	}
	if opts.HideLegends {
		scope &^= render.ScopeLegends
	}
	if opts.HideLastPrice {
		scope &^= render.ScopeLastPrice
	}
	if !opts.IncludeCrosshair {
		scope &^= render.ScopeCrosshair | render.ScopeBadges
	}

	px := gfx.NewPixelAlign(ratio, 0)
	req := c.makeFrameRequest(scope, layout, scales, px, fonts, true)
	req.ShowLastPrice = c.showLastPrice && !opts.HideLastPrice
	req.ShowLegends = c.showLegends && !opts.HideLegends
	switch {
	case !opts.IncludeCrosshair:
		req.Cursor = render.CursorSnapshot{}
	case c.program.active:
		req.Cursor = c.projectProgram(layout, scales)
	case c.cursor.Shown && !c.cursor.Remote:
		// Reproject live cursor Y through domain value onto the independently laid-out export pane.
		if live := c.frame.Snapshot(); live.Layout != nil && live.Scales != nil {
			if srcPane, ok := live.Layout.PaneByID(c.cursor.Pane); ok {
				if dstPane, ok := layout.PaneByID(c.cursor.Pane); ok {
					srcTop, srcBot, ok1 := srcPane.AxisRect(c.cursor.Axis)
					dstTop, dstBot, ok2 := dstPane.AxisRect(c.cursor.Axis)
					ax := c.cursor.Axis
					if ax == "" {
						ax = scene.DefaultAxis
					}
					if ok1 && ok2 {
						req.Cursor = c.cursor
						key := scene.AxisKey{Pane: c.cursor.Pane, Axis: ax}
						if sSc, exists := live.Scales.Scales[key]; exists {
							if dSc, exists2 := scales[key]; exists2 {
								val := sSc.ValueAt(c.cursor.Y, srcTop, srcBot)
								req.Cursor.Y = dSc.Y(val, dstTop, dstBot)
							}
						}
					}
				}
			}
		}
	}

	tape := &gfx.Tape{}
	var pl render.Pipeline
	pl.Execute(tape, scope, &req)
	return tape
}

// ExportImage renders the chart offscreen into *image.RGBA without mutating live chart state.
func (c *Chart) ExportImage(opts ExportOptions) (*image.RGBA, error) {
	w, h, ratio, err := c.resolveExportParams(opts)
	if err != nil {
		return nil, err
	}
	fonts := raster.NewFontEngine(opts.FontData)
	tape := c.recordExportTape(w, h, ratio, fonts, opts)
	return raster.Rasterize(tape, w, h, ratio, fonts), nil
}

// ExportPNG renders the chart offscreen and writes PNG bytes to dst.
func (c *Chart) ExportPNG(dst io.Writer, opts ExportOptions) error {
	if dst == nil {
		return ErrExport
	}
	w, h, ratio, err := c.resolveExportParams(opts)
	if err != nil {
		return err
	}
	fonts := raster.NewFontEngine(opts.FontData)
	tape := c.recordExportTape(w, h, ratio, fonts, opts)
	return raster.WithRasterized(tape, w, h, ratio, fonts, func(img *image.RGBA) error { return raster.EncodePNG(dst, img) })
}

// PreparePNG records an immutable gfx.Tape and finishes all text measurements on the
// chart's engine thread. The returned encoder closure holds zero *core.Scope references
// and is safe to invoke concurrently across background goroutines even after disposal.
func (c *Chart) PreparePNG(opts ExportOptions) (func(io.Writer) error, error) {
	w, h, ratio, err := c.resolveExportParams(opts)
	if err != nil {
		return nil, err
	}
	fonts := raster.NewFontEngine(opts.FontData)
	tape := c.recordExportTape(w, h, ratio, fonts, opts)
	return func(dst io.Writer) error {
		if dst == nil {
			return ErrExport
		}
		return raster.WithRasterized(tape, w, h, ratio, fonts, func(img *image.RGBA) error { return raster.EncodePNG(dst, img) })
	}, nil
}
