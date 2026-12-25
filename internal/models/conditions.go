package models

import (
	"math"
	"time"
)

// CurrentConditions holds the latest observed weather. All measurements are SI units:
// temperature/dew point/wind chill/heat index in °C, wind speed in km/h,
// pressure in hPa, visibility in meters, humidity as a percentage 0–100.
// Fields that the station did not report are nil.
type CurrentConditions struct {
	StationID   string
	StationName string
	ObservedAt  time.Time
	Location    string // human-readable location name
	Description string // "Partly Cloudy", "Light Rain", etc.

	TempC      *float64 // Celsius
	WindChillC *float64 // Celsius; set by NWS when temp ≤ 50°F and wind > 3 mph
	HeatIndexC *float64 // Celsius; set by NWS when temp ≥ 80°F and humidity ≥ 40%
	FeelsLikeC *float64 // Celsius; effective apparent temperature (WindChillC if set, else HeatIndexC, else nil)

	DewPointC   *float64 // Celsius
	HumidityPct *float64 // 0–100

	WindKPH     *float64 // km/h
	WindGustKPH *float64 // km/h; nil if no gusts reported
	WindDegrees *float64 // 0–360

	PressureHPA *float64 // hPa (sea-level); nil if unavailable
	VisibilityM *float64 // meters; nil if unavailable

	// ConditionCode is a normalized icon key (e.g. "clear-day", "rain", "snow").
	// Set by the provider; empty string means unknown.
	ConditionCode string

	// Astronomy contains calculated sunrise, sunset, and daylight duration.
	// Nil if unavailable or calculation failed.
	Astronomy *Astronomy

	// AirQuality contains EPA US AQI, pollutants, and UV telemetry.
	// Nil if unavailable.
	AirQuality *AirQuality

	// Nowcast contains quantitative precipitation nowcast telemetry (0-8h).
	// Nil if unavailable.
	Nowcast *Nowcast

	// Climate contains NOAA 30-year normals, all-time records, and departure telemetry.
	// Nil if unavailable.
	Climate *ClimateReport

	// Sounding contains upper-air atmospheric profile and convective stability (CAPE/CIN/Shear).
	// Nil if unavailable.
	Sounding *SoundingReport
}

// ComputeFeelsLike returns WindChillC if set, else HeatIndexC if set, otherwise nil.
func ComputeFeelsLike(windChill, heatIndex *float64) *float64 {
	if windChill != nil {
		return windChill
	}
	return heatIndex
}

// ComputeWindChillC computes wind chill in °C using the official NWS/Environment Canada
// formula when tempC <= 10.0°C (50°F) and windKPH > 4.8 km/h (~3 mph).
// Returns nil when outside the wind chill threshold.
func ComputeWindChillC(tempC, windKPH float64) *float64 {
	if tempC > 10.0 || windKPH <= 4.8 {
		return nil
	}
	vPow := math.Pow(windKPH, 0.16)
	wc := 13.12 + 0.6215*tempC - 11.37*vPow + 0.3965*tempC*vPow
	return &wc
}

// ComputeHeatIndexC computes heat index in °C using the official NWS Rothfusz regression
// (with low/high humidity adjustments) when tempC >= 26.7°C (80°F) and humidityPct >= 40%.
// Returns nil when outside the heat index threshold.
func ComputeHeatIndexC(tempC, humidityPct float64) *float64 {
	if tempC < 26.7 || humidityPct < 40.0 {
		return nil
	}
	tf := tempC*9.0/5.0 + 32.0
	r := humidityPct
	hiF := -42.379 + 2.04901523*tf + 10.14333127*r - 0.22475541*tf*r -
		0.00683783*tf*tf - 0.05481717*r*r + 0.00122874*tf*tf*r +
		0.00085282*tf*r*r - 0.00000199*tf*tf*r*r

	if r < 13.0 && tf >= 80.0 && tf <= 112.0 {
		adj := ((13.0 - r) / 4.0) * math.Sqrt((17.0-math.Abs(tf-95.0))/17.0)
		hiF -= adj
	} else if r > 85.0 && tf >= 80.0 && tf <= 87.0 {
		adj := ((r - 85.0) / 10.0) * ((87.0 - tf) / 5.0)
		hiF += adj
	}

	hiC := (hiF - 32.0) * 5.0 / 9.0
	return &hiC
}

// PopulateFeelsLike fills missing WindChillC, HeatIndexC, and FeelsLikeC values from
// TempC, WindKPH, and HumidityPct while preserving any provider-supplied values.
func (c *CurrentConditions) PopulateFeelsLike() {
	if c == nil {
		return
	}
	if c.WindChillC == nil && c.TempC != nil && c.WindKPH != nil {
		c.WindChillC = ComputeWindChillC(*c.TempC, *c.WindKPH)
	}
	if c.HeatIndexC == nil && c.TempC != nil && c.HumidityPct != nil {
		c.HeatIndexC = ComputeHeatIndexC(*c.TempC, *c.HumidityPct)
	}
	if c.FeelsLikeC == nil {
		c.FeelsLikeC = ComputeFeelsLike(c.WindChillC, c.HeatIndexC)
	}
	if c.FeelsLikeC == nil && c.TempC != nil {
		v := *c.TempC
		c.FeelsLikeC = &v
	}
}
