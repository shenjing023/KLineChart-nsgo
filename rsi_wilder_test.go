package klinechart

import (
	"math"
	"testing"
)

func rsiBars(closes []float64) []Bar {
	bars := historyBars(len(closes))
	for i, close := range closes {
		bars[i].Open, bars[i].Close, bars[i].Low, bars[i].High = close, close, close, close
	}
	return bars
}

func TestWilderRSIKeepsLegacyAndMatchesGolden(t *testing.T) {
	bars := rsiBars([]float64{100, 101, 100, 101, 100, 101, 100, 110, 105})
	app, c := withChart(t, bars[:8])
	app.Post(func() {
		for _, id := range []string{"RSI", "RSI-WILDER"} {
			if err := c.AddIndicator(id, id, PricePane); err != nil {
				t.Error(err)
			}
		}
		if _, ok := c.IndicatorValue("RSI-WILDER", bars[5].Timestamp, 0); ok {
			t.Error("should warm up for six price changes")
		}
		if got, ok := c.IndicatorValue("RSI-WILDER", bars[6].Timestamp, 0); !ok || got != 50 {
			t.Errorf("RSI seed = %v %v", got, ok)
		}
		if err := c.UpdateBar(bars[8]); err != nil {
			t.Error(err)
		}
		expect := func(id string, want float64) {
			t.Helper()
			if got, ok := c.IndicatorValue(id, bars[8].Timestamp, 0); !ok || math.Abs(got-want) > 1e-10 {
				t.Errorf("%s = %v want %v", id, got, want)
			}
		}
		expect("RSI", 100*12.0/19)
		expect("RSI-WILDER", 100*125.0/210)
		if err := c.SetData(rsiBars(make([]float64, 9))); err != nil {
			t.Error(err)
		}
		expect("RSI", 50)
		expect("RSI-WILDER", 100)
	})
}

func TestWilderRSIIncrementalValuesMatchCleanLoadForAllPeriods(t *testing.T) {
	input := make([]float64, 120)
	for i := range input {
		input[i] = 125 + 6*math.Sin(float64(i)/3) + float64(i)/16
	}
	bars := rsiBars(input)
	app, c := withChart(t, bars[15:100])
	app.Post(func() {
		if err := c.AddIndicator("wilder", "RSI-WILDER", PricePane); err != nil {
			t.Error(err)
		}
		if err := c.PrependHistory(bars[:15]); err != nil {
			t.Error(err)
		}
		for _, b := range bars[100:] {
			if err := c.UpdateBar(b); err != nil {
				t.Error(err)
			}
		}
		last := &bars[len(bars)-1]
		last.Close, last.High = last.Close+2, last.Close+2
		if err := c.UpdateBar(*last); err != nil {
			t.Error(err)
		}
		type sample struct {
			value float64
			valid bool
		}
		var values [120][3]sample
		for i, b := range bars {
			for j := range 3 {
				values[i][j].value, values[i][j].valid = c.IndicatorValue("wilder", b.Timestamp, j)
			}
		}
		if err := c.SetData(bars); err != nil {
			t.Error(err)
		}
		for i, b := range bars {
			for j, period := range []int{6, 12, 24} {
				got, ok := c.IndicatorValue("wilder", b.Timestamp, j)
				if (sample{got, ok}) != values[i][j] || ok != (i >= period) || (ok && (got < 0 || got > 100)) {
					t.Errorf("difference at %d/%d: incremental %v, clean %v / %v", i, period, values[i][j], got, ok)
				}
			}
		}
	})
}
