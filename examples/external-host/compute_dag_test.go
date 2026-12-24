package main

import (
	"errors"
	"math"
	"testing"
	"time"

	klinechart "github.com/shenjing023/KLineChart-nsgo"
)

type spreadKernel struct{}

func (spreadKernel) ComputeRange(_ *time.Location, _ klinechart.ComputeBarView, inputs []klinechart.ComputeSeriesView, out klinechart.ComputeOutputWriter, from, to int, _ bool) {
	a, b := inputs[0], inputs[1]
	for i := from; i < to; i++ {
		out.Set(i, 0, a.At(i)-b.At(i))
	}
}

func (spreadKernel) UpdateTail(_ *time.Location, _ klinechart.ComputeBarView, inputs []klinechart.ComputeSeriesView, out klinechart.ComputeOutputWriter, _ bool) {
	n := inputs[0].Len()
	if n == 0 {
		return
	}
	out.Set(n-1, 0, inputs[0].At(n-1)-inputs[1].At(n-1))
}

func TestExternalHostComputeDAGCompositeAndCustomNode(t *testing.T) {
	eng := klinechart.NewComputeEngine(time.UTC)

	// 1. Register MA2(MA2(Close)) composite chain and verify prepend counterexample.
	ma1, err := klinechart.NewMA(2)
	if err != nil {
		t.Fatal(err)
	}
	ma1 = ma1.WithID("ma1")
	ma2, err := klinechart.NewMA(2)
	if err != nil {
		t.Fatal(err)
	}
	ma2 = ma2.WithID("ma2").WithInput(ma1.Output(0))
	if err := eng.AddNode(ma1); err != nil {
		t.Fatal(err)
	}
	if err := eng.AddNode(ma2); err != nil {
		t.Fatal(err)
	}
	// Verify fixed-input specs reject WithInput via AddNode.
	kdj, err := klinechart.NewKDJ(9, 3, 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.AddNode(kdj.WithID("kdj_bad").WithInput(ma1.Output(0))); !errors.Is(err, klinechart.ErrIndicator) {
		t.Fatalf("fixed-input KDJ WithInput err = %v, want ErrIndicator", err)
	}
	if err := eng.ReplaceBars([]klinechart.Bar{
		{Timestamp: 2000, Open: 2, High: 2, Low: 2, Close: 2, Volume: 1},
		{Timestamp: 3000, Open: 3, High: 3, Low: 3, Close: 3, Volume: 1},
	}); err != nil {
		t.Fatal(err)
	}
	if err := eng.PrependBars([]klinechart.Bar{
		{Timestamp: 1000, Open: 1, High: 1, Low: 1, Close: 1, Volume: 1},
	}); err != nil {
		t.Fatal(err)
	}
	if v, ok := eng.ValueByTime("ma2", 3000, 0); !ok || math.Abs(v-2.0) > 1e-12 {
		t.Fatalf("MA2(MA2) at ts=3000 = (%v,%v), want (2.0,true)", v, ok)
	}

	// 2. Register EMA(RSI(14), 9) + custom host ComputeKernel reading two upstream nodes.
	rsi, err := klinechart.NewRSIWilder(14)
	if err != nil {
		t.Fatal(err)
	}
	rsi = rsi.WithID("rsi14")
	emaRSI, err := klinechart.NewEMA(9)
	if err != nil {
		t.Fatal(err)
	}
	emaRSI = emaRSI.WithID("ema_rsi").WithInput(rsi.Output(0))
	spread := klinechart.ComputeNodeSpec{
		ID:       "rsi_spread",
		Label:    "RSI Spread",
		Lookback: 1,
		Inputs: []klinechart.ComputeInput{
			klinechart.NodeOutput("rsi14", 0),
			klinechart.NodeOutput("ema_rsi", 0),
		},
		Outputs: []klinechart.ComputePlotSpec{
			{Name: "SPREAD", Kind: klinechart.PlotHistogram},
		},
		IncrementalPrepend: true,
		Factory:            func() klinechart.ComputeKernel { return spreadKernel{} },
	}
	for _, spec := range []klinechart.ComputeNodeSpec{rsi, emaRSI, spread} {
		if err := eng.AddNode(spec); err != nil {
			t.Fatalf("AddNode(%s): %v", spec.ID, err)
		}
	}

	bars := make([]klinechart.Bar, 60)
	for i := range bars {
		p := 100.0 + float64(i%7)*1.5 + float64(i)*0.1
		bars[i] = klinechart.Bar{
			Timestamp: 1_700_000_000_000 + int64(i)*60_000,
			Open:      p, High: p + 1, Low: p - 1, Close: p + 0.3, Volume: 500,
		}
	}
	if err := eng.ReplaceBars(bars); err != nil {
		t.Fatal(err)
	}
	rVal, rOK := eng.Value("rsi14", 59, 0)
	eVal, eOK := eng.Value("ema_rsi", 59, 0)
	sVal, sOK := eng.Value("rsi_spread", 59, 0)
	if !rOK || !eOK || !sOK || math.Abs(sVal-(rVal-eVal)) > 1e-12 {
		t.Fatalf("custom spread mismatch: rsi=(%v,%v) ema=(%v,%v) spread=(%v,%v)", rVal, rOK, eVal, eOK, sVal, sOK)
	}
}
