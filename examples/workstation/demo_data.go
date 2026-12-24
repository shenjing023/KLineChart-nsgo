package main

import (
	"math"
	"time"

	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

type symbolSpec struct {
	Code  string
	Name  string
	Base  float64
	Phase float64
}

var workstationSymbols = []symbolSpec{
	{Code: "600519.SH", Name: "贵州茅台", Base: 1520.0, Phase: 0.0},
	{Code: "000858.SZ", Name: "五粮液", Base: 142.0, Phase: 1.7},
	{Code: "300750.SZ", Name: "宁德时代", Base: 218.0, Phase: 3.1},
}

type intervalSpec struct {
	Code  string
	Label string
	Step  time.Duration
}

var workstationIntervals = []intervalSpec{
	{Code: "1d", Label: "日线", Step: 0},
	{Code: "60m", Label: "60分", Step: time.Hour},
	{Code: "15m", Label: "15分", Step: 15 * time.Minute},
}

func shanghaiTZ() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}

func generateWorkstationBars(sym symbolSpec, iv intervalSpec, count int, loc *time.Location) []klinechart.Bar {
	out := make([]klinechart.Bar, count)
	ts := time.Date(2025, time.March, 3, 9, 30, 0, 0, loc)
	lastClose := sym.Base
	volScale := sym.Base * 0.008
	for i := range out {
		if i > 0 {
			if iv.Step == 0 {
				for {
					ts = ts.AddDate(0, 0, 1)
					if ts.Weekday() != time.Saturday && ts.Weekday() != time.Sunday {
						break
					}
				}
			} else {
				ts = ts.Add(iv.Step)
			}
		}
		f := float64(i) + sym.Phase
		open := lastClose + math.Sin(f*1.17)*volScale*0.45
		drift := math.Sin(f*0.18)*volScale*1.1 + math.Cos(f*0.63)*volScale*0.65 + volScale*0.03
		closeVal := max(sym.Base*0.4, open+drift)
		wickHi := volScale * (0.35 + 0.45*math.Abs(math.Sin(f*1.9)))
		wickLo := volScale * (0.35 + 0.45*math.Abs(math.Cos(f*1.3)))
		out[i] = klinechart.Bar{
			Timestamp: ts.UnixMilli(),
			Open:      open,
			High:      max(open, closeVal) + wickHi,
			Low:       min(open, closeVal) - wickLo,
			Close:     closeVal,
			Volume:    120_000 + 65_000*math.Abs(math.Sin(f*0.73)) + 25_000*math.Abs(closeVal-open)/max(0.01, volScale),
		}
		lastClose = closeVal
	}
	return out
}

// generateCompareIndex produces a correlated benchmark series (HS300) aligned to primary timestamps.
func generateCompareIndex(primary []klinechart.Bar) []klinechart.Bar {
	out := make([]klinechart.Bar, len(primary))
	val := 3820.0
	for i, b := range primary {
		f := float64(i)
		delta := math.Sin(f*0.14)*18.0 + math.Cos(f*0.41)*9.5 + 0.8
		open := val
		closeVal := max(2500.0, open+delta)
		out[i] = klinechart.Bar{
			Timestamp: b.Timestamp,
			Open:      open,
			High:      max(open, closeVal) + 12,
			Low:       min(open, closeVal) - 12,
			Close:     closeVal,
			Volume:    b.Volume * 1.4,
		}
		val = closeVal
	}
	return out
}
