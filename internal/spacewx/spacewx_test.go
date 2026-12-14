package spacewx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mwirges/wx/internal/cache"
)

func boolPtr(v bool) *bool { return &v }

func TestClientFetch_AuroraPossibleAndGracefulDegradation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/products/noaa-scales.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"0": map[string]any{
					"R": map[string]any{"Scale": "1", "Text": "minor"},
					"S": map[string]any{"Scale": "0", "Text": "none"},
					"G": map[string]any{"Scale": "2", "Text": "moderate"},
				},
			})
		case "/json/planetary_k_index_1m.json":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"time_tag": "2026-06-13T23:58:00", "kp_index": 5, "estimated_kp": 5.7},
				{"time_tag": "2026-06-13T23:59:00", "kp_index": 6, "estimated_kp": 6.2},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl := NewClient(srv.URL)
	ch, err := cache.NewWithDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// Fort Wayne (41.08 N) with Kp 6.2 and clear skies -> Aurora Possible Tonight
	sw, err := cl.Fetch(context.Background(), 41.08, boolPtr(true), ch)
	if err != nil {
		t.Fatalf("Fetch error: %v", err)
	}
	if sw.KpIndex == nil || *sw.KpIndex != 6.2 {
		t.Fatalf("KpIndex = %v, want 6.2", sw.KpIndex)
	}
	if sw.GeomagneticScale != "G2" || !sw.AuroraPossible {
		t.Fatalf("sw = %+v", sw)
	}
	if !strings.Contains(sw.AuroraSummary, "Aurora Possible Tonight") || !strings.Contains(sw.AuroraSummary, "clear skies") {
		t.Errorf("AuroraSummary = %q", sw.AuroraSummary)
	}

	// Low latitude (25 N, Miami) with Kp 6.2 -> not favored at 25 N
	swLow, err := cl.Fetch(context.Background(), 25.76, boolPtr(true), ch)
	if err != nil {
		t.Fatal(err)
	}
	if swLow.AuroraPossible {
		t.Errorf("expected AuroraPossible=false at 25.76N for Kp 6.2")
	}
}

func TestClientFetch_PartialScaleFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/products/noaa-scales.json":
			http.Error(w, "down", http.StatusServiceUnavailable)
		case "/json/planetary_k_index_1m.json":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"time_tag": "2026-06-13T23:59:00", "kp_index": 5, "estimated_kp": 5.3},
			})
		}
	}))
	defer srv.Close()

	cl := NewClient(srv.URL)
	sw, err := cl.Fetch(context.Background(), 48.0, nil, cache.NewNoOp())
	if err != nil {
		t.Fatalf("expected partial fallback, got %v", err)
	}
	if sw.GeomagneticScale != "G1" || !sw.AuroraPossible {
		t.Fatalf("sw = %+v", sw)
	}
}
