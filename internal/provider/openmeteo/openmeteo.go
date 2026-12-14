package openmeteo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/provider"
)

const defaultBaseURL = "https://api.open-meteo.com"

// Provider implements provider.WeatherProvider using the Open-Meteo API.
// Open-Meteo is free, keyless, and provides global coverage for coordinates worldwide.
type Provider struct {
	client   *http.Client
	baseURL  string
	attempts int
	backoff  func(retry int) time.Duration
}

// New returns a new Open-Meteo Provider with production endpoints.
func New() *Provider {
	return NewWithBaseURL(defaultBaseURL)
}

// NewWithBaseURL returns a new Provider pointing to a custom base URL (useful for tests).
func NewWithBaseURL(baseURL string) *Provider {
	return &Provider{
		client: &http.Client{
			Timeout: 15 * time.Second,
		},
		baseURL:  baseURL,
		attempts: 3,
		backoff:  defaultBackoff,
	}
}

func defaultBackoff(retry int) time.Duration {
	d := 50 * time.Millisecond << retry
	if d > 400*time.Millisecond {
		d = 400 * time.Millisecond
	}
	return d
}

func retryStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusInternalServerError,
		http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func (p *Provider) getJSON(ctx context.Context, reqURL string, dst any) error {
	attempts := p.attempts
	if attempts < 1 {
		attempts = 3
	}
	back := p.backoff
	if back == nil {
		back = defaultBackoff
	}

	var lastErr error
	for i := 0; i < attempts; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if i > 0 {
			d := back(i - 1)
			if d > 0 {
				t := time.NewTimer(d)
				select {
				case <-ctx.Done():
					t.Stop()
					return ctx.Err()
				case <-t.C:
				}
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			return fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("User-Agent", "wx/1.0 (github.com/mwirges/wx)")
		req.Header.Set("Accept", "application/json")

		resp, err := p.client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			lastErr = err
			continue
		}

		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			snippet := string(body)
			if len(snippet) > 1024 {
				snippet = snippet[:1024]
			}
			lastErr = fmt.Errorf("HTTP %d: %s", resp.StatusCode, snippet)
			if !retryStatus(resp.StatusCode) {
				return lastErr
			}
			continue
		}
		if readErr != nil {
			lastErr = fmt.Errorf("read body: %w", readErr)
			continue
		}
		if err := json.Unmarshal(body, dst); err != nil {
			return fmt.Errorf("decode: %w", err)
		}
		return nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("request failed")
	}
	return lastErr
}

// init registers Open-Meteo as the global fallback provider.
func init() {
	provider.RegisterWithPriority(New(), provider.PriorityFallback)
}

// Name returns the provider identifier.
func (p *Provider) Name() string {
	return "openmeteo"
}

// Supports returns true for valid coordinate pairs worldwide.
func (p *Provider) Supports(loc location.Location) bool {
	// Latitude is in [-90, 90], Longitude in [-180, 180].
	if loc.Lat < -90 || loc.Lat > 90 || loc.Lon < -180 || loc.Lon > 180 {
		return false
	}
	// Coordinates must be non-zero (0,0 is Null Island and typically indicates missing coordinates).
	return loc.Lat != 0 || loc.Lon != 0
}
