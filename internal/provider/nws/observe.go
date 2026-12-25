package nws

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/mwirges/wx/internal/astro"
	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/models"
)

const maxObsBackfillAge = 2 * time.Hour

type obsValue struct {
	Value    *float64 `json:"value"`
	UnitCode string   `json:"unitCode"`
}

type observationProperties struct {
	Station            string   `json:"station"`
	Timestamp          string   `json:"timestamp"`
	RawMessage         string   `json:"rawMessage"`
	TextDescription    string   `json:"textDescription"`
	Icon               string   `json:"icon"`
	Temperature        obsValue `json:"temperature"`
	WindSpeed          obsValue `json:"windSpeed"`
	WindDirection      obsValue `json:"windDirection"`
	WindGust           obsValue `json:"windGust"`
	RelativeHumidity   obsValue `json:"relativeHumidity"`
	Dewpoint           obsValue `json:"dewpoint"`
	WindChill          obsValue `json:"windChill"`
	HeatIndex          obsValue `json:"heatIndex"`
	SeaLevelPressure   obsValue `json:"seaLevelPressure"`
	BarometricPressure obsValue `json:"barometricPressure"`
	Visibility         obsValue `json:"visibility"`
}

type observationResponse struct {
	Properties observationProperties `json:"properties"`
}

type observationsListResponse struct {
	Features []struct {
		Properties observationProperties `json:"properties"`
	} `json:"features"`
}

type extractedObs struct {
	observedAt    time.Time
	description   string
	conditionCode string
	tempC         *float64
	windChillC    *float64
	heatIndexC    *float64
	dewPointC     *float64
	humidityPct   *float64
	windKPH       *float64
	windGustKPH   *float64
	windDegrees   *float64
	pressureHPA   *float64
	visibilityM   *float64
}

func obsSpeedKPH(v obsValue) *float64 {
	if v.Value == nil {
		return nil
	}
	val := *v.Value
	switch v.UnitCode {
	case "wmoUnit:m_s-1":
		val *= 3.6
	case "wmoUnit:kt", "wmoUnit:kn":
		val *= 1.852
	case "wmoUnit:mi_h-1":
		val *= 1.60934
	}
	return &val
}

func obsTempC(v obsValue) *float64 {
	if v.Value == nil {
		return nil
	}
	val := *v.Value
	if v.UnitCode == "wmoUnit:degF" {
		val = (val - 32.0) * 5.0 / 9.0
	}
	return &val
}

func obsPressureHPA(slp, baro obsValue) *float64 {
	chosen := slp
	if chosen.Value == nil {
		chosen = baro
	}
	if chosen.Value == nil {
		return nil
	}
	val := *chosen.Value
	if chosen.UnitCode != "wmoUnit:hPa" {
		val /= 100.0
	}
	return &val
}

func extractObsFields(props observationProperties) extractedObs {
	t, _ := time.Parse(time.RFC3339, props.Timestamp)
	f := extractedObs{
		observedAt:    t,
		description:   props.TextDescription,
		conditionCode: parseConditionCode(props.Icon),
		tempC:         obsTempC(props.Temperature),
		windChillC:    obsTempC(props.WindChill),
		heatIndexC:    obsTempC(props.HeatIndex),
		dewPointC:     obsTempC(props.Dewpoint),
		humidityPct:   props.RelativeHumidity.Value,
		windKPH:       obsSpeedKPH(props.WindSpeed),
		windGustKPH:   obsSpeedKPH(props.WindGust),
		windDegrees:   props.WindDirection.Value,
		pressureHPA:   obsPressureHPA(props.SeaLevelPressure, props.BarometricPressure),
		visibilityM:   props.Visibility.Value,
	}

	metarSpeed, metarGust, metarDir := parseMETARWind(props.RawMessage)
	if f.windKPH == nil && metarSpeed != nil {
		f.windKPH = metarSpeed
		if f.windDegrees == nil && metarDir != nil {
			f.windDegrees = metarDir
		}
		if f.windGustKPH == nil && metarGust != nil {
			f.windGustKPH = metarGust
		}
	} else if f.windKPH != nil {
		if f.windGustKPH == nil && metarGust != nil {
			f.windGustKPH = metarGust
		}
		if f.windDegrees == nil && metarDir != nil {
			f.windDegrees = metarDir
		}
	}

	return f
}

func needsObsBackfill(f extractedObs) bool {
	return f.windKPH == nil ||
		f.tempC == nil ||
		f.pressureHPA == nil ||
		f.dewPointC == nil ||
		f.humidityPct == nil ||
		f.description == "" ||
		(f.windKPH != nil && *f.windKPH > 0 && f.windDegrees == nil)
}

func withinBackfillWindow(primaryTime, candTime time.Time) bool {
	if primaryTime.IsZero() || candTime.IsZero() {
		return true
	}
	diff := primaryTime.Sub(candTime)
	if diff > maxObsBackfillAge || diff < -5*time.Minute {
		return false
	}
	return true
}

func backfillObs(dst *extractedObs, cand extractedObs) {
	if dst.windKPH == nil && cand.windKPH != nil {
		dst.windKPH = cand.windKPH
		if dst.windDegrees == nil && cand.windDegrees != nil {
			dst.windDegrees = cand.windDegrees
		}
		if dst.windGustKPH == nil && cand.windGustKPH != nil {
			dst.windGustKPH = cand.windGustKPH
		}
	} else if dst.windKPH != nil && *dst.windKPH > 0 && dst.windDegrees == nil && cand.windDegrees != nil {
		dst.windDegrees = cand.windDegrees
	}
	if dst.tempC == nil && cand.tempC != nil {
		dst.tempC = cand.tempC
	}
	if dst.pressureHPA == nil && cand.pressureHPA != nil {
		dst.pressureHPA = cand.pressureHPA
	}
	if dst.dewPointC == nil && cand.dewPointC != nil {
		dst.dewPointC = cand.dewPointC
	}
	if dst.humidityPct == nil && cand.humidityPct != nil {
		dst.humidityPct = cand.humidityPct
	}
	if dst.description == "" && cand.description != "" {
		dst.description = cand.description
	}
	if dst.conditionCode == "" && cand.conditionCode != "" {
		dst.conditionCode = cand.conditionCode
	}
	if dst.visibilityM == nil && cand.visibilityM != nil {
		dst.visibilityM = cand.visibilityM
	}
}

// CurrentConditions fetches the latest observation from the nearest station.
// Cached for 10 minutes.
func (p *Provider) CurrentConditions(ctx context.Context, loc location.Location, c *cache.Cache) (*models.CurrentConditions, error) {
	cacheKey := fmt.Sprintf("nws:conditions:%.4f,%.4f", loc.Lat, loc.Lon)

	var cond models.CurrentConditions
	if c.Get(cacheKey, &cond) {
		return &cond, nil
	}

	grid, err := p.getGridInfo(ctx, loc, c)
	if err != nil {
		return nil, err
	}

	obsURL := fmt.Sprintf("%s/stations/%s/observations/latest", p.client.baseURL, grid.StationID)
	var obs observationResponse
	if err := p.client.get(ctx, obsURL, &obs); err != nil {
		return nil, fmt.Errorf("nws: current conditions: %w", err)
	}

	primary := extractObsFields(obs.Properties)

	if needsObsBackfill(primary) {
		listURL := fmt.Sprintf("%s/stations/%s/observations?limit=12", p.client.baseURL, grid.StationID)
		var list observationsListResponse
		if err := p.client.get(ctx, listURL, &list); err == nil {
			for _, feat := range list.Features {
				cand := extractObsFields(feat.Properties)
				if !withinBackfillWindow(primary.observedAt, cand.observedAt) {
					continue
				}
				backfillObs(&primary, cand)
				if !needsObsBackfill(primary) {
					break
				}
			}
		}
	}

	if (primary.windKPH == nil || primary.tempC == nil) && len(grid.BackupStationIDs) > 0 {
		for _, backupID := range grid.BackupStationIDs {
			backupURL := fmt.Sprintf("%s/stations/%s/observations/latest", p.client.baseURL, backupID)
			var backupObs observationResponse
			if err := p.client.get(ctx, backupURL, &backupObs); err != nil {
				continue
			}
			cand := extractObsFields(backupObs.Properties)
			if !withinBackfillWindow(primary.observedAt, cand.observedAt) {
				continue
			}
			if primary.windKPH == nil && cand.windKPH != nil {
				primary.windKPH = cand.windKPH
				if primary.windDegrees == nil && cand.windDegrees != nil {
					primary.windDegrees = cand.windDegrees
				}
				if primary.windGustKPH == nil && cand.windGustKPH != nil {
					primary.windGustKPH = cand.windGustKPH
				}
			}
			if primary.tempC == nil && cand.tempC != nil {
				primary.tempC = cand.tempC
			}
			if primary.windKPH != nil && primary.tempC != nil {
				break
			}
		}
	}

	displayName := loc.DisplayName
	if grid.CityState != "" {
		displayName = grid.CityState
	}

	cond = models.CurrentConditions{
		StationID:     grid.StationID,
		StationName:   grid.StationID,
		ObservedAt:    primary.observedAt,
		Location:      displayName,
		Description:   primary.description,
		ConditionCode: primary.conditionCode,

		TempC:      primary.tempC,
		WindChillC: primary.windChillC,
		HeatIndexC: primary.heatIndexC,
		FeelsLikeC: models.ComputeFeelsLike(primary.windChillC, primary.heatIndexC),

		DewPointC:   primary.dewPointC,
		HumidityPct: primary.humidityPct,

		WindKPH:     primary.windKPH,
		WindGustKPH: primary.windGustKPH,
		WindDegrees: primary.windDegrees,

		PressureHPA: primary.pressureHPA,
		VisibilityM: primary.visibilityM,
	}
	cond.PopulateFeelsLike()

	astroTime := primary.observedAt
	if astroTime.IsZero() {
		astroTime = time.Now()
	}
	if a, err := astro.Calculate(loc.Lat, loc.Lon, astroTime); err == nil {
		cond.Astronomy = a
	}

	_ = c.Set(cacheKey, cond, 10*time.Minute)
	return &cond, nil
}

// parseConditionCode extracts a normalized condition code from an NWS icon URL.
// URL format: https://api.weather.gov/icons/land/{day|night}/{code}[,{pct}]...
func parseConditionCode(iconURL string) string {
	u, err := url.Parse(iconURL)
	if err != nil || u.Path == "" {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	// Expected: ["icons", "land", "{day|night}", "{code}[,{pct}]"]
	if len(parts) < 4 {
		return ""
	}
	timeOfDay := parts[2]
	codeField := parts[3]
	// Strip probability suffix: "tsra,40" → "tsra"
	if idx := strings.IndexByte(codeField, ','); idx >= 0 {
		codeField = codeField[:idx]
	}
	return mapNWSIconCode(codeField, timeOfDay)
}

func mapNWSIconCode(code, timeOfDay string) string {
	night := timeOfDay == "night"
	switch code {
	case "skc", "hot", "cold":
		if night {
			return "clear-night"
		}
		return "clear-day"
	case "few":
		if night {
			return "partly-cloudy-night"
		}
		return "partly-cloudy-day"
	case "sct":
		if night {
			return "partly-cloudy-night"
		}
		return "partly-cloudy-day"
	case "bkn", "ovc":
		return "cloudy"
	case "wind_skc", "wind_few", "wind_sct", "wind_bkn", "wind_ovc":
		return "wind"
	case "snow", "blizzard":
		return "snow"
	case "rain_snow", "rain_sleet", "snow_sleet", "fzra", "rain_fzra", "snow_fzra", "sleet":
		return "sleet"
	case "rain", "rain_showers", "rain_showers_hi":
		return "rain"
	case "tsra", "tsra_sct", "tsra_hi", "tornado":
		return "thunder"
	case "dust", "smoke", "haze", "fog":
		return "fog"
	default:
		return ""
	}
}
