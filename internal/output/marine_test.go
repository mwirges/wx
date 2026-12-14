package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mwirges/wx/internal/models"
)

func TestRenderMarineTo_JSONAndPretty(t *testing.T) {
	now := time.Date(2026, 6, 13, 18, 0, 0, 0, time.UTC)
	wvM := 1.2
	wvFT := 3.9
	wtF := 63.0
	rep := &models.MarineReport{
		Location:      "Milwaukee, WI",
		MaxDistanceKM: 150,
		FetchedAt:     now,
		TideStation: &models.TideStation{
			ID:         "9087057",
			Name:       "Milwaukee",
			DistanceMI: 4.5,
			Datum:      "MLLW",
			Predictions: []models.TideEvent{
				{Time: "2026-06-13 12:15", Type: "High", HeightFT: 3.45, HeightM: 1.05},
			},
		},
		Buoy: &models.BuoyObservation{
			StationID:    "45007",
			DistanceMI:   42.0,
			ObservedAt:   now,
			WaveHeightM:  &wvM,
			WaveHeightFT: &wvFT,
			WaterTempF:   &wtF,
		},
	}

	var jb bytes.Buffer
	if err := RenderMarineTo(&jb, rep, MarineOptions{ForceJSON: true}); err != nil {
		t.Fatal(err)
	}
	var decoded models.MarineReport
	if err := json.Unmarshal(jb.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.TideStation == nil || decoded.Buoy == nil {
		t.Fatalf("decoded = %+v", decoded)
	}

	var pb bytes.Buffer
	if err := RenderMarineTo(&pb, rep, MarineOptions{ForcePretty: true}); err != nil {
		t.Fatal(err)
	}
	out := pb.String()
	for _, want := range []string{"Milwaukee", "9087057", "45007", "3.9 ft", "63.0°F"} {
		if !strings.Contains(out, want) {
			t.Errorf("pretty output missing %q\n%s", want, out)
		}
	}
}
