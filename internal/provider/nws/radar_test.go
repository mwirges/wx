package nws

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/radar"
)

// solidPNG returns a minimal valid PNG (4×4 pixels, all one colour).
func solidPNG(t *testing.T, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.Set(x, y, color.RGBA{r, g, b, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBoundingBox(t *testing.T) {
	bb := boundingBox(39.1, -94.6, 200.0)
	if bb.MinLat >= bb.MaxLat {
		t.Error("MinLat must be < MaxLat")
	}
	if bb.MinLon >= bb.MaxLon {
		t.Error("MinLon must be < MaxLon")
	}
	// 200 km ÷ 111 km/° ≈ 1.8° latitude spread on each side.
	gotHalfLat := (bb.MaxLat - bb.MinLat) / 2
	wantHalfLat := 200.0 / 111.0
	if math.Abs(gotHalfLat-wantHalfLat) > 0.01 {
		t.Errorf("half-latitude = %.4f°, want ~%.4f°", gotHalfLat, wantHalfLat)
	}
}

func TestComputeDimensionsUsesTheRequestedEdge(t *testing.T) {
	bb := radarBBox{MinLat: 40, MinLon: -87, MaxLat: 42, MaxLon: -83}
	w, h := computeDimensions(bb, 0)
	if w != 1600 && h != 1600 {
		t.Fatalf("default long edge %dx%d", w, h)
	}
	w, h = computeDimensions(bb, 800)
	long := w
	if h > long {
		long = h
	}
	if long != 800 {
		t.Fatalf("800 request drew %dx%d", w, h)
	}
	if sizeSuffix(0) != "" || sizeSuffix(800) != ":px800" {
		t.Fatalf("suffix %q %q", sizeSuffix(0), sizeSuffix(800))
	}
}

func TestRadarProvider_CurrentFrameUsesPixels(t *testing.T) {
	pngData := solidPNG(t, 0, 200, 0)
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query().Get("width")
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngData)
	}))
	defer srv.Close()

	p := &RadarProvider{wmsBase: srv.URL, iemBase: srv.URL, nwsAPIBase: srv.URL, imgCache: make(map[string]radarCacheEntry)}
	loc := location.Location{Lat: 39.1, Lon: -94.6, CountryCode: "US"}
	opts := radar.DefaultOptions()
	opts.Pixels = 800
	if _, err := p.CurrentFrame(context.Background(), loc, opts, cache.NewNoOp()); err != nil {
		t.Fatal(err)
	}
	if got != "800" {
		t.Fatalf("width %q", got)
	}
}

func TestRadarProvider_CurrentFrame(t *testing.T) {
	pngData := solidPNG(t, 0, 200, 0)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// CurrentFrame uses IEM — should have radar layers.
		layers := r.URL.Query()["layers[]"]
		if len(layers) == 0 {
			t.Errorf("expected layers[] params, got none")
		}
		foundRadar := false
		for _, l := range layers {
			if l == "nexrad" || l == "n0q" || l == "ridge" {
				foundRadar = true
			}
		}
		if !foundRadar {
			t.Errorf("expected n0q, nexrad or ridge in layers[], got %v", layers)
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngData)
	}))
	defer srv.Close()

	p := &RadarProvider{wmsBase: srv.URL, iemBase: srv.URL, nwsAPIBase: srv.URL, imgCache: make(map[string]radarCacheEntry)}
	loc := location.Location{Lat: 39.1, Lon: -94.6, CountryCode: "US"}
	opts := radar.DefaultOptions()

	frame, err := p.CurrentFrame(context.Background(), loc, opts, cache.NewNoOp())
	if err != nil {
		t.Fatalf("CurrentFrame: %v", err)
	}
	if frame.Img == nil {
		t.Fatal("expected non-nil image")
	}
	if frame.Product != opts.Product {
		t.Errorf("product = %q, want %q", frame.Product, opts.Product)
	}
	if !frame.IsComposite {
		t.Error("composite reflectivity frame should have IsComposite = true")
	}
}

func TestRadarProvider_CurrentFrame_WideZoomComposite(t *testing.T) {
	pngData := solidPNG(t, 0, 200, 0)

	var receivedLayers []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedLayers = r.URL.Query()["layers[]"]
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngData)
	}))
	defer srv.Close()

	p := &RadarProvider{wmsBase: srv.URL, iemBase: srv.URL, nwsAPIBase: srv.URL, imgCache: make(map[string]radarCacheEntry)}
	loc := location.Location{Lat: 39.1, Lon: -94.6, CountryCode: "US"}

	// When zoomed out to 300km with base reflectivity, it must composite multiple radars using n0q mosaic.
	optsWide := radar.Options{Product: radar.ProductBaseReflectivity, RadiusKM: 300}
	frameWide, err := p.CurrentFrame(context.Background(), loc, optsWide, cache.NewNoOp())
	if err != nil {
		t.Fatalf("CurrentFrame wide: %v", err)
	}
	if !frameWide.IsComposite {
		t.Error("wide zoom frame (>200km) should have IsComposite = true")
	}
	hasN0Q := false
	for _, l := range receivedLayers {
		if l == "n0q" {
			hasN0Q = true
		}
		if l == "ridge" {
			t.Error("wide zoom frame should NOT use single-station ridge layer")
		}
	}
	if !hasN0Q {
		t.Errorf("wide zoom frame expected n0q mosaic layer, got %v", receivedLayers)
	}

	// When within single-station range (<=200km) with base reflectivity, it uses single-station ridge.
	optsClose := radar.Options{Product: radar.ProductBaseReflectivity, RadiusKM: 150}
	frameClose, err := p.CurrentFrame(context.Background(), loc, optsClose, cache.NewNoOp())
	if err != nil {
		t.Fatalf("CurrentFrame close: %v", err)
	}
	if frameClose.IsComposite {
		t.Error("close zoom frame (<=200km) for station product should have IsComposite = false")
	}
}

func TestRadarProvider_CurrentFrame_StationProduct(t *testing.T) {
	pngData := solidPNG(t, 0, 200, 0)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		layers := r.URL.Query()["layers[]"]
		foundRidge := false
		for _, l := range layers {
			if l == "ridge" {
				foundRidge = true
			}
		}
		if !foundRidge {
			t.Errorf("expected ridge in layers[] for station product, got %v", layers)
		}
		rr := r.URL.Query().Get("ridge_radar")
		if rr == "" {
			t.Error("expected ridge_radar param for station product")
		}
		// Station codes should be 3-letter (K stripped).
		if len(rr) == 4 && rr[0] == 'K' {
			t.Errorf("ridge_radar should be 3-letter code, got %q", rr)
		}
		if rp := r.URL.Query().Get("ridge_product"); rp != "N0B" {
			t.Errorf("ridge_product = %q, want N0B", rp)
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngData)
	}))
	defer srv.Close()

	p := &RadarProvider{wmsBase: srv.URL, iemBase: srv.URL, nwsAPIBase: srv.URL, imgCache: make(map[string]radarCacheEntry)}
	loc := location.Location{Lat: 39.1, Lon: -94.6, CountryCode: "US"}
	opts := radar.Options{Product: radar.ProductBaseReflectivity, RadiusKM: 200}

	frame, err := p.CurrentFrame(context.Background(), loc, opts, cache.NewNoOp())
	if err != nil {
		t.Fatalf("CurrentFrame base-refl: %v", err)
	}
	if frame.Product != radar.ProductBaseReflectivity {
		t.Errorf("product = %q, want base-reflectivity", frame.Product)
	}
}

func TestRadarProvider_CurrentFrame_EchoTops(t *testing.T) {
	pngData := solidPNG(t, 0, 200, 0)

	callPaths := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callPaths = append(callPaths, r.URL.Path)
		layers := r.URL.Query()["layers[]"]

		// The first call (IEM radmap) should NOT have a radar layer.
		// The second call (NWS WMS) should have LAYERS=conus_neet_v18.
		for _, l := range layers {
			if l == "nexrad" || l == "ridge" {
				t.Errorf("echo tops radmap call should not have radar layer, got %v", layers)
			}
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngData)
	}))
	defer srv.Close()

	p := &RadarProvider{wmsBase: srv.URL, iemBase: srv.URL, nwsAPIBase: srv.URL, imgCache: make(map[string]radarCacheEntry)}
	loc := location.Location{Lat: 39.1, Lon: -94.6, CountryCode: "US"}
	opts := radar.Options{Product: radar.ProductEchoTops, RadiusKM: 200}

	frame, err := p.CurrentFrame(context.Background(), loc, opts, cache.NewNoOp())
	if err != nil {
		t.Fatalf("CurrentFrame echo-tops: %v", err)
	}
	if frame.Product != radar.ProductEchoTops {
		t.Errorf("product = %q, want echo-tops", frame.Product)
	}
	// Should make 2 HTTP calls: radmap (overlays) + WMS (radar).
	if len(callPaths) != 2 {
		t.Errorf("expected 2 HTTP calls (radmap + WMS), got %d", len(callPaths))
	}
}

func TestRadarProvider_CurrentFrame_PrecipType(t *testing.T) {
	pngData := solidPNG(t, 0, 100, 200)

	callPaths := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callPaths = append(callPaths, r.URL.Path)
		layers := r.URL.Query()["layers[]"]
		for _, l := range layers {
			if l == "nexrad" || l == "ridge" {
				t.Errorf("precip type radmap call should not have radar layer, got %v", layers)
			}
		}
		if r.URL.Query().Get("LAYERS") == "conus_pcpn_typ" {
			// NWS WMS call
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngData)
	}))
	defer srv.Close()

	p := &RadarProvider{wmsBase: srv.URL, iemBase: srv.URL, nwsAPIBase: srv.URL, imgCache: make(map[string]radarCacheEntry)}
	loc := location.Location{Lat: 39.1, Lon: -94.6, CountryCode: "US"}
	opts := radar.Options{Product: radar.ProductPrecipType, RadiusKM: 200}

	frame, err := p.CurrentFrame(context.Background(), loc, opts, cache.NewNoOp())
	if err != nil {
		t.Fatalf("CurrentFrame precip-type: %v", err)
	}
	if frame.Product != radar.ProductPrecipType {
		t.Errorf("product = %q, want precip-type", frame.Product)
	}
	if len(callPaths) != 2 {
		t.Errorf("expected 2 HTTP calls (radmap + WMS), got %d", len(callPaths))
	}
}

func TestRadarProvider_CurrentFrame_AccumulationProducts(t *testing.T) {
	pngData := solidPNG(t, 50, 50, 200)

	tests := []struct {
		prod        radar.Product
		wantRidgePr string
	}{
		{radar.ProductOneHourPrecip, "N1P"},
		{radar.ProductStormTotalPrecip, "NTP"},
	}

	for _, tc := range tests {
		t.Run(string(tc.prod), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if rp := r.URL.Query().Get("ridge_product"); rp != tc.wantRidgePr {
					t.Errorf("ridge_product = %q, want %q", rp, tc.wantRidgePr)
				}
				w.Header().Set("Content-Type", "image/png")
				w.Write(pngData)
			}))
			defer srv.Close()

			p := &RadarProvider{wmsBase: srv.URL, iemBase: srv.URL, nwsAPIBase: srv.URL, imgCache: make(map[string]radarCacheEntry)}
			loc := location.Location{Lat: 39.1, Lon: -94.6, CountryCode: "US"}
			opts := radar.Options{Product: tc.prod, RadiusKM: 200}

			frame, err := p.CurrentFrame(context.Background(), loc, opts, cache.NewNoOp())
			if err != nil {
				t.Fatalf("CurrentFrame %s: %v", tc.prod, err)
			}
			if frame.Product != tc.prod {
				t.Errorf("product = %q, want %s", frame.Product, tc.prod)
			}
		})
	}
}

func TestRidgeStationCode(t *testing.T) {
	tests := []struct {
		input, want string
	}{
		{"KEAX", "EAX"},
		{"KIWX", "IWX"},
		{"PGUA", "GUA"}, // Pacific prefix
		{"TJUA", "JUA"}, // Caribbean prefix
		{"EAX", "EAX"},  // already 3-letter
		{"AB", "AB"},    // short code, unchanged
	}
	for _, tc := range tests {
		if got := ridgeStationCode(tc.input); got != tc.want {
			t.Errorf("ridgeStationCode(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestRadarProvider_CurrentFrame_L1Cached(t *testing.T) {
	pngData := solidPNG(t, 255, 0, 0)
	callCount := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngData)
	}))
	defer srv.Close()

	p := &RadarProvider{wmsBase: srv.URL, iemBase: srv.URL, nwsAPIBase: srv.URL, imgCache: make(map[string]radarCacheEntry)}
	loc := location.Location{Lat: 39.1, Lon: -94.6, CountryCode: "US"}
	opts := radar.DefaultOptions()
	c := cache.NewNoOp()

	if _, err := p.CurrentFrame(context.Background(), loc, opts, c); err != nil {
		t.Fatalf("first call: %v", err)
	}
	if _, err := p.CurrentFrame(context.Background(), loc, opts, c); err != nil {
		t.Fatalf("second call: %v", err)
	}
	if callCount != 1 {
		t.Errorf("HTTP calls = %d, want 1 (second should hit L1 in-process cache)", callCount)
	}
}

func TestRadarProvider_CurrentFrame_DiskCached(t *testing.T) {
	pngData := solidPNG(t, 0, 0, 255)
	callCount := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngData)
	}))
	defer srv.Close()

	dir := t.TempDir()
	c, err := cache.NewWithDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	loc := location.Location{Lat: 39.1, Lon: -94.6, CountryCode: "US"}
	opts := radar.DefaultOptions()

	// First provider instance — fetches from network, writes disk cache.
	p1 := &RadarProvider{wmsBase: srv.URL, iemBase: srv.URL, nwsAPIBase: srv.URL, imgCache: make(map[string]radarCacheEntry)}
	if _, err := p1.CurrentFrame(context.Background(), loc, opts, c); err != nil {
		t.Fatalf("p1 CurrentFrame: %v", err)
	}
	if callCount != 1 {
		t.Fatalf("expected 1 HTTP call after p1, got %d", callCount)
	}

	// Second provider instance (simulates a new wx invocation) — should hit disk cache.
	p2 := &RadarProvider{wmsBase: srv.URL, iemBase: srv.URL, nwsAPIBase: srv.URL, imgCache: make(map[string]radarCacheEntry)}
	if _, err := p2.CurrentFrame(context.Background(), loc, opts, c); err != nil {
		t.Fatalf("p2 CurrentFrame: %v", err)
	}
	if callCount != 1 {
		t.Errorf("HTTP calls = %d after p2, want 1 (should hit disk cache)", callCount)
	}
}

func TestRadarProvider_Supports(t *testing.T) {
	p := newRadarProvider()
	us := location.Location{CountryCode: "US"}
	uk := location.Location{CountryCode: "GB"}
	if !p.Supports(us) {
		t.Error("should support US")
	}
	if p.Supports(uk) {
		t.Error("should not support GB")
	}
}

func TestRadarProvider_UnsupportedProduct(t *testing.T) {
	p := newRadarProvider()
	loc := location.Location{Lat: 39.1, Lon: -94.6, CountryCode: "US"}
	_, err := p.CurrentFrame(context.Background(), loc, radar.Options{Product: "nonexistent-product"}, cache.NewNoOp())
	if err == nil {
		t.Error("expected error for unsupported product")
	}
}

func TestRadarProvider_RecentFrames(t *testing.T) {
	pngData := solidPNG(t, 0, 100, 200)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngData)
	}))
	defer srv.Close()

	p := &RadarProvider{wmsBase: srv.URL, iemBase: srv.URL, nwsAPIBase: srv.URL, imgCache: make(map[string]radarCacheEntry)}
	loc := location.Location{Lat: 39.1, Lon: -94.6, CountryCode: "US"}
	opts := radar.DefaultOptions()

	frames, err := p.RecentFrames(context.Background(), loc, opts, 3, cache.NewNoOp())
	if err != nil {
		t.Fatalf("RecentFrames: %v", err)
	}
	if len(frames) == 0 {
		t.Error("expected at least one frame")
	}
	// Frames must be in chronological order.
	for i := 1; i < len(frames); i++ {
		if !frames[i].ValidTime.After(frames[i-1].ValidTime) {
			t.Errorf("frame %d ValidTime not after frame %d", i, i-1)
		}
	}
}

func TestRadarProvider_TimestampFormat(t *testing.T) {
	// Verify the IEM timestamp format is YYYYMMDDHHMI.
	ts := time.Date(2026, 3, 22, 18, 5, 0, 0, time.UTC)
	got := ts.UTC().Format("200601021504")
	want := "202603221805"
	if got != want {
		t.Errorf("timestamp format: got %q, want %q", got, want)
	}
}

func TestRadarProvider_LookupStation(t *testing.T) {
	const geoJSON = `{
		"properties": {"stationIdentifier":"KIWX","name":"North Webster / South Bend"},
		"geometry":   {"coordinates":[-85.7,41.36,298.0]}
	}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/radar/stations/KIWX" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/geo+json")
		w.Write([]byte(geoJSON))
	}))
	defer srv.Close()

	p := &RadarProvider{
		wmsBase:    srv.URL,
		iemBase:    srv.URL,
		nwsAPIBase: srv.URL,
		imgCache:   make(map[string]radarCacheEntry),
	}

	st, err := p.LookupStation(context.Background(), "kiwx", cache.NewNoOp())
	if err != nil {
		t.Fatalf("LookupStation: %v", err)
	}
	if st.ID != "KIWX" {
		t.Errorf("ID = %q, want KIWX", st.ID)
	}
	if st.Name != "North Webster / South Bend" {
		t.Errorf("Name = %q", st.Name)
	}
	if st.Lat != 41.36 {
		t.Errorf("Lat = %v, want 41.36", st.Lat)
	}
	if st.Lon != -85.7 {
		t.Errorf("Lon = %v, want -85.7", st.Lon)
	}
}

func TestRadarProvider_LookupStation_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	p := &RadarProvider{
		wmsBase:    srv.URL,
		iemBase:    srv.URL,
		nwsAPIBase: srv.URL,
		imgCache:   make(map[string]radarCacheEntry),
	}

	_, err := p.LookupStation(context.Background(), "KZZZ", cache.NewNoOp())
	if err == nil {
		t.Error("expected error for unknown station")
	}
}

func TestRadarProvider_LookupStation_Cached(t *testing.T) {
	const geoJSON = `{
		"properties": {"stationIdentifier":"KMKE","name":"Milwaukee"},
		"geometry":   {"coordinates":[-87.93,42.95,206.0]}
	}`
	callCount := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.Header().Set("Content-Type", "application/geo+json")
		w.Write([]byte(geoJSON))
	}))
	defer srv.Close()

	dir := t.TempDir()
	c, err := cache.NewWithDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	p := &RadarProvider{
		wmsBase:    srv.URL,
		iemBase:    srv.URL,
		nwsAPIBase: srv.URL,
		imgCache:   make(map[string]radarCacheEntry),
	}

	if _, err := p.LookupStation(context.Background(), "KMKE", c); err != nil {
		t.Fatalf("first call: %v", err)
	}
	if _, err := p.LookupStation(context.Background(), "KMKE", c); err != nil {
		t.Fatalf("second call: %v", err)
	}
	if callCount != 1 {
		t.Errorf("HTTP calls = %d, want 1 (second should hit disk cache)", callCount)
	}
}

func TestBoundingBox_ClampsPolesAndAntimeridian(t *testing.T) {
	bb := boundingBox(89.5, -179.5, 500.0)
	if bb.MinLat < -90 || bb.MaxLat > 90 {
		t.Errorf("lat out of bounds: [%v, %v]", bb.MinLat, bb.MaxLat)
	}
	if bb.MinLon < -180 || bb.MaxLon > 180 {
		t.Errorf("lon out of bounds: [%v, %v]", bb.MinLon, bb.MaxLon)
	}
	if bb.MinLat >= bb.MaxLat || bb.MinLon >= bb.MaxLon {
		t.Errorf("degenerate bbox: %+v", bb)
	}
}

func TestComputeDimensions_HighLatNoJump(t *testing.T) {
	bb := radarBBox{MinLat: 84.5, MinLon: -1, MaxLat: 86.5, MaxLon: 1}
	w, h := computeDimensions(bb, 800)
	if w >= h {
		t.Errorf("expected tall/narrow image at 85.5N (cosLat clamped to 0.1), got %dx%d", w, h)
	}
}

func TestRadarProvider_RawUsesEPSG3857(t *testing.T) {
	pngData := solidPNG(t, 0, 255, 0)
	var gotCRS, gotBBox string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCRS = r.URL.Query().Get("CRS")
		gotBBox = r.URL.Query().Get("BBOX")
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngData)
	}))
	defer srv.Close()

	p := &RadarProvider{wmsBase: srv.URL, iemBase: srv.URL, nwsAPIBase: srv.URL, imgCache: make(map[string]radarCacheEntry)}
	loc := location.Location{Lat: 41.07, Lon: -85.14, CountryCode: "US"}
	opts := radar.Options{
		Product:  radar.ProductCompositeReflectivity,
		RadiusKM: 200,
		Raw:      true,
		Pixels:   800,
	}
	frame, err := p.CurrentFrame(context.Background(), loc, opts, cache.NewNoOp())
	if err != nil {
		t.Fatalf("CurrentFrame raw: %v", err)
	}
	if gotCRS != "EPSG:3857" {
		t.Errorf("CRS = %q, want EPSG:3857", gotCRS)
	}
	if gotBBox == "" || frame.BBox == nil {
		t.Fatalf("missing bbox: query=%q frame=%v", gotBBox, frame.BBox)
	}

	// Unsupported raw product should be rejected cleanly in both CurrentFrame and RecentFrames.
	optsBad := radar.Options{Product: radar.ProductStormRelativeVelocity, Raw: true, RadiusKM: 200}
	if _, err := p.CurrentFrame(context.Background(), loc, optsBad, cache.NewNoOp()); err == nil {
		t.Error("expected CurrentFrame raw error for storm-relative-velocity")
	}
	if _, err := p.RecentFrames(context.Background(), loc, optsBad, 3, cache.NewNoOp()); err == nil {
		t.Error("expected RecentFrames raw error for storm-relative-velocity")
	}
}
