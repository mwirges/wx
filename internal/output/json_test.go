package output

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/mwirges/wx/internal/models"
)

// captureStdout redirects os.Stdout to a buffer for the duration of fn.
func captureStdout(t *testing.T, fn func()) []byte {
	t.Helper()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	old := os.Stdout
	os.Stdout = w

	fn()

	w.Close()
	os.Stdout = old

	var buf bytes.Buffer
	buf.ReadFrom(r)
	return buf.Bytes()
}

func TestRenderJSON_Conditions(t *testing.T) {
	tempC := 17.0
	windKPH := 16.0934
	deg := 270.0
	humidity := 45.0

	data := RenderData{
		Conditions: &models.CurrentConditions{
			StationID:   "KMKC",
			ObservedAt:  time.Date(2026, 3, 22, 20, 0, 0, 0, time.UTC),
			Location:    "Kansas City, MO",
			Description: "Clear",
			TempC:       &tempC,
			WindKPH:     &windKPH,
			WindDegrees: &deg,
			HumidityPct: &humidity,
		},
	}
	opts := RenderOptions{Units: "imperial"}

	out := captureStdout(t, func() {
		if err := renderJSON(data, opts); err != nil {
			t.Errorf("renderJSON: %v", err)
		}
	})

	var result struct {
		Conditions struct {
			Station     string   `json:"station"`
			TempF       *float64 `json:"temperature_f"`
			TempC       *float64 `json:"temperature_c"`
			WindMPH     *float64 `json:"wind_mph"`
			WindDir     string   `json:"wind_direction"`
			HumidityPct *float64 `json:"humidity_pct"`
		} `json:"conditions"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("unmarshal output: %v\nraw: %s", err, out)
	}

	if result.Conditions.Station != "KMKC" {
		t.Errorf("station = %q, want %q", result.Conditions.Station, "KMKC")
	}
	if result.Conditions.TempF == nil || (*result.Conditions.TempF < 62 || *result.Conditions.TempF > 63) {
		t.Errorf("temperature_f = %v, want ~62.6", result.Conditions.TempF)
	}
	if result.Conditions.WindDir != "W" {
		t.Errorf("wind_direction = %q, want %q", result.Conditions.WindDir, "W")
	}
}

func TestRenderJSON_ExtendedFields(t *testing.T) {
	tempC := 17.0
	windChillC := 14.0
	dewPointC := 6.0
	gustKPH := 25.0
	pressureHPA := 1015.0
	visibilityM := 16093.0

	data := RenderData{
		Conditions: &models.CurrentConditions{
			StationID:     "KMKC",
			ObservedAt:    time.Date(2026, 3, 22, 20, 0, 0, 0, time.UTC),
			Location:      "Kansas City, MO",
			TempC:         &tempC,
			WindChillC:    &windChillC,
			DewPointC:     &dewPointC,
			WindGustKPH:   &gustKPH,
			PressureHPA:   &pressureHPA,
			VisibilityM:   &visibilityM,
			ConditionCode: "clear-day",
		},
	}

	out := captureStdout(t, func() {
		if err := renderJSON(data, RenderOptions{Units: "imperial"}); err != nil {
			t.Errorf("renderJSON: %v", err)
		}
	})

	var result struct {
		Conditions struct {
			FeelsLikeF    *float64 `json:"feels_like_f"`
			DewPointF     *float64 `json:"dew_point_f"`
			WindGustMPH   *float64 `json:"wind_gust_mph"`
			PressureInHg  *float64 `json:"pressure_inhg"`
			VisibilityMi  *float64 `json:"visibility_mi"`
			ConditionCode string   `json:"condition_code"`
		} `json:"conditions"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("unmarshal: %v\nraw: %s", err, out)
	}
	c := result.Conditions
	if c.FeelsLikeF == nil || (*c.FeelsLikeF < 57 || *c.FeelsLikeF > 58) {
		t.Errorf("feels_like_f = %v, want ~57.2 (14°C)", c.FeelsLikeF)
	}
	if c.DewPointF == nil || (*c.DewPointF < 42 || *c.DewPointF > 43) {
		t.Errorf("dew_point_f = %v, want ~42.8 (6°C)", c.DewPointF)
	}
	if c.WindGustMPH == nil || (*c.WindGustMPH < 15 || *c.WindGustMPH > 16) {
		t.Errorf("wind_gust_mph = %v, want ~15.5 (25 km/h)", c.WindGustMPH)
	}
	if c.PressureInHg == nil || (*c.PressureInHg < 29 || *c.PressureInHg > 31) {
		t.Errorf("pressure_inhg = %v, want ~29.97 (1015 hPa)", c.PressureInHg)
	}
	if c.VisibilityMi == nil || (*c.VisibilityMi < 9 || *c.VisibilityMi > 11) {
		t.Errorf("visibility_mi = %v, want ~10 (16093 m)", c.VisibilityMi)
	}
	if c.ConditionCode != "clear-day" {
		t.Errorf("condition_code = %q, want %q", c.ConditionCode, "clear-day")
	}
}

func TestRenderJSON_NoConditions(t *testing.T) {
	out := captureStdout(t, func() {
		renderJSON(RenderData{}, RenderOptions{Units: "imperial"})
	})

	var result map[string]any
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("unmarshal: %v\nraw: %s", err, out)
	}
	if _, ok := result["conditions"]; ok {
		t.Error("expected no 'conditions' key when nil")
	}
}

func TestRenderJSON_Metric(t *testing.T) {
	tempC := 20.0
	data := RenderData{
		Conditions: &models.CurrentConditions{
			StationID: "KORD",
			TempC:     &tempC,
		},
	}

	out := captureStdout(t, func() {
		renderJSON(data, RenderOptions{Units: "metric"})
	})

	var result struct {
		Conditions struct {
			TempF *float64 `json:"temperature_f"`
			TempC *float64 `json:"temperature_c"`
		} `json:"conditions"`
	}
	json.Unmarshal(out, &result)

	if result.Conditions.TempF != nil {
		t.Error("temperature_f should be omitted in metric mode")
	}
	if result.Conditions.TempC == nil || *result.Conditions.TempC != 20.0 {
		t.Errorf("temperature_c = %v, want 20.0", result.Conditions.TempC)
	}
}

func TestRenderJSON_Alerts(t *testing.T) {
	data := RenderData{
		Alerts: []models.Alert{
			{
				Event:    "Wind Advisory",
				Severity: "Moderate",
				AreaDesc: "Jackson County",
			},
		},
	}

	out := captureStdout(t, func() {
		renderJSON(data, RenderOptions{Units: "imperial"})
	})

	var result struct {
		Alerts []struct {
			Event    string `json:"event"`
			Severity string `json:"severity"`
		} `json:"alerts"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(result.Alerts) != 1 {
		t.Fatalf("len(alerts) = %d, want 1", len(result.Alerts))
	}
	if result.Alerts[0].Event != "Wind Advisory" {
		t.Errorf("event = %q, want %q", result.Alerts[0].Event, "Wind Advisory")
	}
}

func TestRenderJSON_ForecastWithQuantitative(t *testing.T) {
	pop := 40.0
	dewC := 10.0
	hum := 75.0
	data := RenderData{
		Forecast: &models.Forecast{
			GeneratedAt: time.Date(2026, 3, 22, 18, 0, 0, 0, time.UTC),
			Periods: []models.Period{
				{
					Name:                       "Tonight",
					StartTime:                  time.Date(2026, 3, 22, 18, 0, 0, 0, time.UTC),
					TempC:                      15.0,
					WindKPH:                    16.0,
					ProbabilityOfPrecipitation: &pop,
					DewPointC:                  &dewC,
					HumidityPct:                &hum,
				},
			},
		},
	}

	out := captureStdout(t, func() {
		renderJSON(data, RenderOptions{Units: "imperial"})
	})

	var result struct {
		Forecast struct {
			Periods []struct {
				PoP       *float64 `json:"probability_of_precipitation"`
				DewPointC *float64 `json:"dew_point_c"`
				DewPointF *float64 `json:"dew_point_f"`
				Humidity  *float64 `json:"humidity_pct"`
			} `json:"periods"`
		} `json:"forecast"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(result.Forecast.Periods) != 1 {
		t.Fatalf("periods = %d, want 1", len(result.Forecast.Periods))
	}
	p := result.Forecast.Periods[0]
	if p.PoP == nil || *p.PoP != 40.0 {
		t.Errorf("PoP = %v, want 40.0", p.PoP)
	}
	if p.DewPointF == nil || *p.DewPointF != 50.0 {
		t.Errorf("DewPointF = %v, want 50.0", p.DewPointF)
	}
	if p.Humidity == nil || *p.Humidity != 75.0 {
		t.Errorf("Humidity = %v, want 75.0", p.Humidity)
	}
}

func TestRenderJSON_ForecastAndHourlyCapped(t *testing.T) {
	data := RenderData{
		Forecast: &models.Forecast{
			GeneratedAt: time.Date(2026, 10, 2, 18, 0, 0, 0, time.UTC),
			Periods: []models.Period{
				{Name: "Tonight", StartTime: time.Date(2026, 10, 2, 22, 0, 0, 0, time.UTC), TempC: 12.8},
				{Name: "Friday", StartTime: time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC), IsDaytime: true, TempC: 20},
			},
			Hourly: []models.Period{
				{Name: "3 PM", StartTime: time.Date(2026, 10, 2, 19, 0, 0, 0, time.UTC), IsDaytime: true, TempC: 22.2},
				{Name: "4 PM", StartTime: time.Date(2026, 10, 2, 20, 0, 0, 0, time.UTC), IsDaytime: true, TempC: 21},
				{Name: "5 PM", StartTime: time.Date(2026, 10, 2, 21, 0, 0, 0, time.UTC), IsDaytime: true, TempC: 19},
			},
		},
	}
	out := captureStdout(t, func() {
		renderJSON(data, RenderOptions{Units: "imperial", HourlyLimit: 2})
	})
	var result struct {
		Forecast struct {
			Periods []struct {
				Name string `json:"name"`
			} `json:"periods"`
			Hourly []struct {
				Name string `json:"name"`
			} `json:"hourly"`
		} `json:"forecast"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(result.Forecast.Periods) != 2 {
		t.Fatalf("periods = %d, want 2 (day list is not capped)", len(result.Forecast.Periods))
	}
	if result.Forecast.Periods[0].Name != "Tonight" {
		t.Errorf("periods[0] = %q, want Tonight", result.Forecast.Periods[0].Name)
	}
	if len(result.Forecast.Hourly) != 2 {
		t.Fatalf("hourly = %d, want 2", len(result.Forecast.Hourly))
	}
	if result.Forecast.Hourly[0].Name != "3 PM" || result.Forecast.Hourly[1].Name != "4 PM" {
		t.Errorf("hourly = %+v, want 3 PM then 4 PM", result.Forecast.Hourly)
	}
}

func TestRenderJSON_Astronomy(t *testing.T) {
	sr := time.Date(2026, 9, 26, 11, 31, 0, 0, time.UTC)
	ss := time.Date(2026, 9, 26, 23, 32, 0, 0, time.UTC)
	sn := time.Date(2026, 9, 26, 17, 32, 0, 0, time.UTC)
	dl := 12*time.Hour + 1*time.Minute
	illum := 99.2
	age := 14.8

	data := RenderData{
		Conditions: &models.CurrentConditions{
			StationID:  "KFWA",
			ObservedAt: time.Date(2026, 9, 26, 20, 0, 0, 0, time.UTC),
			Location:   "Fort Wayne, IN",
			Astronomy: &models.Astronomy{
				Sunrise:             &sr,
				Sunset:              &ss,
				SolarNoon:           sn,
				DayLength:           dl,
				MoonPhase:           "Full Moon",
				MoonPhaseIcon:       "🌕",
				MoonIlluminationPct: &illum,
				MoonAgeDays:         &age,
			},
		},
	}
	opts := RenderOptions{Units: "imperial"}

	out := captureStdout(t, func() {
		if err := renderJSON(data, opts); err != nil {
			t.Errorf("renderJSON: %v", err)
		}
	})

	var result struct {
		Conditions struct {
			Astronomy *struct {
				Sunrise             *string  `json:"sunrise"`
				Sunset              *string  `json:"sunset"`
				SolarNoon           string   `json:"solar_noon"`
				DayLengthSec        int64    `json:"day_length_seconds"`
				DayLength           string   `json:"day_length"`
				MoonPhase           string   `json:"moon_phase"`
				MoonPhaseIcon       string   `json:"moon_phase_icon"`
				MoonIlluminationPct *float64 `json:"moon_illumination_pct"`
				MoonAgeDays         *float64 `json:"moon_age_days"`
			} `json:"astronomy"`
		} `json:"conditions"`
		Astronomy *struct {
			Sunrise       *string `json:"sunrise"`
			MoonPhase     string  `json:"moon_phase"`
			MoonPhaseIcon string  `json:"moon_phase_icon"`
		} `json:"astronomy"`
	}

	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("unmarshal output: %v\nraw: %s", err, out)
	}

	if result.Conditions.Astronomy == nil || result.Conditions.Astronomy.Sunrise == nil {
		t.Fatalf("expected astronomy.sunrise in conditions")
	}
	if result.Astronomy == nil || result.Astronomy.Sunrise == nil {
		t.Fatalf("expected top-level astronomy in output")
	}
	if result.Conditions.Astronomy.DayLength != "12h 1m" {
		t.Errorf("day_length = %q, want %q", result.Conditions.Astronomy.DayLength, "12h 1m")
	}
	if result.Conditions.Astronomy.MoonPhase != "Full Moon" {
		t.Errorf("moon_phase = %q, want 'Full Moon'", result.Conditions.Astronomy.MoonPhase)
	}
	if result.Conditions.Astronomy.MoonPhaseIcon != "🌕" {
		t.Errorf("moon_phase_icon = %q, want '🌕'", result.Conditions.Astronomy.MoonPhaseIcon)
	}
	if result.Conditions.Astronomy.MoonIlluminationPct == nil || *result.Conditions.Astronomy.MoonIlluminationPct != 99.2 {
		t.Errorf("moon_illumination_pct = %v, want 99.2", result.Conditions.Astronomy.MoonIlluminationPct)
	}
	if result.Conditions.Astronomy.MoonAgeDays == nil || *result.Conditions.Astronomy.MoonAgeDays != 14.8 {
		t.Errorf("moon_age_days = %v, want 14.8", result.Conditions.Astronomy.MoonAgeDays)
	}
}

func TestRenderJSON_Freshness(t *testing.T) {
	tempC := 20.0
	obs := time.Now().Add(-15 * time.Minute)

	data := RenderData{
		Conditions: &models.CurrentConditions{
			StationID:  "KMKC",
			Location:   "Kansas City, MO",
			TempC:      &tempC,
			ObservedAt: obs,
		},
		Freshness: Freshness{
			ObservedAt: obs,
			FromCache:  true,
		},
	}

	out := captureStdout(t, func() {
		if err := renderJSON(data, RenderOptions{Units: "imperial"}); err != nil {
			t.Errorf("renderJSON: %v", err)
		}
	})

	var result struct {
		Freshness *struct {
			ObservedAt string `json:"observed_at"`
			FromCache  bool   `json:"from_cache"`
			AgeSeconds int64  `json:"age_seconds"`
			Age        string `json:"age"`
		} `json:"freshness"`
	}

	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if result.Freshness == nil {
		t.Fatalf("expected freshness in json output")
	}
	if !result.Freshness.FromCache {
		t.Errorf("expected from_cache to be true")
	}
	if result.Freshness.Age != "15m ago" {
		t.Errorf("expected age '15m ago', got %q", result.Freshness.Age)
	}
}

func TestRenderJSON_AirQuality(t *testing.T) {
	aqi := 42
	uv := 3.2
	pm25 := 2.5

	data := RenderData{
		Conditions: &models.CurrentConditions{
			StationID:  "KFWA",
			ObservedAt: time.Date(2026, 9, 27, 20, 0, 0, 0, time.UTC),
			Location:   "Fort Wayne, IN",
			AirQuality: &models.AirQuality{
				AQI:        &aqi,
				Category:   models.AQICategory(aqi),
				UVIndex:    &uv,
				UVCategory: models.UVCategory(uv),
				PM25:       &pm25,
			},
		},
	}
	opts := RenderOptions{Units: "imperial"}

	out := captureStdout(t, func() {
		if err := renderJSON(data, opts); err != nil {
			t.Errorf("renderJSON: %v", err)
		}
	})

	var result struct {
		Conditions struct {
			AirQuality *struct {
				AQI        *int     `json:"aqi"`
				Category   string   `json:"category"`
				UVIndex    *float64 `json:"uv_index"`
				UVCategory string   `json:"uv_category"`
				PM25       *float64 `json:"pm2_5"`
			} `json:"air_quality"`
		} `json:"conditions"`
		AirQuality *struct {
			AQI      *int   `json:"aqi"`
			Category string `json:"category"`
		} `json:"air_quality"`
	}

	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("unmarshal output: %v\nraw: %s", err, out)
	}

	if result.Conditions.AirQuality == nil || result.Conditions.AirQuality.AQI == nil {
		t.Fatalf("expected air_quality in conditions")
	}
	if *result.Conditions.AirQuality.AQI != 42 {
		t.Errorf("aqi = %d, want 42", *result.Conditions.AirQuality.AQI)
	}
	if result.Conditions.AirQuality.Category != "Good" {
		t.Errorf("category = %q, want 'Good'", result.Conditions.AirQuality.Category)
	}
	if result.Conditions.AirQuality.UVIndex == nil || *result.Conditions.AirQuality.UVIndex != 3.2 {
		t.Errorf("uv_index = %v, want 3.2", result.Conditions.AirQuality.UVIndex)
	}
	if result.Conditions.AirQuality.UVCategory != "Moderate" {
		t.Errorf("uv_category = %q, want 'Moderate'", result.Conditions.AirQuality.UVCategory)
	}
	if result.AirQuality == nil || result.AirQuality.AQI == nil || *result.AirQuality.AQI != 42 {
		t.Fatalf("expected top-level air_quality with aqi 42")
	}
}

func TestRenderJSON_ForecastZeroCelsiusAndZeroFahrenheit(t *testing.T) {
	data := RenderData{
		Forecast: &models.Forecast{
			GeneratedAt: time.Date(2026, 11, 17, 5, 0, 0, 0, time.UTC),
			Periods: []models.Period{
				{Name: "Tonight", StartTime: time.Date(2026, 11, 17, 2, 0, 0, 0, time.UTC), TempC: 0.0},
				{Name: "Arctic Night", StartTime: time.Date(2026, 11, 18, 2, 0, 0, 0, time.UTC), TempC: -17.77777777777778},
			},
		},
	}

	// Metric mode: 0.0°C must not be dropped by omitempty, and temperature_f must be omitted.
	metricOut := captureStdout(t, func() {
		if err := renderJSON(data, RenderOptions{Units: "metric"}); err != nil {
			t.Fatalf("renderJSON metric: %v", err)
		}
	})
	var metricRes struct {
		Forecast struct {
			Periods []struct {
				TempC *float64 `json:"temperature_c"`
				TempF *float64 `json:"temperature_f"`
			} `json:"periods"`
		} `json:"forecast"`
	}
	if err := json.Unmarshal(metricOut, &metricRes); err != nil {
		t.Fatalf("unmarshal metric: %v", err)
	}
	if metricRes.Forecast.Periods[0].TempC == nil || *metricRes.Forecast.Periods[0].TempC != 0.0 {
		t.Errorf("metric 0°C period temperature_c = %v, want 0.0", metricRes.Forecast.Periods[0].TempC)
	}
	if metricRes.Forecast.Periods[0].TempF != nil {
		t.Errorf("metric period temperature_f = %v, want nil", metricRes.Forecast.Periods[0].TempF)
	}

	// Imperial mode: 0.0°F (-17.78°C) and 0.0°C (32°F) must both serialize non-nil values.
	impOut := captureStdout(t, func() {
		if err := renderJSON(data, RenderOptions{Units: "imperial"}); err != nil {
			t.Fatalf("renderJSON imperial: %v", err)
		}
	})
	var impRes struct {
		Forecast struct {
			Periods []struct {
				TempC *float64 `json:"temperature_c"`
				TempF *float64 `json:"temperature_f"`
			} `json:"periods"`
		} `json:"forecast"`
	}
	if err := json.Unmarshal(impOut, &impRes); err != nil {
		t.Fatalf("unmarshal imperial: %v", err)
	}
	if impRes.Forecast.Periods[0].TempC == nil || *impRes.Forecast.Periods[0].TempC != 0.0 {
		t.Errorf("imperial 32°F period temperature_c = %v, want 0.0", impRes.Forecast.Periods[0].TempC)
	}
	if impRes.Forecast.Periods[1].TempF == nil || *impRes.Forecast.Periods[1].TempF > 0.01 || *impRes.Forecast.Periods[1].TempF < -0.01 {
		t.Errorf("imperial 0°F period temperature_f = %v, want ~0.0", impRes.Forecast.Periods[1].TempF)
	}
}

func TestRenderJSON_WindChillAndHeatIndex(t *testing.T) {
	tempC := -3.0
	wc := -11.0
	hi := 38.0
	data := RenderData{
		Conditions: &models.CurrentConditions{
			StationID:  "KFWA",
			TempC:      &tempC,
			WindChillC: &wc,
			HeatIndexC: &hi,
		},
	}

	out := captureStdout(t, func() {
		if err := renderJSON(data, RenderOptions{Units: "imperial"}); err != nil {
			t.Fatalf("renderJSON: %v", err)
		}
	})

	var res struct {
		Conditions struct {
			WindChillC *float64 `json:"wind_chill_c"`
			WindChillF *float64 `json:"wind_chill_f"`
			HeatIndexC *float64 `json:"heat_index_c"`
			HeatIndexF *float64 `json:"heat_index_f"`
		} `json:"conditions"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.Conditions.WindChillC == nil || *res.Conditions.WindChillC != -11.0 {
		t.Errorf("wind_chill_c = %v, want -11.0", res.Conditions.WindChillC)
	}
	if res.Conditions.WindChillF == nil || *res.Conditions.WindChillF < 12.1 || *res.Conditions.WindChillF > 12.3 {
		t.Errorf("wind_chill_f = %v, want ~12.2", res.Conditions.WindChillF)
	}
	if res.Conditions.HeatIndexC == nil || *res.Conditions.HeatIndexC != 38.0 {
		t.Errorf("heat_index_c = %v, want 38.0", res.Conditions.HeatIndexC)
	}
	if res.Conditions.HeatIndexF == nil || *res.Conditions.HeatIndexF < 100.3 || *res.Conditions.HeatIndexF > 100.5 {
		t.Errorf("heat_index_f = %v, want ~100.4", res.Conditions.HeatIndexF)
	}
}
