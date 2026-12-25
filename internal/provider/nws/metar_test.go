package nws

import (
	"math"
	"testing"
)

func almostEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestParseMETARWind(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantSpeed *float64
		wantGust  *float64
		wantDir   *float64
	}{
		{
			name:      "sustained and gust with PK WND remark",
			raw:       "KFWA 251454Z 24019G28KT 10SM FEW025 FEW200 M04/M09 A2996 RMK AO2 PK WND 23028/1439 SLP155",
			wantSpeed: ptr(19 * 1.852),
			wantGust:  ptr(28 * 1.852),
			wantDir:   ptr(240.0),
		},
		{
			name:      "steady wind ignoring RMK PK WND",
			raw:       "KFWA 251354Z 24014KT 10SM FEW200 M05/M09 A2994 RMK AO2 PK WND 24026/1323 SLP149",
			wantSpeed: ptr(14 * 1.852),
			wantGust:  nil,
			wantDir:   ptr(240.0),
		},
		{
			name:      "calm wind",
			raw:       "KDEN 251200Z 00000KT 10SM CLR 02/M04 A3012",
			wantSpeed: ptr(0.0),
			wantGust:  nil,
			wantDir:   nil,
		},
		{
			name:      "variable steady wind",
			raw:       "KORD 251200Z VRB05KT 10SM FEW050 01/M05 A3000",
			wantSpeed: ptr(5 * 1.852),
			wantGust:  nil,
			wantDir:   nil,
		},
		{
			name:      "variable gusty wind",
			raw:       "KORD 251200Z VRB10G18KT 10SM FEW050 01/M05 A3000",
			wantSpeed: ptr(10 * 1.852),
			wantGust:  ptr(18 * 1.852),
			wantDir:   nil,
		},
		{
			name:      "three digit speed and gust",
			raw:       "KMIA 251200Z 180105G125KT 1SM +RA OVC005",
			wantSpeed: ptr(105 * 1.852),
			wantGust:  ptr(125 * 1.852),
			wantDir:   ptr(180.0),
		},
		{
			name:      "meters per second",
			raw:       "UUEE 251200Z 27008MPS 9999 SCT030 M02/M06 Q1018",
			wantSpeed: ptr(8 * 3.6),
			wantGust:  nil,
			wantDir:   ptr(270.0),
		},
		{
			name:      "kmh unit",
			raw:       "CYVR 251200Z 09015G25KMH 15SM FEW040 05/02",
			wantSpeed: ptr(15.0),
			wantGust:  ptr(25.0),
			wantDir:   ptr(90.0),
		},
		{
			name:      "invalid direction rejected",
			raw:       "KXYZ 251200Z 37015KT 10SM CLR",
			wantSpeed: nil,
			wantGust:  nil,
			wantDir:   nil,
		},
		{
			name:      "wind group only in remarks ignored",
			raw:       "KXYZ 251200Z 10SM CLR RMK 24019G28KT",
			wantSpeed: nil,
			wantGust:  nil,
			wantDir:   nil,
		},
		{
			name:      "empty raw message",
			raw:       "",
			wantSpeed: nil,
			wantGust:  nil,
			wantDir:   nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotSpeed, gotGust, gotDir := parseMETARWind(tc.raw)
			checkOptFloat(t, "speedKPH", gotSpeed, tc.wantSpeed)
			checkOptFloat(t, "gustKPH", gotGust, tc.wantGust)
			checkOptFloat(t, "dirDeg", gotDir, tc.wantDir)
		})
	}
}

func ptr(v float64) *float64 { return &v }

func checkOptFloat(t *testing.T, name string, got, want *float64) {
	t.Helper()
	if (got == nil) != (want == nil) {
		t.Errorf("%s = %v, want %v", name, fmtOpt(got), fmtOpt(want))
		return
	}
	if got != nil && !almostEqual(*got, *want, 0.001) {
		t.Errorf("%s = %.4f, want %.4f", name, *got, *want)
	}
}

func fmtOpt(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}
