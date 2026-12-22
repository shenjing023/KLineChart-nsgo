package klinechart

import (
	"errors"
	"math"
	"testing"
)

func TestV04ExtraIndicatorsValidation(t *testing.T) {
	if _, err := NewSAR(0, 0.2); !errors.Is(err, ErrIndicator) {
		t.Errorf("NewSAR(0, 0.2) err = %v", err)
	}
	if _, err := NewSAR(0.3, 0.2); !errors.Is(err, ErrIndicator) {
		t.Errorf("NewSAR(step>maxStep) err = %v", err)
	}
	if _, err := NewSAR(0.02, 1.1); !errors.Is(err, ErrIndicator) {
		t.Errorf("NewSAR(maxStep>1) err = %v", err)
	}
	if _, err := NewSAR(math.NaN(), 0.2); !errors.Is(err, ErrIndicator) {
		t.Errorf("NewSAR(NaN) err = %v", err)
	}
	if _, err := NewOBV(-1); !errors.Is(err, ErrIndicator) {
		t.Errorf("NewOBV(-1) err = %v", err)
	}
	if _, err := NewOBV(501); !errors.Is(err, ErrIndicator) {
		t.Errorf("NewOBV(501) err = %v", err)
	}
	if _, err := NewCCI(1); !errors.Is(err, ErrIndicator) {
		t.Errorf("NewCCI(1) err = %v", err)
	}
	if _, err := NewWR(); !errors.Is(err, ErrIndicator) {
		t.Errorf("NewWR() err = %v", err)
	}
	if _, err := NewWR(6, 6); !errors.Is(err, ErrIndicator) {
		t.Errorf("NewWR(duplicate) err = %v", err)
	}
	if _, err := NewATR(0); !errors.Is(err, ErrIndicator) {
		t.Errorf("NewATR(0) err = %v", err)
	}
	if _, err := NewDMI(0, 14); !errors.Is(err, ErrIndicator) {
		t.Errorf("NewDMI(0,14) err = %v", err)
	}
	if _, err := NewDMI(14, 0); !errors.Is(err, ErrIndicator) {
		t.Errorf("NewDMI(14,0) err = %v", err)
	}
}

func TestV04ExtraIndicatorsGoldenValues(t *testing.T) {
	// Carefully constructed 6-bar sequence for exact hand-calculated verification.
	bars := []Bar{
		{Timestamp: 1000, Open: 10, High: 12, Low: 9, Close: 11, Volume: 100},
		{Timestamp: 2000, Open: 11, High: 15, Low: 10, Close: 14, Volume: 200},
		{Timestamp: 3000, Open: 14, High: 16, Low: 13, Close: 15, Volume: 150},
		{Timestamp: 4000, Open: 15, High: 15.5, Low: 10, Close: 11, Volume: 300}, // drops below SAR -> reversal
		{Timestamp: 5000, Open: 11, High: 12, Low: 8, Close: 9, Volume: 250},
		{Timestamp: 6000, Open: 9, High: 10, Low: 8.5, Close: 9, Volume: 180}, // flat close
	}
	app, c := withChart(t, bars)

	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "sub", Label: "Sub"}); err != nil {
			t.Fatal(err)
		}
		if err := c.RegisterIndicator("SAR_G", mustDef(NewSAR(0.02, 0.2))); err != nil {
			t.Fatal(err)
		}
		if err := c.RegisterIndicator("OBV_E3", mustDef(NewOBV(3))); err != nil {
			t.Fatal(err)
		}
		if err := c.RegisterIndicator("CCI_3", mustDef(NewCCI(3))); err != nil {
			t.Fatal(err)
		}
		if err := c.RegisterIndicator("WR_3", mustDef(NewWR(3))); err != nil {
			t.Fatal(err)
		}
		if err := c.RegisterIndicator("ATR_3", mustDef(NewATR(3))); err != nil {
			t.Fatal(err)
		}
		if err := c.RegisterIndicator("DMI_2_2", mustDef(NewDMI(2, 2))); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"SAR_G", "OBV_E3", "CCI_3", "WR_3", "ATR_3", "DMI_2_2"} {
			if err := c.AddIndicator(id, id, "sub"); err != nil {
				t.Fatal(err)
			}
		}

		// 1. SAR:
		// bar0: NaN
		if _, ok := c.IndicatorValue("SAR_G", 1000, 0); ok {
			t.Error("SAR bar0 should be NaN")
		}
		// bar1: Close1(14)>=Close0(11) -> long, SAR=min(9,10)=9, EP=max(12,15)=15, AF=0.02
		if v, ok := c.IndicatorValue("SAR_G", 2000, 0); !ok || math.Abs(v-9.0) > 1e-9 {
			t.Errorf("SAR bar1 = %g (ok=%v), want 9.0", v, ok)
		}
		// bar2: nextSar = 9 + 0.02*(15-9) = 9.12; clamp <= min(L1=10, L0=9)=9.0 -> 9.0; H2=16 > EP=15 -> EP=16, AF=0.04
		if v, ok := c.IndicatorValue("SAR_G", 3000, 0); !ok || math.Abs(v-9.0) > 1e-9 {
			t.Errorf("SAR bar2 = %g (ok=%v), want 9.0", v, ok)
		}
		// bar3: nextSar = 9 + 0.04*(16-9) = 9.28; clamp <= min(L2=13, L1=10)=10 -> 9.28; L3=10 >= 9.28 -> stays long!
		if v, ok := c.IndicatorValue("SAR_G", 4000, 0); !ok || math.Abs(v-9.28) > 1e-9 {
			t.Errorf("SAR bar3 = %g (ok=%v), want 9.28", v, ok)
		}
		// bar4: nextSar = 9.28 + 0.04*(16-9.28) = 9.5488; clamp <= min(L3=10, L2=13)=10 -> 9.5488; L4=8 < 9.5488 -> reverses to short!
		// Reversed SAR = max(EP=16, H3=15.5, H2=16) = 16.0
		if v, ok := c.IndicatorValue("SAR_G", 5000, 0); !ok || math.Abs(v-16.0) > 1e-9 {
			t.Errorf("SAR bar4 (reversal) = %g (ok=%v), want 16.0", v, ok)
		}

		// 2. OBV & EMAOBV(3):
		// bar0: 0; bar1: +200=200; bar2: +150=350; bar3: -300=50; bar4: -250=-200; bar5: flat=-200
		wantOBV := []float64{0, 200, 350, 50, -200, -200}
		for i, want := range wantOBV {
			if v, ok := c.IndicatorValue("OBV_E3", bars[i].Timestamp, 0); !ok || math.Abs(v-want) > 1e-9 {
				t.Errorf("OBV bar%d = %g (ok=%v), want %g", i, v, ok, want)
			}
		}
		if _, ok := c.IndicatorValue("OBV_E3", 2000, 1); ok {
			t.Error("EMAOBV(3) should warm up at bar2, not bar1")
		}
		// EMA(3) alpha=0.5: bar0=0, bar1=0+(200-0)*0.5=100, bar2=100+(350-100)*0.5=225
		if v, ok := c.IndicatorValue("OBV_E3", 3000, 1); !ok || math.Abs(v-225) > 1e-9 {
			t.Errorf("EMAOBV(3) bar2 = %g (ok=%v), want 225", v, ok)
		}

		// 3. CCI(3) at bar2: TP0=(12+9+11)/3=32/3, TP1=(15+10+14)/3=39/3=13, TP2=(16+13+15)/3=44/3
		// avg = (32+39+44)/9 = 115/9; MD = (|32/3-115/9|+|39/3-115/9|+|44/3-115/9|)/3 = (19+2+17)/27 = 38/27
		// CCI = (44/3 - 115/9) / (0.015 * 38/27) = (17/9) / (0.015 * 38/27) = 17*3 / (0.015*38) = 51 / 0.57
		wantCCI2 := 51.0 / 0.57
		if v, ok := c.IndicatorValue("CCI_3", 3000, 0); !ok || math.Abs(v-wantCCI2) > 1e-6 {
			t.Errorf("CCI(3) bar2 = %g (ok=%v), want %g", v, ok, wantCCI2)
		}

		// 4. WR(3) at bar2: High3=max(12,15,16)=16, Low3=min(9,10,13)=9, Close=15 -> -100*(16-15)/(16-9) = -100/7
		wantWR2 := -100.0 / 7.0
		if v, ok := c.IndicatorValue("WR_3", 3000, 0); !ok || math.Abs(v-wantWR2) > 1e-9 {
			t.Errorf("WR(3) bar2 = %g (ok=%v), want %g", v, ok, wantWR2)
		}

		// 5. ATR(3): TR0=12-9=3, TR1=max(15-10, |15-11|, |10-11|)=5, TR2=max(16-13, |16-14|, |13-14|)=3
		// seed ATR2 = (3+5+3)/3 = 11/3; TR3=max(15.5-10, |15.5-15|, |10-15|)=5.5
		// ATR3 = 11/3 + (5.5 - 11/3)/3 = 11/3 + 5.5/9 = 38.5/9
		if v, ok := c.IndicatorValue("ATR_3", 3000, 0); !ok || math.Abs(v-11.0/3.0) > 1e-9 {
			t.Errorf("ATR(3) bar2 = %g (ok=%v), want %g", v, ok, 11.0/3.0)
		}
		if v, ok := c.IndicatorValue("ATR_3", 4000, 0); !ok || math.Abs(v-38.5/9.0) > 1e-9 {
			t.Errorf("ATR(3) bar3 = %g (ok=%v), want %g", v, ok, 38.5/9.0)
		}

		// 6. DMI(2,2): PDI/MDI start at bar2 (count=2), ADX starts at bar3 (count=3 = 2+2-1).
		if _, ok := c.IndicatorValue("DMI_2_2", 2000, 0); ok {
			t.Error("DMI(2,2) PDI should not emit at bar1")
		}
		if _, ok := c.IndicatorValue("DMI_2_2", 3000, 0); !ok {
			t.Error("DMI(2,2) PDI should emit at bar2")
		}
		if _, ok := c.IndicatorValue("DMI_2_2", 3000, 2); ok {
			t.Error("DMI(2,2) ADX should not emit at bar2")
		}
		if _, ok := c.IndicatorValue("DMI_2_2", 4000, 2); !ok {
			t.Error("DMI(2,2) ADX should emit at bar3")
		}
	})
	app.Settle()
}

func TestV04ExtraIndicatorsFlatZeroVolumeEdgeCases(t *testing.T) {
	flat := make([]Bar, 40)
	for i := range flat {
		flat[i] = Bar{
			Timestamp: int64(i+1) * 60_000,
			Open:      100,
			High:      100,
			Low:       100,
			Close:     100,
			Volume:    0,
		}
	}
	app, c := withChart(t, flat)
	app.Post(func() {
		if err := c.AddPane(PaneOptions{ID: "sub", Label: "Sub"}); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"SAR", "OBV", "CCI", "WR", "ATR", "DMI"} {
			if err := c.AddIndicator(id, id, "sub"); err != nil {
				t.Fatal(err)
			}
		}
		lastTS := flat[len(flat)-1].Timestamp
		if v, ok := c.IndicatorValue("CCI", lastTS, 0); !ok || v != 0 {
			t.Errorf("flat CCI = %g (ok=%v), want 0", v, ok)
		}
		if v, ok := c.IndicatorValue("WR", lastTS, 0); !ok || v != -50 {
			t.Errorf("flat WR = %g (ok=%v), want -50", v, ok)
		}
		if v, ok := c.IndicatorValue("ATR", lastTS, 0); !ok || v != 0 {
			t.Errorf("flat ATR = %g (ok=%v), want 0", v, ok)
		}
		if v, ok := c.IndicatorValue("OBV", lastTS, 0); !ok || v != 0 {
			t.Errorf("flat OBV = %g (ok=%v), want 0", v, ok)
		}
		if v, ok := c.IndicatorValue("SAR", lastTS, 0); !ok || v != 100 {
			t.Errorf("flat SAR = %g (ok=%v), want 100", v, ok)
		}
		for out := range 3 {
			if v, ok := c.IndicatorValue("DMI", lastTS, out); !ok || v != 0 {
				t.Errorf("flat DMI out=%d = %g (ok=%v), want 0", out, v, ok)
			}
		}
	})
	app.Settle()
}
