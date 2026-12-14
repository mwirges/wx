package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mwirges/wx/internal/models"
)

func TestRenderBriefingTo_JSONAndPretty(t *testing.T) {
	now := time.Date(2026, 6, 13, 20, 0, 0, 0, time.UTC)
	payload := &models.BriefingPayload{
		Location:  "Fort Wayne, IN",
		Latitude:  41.08,
		Longitude: -85.14,
		WFO:       "IWX",
		FetchedAt: now,
		AFD: &models.AFDReport{
			ProductID:  "afd-1",
			WFO:        "IWX",
			IssuedAt:   now,
			Synopsis:   "Quiet ridge over the Great Lakes.",
			ShortTerm:  "Clear and mild tonight.",
			LongTerm:   "Storm chances return Tuesday.",
			Aviation:   "VFR through the period.",
			Forecaster: "Smith",
		},
		HWO: &models.HWOReport{
			ProductID: "hwo-1",
			WFO:       "IWX",
			IssuedAt:  now,
			Day1:      "No hazardous weather is expected at this time.",
			Days2To7:  "Scattered thunderstorms Tuesday.",
			NoHazards: false,
		},
	}

	var jsonBuf bytes.Buffer
	if err := RenderBriefingTo(&jsonBuf, payload, BriefingOptions{ForceJSON: true}); err != nil {
		t.Fatalf("RenderBriefingTo JSON error: %v", err)
	}
	var decoded models.BriefingPayload
	if err := json.Unmarshal(jsonBuf.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if decoded.WFO != "IWX" || decoded.AFD == nil || decoded.HWO == nil {
		t.Fatalf("decoded = %+v", decoded)
	}

	var prettyBuf bytes.Buffer
	if err := RenderBriefingTo(&prettyBuf, payload, BriefingOptions{ForcePretty: true}); err != nil {
		t.Fatalf("RenderBriefingTo pretty error: %v", err)
	}
	out := prettyBuf.String()
	for _, want := range []string{"WFO IWX", "Synopsis", "Quiet ridge", "Short Term", "Aviation", "Day 1", "Days 2–7", "Smith"} {
		if !strings.Contains(out, want) {
			t.Errorf("pretty output missing %q\n%s", want, out)
		}
	}
}
