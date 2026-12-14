package briefing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mwirges/wx/internal/cache"
)

const sampleAFD = `000
FXUS63 KIWX 132000
AFDIWX

Area Forecast Discussion
National Weather Service Northern Indiana
400 PM EDT Sat Jun 13 2026

.KEY MESSAGES...

- Dry and mild weather continues through Monday.
- Next chance for scattered thunderstorms arrives Tuesday afternoon.

.SYNOPSIS...
High pressure centered over the Great Lakes will maintain quiet
weather across northern Indiana and northwest Ohio through the
weekend.

.SHORT TERM...
(This evening through Sunday night)
Issued at 400 PM EDT Sat Jun 13 2026

Clear skies and light northeast winds will allow temperatures to
cool into the mid 50s tonight.

.LONG TERM...
(Monday through Friday)
Issued at 400 PM EDT Sat Jun 13 2026

Upper ridge breaks down Tuesday with increasing moisture and shower
chances midweek.

.AVIATION...
(00Z TAFS)
Issued at 400 PM EDT Sat Jun 13 2026

VFR conditions prevail at KFWA and KSBN through the period.

&&

.IWX WATCHES/WARNINGS/ADVISORIES...
None.
$$

Smith
`

const sampleHWO = `000
FLUS43 KIWX 131000
HWOIWX

Hazardous Weather Outlook
National Weather Service Northern Indiana
600 AM EDT Sat Jun 13 2026

INZ003>009-012>018-020-022>027-032>034-141015-

.DAY ONE...Today and Tonight.

No hazardous weather is expected at this time.

.DAYS TWO THROUGH SEVEN...Sunday through Friday.

Scattered thunderstorms are possible Tuesday afternoon. A few storms
could produce gusty winds.

.SPOTTER INFORMATION STATEMENT...

Spotter activation is not expected at this time.

$$
`

func TestParseAFDAndHWO(t *testing.T) {
	issued := time.Date(2026, 6, 13, 20, 0, 0, 0, time.UTC)
	afd := ParseAFD(sampleAFD, "IWX", "afd-1", "NWS Northern Indiana", issued)
	if afd.WFO != "IWX" {
		t.Fatalf("WFO = %q, want IWX", afd.WFO)
	}
	if !strings.Contains(afd.KeyMessages, "Dry and mild") {
		t.Errorf("KeyMessages = %q", afd.KeyMessages)
	}
	if !strings.Contains(afd.Synopsis, "High pressure centered over the Great Lakes") {
		t.Errorf("Synopsis = %q", afd.Synopsis)
	}
	if !strings.Contains(afd.ShortTerm, "mid 50s tonight") {
		t.Errorf("ShortTerm = %q", afd.ShortTerm)
	}
	if !strings.Contains(afd.LongTerm, "Upper ridge breaks down Tuesday") {
		t.Errorf("LongTerm = %q", afd.LongTerm)
	}
	if !strings.Contains(afd.Aviation, "VFR conditions prevail") {
		t.Errorf("Aviation = %q", afd.Aviation)
	}
	if afd.Forecaster != "Smith" {
		t.Errorf("Forecaster = %q, want Smith", afd.Forecaster)
	}

	hwo := ParseHWO(sampleHWO, "IWX", "hwo-1", "NWS Northern Indiana", issued)
	if !strings.Contains(hwo.Day1, "No hazardous weather") {
		t.Errorf("Day1 = %q", hwo.Day1)
	}
	if !strings.Contains(hwo.Days2To7, "Scattered thunderstorms") {
		t.Errorf("Days2To7 = %q", hwo.Days2To7)
	}
	if !strings.Contains(hwo.Spotter, "Spotter activation is not expected") {
		t.Errorf("Spotter = %q", hwo.Spotter)
	}
	if hwo.NoHazards {
		t.Errorf("expected NoHazards=false when Days2To7 mentions storms, got true")
	}
}

func TestParseHWO_NoHazards(t *testing.T) {
	quiet := `.DAY ONE...Today and Tonight.

No hazardous weather is expected at this time.

.DAYS TWO THROUGH SEVEN...Sunday through Friday.

No hazardous weather is expected at this time.

$$`
	hwo := ParseHWO(quiet, "IWX", "hwo-2", "IWX", time.Now())
	if !hwo.NoHazards {
		t.Fatalf("expected NoHazards=true, got false")
	}
}

func TestClientFetch_HTTPTestAndCache(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/points/41.0793,-85.1394":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"properties": map[string]any{"cwa": "IWX", "gridId": "IWX"},
			})
		case "/products/types/AFD/locations/IWX":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"@graph": []map[string]any{
					{"id": "afd-new", "issuanceTime": "2026-06-13T20:00:00Z", "issuingOffice": "KIWX"},
					{"id": "afd-old", "issuanceTime": "2026-06-13T12:00:00Z", "issuingOffice": "KIWX"},
				},
			})
		case "/products/types/HWO/locations/IWX":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"@graph": []map[string]any{
					{"id": "hwo-new", "issuanceTime": "2026-06-13T10:00:00Z", "issuingOffice": "KIWX"},
				},
			})
		case "/products/afd-new":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":            "afd-new",
				"issuanceTime":  "2026-06-13T20:00:00Z",
				"issuingOffice": "KIWX",
				"productCode":   "AFD",
				"productText":   sampleAFD,
			})
		case "/products/hwo-new":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":            "hwo-new",
				"issuanceTime":  "2026-06-13T10:00:00Z",
				"issuingOffice": "KIWX",
				"productCode":   "HWO",
				"productText":   sampleHWO,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ch, err := cache.NewWithDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cl := NewClient(srv.URL)
	payload, err := cl.Fetch(context.Background(), 41.0793, -85.1394, "Fort Wayne, IN", ch, Options{
		IncludeAFD: true,
		IncludeHWO: true,
	})
	if err != nil {
		t.Fatalf("Fetch error: %v", err)
	}
	if payload.WFO != "IWX" || payload.AFD == nil || payload.HWO == nil {
		t.Fatalf("unexpected payload: %+v", payload)
	}
	if payload.AFD.RawText != "" {
		t.Errorf("expected RawText stripped when IncludeRaw=false")
	}

	firstHits := hits.Load()
	if firstHits != 5 {
		t.Fatalf("hits = %d, want 5", firstHits)
	}

	// Second call should hit cache completely (0 extra HTTP calls).
	payload2, err := cl.Fetch(context.Background(), 41.0793, -85.1394, "Fort Wayne, IN", ch, Options{
		IncludeAFD: true,
		IncludeHWO: true,
		IncludeRaw: true,
	})
	if err != nil {
		t.Fatalf("cached Fetch error: %v", err)
	}
	if hits.Load() != firstHits {
		t.Errorf("expected cached call to make 0 HTTP requests, got %d extra", hits.Load()-firstHits)
	}
	if payload2.AFD.RawText == "" {
		t.Errorf("expected RawText populated when IncludeRaw=true")
	}
}

func TestClientFetch_PartialDegradation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/points/41.0793,-85.1394":
			_ = json.NewEncoder(w).Encode(map[string]any{"properties": map[string]any{"cwa": "IWX"}})
		case "/products/types/AFD/locations/IWX":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"@graph": []map[string]any{{"id": "afd-1", "issuanceTime": "2026-06-13T20:00:00Z"}},
			})
		case "/products/afd-1":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "afd-1", "productText": sampleAFD})
		case "/products/types/HWO/locations/IWX":
			http.Error(w, "upstream down", http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl := NewClient(srv.URL)
	payload, err := cl.Fetch(context.Background(), 41.0793, -85.1394, "Fort Wayne, IN", cache.NewNoOp(), Options{IncludeAFD: true, IncludeHWO: true})
	if err != nil {
		t.Fatalf("expected partial success when HWO fails, got err: %v", err)
	}
	if payload.AFD == nil || payload.HWO != nil || len(payload.Warnings) == 0 {
		t.Fatalf("unexpected partial payload: %+v", payload)
	}
}
