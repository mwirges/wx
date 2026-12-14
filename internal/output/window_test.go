package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mwirges/wx/internal/models"
)

func TestRenderWindowTo_JSONAndPretty(t *testing.T) {
	now := time.Date(2026, 6, 13, 17, 0, 0, 0, time.Local)
	aqi := 28
	rep := &models.WindowReport{
		Location:    "Fort Wayne, IN",
		Activity:    "run",
		GeneratedAt: now.UTC(),
		Headline:    "Best window: 5:00–6:30 PM · 68°F, 6 mph, dry, AQI 28",
		BestWindow: &models.OutdoorWindow{
			StartTime:       now,
			EndTime:         now.Add(90 * time.Minute),
			DurationMinutes: 90,
			Activity:        "run",
			Score:           94,
			Rating:          "Ideal",
			TempC:           20,
			TempF:           68,
			WindKPH:         9.7,
			WindMPH:         6,
			PrecipProb:      5,
			AQI:             &aqi,
			IsDaylight:      true,
			IsGoldenHour:    true,
			Summary:         "Best window: 5:00–6:30 PM · 68°F, 6 mph, dry, AQI 28",
			Reasons:         []string{"comfortable temperature", "dry", "golden hour"},
		},
	}
	rep.Windows = []models.OutdoorWindow{*rep.BestWindow}

	var jb bytes.Buffer
	if err := RenderWindowTo(&jb, rep, WindowOptions{ForceJSON: true}); err != nil {
		t.Fatalf("JSON error: %v", err)
	}
	var decoded models.WindowReport
	if err := json.Unmarshal(jb.Bytes(), &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.BestWindow == nil || decoded.BestWindow.Score != 94 {
		t.Fatalf("decoded = %+v", decoded)
	}

	var pb bytes.Buffer
	if err := RenderWindowTo(&pb, rep, WindowOptions{ForcePretty: true, Units: "imperial"}); err != nil {
		t.Fatalf("Pretty error: %v", err)
	}
	out := pb.String()
	for _, want := range []string{"Outdoor Activity Windows", "Best window:", "94/100 Ideal", "68°F", "AQI 28", "Golden Hour"} {
		if !strings.Contains(out, want) {
			t.Errorf("pretty output missing %q\n%s", want, out)
		}
	}
}

func TestBuildJSONOutput_IncludesOutdoorWindow(t *testing.T) {
	now := time.Date(2026, 6, 13, 17, 0, 0, 0, time.UTC)
	out := buildJSONOutput(RenderData{
		Forecast: &models.Forecast{
			GeneratedAt: now,
			Periods:     []models.Period{{Name: "5 PM", StartTime: now, TempC: 20}},
			OutdoorWindow: &models.OutdoorWindow{
				StartTime:       now,
				EndTime:         now.Add(90 * time.Minute),
				DurationMinutes: 90,
				Activity:        "general",
				Score:           92,
				Rating:          "Ideal",
				Summary:         "Best window: 5:00–6:30 PM · 68°F, 6 mph, dry",
			},
		},
	}, RenderOptions{Units: "imperial"})
	if out.OutdoorWindow == nil || out.OutdoorWindow.Score != 92 {
		t.Fatalf("expected top-level OutdoorWindow, got %+v", out.OutdoorWindow)
	}
	if out.Forecast == nil || out.Forecast.OutdoorWindow == nil {
		t.Fatalf("expected Forecast.OutdoorWindow, got %+v", out.Forecast)
	}
}
