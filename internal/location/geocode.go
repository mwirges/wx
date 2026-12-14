package location

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// locationHTTPClient is shared by Nominatim and ipgeo requests with a bounded timeout.
var locationHTTPClient = &http.Client{Timeout: 10 * time.Second}

// HTTPClient returns the shared timeout-bounded location HTTP client (used by TLS posture tests).
func HTTPClient() *http.Client { return locationHTTPClient }

// nominatimDo dials Nominatim. Production uses locationHTTPClient.
// Tests replace it to prove invalid coordinates never leave the process.
var nominatimDo = locationHTTPClient.Do

const geocodeTTL = 24 * time.Hour

type nominatimResult struct {
	Lat         string `json:"lat"`
	Lon         string `json:"lon"`
	DisplayName string `json:"display_name"`
	Address     struct {
		City        string `json:"city"`
		Town        string `json:"town"`
		Village     string `json:"village"`
		Hamlet      string `json:"hamlet"`
		Suburb      string `json:"suburb"`
		County      string `json:"county"`
		State       string `json:"state"`
		PostCode    string `json:"postcode"`
		Country     string `json:"country"`
		CountryCode string `json:"country_code"` // lowercase "us"
	} `json:"address"`
}

func resolveByZip(ctx context.Context, zip string, c Cacher) (Location, error) {
	cacheKey := "geocode:zip:" + zip

	var loc Location
	if c.Get(cacheKey, &loc) {
		return loc, nil
	}

	params := url.Values{
		"format":         {"json"},
		"postalcode":     {zip},
		"countrycodes":   {"us"},
		"addressdetails": {"1"},
		"limit":          {"1"},
	}

	results, err := nominatimSearch(ctx, params)
	if err != nil {
		return Location{}, fmt.Errorf("location: geocode zip %q: %w", zip, err)
	}
	if len(results) == 0 {
		return Location{}, fmt.Errorf("location: zip code %q not found", zip)
	}

	loc, err = resultToLocation(results[0])
	if err != nil {
		return Location{}, fmt.Errorf("location: geocode zip %q: %w", zip, err)
	}
	if loc.DisplayName == "" {
		loc.DisplayName = zip
	}

	_ = c.Set(cacheKey, loc, geocodeTTL)
	return loc, nil
}

func resolveByCityState(ctx context.Context, query string, c Cacher) (Location, error) {
	normalized := strings.ToLower(strings.TrimSpace(query))
	cacheKey := "geocode:city:" + normalized

	var loc Location
	if c.Get(cacheKey, &loc) {
		return loc, nil
	}

	params := url.Values{
		"format":         {"json"},
		"q":              {query},
		"addressdetails": {"1"},
		"limit":          {"1"},
	}

	results, err := nominatimSearch(ctx, params)
	if err != nil {
		return Location{}, fmt.Errorf("location: geocode %q: %w", query, err)
	}
	if len(results) == 0 {
		return Location{}, fmt.Errorf("location: %q not found", query)
	}

	loc, err = resultToLocation(results[0])
	if err != nil {
		return Location{}, fmt.Errorf("location: geocode %q: %w", query, err)
	}
	if loc.DisplayName == "" {
		loc.DisplayName = query
	}

	_ = c.Set(cacheKey, loc, geocodeTTL)
	return loc, nil
}

func nominatimSearch(ctx context.Context, params url.Values) ([]nominatimResult, error) {
	reqURL := "https://nominatim.openstreetmap.org/search?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", "wx/1.0 (github.com/mwirges/wx)")
	req.Header.Set("Accept", "application/json")

	body, err := readRetry(ctx, nominatimDo, req)
	if err != nil {
		return nil, err
	}
	var results []nominatimResult
	if err := json.Unmarshal(body, &results); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	return results, nil
}

func resultToLocation(r nominatimResult) (Location, error) {
	lat, err := strconv.ParseFloat(strings.TrimSpace(r.Lat), 64)
	if err != nil {
		return Location{}, fmt.Errorf("invalid latitude %q: %w", r.Lat, err)
	}
	lon, err := strconv.ParseFloat(strings.TrimSpace(r.Lon), 64)
	if err != nil {
		return Location{}, fmt.Errorf("invalid longitude %q: %w", r.Lon, err)
	}
	if !validLatLon(lat, lon) {
		return Location{}, fmt.Errorf("coordinates out of range: %v, %v", lat, lon)
	}

	city := r.Address.City
	if city == "" {
		city = r.Address.Town
	}
	if city == "" {
		city = r.Address.Village
	}
	if city == "" {
		city = r.Address.Hamlet
	}
	if city == "" {
		city = r.Address.Suburb
	}
	if city == "" {
		city = r.Address.County
	}

	display := city
	if r.Address.State != "" {
		if display != "" {
			display += ", " + r.Address.State
		} else {
			display = r.Address.State
		}
	} else if r.Address.Country != "" {
		if display != "" {
			display += ", " + r.Address.Country
		} else {
			display = r.Address.Country
		}
	}

	return Location{
		Lat:         lat,
		Lon:         lon,
		DisplayName: display,
		CountryCode: strings.ToUpper(r.Address.CountryCode),
		City:        city,
		State:       r.Address.State,
	}, nil
}
