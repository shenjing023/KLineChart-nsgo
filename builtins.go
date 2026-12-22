package klinechart

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// RegisteredIndicators returns available definition IDs in sorted order.
func (c *Chart) RegisteredIndicators() []string {
	out := make([]string, 0, len(c.registry))
	for id := range c.registry {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// DefaultAveragesVisible reports whether the built-in MA5/10/20 are shown.
// It is reactive and does not affect registered indicator instances.
func (c *Chart) DefaultAveragesVisible() bool {
	c.revision.Get()
	return !c.hideDefaultAverages
}

// SetDefaultAveragesVisible changes the price layer, labels and auto-scale.
// The defaults remain visible unless disabled by the host.
func (c *Chart) SetDefaultAveragesVisible(visible bool) {
	if c.hideDefaultAverages == !visible {
		return
	}
	c.hideDefaultAverages = !visible
	c.invalidate()
}

func (c *Chart) registerBuiltins() {
	for name, def := range map[string]IndicatorDefinition{
		"MACD":       macdDefinition(),
		"EMA":        emaDefinition(),
		"BOLL":       bollDefinition(),
		"RSI":        rsiDefinition(),
		"RSI-WILDER": wilderRSIDefinition(),
		"KDJ":        kdjDefinition(),
		"VOL-MA":     mustDef(NewVOLMA(5, 10)),
		"SAR":        mustDef(NewSAR(0.02, 0.20)),
		"OBV":        mustDef(NewOBV(0)),
		"CCI":        mustDef(NewCCI(14)),
		"WR":         mustDef(NewWR(6, 10)),
		"ATR":        mustDef(NewATR(14)),
		"DMI":        mustDef(NewDMI(14, 14)),
	} {
		if err := c.RegisterIndicator(name, def); err != nil {
			panic(err)
		}
	}
}

func linePlots(names ...string) []IndicatorPlot {
	colors := [8]core.Color{
		core.RGBA(0xf4bb67, 1),
		core.RGBA(0x73b7fa, 1),
		core.RGBA(0xc9a4f7, 1),
		core.RGBA(0x52c41a, 1),
		core.RGBA(0xff7875, 1),
		core.RGBA(0x36cfc9, 1),
		core.RGBA(0xffa940, 1),
		core.RGBA(0xf759ab, 1),
	}
	out := make([]IndicatorPlot, len(names))
	for i, name := range names {
		out[i] = IndicatorPlot{Name: name, Kind: PlotLine, Color: colors[i%len(colors)]}
	}
	return out
}

func formatIndicatorName(prefix string, periods ...int) string {
	var b strings.Builder
	b.WriteString(prefix)
	b.WriteString(" (")
	for i, p := range periods {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(p))
	}
	b.WriteByte(')')
	return b.String()
}

func validatePeriods(periods []int) ([]int, int, error) {
	if len(periods) == 0 || len(periods) > 8 {
		return nil, 0, ErrIndicator
	}
	out := make([]int, len(periods))
	maxP := 0
	for i, p := range periods {
		if p < 1 || p > 2000 {
			return nil, 0, ErrIndicator
		}
		for j := range i {
			if out[j] == p {
				return nil, 0, ErrIndicator
			}
		}
		out[i] = p
		if p > maxP {
			maxP = p
		}
	}
	return out, maxP, nil
}

type periodSlot struct {
	period int
	slot   int
}

func sortedPeriodSlots(periods []int) []periodSlot {
	slots := make([]periodSlot, len(periods))
	for i, p := range periods {
		slots[i] = periodSlot{period: p, slot: i}
	}
	slices.SortFunc(slots, func(a, b periodSlot) int { return a.period - b.period })
	return slots
}

func periodPlotNames(prefix string, periods []int) []string {
	names := make([]string, len(periods))
	for i, p := range periods {
		names[i] = prefix + strconv.Itoa(p)
	}
	return names
}

// NewMA constructs a stateless multi-period simple moving average indicator.
func NewMA(periods ...int) (IndicatorDefinition, error) {
	ps, maxP, err := validatePeriods(periods)
	if err != nil {
		return IndicatorDefinition{}, err
	}
	slots := sortedPeriodSlots(ps)
	return IndicatorDefinition{
		Name:     formatIndicatorName("MA", ps...),
		Lookback: maxP,
		Plots:    linePlots(periodPlotNames("MA", ps)...),
		Calculate: func(in IndicatorInput, v, _ []float64) {
			n := in.Len()
			limit := min(n, maxP)
			sum := 0.0
			j := 0
			for k := 1; k <= limit && j < len(slots); k++ {
				sum += in.Bar(n - k).Close
				if slots[j].period == k {
					v[slots[j].slot] = sum / float64(k)
					j++
				}
			}
		},
	}, nil
}

// NewVOLMA constructs a stateless multi-period volume moving average indicator.
func NewVOLMA(periods ...int) (IndicatorDefinition, error) {
	ps, maxP, err := validatePeriods(periods)
	if err != nil {
		return IndicatorDefinition{}, err
	}
	slots := sortedPeriodSlots(ps)
	return IndicatorDefinition{
		Name:     formatIndicatorName("VOL-MA", ps...),
		Lookback: maxP,
		Plots:    linePlots(periodPlotNames("VOLMA", ps)...),
		Calculate: func(in IndicatorInput, v, _ []float64) {
			n := in.Len()
			limit := min(n, maxP)
			sum := 0.0
			j := 0
			for k := 1; k <= limit && j < len(slots); k++ {
				sum += in.Bar(n - k).Volume
				if slots[j].period == k {
					v[slots[j].slot] = sum / float64(k)
					j++
				}
			}
		},
	}, nil
}

// NewEMA constructs a multi-period exponential moving average indicator.
func NewEMA(periods ...int) (IndicatorDefinition, error) {
	ps, maxP, err := validatePeriods(periods)
	if err != nil {
		return IndicatorDefinition{}, err
	}
	countIdx := len(ps)
	maxCount := float64(maxP)
	return IndicatorDefinition{
		Name:      formatIndicatorName("EMA", ps...),
		Lookback:  1,
		StateSize: len(ps) + 1,
		Plots:     linePlots(periodPlotNames("EMA", ps)...),
		Calculate: func(in IndicatorInput, v, s []float64) {
			price, n := in.Current().Close, in.PreviousState(countIdx)
			if math.IsNaN(n) {
				n = 0
			}
			for i, p := range ps {
				ema := in.PreviousState(i)
				if n == 0 {
					ema = price
				}
				ema += (price - ema) * 2 / float64(p+1)
				s[i] = ema
				if n+1 >= float64(p) {
					v[i] = ema
				}
			}
			s[countIdx] = min(maxCount, n+1)
		},
	}, nil
}

// NewBOLL constructs a parameterized Bollinger Bands indicator.
func NewBOLL(period int, multiplier float64) (IndicatorDefinition, error) {
	if period < 2 || period > 2000 || !chartcore.Finite(multiplier) || multiplier <= 0 || multiplier > 100 {
		return IndicatorDefinition{}, ErrIndicator
	}
	return IndicatorDefinition{
		Name:     fmt.Sprintf("BOLL (%d,%g)", period, multiplier),
		Lookback: period,
		Plots:    linePlots("MID", "UP", "DN"),
		Calculate: func(in IndicatorInput, v, _ []float64) {
			n := in.Len()
			if n < period {
				return
			}
			avg := 0.0
			for i := range n {
				avg += in.Bar(i).Close
			}
			avg /= float64(n)
			dev := 0.0
			for i := range n {
				x := in.Bar(i).Close - avg
				dev += x * x
			}
			band := multiplier * math.Sqrt(dev/float64(n))
			v[0], v[1], v[2] = avg, avg+band, avg-band
		},
	}, nil
}

// NewRSI constructs a stateless rolling-window RSI indicator.
func NewRSI(periods ...int) (IndicatorDefinition, error) {
	ps, maxP, err := validatePeriods(periods)
	if err != nil {
		return IndicatorDefinition{}, err
	}
	return IndicatorDefinition{
		Name:     formatIndicatorName("RSI", ps...),
		Lookback: maxP + 1,
		Plots:    linePlots(periodPlotNames("RSI", ps)...),
		Calculate: func(in IndicatorInput, v, _ []float64) {
			n := in.Len()
			for k, p := range ps {
				if n <= p {
					continue
				}
				gain, total := 0.0, 0.0
				prev := in.Bar(n - p - 1).Close
				for i := n - p; i < n; i++ {
					cur := in.Bar(i).Close
					m := cur - prev
					gain += max(0, m)
					total += math.Abs(m)
					prev = cur
				}
				v[k] = 50
				if total > 0 {
					v[k] = 100 * (gain / total)
				}
			}
		},
	}, nil
}

// NewRSIWilder constructs a Wilder-smoothed RSI indicator. It uses a simple
// average for its seed and a recursive average thereafter, matching upstream's
// zero-loss precedence (100 even on flat input after warm-up).
func NewRSIWilder(periods ...int) (IndicatorDefinition, error) {
	ps, maxP, err := validatePeriods(periods)
	if err != nil {
		return IndicatorDefinition{}, err
	}
	countIdx := 2 * len(ps)
	maxCount := float64(maxP)
	return IndicatorDefinition{
		Name:      formatIndicatorName("Wilder RSI", ps...),
		Lookback:  2,
		StateSize: countIdx + 1,
		Plots:     linePlots(periodPlotNames("RSI", ps)...),
		Calculate: func(in IndicatorInput, v, s []float64) {
			if in.Len() < 2 {
				for i := range s {
					s[i] = 0
				}
				return
			}
			count := in.PreviousState(countIdx) + 1
			s[countIdx] = min(count, maxCount)
			delta := in.Current().Close - in.Bar(0).Close
			gain, loss := max(0, delta), max(0, -delta)
			for i, period := range ps {
				n := float64(period)
				up, down := in.PreviousState(2*i), in.PreviousState(2*i+1)
				if count <= n {
					up, down = up+gain, down+loss
					if count == n {
						up, down = up/n, down/n
					}
				} else {
					up += (gain - up) / n
					down += (loss - down) / n
				}
				s[2*i], s[2*i+1] = up, down
				if count >= n {
					v[i] = 100
					if down > 0 {
						v[i] = 100 * (up / (up + down))
					}
				}
			}
		},
	}, nil
}

// NewKDJ constructs a parameterized KDJ stochastic indicator.
func NewKDJ(period, kSmooth, dSmooth int) (IndicatorDefinition, error) {
	if period < 1 || period > 2000 || kSmooth < 1 || kSmooth > 500 || dSmooth < 1 || dSmooth > 500 {
		return IndicatorDefinition{}, ErrIndicator
	}
	kf := float64(kSmooth)
	df := float64(dSmooth)
	return IndicatorDefinition{
		Name:      formatIndicatorName("KDJ", period, kSmooth, dSmooth),
		Lookback:  period,
		StateSize: 2,
		Plots:     linePlots("K", "D", "J"),
		Calculate: func(in IndicatorInput, v, s []float64) {
			if in.Len() < period {
				return
			}
			hi, lo := in.Bar(0).High, in.Bar(0).Low
			for i := 1; i < in.Len(); i++ {
				b := in.Bar(i)
				hi = max(hi, b.High)
				lo = min(lo, b.Low)
			}
			k, d := in.PreviousState(0), in.PreviousState(1)
			if math.IsNaN(k) {
				k, d = 50, 50
			}
			rsv := 50.0
			if hi != lo {
				rsv = 100 * ((in.Current().Close - lo) / (hi - lo))
			}
			k += (rsv - k) / kf
			d += (k - d) / df
			s[0], s[1] = k, d
			v[0], v[1], v[2] = k, d, 3*k-2*d
		},
	}, nil
}

func mustDef(def IndicatorDefinition, err error) IndicatorDefinition {
	if err != nil {
		panic(err)
	}
	return def
}

func emaDefinition() IndicatorDefinition       { return mustDef(NewEMA(6, 12, 20)) }
func bollDefinition() IndicatorDefinition      { return mustDef(NewBOLL(20, 2)) }
func rsiDefinition() IndicatorDefinition       { return mustDef(NewRSI(6, 12, 24)) }
func wilderRSIDefinition() IndicatorDefinition { return mustDef(NewRSIWilder(6, 12, 24)) }
func kdjDefinition() IndicatorDefinition       { return mustDef(NewKDJ(9, 3, 3)) }
