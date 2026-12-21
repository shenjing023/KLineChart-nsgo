package klinechart

import (
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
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
	} {
		if err := c.RegisterIndicator(name, def); err != nil {
			panic(err)
		}
	}
}

func linePlots(names ...string) []IndicatorPlot {
	colors := [3]core.Color{core.RGBA(0xf4bb67, 1), core.RGBA(0x73b7fa, 1), core.RGBA(0xc9a4f7, 1)}
	out := make([]IndicatorPlot, len(names))
	for i, name := range names {
		out[i] = IndicatorPlot{Name: name, Kind: PlotLine, Color: colors[i%len(colors)]}
	}
	return out
}

func emaDefinition() IndicatorDefinition {
	periods := [3]int{6, 12, 20}
	return IndicatorDefinition{Name: "EMA (6,12,20)", Lookback: 1, StateSize: 4, Plots: linePlots("EMA6", "EMA12", "EMA20"),
		Calculate: func(in IndicatorInput, v, s []float64) {
			price, n := in.Current().Close, in.PreviousState(3)
			if math.IsNaN(n) {
				n = 0
			}
			for i, p := range periods {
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
			s[3] = min(20, n+1)
		},
	}
}

func bollDefinition() IndicatorDefinition {
	return IndicatorDefinition{Name: "BOLL (20,2)", Lookback: 20, Plots: linePlots("MID", "UP", "DN"),
		Calculate: func(in IndicatorInput, v, _ []float64) {
			n := in.Len()
			if n < 20 {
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
			band := 2 * math.Sqrt(dev/float64(n))
			v[0], v[1], v[2] = avg, avg+band, avg-band
		},
	}
}

func rsiDefinition() IndicatorDefinition {
	periods := [3]int{6, 12, 24}
	return IndicatorDefinition{Name: "RSI (6,12,24)", Lookback: 25, Plots: linePlots("RSI6", "RSI12", "RSI24"),
		Calculate: func(in IndicatorInput, v, _ []float64) {
			n := in.Len()
			for k, p := range periods {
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
	}
}

// The legacy RSI uses a rolling window. Wilder uses a simple average
// for its seed and a recursive average thereafter, matching upstream's
// zero-loss precedence (100 even on flat input after warm-up).
func wilderRSIDefinition() IndicatorDefinition {
	periods := [3]int{6, 12, 24}
	return IndicatorDefinition{Name: "Wilder RSI (6,12,24)", Lookback: 2, StateSize: 7, Plots: linePlots("RSI6", "RSI12", "RSI24"),
		Calculate: func(in IndicatorInput, v, s []float64) {
			if in.Len() < 2 {
				for i := range s {
					s[i] = 0
				}
				return
			}
			count := in.PreviousState(6) + 1
			s[6] = min(count, 24)
			delta := in.Current().Close - in.Bar(0).Close
			gain, loss := max(0, delta), max(0, -delta)
			for i, period := range periods {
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
	}
}

func kdjDefinition() IndicatorDefinition {
	return IndicatorDefinition{Name: "KDJ (9,3,3)", Lookback: 9, StateSize: 2, Plots: linePlots("K", "D", "J"),
		Calculate: func(in IndicatorInput, v, s []float64) {
			if in.Len() < 9 {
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
			k += (rsv - k) / 3
			d += (k - d) / 3
			s[0], s[1] = k, d
			v[0], v[1], v[2] = k, d, 3*k-2*d
		},
	}
}
