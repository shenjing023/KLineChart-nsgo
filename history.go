package klinechart

import "errors"

// ErrHistoryRequest indicates a finished, cancelled, or stale request.
var ErrHistoryRequest = errors.New("historical page request is no longer current")

// ErrHistoryPage indicates a non-terminal response that made no progress.
var ErrHistoryPage = errors.New("an empty historical page must be final")

// HistoryRequest is a token for one page older than EarliestTime (Unix ms).
// The host may do blocking work in another goroutine, then use Scope.Post
// to apply the response. IDs are scoped to a single Chart.
type HistoryRequest struct {
	RequestID     uint64
	Series        Series
	Generation    uint64
	EarliestTime  int64
	RemainingLeft int
}
type historyState struct {
	handler   func(HistoryRequest)
	threshold int
	serial    uint64
	inFlight  HistoryRequest
	exhausted bool
}

func (c *Chart) resetHistory() {
	c.history.inFlight = HistoryRequest{}
	c.history.exhausted = false
}

// SetHistoryHandler opts into single-flight history pagination. Positive
// triggerBars enables automatic requests from gestures within that many real
// bars of the left edge. Nonpositive triggerBars permits only RequestHistory.
// Replacing or disabling the handler cancels outstanding request tokens.
func (c *Chart) SetHistoryHandler(triggerBars int, fn func(HistoryRequest)) {
	c.resetHistory()
	c.history.handler, c.history.threshold = fn, max(triggerBars, 0)
}

// RequestHistory requests a page explicitly (e.g. a host toolbar button).
// It returns false if there is no provider, no loaded series, a page already
// in progress, or the provider has reported the beginning of history.
func (c *Chart) RequestHistory() bool { return c.requestHistory(false) }

func (c *Chart) requestHistory(auto bool) bool {
	h := &c.history
	if h.handler == nil || h.inFlight.RequestID != 0 || h.exhausted ||
		c.generation == 0 || c.data.Len() == 0 {
		return false
	}
	r := c.VisibleRange()
	if auto && (h.threshold == 0 || r.From == r.To || r.From > h.threshold) {
		return false
	}
	h.serial++
	if h.serial == 0 {
		h.serial++
	}
	req := HistoryRequest{h.serial, c.series, c.generation, c.data.Bar(0).Timestamp, r.From}
	h.inFlight = req
	c.scope.Post(func() {
		if c.currentHistory(req.RequestID) {
			c.history.handler(req)
		}
	})
	return true
}

func (c *Chart) currentHistory(id uint64) bool {
	h := &c.history
	return id != 0 && h.inFlight.RequestID == id && h.inFlight.Generation == c.generation &&
		h.handler != nil && c.data.Len() > 0 && c.data.Bar(0).Timestamp == h.inFlight.EarliestTime
}

// ApplyHistoryPage validates the request before any store change, preserving
// the accepted page and lifecycle in one graph batch. An empty page ending
// pagination is valid; a non-empty terminal page is also supported.
func (c *Chart) ApplyHistoryPage(requestID uint64, bars []Bar, hasMore bool) error {
	if !c.currentHistory(requestID) {
		return ErrHistoryRequest
	}
	req := c.history.inFlight
	var err error
	c.scope.Batch(func() {
		if len(bars) == 0 && hasMore {
			err = ErrHistoryPage
		} else {
			err = c.PrependSeries(req.Generation, bars)
		}
		c.history.inFlight = HistoryRequest{}
		if err == nil {
			c.history.exhausted = !hasMore
		}
	})
	return err
}

// FailHistory cancels this request without scheduling a new request. A
// subsequent deliberate user gesture or RequestHistory may retry.
func (c *Chart) FailHistory(requestID uint64) bool {
	if !c.currentHistory(requestID) {
		return false
	}
	c.history.inFlight = HistoryRequest{}
	return true
}
