package marine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mwirges/wx/internal/cache"
)

const sampleNDBCObs = `#STN       LAT      LON  YYYY MM DD hh mm WDIR WSPD   GST WVHT  DPD  APD MWD   PRES  PTDY  ATMP  WTMP  DEWP  VIS  TIDE
#text      deg      deg    yr mo dy hr mn degT  m/s   m/s    m  sec  sec degT   hPa   hPa  degC  degC  degC  nmi    ft
45007    42.674  -87.026 2026 06 13 18 00  190  5.5   7.0  1.2  5.0  4.2 180 1015.2  +0.1  21.5  17.2    MM   MM    MM
41009    28.508  -80.185 2026 06 13 18 00  120  6.0   MM   1.5  8.0  MM  090 1018.0   MM   26.0  27.5    MM   MM    MM
`

func TestClientFetch_CoastalTideAndBuoy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mdapi/prod/webapi/stations.json":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stations": []map[string]any{
					{"id": "9087057", "name": "Milwaukee", "state": "WI", "lat": 43.001, "lng": -87.887},
					{"id": "8721604", "name": "Trident Pier", "state": "FL", "lat": 28.415, "lng": -80.593},
				},
			})
		case "/api/prod/datagetter":
			w.Header().Set("Content-Type", "application/json")
			product := r.URL.Query().Get("product")
			if product == "predictions" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"predictions": []map[string]any{
						{"t": "2026-06-13 12:15", "v": "3.45", "type": "H"},
						{"t": "2026-06-13 18:30", "v": "0.62", "type": "L"},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"v": "2.95"}},
			})
		case "/ndbc/latest_obs.txt":
			_, _ = w.Write([]byte(sampleNDBCObs))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl := NewClient(srv.URL, srv.URL+"/ndbc/latest_obs.txt")
	rep, err := cl.Fetch(context.Background(), 42.9, -87.8, "Milwaukee, WI", 150, cache.NewNoOp())
	if err != nil {
		t.Fatalf("Fetch error: %v", err)
	}
	if rep.Inland {
		t.Fatalf("expected coastal/Great Lakes match, got Inland=true")
	}
	if rep.TideStation == nil || rep.TideStation.ID != "9087057" || len(rep.TideStation.Predictions) != 2 {
		t.Fatalf("TideStation = %+v", rep.TideStation)
	}
	if rep.TideStation.WaterLevelFT == nil || *rep.TideStation.WaterLevelFT != 2.95 {
		t.Errorf("WaterLevelFT = %v, want 2.95", rep.TideStation.WaterLevelFT)
	}
	if rep.Buoy == nil || rep.Buoy.StationID != "45007" {
		t.Fatalf("Buoy = %+v", rep.Buoy)
	}
	if rep.Buoy.WaveHeightM == nil || *rep.Buoy.WaveHeightM != 1.2 {
		t.Errorf("WaveHeightM = %v, want 1.2", rep.Buoy.WaveHeightM)
	}
	if rep.Buoy.ObservedAt.Month() != 6 || rep.Buoy.ObservedAt.Day() != 13 || rep.Buoy.ObservedAt.Hour() != 18 {
		t.Errorf("ObservedAt = %v", rep.Buoy.ObservedAt)
	}
}

func TestClientFetch_InlandGraceful(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mdapi/prod/webapi/stations.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stations": []map[string]any{
					{"id": "8721604", "name": "Trident Pier", "state": "FL", "lat": 28.415, "lng": -80.593},
				},
			})
		case "/ndbc/latest_obs.txt":
			_, _ = w.Write([]byte(sampleNDBCObs))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl := NewClient(srv.URL, srv.URL+"/ndbc/latest_obs.txt")
	// Denver, CO — far inland
	rep, err := cl.Fetch(context.Background(), 39.7392, -104.9903, "Denver, CO", 150, cache.NewNoOp())
	if err != nil {
		t.Fatalf("expected graceful inland response, got err: %v", err)
	}
	if !rep.Inland || !strings.Contains(rep.Message, "inland") {
		t.Fatalf("expected Inland=true with message, got %+v", rep)
	}
}
