package nws

import (
	"regexp"
	"strconv"
	"strings"
)

var metarWindRe = regexp.MustCompile(`^(VRB|\d{3})(\d{2,3})(?:G(\d{2,3}))?(KT|MPS|KMH)$`)

// parseMETARWind extracts sustained wind speed (km/h), optional gust speed (km/h),
// and optional wind direction (degrees 0–360) from the main body of a METAR raw message.
// It stops before any "RMK" token so remarks like "PK WND 23028/1439" are ignored.
func parseMETARWind(raw string) (speedKPH, gustKPH, dirDeg *float64) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil, nil
	}

	for _, tok := range strings.Fields(raw) {
		if strings.EqualFold(tok, "RMK") {
			break
		}
		m := metarWindRe.FindStringSubmatch(strings.ToUpper(tok))
		if m == nil {
			continue
		}

		var dir *float64
		if m[1] != "VRB" {
			d, err := strconv.Atoi(m[1])
			if err != nil || d > 360 {
				continue
			}
			if d > 0 {
				df := float64(d)
				dir = &df
			}
		}

		speedVal, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}

		factor := 1.0
		switch m[4] {
		case "KT":
			factor = 1.852
		case "MPS":
			factor = 3.6
		case "KMH":
			factor = 1.0
		}

		s := float64(speedVal) * factor
		speedKPH = &s

		if m[3] != "" {
			if gustVal, err := strconv.Atoi(m[3]); err == nil && gustVal > 0 {
				g := float64(gustVal) * factor
				gustKPH = &g
			}
		}

		return speedKPH, gustKPH, dir
	}

	return nil, nil, nil
}
