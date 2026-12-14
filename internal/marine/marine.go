// Package marine queries NOAA CO-OPS tide stations/predictions and NOAA NDBC
// latest buoy observations for coastal and Great Lakes locations.
package marine

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/models"
)

const (
	defaultCOOPSBase  = "https://api.tidesandcurrents.noaa.gov"
	defaultNDBCLatest = "https://www.ndbc.noaa.gov/data/latest_obs/latest_obs.txt"
	userAgent         = "wx/1.0 (github.com/mwirges/wx)"
	defaultMaxDistKM  = 150.0
	stationsCacheTTL  = 24 * time.Hour
	telemetryCacheTTL = 10 * time.Minute
	maxStationsBytes  = 12 << 20
	maxTelemetryBytes = 4 << 20
)

// Client queries NOAA CO-OPS and NDBC endpoints.
type Client struct {
	coopsBase  string
	ndbcLatest string
	httpClient *http.Client
}

// NewClient returns a marine Client. Empty URLs use official NOAA endpoints.
func NewClient(coopsBase, ndbcLatestURL string) *Client {
	if coopsBase == "" {
		coopsBase = defaultCOOPSBase
	}
	if ndbcLatestURL == "" {
		ndbcLatestURL = defaultNDBCLatest
	}
	return &Client{
		coopsBase:  strings.TrimRight(coopsBase, "/"),
		ndbcLatest: ndbcLatestURL,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

var defaultClient = NewClient("", "")

// Fetch retrieves nearest CO-OPS tide predictions and NDBC buoy observation.
func Fetch(ctx context.Context, lat, lon float64, locName string, maxDistKM float64, ch *cache.Cache) (*models.MarineReport, error) {
	return defaultClient.Fetch(ctx, lat, lon, locName, maxDistKM, ch)
}

type coopsStationList struct {
	Stations []coopsStation `json:"stations"`
}

type coopsStation struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	State string  `json:"state"`
	Lat   float64 `json:"lat"`
	Lng   float64 `json:"lng"`
}

type coopsPredictionsResp struct {
	Predictions []struct {
		T string `json:"t"`
		V string `json:"v"`
		H string `json:"type"`
	} `json:"predictions"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type coopsWaterLevelResp struct {
	Data []struct {
		V string `json:"v"`
	} `json:"data"`
}

// Fetch retrieves nearest CO-OPS tide predictions and NDBC buoy observation.
func (cl *Client) Fetch(ctx context.Context, lat, lon float64, locName string, maxDistKM float64, ch *cache.Cache) (*models.MarineReport, error) {
	if maxDistKM <= 0 {
		maxDistKM = defaultMaxDistKM
	}

	var (
		wg      sync.WaitGroup
		tideRes *models.TideStation
		tideErr error
		buoyRes *models.BuoyObservation
		buoyErr error
	)

	wg.Add(2)
	go func() {
		defer wg.Done()
		tideRes, tideErr = cl.fetchNearestTide(ctx, lat, lon, maxDistKM, ch)
	}()
	go func() {
		defer wg.Done()
		buoyRes, buoyErr = cl.fetchNearestBuoy(ctx, lat, lon, maxDistKM, ch)
	}()
	wg.Wait()

	if tideErr != nil && buoyErr != nil {
		return nil, fmt.Errorf("marine: CO-OPS and NDBC unavailable (tides: %v; buoy: %v)", tideErr, buoyErr)
	}

	rep := &models.MarineReport{
		Location:      locName,
		Latitude:      lat,
		Longitude:     lon,
		MaxDistanceKM: maxDistKM,
		TideStation:   tideRes,
		Buoy:          buoyRes,
		FetchedAt:     time.Now().UTC(),
	}
	if tideErr != nil {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("CO-OPS tides unavailable: %v", tideErr))
	}
	if buoyErr != nil {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("NDBC buoy unavailable: %v", buoyErr))
	}

	if rep.TideStation == nil && rep.Buoy == nil {
		rep.Inland = true
		rep.Message = fmt.Sprintf("No NOAA CO-OPS tide stations or NDBC buoys within %.0f km (location appears inland).", maxDistKM)
	}

	return rep, nil
}

func (cl *Client) fetchNearestTide(ctx context.Context, lat, lon, maxDistKM float64, ch *cache.Cache) (*models.TideStation, error) {
	stations, err := cl.fetchCOOPSStations(ctx, ch)
	if err != nil {
		return nil, err
	}

	var best *coopsStation
	bestDist := math.MaxFloat64
	for i := range stations {
		st := &stations[i]
		if st.ID == "" || (st.Lat == 0 && st.Lng == 0) {
			continue
		}
		d := haversineKM(lat, lon, st.Lat, st.Lng)
		if d <= maxDistKM && d < bestDist {
			bestDist = d
			best = st
		}
	}
	if best == nil {
		return nil, nil
	}

	cacheKey := fmt.Sprintf("marine:tide:%s", best.ID)
	var cached models.TideStation
	if ch != nil && ch.Get(cacheKey, &cached) {
		cached.DistanceKM = round1(bestDist)
		cached.DistanceMI = round1(bestDist * 0.621371)
		return &cached, nil
	}

	now := time.Now()
	beginDate := now.Format("20060102")
	endDate := now.Add(24 * time.Hour).Format("20060102")
	predURL := fmt.Sprintf(
		"%s/api/prod/datagetter?begin_date=%s&end_date=%s&station=%s&product=predictions&datum=MLLW&time_zone=lst_ldt&interval=hilo&units=english&format=json",
		cl.coopsBase, beginDate, endDate, best.ID,
	)

	var predResp coopsPredictionsResp
	if err := cl.getJSON(ctx, predURL, maxTelemetryBytes, &predResp); err != nil {
		return nil, err
	}
	if predResp.Error != nil && predResp.Error.Message != "" {
		return nil, fmt.Errorf("co-ops: %s", predResp.Error.Message)
	}

	ts := &models.TideStation{
		ID:         best.ID,
		Name:       best.Name,
		State:      best.State,
		Latitude:   best.Lat,
		Longitude:  best.Lng,
		DistanceKM: round1(bestDist),
		DistanceMI: round1(bestDist * 0.621371),
		Datum:      "MLLW",
	}

	for _, p := range predResp.Predictions {
		hft, err := strconv.ParseFloat(strings.TrimSpace(p.V), 64)
		if err != nil {
			continue
		}
		typ := "High"
		if strings.EqualFold(strings.TrimSpace(p.H), "L") {
			typ = "Low"
		}
		ev := models.TideEvent{
			Time:     p.T,
			Type:     typ,
			HeightFT: round2(hft),
			HeightM:  round2(hft * 0.3048),
		}
		if parsed, err := time.ParseInLocation("2006-01-02 15:04", p.T, time.Local); err == nil {
			ev.ParsedAt = parsed
		}
		ts.Predictions = append(ts.Predictions, ev)
	}

	// Best-effort latest observed water level.
	wlURL := fmt.Sprintf(
		"%s/api/prod/datagetter?date=latest&station=%s&product=water_level&datum=MLLW&time_zone=gmt&units=english&format=json",
		cl.coopsBase, best.ID,
	)
	var wlResp coopsWaterLevelResp
	if err := cl.getJSON(ctx, wlURL, maxTelemetryBytes, &wlResp); err == nil && len(wlResp.Data) > 0 {
		if v, err := strconv.ParseFloat(strings.TrimSpace(wlResp.Data[len(wlResp.Data)-1].V), 64); err == nil {
			ft := round2(v)
			m := round2(v * 0.3048)
			ts.WaterLevelFT = &ft
			ts.WaterLevelM = &m
		}
	}

	if ch != nil {
		_ = ch.Set(cacheKey, ts, telemetryCacheTTL)
	}
	return ts, nil
}

func (cl *Client) fetchCOOPSStations(ctx context.Context, ch *cache.Cache) ([]coopsStation, error) {
	const cacheKey = "marine:coops_stations:v1"
	var cached []coopsStation
	if ch != nil && ch.Get(cacheKey, &cached) && len(cached) > 0 {
		return cached, nil
	}

	url := fmt.Sprintf("%s/mdapi/prod/webapi/stations.json?type=tidepredictions", cl.coopsBase)
	var list coopsStationList
	if err := cl.getJSON(ctx, url, maxStationsBytes, &list); err != nil {
		return nil, err
	}
	if ch != nil && len(list.Stations) > 0 {
		_ = ch.Set(cacheKey, list.Stations, stationsCacheTTL)
	}
	return list.Stations, nil
}

func (cl *Client) fetchNearestBuoy(ctx context.Context, lat, lon, maxDistKM float64, ch *cache.Cache) (*models.BuoyObservation, error) {
	var body string
	const cacheKey = "marine:ndbc_latest:v1"
	if ch != nil {
		var cached string
		if ch.Get(cacheKey, &cached) && cached != "" {
			body = cached
		}
	}
	if body == "" {
		raw, err := cl.getText(ctx, cl.ndbcLatest, maxTelemetryBytes)
		if err != nil {
			return nil, err
		}
		body = raw
		if ch != nil {
			_ = ch.Set(cacheKey, body, telemetryCacheTTL)
		}
	}

	return ParseNearestNDBCObs(body, lat, lon, maxDistKM), nil
}

// ParseNearestNDBCObs parses NDBC latest_obs.txt and returns the nearest buoy
// within maxDistKM, or nil if none match.
func ParseNearestNDBCObs(text string, lat, lon, maxDistKM float64) *models.BuoyObservation {
	scanner := bufio.NewScanner(strings.NewReader(text))
	colIdx := map[string]int{}
	var best *models.BuoyObservation
	bestDist := math.MaxFloat64

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			header := strings.TrimPrefix(line, "#")
			fields := strings.Fields(header)
			if len(fields) >= 3 && (fields[0] == "STN" || fields[0] == "STATION") {
				colIdx = make(map[string]int, len(fields))
				for i, f := range fields {
					colIdx[strings.ToUpper(f)] = i
				}
			}
			continue
		}
		if len(colIdx) == 0 {
			continue
		}
		fields := strings.Fields(line)
		stn := fieldAt(fields, colIdx, "STN")
		if stn == "" {
			stn = fieldAt(fields, colIdx, "STATION")
		}
		bLat, okLat := parseNDBCFloat(fieldAt(fields, colIdx, "LAT"))
		bLon, okLon := parseNDBCFloat(fieldAt(fields, colIdx, "LON"))
		if stn == "" || !okLat || !okLon {
			continue
		}
		dist := haversineKM(lat, lon, bLat, bLon)
		if dist > maxDistKM || dist >= bestDist {
			continue
		}

		obs := &models.BuoyObservation{
			StationID:  stn,
			Latitude:   bLat,
			Longitude:  bLon,
			DistanceKM: round1(dist),
			DistanceMI: round1(dist * 0.621371),
			ObservedAt: parseNDBCTime(fields, colIdx),
		}
		if v, ok := parseNDBCFloat(fieldAt(fields, colIdx, "WDIR")); ok {
			obs.WindDirDeg = &v
		}
		if v, ok := parseNDBCFloat(fieldAt(fields, colIdx, "WSPD")); ok {
			kph := round1(v * 3.6)
			mph := round1(v * 2.23694)
			kts := round1(v * 1.94384)
			obs.WindSpeedKPH = &kph
			obs.WindSpeedMPH = &mph
			obs.WindSpeedKts = &kts
		}
		if v, ok := parseNDBCFloat(fieldAt(fields, colIdx, "GST")); ok {
			kph := round1(v * 3.6)
			mph := round1(v * 2.23694)
			kts := round1(v * 1.94384)
			obs.WindGustKPH = &kph
			obs.WindGustMPH = &mph
			obs.WindGustKts = &kts
		}
		if v, ok := parseNDBCFloat(fieldAt(fields, colIdx, "WVHT")); ok {
			m := round2(v)
			ft := round1(v * 3.28084)
			obs.WaveHeightM = &m
			obs.WaveHeightFT = &ft
		}
		if v, ok := parseNDBCFloat(fieldAt(fields, colIdx, "DPD")); ok {
			obs.DominantPeriodSec = &v
		}
		if v, ok := parseNDBCFloat(fieldAt(fields, colIdx, "APD")); ok {
			obs.AveragePeriodSec = &v
		}
		if v, ok := parseNDBCFloat(fieldAt(fields, colIdx, "MWD")); ok {
			obs.MeanWaveDirDeg = &v
		}
		if v, ok := parseNDBCFloat(fieldAt(fields, colIdx, "PRES")); ok {
			obs.PressureHPA = &v
		}
		if v, ok := parseNDBCFloat(fieldAt(fields, colIdx, "ATMP")); ok {
			c := round1(v)
			f := round1(v*9.0/5.0 + 32.0)
			obs.AirTempC = &c
			obs.AirTempF = &f
		}
		if v, ok := parseNDBCFloat(fieldAt(fields, colIdx, "WTMP")); ok {
			c := round1(v)
			f := round1(v*9.0/5.0 + 32.0)
			obs.WaterTempC = &c
			obs.WaterTempF = &f
		}
		if v, ok := parseNDBCFloat(fieldAt(fields, colIdx, "VIS")); ok {
			obs.VisibilityNMI = &v
		}

		bestDist = dist
		best = obs
	}
	return best
}

func fieldAt(fields []string, colIdx map[string]int, key string) string {
	idx, ok := colIdx[key]
	if !ok || idx < 0 || idx >= len(fields) {
		return ""
	}
	return fields[idx]
}

func parseNDBCFloat(raw string) (float64, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.EqualFold(raw, "MM") || raw == "999" || raw == "99.0" || raw == "999.0" {
		return 0, false
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func parseNDBCTime(fields []string, colIdx map[string]int) time.Time {
	yr, _ := strconv.Atoi(fieldAt(fields, colIdx, "YYYY"))
	mo, _ := strconv.Atoi(fieldAt(fields, colIdx, "MM"))
	dy, _ := strconv.Atoi(fieldAt(fields, colIdx, "DD"))
	hr, _ := strconv.Atoi(fieldAt(fields, colIdx, "HH"))
	mn, _ := strconv.Atoi(fieldAt(fields, colIdx, "MM"))
	// If header has duplicate "MM" (month vs minute), handle by position: YYYY MM DD hh mm
	if idxYr, ok := colIdx["YYYY"]; ok && idxYr+4 < len(fields) {
		mo, _ = strconv.Atoi(fields[idxYr+1])
		dy, _ = strconv.Atoi(fields[idxYr+2])
		hr, _ = strconv.Atoi(fields[idxYr+3])
		mn, _ = strconv.Atoi(fields[idxYr+4])
	}
	if yr == 0 || mo == 0 || dy == 0 {
		return time.Time{}
	}
	return time.Date(yr, time.Month(mo), dy, hr, mn, 0, 0, time.UTC)
}

func (cl *Client) getJSON(ctx context.Context, url string, maxBytes int64, v any) error {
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

	limited := io.LimitReader(resp.Body, maxBytes)
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(limited, 512))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(limited).Decode(v)
}

func (cl *Client) getText(ctx context.Context, url string, maxBytes int64) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := cl.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, maxBytes)
	b, err := io.ReadAll(limited)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	if err != nil {
		return "", err
	}
	return string(b), nil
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

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
