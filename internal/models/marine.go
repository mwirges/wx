package models

import "time"

// TideEvent represents a predicted high or low tide event.
type TideEvent struct {
	Time     string    `json:"time"`
	Type     string    `json:"type"` // "High" or "Low"
	HeightFT float64   `json:"height_ft"`
	HeightM  float64   `json:"height_m"`
	ParsedAt time.Time `json:"parsed_at,omitempty"`
}

// TideStation holds NOAA CO-OPS station metadata and tide predictions.
type TideStation struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	State        string      `json:"state,omitempty"`
	Latitude     float64     `json:"latitude"`
	Longitude    float64     `json:"longitude"`
	DistanceKM   float64     `json:"distance_km"`
	DistanceMI   float64     `json:"distance_mi"`
	Datum        string      `json:"datum,omitempty"`
	WaterLevelFT *float64    `json:"water_level_ft,omitempty"`
	WaterLevelM  *float64    `json:"water_level_m,omitempty"`
	Predictions  []TideEvent `json:"predictions,omitempty"`
}

// BuoyObservation holds the latest meteorological and wave telemetry from an NDBC buoy.
type BuoyObservation struct {
	StationID         string    `json:"station_id"`
	Latitude          float64   `json:"latitude"`
	Longitude         float64   `json:"longitude"`
	DistanceKM        float64   `json:"distance_km"`
	DistanceMI        float64   `json:"distance_mi"`
	ObservedAt        time.Time `json:"observed_at"`
	WindDirDeg        *float64  `json:"wind_dir_deg,omitempty"`
	WindSpeedKPH      *float64  `json:"wind_speed_kph,omitempty"`
	WindSpeedMPH      *float64  `json:"wind_speed_mph,omitempty"`
	WindSpeedKts      *float64  `json:"wind_speed_kts,omitempty"`
	WindGustKPH       *float64  `json:"wind_gust_kph,omitempty"`
	WindGustMPH       *float64  `json:"wind_gust_mph,omitempty"`
	WindGustKts       *float64  `json:"wind_gust_kts,omitempty"`
	WaveHeightM       *float64  `json:"wave_height_m,omitempty"`
	WaveHeightFT      *float64  `json:"wave_height_ft,omitempty"`
	DominantPeriodSec *float64  `json:"dominant_period_sec,omitempty"`
	AveragePeriodSec  *float64  `json:"average_period_sec,omitempty"`
	MeanWaveDirDeg    *float64  `json:"mean_wave_dir_deg,omitempty"`
	PressureHPA       *float64  `json:"pressure_hpa,omitempty"`
	AirTempC          *float64  `json:"air_temp_c,omitempty"`
	AirTempF          *float64  `json:"air_temp_f,omitempty"`
	WaterTempC        *float64  `json:"water_temp_c,omitempty"`
	WaterTempF        *float64  `json:"water_temp_f,omitempty"`
	VisibilityNMI     *float64  `json:"visibility_nmi,omitempty"`
}

// MarineReport aggregates nearest NOAA CO-OPS tide and NDBC buoy telemetry.
type MarineReport struct {
	Location      string           `json:"location"`
	Latitude      float64          `json:"latitude"`
	Longitude     float64          `json:"longitude"`
	MaxDistanceKM float64          `json:"max_distance_km"`
	Inland        bool             `json:"inland"`
	Message       string           `json:"message,omitempty"`
	TideStation   *TideStation     `json:"tide_station,omitempty"`
	Buoy          *BuoyObservation `json:"buoy,omitempty"`
	FetchedAt     time.Time        `json:"fetched_at"`
	Warnings      []string         `json:"warnings,omitempty"`
}
