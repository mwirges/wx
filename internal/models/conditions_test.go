package models

import (
	"math"
	"testing"
)

func TestComputeFeelsLike(t *testing.T) {
	wc := -5.0
	hi := 35.0

	// Wind chill takes priority
	got := ComputeFeelsLike(&wc, &hi)
	if got == nil || *got != -5.0 {
		t.Errorf("expected -5.0, got %v", got)
	}

	// Heat index when wind chill is nil
	got = ComputeFeelsLike(nil, &hi)
	if got == nil || *got != 35.0 {
		t.Errorf("expected 35.0, got %v", got)
	}

	// Nil when neither is present
	got = ComputeFeelsLike(nil, nil)
	if got != nil {
		t.Errorf("expected nil, got %v", got)
	}
}

func TestComputeWindChillC(t *testing.T) {
	// -5°C and 25.92 km/h (14 kt) ≈ -12.44°C (matches NWS ASOS observation)
	got := ComputeWindChillC(-5.0, 25.92)
	if got == nil || math.Abs(*got-(-12.4423)) > 0.05 {
		t.Errorf("ComputeWindChillC(-5, 25.92) = %v, want ~-12.44", got)
	}

	// -3.9°C (~25°F) and 35.188 km/h (19 kt) ≈ -12.3°C (~10°F)
	got = ComputeWindChillC(-3.9, 35.188)
	if got == nil || math.Abs(*got-(-12.3)) > 0.2 {
		t.Errorf("ComputeWindChillC(-3.9, 35.188) = %v, want ~-12.3", got)
	}

	// Outside thresholds
	if got := ComputeWindChillC(10.1, 20.0); got != nil {
		t.Errorf("expected nil above 10°C, got %v", *got)
	}
	if got := ComputeWindChillC(0.0, 4.8); got != nil {
		t.Errorf("expected nil at 4.8 km/h, got %v", *got)
	}

	// Boundary inclusive for temp, exclusive for wind
	if got := ComputeWindChillC(10.0, 4.9); got == nil {
		t.Error("expected non-nil at 10.0°C and 4.9 km/h")
	}
}

func TestComputeHeatIndexC(t *testing.T) {
	// 32.22°C (90°F) and 70% RH ≈ 40.9°C (~105.6°F) per NWS chart
	got := ComputeHeatIndexC(32.222, 70.0)
	if got == nil || math.Abs(*got-40.9) > 0.5 {
		t.Errorf("ComputeHeatIndexC(32.22, 70) = %v, want ~40.9", got)
	}

	// High humidity adjustment band: 85°F (29.44°C), 90% RH
	got = ComputeHeatIndexC(29.444, 90.0)
	if got == nil || *got <= 29.444 {
		t.Errorf("ComputeHeatIndexC(29.44, 90) = %v, want > 29.44", got)
	}

	// Outside thresholds
	if got := ComputeHeatIndexC(26.6, 80.0); got != nil {
		t.Errorf("expected nil below 26.7°C, got %v", *got)
	}
	if got := ComputeHeatIndexC(30.0, 39.9); got != nil {
		t.Errorf("expected nil below 40%% humidity, got %v", *got)
	}
}

func TestPopulateFeelsLike(t *testing.T) {
	t.Run("nil receiver safe", func(t *testing.T) {
		var c *CurrentConditions
		c.PopulateFeelsLike()
	})

	t.Run("computes wind chill and feels like", func(t *testing.T) {
		temp := -3.9
		wind := 35.188
		c := &CurrentConditions{TempC: &temp, WindKPH: &wind}
		c.PopulateFeelsLike()
		if c.WindChillC == nil || c.FeelsLikeC == nil {
			t.Fatalf("expected WindChillC and FeelsLikeC to be populated")
		}
		if *c.FeelsLikeC != *c.WindChillC {
			t.Errorf("FeelsLikeC = %v, want %v", *c.FeelsLikeC, *c.WindChillC)
		}
	})

	t.Run("computes heat index and feels like", func(t *testing.T) {
		temp := 32.0
		hum := 70.0
		c := &CurrentConditions{TempC: &temp, HumidityPct: &hum}
		c.PopulateFeelsLike()
		if c.HeatIndexC == nil || c.FeelsLikeC == nil {
			t.Fatalf("expected HeatIndexC and FeelsLikeC to be populated")
		}
		if *c.FeelsLikeC != *c.HeatIndexC {
			t.Errorf("FeelsLikeC = %v, want %v", *c.FeelsLikeC, *c.HeatIndexC)
		}
	})

	t.Run("preserves provider supplied values", func(t *testing.T) {
		temp := -3.0
		wind := 20.0
		wc := -10.5
		fl := -11.0
		c := &CurrentConditions{TempC: &temp, WindKPH: &wind, WindChillC: &wc, FeelsLikeC: &fl}
		c.PopulateFeelsLike()
		if *c.WindChillC != -10.5 {
			t.Errorf("WindChillC = %v, want preserved -10.5", *c.WindChillC)
		}
		if *c.FeelsLikeC != -11.0 {
			t.Errorf("FeelsLikeC = %v, want preserved -11.0", *c.FeelsLikeC)
		}
	})

	t.Run("falls back to TempC for mild conditions", func(t *testing.T) {
		temp := 18.5
		wind := 8.0
		hum := 50.0
		c := &CurrentConditions{TempC: &temp, WindKPH: &wind, HumidityPct: &hum}
		c.PopulateFeelsLike()
		if c.WindChillC != nil || c.HeatIndexC != nil {
			t.Errorf("expected nil windChill/heatIndex in mild weather")
		}
		if c.FeelsLikeC == nil || *c.FeelsLikeC != 18.5 {
			t.Errorf("FeelsLikeC = %v, want 18.5", c.FeelsLikeC)
		}
	})
}
