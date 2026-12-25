package render

import (
	"math"
	"time"

	"github.com/shenjing023/KLineChart-nsgo/internal/scene"
)

type axisTickKey struct {
	low, high, base  uint64
	mode             scene.ScaleMode
	limit, precision int
	suffix           string
}
type formattedTick struct {
	value float64
	label string
}
type axisTickEntry struct {
	key   axisTickKey
	ticks [5]formattedTick
	n     int
	valid bool
}
type dateLabelEntry struct {
	ts            int64
	loc           *time.Location
	format, label string
	valid         bool
}

// Per-pipeline, bounded immutable label caches. Exact floating-point bits
// distinguish signed zeros; timezone, format, precision, suffix and scale
// mode are all keys. A miss uses the canonical formatting functions.
type labelCache struct {
	axes     [24]axisTickEntry
	nextAxis int
	dates    [32]dateLabelEntry
	nextDate int
}

func (c *labelCache) axis(scale scene.PriceScale, limit, precision int, suffix string) []formattedTick {
	key := axisTickKey{low: math.Float64bits(scale.Low), high: math.Float64bits(scale.High), base: math.Float64bits(scale.Base), mode: scale.Mode, limit: limit, precision: precision, suffix: suffix}
	for i := range c.axes {
		e := &c.axes[i]
		if e.valid && e.key == key {
			return e.ticks[:e.n]
		}
	}
	e := &c.axes[c.nextAxis]
	c.nextAxis = (c.nextAxis + 1) % len(c.axes)
	*e = axisTickEntry{key: key, valid: true}
	vals, count := scene.PriceTicks(scale, limit, math.Pow10(-precision))
	last := ""
	for _, v := range vals[:count] {
		label := FormatAxisValue(scale, v, precision, suffix)
		if label == last {
			continue
		}
		last = label
		e.ticks[e.n] = formattedTick{value: v, label: label}
		e.n++
	}
	return e.ticks[:e.n]
}
func (c *labelCache) date(ts int64, loc *time.Location, format string) string {
	if loc == nil {
		loc = time.UTC
	}
	for i := range c.dates {
		e := &c.dates[i]
		if e.valid && e.ts == ts && e.loc == loc && e.format == format {
			return e.label
		}
	}
	e := &c.dates[c.nextDate]
	c.nextDate = (c.nextDate + 1) % len(c.dates)
	*e = dateLabelEntry{ts: ts, loc: loc, format: format, label: FormatDate(ts, loc, format), valid: true}
	return e.label
}
