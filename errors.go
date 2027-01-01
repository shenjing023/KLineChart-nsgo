// Package klinechart is a native NSGo candlestick chart with zero WebView and zero CGO.
package klinechart

import (
	"errors"

	"github.com/shenjing023/KLineChart-nsgo/internal/compute"
	"github.com/shenjing023/KLineChart-nsgo/internal/data"
	"github.com/shenjing023/KLineChart-nsgo/internal/interact"
	"github.com/shenjing023/KLineChart-nsgo/internal/raster"
	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

// Unified public error sentinels across the chart facade.
var (
	// ErrInvalidBar reports an OHLCV row violating finiteness, range, or volume rules.
	ErrInvalidBar = data.ErrInvalidBar
	// ErrBarOrder reports bars whose timestamps are not strictly ascending.
	ErrBarOrder = data.ErrBarOrder
	// ErrSeries reports a stale series generation token, reserved or duplicate series ID, or invalid series mode.
	ErrSeries = scene.ErrSeries
	// ErrHistoryRequest reports an unknown or superseded history pagination RequestID.
	ErrHistoryRequest = errors.New("unknown or stale history request")
	// ErrHistoryPage reports an invalid or overlapping history page.
	ErrHistoryPage = errors.New("invalid history page")
	// ErrPane reports an invalid, duplicate, reserved, non-empty, or over-limit pane operation.
	ErrPane = scene.ErrPane
	// ErrAxis reports an invalid, duplicate, unknown, or in-use axis operation.
	ErrAxis = scene.ErrAxis
	// ErrIndicator reports an invalid indicator definition, duplicate ID, cycle, or unknown node.
	ErrIndicator = compute.ErrInvalidSpec
	// ErrOverlay reports an invalid overlay definition, duplicate ID, or unknown kind.
	ErrOverlay = interact.ErrOverlay
	// ErrExport reports invalid export dimensions, pixel ratio, nil writer, or pixel budget overflow.
	ErrExport = raster.ErrInvalidExport
	// Navigation errors distinguish invalid input, pending layout, missing pages and an absent exact bar.
	ErrNavigation     = errors.New("invalid navigation request")
	ErrNotReady       = errors.New("chart has no usable layout")
	ErrRangeNotLoaded = errors.New("time range not loaded or not visible")
	ErrBarNotFound    = errors.New("no bar at this opening time")
	// ErrSync reports an invalid SyncGroup membership operation.
	ErrSync = errors.New("invalid sync group operation")
	// ErrInvalidDocument reports an unsupported overlay document version, cross-symbol mismatch, or malformed payload.
	ErrInvalidDocument = interact.ErrInvalidDocument
)
