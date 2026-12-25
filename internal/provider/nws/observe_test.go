package nws

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/location"
)

// newTestProvider returns a Provider whose HTTP client points at baseURL.
func newTestProvider(baseURL string) *Provider {
	p := New()
	p.client.baseURL = baseURL
	return p
}

// mockNWSServer sets up a minimal NWS API mock covering:
//
//	/points/{lat},{lon}         → grid info + stations URL
//	/gridpoints/.../stations    → station list
//	/stations/{id}/observations/latest → observation
//	/gridpoints/.../forecast    → forecast
//	/alerts/active              → alerts
func mockNWSServer(t *testing.T) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()

	// /points/
	mux.HandleFunc("/points/", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"properties": map[string]any{
				"gridId":              "EAX",
				"gridX":               32,
				"gridY":               50,
				"forecast":            "http://" + r.Host + "/gridpoints/EAX/32,50/forecast",
				"forecastHourly":      "http://" + r.Host + "/gridpoints/EAX/32,50/forecast/hourly",
				"observationStations": "http://" + r.Host + "/gridpoints/EAX/32,50/stations",
				"relativeLocation": map[string]any{
					"properties": map[string]any{
						"city":  "Kansas City",
						"state": "MO",
					},
				},
			},
		})
	})

	// stations list
	mux.HandleFunc("/gridpoints/EAX/32,50/stations", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"features": []map[string]any{
				{
					"properties": map[string]any{
						"stationIdentifier": "KMKC",
						"name":              "Kansas City Downtown Airport",
					},
				},
			},
		})
	})

	// latest observation
	tempC := 17.0
	windKPH := 14.4
	windDeg := 270.0
	humidity := 45.0
	dewPointC := 6.0
	windGustKPH := 25.0
	pressurePa := 101500.0 // 1015 hPa
	visibilityM := 16093.0 // ~10 mi
	windChillC := 14.0
	mux.HandleFunc("/stations/KMKC/observations/latest", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"properties": map[string]any{
				"station":          "KMKC",
				"timestamp":        "2026-03-22T20:00:00Z",
				"textDescription":  "Clear",
				"icon":             "https://api.weather.gov/icons/land/day/skc?size=medium",
				"temperature":      map[string]any{"value": tempC, "unitCode": "wmoUnit:degC"},
				"windSpeed":        map[string]any{"value": windKPH, "unitCode": "wmoUnit:km_h-1"},
				"windDirection":    map[string]any{"value": windDeg, "unitCode": "wmoUnit:degree_(angle)"},
				"windGust":         map[string]any{"value": windGustKPH, "unitCode": "wmoUnit:km_h-1"},
				"relativeHumidity": map[string]any{"value": humidity, "unitCode": "wmoUnit:percent"},
				"dewpoint":         map[string]any{"value": dewPointC, "unitCode": "wmoUnit:degC"},
				"windChill":        map[string]any{"value": windChillC, "unitCode": "wmoUnit:degC"},
				"heatIndex":        map[string]any{"value": nil, "unitCode": "wmoUnit:degC"},
				"seaLevelPressure": map[string]any{"value": pressurePa, "unitCode": "wmoUnit:Pa"},
				"visibility":       map[string]any{"value": visibilityM, "unitCode": "wmoUnit:m"},
			},
		})
	})

	// forecast
	mux.HandleFunc("/gridpoints/EAX/32,50/forecast", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"properties": map[string]any{
				"generatedAt": "2026-03-22T18:00:00Z",
				"periods": []map[string]any{
					{
						"name":             "Tonight",
						"startTime":        "2026-03-22T18:00:00-05:00",
						"endTime":          "2026-03-23T06:00:00-05:00",
						"isDaytime":        false,
						"temperature":      38,
						"temperatureUnit":  "F",
						"windSpeed":        "10 to 15 mph",
						"windDirection":    "NNE",
						"shortForecast":    "Mostly Clear",
						"detailedForecast": "Mostly clear with a low around 38.",
					},
				},
			},
		})
	})

	// forecast hourly
	mux.HandleFunc("/gridpoints/EAX/32,50/forecast/hourly", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"properties": map[string]any{
				"generatedAt": "2026-03-22T18:00:00Z",
				"periods": []map[string]any{
					{
						"name":            "",
						"startTime":       "2026-03-22T18:00:00-05:00",
						"endTime":         "2026-03-22T19:00:00-05:00",
						"isDaytime":       false,
						"temperature":     42,
						"temperatureUnit": "F",
						"windSpeed":       "8 mph",
						"windDirection":   "NE",
						"shortForecast":   "Partly Cloudy",
						"probabilityOfPrecipitation": map[string]any{
							"unitCode": "wmoUnit:percent",
							"value":    20.0,
						},
						"dewpoint": map[string]any{
							"unitCode": "wmoUnit:degC",
							"value":    5.5,
						},
						"relativeHumidity": map[string]any{
							"unitCode": "wmoUnit:percent",
							"value":    68.0,
						},
					},
				},
			},
		})
	})

	// alerts
	mux.HandleFunc("/alerts/active", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"features": []map[string]any{
				{
					"properties": map[string]any{
						"event":     "Wind Advisory",
						"headline":  "Wind Advisory in effect until 6 PM",
						"severity":  "Moderate",
						"urgency":   "Expected",
						"effective": "2026-03-22T12:00:00-05:00",
						"expires":   "2026-03-22T18:00:00-05:00",
						"areaDesc":  "Jackson County",
					},
				},
			},
		})
	})

	return httptest.NewServer(mux)
}

func TestCurrentConditions(t *testing.T) {
	srv := mockNWSServer(t)
	defer srv.Close()

	p := newTestProvider(srv.URL)
	c := cache.NewNoOp()
	loc := location.Location{Lat: 39.1004, Lon: -94.5785, CountryCode: "US", DisplayName: "64101"}

	cond, err := p.CurrentConditions(context.Background(), loc, c)
	if err != nil {
		t.Fatalf("CurrentConditions: %v", err)
	}

	if cond.StationID != "KMKC" {
		t.Errorf("StationID = %q, want %q", cond.StationID, "KMKC")
	}
	if cond.TempC == nil || *cond.TempC != 17.0 {
		t.Errorf("TempC = %v, want 17.0", cond.TempC)
	}
	if cond.Description != "Clear" {
		t.Errorf("Description = %q, want %q", cond.Description, "Clear")
	}
	if cond.Location != "Kansas City, MO" {
		t.Errorf("Location = %q, want %q", cond.Location, "Kansas City, MO")
	}
	if cond.DewPointC == nil || *cond.DewPointC != 6.0 {
		t.Errorf("DewPointC = %v, want 6.0", cond.DewPointC)
	}
	if cond.WindGustKPH == nil || *cond.WindGustKPH != 25.0 {
		t.Errorf("WindGustKPH = %v, want 25.0", cond.WindGustKPH)
	}
	if cond.PressureHPA == nil || *cond.PressureHPA != 1015.0 {
		t.Errorf("PressureHPA = %v, want 1015.0", cond.PressureHPA)
	}
	if cond.VisibilityM == nil || *cond.VisibilityM != 16093.0 {
		t.Errorf("VisibilityM = %v, want 16093.0", cond.VisibilityM)
	}
	if cond.WindChillC == nil || *cond.WindChillC != 14.0 {
		t.Errorf("WindChillC = %v, want 14.0", cond.WindChillC)
	}
	if cond.HeatIndexC != nil {
		t.Errorf("HeatIndexC = %v, want nil", cond.HeatIndexC)
	}
	if cond.ConditionCode != "clear-day" {
		t.Errorf("ConditionCode = %q, want %q", cond.ConditionCode, "clear-day")
	}
	if cond.Astronomy == nil {
		t.Errorf("Astronomy is nil, expected calculated astronomy")
	} else {
		if cond.Astronomy.Sunrise == nil || cond.Astronomy.Sunset == nil {
			t.Errorf("expected non-nil sunrise and sunset in Astronomy")
		}
		if cond.Astronomy.DayLength <= 0 {
			t.Errorf("expected positive DayLength, got %v", cond.Astronomy.DayLength)
		}
	}
}

func TestParseConditionCode(t *testing.T) {
	cases := []struct {
		url  string
		want string
	}{
		{"https://api.weather.gov/icons/land/day/skc?size=medium", "clear-day"},
		{"https://api.weather.gov/icons/land/night/skc?size=medium", "clear-night"},
		{"https://api.weather.gov/icons/land/day/few?size=medium", "partly-cloudy-day"},
		{"https://api.weather.gov/icons/land/night/sct,20?size=medium", "partly-cloudy-night"},
		{"https://api.weather.gov/icons/land/day/ovc?size=medium", "cloudy"},
		{"https://api.weather.gov/icons/land/day/rain?size=medium", "rain"},
		{"https://api.weather.gov/icons/land/day/tsra,40?size=medium", "thunder"},
		{"https://api.weather.gov/icons/land/day/snow?size=medium", "snow"},
		{"https://api.weather.gov/icons/land/day/fog?size=medium", "fog"},
		{"", ""},
		{"https://api.weather.gov/icons/land/day/unknown?size=medium", ""},
	}
	for _, tc := range cases {
		got := parseConditionCode(tc.url)
		if got != tc.want {
			t.Errorf("parseConditionCode(%q) = %q, want %q", tc.url, got, tc.want)
		}
	}
}

func TestForecast(t *testing.T) {
	srv := mockNWSServer(t)
	defer srv.Close()

	p := newTestProvider(srv.URL)
	c := cache.NewNoOp()
	loc := location.Location{Lat: 39.1004, Lon: -94.5785, CountryCode: "US"}

	fc, err := p.Forecast(context.Background(), loc, false, c)
	if err != nil {
		t.Fatalf("Forecast: %v", err)
	}

	if len(fc.Periods) != 1 {
		t.Fatalf("len(Periods) = %d, want 1", len(fc.Periods))
	}
	p0 := fc.Periods[0]
	if p0.Name != "Tonight" {
		t.Errorf("Period name = %q, want %q", p0.Name, "Tonight")
	}
	// 38°F → 3.33°C
	if p0.TempC < 3.3 || p0.TempC > 3.4 {
		t.Errorf("TempC = %.4f, want ~3.33", p0.TempC)
	}
	// "10 to 15 mph" upper bound → mphToKPH(15)
	wantKPH := mphToKPH(15)
	if p0.WindKPH != wantKPH {
		t.Errorf("WindKPH = %.4f, want %.4f", p0.WindKPH, wantKPH)
	}
}

func TestForecast_Hourly(t *testing.T) {
	srv := mockNWSServer(t)
	defer srv.Close()

	p := newTestProvider(srv.URL)
	c := cache.NewNoOp()
	loc := location.Location{Lat: 39.1004, Lon: -94.5785, CountryCode: "US"}

	fc, err := p.Forecast(context.Background(), loc, true, c)
	if err != nil {
		t.Fatalf("Forecast: %v", err)
	}

	if len(fc.Periods) != 1 {
		t.Fatalf("len(Periods) = %d, want 1", len(fc.Periods))
	}
	p0 := fc.Periods[0]
	if p0.Name == "" {
		t.Error("Period name should not be empty for hourly period")
	}
	if p0.ProbabilityOfPrecipitation == nil || *p0.ProbabilityOfPrecipitation != 20.0 {
		t.Errorf("PoP = %v, want 20.0", p0.ProbabilityOfPrecipitation)
	}
	if p0.DewPointC == nil || *p0.DewPointC != 5.5 {
		t.Errorf("DewPointC = %v, want 5.5", p0.DewPointC)
	}
	if p0.HumidityPct == nil || *p0.HumidityPct != 68.0 {
		t.Errorf("HumidityPct = %v, want 68.0", p0.HumidityPct)
	}
}

func TestAlerts(t *testing.T) {
	srv := mockNWSServer(t)
	defer srv.Close()

	p := newTestProvider(srv.URL)
	c := cache.NewNoOp()
	loc := location.Location{Lat: 39.1004, Lon: -94.5785, CountryCode: "US"}

	alerts, err := p.Alerts(context.Background(), loc, c)
	if err != nil {
		t.Fatalf("Alerts: %v", err)
	}
	if len(alerts) != 1 {
		t.Fatalf("len(alerts) = %d, want 1", len(alerts))
	}
	if alerts[0].Event != "Wind Advisory" {
		t.Errorf("Event = %q, want %q", alerts[0].Event, "Wind Advisory")
	}
	if alerts[0].Severity != "Moderate" {
		t.Errorf("Severity = %q, want %q", alerts[0].Severity, "Moderate")
	}
}

func TestAlertsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/alerts/active":
			json.NewEncoder(w).Encode(map[string]any{"features": []any{}})
		default:
			// reuse mock for points/stations/observations
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Use the full mock for most endpoints, override alerts to return empty
	fullSrv := mockNWSServer(t)
	defer fullSrv.Close()

	// Test directly: empty features → empty slice, no error
	// The minimal server returns 404 for non-alert paths, so only test alerts path
	c := cache.NewNoOp()
	loc := location.Location{Lat: 39.1004, Lon: -94.5785, CountryCode: "US"}

	// Test that an empty features array returns empty slice:
	p2 := &Provider{client: newClient()}
	p2.client.baseURL = srv.URL

	alerts, err := p2.Alerts(context.Background(), loc, c)
	if err != nil {
		t.Fatalf("Alerts (empty): %v", err)
	}
	if len(alerts) != 0 {
		t.Errorf("expected 0 alerts, got %d", len(alerts))
	}
}

func TestCurrentConditions_BackfillFromRecentMETARAndBarometric(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/points/", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"properties": map[string]any{
				"gridId":              "IWX",
				"gridX":               65,
				"gridY":               47,
				"forecast":            "http://" + r.Host + "/gridpoints/IWX/65,47/forecast",
				"forecastHourly":      "http://" + r.Host + "/gridpoints/IWX/65,47/forecast/hourly",
				"observationStations": "http://" + r.Host + "/gridpoints/IWX/65,47/stations",
				"relativeLocation": map[string]any{
					"properties": map[string]any{"city": "New Haven", "state": "IN"},
				},
			},
		})
	})
	mux.HandleFunc("/gridpoints/IWX/65,47/stations", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"features": []map[string]any{
				{"properties": map[string]any{"stationIdentifier": "KFWA", "name": "Fort Wayne Intl"}},
			},
		})
	})
	mux.HandleFunc("/stations/KFWA/observations/latest", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"properties": map[string]any{
				"station":            "KFWA",
				"timestamp":          "2026-12-25T15:20:00Z",
				"rawMessage":         "",
				"textDescription":    "Mostly Clear",
				"icon":               "https://api.weather.gov/icons/land/day/few?size=medium",
				"temperature":        map[string]any{"value": -3.0, "unitCode": "wmoUnit:degC"},
				"dewpoint":           map[string]any{"value": -9.0, "unitCode": "wmoUnit:degC"},
				"relativeHumidity":   map[string]any{"value": 63.3, "unitCode": "wmoUnit:percent"},
				"windSpeed":          map[string]any{"value": nil, "unitCode": "wmoUnit:km_h-1"},
				"windGust":           map[string]any{"value": nil, "unitCode": "wmoUnit:km_h-1"},
				"windDirection":      map[string]any{"value": nil, "unitCode": "wmoUnit:degree_(angle)"},
				"windChill":          map[string]any{"value": nil, "unitCode": "wmoUnit:degC"},
				"heatIndex":          map[string]any{"value": nil, "unitCode": "wmoUnit:degC"},
				"seaLevelPressure":   map[string]any{"value": nil, "unitCode": "wmoUnit:Pa"},
				"barometricPressure": map[string]any{"value": 101523.93, "unitCode": "wmoUnit:Pa"},
				"visibility":         map[string]any{"value": 16093.44, "unitCode": "wmoUnit:m"},
			},
		})
	})
	mux.HandleFunc("/stations/KFWA/observations", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"features": []map[string]any{
				{
					"properties": map[string]any{
						"timestamp":     "2026-12-25T14:54:00Z",
						"rawMessage":    "KFWA 251454Z 24019G28KT 10SM FEW025 M04/M09 A2996 RMK AO2 PK WND 23028/1439",
						"windSpeed":     map[string]any{"value": nil, "unitCode": "wmoUnit:km_h-1"},
						"windGust":      map[string]any{"value": nil, "unitCode": "wmoUnit:km_h-1"},
						"windDirection": map[string]any{"value": nil, "unitCode": "wmoUnit:degree_(angle)"},
					},
				},
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := newTestProvider(srv.URL)
	cond, err := p.CurrentConditions(context.Background(), location.Location{Lat: 41.07, Lon: -85.01, CountryCode: "US"}, cache.NewNoOp())
	if err != nil {
		t.Fatalf("CurrentConditions: %v", err)
	}
	if cond.WindKPH == nil || math.Abs(*cond.WindKPH-19*1.852) > 0.05 {
		t.Errorf("WindKPH = %v, want %.3f", cond.WindKPH, 19*1.852)
	}
	if cond.WindGustKPH == nil || math.Abs(*cond.WindGustKPH-28*1.852) > 0.05 {
		t.Errorf("WindGustKPH = %v, want %.3f", cond.WindGustKPH, 28*1.852)
	}
	if cond.WindDegrees == nil || *cond.WindDegrees != 240.0 {
		t.Errorf("WindDegrees = %v, want 240.0", cond.WindDegrees)
	}
	if cond.PressureHPA == nil || math.Abs(*cond.PressureHPA-1015.2393) > 0.01 {
		t.Errorf("PressureHPA = %v, want ~1015.24", cond.PressureHPA)
	}
	if cond.WindChillC == nil || *cond.WindChillC >= -3.0 {
		t.Errorf("expected computed WindChillC < -3.0, got %v", cond.WindChillC)
	}
	if cond.FeelsLikeC == nil || *cond.FeelsLikeC != *cond.WindChillC {
		t.Errorf("FeelsLikeC = %v, want equal to WindChillC %v", cond.FeelsLikeC, cond.WindChillC)
	}
}

func TestCurrentConditions_RecoversGustFromOwnMETARWithoutExtraCall(t *testing.T) {
	var listCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/points/", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"properties": map[string]any{
				"gridId":              "LOT",
				"gridX":               65,
				"gridY":               76,
				"forecast":            "http://" + r.Host + "/gridpoints/LOT/65,76/forecast",
				"forecastHourly":      "http://" + r.Host + "/gridpoints/LOT/65,76/forecast/hourly",
				"observationStations": "http://" + r.Host + "/gridpoints/LOT/65,76/stations",
			},
		})
	})
	mux.HandleFunc("/gridpoints/LOT/65,76/stations", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"features": []map[string]any{
				{"properties": map[string]any{"stationIdentifier": "KORD"}},
			},
		})
	})
	mux.HandleFunc("/stations/KORD/observations/latest", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"properties": map[string]any{
				"station":          "KORD",
				"timestamp":        "2026-12-25T14:51:00Z",
				"rawMessage":       "KORD 251451Z 26013G30KT 10SM FEW030 M06/M13 A2990",
				"textDescription":  "Mostly Clear",
				"icon":             "https://api.weather.gov/icons/land/day/few?size=medium",
				"temperature":      map[string]any{"value": -5.6, "unitCode": "wmoUnit:degC"},
				"dewpoint":         map[string]any{"value": -12.8, "unitCode": "wmoUnit:degC"},
				"relativeHumidity": map[string]any{"value": 56.0, "unitCode": "wmoUnit:percent"},
				"windSpeed":        map[string]any{"value": 24.12, "unitCode": "wmoUnit:km_h-1"},
				"windGust":         map[string]any{"value": nil, "unitCode": "wmoUnit:km_h-1"},
				"windDirection":    map[string]any{"value": 260.0, "unitCode": "wmoUnit:degree_(angle)"},
				"seaLevelPressure": map[string]any{"value": 101360.0, "unitCode": "wmoUnit:Pa"},
				"visibility":       map[string]any{"value": 16093.0, "unitCode": "wmoUnit:m"},
			},
		})
	})
	mux.HandleFunc("/stations/KORD/observations", func(w http.ResponseWriter, r *http.Request) {
		listCalls.Add(1)
		http.Error(w, "should not be called", http.StatusInternalServerError)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := newTestProvider(srv.URL)
	cond, err := p.CurrentConditions(context.Background(), location.Location{Lat: 41.97, Lon: -87.9, CountryCode: "US"}, cache.NewNoOp())
	if err != nil {
		t.Fatalf("CurrentConditions: %v", err)
	}
	if listCalls.Load() != 0 {
		t.Errorf("expected 0 /observations list calls, got %d", listCalls.Load())
	}
	if cond.WindKPH == nil || *cond.WindKPH != 24.12 {
		t.Errorf("WindKPH = %v, want 24.12", cond.WindKPH)
	}
	if cond.WindGustKPH == nil || math.Abs(*cond.WindGustKPH-30*1.852) > 0.05 {
		t.Errorf("WindGustKPH = %v, want %.3f", cond.WindGustKPH, 30*1.852)
	}
}

func TestCurrentConditions_GustOnlyLatestPreservesGustWhileBackfillingWind(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/points/", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"properties": map[string]any{
				"gridId":              "IWX",
				"gridX":               65,
				"gridY":               47,
				"forecast":            "http://" + r.Host + "/gridpoints/IWX/65,47/forecast",
				"observationStations": "http://" + r.Host + "/gridpoints/IWX/65,47/stations",
			},
		})
	})
	mux.HandleFunc("/gridpoints/IWX/65,47/stations", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"features": []map[string]any{
				{"properties": map[string]any{"stationIdentifier": "KFWA"}},
			},
		})
	})
	mux.HandleFunc("/stations/KFWA/observations/latest", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"properties": map[string]any{
				"timestamp":          "2026-12-25T15:20:00Z",
				"textDescription":    "Windy",
				"temperature":        map[string]any{"value": -5.0, "unitCode": "wmoUnit:degC"},
				"dewpoint":           map[string]any{"value": -9.0, "unitCode": "wmoUnit:degC"},
				"relativeHumidity":   map[string]any{"value": 65.0, "unitCode": "wmoUnit:percent"},
				"windSpeed":          map[string]any{"value": nil, "unitCode": "wmoUnit:km_h-1"},
				"windGust":           map[string]any{"value": 42.588, "unitCode": "wmoUnit:km_h-1"},
				"windDirection":      map[string]any{"value": nil, "unitCode": "wmoUnit:degree_(angle)"},
				"barometricPressure": map[string]any{"value": 101422.0, "unitCode": "wmoUnit:Pa"},
			},
		})
	})
	mux.HandleFunc("/stations/KFWA/observations", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"features": []map[string]any{
				{
					"properties": map[string]any{
						"timestamp":  "2026-12-25T14:54:00Z",
						"rawMessage": "KFWA 251454Z 24019G28KT 10SM FEW025 M04/M09 A2996",
					},
				},
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := newTestProvider(srv.URL)
	cond, err := p.CurrentConditions(context.Background(), location.Location{Lat: 41.07, Lon: -85.01, CountryCode: "US"}, cache.NewNoOp())
	if err != nil {
		t.Fatalf("CurrentConditions: %v", err)
	}
	if cond.WindKPH == nil || math.Abs(*cond.WindKPH-19*1.852) > 0.05 {
		t.Errorf("WindKPH = %v, want %.3f", cond.WindKPH, 19*1.852)
	}
	if cond.WindGustKPH == nil || math.Abs(*cond.WindGustKPH-42.588) > 0.01 {
		t.Errorf("WindGustKPH = %v, want preserved 42.588", cond.WindGustKPH)
	}
	if cond.WindDegrees == nil || *cond.WindDegrees != 240.0 {
		t.Errorf("WindDegrees = %v, want 240.0", cond.WindDegrees)
	}
}

func TestCurrentConditions_IgnoresStaleBackfillAndUsesBackupStation(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/points/", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"properties": map[string]any{
				"gridId":              "IWX",
				"gridX":               65,
				"gridY":               47,
				"forecast":            "http://" + r.Host + "/gridpoints/IWX/65,47/forecast",
				"observationStations": "http://" + r.Host + "/gridpoints/IWX/65,47/stations",
			},
		})
	})
	mux.HandleFunc("/gridpoints/IWX/65,47/stations", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"features": []map[string]any{
				{"properties": map[string]any{"stationIdentifier": "KFWA"}},
				{"properties": map[string]any{"stationIdentifier": "KGWB"}},
			},
		})
	})
	mux.HandleFunc("/stations/KFWA/observations/latest", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"properties": map[string]any{
				"timestamp":          "2026-12-25T15:20:00Z",
				"textDescription":    "Clear",
				"temperature":        map[string]any{"value": -2.0, "unitCode": "wmoUnit:degC"},
				"dewpoint":           map[string]any{"value": -8.0, "unitCode": "wmoUnit:degC"},
				"relativeHumidity":   map[string]any{"value": 60.0, "unitCode": "wmoUnit:percent"},
				"windSpeed":          map[string]any{"value": nil, "unitCode": "wmoUnit:km_h-1"},
				"barometricPressure": map[string]any{"value": 101500.0, "unitCode": "wmoUnit:Pa"},
			},
		})
	})
	mux.HandleFunc("/stations/KFWA/observations", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"features": []map[string]any{
				{
					"properties": map[string]any{
						"timestamp":  "2026-12-25T12:00:00Z", // > 2h stale
						"rawMessage": "KFWA 251200Z 09050G60KT 10SM CLR",
					},
				},
			},
		})
	})
	mux.HandleFunc("/stations/KGWB/observations/latest", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"properties": map[string]any{
				"timestamp":     "2026-12-25T15:15:00Z",
				"windSpeed":     map[string]any{"value": 20.0, "unitCode": "wmoUnit:km_h-1"},
				"windGust":      map[string]any{"value": 30.0, "unitCode": "wmoUnit:km_h-1"},
				"windDirection": map[string]any{"value": 250.0, "unitCode": "wmoUnit:degree_(angle)"},
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := newTestProvider(srv.URL)
	cond, err := p.CurrentConditions(context.Background(), location.Location{Lat: 41.07, Lon: -85.01, CountryCode: "US"}, cache.NewNoOp())
	if err != nil {
		t.Fatalf("CurrentConditions: %v", err)
	}
	if cond.WindKPH == nil || *cond.WindKPH != 20.0 {
		t.Errorf("WindKPH = %v, want 20.0 from backup station KGWB", cond.WindKPH)
	}
	if cond.WindGustKPH == nil || *cond.WindGustKPH != 30.0 {
		t.Errorf("WindGustKPH = %v, want 30.0 from backup station KGWB", cond.WindGustKPH)
	}
	if cond.WindDegrees == nil || *cond.WindDegrees != 250.0 {
		t.Errorf("WindDegrees = %v, want 250.0 from backup station KGWB", cond.WindDegrees)
	}
}
