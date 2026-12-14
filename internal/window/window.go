// Package window scores upcoming hourly weather, nowcast precipitation,
// air quality/UV, and solar ephemeris into ranked 60-90 minute outdoor windows.
package window

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/mwirges/wx/internal/models"
)

// Input holds pre-fetched weather and astronomical telemetry for scoring.
type Input struct {
	Location   string
	Latitude   float64
	Longitude  float64
	Hourly     []models.Period
	Conditions *models.CurrentConditions
	Nowcast    *models.Nowcast
	AirQuality *models.AirQuality
	Astronomy  *models.Astronomy
	Activity   models.ActivityType
	Units      string // "imperial" or "metric"
	Now        time.Time
	MaxWindows int
}

// NormalizeActivity maps CLI/MCP activity strings to a supported ActivityType.
func NormalizeActivity(raw string) (models.ActivityType, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "general", "outdoor", "outdoors":
		return models.ActivityGeneral, nil
	case "run", "running", "jog", "jogging":
		return models.ActivityRun, nil
	case "walk", "walking", "hike", "hiking":
		return models.ActivityWalk, nil
	case "golf":
		return models.ActivityGolf, nil
	case "bike", "biking", "cycle", "cycling":
		return models.ActivityBike, nil
	default:
		return "", fmt.Errorf("invalid activity %q (valid: general, run, walk, golf, bike)", raw)
	}
}

type scoredHour struct {
	period     models.Period
	score      float64
	feelsLikeC float64
	precipProb float64
	precipRate float64
	gustKPH    *float64
	daylight   bool
	goldenHour bool
	reasons    []string
}

// Analyze evaluates upcoming hourly periods and returns ranked 60-90 minute windows.
func Analyze(in Input) *models.WindowReport {
	act, err := NormalizeActivity(string(in.Activity))
	if err != nil {
		act = models.ActivityGeneral
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	maxOut := in.MaxWindows
	if maxOut <= 0 {
		maxOut = 5
	}
	units := strings.ToLower(strings.TrimSpace(in.Units))
	if units == "" {
		units = "imperial"
	}

	report := &models.WindowReport{
		Location:    in.Location,
		Latitude:    in.Latitude,
		Longitude:   in.Longitude,
		Activity:    string(act),
		GeneratedAt: now.UTC(),
		Windows:     []models.OutdoorWindow{},
	}

	upcoming := filterUpcomingHours(in.Hourly, now)
	if len(upcoming) == 0 {
		report.Headline = "No upcoming hourly forecast periods available"
		return report
	}

	scored := make([]scoredHour, 0, len(upcoming))
	for i, p := range upcoming {
		scored = append(scored, scorePeriod(i, p, in, act, now))
	}

	candidates := buildCandidateWindows(scored, in.AirQuality, act, units)
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].Score != candidates[j].Score {
			return candidates[i].Score > candidates[j].Score
		}
		return candidates[i].StartTime.Before(candidates[j].StartTime)
	})

	selected := pickNonOverlapping(candidates, maxOut)
	report.Windows = selected
	if len(selected) > 0 {
		best := selected[0]
		report.BestWindow = &best
		report.Headline = best.Summary
	} else {
		report.Headline = "No suitable outdoor windows found"
	}

	return report
}

func filterUpcomingHours(periods []models.Period, now time.Time) []models.Period {
	horizon := now.Add(48 * time.Hour)
	cutoffStart := now.Add(-45 * time.Minute)
	out := make([]models.Period, 0, len(periods))
	for _, p := range periods {
		if p.StartTime.IsZero() {
			continue
		}
		if p.StartTime.Before(cutoffStart) {
			continue
		}
		if p.StartTime.After(horizon) {
			break
		}
		out = append(out, p)
	}
	if len(out) == 0 && len(periods) > 0 {
		// Fallback if caller supplied synthetic historical/future test periods.
		limit := len(periods)
		if limit > 24 {
			limit = 24
		}
		out = append(out, periods[:limit]...)
	}
	return out
}

func scorePeriod(idx int, p models.Period, in Input, act models.ActivityType, now time.Time) scoredHour {
	score := 100.0
	var reasons []string

	var hum float64
	if p.HumidityPct != nil {
		hum = *p.HumidityPct
	} else if idx == 0 && in.Conditions != nil && in.Conditions.HumidityPct != nil {
		hum = *in.Conditions.HumidityPct
	}
	feelsC := apparentTempC(p.TempC, hum, p.WindKPH)

	// 1. Temperature comfort
	tempPen, tempNote := temperaturePenalty(feelsC, p.TempC, act)
	score -= tempPen
	if tempNote != "" {
		reasons = append(reasons, tempNote)
	} else {
		reasons = append(reasons, "comfortable temperature")
	}

	// 2. Wind & gusts
	var gustKPH *float64
	if idx == 0 && in.Conditions != nil && in.Conditions.WindGustKPH != nil {
		g := *in.Conditions.WindGustKPH
		gustKPH = &g
	}
	effWind := p.WindKPH
	if gustKPH != nil && *gustKPH > effWind {
		effWind = (p.WindKPH + *gustKPH) / 2.0
	}
	windPen, windNote := windPenalty(effWind, act)
	score -= windPen
	if windNote != "" {
		reasons = append(reasons, windNote)
	}

	// 3. Precipitation probability & nowcast intensity
	precipProb := 0.0
	if p.ProbabilityOfPrecipitation != nil {
		precipProb = *p.ProbabilityOfPrecipitation
	}
	precipRate := 0.0
	if in.Nowcast != nil {
		end := p.EndTime
		if end.IsZero() {
			end = p.StartTime.Add(time.Hour)
		}
		for _, iv := range in.Nowcast.Intervals {
			if iv.EndTime.After(p.StartTime) && iv.StartTime.Before(end) {
				if iv.Probability > precipProb {
					precipProb = iv.Probability
				}
				if iv.RateMMH > precipRate {
					precipRate = iv.RateMMH
				}
			}
		}
	}
	precipPen, precipNote := precipPenalty(precipProb, precipRate, p.ShortDesc)
	score -= precipPen
	if precipNote != "" {
		reasons = append(reasons, precipNote)
	} else {
		reasons = append(reasons, "dry")
	}

	// 4. Air Quality & UV (near-term AQI, daylight-weighted UV)
	if in.AirQuality != nil {
		if in.AirQuality.AQI != nil {
			aqi := *in.AirQuality.AQI
			switch {
			case aqi > 150:
				score -= 40
				reasons = append(reasons, fmt.Sprintf("unhealthy AQI (%d)", aqi))
			case aqi > 100:
				score -= 24
				reasons = append(reasons, fmt.Sprintf("sensitive AQI (%d)", aqi))
			case aqi > 50:
				score -= 7
			}
		}
		if in.AirQuality.UVIndex != nil && isNearSameSolarNoon(p.StartTime, now) {
			uv := *in.AirQuality.UVIndex
			if uv >= 11 {
				score -= 12
				reasons = append(reasons, fmt.Sprintf("extreme UV (%.0f)", uv))
			} else if uv >= 8 {
				score -= 7
				reasons = append(reasons, fmt.Sprintf("very high UV (%.0f)", uv))
			}
		}
	}

	// 5. Daylight & Golden Hour
	daylight, golden := evaluateDaylight(p, in.Astronomy)
	if !daylight {
		switch act {
		case models.ActivityGolf, models.ActivityBike, models.ActivityGeneral:
			score -= 32
		case models.ActivityRun, models.ActivityWalk:
			score -= 18
		}
		reasons = append(reasons, "after dark")
	} else if golden {
		score += 5
		reasons = append(reasons, "golden hour")
	}

	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}

	return scoredHour{
		period:     p,
		score:      score,
		feelsLikeC: feelsC,
		precipProb: precipProb,
		precipRate: precipRate,
		gustKPH:    gustKPH,
		daylight:   daylight,
		goldenHour: golden,
		reasons:    reasons,
	}
}

func apparentTempC(tempC, humidityPct, windKPH float64) float64 {
	if tempC <= 10.0 && windKPH > 4.8 {
		vPow := math.Pow(windKPH, 0.16)
		return 13.12 + 0.6215*tempC - 11.37*vPow + 0.3965*tempC*vPow
	}
	if tempC >= 26.7 && humidityPct >= 40.0 {
		tf := tempC*9.0/5.0 + 32.0
		r := humidityPct
		hiF := -42.379 + 2.04901523*tf + 10.14333127*r - 0.22475541*tf*r -
			0.00683783*tf*tf - 0.05481717*r*r + 0.00122874*tf*tf*r +
			0.00085282*tf*r*r - 0.00000199*tf*tf*r*r
		return (hiF - 32.0) * 5.0 / 9.0
	}
	return tempC
}

func temperaturePenalty(feelsC, tempC float64, act models.ActivityType) (float64, string) {
	idealMin, idealMax := 15.0, 25.0
	switch act {
	case models.ActivityRun:
		idealMin, idealMax = 8.0, 18.0
	case models.ActivityBike:
		idealMin, idealMax = 13.0, 24.0
	case models.ActivityGolf:
		idealMin, idealMax = 16.0, 26.0
	case models.ActivityWalk:
		idealMin, idealMax = 13.0, 25.0
	}

	eff := (feelsC*2.0 + tempC) / 3.0
	if eff >= idealMin && eff <= idealMax {
		return 0, ""
	}
	if eff < idealMin {
		diff := idealMin - eff
		pen := diff * 2.2
		if eff < 0 {
			pen += (0 - eff) * 1.2
		}
		if pen > 60 {
			pen = 60
		}
		if eff <= -5 {
			return pen, "extreme cold"
		}
		if eff < 5 {
			return pen, "chilly"
		}
		return pen, "cool"
	}

	diff := eff - idealMax
	pen := diff * 2.6
	if eff > 32 {
		pen += (eff - 32) * 1.8
	}
	if pen > 60 {
		pen = 60
	}
	if eff >= 33 {
		return pen, "extreme heat"
	}
	if eff >= 28 {
		return pen, "warm/humid"
	}
	return pen, "warm"
}

func windPenalty(windKPH float64, act models.ActivityType) (float64, string) {
	threshold := 18.0
	slope := 1.2
	switch act {
	case models.ActivityBike:
		threshold = 14.0
		slope = 1.6
	case models.ActivityGolf:
		threshold = 15.0
		slope = 1.5
	case models.ActivityRun:
		threshold = 20.0
		slope = 1.1
	}
	if windKPH <= threshold {
		return 0, ""
	}
	pen := (windKPH - threshold) * slope
	if pen > 42 {
		pen = 42
	}
	if windKPH >= 40 {
		return pen, "very windy"
	}
	if windKPH >= 28 {
		return pen, "breezy"
	}
	return pen, "light breeze"
}

func precipPenalty(prob, rateMMH float64, shortDesc string) (float64, string) {
	lower := strings.ToLower(shortDesc)
	if strings.Contains(lower, "thunder") || strings.Contains(lower, "t-storm") {
		return 65, "thunderstorms"
	}
	if rateMMH >= 2.5 {
		return 55, "heavy rain"
	}
	if rateMMH > 0.2 {
		return 40, "active precipitation"
	}
	if prob >= 60 {
		return 38, fmt.Sprintf("%.0f%% precip risk", prob)
	}
	if prob >= 30 {
		return 18, fmt.Sprintf("%.0f%% precip chance", prob)
	}
	if strings.Contains(lower, "rain") || strings.Contains(lower, "snow") || strings.Contains(lower, "sleet") || strings.Contains(lower, "shower") {
		if prob < 20 {
			return 22, strings.ToLower(shortDesc)
		}
	}
	if prob >= 15 {
		return 6, ""
	}
	return 0, ""
}

func isNearSameSolarNoon(t, now time.Time) bool {
	diff := t.Sub(now)
	if diff < 0 {
		diff = -diff
	}
	if diff > 18*time.Hour {
		return false
	}
	h := t.Local().Hour()
	return h >= 10 && h <= 16
}

func evaluateDaylight(p models.Period, ast *models.Astronomy) (daylight bool, golden bool) {
	if ast != nil && ast.Sunrise != nil && ast.Sunset != nil {
		loc := p.StartTime.Location()
		sr := ast.Sunrise.In(loc)
		ss := ast.Sunset.In(loc)
		// Align sunrise/sunset time-of-day to period's calendar date for multi-day hourly forecasts.
		srTOD := time.Date(p.StartTime.Year(), p.StartTime.Month(), p.StartTime.Day(), sr.Hour(), sr.Minute(), 0, 0, loc)
		ssTOD := time.Date(p.StartTime.Year(), p.StartTime.Month(), p.StartTime.Day(), ss.Hour(), ss.Minute(), 0, 0, loc)
		end := p.EndTime
		if end.IsZero() {
			end = p.StartTime.Add(time.Hour)
		}
		mid := p.StartTime.Add(end.Sub(p.StartTime) / 2)
		daylight = !mid.Before(srTOD) && mid.Before(ssTOD)

		if ast.GoldenHourMorningStart != nil && ast.GoldenHourMorningEnd != nil {
			gs := alignTOD(p.StartTime, ast.GoldenHourMorningStart.In(loc))
			ge := alignTOD(p.StartTime, ast.GoldenHourMorningEnd.In(loc))
			if end.After(gs) && p.StartTime.Before(ge) {
				golden = true
			}
		}
		if ast.GoldenHourEveningStart != nil && ast.GoldenHourEveningEnd != nil {
			gs := alignTOD(p.StartTime, ast.GoldenHourEveningStart.In(loc))
			ge := alignTOD(p.StartTime, ast.GoldenHourEveningEnd.In(loc))
			if end.After(gs) && p.StartTime.Before(ge) {
				golden = true
			}
		}
		return daylight, golden
	}
	return p.IsDaytime, false
}

func alignTOD(ref, tod time.Time) time.Time {
	return time.Date(ref.Year(), ref.Month(), ref.Day(), tod.Hour(), tod.Minute(), tod.Second(), 0, ref.Location())
}

func buildCandidateWindows(hours []scoredHour, aq *models.AirQuality, act models.ActivityType, units string) []models.OutdoorWindow {
	out := make([]models.OutdoorWindow, 0, len(hours))
	for i := 0; i < len(hours); i++ {
		h1 := hours[i]
		dur := 60 * time.Minute
		score := h1.score
		tempC := h1.period.TempC
		feelsC := h1.feelsLikeC
		windKPH := h1.period.WindKPH
		precipProb := h1.precipProb
		precipRate := h1.precipRate
		daylight := h1.daylight
		golden := h1.goldenHour
		hum := h1.period.HumidityPct
		gust := h1.gustKPH
		reasons := append([]string(nil), h1.reasons...)

		// Form a 90-minute window when next hour is contiguous and compatible.
		if i+1 < len(hours) {
			h2 := hours[i+1]
			gap := h2.period.StartTime.Sub(h1.period.StartTime)
			if gap > 0 && gap <= 65*time.Minute && math.Abs(h1.score-h2.score) <= 18 && h2.precipRate <= 0.2 {
				dur = 90 * time.Minute
				score = h1.score*0.6 + h2.score*0.4
				tempC = h1.period.TempC*0.67 + h2.period.TempC*0.33
				feelsC = h1.feelsLikeC*0.67 + h2.feelsLikeC*0.33
				windKPH = h1.period.WindKPH*0.67 + h2.period.WindKPH*0.33
				if h2.precipProb > precipProb {
					precipProb = h1.precipProb*0.67 + h2.precipProb*0.33
				}
				if h2.precipRate > precipRate {
					precipRate = h2.precipRate
				}
				daylight = h1.daylight && h2.daylight
				golden = h1.goldenHour || h2.goldenHour
			}
		}

		endTime := h1.period.StartTime.Add(dur)
		intScore := int(math.Round(score))
		w := models.OutdoorWindow{
			StartTime:       h1.period.StartTime,
			EndTime:         endTime,
			DurationMinutes: int(dur.Minutes()),
			Activity:        string(act),
			Score:           intScore,
			Rating:          scoreRating(intScore),
			TempC:           round1(tempC),
			TempF:           round1(tempC*9.0/5.0 + 32.0),
			FeelsLikeC:      round1(feelsC),
			FeelsLikeF:      round1(feelsC*9.0/5.0 + 32.0),
			WindKPH:         round1(windKPH),
			WindMPH:         round1(windKPH * 0.621371),
			HumidityPct:     hum,
			PrecipProb:      round1(precipProb),
			PrecipRateMMH:   round1(precipRate),
			IsDaylight:      daylight,
			IsGoldenHour:    golden,
			Reasons:         dedupeStrings(reasons),
		}
		if gust != nil {
			gk := round1(*gust)
			gm := round1(*gust * 0.621371)
			w.GustKPH = &gk
			w.GustMPH = &gm
		}
		if aq != nil {
			if aq.AQI != nil {
				aqi := *aq.AQI
				w.AQI = &aqi
			}
			if aq.UVIndex != nil && daylight {
				uv := *aq.UVIndex
				w.UVIndex = &uv
			}
		}
		w.Summary = FormatWindowSummary(w, units, true)
		out = append(out, w)
	}
	return out
}

func pickNonOverlapping(sorted []models.OutdoorWindow, limit int) []models.OutdoorWindow {
	selected := make([]models.OutdoorWindow, 0, limit)
	for _, cand := range sorted {
		overlaps := false
		for _, kept := range selected {
			if cand.StartTime.Before(kept.EndTime) && cand.EndTime.After(kept.StartTime) {
				overlaps = true
				break
			}
		}
		if !overlaps {
			selected = append(selected, cand)
			if len(selected) >= limit {
				break
			}
		}
	}
	return selected
}

func scoreRating(score int) string {
	switch {
	case score >= 85:
		return "Ideal"
	case score >= 70:
		return "Great"
	case score >= 55:
		return "Good"
	case score >= 40:
		return "Fair"
	default:
		return "Poor"
	}
}

// FormatWindowSummary builds a human-readable summary string such as:
// "Best window: 5:00–6:30 PM · 68°F, 6 mph, dry, AQI 28"
func FormatWindowSummary(w models.OutdoorWindow, units string, prefixBest bool) string {
	timeRange := formatWindowTimeRange(w.StartTime, w.EndTime)
	var metrics []string
	if units == "metric" {
		metrics = append(metrics, fmt.Sprintf("%.0f°C", math.Round(w.TempC)))
		metrics = append(metrics, fmt.Sprintf("%.0f km/h", math.Round(w.WindKPH)))
	} else {
		metrics = append(metrics, fmt.Sprintf("%.0f°F", math.Round(w.TempF)))
		metrics = append(metrics, fmt.Sprintf("%.0f mph", math.Round(w.WindMPH)))
	}
	if w.PrecipRateMMH > 0.2 {
		metrics = append(metrics, "wet")
	} else if w.PrecipProb >= 30 {
		metrics = append(metrics, fmt.Sprintf("%.0f%% precip", math.Round(w.PrecipProb)))
	} else {
		metrics = append(metrics, "dry")
	}
	if w.AQI != nil {
		metrics = append(metrics, fmt.Sprintf("AQI %d", *w.AQI))
	}
	core := fmt.Sprintf("%s · %s", timeRange, strings.Join(metrics, ", "))
	if prefixBest {
		if w.Score < 40 {
			return "No ideal window · best: " + core
		}
		return "Best window: " + core
	}
	return core
}

func formatWindowTimeRange(start, end time.Time) string {
	sLoc := start.Local()
	eLoc := end.Local()
	sMer := sLoc.Format("PM")
	eMer := eLoc.Format("PM")
	if sLoc.YearDay() == eLoc.YearDay() && sMer == eMer {
		return fmt.Sprintf("%s–%s", sLoc.Format("3:04"), eLoc.Format("3:04 PM"))
	}
	return fmt.Sprintf("%s–%s", sLoc.Format("3:04 PM"), eLoc.Format("3:04 PM"))
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
