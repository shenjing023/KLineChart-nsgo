package klinechart

import "fmt"

// HistoryRequest describes an older-history pagination request issued to the host.
type HistoryRequest struct {
	RequestID     uint64
	Series        Series
	Before        int64
	LoadedBars    int
	RemainingLeft int
}

// HistoryHandler is invoked on the engine thread when the user approaches the left history edge.
type HistoryHandler func(HistoryRequest)

type historyState struct {
	handler   HistoryHandler
	threshold int
	pendingID uint64
	nextID    uint64
	exhausted bool
}

func (c *Chart) resetHistory() {
	c.history.pendingID = 0
	c.history.exhausted = false
}

// Series returns the active symbol and interval metadata.
func (c *Chart) Series() Series { return c.series }

// Generation returns the monotonically increasing series generation token.
func (c *Chart) Generation() uint64 { return c.generation }

// SetSeries atomically replaces series metadata and bars, returning the new generation token.
func (c *Chart) SetSeries(meta Series, bars []Bar) (uint64, error) {
	if err := c.replaceData(meta, bars); err != nil {
		return 0, err
	}
	return c.generation, nil
}

// UpdateSeries applies a live bar update guarded by generation token (rejects stale tokens with ErrSeries).
func (c *Chart) UpdateSeries(gen uint64, b Bar) error {
	if gen == 0 || gen != c.generation {
		return fmt.Errorf("%w: stale series generation", ErrSeries)
	}
	return c.UpdateBar(b)
}

// PrependSeries prepends an older history page guarded by generation token.
func (c *Chart) PrependSeries(gen uint64, bars []Bar) error {
	if gen == 0 || gen != c.generation {
		return fmt.Errorf("%w: stale series generation", ErrSeries)
	}
	return c.PrependHistory(bars)
}

// SetHistoryHandler installs a lazy older-history pagination callback.
func (c *Chart) SetHistoryHandler(thresholdBars int, fn HistoryHandler) {
	if thresholdBars < 0 {
		thresholdBars = 0
	}
	c.history.threshold = thresholdBars
	c.history.handler = fn
	c.history.pendingID = 0
	c.history.exhausted = false
}

// RequestHistory explicitly triggers a history pagination callback if idle and data is loaded.
func (c *Chart) RequestHistory() bool {
	if c.history.handler == nil || c.history.pendingID != 0 || c.history.exhausted || c.store.Len() == 0 {
		return false
	}
	c.history.nextID++
	reqID := c.history.nextID
	c.history.pendingID = reqID
	vis := c.vp.Projection(c.vp.Width()).Visible()
	c.history.handler(HistoryRequest{
		RequestID:     reqID,
		Series:        c.series,
		Before:        c.store.Timestamp(0),
		LoadedBars:    c.store.Len(),
		RemainingLeft: vis.From,
	})
	return true
}

func (c *Chart) maybeRequestHistory() {
	if c.history.handler == nil || c.history.threshold <= 0 || c.history.pendingID != 0 || c.history.exhausted || c.store.Len() == 0 {
		return
	}
	vis := c.vp.Projection(c.vp.Width()).Visible()
	if vis.From <= c.history.threshold {
		c.RequestHistory()
	}
}

// ApplyHistoryPage commits an older history page matching the active pending RequestID.
func (c *Chart) ApplyHistoryPage(requestID uint64, bars []Bar, hasMore bool) error {
	if requestID == 0 || requestID != c.history.pendingID {
		return ErrHistoryRequest
	}
	if len(bars) == 0 && hasMore {
		return ErrHistoryPage
	}
	if len(bars) > 0 {
		if err := c.PrependHistory(bars); err != nil {
			return ErrHistoryPage
		}
	}
	c.history.pendingID = 0
	c.history.exhausted = !hasMore
	return nil
}

// FailHistory clears an active failed history request so subsequent scrolling can retry.
func (c *Chart) FailHistory(requestID uint64) error {
	if requestID == 0 || requestID != c.history.pendingID {
		return ErrHistoryRequest
	}
	c.history.pendingID = 0
	return nil
}
