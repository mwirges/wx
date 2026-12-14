// Package flood queries NOAA's National Water Prediction Service (NWPS) API
// for nearby river/flood gauges, observed stages, forecast peaks, and flood categories.
package flood

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/models"
)

const (
	defaultBaseURL = "https://api.water.noaa.gov"
	userAgent      = "wx/1.0 (github.com/mwirges/wx)"
	maxBodyBytes   = 4 << 20
	cacheTTL       = 10 * time.Minute
	defaultRadius  = 80.0 // km
	defaultLimit   = 8
)

// Client queries NOAA NWPS endpoints.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// NewClient returns a flood Client. Empty baseURL uses api.water.noaa.gov.
func NewClient(baseURL string) *Client {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

var defaultClient = NewClient("")

// Fetch retrieves nearby NOAA NWPS river gauges around lat/lon.
func Fetch(ctx context.Context, lat, lon float64, locName string, radiusKM float64, limit int, ch *cache.Cache) (*models.FloodReport, error) {
	return defaultClient.Fetch(ctx, lat, lon, locName, radiusKM, limit, ch)
}

type nwpsGaugesResp struct {
	Gauges []nwpsGauge `json:"gauges"`
}

type nwpsGauge struct {
	LID       string  `json:"lid"`
	USGSID    string  `json:"usgsId"`
	Name      string  `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	State     struct {
		Abbreviation string `json:"abbreviation"`
		Name         string `json:"name"`
	} `json:"state"`
	Status struct {
		Observed nwpsReading `json:"observed"`
		Forecast nwpsReading `json:"forecast"`
	} `json:"status"`
	Flood struct {
		StageUnits string `json:"stageUnits"`
		Categories struct {
			Action   nwpsThreshold `json:"action"`
			Minor    nwpsThreshold `json:"minor"`
			Moderate nwpsThreshold `json:"moderate"`
			Major    nwpsThreshold `json:"major"`
		} `json:"categories"`
	} `json:"flood"`
}

type nwpsReading struct {
	Primary       *float64 `json:"primary"`
	PrimaryUnit   string   `json:"primaryUnit"`
	Secondary     *float64 `json:"secondary"`
	SecondaryUnit string   `json:"secondaryUnit"`
	FloodCategory string   `json:"floodCategory"`
	ValidTime     string   `json:"validTime"`
}

type nwpsThreshold struct {
	Stage *float64 `json:"stage"`
	Flow  *float64 `json:"flow"`
}

type nwpsStageflowResp struct {
	Forecast struct {
		PrimaryUnits   string `json:"primaryUnits"`
		SecondaryUnits string `json:"secondaryUnits"`
		Data           []struct {
			ValidTime string   `json:"validTime"`
			Primary   *float64 `json:"primary"`
			Secondary *float64 `json:"secondary"`
		} `json:"data"`
	} `json:"forecast"`
}

// Fetch retrieves nearby NOAA NWPS river gauges around lat/lon.
func (cl *Client) Fetch(ctx context.Context, lat, lon float64, locName string, radiusKM float64, limit int, ch *cache.Cache) (*models.FloodReport, error) {
	if radiusKM <= 0 {
		radiusKM = defaultRadius
	}
	if limit <= 0 {
		limit = defaultLimit
	}

	cacheKey := fmt.Sprintf("flood:%.4f,%.4f:%.0f:%d", lat, lon, radiusKM, limit)
	var cached models.FloodReport
	if ch != nil && ch.Get(cacheKey, &cached) {
		return &cached, nil
	}

	dLat := radiusKM / 111.0
	cosLat := math.Cos(lat * math.Pi / 180.0)
	if cosLat < 0.2 {
		cosLat = 0.2
	}
	dLon := radiusKM / (111.0 * cosLat)

	minLon := clampLon(lon - dLon)
	maxLon := clampLon(lon + dLon)
	minLat := clampLat(lat - dLat)
	maxLat := clampLat(lat + dLat)

	url := fmt.Sprintf(
		"%s/nwps/v1/gauges?bbox.xmin=%.4f&bbox.ymin=%.4f&bbox.xmax=%.4f&bbox.ymax=%.4f&srid=EPSG_4326",
		cl.baseURL, minLon, minLat, maxLon, maxLat,
	)

	var raw nwpsGaugesResp
	if err := cl.getJSON(ctx, url, &raw); err != nil {
		return nil, fmt.Errorf("flood: gauges lookup: %w", err)
	}

	gauges := make([]models.FloodGauge, 0, len(raw.Gauges))
	for _, g := range raw.Gauges {
		if g.LID == "" {
			continue
		}
		distKM := haversineKM(lat, lon, g.Latitude, g.Longitude)
		if distKM > radiusKM {
			continue
		}
		fg := convertGauge(g, distKM)
		gauges = append(gauges, fg)
	}

	sort.SliceStable(gauges, func(i, j int) bool {
		if gauges[i].DistanceKM != gauges[j].DistanceKM {
			return gauges[i].DistanceKM < gauges[j].DistanceKM
		}
		return gauges[i].ID < gauges[j].ID
	})
	if len(gauges) > limit {
		gauges = gauges[:limit]
	}

	// Enrich top up-to-5 gauges with forecast stageflow peaks concurrently.
	enrichCount := len(gauges)
	if enrichCount > 5 {
		enrichCount = 5
	}
	var wg sync.WaitGroup
	for i := 0; i < enrichCount; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			cl.enrichStageflow(ctx, &gauges[idx])
		}(i)
	}
	wg.Wait()

	highest := "None"
	for _, g := range gauges {
		if categoryRank(g.ObservedCategory) > categoryRank(highest) {
			highest = g.ObservedCategory
		}
		if categoryRank(g.ForecastCategory) > categoryRank(highest) {
			highest = g.ForecastCategory
		}
	}

	rep := &models.FloodReport{
		Location:        locName,
		Latitude:        lat,
		Longitude:       lon,
		RadiusKM:        radiusKM,
		FetchedAt:       time.Now().UTC(),
		HighestCategory: highest,
		Gauges:          gauges,
	}
	if ch != nil {
		_ = ch.Set(cacheKey, rep, cacheTTL)
	}
	return rep, nil
}

func convertGauge(g nwpsGauge, distKM float64) models.FloodGauge {
	th := models.FloodThresholds{
		StageUnit: g.Flood.StageUnits,
		Action:    validValue(g.Flood.Categories.Action.Stage),
		Minor:     validValue(g.Flood.Categories.Minor.Stage),
		Moderate:  validValue(g.Flood.Categories.Moderate.Stage),
		Major:     validValue(g.Flood.Categories.Major.Stage),
	}

	fg := models.FloodGauge{
		ID:                   g.LID,
		USGSID:               g.USGSID,
		Name:                 g.Name,
		State:                g.State.Abbreviation,
		Latitude:             g.Latitude,
		Longitude:            g.Longitude,
		DistanceKM:           math.Round(distKM*10) / 10,
		DistanceMI:           math.Round(distKM*0.621371*10) / 10,
		ObservedStage:        validValue(g.Status.Observed.Primary),
		ObservedStageUnit:    g.Status.Observed.PrimaryUnit,
		ObservedFlow:         validValue(g.Status.Observed.Secondary),
		ObservedFlowUnit:     g.Status.Observed.SecondaryUnit,
		ObservedAt:           parseValidTime(g.Status.Observed.ValidTime),
		ObservedCategory:     normalizeCategory(g.Status.Observed.FloodCategory, validValue(g.Status.Observed.Primary), th),
		ForecastPeakStage:    validValue(g.Status.Forecast.Primary),
		ForecastPeakUnit:     g.Status.Forecast.PrimaryUnit,
		ForecastPeakFlow:     validValue(g.Status.Forecast.Secondary),
		ForecastPeakFlowUnit: g.Status.Forecast.SecondaryUnit,
		ForecastPeakTime:     parseValidTime(g.Status.Forecast.ValidTime),
		ForecastCategory:     normalizeCategory(g.Status.Forecast.FloodCategory, validValue(g.Status.Forecast.Primary), th),
		Thresholds:           th,
	}
	return fg
}

func (cl *Client) enrichStageflow(ctx context.Context, g *models.FloodGauge) {
	url := fmt.Sprintf("%s/nwps/v1/gauges/%s/stageflow", cl.baseURL, g.ID)
	var sf nwpsStageflowResp
	if err := cl.getJSON(ctx, url, &sf); err != nil {
		return
	}
	if len(sf.Forecast.Data) == 0 {
		return
	}
	var bestStage *float64
	var bestFlow *float64
	var bestTime *time.Time
	for _, pt := range sf.Forecast.Data {
		st := validValue(pt.Primary)
		if st == nil {
			continue
		}
		if bestStage == nil || *st > *bestStage {
			v := *st
			bestStage = &v
			bestFlow = validValue(pt.Secondary)
			bestTime = parseValidTime(pt.ValidTime)
		}
	}
	if bestStage != nil {
		g.ForecastPeakStage = bestStage
		if sf.Forecast.PrimaryUnits != "" {
			g.ForecastPeakUnit = sf.Forecast.PrimaryUnits
		}
		if bestFlow != nil {
			g.ForecastPeakFlow = bestFlow
			if sf.Forecast.SecondaryUnits != "" {
				g.ForecastPeakFlowUnit = sf.Forecast.SecondaryUnits
			}
		}
		if bestTime != nil {
			g.ForecastPeakTime = bestTime
		}
		g.ForecastCategory = classifyStage(*bestStage, g.Thresholds)
	}
}

func (cl *Client) getJSON(ctx context.Context, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := cl.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, maxBodyBytes)
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(limited, 512))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(limited).Decode(v)
}

func validValue(v *float64) *float64 {
	if v == nil || *v <= -900 || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return nil
	}
	out := *v
	return &out
}

func parseValidTime(raw string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "0001-") {
		return nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil
	}
	return &t
}

func normalizeCategory(raw string, stage *float64, th models.FloodThresholds) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "major":
		return "Major"
	case "moderate":
		return "Moderate"
	case "minor":
		return "Minor"
	case "action":
		return "Action"
	case "no_flooding", "none":
		return "None"
	default:
		if stage != nil {
			return classifyStage(*stage, th)
		}
		return "None"
	}
}

func classifyStage(stage float64, th models.FloodThresholds) string {
	if th.Major != nil && stage >= *th.Major {
		return "Major"
	}
	if th.Moderate != nil && stage >= *th.Moderate {
		return "Moderate"
	}
	if th.Minor != nil && stage >= *th.Minor {
		return "Minor"
	}
	if th.Action != nil && stage >= *th.Action {
		return "Action"
	}
	return "None"
}

func categoryRank(cat string) int {
	switch cat {
	case "Major":
		return 4
	case "Moderate":
		return 3
	case "Minor":
		return 2
	case "Action":
		return 1
	default:
		return 0
	}
}

func haversineKM(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	dLat := (lat2 - lat1) * math.Pi / 180.0
	dLon := (lon2 - lon1) * math.Pi / 180.0
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*math.Pi/180.0)*math.Cos(lat2*math.Pi/180.0)*
			math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

func clampLat(lat float64) float64 {
	if lat < -90 {
		return -90
	}
	if lat > 90 {
		return 90
	}
	return lat
}

func clampLon(lon float64) float64 {
	if lon < -180 {
		return -180
	}
	if lon > 180 {
		return 180
	}
	return lon
}
