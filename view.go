package klinechart

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"github.com/shenjing023/KLineChart-nsgo/internal/interact"
	"github.com/shenjing023/KLineChart-nsgo/internal/render"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

type overlayDrawerAdapter struct {
	c *Chart
}

func (a overlayDrawerAdapter) PaintOverlays(p gfx.Painter, ctx render.OverlayPaintContext) {
	ic := interact.FrameContext{
		Layout:      ctx.Layout,
		Scales:      ctx.Scales,
		Primary:     ctx.Primary,
		Pixel:       ctx.Pixel,
		Measurer:    ctx.Measurer,
		Precision:   ctx.Precision,
		Accent:      ctx.Theme.Average[1],
		TextColor:   ctx.Theme.Text,
		BGColor:     ctx.Theme.Background,
		GridColor:   ctx.Theme.Grid,
		HasPaneAxis: a.c.hasPaneAxis,
	}
	a.c.interact.PaintAll(p, ic, ctx.OffsetX, ctx.ForExport)
}

func (c *Chart) interactContext(untrackedText bool) interact.FrameContext {
	snap := c.frame.Snapshot()
	if snap.Layout == nil {
		snap = c.frame.Commit(gfx.DirtyAll, c.commitInput())
	}
	var layout scene.LayoutSnapshot
	var scales map[scene.AxisKey]scene.PriceScale
	if snap.Layout != nil {
		layout = *snap.Layout
	}
	if snap.Scales != nil {
		scales = snap.Scales.Scales
	}
	rt := c.renderTheme()
	return interact.FrameContext{
		Layout:      layout,
		Scales:      scales,
		Primary:     &c.store,
		Pixel:       gfx.NewPixelAlign(c.pixelRatio(), 0),
		Measurer:    render.ScopeTextMeasurer{Scope: c.scope, Untracked: untrackedText},
		Precision:   c.precision,
		Accent:      rt.Average[1],
		TextColor:   rt.Text,
		BGColor:     rt.Background,
		GridColor:   rt.Grid,
		HasPaneAxis: c.hasPaneAxis,
	}
}

func (c *Chart) activeScales(snap render.FrameSnapshot) map[scene.AxisKey]scene.PriceScale {
	if c.panSlab != nil {
		return c.panSlab.Scales
	}
	if snap.Scales != nil {
		return snap.Scales.Scales
	}
	return nil
}

func (c *Chart) makeFrameRequest(scope render.Scope, layout scene.LayoutSnapshot, scales map[scene.AxisKey]scene.PriceScale, px gfx.PixelAlign, measurer gfx.TextMeasurer, forExport bool) render.FrameRequest {
	req := render.FrameRequest{
		Layout:           layout,
		Scales:           scales,
		Model:            c.scene,
		Primary:          &c.store,
		Compute:          c.compute,
		Theme:            c.renderTheme(),
		PriceStyle:       toRenderPriceStyle(c.priceStyle),
		TooltipMode:      toRenderTooltipMode(c.tooltipMode),
		Timezone:         c.options.Timezone,
		Precision:        c.precision,
		Pixel:            px,
		Measurer:         measurer,
		SeriesStyles:     c.seriesStyles,
		VolumeStyleFn:    c.volumeStyleFn,
		Markers:          c.markers,
		OverlayDrawer:    overlayDrawerAdapter{c: c},
		ShowLastPrice:    c.showLastPrice,
		ShowLegends:      c.showLegends,
		ShowCursorBadges: c.showCursorBadges,
		Cursor:           c.cursor,
		ForExport:        forExport,
	}
	if scope.Has(render.ScopeMeasure) {
		req.Measure = c.buildMeasurePaint(layout, scales, 0)
	}
	if scope.Has(render.ScopeHover) {
		req.HoverUI = c.buildHoverUIPaint(layout)
	}
	return req
}

func (c *Chart) buildMeasurePaint(layout scene.LayoutSnapshot, scales map[scene.AxisKey]scene.PriceScale, offsetX float64) *render.MeasurePaint {
	m := c.interact.Measure()
	if !m.Visible || c.store.Len() == 0 {
		return nil
	}
	pane, ok := layout.PaneByID(m.Pane)
	if !ok {
		return nil
	}
	axisID := m.Axis
	if axisID == "" {
		axisID = scene.DefaultAxis
	}
	top, bot, ok := pane.AxisRect(axisID)
	if !ok {
		return nil
	}
	scale, ok := scales[scene.AxisKey{Pane: pane.ID, Axis: axisID}]
	if !ok {
		return nil
	}
	i1, _, ok1 := scene.ResolveAnchor(&c.store, m.Start)
	i2, _, ok2 := scene.ResolveAnchor(&c.store, m.End)
	if !ok1 || !ok2 {
		return nil
	}
	x1 := layout.PlotLeft - offsetX + layout.Time.Center(i1)
	x2 := layout.PlotLeft - offsetX + layout.Time.Center(i2)
	y1 := scale.Y(m.Start.Value, top, bot)
	y2 := scale.Y(m.End.Value, top, bot)
	rt := c.renderTheme()
	accent := rt.Rising
	if m.End.Value < m.Start.Value {
		accent = rt.Falling
	}
	var lines []string
	if stats, ok := interact.ComputeMeasureStats(&c.store, m); ok {
		sign := "+"
		if stats.PriceDelta < 0 {
			sign = ""
		}
		pctText := "—"
		if stats.HasPercent {
			pctText = fmt.Sprintf("%s%.2f%%", sign, stats.PercentChange)
		}
		lines = []string{
			fmt.Sprintf("%s%s (%s)", sign, render.FormatPrice(stats.PriceDelta, c.precision), pctText),
			fmt.Sprintf("%d bars · Vol %s", stats.BarCount, render.FormatVolume(stats.SumVolume)),
		}
	}
	return &render.MeasurePaint{
		Visible: true,
		X1:      x1,
		Y1:      y1,
		X2:      x2,
		Y2:      y2,
		Clip:    gfx.Rect{X: layout.PlotLeft - offsetX, Y: pane.Top, W: layout.PlotWidth, H: pane.Bottom - pane.Top},
		Fill:    accent.WithAlphaFrac(0.14),
		Stroke:  accent,
		LabelBG: rt.Tooltip,
		LabelFG: rt.Text,
		Lines:   lines,
	}
}

func (c *Chart) buildHoverUIPaint(layout scene.LayoutSnapshot) *render.HoverUIPaint {
	rt := c.renderTheme()
	ui := &render.HoverUIPaint{
		BoxZoomFill:   rt.Average[1].WithAlphaFrac(0.15),
		BoxZoomStroke: rt.Average[1],
		DividerLeft:   layout.PlotLeft,
		DividerRight:  layout.PlotRight(),
		DividerColor:  rt.Average[1],
		MagnetColor:   rt.Average[0],
	}
	hasAny := false
	if bz := c.interact.BoxZoom(); bz.Active {
		x0, x1 := min(bz.StartX, bz.CurX), max(bz.StartX, bz.CurX)
		r := gfx.Rect{X: x0, Y: layout.Top(), W: max(1, x1-x0), H: max(0, layout.Bottom()-layout.Top())}
		ui.BoxZoom = &r
		hasAny = true
	}
	if dy := c.interact.DividerGuideY(); dy > 0 {
		ui.DividerGuideY = dy
		hasAny = true
	}
	if mag := c.interact.MagnetSnap(); mag != nil && mag.Snapped {
		pt := mag.Screen
		ui.MagnetPoint = &pt
		hasAny = true
	}
	if !hasAny {
		return nil
	}
	return ui
}

func (c *Chart) applyInteractResult(res interact.EventResult) {
	wantPanCursor := c.interact.Gesture() == interact.GestureViewportPan
	if c.panCursor.GetUntracked() != wantPanCursor {
		c.panCursor.Set(wantPanCursor)
	}
	if res.ToolChanged {
		bump(c.toolRev)
	}
	if res.MetaChanged {
		bump(c.overlayMetaRev)
	}
	if res.PanDeltaBars != 0 {
		c.pointerPan(res.PanDeltaBars)
		if res.CursorUpdated {
			if snap := c.frame.Snapshot(); snap.Layout != nil {
				if idx, ok := snap.Layout.Time.Pick(res.CursorX - snap.Layout.PlotLeft); ok {
					res.CursorIndex = idx
				} else {
					res.CursorUpdated = false
					res.CursorHidden = true
				}
			}
		}
	}
	if res.WheelPanDeltaBars != 0 {
		if c.vp.Pan(res.WheelPanDeltaBars) {
			c.clearPanSlab()
			res.Dirty |= gfx.DirtyViewport | gfx.DirtyScale
			c.broadcastTimeRange()
			if !res.RequestHistory {
				c.maybeRequestHistory()
			}
		}
	}
	if res.PanFinished {
		c.finishPan()
	}
	if res.ScrollToLatest {
		c.ScrollToLatest()
	}
	if res.ZoomSpace > 0 {
		if c.vp.Zoom(res.ZoomSpace, res.ZoomX) {
			c.clearPanSlab()
			res.Dirty |= gfx.DirtyViewport | gfx.DirtyScale
			c.broadcastTimeRange()
		}
	}
	if res.FocusRange != nil {
		if c.vp.FocusRange(res.FocusRange[0], res.FocusRange[1]) {
			c.clearPanSlab()
			res.Dirty |= gfx.DirtyViewport | gfx.DirtyScale
			c.broadcastTimeRange()
		}
	}
	if res.SetManualScale != nil {
		b := res.SetManualScale.Bounds
		if err := c.scene.SetAxisManualScale(res.SetManualScale.Key.Pane, res.SetManualScale.Key.Axis, &b); err == nil {
			res.Dirty |= gfx.DirtyLayout | gfx.DirtyScale
		}
	}
	if res.ResetManualScale != nil {
		if err := c.scene.SetAxisManualScale(res.ResetManualScale.Pane, res.ResetManualScale.Axis, nil); err == nil {
			res.Dirty |= gfx.DirtyLayout | gfx.DirtyScale
		}
	}
	if res.ResizePanes != nil {
		c.applyPaneResize(res.ResizePanes.Upper, res.ResizePanes.Lower, res.ResizePanes.DeltaY)
		res.Dirty |= gfx.DirtyLayout
	}
	if res.RequestHistory {
		c.maybeRequestHistory()
	}
	if res.CursorHidden {
		if c.cursor.Shown {
			c.cursor = render.CursorSnapshot{}
			c.broadcastCursor()
			res.Dirty |= gfx.DirtyCursor
		}
	} else if res.CursorUpdated {
		next := render.CursorSnapshot{
			Shown:  true,
			Remote: false,
			Index:  res.CursorIndex,
			X:      res.CursorX,
			Y:      res.CursorY,
			Pane:   res.CursorPane,
		}
		if next != c.cursor {
			c.cursor = next
			c.broadcastCursor()
			res.Dirty |= gfx.DirtyCursor
		}
	}
	if res.Dirty != 0 {
		c.commit(res.Dirty)
	}
}

func (c *Chart) applyPaneResize(upper, lower scene.PaneID, deltaY float64) {
	snap := c.frame.Snapshot()
	if snap.Layout == nil {
		return
	}
	pu, ok1 := snap.Layout.PaneByID(upper)
	pl, ok2 := snap.Layout.PaneByID(lower)
	if !ok1 || !ok2 {
		return
	}
	uh := pu.Bottom - pu.Top
	lh := pl.Bottom - pl.Top
	total := uh + lh
	if total <= 0 {
		return
	}
	nextU := max(32.0, min(total-32.0, uh+deltaY))
	nextL := total - nextU
	var sumW float64
	for _, p := range c.scene.Panes() {
		if p.ID == upper || p.ID == lower {
			sumW += p.Weight
		}
	}
	if sumW <= 0 {
		sumW = 2.0
	}
	_ = c.scene.SetPaneWeight(upper, sumW*(nextU/total))
	_ = c.scene.SetPaneWeight(lower, sumW*(nextL/total))
	c.clearPanSlab()
}

// View returns the native layered NSGo node tree for this Chart. Mount once per Chart.
func (c *Chart) View() core.Node {
	id := c.options.TestID
	abs := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Width: core.Pct(100), Height: core.Pct(100)}
	full := core.Style{Width: core.Pct(100), Height: core.Pct(100)}

	measurer := render.ScopeTextMeasurer{Scope: c.scope, Untracked: false}

	return core.View{
		TestID:    id,
		Ref:       &c.viewRef,
		Focusable: func() bool { return true },
		StyleFunc: func() core.Style {
			c.baseRev.Get()
			s := core.Style{Width: core.Pct(100), Height: core.Pt(c.options.Height)}
			if c.panCursor.Get() {
				s.Cursor = core.CursorPointer
			}
			return s
		},
		OnLayout: func(b core.Bounds) {
			sizeChanged := c.bounds != b.Size
			c.bounds = b.Size
			layout := c.scene.Layout(float64(b.Size.Width), float64(b.Size.Height), c.vp)
			resized := c.vp.Resize(layout.PlotWidth)
			if sizeChanged || resized {
				c.reconcile(gfx.DirtyLayout|gfx.DirtyViewport|gfx.DirtyScale, reconcileClearPanSlab|reconcileSyncCursor)
			}
		},
		OnMouseDown: func(e core.MouseButtonEvent) {
			if e.Button != core.MouseButtonLeft {
				return
			}
			res := c.interact.OnMouseDown(c.interactContext(true), gfx.Point{X: float64(e.Position.X), Y: float64(e.Position.Y)}, interact.Modifiers{
				Shift: e.Modifiers.Shift,
				Ctrl:  e.Modifiers.Control,
				Meta:  e.Modifiers.Platform,
			})
			// Focus only on desktop when engaging an overlay or active tool so casual
			// panning does not steal keyboard focus from host input controls.
			if (c.env == nil || c.env.Idiom() == core.IdiomDesktop) &&
				(res.MetaChanged || res.ToolChanged || c.interact.SelectedID() != "" || c.interact.ToolMode() != interact.ToolIdle) {
				c.viewRef.Focus()
			}
			c.applyInteractResult(res)
		},
		OnMouseMove: func(e core.MouseEvent) {
			res := c.interact.OnMouseMove(c.interactContext(true), gfx.Point{X: float64(e.Position.X), Y: float64(e.Position.Y)}, e.PressedButton == core.MouseButtonLeft, interact.Modifiers{
				Shift: e.Modifiers.Shift,
				Ctrl:  e.Modifiers.Control,
				Meta:  e.Modifiers.Platform,
			})
			c.applyInteractResult(res)
		},
		OnMouseUp: func(e core.MouseButtonEvent) {
			if e.Button != core.MouseButtonLeft {
				return
			}
			res := c.interact.OnMouseUp(c.interactContext(true), gfx.Point{X: float64(e.Position.X), Y: float64(e.Position.Y)}, interact.Modifiers{
				Shift: e.Modifiers.Shift,
				Ctrl:  e.Modifiers.Control,
				Meta:  e.Modifiers.Platform,
			})
			c.applyInteractResult(res)
		},
		OnMouseLeave: func(core.MouseEvent) {
			c.applyInteractResult(c.interact.OnMouseLeave())
		},
		OnWheel: func(e core.WheelEvent) bool {
			res := c.interact.OnWheel(
				c.interactContext(true),
				gfx.Point{X: float64(e.Position.X), Y: float64(e.Position.Y)},
				float64(e.Delta.X),
				float64(e.Delta.Y),
				c.WheelZoomSensitivity(),
				interact.Modifiers{Shift: e.Modifiers.Shift, Ctrl: e.Modifiers.Control, Meta: e.Modifiers.Platform},
			)
			before := c.vp
			c.applyInteractResult(res)
			// Touchpad gestures follow the answer to GestureBegan, which carries no delta yet.
			return e.Phase == core.GestureBegan || res.RequestHistory || c.vp != before
		},
		OnPinch: func(e core.GestureEvent) {
			switch e.Phase {
			case core.GestureBegan:
				c.pinchLastScale = 1.0
			case core.GestureChanged:
				if c.pinchLastScale <= 0 {
					c.pinchLastScale = 1.0
				}
				val := float64(e.Value)
				if val > 0 {
					delta := val / c.pinchLastScale
					c.pinchLastScale = val
					res := c.interact.OnPinch(c.interactContext(true), gfx.Point{X: float64(e.Position.X), Y: float64(e.Position.Y)}, delta)
					c.applyInteractResult(res)
				}
			case core.GestureEnded, core.GestureCancelled:
				c.pinchLastScale = 0
			}
		},
		OnKeyDown: func(e core.KeyEvent) bool {
			res := c.interact.OnKeyDown(shortcutKey(e), interact.Modifiers{
				Shift: e.Modifiers.Shift,
				Ctrl:  e.Modifiers.Control,
				Meta:  e.Modifiers.Platform,
			})
			c.applyInteractResult(res)
			return res.Dirty != 0 || res.ToolChanged || res.MetaChanged || res.ScrollToLatest || res.WheelPanDeltaBars != 0
		},
		OnBlur: func() {
			c.handleBlur()
		},
		Children: []core.Node{
			// 1. Base plot canvas (Background + Grid + Y Axes + Series + TimeAxis; never touched by cursor/hover/tail).
			core.View{PointerEvents: core.PointerEventsNone, Style: abs, Children: []core.Node{
				core.Canvas{Style: full, TestID: id + "-plot", Label: c.options.Label, Draw: func(d *core.Drawing, _ core.Size) {
					c.baseRev.Get()
					snap := c.frame.Snapshot()
					if snap.Layout == nil {
						snap = c.frame.Commit(gfx.DirtyAll, c.commitInput())
					}
					if snap.Layout == nil {
						return
					}
					px := gfx.NewPixelAlign(c.pixelRatio(), 0)
					scope := render.ScopeBasePlot
					if c.panSlab != nil {
						scope = render.ScopeBasePlotPanning
					}
					req := c.makeFrameRequest(scope, *snap.Layout, c.activeScales(snap), px, measurer, false)
					if c.panSlab == nil {
						if tile := render.ComputeTailRegion(*snap.Layout, c.store.Len()); tile.Valid {
							req.Tail.BaseTailClipActive = true
							req.Tail.BaseTailClipX = tile.Left
						}
					}
					c.pipeline.Execute(c.recordingPainter(d), scope, &req)
				}},
			}},

			// 2. Narrow tail canvas (positioned at PlotLeft + tile.Left with aligned PixelAlign.OffsetX).
			core.View{PointerEvents: core.PointerEventsNone, StyleFunc: func() core.Style {
				c.baseRev.Get()
				s := abs
				var tile render.TailRegion
				var plotLeft float64
				if c.panSlab == nil {
					if snap := c.frame.Snapshot(); snap.Layout != nil {
						plotLeft = snap.Layout.PlotLeft
						tile = render.ComputeTailRegion(*snap.Layout, c.store.Len())
					}
				}
				if tile.Valid {
					s.Left = core.Pt(core.Points(plotLeft + tile.Left))
					s.Width = core.Pt(core.Points(tile.Width))
				} else {
					s.Width = core.Pt(0)
				}
				return s
			}, Children: []core.Node{
				core.Canvas{Style: full, TestID: id + "-tail", Draw: func(d *core.Drawing, _ core.Size) {
					c.baseRev.Get()
					c.tailRev.Get()
					if c.panSlab != nil {
						return
					}
					snap := c.frame.Snapshot()
					if snap.Layout == nil || snap.Scales == nil {
						return
					}
					tile := render.ComputeTailRegion(*snap.Layout, c.store.Len())
					if !tile.Valid {
						return
					}
					vis := snap.Layout.Time.Visible()
					last := vis.To - 1
					px := gfx.NewPixelAlign(c.pixelRatio(), snap.Layout.PlotLeft+tile.Left)
					tailLayout := *snap.Layout
					tailLayout.PlotLeft = 0
					tailLayout.PlotWidth = tile.Width
					req := c.makeFrameRequest(render.ScopeTail, tailLayout, snap.Scales.Scales, px, measurer, false)
					req.Tail = render.TailContext{
						Active:       true,
						BarRange:     scene.Range{From: last, To: last + 1},
						ConnectRange: scene.Range{From: max(vis.From, last-1), To: last + 1},
						OffsetX:      tile.Left,
					}
					c.pipeline.Execute(c.recordingPainter(d), render.ScopeTail, &req)
				}},
			}},

			// 3. Retained PanSlab container clipped at [PlotLeft, PlotLeft+PlotWidth].
			// Transparent strip over -plot's Background+Grid+Axes to avoid full-screen Direct2D overdraw.
			core.View{PointerEvents: core.PointerEventsNone, StyleFunc: func() core.Style {
				c.panSlabRev.Get()
				s := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Height: core.Pct(100), Overflow: core.Hidden, Width: core.Pt(0)}
				if c.panSlab != nil {
					if snap := c.frame.Snapshot(); snap.Layout != nil {
						s.Left = core.Pt(core.Points(snap.Layout.PlotLeft))
						s.Width = core.Pt(core.Points(snap.Layout.PlotWidth))
					}
				}
				return s
			}, Children: []core.Node{
				core.Canvas{TestID: id + "-pan", StyleFunc: func() core.Style {
					c.panTransformRev.Get()
					c.panSlabRev.Get()
					s := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Height: core.Pct(100), Width: core.Pt(0)}
					if c.panSlab != nil {
						if snap := c.frame.Snapshot(); snap.Layout != nil {
							s.Width = core.Pt(core.Points(c.panSlab.Layout.PlotWidth))
							x := snap.Layout.Time.X(c.panSlab.FirstU)
							s.Transform = core.Transform{TranslateX: core.Points(x)}
						}
					}
					return s
				}, Draw: func(d *core.Drawing, _ core.Size) {
					c.panSlabRev.Get()
					c.overlayRev.Get()
					if c.panSlab == nil {
						return
					}
					slabLayout := c.panSlab.Layout
					slabLayout.PlotLeft = 0
					px := gfx.NewPixelAlign(c.pixelRatio(), c.panSlab.Layout.PlotLeft)
					req := c.makeFrameRequest(render.ScopePanSlab, slabLayout, c.panSlab.Scales, px, measurer, false)
					c.pipeline.Execute(c.recordingPainter(d), render.ScopePanSlab, &req)
				}},
			}},

			// 4. Dynamic pane legends (mounted on demand via bool signal; zero GPU surface when disabled).
			core.Dynamic(func(_ *core.Scope) core.Node {
				if !c.legendsMount.Get() {
					return nil
				}
				return core.View{PointerEvents: core.PointerEventsNone, Style: abs, Children: []core.Node{
					core.Canvas{Style: full, TestID: id + "-chrome", Draw: func(d *core.Drawing, _ core.Size) {
						c.chromeRev.Get()
						if !c.showLegends {
							return
						}
						snap := c.frame.Snapshot()
						if snap.Layout == nil {
							return
						}
						px := gfx.NewPixelAlign(c.pixelRatio(), 0)
						req := c.makeFrameRequest(render.ScopeLegends, *snap.Layout, c.activeScales(snap), px, measurer, false)
						c.pipeline.Execute(c.recordingPainter(d), render.ScopeLegends, &req)
					}},
				}}
			}),

			// 5. Last price dashed line & badge (mounted on demand via bool signal; isolated on lastPriceRev).
			core.Dynamic(func(_ *core.Scope) core.Node {
				if !c.lastPriceMount.Get() {
					return nil
				}
				return core.View{PointerEvents: core.PointerEventsNone, Style: abs, Children: []core.Node{
					core.Canvas{Style: full, TestID: id + "-last-price", Draw: func(d *core.Drawing, _ core.Size) {
						c.lastPriceRev.Get()
						if !c.showLastPrice {
							return
						}
						snap := c.frame.Snapshot()
						if snap.Layout == nil {
							return
						}
						px := gfx.NewPixelAlign(c.pixelRatio(), 0)
						req := c.makeFrameRequest(render.ScopeLastPrice, *snap.Layout, c.activeScales(snap), px, measurer, false)
						c.pipeline.Execute(c.recordingPainter(d), render.ScopeLastPrice, &req)
					}},
				}}
			}),

			// 6. Persistent overlays & markers (mounted on demand via bool signal; zero-size while panning).
			core.Dynamic(func(_ *core.Scope) core.Node {
				if !c.drawingsMount.Get() {
					return nil
				}
				return core.View{PointerEvents: core.PointerEventsNone, StyleFunc: func() core.Style {
					c.panSlabRev.Get()
					s := abs
					if c.panSlab != nil {
						s.Width = core.Pt(0)
					}
					return s
				}, Children: []core.Node{
					core.Canvas{Style: full, TestID: id + "-drawings", Draw: func(d *core.Drawing, _ core.Size) {
						c.overlayRev.Get()
						_, hasDraft := c.interact.Draft()
						if c.interact.Store().Len() == 0 && len(c.markers) == 0 && !hasDraft {
							return
						}
						snap := c.frame.Snapshot()
						if snap.Layout == nil || snap.Scales == nil {
							return
						}
						px := gfx.NewPixelAlign(c.pixelRatio(), 0)
						scope := render.ScopeMarkers | render.ScopeDrawings
						req := c.makeFrameRequest(scope, *snap.Layout, snap.Scales.Scales, px, measurer, false)
						c.pipeline.Execute(c.recordingPainter(d), scope, &req)
					}},
				}}
			}),

			// 7. Measure ruler layer (mounted on demand via bool signal; isolated on measureRev).
			core.Dynamic(func(_ *core.Scope) core.Node {
				if !c.measureMount.Get() {
					return nil
				}
				return core.View{PointerEvents: core.PointerEventsNone, StyleFunc: func() core.Style {
					c.panSlabRev.Get()
					s := abs
					if c.panSlab != nil {
						s.Width = core.Pt(0)
					}
					return s
				}, Children: []core.Node{
					core.Canvas{Style: full, TestID: id + "-measure", Draw: func(d *core.Drawing, _ core.Size) {
						c.measureRev.Get()
						if !c.interact.Measure().Visible {
							return
						}
						snap := c.frame.Snapshot()
						if snap.Layout == nil || snap.Scales == nil {
							return
						}
						px := gfx.NewPixelAlign(c.pixelRatio(), 0)
						req := c.makeFrameRequest(render.ScopeMeasure, *snap.Layout, snap.Scales.Scales, px, measurer, false)
						c.pipeline.Execute(c.recordingPainter(d), render.ScopeMeasure, &req)
					}},
				}}
			}),

			// 8. Transient interaction UI (mounted on demand via bool signal; isolated on interactUIRev).
			core.Dynamic(func(_ *core.Scope) core.Node {
				if !c.interactMount.Get() {
					return nil
				}
				return core.View{PointerEvents: core.PointerEventsNone, Style: abs, Children: []core.Node{
					core.Canvas{Style: full, TestID: id + "-interact", Draw: func(d *core.Drawing, _ core.Size) {
						c.interactUIRev.Get()
						snap := c.frame.Snapshot()
						if snap.Layout == nil {
							return
						}
						px := gfx.NewPixelAlign(c.pixelRatio(), 0)
						scales := c.activeScales(snap)
						np := c.recordingPainter(d)
						req := c.makeFrameRequest(render.ScopeHover, *snap.Layout, scales, px, measurer, false)
						c.pipeline.Execute(np, render.ScopeHover, &req)
						if hv := c.interact.Hover(); hv.Kind == interact.HitOverlayBody || hv.Kind == interact.HitOverlayHandle {
							c.interact.PaintHoveredOverlay(np, c.interactContext(false), 0)
						}
					}},
				}}
			}),

			// 9. Fixed top OHLCV bar (mounted on demand via bool signal; zero unmount/remount on chromeRev).
			core.Dynamic(func(_ *core.Scope) core.Node {
				if !c.fixedTipMount.Get() {
					return nil
				}
				return core.View{PointerEvents: core.PointerEventsNone, Style: abs, Children: []core.Node{
					core.Canvas{Style: full, TestID: id + "-tooltip-fixed", Draw: func(d *core.Drawing, _ core.Size) {
						c.chromeRev.Get()
						snap := c.frame.Snapshot()
						if snap.Layout == nil {
							return
						}
						px := gfx.NewPixelAlign(c.pixelRatio(), 0)
						req := c.makeFrameRequest(render.ScopeTooltip, *snap.Layout, c.activeScales(snap), px, measurer, false)
						c.pipeline.Execute(c.recordingPainter(d), render.ScopeTooltip, &req)
					}},
				}}
			}),

			// 10. Crosshair, floating tooltip & cursor axis badges (static Style to avoid per-hover layout).
			core.View{PointerEvents: core.PointerEventsNone, Style: abs, Children: []core.Node{
				core.Canvas{Style: full, TestID: id + "-cursor", Draw: func(d *core.Drawing, _ core.Size) {
					c.cursorRev.Get()
					if !c.cursor.Shown {
						return
					}
					snap := c.frame.Snapshot()
					if snap.Layout == nil {
						return
					}
					px := gfx.NewPixelAlign(c.pixelRatio(), 0)
					scope := render.ScopeCrosshair
					if c.tooltipMode == TooltipFloating {
						scope |= render.ScopeTooltip
					}
					if c.showCursorBadges {
						scope |= render.ScopeBadges
					}
					req := c.makeFrameRequest(scope, *snap.Layout, c.activeScales(snap), px, measurer, false)
					c.pipeline.Execute(c.recordingPainter(d), scope, &req)
				}},
			}},
		},
	}
}

// recordingPainter is engine-thread confined, like the rendering pipeline.
func (c *Chart) recordingPainter(d *core.Drawing) *render.NSGoPainter {
	c.painter.Reset(d)
	return &c.painter
}

// shortcutKey falls back to the physical key position on layouts that type
// non-Latin letters, keeping the built-in Ctrl shortcuts layout independent.
func shortcutKey(e core.KeyEvent) string {
	if len(e.Key) == 1 && (e.Key[0]|0x20) >= 'a' && (e.Key[0]|0x20) <= 'z' {
		return e.Key
	}
	if len(e.Code) == 4 && e.Code[:3] == "Key" && e.Code[3] >= 'A' && e.Code[3] <= 'Z' {
		return string(rune(e.Code[3] - 'A' + 'a'))
	}
	return e.Key
}
