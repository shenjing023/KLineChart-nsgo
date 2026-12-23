package klinechart

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"io"
	"math"
	"sync"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

const (
	minExportWidth  = 136
	minExportHeight = 140
	maxExportDim    = 4096
	maxExportPixels = 16_000_000
	defaultExportW  = 1280
	defaultExportH  = 720
)

// ErrExport is returned when ExportImage or ExportPNG receives invalid
// dimensions, pixel ratio, nil writer, or exceeds the 16M pixel budget.
var ErrExport = errors.New("cannot export chart image")

// ExportOptions configures offscreen chart image rendering.
type ExportOptions struct {
	Width            int     // Logical width; <=0 uses current layout width (or 1280), clamped to [136, 4096]
	Height           int     // Logical height; <=0 uses current layout height (or 720), clamped to [140, 4096]
	PixelRatio       float64 // Output scale; 0 and values below 1 default to 1.0; negative, >3.0 or non-finite values return ErrExport; total pixels <= 16,000,000
	FontData         []byte  // Optional TTF/OTF/TTC font bytes; nil uses platform font then bitmap fallback
	HideDrawings     bool    // Omit user drawings and measure ruler
	HideMarkers      bool    // Omit bar markers
	HideLegends      bool    // Omit dynamic pane legends
	HideLastPrice    bool    // Omit latest price dashed line and badge
	IncludeCrosshair bool    // Include active crosshair (default false)
}

func (c *Chart) resolveExportParams(opts ExportOptions) (w, h int, ratio float64, err error) {
	if c == nil {
		return 0, 0, 0, ErrExport
	}
	w = opts.Width
	if w <= 0 {
		if c.bounds.Width > 0 {
			w = int(math.Round(float64(c.bounds.Width)))
		} else {
			w = defaultExportW
		}
	}
	h = opts.Height
	if h <= 0 {
		if c.bounds.Height > 0 {
			h = int(math.Round(float64(c.bounds.Height)))
		} else {
			h = defaultExportH
		}
	}
	if w > maxExportDim || h > maxExportDim {
		return 0, 0, 0, ErrExport
	}
	w = max(minExportWidth, w)
	h = max(minExportHeight, h)

	ratio = opts.PixelRatio
	if ratio == 0 {
		ratio = 1.0
	}
	if !chartcore.Finite(ratio) || ratio < 0 || ratio > 3.0 {
		return 0, 0, 0, ErrExport
	}
	if ratio < 1.0 {
		ratio = 1.0
	}
	physW := int64(math.Round(float64(w) * ratio))
	physH := int64(math.Round(float64(h) * ratio))
	if physW <= 0 || physH <= 0 || physW*physH > maxExportPixels {
		return 0, 0, 0, ErrExport
	}
	return w, h, ratio, nil
}

// ExportImage renders the chart offscreen into an *image.RGBA without modifying
// any chart state, viewport, bounds, or reactive revisions. Works even on
// unmounted charts that have never been laid out.
func (c *Chart) ExportImage(opts ExportOptions) (*image.RGBA, error) {
	w, h, ratio, err := c.resolveExportParams(opts)
	if err != nil {
		return nil, err
	}
	fonts := newExportFontEngine(opts.FontData)
	d := core.NewDrawing(fonts)
	c.recordExport(d, w, h, opts)
	return rasterizeDrawing(d, w, h, ratio, fonts), nil
}

// ExportPNG renders the chart offscreen and writes a PNG image to w.
func (c *Chart) ExportPNG(w io.Writer, opts ExportOptions) error {
	if w == nil {
		return ErrExport
	}
	img, err := c.ExportImage(opts)
	if err != nil {
		return err
	}
	return png.Encode(w, img)
}

// PreparePNG records an immutable, independent snapshot on the chart's engine
// thread. The returned encoder can run on a background goroutine even after
// the chart changes or its scope is disposed. Encoding is serialized when the
// same snapshot is reused. A separate snapshot may be prepared independently.
func (c *Chart) PreparePNG(opts ExportOptions) (func(io.Writer) error, error) {
	w, h, ratio, err := c.resolveExportParams(opts)
	if err != nil {
		return nil, err
	}
	fonts := newExportFontEngine(bytes.Clone(opts.FontData))
	d := core.NewDrawing(fonts)
	c.recordExport(d, w, h, opts)
	var mu sync.Mutex
	return func(dst io.Writer) error {
		if dst == nil {
			return ErrExport
		}
		mu.Lock()
		defer mu.Unlock()
		return png.Encode(dst, rasterizeDrawing(d, w, h, ratio, fonts))
	}, nil
}

func (c *Chart) geometryForViewport(size core.Size, vp chartcore.Viewport) chartcore.Geometry {
	var panes [8]chartcore.Pane
	n := 0
	for _, p := range c.panes {
		if c.collapsed[p.ID] && c.maximized != p.ID {
			continue
		}
		panes[n] = chartcore.Pane{ID: string(p.ID), Weight: p.Weight}
		n++
	}
	return chartcore.LayoutPanesConfig(float64(size.Width), float64(size.Height), c.precision, vp, chartcore.LayoutConfig{
		PriceWeight:     c.priceWeight,
		VolumeWeight:    c.volumeWeight,
		VolumeCollapsed: c.collapsed[VolumePane],
		Maximized:       string(c.maximized),
		Extra:           panes[:n],
	})
}

// recordExport composites all requested chart layers in Z-order using a value
// copy of Viewport so the live chart's bounds, viewport, and memos stay untouched.
func (c *Chart) recordExport(d *core.Drawing, w, h int, opts ExportOptions) {
	size := core.Size{Width: core.Points(w), Height: core.Points(h)}
	viewCopy := c.window
	viewCopy.Resize(chartcore.PlotWidth(float64(w), float64(h), c.precision))
	g := c.geometryForViewport(size, viewCopy)
	r := g.Time.Visible()

	// 1. Base plot (background, grid, axes, time axis, candles/area, MA, VWAP, volume, indicators).
	_, _, ratio, _ := c.resolveExportParams(opts)
	px := newPixelAlign(ratio, 0)
	p, vol, scales := c.paneScales(g, r)
	c.recordBaseFrame(d, size, g, r, p, vol, scales, px, false, nil)
	if r.To == r.From {
		return
	}
	frame := coordinateFrame{g, p, vol, scales}

	// 2. Last price dashed line & badge.
	if !opts.HideLastPrice && c.lastPriceEnabled != nil && c.lastPriceEnabled.Get() {
		if n := c.data.Len(); n > 0 && g.Width > 0 {
			bar := c.data.Bar(n - 1)
			axis, scale, ok := frame.axis(PricePane)
			if ok {
				y := scale.Y(bar.Close, axis.Top, axis.Bottom)
				if chartcore.Finite(y) && y >= axis.Top && y <= axis.Bottom {
					y = px.strokeY(y)
					ink := c.theme.Unchanged
					if n > 1 {
						prior := c.data.Bar(n - 2).Close
						if bar.Close > prior {
							ink = c.theme.Rising
						} else if bar.Close < prior {
							ink = c.theme.Falling
						}
					}
					d.Save()
					d.SetLineWidth(float32(px.width())).SetStrokeColor(ink).SetLineDash(4, 3)
					line(d, 0, y, g.Width, y)
					d.Restore()
					bw := float64(w) - g.Width - 2
					bh := min(badgeHeight, axis.Bottom-axis.Top)
					if bw >= 12 && bh >= 10 {
						by := min(axis.Bottom-bh, max(axis.Top, y-bh/2))
						d.Save().Translate(float32(g.Width+1), float32(by))
						drawBadge(d, badgePaint{
							label:  c.axisPriceLabel(scale, bar.Close),
							width:  bw,
							height: bh,
							fg:     c.theme.Background,
							bg:     ink,
							border: c.theme.Grid,
						})
						d.Restore()
					}
				}
			}
		}
	}

	// 3. Drawings & measure ruler.
	if !opts.HideDrawings {
		c.paintDrawingsWithHitCache(d, frame, false)
		c.paintMeasure(d, frame, false, px)
	}

	// 4. Bar markers.
	if !opts.HideMarkers && len(c.markers.items) > 0 {
		c.paintMarkers(d, frame)
	}

	// 5. Fixed top tooltip & dynamic pane legends.
	if c.tooltipModeValue() == TooltipFixed {
		if fp := c.makeFixedTooltip(g); fp.height > 0 {
			d.Save().Translate(0, float32(fixedTooltipY))
			c.drawFixedTooltip(d, fp)
			d.Restore()
		}
	}
	if !opts.HideLegends && c.paneLegendsVisible() {
		for slot := 0; slot < len(g.Extra)+2; slot++ {
			m := c.makeLegend(slot, g)
			if m.paint.height > 0 {
				d.Save().Translate(0, float32(m.y))
				drawLegend(d, m.paint, c.precision)
				d.Restore()
			}
		}
	}

	// 6. Optional crosshair.
	if opts.IncludeCrosshair {
		f := c.cursorFrame.Get()
		if f.shown && f.index >= 0 && f.index < c.data.Len() {
			cx := g.Time.Center(f.index)
			if cx >= 0 && cx <= g.Width {
				cx = px.strokeX(cx)
				d.Save()
				d.SetLineWidth(float32(px.width())).SetStrokeColor(c.theme.Cursor).SetLineDash(4, 4)
				line(d, cx, g.Top(), cx, g.Bottom())
				if !f.remote {
					// A live Y is a point in the source pane, not the export.
					// Convert it to a value before projecting onto the
					// independently laid out export pane and scale.
					srcAxis, srcScale, srcOK := c.displayFrame().axis(f.pane)
					dstAxis, dstScale, dstOK := frame.axis(f.pane)
					if srcOK && dstOK {
						value := srcScale.ValueAt(f.y, srcAxis.Top, srcAxis.Bottom)
						y := dstScale.Y(value, dstAxis.Top, dstAxis.Bottom)
						if chartcore.Finite(value) && chartcore.Finite(y) && y >= dstAxis.Top && y <= dstAxis.Bottom {
							y = px.strokeY(y)
							line(d, 0, y, g.Width, y)
						}
					}
				}
				d.Restore()
			}
		}
	}
}
