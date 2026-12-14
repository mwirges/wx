package flood

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mwirges/wx/internal/cache"
)

func TestClientFetch_GaugesAndStageflow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/nwps/v1/gauges":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"gauges": []map[string]any{
					{
						"lid":       "FTWI3",
						"usgsId":    "04183000",
						"name":      "Maumee River at Fort Wayne",
						"state":     map[string]any{"abbreviation": "IN"},
						"latitude":  41.085,
						"longitude": -85.130,
						"status": map[string]any{
							"observed": map[string]any{
								"primary":       14.2,
								"primaryUnit":   "ft",
								"secondary":     4.5,
								"secondaryUnit": "kcfs",
								"floodCategory": "action",
								"validTime":     "2026-06-13T18:00:00Z",
							},
							"forecast": map[string]any{
								"primary":       -999,
								"floodCategory": "fcst_not_current",
								"validTime":     "0001-01-01T00:00:00Z",
							},
						},
						"flood": map[string]any{
							"stageUnits": "ft",
							"categories": map[string]any{
								"action":   map[string]any{"stage": 14.0},
								"minor":    map[string]any{"stage": 17.0},
								"moderate": map[string]any{"stage": 20.0},
								"major":    map[string]any{"stage": 23.0},
							},
						},
					},
					{
						"lid":       "FAR99",
						"name":      "Too Far Away River",
						"latitude":  45.0,
						"longitude": -85.0,
					},
				},
			})
		case "/nwps/v1/gauges/FTWI3/stageflow":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"forecast": map[string]any{
					"primaryUnits":   "ft",
					"secondaryUnits": "kcfs",
					"data": []map[string]any{
						{"validTime": "2026-06-13T21:00:00Z", "primary": 16.5, "secondary": 6.1},
						{"validTime": "2026-06-14T03:00:00Z", "primary": 17.8, "secondary": 7.4},
						{"validTime": "2026-06-14T09:00:00Z", "primary": 16.0, "secondary": 5.8},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl := NewClient(srv.URL)
	rep, err := cl.Fetch(context.Background(), 41.0793, -85.1394, "Fort Wayne, IN", 80, 5, cache.NewNoOp())
	if err != nil {
		t.Fatalf("Fetch error: %v", err)
	}
	if len(rep.Gauges) != 1 {
		t.Fatalf("got %d gauges, want 1", len(rep.Gauges))
	}
	g := rep.Gauges[0]
	if g.ID != "FTWI3" || g.ObservedCategory != "Action" {
		t.Errorf("gauge = %+v", g)
	}
	if g.ForecastPeakStage == nil || *g.ForecastPeakStage != 17.8 {
		t.Errorf("ForecastPeakStage = %v, want 17.8", g.ForecastPeakStage)
	}
	if g.ForecastCategory != "Minor" || rep.HighestCategory != "Minor" {
		t.Errorf("ForecastCategory=%q HighestCategory=%q, want Minor", g.ForecastCategory, rep.HighestCategory)
	}
}

func TestClientFetch_EmptyGaugesGraceful(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"gauges": []any{}})
	}))
	defer srv.Close()

	cl := NewClient(srv.URL)
	rep, err := cl.Fetch(context.Background(), 41.08, -85.14, "Fort Wayne, IN", 50, 5, cache.NewNoOp())
	if err != nil {
		t.Fatalf("expected nil error on empty gauges, got: %v", err)
	}
	if len(rep.Gauges) != 0 || rep.HighestCategory != "None" {
		t.Fatalf("unexpected report: %+v", rep)
	}
}
