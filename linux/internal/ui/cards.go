package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/mwirges/wx/linux/internal/present"
	"github.com/mwirges/wx/linux/internal/store"
)

func fillEphemeris(body *fyne.Container, st *store.Store) {
	clearBox(body)
	astro := resolveMap(st.Payload, "astronomy")
	if len(astro) == 0 {
		addLine(body, "Solar & lunar ephemeris unavailable", "muted")
		return
	}
	elev, hasElev := present.AsFloat(astro["solar_elevation_deg"])
	az, hasAz := present.AsFloat(astro["solar_azimuth_deg"])
	elevStr := "—"
	if hasElev {
		sign := ""
		if elev >= 0 {
			sign = "+"
		}
		elevStr = fmt.Sprintf("%s%.1f°", sign, elev)
	}
	azStr := ""
	if hasAz {
		azStr = fmt.Sprintf("%.0f° %s", az, compassFromDeg(az))
	}
	regime := present.AsString(astro["current_period"])
	if regime == "" {
		switch {
		case present.AsBool(astro["is_polar_day"]):
			regime = "Polar Day"
		case present.AsBool(astro["is_polar_night"]):
			regime = "Polar Night"
		default:
			regime = "Daylight"
		}
	}
	regimeRole := "ok"
	if elev < 0 && hasElev {
		regimeRole = "kicker"
	} else if strings.Contains(strings.ToLower(regime), "golden") || strings.Contains(strings.ToLower(regime), "twilight") {
		regimeRole = "watch"
	}

	left := container.NewVBox(
		tight("SOLAR ELEVATION", "tag"),
		container.NewHBox(line(elevStr, "tile"), tight(azStr, "muted")),
	)
	body.Add(container.NewBorder(nil, nil, left, statusBadge(strings.ToUpper(regime), regimeRole), layoutSpacer()))

	// Vector solar horizon arc
	body.Add(newSolarArcWidget(elev, hasElev, az, hasAz))

	var tiles []fyne.CanvasObject
	if present.AsBool(astro["is_polar_day"]) {
		tiles = append(tiles, metricTile("Solar Day", "Polar Day (24h)"))
	} else if present.AsBool(astro["is_polar_night"]) {
		tiles = append(tiles, metricTile("Solar Day", "Polar Night (0h)"))
	} else {
		if sr := clockFromISO(present.AsString(astro["sunrise"])); sr != "" {
			tiles = append(tiles, metricTile("Sunrise", sr))
		}
		if sn := clockFromISO(present.AsString(astro["solar_noon"])); sn != "" {
			tiles = append(tiles, metricTile("Solar Noon", sn))
		}
		if ss := clockFromISO(present.AsString(astro["sunset"])); ss != "" {
			tiles = append(tiles, metricTile("Sunset", ss))
		}
		if dl := present.AsString(astro["day_length"]); dl != "" {
			tiles = append(tiles, metricTile("Daylight", dl))
		}
	}
	if cd := clockFromISO(present.AsString(astro["civil_dawn"])); cd != "" {
		if cdu := clockFromISO(present.AsString(astro["civil_dusk"])); cdu != "" {
			tiles = append(tiles, metricTile("Civil Twilight", cd+"–"+cdu))
		}
	}
	if ghs := clockFromISO(present.AsString(astro["golden_hour_morning_start"])); ghs != "" {
		if ghe := clockFromISO(present.AsString(astro["golden_hour_morning_end"])); ghe != "" {
			tiles = append(tiles, metricTile("AM Golden", ghs+"–"+ghe))
		}
	}
	if ghs := clockFromISO(present.AsString(astro["golden_hour_evening_start"])); ghs != "" {
		if ghe := clockFromISO(present.AsString(astro["golden_hour_evening_end"])); ghe != "" {
			tiles = append(tiles, metricTile("PM Golden", ghs+"–"+ghe))
		}
	}
	if len(tiles) > 0 {
		body.Add(container.NewGridWithColumns(2, tiles...))
	}

	// Lunar row
	moonPhase := present.AsString(astro["moon_phase"])
	if moonPhase != "" {
		var moonMeta []string
		if illum, ok := present.AsFloat(astro["moon_illumination_pct"]); ok {
			moonMeta = append(moonMeta, fmt.Sprintf("%.0f%% illuminated", illum))
		}
		if age, ok := present.AsFloat(astro["moon_age_days"]); ok {
			moonMeta = append(moonMeta, fmt.Sprintf("%.1fd age", age))
		}
		row := container.NewVBox(
			line("Lunar Phase: "+moonPhase, "place"),
		)
		if len(moonMeta) > 0 {
			addLine(row, strings.Join(moonMeta, "  ·  "), "muted")
		}
		body.Add(glassRow(colGold, row))
	}

	if sw := present.Map(astro["space_weather"]); len(sw) > 0 {
		if kp, ok := present.AsFloat(sw["kp_index"]); ok {
			scale := present.AsString(sw["g_scale"])
			if scale == "" {
				scale = "Quiet"
			}
			addLine(body, fmt.Sprintf("Geomagnetic Kp %.1f · %s", kp, scale), "tag")
		}
	}
}

func fillAirQuality(body *fyne.Container, st *store.Store) {
	clearBox(body)
	aq := resolveMap(st.Payload, "air_quality")
	if len(aq) == 0 {
		addLine(body, "Air quality telemetry unavailable", "muted")
		return
	}
	aqiVal, hasAQI := present.AsFloat(aq["aqi"])
	aqiInt := int(math.Round(aqiVal))
	cat := present.AsString(aq["category"])
	if cat == "" {
		cat = aqiCategoryName(aqiInt)
	}
	role := aqiRole(aqiInt)
	valText := "—"
	if hasAQI {
		valText = fmt.Sprintf("%d / 500", aqiInt)
	}
	left := container.NewVBox(tight("US EPA AQI", "tag"), line(valText, "tile"))
	right := container.NewVBox(statusBadge(strings.ToUpper(cat), role))
	if uv, ok := present.AsFloat(aq["uv_index"]); ok {
		uvCat := present.AsString(aq["uv_category"])
		if uvCat == "" {
			uvCat = uvCategoryName(uv)
		}
		right.Add(tight(fmt.Sprintf("UV %.1f · %s", uv, uvCat), "kicker"))
	}
	body.Add(container.NewBorder(nil, nil, left, right, layoutSpacer()))

	if hasAQI {
		body.Add(newAQISpectrumBar(aqiInt))
	}

	pm25, hasPM25 := present.AsFloat(aq["pm2_5"])
	smokeAdv := strings.TrimSpace(present.AsString(aq["smoke_advisory"]))
	if smokeAdv != "" || (hasPM25 && pm25 >= 35.5) {
		msg := smokeAdv
		if msg == "" {
			msg = fmt.Sprintf("Elevated PM2.5 smoke particulates (%.1f μg/m³).", pm25)
		}
		smokeBox := container.NewVBox(
			line("WILDFIRE SMOKE / PLUME DETECTED", "watch"),
			line(msg, "muted"),
		)
		body.Add(glassRow(colAmber, smokeBox))
	}

	if adv := strings.TrimSpace(present.AsString(aq["health_advisory"])); adv != "" {
		addLine(body, adv, "muted")
	}

	var tiles []fyne.CanvasObject
	if hasPM25 {
		tiles = append(tiles, metricTile("PM2.5", fmt.Sprintf("%.1f μg/m³", pm25)))
	}
	if pm10, ok := present.AsFloat(aq["pm10"]); ok {
		tiles = append(tiles, metricTile("PM10", fmt.Sprintf("%.1f μg/m³", pm10)))
	}
	if o3, ok := present.AsFloat(aq["ozone"]); ok {
		tiles = append(tiles, metricTile("Ozone O3", fmt.Sprintf("%.0f μg/m³", o3)))
	}
	if no2, ok := present.AsFloat(aq["no2"]); ok {
		tiles = append(tiles, metricTile("NO2", fmt.Sprintf("%.1f μg/m³", no2)))
	}
	if co, ok := present.AsFloat(aq["co"]); ok {
		tiles = append(tiles, metricTile("CO", fmt.Sprintf("%.0f μg/m³", co)))
	}
	if so2, ok := present.AsFloat(aq["so2"]); ok {
		tiles = append(tiles, metricTile("SO2", fmt.Sprintf("%.1f μg/m³", so2)))
	}
	if len(tiles) > 0 {
		body.Add(container.NewGridWithColumns(2, tiles...))
	}
}

func fillOutdoorWindow(body *fyne.Container, st *store.Store) {
	clearBox(body)
	// Activity selector bar
	act := st.WindowActivity
	if act == "" {
		act = "general"
	}
	activities := []struct{ id, label string }{
		{"general", "General"},
		{"run", "Run"},
		{"walk", "Walk"},
		{"golf", "Golf"},
		{"bike", "Bike"},
	}
	var pills []fyne.CanvasObject
	for _, a := range activities {
		id := a.id
		p := newModePill(a.label, func() {
			if st != nil {
				st.RefreshWindow(id)
			}
		})
		p.Active = id == act
		pills = append(pills, p)
	}
	body.Add(container.NewHScroll(container.NewHBox(pills...)))

	if st.WindowLoading {
		addLine(body, "Scoring outdoor activity windows…", "kicker")
	}
	if st.WindowError != "" {
		addLine(body, st.WindowError, "alert")
	}

	win := resolveBestWindow(st)
	if len(win) == 0 {
		addLine(body, "Outdoor activity window unavailable", "muted")
		return
	}

	score, _ := present.AsFloat(win["score"])
	rating := present.AsString(win["rating"])
	if rating == "" {
		rating = "Scored"
	}
	role := "ok"
	if score < 50 {
		role = "alert"
	} else if score < 70 {
		role = "watch"
	}
	startStr := clockFromISO(present.AsString(win["start_time"]))
	endStr := clockFromISO(present.AsString(win["end_time"]))
	span := strings.TrimSpace(startStr + " – " + endStr)
	if span == "–" {
		span = "Upcoming Window"
	}
	dur, _ := present.AsFloat(win["duration_minutes"])
	if dur > 0 {
		span += fmt.Sprintf(" (%.0fm)", dur)
	}
	topRow := container.NewHBox(statusBadge(fmt.Sprintf("%.0f/100 · %s", score, strings.ToUpper(rating)), role))
	if present.AsBool(win["is_golden_hour"]) {
		topRow.Add(tight("GOLDEN HOUR", "watch"))
	}
	body.Add(topRow)
	addLine(body, span, "place")
	if summary := present.AsString(win["summary"]); summary != "" {
		addLine(body, summary, "muted")
	}

	var tiles []fyne.CanvasObject
	if st.Units == "metric" {
		if tc, ok := present.AsFloat(win["temperature_c"]); ok {
			tiles = append(tiles, metricTile("Temp", fmt.Sprintf("%.0f°C", tc)))
		}
		if wc, ok := present.AsFloat(win["wind_kph"]); ok {
			tiles = append(tiles, metricTile("Wind", fmt.Sprintf("%.0f km/h", wc)))
		}
	} else {
		if tf, ok := present.AsFloat(win["temperature_f"]); ok {
			tiles = append(tiles, metricTile("Temp", fmt.Sprintf("%.0f°F", tf)))
		}
		if wf, ok := present.AsFloat(win["wind_mph"]); ok {
			tiles = append(tiles, metricTile("Wind", fmt.Sprintf("%.0f mph", wf)))
		}
	}
	if prob, ok := present.AsFloat(win["precip_probability"]); ok {
		tiles = append(tiles, metricTile("Precip", fmt.Sprintf("%.0f%%", prob)))
	}
	if uv, ok := present.AsFloat(win["uv_index"]); ok {
		tiles = append(tiles, metricTile("UV Index", fmt.Sprintf("%.1f", uv)))
	}
	if len(tiles) > 0 {
		body.Add(container.NewGridWithColumns(2, tiles...))
	}

	for _, r := range present.Slice(win["reasons"]) {
		if reason := strings.TrimSpace(present.AsString(r)); reason != "" {
			addLine(body, "• "+reason, "tag")
		}
	}
}

func resolveBestWindow(st *store.Store) map[string]any {
	if st.WindowPayload != nil {
		if best := present.Map(st.WindowPayload["best_window"]); len(best) > 0 {
			return best
		}
		for _, item := range present.Slice(st.WindowPayload["windows"]) {
			if m := present.Map(item); len(m) > 0 {
				return m
			}
		}
	}
	if w := present.Map(present.Map(st.Payload)["outdoor_window"]); len(w) > 0 {
		return w
	}
	if w := present.Map(present.Map(present.Map(st.Payload)["forecast"])["outdoor_window"]); len(w) > 0 {
		return w
	}
	return nil
}

func resolveMap(payload map[string]any, key string) map[string]any {
	if payload == nil {
		return nil
	}
	if m := present.Map(payload[key]); len(m) > 0 {
		return m
	}
	if m := present.Map(present.Conditions(payload)[key]); len(m) > 0 {
		return m
	}
	return nil
}

func clockFromISO(raw string) string {
	t, ok := present.ParseISO(raw)
	if !ok {
		return ""
	}
	return t.In(time.Local).Format("3:04 PM")
}

func compassFromDeg(deg float64) string {
	dirs := []string{"N", "NNE", "NE", "ENE", "E", "ESE", "SE", "SSE", "S", "SSW", "SW", "WSW", "W", "WNW", "NW", "NNW"}
	idx := int(math.Mod(deg+11.25, 360)/22.5) % 16
	if idx < 0 {
		idx += 16
	}
	return dirs[idx]
}

func aqiCategoryName(aqi int) string {
	switch {
	case aqi <= 50:
		return "Good"
	case aqi <= 100:
		return "Moderate"
	case aqi <= 150:
		return "USG"
	case aqi <= 200:
		return "Unhealthy"
	case aqi <= 300:
		return "Very Unhealthy"
	default:
		return "Hazardous"
	}
}

func aqiRole(aqi int) string {
	switch {
	case aqi <= 50:
		return "ok"
	case aqi <= 150:
		return "watch"
	default:
		return "alert"
	}
}

func uvCategoryName(uv float64) string {
	switch {
	case uv < 3:
		return "Low"
	case uv < 6:
		return "Moderate"
	case uv < 8:
		return "High"
	case uv < 11:
		return "Very High"
	default:
		return "Extreme"
	}
}

// ── Vector Solar Horizon Arc ─────────────────────────────────────────────────

type solarArcWidget struct {
	widget.BaseWidget
	elev    float64
	hasElev bool
	az      float64
	hasAz   bool
}

func newSolarArcWidget(elev float64, hasElev bool, az float64, hasAz bool) *solarArcWidget {
	w := &solarArcWidget{elev: elev, hasElev: hasElev, az: az, hasAz: hasAz}
	w.ExtendBaseWidget(w)
	return w
}

func (w *solarArcWidget) CreateRenderer() fyne.WidgetRenderer {
	raster := canvas.NewRaster(func(pw, ph int) image.Image {
		return renderSolarArc(pw, ph, w.elev, w.hasElev, w.az, w.hasAz)
	})
	raster.ScaleMode = canvas.ImageScaleSmooth
	return &solarArcRenderer{w: w, raster: raster}
}

type solarArcRenderer struct {
	w      *solarArcWidget
	raster *canvas.Raster
}

func (r *solarArcRenderer) Layout(size fyne.Size) {
	r.raster.Move(fyne.NewPos(0, 0))
	r.raster.Resize(size)
}

func (r *solarArcRenderer) MinSize() fyne.Size               { return fyne.NewSize(120, 62) }
func (r *solarArcRenderer) Refresh()                         { r.raster.Refresh() }
func (r *solarArcRenderer) Objects() []fyne.CanvasObject     { return []fyne.CanvasObject{r.raster} }
func (r *solarArcRenderer) Destroy()                         {}

func renderSolarArc(w, h int, elev float64, hasElev bool, az float64, hasAz bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	if w < 24 || h < 20 {
		return img
	}
	horizonY := float64(h) * 0.56
	amp := float64(h) * 0.34

	// Subtle rounded field
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, withAlpha(colTileBG, 0x90))
		}
	}

	// Horizon line
	hy := int(horizonY)
	for x := 8; x < w-8; x++ {
		blendOver(img, x, hy, withAlpha(colCyan, 0x55))
	}

	// Sinusoidal solar curve across the frame
	spanW := float64(w - 20)
	prevX, prevY := 10, int(horizonY)
	for i := 0; i <= 120; i++ {
		t := float64(i) / 120.0
		px := 10.0 + t*spanW
		// Curve peaks in the middle (solar noon), dips at edges (night)
		py := horizonY - amp*math.Sin(math.Pi*(2*t-0.5))
		if py < horizonY {
			for fy := int(py); fy < hy; fy++ {
				blendOver(img, int(px), fy, withAlpha(colGold, 0x18))
			}
		}
		if i > 0 {
			drawThickLine(img, prevX, prevY, int(px), int(py), withAlpha(colGold, 0xC0))
		}
		prevX, prevY = int(px), int(py)
	}

	// Sun/moon marker positioned from solar elevation and azimuth
	if hasElev {
		// Map azimuth 0..360 -> t across curve (sunrise ~90->0.25, noon ~180->0.5, sunset ~270->0.75)
		t := 0.5
		if hasAz {
			t = math.Mod(az, 360.0) / 360.0
		} else {
			norm := math.Max(-1, math.Min(1, elev/70.0))
			t = 0.25 + 0.25*(norm+1)/2
		}
		mx := 10.0 + t*spanW
		my := horizonY - (math.Max(-75, math.Min(75, elev))/75.0)*amp
		markerCol := colGold
		if elev < 0 {
			markerCol = colCyan
		}
		fillDisc(img, mx, my, 7.5, withAlpha(markerCol, 0x45))
		fillDisc(img, mx, my, 4.2, markerCol)
	}
	return img
}

func drawThickLine(img *image.NRGBA, x0, y0, x1, y1 int, col color.NRGBA) {
	dx := math.Abs(float64(x1 - x0))
	dy := math.Abs(float64(y1 - y0))
	steps := int(math.Max(dx, dy))
	if steps == 0 {
		blendOver(img, x0, y0, col)
		return
	}
	for s := 0; s <= steps; s++ {
		t := float64(s) / float64(steps)
		x := int(float64(x0) + t*float64(x1-x0))
		y := int(float64(y0) + t*float64(y1-y0))
		blendOver(img, x, y, col)
		blendOver(img, x, y+1, withAlpha(col, col.A/2))
	}
}

// ── AQI Spectrum Bar ─────────────────────────────────────────────────────────

type aqiSpectrumBar struct {
	widget.BaseWidget
	aqi int
}

func newAQISpectrumBar(aqi int) *aqiSpectrumBar {
	b := &aqiSpectrumBar{aqi: aqi}
	b.ExtendBaseWidget(b)
	return b
}

func (b *aqiSpectrumBar) CreateRenderer() fyne.WidgetRenderer {
	raster := canvas.NewRaster(func(w, h int) image.Image {
		return renderAQIBar(w, h, b.aqi)
	})
	return &aqiBarRenderer{bar: b, raster: raster}
}

type aqiBarRenderer struct {
	bar    *aqiSpectrumBar
	raster *canvas.Raster
}

func (r *aqiBarRenderer) Layout(size fyne.Size) {
	r.raster.Move(fyne.NewPos(0, 0))
	r.raster.Resize(size)
}

func (r *aqiBarRenderer) MinSize() fyne.Size           { return fyne.NewSize(100, 14) }
func (r *aqiBarRenderer) Refresh()                     { r.raster.Refresh() }
func (r *aqiBarRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.raster} }
func (r *aqiBarRenderer) Destroy()                     {}

func renderAQIBar(w, h, aqi int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	if w < 12 || h < 6 {
		return img
	}
	tiers := []struct {
		max int
		col color.NRGBA
	}{
		{50, colGreen},
		{100, color.NRGBA{R: 0xFF, G: 0xD6, B: 0x0A, A: 0xFF}},
		{150, colAmber},
		{200, colRed},
		{300, color.NRGBA{R: 0xAF, G: 0x52, B: 0xDE, A: 0xFF}},
		{500, color.NRGBA{R: 0x9E, G: 0x1B, B: 0x42, A: 0xFF}},
	}
	barTop := h/2 - 3
	barBot := h/2 + 3
	segW := w / len(tiers)
	for i, tier := range tiers {
		x0 := i * segW
		x1 := (i + 1) * segW
		if i == len(tiers)-1 {
			x1 = w
		}
		fillRect(img, image.Rect(x0+1, barTop, x1-1, barBot), withAlpha(tier.col, 0xCC))
	}
	clamped := aqi
	if clamped < 0 {
		clamped = 0
	}
	if clamped > 500 {
		clamped = 500
	}
	pos := float64(clamped) / 500.0 * float64(w-4)
	mx := int(pos) + 2
	fillRect(img, image.Rect(mx-1, 1, mx+2, h-1), colText)
	return img
}
