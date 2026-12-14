package models

import "time"

// ActivityType identifies an outdoor activity profile for window scoring.
type ActivityType string

const (
	ActivityGeneral ActivityType = "general"
	ActivityRun     ActivityType = "run"
	ActivityWalk    ActivityType = "walk"
	ActivityGolf    ActivityType = "golf"
	ActivityBike    ActivityType = "bike"
)

// OutdoorWindow represents a scored 60-90 minute outdoor activity window.
type OutdoorWindow struct {
	StartTime       time.Time `json:"start_time"`
	EndTime         time.Time `json:"end_time"`
	DurationMinutes int       `json:"duration_minutes"`
	Activity        string    `json:"activity"`
	Score           int       `json:"score"`
	Rating          string    `json:"rating"`
	TempC           float64   `json:"temperature_c"`
	TempF           float64   `json:"temperature_f"`
	FeelsLikeC      float64   `json:"feels_like_c"`
	FeelsLikeF      float64   `json:"feels_like_f"`
	WindKPH         float64   `json:"wind_kph"`
	WindMPH         float64   `json:"wind_mph"`
	GustKPH         *float64  `json:"gust_kph,omitempty"`
	GustMPH         *float64  `json:"gust_mph,omitempty"`
	HumidityPct     *float64  `json:"humidity_pct,omitempty"`
	PrecipProb      float64   `json:"precip_probability"`
	PrecipRateMMH   float64   `json:"precip_rate_mmh"`
	AQI             *int      `json:"aqi,omitempty"`
	UVIndex         *float64  `json:"uv_index,omitempty"`
	IsDaylight      bool      `json:"is_daylight"`
	IsGoldenHour    bool      `json:"is_golden_hour,omitempty"`
	Summary         string    `json:"summary"`
	Reasons         []string  `json:"reasons,omitempty"`
}

// WindowReport holds ranked outdoor activity windows for a location.
type WindowReport struct {
	Location    string          `json:"location"`
	Latitude    float64         `json:"latitude"`
	Longitude   float64         `json:"longitude"`
	Activity    string          `json:"activity"`
	GeneratedAt time.Time       `json:"generated_at"`
	Headline    string          `json:"headline"`
	BestWindow  *OutdoorWindow  `json:"best_window,omitempty"`
	Windows     []OutdoorWindow `json:"windows"`
}
