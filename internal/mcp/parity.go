package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mwirges/wx/internal/airquality"
	"github.com/mwirges/wx/internal/astro"
	"github.com/mwirges/wx/internal/briefing"
	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/chase"
	"github.com/mwirges/wx/internal/config"
	"github.com/mwirges/wx/internal/flood"
	"github.com/mwirges/wx/internal/history"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/marine"
	"github.com/mwirges/wx/internal/models"
	"github.com/mwirges/wx/internal/nowcast"
	"github.com/mwirges/wx/internal/output"
	"github.com/mwirges/wx/internal/provider"
	"github.com/mwirges/wx/internal/tropics"
	"github.com/mwirges/wx/internal/window"
)

const (
	parityChase    = "chase"
	parityHistory  = "history"
	parityTropics  = "tropics"
	parityBriefing = "briefing"
	parityFlood    = "flood"
	parityMarine   = "marine"
	parityWindow   = "window"
)

type parityReq struct {
	kind     string
	loc      location.Location
	hasLoc   bool
	units    string
	hours    int
	days     int
	activity models.ActivityType
	provider string
	storm    string
	tornado  bool
	severe   bool
	afd      bool
	hwo      bool
	raw      bool
	radiusKM float64
	limit    int
	noCache  bool
}

// parityFunc replaces live parity tool fetches in tests.
type parityFunc func(ctx context.Context, req parityReq) (json.RawMessage, error)

type chaseArgs struct {
	Tornado bool `json:"tornado,omitempty" jsonschema:"If true, return only clusters with active tornado warnings."`
	Severe  bool `json:"severe,omitempty" jsonschema:"If true, filter to convective severe thunderstorm and tornado warnings."`
	NoCache bool `json:"no_cache,omitempty" jsonschema:"Bypass the local cache."`
}

type historyArgs struct {
	Location string `json:"location,omitempty" jsonschema:"Optional place. Omit, empty, or default uses the configured default. Otherwise a favorite, ZIP, City ST, or lat,lon."`
	Days     int    `json:"days,omitempty" jsonschema:"Past days to return (1-90). Default 7."`
	Units    string `json:"units,omitempty" jsonschema:"imperial or metric. Omit to use the configured units."`
	NoCache  bool   `json:"no_cache,omitempty" jsonschema:"Bypass the local cache."`
}

type tropicsArgs struct {
	Location string `json:"location,omitempty" jsonschema:"Optional reference place for storm proximity distance calculations."`
	Storm    string `json:"storm,omitempty" jsonschema:"Optional storm name, ID, or bin number filter (e.g. Polo or al062026)."`
	Units    string `json:"units,omitempty" jsonschema:"imperial or metric. Omit to use the configured units."`
	NoCache  bool   `json:"no_cache,omitempty" jsonschema:"Bypass the local cache."`
}

type locationsArgs struct{}

type briefingArgs struct {
	Location string `json:"location,omitempty" jsonschema:"Optional US place. Omit, empty, or default uses the configured default. Otherwise a favorite, ZIP, City ST, or lat,lon."`
	AFD      bool   `json:"afd,omitempty" jsonschema:"Fetch Area Forecast Discussion (default true when neither afd nor hwo is specified)."`
	HWO      bool   `json:"hwo,omitempty" jsonschema:"Fetch Hazardous Weather Outlook (default true when neither afd nor hwo is specified)."`
	Raw      bool   `json:"raw,omitempty" jsonschema:"Include full raw NWS text products."`
	NoCache  bool   `json:"no_cache,omitempty" jsonschema:"Bypass the local cache."`
}

type floodArgs struct {
	Location string  `json:"location,omitempty" jsonschema:"Optional US place. Omit, empty, or default uses the configured default."`
	RadiusKM float64 `json:"radius_km,omitempty" jsonschema:"Search radius in kilometers (default 80)."`
	Limit    int     `json:"limit,omitempty" jsonschema:"Maximum number of gauges to return (default 8)."`
	NoCache  bool    `json:"no_cache,omitempty" jsonschema:"Bypass the local cache."`
}

type marineArgs struct {
	Location string  `json:"location,omitempty" jsonschema:"Optional coastal or Great Lakes place. Omit, empty, or default uses the configured default."`
	RadiusKM float64 `json:"radius_km,omitempty" jsonschema:"Maximum station/buoy search distance in kilometers (default 150)."`
	NoCache  bool    `json:"no_cache,omitempty" jsonschema:"Bypass the local cache."`
}

type windowArgs struct {
	Location string `json:"location,omitempty" jsonschema:"Optional place. Omit, empty, or default uses the configured default."`
	Activity string `json:"activity,omitempty" jsonschema:"Outdoor activity profile: general, run, walk, golf, or bike. Default general."`
	Hours    int    `json:"hours,omitempty" jsonschema:"Upcoming hours to evaluate (1-48). Default 24."`
	Units    string `json:"units,omitempty" jsonschema:"imperial or metric. Omit to use the configured units."`
	Provider string `json:"provider,omitempty" jsonschema:"Optional weather provider override: nws or openmeteo."`
	NoCache  bool   `json:"no_cache,omitempty" jsonschema:"Bypass the local cache."`
}

func (s *Server) addParityTools() {
	const polite = " Be polite to NOAA and Nominatim: these calls share a small in-process cap. JSON over 256 KiB returns payload_too_large."
	sdkmcp.AddTool(s.mcp, &sdkmcp.Tool{
		Name:        "wx_chase",
		Description: "Nationwide NWS severe storm clusters ranked by severity, matching wx chase --list --json." + polite,
	}, s.wxChase)
	sdkmcp.AddTool(s.mcp, &sdkmcp.Tool{
		Name:        "wx_history",
		Description: "Historical daily weather observations and summary trends (1-90 days), matching wx history --json." + polite,
	}, s.wxHistory)
	sdkmcp.AddTool(s.mcp, &sdkmcp.Tool{
		Name:        "wx_tropics",
		Description: "NOAA National Hurricane Center active tropical cyclones and basin outlooks, matching wx tropics --json." + polite,
	}, s.wxTropics)
	sdkmcp.AddTool(s.mcp, &sdkmcp.Tool{
		Name:        "wx_locations",
		Description: "Configured default location, units, favorite location aliases, recent searches, and per-location overrides.",
	}, s.wxLocations)
	sdkmcp.AddTool(s.mcp, &sdkmcp.Tool{
		Name:        "wx_briefing",
		Description: "Local NWS WFO Area Forecast Discussion (AFD) and Hazardous Weather Outlook (HWO), matching wx briefing --json." + polite,
	}, s.wxBriefing)
	sdkmcp.AddTool(s.mcp, &sdkmcp.Tool{
		Name:        "wx_flood",
		Description: "Nearby NOAA NWPS river/flood gauges, observed stages, and forecast flood peaks, matching wx flood --json." + polite,
	}, s.wxFlood)
	sdkmcp.AddTool(s.mcp, &sdkmcp.Tool{
		Name:        "wx_marine",
		Description: "Nearest NOAA CO-OPS tide predictions and NDBC buoy marine observations, matching wx marine --json." + polite,
	}, s.wxMarine)
	sdkmcp.AddTool(s.mcp, &sdkmcp.Tool{
		Name:        "wx_window",
		Description: "Best upcoming 60-90 minute outdoor activity windows scored across hourly weather, nowcast, AQI/UV, and daylight, matching wx window --json." + polite,
	}, s.wxWindow)
}

func (s *Server) wxChase(ctx context.Context, _ *sdkmcp.CallToolRequest, in chaseArgs) (*sdkmcp.CallToolResult, any, error) {
	return s.finish(s.runParity(ctx, parityReq{
		kind:    parityChase,
		tornado: in.Tornado,
		severe:  in.Severe,
		noCache: in.NoCache,
	}, false, ""))
}

func (s *Server) wxHistory(ctx context.Context, _ *sdkmcp.CallToolRequest, in historyArgs) (*sdkmcp.CallToolResult, any, error) {
	days := in.Days
	if days == 0 {
		days = 7
	}
	if days < 1 || days > 90 {
		return s.finish(nil, fmt.Errorf("days must be between 1 and 90"))
	}
	return s.finish(s.runParity(ctx, parityReq{
		kind:    parityHistory,
		days:    days,
		units:   in.Units,
		noCache: in.NoCache,
	}, true, in.Location))
}

func (s *Server) wxTropics(ctx context.Context, _ *sdkmcp.CallToolRequest, in tropicsArgs) (*sdkmcp.CallToolResult, any, error) {
	return s.finish(s.runParity(ctx, parityReq{
		kind:    parityTropics,
		storm:   strings.TrimSpace(in.Storm),
		units:   in.Units,
		noCache: in.NoCache,
	}, false, in.Location))
}

type locationsSnapshot struct {
	DefaultLocation string                                `json:"default_location,omitempty"`
	Units           string                                `json:"units,omitempty"`
	Provider        string                                `json:"provider,omitempty"`
	Favorites       []config.LocationEntry                `json:"favorites"`
	RecentLocations []string                              `json:"recent_locations"`
	PerLocation     map[string]config.PerLocationSettings `json:"per_location,omitempty"`
}

func (s *Server) wxLocations(_ context.Context, _ *sdkmcp.CallToolRequest, _ locationsArgs) (*sdkmcp.CallToolResult, any, error) {
	cfg, err := config.Load()
	if err != nil {
		return s.finish(nil, fmt.Errorf("loading config: %w", err))
	}
	if cfg == nil {
		cfg = &config.Config{}
	}
	favs := cfg.Favorites
	if favs == nil {
		favs = []config.LocationEntry{}
	}
	recents := cfg.RecentLocations
	if recents == nil {
		recents = []string{}
	}
	snap := locationsSnapshot{
		DefaultLocation: cfg.DefaultLocation,
		Units:           cfg.Units,
		Provider:        cfg.Provider,
		Favorites:       favs,
		RecentLocations: recents,
		PerLocation:     cfg.PerLocation,
	}
	raw, err := mustJSON(snap)
	return s.finish(raw, err)
}

func (s *Server) wxBriefing(ctx context.Context, _ *sdkmcp.CallToolRequest, in briefingArgs) (*sdkmcp.CallToolResult, any, error) {
	return s.finish(s.runParity(ctx, parityReq{
		kind:    parityBriefing,
		afd:     in.AFD,
		hwo:     in.HWO,
		raw:     in.Raw,
		noCache: in.NoCache,
	}, true, in.Location))
}

func (s *Server) wxFlood(ctx context.Context, _ *sdkmcp.CallToolRequest, in floodArgs) (*sdkmcp.CallToolResult, any, error) {
	if in.RadiusKM < 0 || in.RadiusKM > 500 {
		return s.finish(nil, fmt.Errorf("radius_km must be between 0 and 500"))
	}
	if in.Limit < 0 || in.Limit > 50 {
		return s.finish(nil, fmt.Errorf("limit must be between 0 and 50"))
	}
	return s.finish(s.runParity(ctx, parityReq{
		kind:     parityFlood,
		radiusKM: in.RadiusKM,
		limit:    in.Limit,
		noCache:  in.NoCache,
	}, true, in.Location))
}

func (s *Server) wxMarine(ctx context.Context, _ *sdkmcp.CallToolRequest, in marineArgs) (*sdkmcp.CallToolResult, any, error) {
	if in.RadiusKM < 0 || in.RadiusKM > 1000 {
		return s.finish(nil, fmt.Errorf("radius_km must be between 0 and 1000"))
	}
	return s.finish(s.runParity(ctx, parityReq{
		kind:     parityMarine,
		radiusKM: in.RadiusKM,
		noCache:  in.NoCache,
	}, true, in.Location))
}

func (s *Server) wxWindow(ctx context.Context, _ *sdkmcp.CallToolRequest, in windowArgs) (*sdkmcp.CallToolResult, any, error) {
	act, err := window.NormalizeActivity(in.Activity)
	if err != nil {
		return s.finish(nil, err)
	}
	hours := in.Hours
	if hours == 0 {
		hours = 24
	}
	if hours < 1 || hours > 48 {
		return s.finish(nil, fmt.Errorf("hours must be between 1 and 48"))
	}
	return s.finish(s.runParity(ctx, parityReq{
		kind:     parityWindow,
		activity: act,
		hours:    hours,
		units:    in.Units,
		provider: strings.TrimSpace(in.Provider),
		noCache:  in.NoCache,
	}, true, in.Location))
}

func (s *Server) runParity(ctx context.Context, req parityReq, requireLocation bool, locArg string) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()

	cfg, err := config.Load()
	if err != nil || cfg == nil {
		cfg = &config.Config{}
	}
	var ch *cache.Cache
	if req.noCache {
		ch = cache.NewNoOp()
	} else {
		ch, err = cache.New()
		if err != nil {
			ch = cache.NewNoOp()
		}
	}

	if err := s.acquire(); err != nil {
		return nil, err
	}
	defer s.release()

	var query string
	if requireLocation || strings.TrimSpace(locArg) != "" || strings.TrimSpace(cfg.DefaultLocation) != "" {
		if strings.TrimSpace(locArg) != "" || requireLocation {
			loc, q, rerr := resolveToolLocation(ctx, cfg, locArg, ch)
			if rerr != nil {
				return nil, rerr
			}
			req.loc = loc
			req.hasLoc = true
			query = q
		}
	}

	if req.kind == parityHistory || req.kind == parityTropics || req.kind == parityWindow {
		u, uerr := normalizeUnits(cfg, req.units, query, locArg, req.loc.DisplayName)
		if uerr != nil {
			return nil, uerr
		}
		req.units = u
	}

	var raw json.RawMessage
	if s.parity != nil {
		raw, err = s.parity(ctx, req)
	} else {
		raw, err = liveParity(ctx, cfg, req, query, locArg, ch)
	}
	if err != nil {
		return nil, err
	}
	return capToolJSON(raw)
}

func liveParity(ctx context.Context, cfg *config.Config, req parityReq, query, locArg string, ch *cache.Cache) (json.RawMessage, error) {
	switch req.kind {
	case parityChase:
		payload, err := chase.FetchClusters(ctx, ch)
		if err != nil {
			return nil, fmt.Errorf("chase: %w", err)
		}
		if req.tornado || req.severe {
			filtered := make([]models.StormCluster, 0, len(payload.Clusters))
			for _, c := range payload.Clusters {
				if req.tornado && !clusterHasTornado(c) {
					continue
				}
				if req.severe && !clusterHasSevere(c) {
					continue
				}
				filtered = append(filtered, c)
			}
			payload.Clusters = filtered
			payload.TotalClusters = len(filtered)
		}
		var buf bytes.Buffer
		if err := output.RenderChaseTo(&buf, payload, output.ChaseOptions{ForceJSON: true}); err != nil {
			return nil, err
		}
		return json.RawMessage(buf.Bytes()), nil

	case parityHistory:
		hist, err := history.Fetch(ctx, req.loc.Lat, req.loc.Lon, req.days, ch)
		if err != nil {
			return nil, fmt.Errorf("fetch history: %w", err)
		}
		if req.loc.DisplayName != "" {
			hist.Location = req.loc.DisplayName
		}
		var buf bytes.Buffer
		if err := output.RenderHistoryTo(&buf, hist, output.HistoryOptions{ForceJSON: true, Units: req.units}); err != nil {
			return nil, err
		}
		return json.RawMessage(buf.Bytes()), nil

	case parityTropics:
		var locPtr *location.Location
		if req.hasLoc {
			l := req.loc
			locPtr = &l
		}
		cacheKey := "tropics:global"
		if locPtr != nil {
			cacheKey = fmt.Sprintf("tropics:%.4f,%.4f", locPtr.Lat, locPtr.Lon)
		}
		var report *models.TropicsReport
		var cached models.TropicsReport
		if ch.Get(cacheKey, &cached) {
			report = &cached
		} else {
			var err error
			report, err = tropics.NewClient(nil).FetchTropics(ctx, locPtr)
			if err != nil {
				return nil, fmt.Errorf("tropics: %w", err)
			}
			_ = ch.Set(cacheKey, report, 5*time.Minute)
		}
		if req.storm != "" {
			var matched []models.TropicalStorm
			for _, st := range report.Storms {
				if strings.EqualFold(st.Name, req.storm) || strings.EqualFold(st.ID, req.storm) || strings.EqualFold(st.BinNumber, req.storm) {
					matched = append(matched, st)
				}
			}
			if len(matched) == 0 {
				return nil, fmt.Errorf("no active storm matching %q found", req.storm)
			}
			report.Storms = matched
			report.TotalActive = len(matched)
		}
		locLabel := ""
		if locPtr != nil {
			locLabel = locPtr.DisplayName
		}
		payload := &models.TropicsPayload{Location: locLabel, Tropics: report}
		var buf bytes.Buffer
		if err := output.RenderTropicsTo(&buf, payload, output.TropicsOptions{ForceJSON: true, Units: req.units}); err != nil {
			return nil, err
		}
		return json.RawMessage(buf.Bytes()), nil

	case parityBriefing:
		if req.loc.CountryCode != "" && req.loc.CountryCode != "US" {
			return nil, fmt.Errorf("NWS WFO briefings are only available for US locations (detected: %s)", req.loc.CountryCode)
		}
		bOpts := briefing.Options{
			IncludeAFD: req.afd || !req.hwo,
			IncludeHWO: req.hwo || !req.afd,
			IncludeRaw: req.raw,
		}
		if req.afd && req.hwo {
			bOpts.IncludeAFD = true
			bOpts.IncludeHWO = true
		}
		payload, err := briefing.Fetch(ctx, req.loc.Lat, req.loc.Lon, req.loc.DisplayName, ch, bOpts)
		if err != nil {
			return nil, err
		}
		return mustJSON(payload)

	case parityFlood:
		if req.loc.CountryCode != "" && req.loc.CountryCode != "US" {
			return nil, fmt.Errorf("NOAA NWPS river/flood gauges are only available for US locations (detected: %s)", req.loc.CountryCode)
		}
		rep, err := flood.Fetch(ctx, req.loc.Lat, req.loc.Lon, req.loc.DisplayName, req.radiusKM, req.limit, ch)
		if err != nil {
			return nil, err
		}
		return mustJSON(rep)

	case parityMarine:
		rep, err := marine.Fetch(ctx, req.loc.Lat, req.loc.Lon, req.loc.DisplayName, req.radiusKM, ch)
		if err != nil {
			return nil, err
		}
		return mustJSON(rep)

	case parityWindow:
		pref := req.provider
		if pref == "" && cfg != nil {
			pref = cfg.GetEffectiveProvider(query, strings.TrimSpace(locArg), req.loc.DisplayName)
		}
		prov, err := provider.ForLocationWithPreference(req.loc, pref)
		if err != nil {
			return nil, err
		}
		allowFB := req.provider == ""
		var (
			wg     sync.WaitGroup
			fc     *models.Forecast
			fcErr  error
			cond   *models.CurrentConditions
			nc     *models.Nowcast
			aq     *models.AirQuality
			astRes *models.Astronomy
		)
		wg.Add(4)
		go func() {
			defer wg.Done()
			fc, fcErr = prov.Forecast(ctx, req.loc, true, ch)
			if fcErr != nil && allowFB {
				if fb, fbErr := provider.FallbackForLocation(req.loc, prov.Name()); fbErr == nil {
					fc, fcErr = fb.Forecast(ctx, req.loc, true, ch)
				}
			}
		}()
		go func() {
			defer wg.Done()
			cond, _ = prov.CurrentConditions(ctx, req.loc, ch)
		}()
		go func() {
			defer wg.Done()
			nc, _ = nowcast.Fetch(ctx, req.loc.Lat, req.loc.Lon, req.loc.DisplayName, ch)
		}()
		go func() {
			defer wg.Done()
			aq, _ = airquality.Fetch(ctx, req.loc.Lat, req.loc.Lon, ch)
		}()
		if req.loc.Lat != 0 || req.loc.Lon != 0 {
			astRes, _ = astro.Calculate(req.loc.Lat, req.loc.Lon, time.Now())
		}
		wg.Wait()
		if fcErr != nil {
			return nil, fmt.Errorf("hourly forecast: %w", fcErr)
		}
		if fc == nil || len(fc.Periods) == 0 {
			return nil, fmt.Errorf("no hourly forecast periods available")
		}
		periods := fc.Periods
		if req.hours > 0 && len(periods) > req.hours {
			periods = periods[:req.hours]
		}
		rep := window.Analyze(window.Input{
			Location:   req.loc.DisplayName,
			Latitude:   req.loc.Lat,
			Longitude:  req.loc.Lon,
			Hourly:     periods,
			Conditions: cond,
			Nowcast:    nc,
			AirQuality: aq,
			Astronomy:  astRes,
			Activity:   req.activity,
			Units:      req.units,
			Now:        time.Now(),
		})
		return mustJSON(rep)

	default:
		return nil, fmt.Errorf("unknown parity tool %q", req.kind)
	}
}

func clusterHasTornado(c models.StormCluster) bool {
	if strings.Contains(strings.ToLower(c.PrimaryHazard), "tornado") {
		return true
	}
	for k, n := range c.HazardsCount {
		if n > 0 && strings.Contains(strings.ToLower(k), "tornado") {
			return true
		}
	}
	for _, cell := range c.Cells {
		if strings.Contains(strings.ToLower(cell.Event), "tornado") {
			return true
		}
	}
	return false
}

func clusterHasSevere(c models.StormCluster) bool {
	if clusterHasTornado(c) {
		return true
	}
	lower := strings.ToLower(c.PrimaryHazard)
	if strings.Contains(lower, "severe") || strings.Contains(lower, "thunderstorm") {
		return true
	}
	for _, cell := range c.Cells {
		sev := strings.ToLower(cell.Severity)
		ev := strings.ToLower(cell.Event)
		if sev == "extreme" || sev == "severe" || strings.Contains(ev, "severe") {
			return true
		}
	}
	return false
}
