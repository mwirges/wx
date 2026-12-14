package models

import "time"

// FloodThresholds holds NOAA NWPS stage thresholds (typically in feet).
type FloodThresholds struct {
	StageUnit string   `json:"stage_unit,omitempty"`
	Action    *float64 `json:"action,omitempty"`
	Minor     *float64 `json:"minor,omitempty"`
	Moderate  *float64 `json:"moderate,omitempty"`
	Major     *float64 `json:"major,omitempty"`
}

// FloodGauge represents a nearby NOAA NWPS river/stream gauge.
type FloodGauge struct {
	ID                   string          `json:"id"`
	USGSID               string          `json:"usgs_id,omitempty"`
	Name                 string          `json:"name"`
	State                string          `json:"state,omitempty"`
	Latitude             float64         `json:"latitude"`
	Longitude            float64         `json:"longitude"`
	DistanceKM           float64         `json:"distance_km"`
	DistanceMI           float64         `json:"distance_mi"`
	ObservedStage        *float64        `json:"observed_stage,omitempty"`
	ObservedStageUnit    string          `json:"observed_stage_unit,omitempty"`
	ObservedFlow         *float64        `json:"observed_flow,omitempty"`
	ObservedFlowUnit     string          `json:"observed_flow_unit,omitempty"`
	ObservedAt           *time.Time      `json:"observed_at,omitempty"`
	ObservedCategory     string          `json:"observed_category"`
	ForecastPeakStage    *float64        `json:"forecast_peak_stage,omitempty"`
	ForecastPeakUnit     string          `json:"forecast_peak_unit,omitempty"`
	ForecastPeakFlow     *float64        `json:"forecast_peak_flow,omitempty"`
	ForecastPeakFlowUnit string          `json:"forecast_peak_flow_unit,omitempty"`
	ForecastPeakTime     *time.Time      `json:"forecast_peak_time,omitempty"`
	ForecastCategory     string          `json:"forecast_category"`
	Thresholds           FloodThresholds `json:"thresholds,omitempty"`
}

// FloodReport aggregates nearby NWPS gauges for a location.
type FloodReport struct {
	Location        string       `json:"location"`
	Latitude        float64      `json:"latitude"`
	Longitude       float64      `json:"longitude"`
	RadiusKM        float64      `json:"radius_km"`
	FetchedAt       time.Time    `json:"fetched_at"`
	HighestCategory string       `json:"highest_category"`
	Gauges          []FloodGauge `json:"gauges"`
}
