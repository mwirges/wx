package models

import "time"

// SpaceWeather holds NOAA SWPC geomagnetic storm and Kp-index telemetry.
type SpaceWeather struct {
	KpIndex             *float64  `json:"kp_index,omitempty"`
	KpTime              time.Time `json:"kp_time,omitempty"`
	GeomagneticScale    string    `json:"geomagnetic_scale,omitempty"` // G0..G5
	GeomagneticLevel    int       `json:"geomagnetic_level"`
	GeomagneticText     string    `json:"geomagnetic_text,omitempty"`
	RadioBlackoutScale  string    `json:"radio_blackout_scale,omitempty"`
	SolarRadiationScale string    `json:"solar_radiation_scale,omitempty"`
	AuroraPossible      bool      `json:"aurora_possible"`
	AuroraSummary       string    `json:"aurora_summary,omitempty"`
	FetchedAt           time.Time `json:"fetched_at,omitempty"`
}
