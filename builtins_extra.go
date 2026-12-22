package klinechart

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/shenjing023/KLineChart-nsgo/internal/chartcore"
)

// NewSAR constructs a Parabolic SAR indicator rendered as dots.
func NewSAR(step, maxStep float64) (IndicatorDefinition, error) {
	if !chartcore.Finite(step) || !chartcore.Finite(maxStep) || step <= 0 || step > maxStep || maxStep > 1 {
		return IndicatorDefinition{}, ErrIndicator
	}
	return IndicatorDefinition{
		Name:      fmt.Sprintf("SAR (%g,%g)", step, maxStep),
		Lookback:  3,
		StateSize: 4,
		Plots: []IndicatorPlot{
			{Name: "SAR", Kind: PlotDot, Color: core.RGBA(0xf4bb67, 1)},
		},
		Calculate: func(in IndicatorInput, v, s []float64) {
			n := in.Len()
			if n < 2 {
				return
			}
			prevDir := in.PreviousState(3)
			if math.IsNaN(prevDir) {
				b0, b1 := in.Bar(0), in.Bar(1)
				var sar, ep, dir float64
				if b1.Close >= b0.Close {
					dir = 1
					sar = min(b0.Low, b1.Low)
					ep = max(b0.High, b1.High)
				} else {
					dir = -1
					sar = max(b0.High, b1.High)
					ep = min(b0.Low, b1.Low)
				}
				s[0], s[1], s[2], s[3] = sar, ep, step, dir
				v[0] = sar
				return
			}

			sar, ep, af, dir := in.PreviousState(0), in.PreviousState(1), in.PreviousState(2), prevDir
			cur := in.Current()
			prev1 := in.Bar(n - 2)
			prev2 := prev1
			if n >= 3 {
				prev2 = in.Bar(n - 3)
			}
			nextSar := sar + af*(ep-sar)
			if dir > 0 {
				nextSar = min(nextSar, min(prev1.Low, prev2.Low))
				if cur.Low < nextSar {
					dir = -1
					nextSar = max(ep, max(prev1.High, prev2.High))
					ep = cur.Low
					af = step
				} else if cur.High > ep {
					ep = cur.High
					af = min(maxStep, af+step)
				}
			} else {
				nextSar = max(nextSar, max(prev1.High, prev2.High))
				if cur.High > nextSar {
					dir = 1
					nextSar = min(ep, min(prev1.Low, prev2.Low))
					ep = cur.High
					af = step
				} else if cur.Low < ep {
					ep = cur.Low
					af = min(maxStep, af+step)
				}
			}
			s[0], s[1], s[2], s[3] = nextSar, ep, af, dir
			v[0] = nextSar
		},
	}, nil
}

// NewOBV constructs an On-Balance Volume indicator. When emaPeriod > 0, a
// constant-memory EMA smoothing line ("EMAOBV") is also emitted.
func NewOBV(emaPeriod int) (IndicatorDefinition, error) {
	if emaPeriod < 0 || emaPeriod > 500 {
		return IndicatorDefinition{}, ErrIndicator
	}
	name := "OBV"
	plots := linePlots("OBV")
	if emaPeriod > 0 {
		name = formatIndicatorName("OBV", emaPeriod)
		plots = linePlots("OBV", "EMAOBV")
	}
	alpha := 2.0 / float64(emaPeriod+1)
	emaWarm := float64(emaPeriod)
	return IndicatorDefinition{
		Name:      name,
		Lookback:  2,
		StateSize: 3,
		Plots:     plots,
		Calculate: func(in IndicatorInput, v, s []float64) {
			if in.Len() < 2 {
				s[0], s[1], s[2] = 0, 0, 1
				v[0] = 0
				if emaPeriod == 1 {
					v[1] = 0
				}
				return
			}
			obv := in.PreviousState(0)
			ema := in.PreviousState(1)
			count := in.PreviousState(2) + 1
			prev, cur := in.Bar(0), in.Current()
			if cur.Close > prev.Close {
				obv += cur.Volume
			} else if cur.Close < prev.Close {
				obv -= cur.Volume
			}
			v[0] = obv
			if emaPeriod > 0 {
				ema += (obv - ema) * alpha
				if count >= emaWarm {
					v[1] = ema
				}
				s[2] = min(emaWarm, count)
			} else {
				s[2] = 1
			}
			s[0], s[1] = obv, ema
		},
	}, nil
}

// NewCCI constructs a stateless Commodity Channel Index indicator.
func NewCCI(period int) (IndicatorDefinition, error) {
	if period < 2 || period > 2000 {
		return IndicatorDefinition{}, ErrIndicator
	}
	pf := float64(period)
	return IndicatorDefinition{
		Name:     formatIndicatorName("CCI", period),
		Lookback: period,
		Plots:    linePlots("CCI"),
		Calculate: func(in IndicatorInput, v, _ []float64) {
			n := in.Len()
			if n < period {
				return
			}
			sum := 0.0
			for i := range n {
				b := in.Bar(i)
				sum += (b.High + b.Low + b.Close) / 3
			}
			avg := sum / pf
			md := 0.0
			for i := range n {
				b := in.Bar(i)
				tp := (b.High + b.Low + b.Close) / 3
				md += math.Abs(tp - avg)
			}
			md /= pf
			if md == 0 {
				v[0] = 0
				return
			}
			cur := in.Current()
			curTP := (cur.High + cur.Low + cur.Close) / 3
			v[0] = (curTP - avg) / (0.015 * md)
		},
	}, nil
}

// NewWR constructs a stateless multi-period Williams %R indicator in [-100, 0].
func NewWR(periods ...int) (IndicatorDefinition, error) {
	ps, maxP, err := validatePeriods(periods)
	if err != nil {
		return IndicatorDefinition{}, err
	}
	slots := sortedPeriodSlots(ps)
	return IndicatorDefinition{
		Name:     formatIndicatorName("WR", ps...),
		Lookback: maxP,
		Plots:    linePlots(periodPlotNames("WR", ps)...),
		Calculate: func(in IndicatorInput, v, _ []float64) {
			n := in.Len()
			limit := min(n, maxP)
			curClose := in.Current().Close
			hi := -math.MaxFloat64
			lo := math.MaxFloat64
			j := 0
			for k := 1; k <= limit && j < len(slots); k++ {
				b := in.Bar(n - k)
				hi = max(hi, b.High)
				lo = min(lo, b.Low)
				if slots[j].period == k {
					if hi == lo {
						v[slots[j].slot] = -50
					} else {
						v[slots[j].slot] = -100 * ((hi - curClose) / (hi - lo))
					}
					j++
				}
			}
		},
	}, nil
}

// NewATR constructs a Wilder-smoothed Average True Range indicator.
func NewATR(period int) (IndicatorDefinition, error) {
	if period < 1 || period > 2000 {
		return IndicatorDefinition{}, ErrIndicator
	}
	pf := float64(period)
	return IndicatorDefinition{
		Name:      formatIndicatorName("ATR", period),
		Lookback:  2,
		StateSize: 2,
		Plots:     linePlots("ATR"),
		Calculate: func(in IndicatorInput, v, s []float64) {
			cur := in.Current()
			if in.Len() < 2 {
				tr := cur.High - cur.Low
				s[0], s[1] = tr, 1
				if period == 1 {
					v[0] = tr
				}
				return
			}
			prevClose := in.Bar(0).Close
			tr := max(cur.High-cur.Low, max(math.Abs(cur.High-prevClose), math.Abs(cur.Low-prevClose)))
			prevVal := in.PreviousState(0)
			count := in.PreviousState(1) + 1
			if count <= pf {
				val := prevVal + tr
				if count == pf {
					val /= pf
					v[0] = val
				}
				s[0], s[1] = val, count
				return
			}
			val := prevVal + (tr-prevVal)/pf
			s[0], s[1] = val, min(pf+1, count)
			v[0] = val
		},
	}, nil
}

// NewDMI constructs a Wilder Directional Movement Index (PDI, MDI, ADX).
func NewDMI(period, adxPeriod int) (IndicatorDefinition, error) {
	if period < 1 || period > 500 || adxPeriod < 1 || adxPeriod > 500 {
		return IndicatorDefinition{}, ErrIndicator
	}
	pf := float64(period)
	af := float64(adxPeriod)
	maxCount := pf + af
	return IndicatorDefinition{
		Name:      formatIndicatorName("DMI", period, adxPeriod),
		Lookback:  2,
		StateSize: 5,
		Plots:     linePlots("PDI", "MDI", "ADX"),
		Calculate: func(in IndicatorInput, v, s []float64) {
			if in.Len() < 2 {
				s[0], s[1], s[2], s[3], s[4] = 0, 0, 0, 0, 0
				return
			}
			prev, cur := in.Bar(0), in.Current()
			upMove := cur.High - prev.High
			downMove := prev.Low - cur.Low
			pdm, mdm := 0.0, 0.0
			if upMove > downMove && upMove > 0 {
				pdm = upMove
			}
			if downMove > upMove && downMove > 0 {
				mdm = downMove
			}
			tr := max(cur.High-cur.Low, max(math.Abs(cur.High-prev.Close), math.Abs(cur.Low-prev.Close)))

			trS := in.PreviousState(0)
			pdmS := in.PreviousState(1)
			mdmS := in.PreviousState(2)
			adxS := in.PreviousState(3)
			count := in.PreviousState(4) + 1

			if count <= pf {
				trS += tr
				pdmS += pdm
				mdmS += mdm
				if count == pf {
					trS /= pf
					pdmS /= pf
					mdmS /= pf
				}
			} else {
				trS += (tr - trS) / pf
				pdmS += (pdm - pdmS) / pf
				mdmS += (mdm - mdmS) / pf
			}

			if count >= pf {
				pdi, mdi := 0.0, 0.0
				if trS > 0 {
					pdi = 100 * (pdmS / trS)
					mdi = 100 * (mdmS / trS)
				}
				v[0], v[1] = pdi, mdi
				dx := 0.0
				if pdi+mdi > 0 {
					dx = 100 * math.Abs(pdi-mdi) / (pdi + mdi)
				}
				dxCount := count - pf + 1
				if dxCount <= af {
					adxS += dx
					if dxCount == af {
						adxS /= af
						v[2] = adxS
					}
				} else {
					adxS += (dx - adxS) / af
					v[2] = adxS
				}
			}
			s[0], s[1], s[2], s[3], s[4] = trS, pdmS, mdmS, adxS, min(maxCount, count)
		},
	}, nil
}
