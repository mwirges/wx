package window

import (
	"strings"
	"testing"
	"time"

	"github.com/mwirges/wx/internal/models"
)

func fptr(v float64) *float64 { return &v }
func iptr(v int) *int         { return &v }

func TestNormalizeActivity(t *testing.T) {
	cases := []struct {
		in   string
		want models.ActivityType
	}{
		{"", models.ActivityGeneral},
		{"general", models.ActivityGeneral},
		{"run", models.ActivityRun},
		{"Running", models.ActivityRun},
		{"golf", models.ActivityGolf},
		{"cycling", models.ActivityBike},
		{"walk", models.ActivityWalk},
	}
	for _, tc := range cases {
		got, err := NormalizeActivity(tc.in)
		if err != nil {
			t.Fatalf("NormalizeActivity(%q) err: %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("NormalizeActivity(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if _, err := NormalizeActivity("skydiving"); err == nil {
		t.Fatal("expected error for unknown activity")
	}
}

func TestAnalyze_DryVsRainyWindyExtremeAndNight(t *testing.T) {
	loc, _ := time.LoadLocation("America/New_York")
	base := time.Date(2026, 6, 13, 10, 0, 0, 0, loc)
	sr := time.Date(2026, 6, 13, 6, 0, 0, 0, loc)
	ss := time.Date(2026, 6, 13, 20, 30, 0, 0, loc)
	ghStart := time.Date(2026, 6, 13, 17, 0, 0, 0, loc)
	ghEnd := time.Date(2026, 6, 13, 18, 0, 0, 0, loc)

	periods := []models.Period{
		// 10 AM: rainy
		{StartTime: base, EndTime: base.Add(time.Hour), IsDaytime: true, TempC: 20, WindKPH: 10, ShortDesc: "Rain Showers", ProbabilityOfPrecipitation: fptr(80), HumidityPct: fptr(85)},
		// 11 AM: very windy
		{StartTime: base.Add(1 * time.Hour), EndTime: base.Add(2 * time.Hour), IsDaytime: true, TempC: 20, WindKPH: 48, ShortDesc: "Windy", ProbabilityOfPrecipitation: fptr(10), HumidityPct: fptr(50)},
		// 12 PM: extreme heat
		{StartTime: base.Add(2 * time.Hour), EndTime: base.Add(3 * time.Hour), IsDaytime: true, TempC: 38, WindKPH: 8, ShortDesc: "Hot", ProbabilityOfPrecipitation: fptr(0), HumidityPct: fptr(70)},
		// 5 PM & 6 PM: ideal dry window
		{StartTime: base.Add(7 * time.Hour), EndTime: base.Add(8 * time.Hour), IsDaytime: true, TempC: 16, WindKPH: 9.6, ShortDesc: "Sunny", ProbabilityOfPrecipitation: fptr(5), HumidityPct: fptr(45)},
		{StartTime: base.Add(8 * time.Hour), EndTime: base.Add(9 * time.Hour), IsDaytime: true, TempC: 17, WindKPH: 9.6, ShortDesc: "Mostly Clear", ProbabilityOfPrecipitation: fptr(5), HumidityPct: fptr(48)},
		// 11 PM: night
		{StartTime: base.Add(13 * time.Hour), EndTime: base.Add(14 * time.Hour), IsDaytime: false, TempC: 17, WindKPH: 6, ShortDesc: "Clear", ProbabilityOfPrecipitation: fptr(0), HumidityPct: fptr(55)},
	}

	rep := Analyze(Input{
		Location: "Fort Wayne, IN",
		Hourly:   periods,
		AirQuality: &models.AirQuality{
			AQI:     iptr(28),
			UVIndex: fptr(5),
		},
		Astronomy: &models.Astronomy{
			Sunrise:                &sr,
			Sunset:                 &ss,
			GoldenHourEveningStart: &ghStart,
			GoldenHourEveningEnd:   &ghEnd,
		},
		Activity: models.ActivityRun,
		Units:    "imperial",
		Now:      base.Add(-15 * time.Minute),
	})

	if rep.BestWindow == nil {
		t.Fatal("expected non-nil BestWindow")
	}
	if rep.BestWindow.StartTime.Hour() != 17 {
		t.Fatalf("expected 5 PM window to win, got %v (score %d)", rep.BestWindow.StartTime, rep.BestWindow.Score)
	}
	if rep.BestWindow.DurationMinutes != 90 {
		t.Errorf("expected 90-minute contiguous window, got %d", rep.BestWindow.DurationMinutes)
	}
	if !strings.Contains(rep.Headline, "Best window:") || !strings.Contains(rep.Headline, "dry") || !strings.Contains(rep.Headline, "AQI 28") {
		t.Errorf("unexpected headline: %q", rep.Headline)
	}
	if rep.BestWindow.Score < 80 {
		t.Errorf("expected high score for ideal window, got %d", rep.BestWindow.Score)
	}

	// Verify extreme cold ranks low
	coldRep := Analyze(Input{
		Location: "Arctic Test",
		Hourly: []models.Period{
			{StartTime: base, EndTime: base.Add(time.Hour), IsDaytime: true, TempC: -22, WindKPH: 32, ShortDesc: "Frigid", ProbabilityOfPrecipitation: fptr(0), HumidityPct: fptr(50)},
		},
		Activity: models.ActivityBike,
		Units:    "metric",
		Now:      base.Add(-5 * time.Minute),
	})
	if coldRep.BestWindow == nil || coldRep.BestWindow.Score >= 40 {
		t.Fatalf("expected extreme cold/windy score < 40, got %+v", coldRep.BestWindow)
	}
	if !strings.Contains(coldRep.BestWindow.Summary, "°C") || !strings.Contains(coldRep.BestWindow.Summary, "km/h") {
		t.Errorf("expected metric formatting, got %q", coldRep.BestWindow.Summary)
	}
}

func TestAnalyze_NowcastActivePrecipPenalized(t *testing.T) {
	base := time.Date(2026, 6, 13, 14, 0, 0, 0, time.UTC)
	rep := Analyze(Input{
		Hourly: []models.Period{
			{StartTime: base, EndTime: base.Add(time.Hour), IsDaytime: true, TempC: 20, WindKPH: 8, ShortDesc: "Partly Cloudy", ProbabilityOfPrecipitation: fptr(10)},
			{StartTime: base.Add(time.Hour), EndTime: base.Add(2 * time.Hour), IsDaytime: true, TempC: 20, WindKPH: 8, ShortDesc: "Sunny", ProbabilityOfPrecipitation: fptr(0)},
		},
		Nowcast: &models.Nowcast{
			Intervals: []models.PrecipInterval{
				{StartTime: base, EndTime: base.Add(30 * time.Minute), Probability: 90, RateMMH: 3.5},
			},
		},
		Activity: models.ActivityGeneral,
		Now:      base.Add(-5 * time.Minute),
	})
	if rep.BestWindow == nil || rep.BestWindow.StartTime.Equal(base) {
		t.Fatalf("expected nowcast rainy first hour to lose to dry second hour; got %+v", rep.BestWindow)
	}
}
