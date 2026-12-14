// Package spacewx fetches NOAA Space Weather Prediction Center (SWPC)
// Kp-index and geomagnetic storm scale feeds from services.swpc.noaa.gov.
package spacewx

import (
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
	defaultBaseURL = "https://services.swpc.noaa.gov"
	userAgent      = "wx/1.0 (github.com/mwirges/wx)"
	maxBodyBytes   = 1 << 20
	cacheTTL       = 15 * time.Minute
)

// Client queries NOAA SWPC endpoints.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// NewClient returns a spacewx Client. Empty baseURL uses services.swpc.noaa.gov.
func NewClient(baseURL string) *Client {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

var defaultClient = NewClient("")

// Fetch retrieves current SWPC geomagnetic conditions and evaluates aurora likelihood.
func Fetch(ctx context.Context, lat float64, cloudFree *bool, ch *cache.Cache) (*models.SpaceWeather, error) {
	return defaultClient.Fetch(ctx, lat, cloudFree, ch)
}

type swpcScaleEntry struct {
	Scale string `json:"Scale"`
	Text  string `json:"Text"`
}

type swpcScalesBlock struct {
	R swpcScaleEntry `json:"R"`
	S swpcScaleEntry `json:"S"`
	G swpcScaleEntry `json:"G"`
}

type swpcKpEntry struct {
	TimeTag     string   `json:"time_tag"`
	KpIndex     *float64 `json:"kp_index"`
	EstimatedKp *float64 `json:"estimated_kp"`
}

// Fetch retrieves current SWPC Kp-index and G-scale telemetry, degrading gracefully
// if one of the two feeds is unavailable.
func (cl *Client) Fetch(ctx context.Context, lat float64, cloudFree *bool, ch *cache.Cache) (*models.SpaceWeather, error) {
	const cacheKey = "spacewx:current"
	var base models.SpaceWeather
	haveCached := ch != nil && ch.Get(cacheKey, &base)

	if !haveCached {
		var (
			wg        sync.WaitGroup
			scales    map[string]swpcScalesBlock
			scalesErr error
			kpEntries []swpcKpEntry
			kpErr     error
		)
		wg.Add(2)
		go func() {
			defer wg.Done()
			scalesErr = cl.getJSON(ctx, cl.baseURL+"/products/noaa-scales.json", &scales)
		}()
		go func() {
			defer wg.Done()
			kpErr = cl.getJSON(ctx, cl.baseURL+"/json/planetary_k_index_1m.json", &kpEntries)
		}()
		wg.Wait()

		if scalesErr != nil && kpErr != nil {
			return nil, fmt.Errorf("spacewx: unavailable (scales: %v; kp: %v)", scalesErr, kpErr)
		}

		base = models.SpaceWeather{
			FetchedAt: time.Now().UTC(),
		}

		if scalesErr == nil {
			if cur, ok := scales["0"]; ok {
				lvl, _ := strconv.Atoi(strings.TrimSpace(cur.G.Scale))
				if lvl < 0 {
					lvl = 0
				}
				base.GeomagneticLevel = lvl
				base.GeomagneticScale = fmt.Sprintf("G%d", lvl)
				base.GeomagneticText = strings.TrimSpace(cur.G.Text)
				if r := strings.TrimSpace(cur.R.Scale); r != "" {
					base.RadioBlackoutScale = "R" + r
				}
				if s := strings.TrimSpace(cur.S.Scale); s != "" {
					base.SolarRadiationScale = "S" + s
				}
			}
		}

		if kpErr == nil && len(kpEntries) > 0 {
			last := kpEntries[len(kpEntries)-1]
			var kpVal *float64
			if last.EstimatedKp != nil {
				v := math.Round(*last.EstimatedKp*10) / 10
				kpVal = &v
			} else if last.KpIndex != nil {
				v := math.Round(*last.KpIndex*10) / 10
				kpVal = &v
			}
			base.KpIndex = kpVal
			base.KpTime = parseSWPCTime(last.TimeTag)
		}

		if base.GeomagneticScale == "" && base.KpIndex != nil {
			lvl, txt := kpToGScale(*base.KpIndex)
			base.GeomagneticLevel = lvl
			base.GeomagneticScale = fmt.Sprintf("G%d", lvl)
			base.GeomagneticText = txt
		}
		if base.GeomagneticScale == "" {
			base.GeomagneticScale = "G0"
			base.GeomagneticText = "none"
		}

		if ch != nil {
			_ = ch.Set(cacheKey, base, cacheTTL)
		}
	}

	out := base
	EvaluateAurora(&out, lat, cloudFree)
	return &out, nil
}

// EvaluateAurora updates AuroraPossible and AuroraSummary based on Kp/G-scale,
// latitude, and optional sky clarity.
func EvaluateAurora(sw *models.SpaceWeather, lat float64, cloudFree *bool) {
	if sw == nil {
		return
	}
	kp := 0.0
	if sw.KpIndex != nil {
		kp = *sw.KpIndex
	} else if sw.GeomagneticLevel > 0 {
		kp = float64(sw.GeomagneticLevel + 4)
	}

	scale := sw.GeomagneticScale
	if scale == "" {
		lvl, _ := kpToGScale(kp)
		scale = fmt.Sprintf("G%d", lvl)
	}

	if kp >= 5.0 {
		minLat := minAuroraLat(kp)
		absLat := math.Abs(lat)
		if lat == 0 || absLat >= minLat {
			sw.AuroraPossible = true
			summary := fmt.Sprintf("Aurora Possible Tonight (Kp %.1f · %s)", kp, scale)
			if cloudFree != nil {
				if *cloudFree {
					summary += " · clear skies"
				} else {
					summary += " (if skies clear)"
				}
			}
			sw.AuroraSummary = summary
			return
		}
		sw.AuroraPossible = false
		sw.AuroraSummary = fmt.Sprintf("Geomagnetic Storm %s (Kp %.1f) · aurora favored above %.0f°", scale, kp, minLat)
		return
	}

	sw.AuroraPossible = false
	if sw.KpIndex != nil {
		sw.AuroraSummary = fmt.Sprintf("Quiet geomagnetic conditions (Kp %.1f · %s)", kp, scale)
	} else {
		sw.AuroraSummary = fmt.Sprintf("Geomagnetic scale %s (%s)", scale, sw.GeomagneticText)
	}
}

func minAuroraLat(kp float64) float64 {
	switch {
	case kp >= 8.0:
		return 25.0
	case kp >= 7.0:
		return 35.0
	case kp >= 6.0:
		return 40.0
	default:
		return 45.0
	}
}

func kpToGScale(kp float64) (int, string) {
	switch {
	case kp >= 9.0:
		return 5, "extreme"
	case kp >= 8.0:
		return 4, "severe"
	case kp >= 7.0:
		return 3, "strong"
	case kp >= 6.0:
		return 2, "moderate"
	case kp >= 5.0:
		return 1, "minor"
	default:
		return 0, "none"
	}
}

func parseSWPCTime(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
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
