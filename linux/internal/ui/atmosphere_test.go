package ui

import (
	"testing"
)

func TestResolveAtmosphereRegime(t *testing.T) {
	severePayload := map[string]any{
		"conditions": map[string]any{"condition_code": "clear-day"},
		"alerts":     []any{map[string]any{"event": "Tornado Warning", "severity": "Severe"}},
	}
	if got := resolveAtmosphereRegime(severePayload, nil); got != regimeSevere {
		t.Fatalf("warning regime = %v, want regimeSevere", got)
	}

	rainPayload := map[string]any{
		"conditions": map[string]any{"condition_code": "rain"},
	}
	if got := resolveAtmosphereRegime(rainPayload, nil); got != regimeRain {
		t.Fatalf("rain regime = %v, want regimeRain", got)
	}

	goldenPayload := map[string]any{
		"conditions": map[string]any{
			"condition_code": "clear-day",
			"astronomy":      map[string]any{"solar_elevation_deg": 4.2},
		},
	}
	if got := resolveAtmosphereRegime(goldenPayload, nil); got != regimeGoldenHour {
		t.Fatalf("golden hour regime = %v, want regimeGoldenHour", got)
	}

	nightPayload := map[string]any{
		"conditions": map[string]any{"condition_code": "clear-night"},
	}
	if got := resolveAtmosphereRegime(nightPayload, nil); got != regimeOrbitalNight {
		t.Fatalf("night regime = %v, want regimeOrbitalNight", got)
	}

	clearPayload := map[string]any{
		"conditions": map[string]any{"condition_code": "clear-day"},
	}
	if got := resolveAtmosphereRegime(clearPayload, nil); got != regimeClearDay {
		t.Fatalf("clear regime = %v, want regimeClearDay", got)
	}
}

func TestRenderAtmosphereDistinctRegimes(t *testing.T) {
	sev := renderAtmosphere(regimeSevere)
	rain := renderAtmosphere(regimeRain)
	if sev.Bounds().Dx() == 0 || sev.Bounds().Dy() == 0 {
		t.Fatal("atmosphere image empty")
	}
	// Upper-left bloom in severe should skew warmer (higher R) than rain (higher B).
	sc := sev.NRGBAAt(32, 16)
	rc := rain.NRGBAAt(32, 16)
	if sc.R <= rc.R {
		t.Fatalf("severe bloom %v not warmer than rain bloom %v", sc, rc)
	}
}
