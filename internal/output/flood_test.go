package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mwirges/wx/internal/models"
)

func TestRenderFloodTo_JSONAndPretty(t *testing.T) {
	now := time.Date(2026, 6, 13, 18, 0, 0, 0, time.UTC)
	obs := 14.2
	fcst := 17.8
	act := 14.0
	min := 17.0
	rep := &models.FloodReport{
		Location:        "Fort Wayne, IN",
		RadiusKM:        80,
		FetchedAt:       now,
		HighestCategory: "Minor",
		Gauges: []models.FloodGauge{
			{
				ID:                "FTWI3",
				Name:              "Maumee River at Fort Wayne",
				DistanceMI:        1.2,
				DistanceKM:        1.9,
				ObservedStage:     &obs,
				ObservedStageUnit: "ft",
				ObservedCategory:  "Action",
				ForecastPeakStage: &fcst,
				ForecastPeakUnit:  "ft",
				ForecastPeakTime:  &now,
				ForecastCategory:  "Minor",
				Thresholds:        models.FloodThresholds{StageUnit: "ft", Action: &act, Minor: &min},
			},
		},
	}

	var jb bytes.Buffer
	if err := RenderFloodTo(&jb, rep, FloodOptions{ForceJSON: true}); err != nil {
		t.Fatal(err)
	}
	var decoded models.FloodReport
	if err := json.Unmarshal(jb.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.HighestCategory != "Minor" || len(decoded.Gauges) != 1 {
		t.Fatalf("decoded = %+v", decoded)
	}

	var pb bytes.Buffer
	if err := RenderFloodTo(&pb, rep, FloodOptions{ForcePretty: true}); err != nil {
		t.Fatal(err)
	}
	out := pb.String()
	for _, want := range []string{"Maumee River at Fort Wayne", "FTWI3", "14.20 ft", "17.80 ft", "MINOR", "ACTION"} {
		if !strings.Contains(out, want) {
			t.Errorf("pretty output missing %q\n%s", want, out)
		}
	}
}
