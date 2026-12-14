package ui

import (
	"fmt"
	"net/url"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/mwirges/wx/linux/internal/present"
	"github.com/mwirges/wx/linux/internal/store"
)

// OutlookView renders CPC JSON and WFO Briefing (AFD/HWO) from the CLI.
type OutlookView struct {
	Root     fyne.CanvasObject
	body     *fyne.Container
	briefing *fyne.Container
	store    *store.Store
}

// NewOutlookView builds the outlook page.
func NewOutlookView() *OutlookView {
	return NewOutlookViewWithStore(nil)
}

// NewOutlookViewWithStore builds the outlook page wired to store refresh actions.
func NewOutlookViewWithStore(st *store.Store) *OutlookView {
	v := &OutlookView{
		body:     container.NewVBox(),
		briefing: container.NewVBox(),
		store:    st,
	}
	v.Root = container.NewVBox(
		sectionCard("wx.outlooks", "NOAA Climate Prediction Center (CPC)", "CPC.OUTLOOK", v.body),
		sectionCard("wx.briefing", "NWS WFO Briefing · AFD & HWO", "NWS.WFO", v.briefing),
	)
	return v
}

// Refresh paints the outlook and WFO briefing payloads.
func (v *OutlookView) Refresh(st *store.Store) {
	v.refreshCPC(st)
	v.refreshBriefing(st)
}

func (v *OutlookView) refreshCPC(st *store.Store) {
	clearBox(v.body)
	if st.OutlookError != "" {
		addLine(v.body, st.OutlookError, "alert")
	}
	payload := st.Outlook
	if len(payload) == 0 {
		addLine(v.body, "Outlooks load while the desk is open.", "muted")
		return
	}
	if place := present.AsString(payload["location"]); place != "" {
		addLine(v.body, strings.ToUpper(place), "kicker")
	}
	shift := present.Map(payload["pattern_shift"])
	if summary := present.AsString(shift["summary"]); summary != "" {
		role := "muted"
		accent := colCyan
		if present.AsBool(shift["has_shift"]) {
			role = "watch"
			accent = colAmber
		}
		shiftBox := container.NewVBox(line(summary, role))
		var meta []string
		if ts := present.AsString(shift["temp_shift"]); ts != "" {
			meta = append(meta, "Temp: "+ts)
		}
		if ps := present.AsString(shift["precip_shift"]); ps != "" {
			meta = append(meta, "Precip: "+ps)
		}
		if conf := present.AsString(shift["confidence"]); conf != "" {
			meta = append(meta, "Confidence: "+conf)
		}
		if len(meta) > 0 {
			addLine(shiftBox, strings.Join(meta, "  ·  "), "tag")
		}
		v.body.Add(glassRow(accent, shiftBox))
	}
	drought := present.Map(payload["drought"])
	if status := present.AsString(drought["status"]); status != "" {
		extra := ""
		if target := present.AsString(drought["target"]); target != "" {
			extra = " (" + target + ")"
		}
		v.body.Add(glassRow(colGold, line("Drought: "+status+extra, "muted")))
	}
	for _, item := range present.Slice(payload["outlooks"]) {
		row := present.Map(item)
		if row == nil {
			continue
		}
		horizon := present.AsString(row["horizon"])
		if horizon == "" {
			horizon = "Outlook"
		}
		temp := strings.TrimSpace(orDash(present.AsString(row["temp_category"])) + " " + pct(row["temp_probability"]))
		precip := strings.TrimSpace(orDash(present.AsString(row["precip_category"])) + " " + pct(row["precip_probability"]))
		box := container.NewVBox(line(fmt.Sprintf("%s   Temp %s   Precip %s", horizon, temp, precip), ""))
		sDate := shortDate(present.AsString(row["start_date"]))
		eDate := shortDate(present.AsString(row["end_date"]))
		if sDate != "" && eDate != "" {
			addLine(box, sDate+" – "+eDate, "tag")
		}
		v.body.Add(glassRow(colCyan, box))
	}
}

func (v *OutlookView) refreshBriefing(st *store.Store) {
	clearBox(v.briefing)
	if v.store != nil {
		v.briefing.Add(container.NewHBox(newActionChip("REFRESH BRIEFING", func() { v.store.RefreshBriefing() })))
	}
	if st.BriefingLoading {
		addLine(v.briefing, "Fetching WFO Area Forecast Discussion & Hazardous Weather Outlook…", "kicker")
	}
	if st.BriefingError != "" {
		addLine(v.briefing, st.BriefingError, "muted")
	}
	payload := st.Briefing
	if len(payload) == 0 {
		if !st.BriefingLoading && st.BriefingError == "" {
			addLine(v.briefing, "WFO briefing loads for US locations when outlooks open.", "muted")
		}
		return
	}
	wfo := present.AsString(payload["wfo"])
	loc := present.AsString(payload["location"])
	if wfo != "" || loc != "" {
		addLine(v.briefing, strings.TrimSpace(fmt.Sprintf("WFO %s · %s", strings.ToUpper(wfo), strings.ToUpper(loc))), "kicker")
	}

	if afd := present.Map(payload["afd"]); len(afd) > 0 {
		afdBox := container.NewVBox()
		office := present.AsString(afd["issuing_office"])
		if office == "" {
			office = present.AsString(afd["wfo"])
		}
		issued := present.LocalStamp(present.AsString(afd["issued_at"]))
		meta := strings.TrimSpace(fmt.Sprintf("AFD · %s   %s", office, issued))
		if fc := present.AsString(afd["forecaster"]); fc != "" {
			meta += "   · Forecaster: " + fc
		}
		addLine(afdBox, meta, "tag")
		addBriefingBlock(afdBox, "Key Messages", present.AsString(afd["key_messages"]))
		addBriefingBlock(afdBox, "Synopsis", present.AsString(afd["synopsis"]))
		addBriefingBlock(afdBox, "Short Term", present.AsString(afd["short_term"]))
		addBriefingBlock(afdBox, "Long Term", present.AsString(afd["long_term"]))
		addBriefingBlock(afdBox, "Aviation", present.AsString(afd["aviation"]))
		if present.AsString(afd["key_messages"]) == "" && present.AsString(afd["synopsis"]) == "" && present.AsString(afd["short_term"]) == "" {
			for _, item := range present.Slice(afd["sections"]) {
				if sec := present.Map(item); sec != nil {
					addBriefingBlock(afdBox, present.AsString(sec["name"]), present.AsString(sec["body"]))
				}
			}
		}
		v.briefing.Add(glassRow(colCyan, afdBox))
	}

	if hwo := present.Map(payload["hwo"]); len(hwo) > 0 {
		hwoBox := container.NewVBox()
		addLine(hwoBox, "HAZARDOUS WEATHER OUTLOOK (HWO)", "tag")
		if present.AsBool(hwo["no_hazards"]) {
			addLine(hwoBox, "No hazardous weather is expected at this time.", "ok")
		} else {
			addBriefingBlock(hwoBox, "Day 1", present.AsString(hwo["day1"]))
			addBriefingBlock(hwoBox, "Days 2–7", present.AsString(hwo["days_2_to_7"]))
			addBriefingBlock(hwoBox, "Spotter Information", present.AsString(hwo["spotter"]))
		}
		v.briefing.Add(glassRow(colAmber, hwoBox))
	}
}

func addBriefingBlock(box *fyne.Container, title, body string) {
	body = strings.TrimSpace(body)
	if body == "" {
		return
	}
	addLine(box, strings.ToUpper(title), "place")
	addLine(box, body, "muted")
}

// ChaseView renders national severe clusters, SPC Day 1-3 outlooks, MCDs, Watches, and Soundings.
type ChaseView struct {
	Root  fyne.CanvasObject
	body  *fyne.Container
	store *store.Store
}

// NewChaseView builds the chase page.
func NewChaseView(st *store.Store) *ChaseView {
	v := &ChaseView{body: container.NewVBox(), store: st}
	v.Root = sectionCardTone("wx.chase", "Remote Storm Chasing · National Severe Clusters", "SPC.CONV", "kicker", colAmber, v.body)
	return v
}

// Refresh paints chase JSON, SPC intelligence, and soundings.
func (v *ChaseView) Refresh(st *store.Store) {
	clearBox(v.body)
	if v.store != nil {
		v.body.Add(container.NewHBox(
			newActionChip("SCAN STORMS", func() { v.store.RefreshChase() }),
			newActionChip("LOCAL SOUNDING", func() { v.store.RefreshSounding("") }),
		))
	}
	if st.ChaseError != "" {
		addLine(v.body, st.ChaseError, "alert")
	}
	if st.SoundingError != "" {
		addLine(v.body, "Sounding: "+st.SoundingError, "alert")
	}
	if st.SoundingLoading {
		addLine(v.body, "Loading upper-air sounding profile…", "kicker")
	}
	if sounding := present.Map(present.Map(st.Sounding)["sounding"]); len(sounding) > 0 {
		v.body.Add(v.renderSoundingCard(sounding, st.Units))
	}

	payload := st.Chase
	if len(payload) == 0 {
		addLine(v.body, "Scanning CONUS alerts…", "muted")
		return
	}
	var clusters []map[string]any
	for _, item := range present.Slice(payload["clusters"]) {
		if cluster := present.Map(item); cluster != nil {
			clusters = append(clusters, cluster)
		}
	}
	total := len(clusters)
	if n, ok := present.AsFloat(payload["total_clusters"]); ok {
		total = int(n)
	}
	alerts := 0
	if n, ok := present.AsFloat(payload["total_alerts"]); ok {
		alerts = int(n)
	}
	role := "ok"
	if len(clusters) > 0 {
		role = "watch"
	}
	v.body.Add(statusBadge(fmt.Sprintf("%d ACTIVE CLUSTERS · %d SEVERE CELLS", total, alerts), role))

	// SPC Day 1-3, MCDs, and Active Watches
	if spc := present.Map(payload["spc"]); len(spc) > 0 {
		v.renderSPCSection(spc)
	}

	if len(clusters) == 0 {
		addLine(v.body, "No active storm clusters.", "ok")
		return
	}
	for _, cluster := range clusters {
		block := container.NewVBox()
		name := present.AsString(cluster["name"])
		if name == "" {
			name = "Cluster"
		}
		addLine(block, name, "place")
		score := "—"
		if _, ok := cluster["score"]; ok && cluster["score"] != nil {
			score = whole(cluster["score"])
		}
		addLine(block, fmt.Sprintf("Score %s · %s alerts · %s", score, whole(cluster["total_alerts"]), present.AsString(cluster["primary_hazard"])), "muted")
		var tags []string
		if radar := present.AsString(cluster["nearest_radar"]); radar != "" {
			tags = append(tags, "Radar "+radar)
		}
		if spcRisk := present.AsString(cluster["spc_risk"]); spcRisk != "" {
			tags = append(tags, "SPC "+spcRisk)
		}
		if mcd := present.AsString(cluster["mcd_watch"]); mcd != "" {
			tags = append(tags, mcd)
		}
		if len(tags) > 0 {
			addLine(block, strings.Join(tags, "  ·  "), "tag")
		}
		lat, latOK := present.AsFloat(cluster["center_lat"])
		lon, lonOK := present.AsFloat(cluster["center_lon"])
		btn := widget.NewButton("Open on radar", nil)
		if latOK && lonOK {
			la, lo := lat, lon
			btn.OnTapped = func() { v.store.ChaseToRadar(la, lo) }
		}
		actions := container.NewHBox(btn)
		if stn := strings.TrimSpace(present.AsString(cluster["sounding_station"])); stn != "" && v.store != nil {
			station := stn
			actions.Add(widget.NewButton("Sounding ("+station+")", func() { v.store.RefreshSounding(station) }))
		}
		block.Add(actions)
		v.body.Add(consoleCard("Storm Cluster", "SPC.CELL", "alertkicker", colRed, block))
	}
	v.body.Refresh()
}

func (v *ChaseView) renderSPCSection(spc map[string]any) {
	spcBox := container.NewVBox()
	if maxRisk := present.Map(spc["max_national_risk"]); len(maxRisk) > 0 {
		if name := present.AsString(maxRisk["name"]); name != "" && !strings.EqualFold(name, "None") {
			addLine(spcBox, "Max National Risk: "+name, "watch")
		}
	}
	if summary := present.AsString(spc["convective_summary"]); summary != "" {
		addLine(spcBox, summary, "muted")
	}
	for _, day := range []struct{ key, label string }{
		{"day1", "SPC Day 1"},
		{"day2", "SPC Day 2"},
		{"day3", "SPC Day 3"},
	} {
		item := present.Map(spc[day.key])
		if len(item) == 0 {
			continue
		}
		cat := present.Map(item["category"])
		name := present.AsString(cat["name"])
		if name == "" {
			continue
		}
		var probs []string
		if tor := present.AsString(item["tornado_prob"]); tor != "" && !strings.EqualFold(tor, "None") {
			if present.AsBool(item["tornado_sig"]) {
				tor += " SIG"
			}
			probs = append(probs, "Tor "+tor)
		}
		if hail := present.AsString(item["hail_prob"]); hail != "" && !strings.EqualFold(hail, "None") {
			if present.AsBool(item["hail_sig"]) {
				hail += " SIG"
			}
			probs = append(probs, "Hail "+hail)
		}
		if wind := present.AsString(item["wind_prob"]); wind != "" && !strings.EqualFold(wind, "None") {
			if present.AsBool(item["wind_sig"]) {
				wind += " SIG"
			}
			probs = append(probs, "Wind "+wind)
		}
		if sev := present.AsString(item["severe_prob"]); sev != "" && !strings.EqualFold(sev, "None") {
			if present.AsBool(item["severe_sig"]) {
				sev += " SIG"
			}
			probs = append(probs, "Severe "+sev)
		}
		lineText := day.label + ": " + name
		if len(probs) > 0 {
			lineText += "  (" + strings.Join(probs, " · ") + ")"
		}
		spcBox.Add(line(lineText, "kicker"))
	}

	for _, item := range present.Slice(spc["active_mcds"]) {
		mcd := present.Map(item)
		if mcd == nil {
			continue
		}
		title := present.AsString(mcd["title"])
		if title == "" {
			title = present.AsString(mcd["name"])
		}
		row := container.NewVBox(line("MCD: "+title, "watch"))
		if conc := present.AsString(mcd["concerning"]); conc != "" {
			addLine(row, conc, "muted")
		}
		if wp := present.AsString(mcd["watch_probability"]); wp != "" {
			addLine(row, "Watch probability: "+wp+"  ·  "+present.AsString(mcd["areas_affected"]), "tag")
		}
		if u := present.AsString(mcd["url"]); u != "" {
			row.Add(urlButton("Open MCD", u))
		}
		spcBox.Add(glassRow(colAmber, row))
	}

	for _, item := range present.Slice(spc["active_watches"]) {
		watch := present.Map(item)
		if watch == nil {
			continue
		}
		wType := present.AsString(watch["type"])
		num := whole(watch["watch_number"])
		row := container.NewVBox(line(fmt.Sprintf("%s #%s", wType, num), "alert"))
		if hl := present.AsString(watch["headline"]); hl != "" {
			addLine(row, hl, "muted")
		}
		if exp := present.LocalStamp(present.AsString(watch["expires"])); exp != "" {
			addLine(row, "Expires "+exp+"  ·  "+present.AsString(watch["area_desc"]), "tag")
		}
		if u := present.AsString(watch["url"]); u != "" {
			row.Add(urlButton("Open Watch", u))
		}
		spcBox.Add(glassRow(colRed, row))
	}

	if len(spcBox.Objects) > 0 {
		v.body.Add(glassRow(colAmber, spcBox))
	}
}

func (v *ChaseView) renderSoundingCard(sounding map[string]any, units string) fyne.CanvasObject {
	box := container.NewVBox()
	stn := present.AsString(sounding["station_id"])
	stnName := present.AsString(sounding["station_name"])
	header := strings.TrimSpace(fmt.Sprintf("%s  %s", stn, stnName))
	if dist, ok := present.AsFloat(sounding["distance_miles"]); ok && dist > 0 {
		header += fmt.Sprintf(" (%.0f mi)", dist)
	}
	addLine(box, header, "place")
	if prov := present.AsString(sounding["provider"]); prov != "" {
		stamp := present.LocalStamp(present.AsString(sounding["timestamp"]))
		addLine(box, strings.TrimSpace(prov+"  ·  "+stamp), "tag")
	}

	if idx := present.Map(sounding["indices"]); len(idx) > 0 {
		if risk := present.AsString(idx["convective_risk"]); risk != "" {
			role := "ok"
			if strings.Contains(strings.ToLower(risk), "high") || strings.Contains(strings.ToLower(risk), "moderate") {
				role = "alert"
			} else if strings.Contains(strings.ToLower(risk), "slight") || strings.Contains(strings.ToLower(risk), "enhanced") {
				role = "watch"
			}
			box.Add(statusBadge(strings.ToUpper(risk), role))
		}
		var tiles []fyne.CanvasObject
		if v, ok := present.AsFloat(idx["sbcape_jkg"]); ok {
			tiles = append(tiles, metricTile("SBCAPE", fmt.Sprintf("%.0f J/kg", v)))
		}
		if v, ok := present.AsFloat(idx["mlcape_jkg"]); ok {
			tiles = append(tiles, metricTile("MLCAPE", fmt.Sprintf("%.0f J/kg", v)))
		}
		if v, ok := present.AsFloat(idx["sbcin_jkg"]); ok {
			tiles = append(tiles, metricTile("SBCIN", fmt.Sprintf("%.0f J/kg", v)))
		}
		if v, ok := present.AsFloat(idx["sbli_c"]); ok {
			tiles = append(tiles, metricTile("Lifted Idx", fmt.Sprintf("%.1f °C", v)))
		}
		if v, ok := present.AsFloat(idx["bulk_shear_0_6km_kt"]); ok {
			tiles = append(tiles, metricTile("0-6km Shear", fmt.Sprintf("%.0f kt", v)))
		}
		if v, ok := present.AsFloat(idx["bulk_shear_0_1km_kt"]); ok {
			tiles = append(tiles, metricTile("0-1km Shear", fmt.Sprintf("%.0f kt", v)))
		}
		if v, ok := present.AsFloat(idx["srh_0_1km_m2s2"]); ok {
			tiles = append(tiles, metricTile("0-1km SRH", fmt.Sprintf("%.0f m²/s²", v)))
		}
		if units == "metric" {
			if v, ok := present.AsFloat(idx["pwat_mm"]); ok {
				tiles = append(tiles, metricTile("PWAT", fmt.Sprintf("%.1f mm", v)))
			}
		} else if v, ok := present.AsFloat(idx["pwat_in"]); ok {
			tiles = append(tiles, metricTile("PWAT", fmt.Sprintf("%.2f in", v)))
		}
		if v, ok := present.AsFloat(idx["stp"]); ok {
			tiles = append(tiles, metricTile("STP", fmt.Sprintf("%.1f", v)))
		}
		if v, ok := present.AsFloat(idx["scp"]); ok {
			tiles = append(tiles, metricTile("SCP", fmt.Sprintf("%.1f", v)))
		}
		if v, ok := present.AsFloat(idx["lapse_rate_700_500_c_km"]); ok {
			tiles = append(tiles, metricTile("700-500 Lapse", fmt.Sprintf("%.1f °C/km", v)))
		}
		if len(tiles) > 0 {
			box.Add(container.NewGridWithColumns(3, tiles...))
		}
		if sum := present.AsString(idx["instability_summary"]); sum != "" {
			addLine(box, sum, "muted")
		}
		if sum := present.AsString(idx["shear_summary"]); sum != "" {
			addLine(box, sum, "muted")
		}
	}

	levels := present.Slice(sounding["levels"])
	if len(levels) > 0 {
		addLine(box, "VERTICAL LEVELS", "tag")
		shown := 0
		for _, raw := range levels {
			if shown >= 6 {
				break
			}
			lvl := present.Map(raw)
			if lvl == nil {
				continue
			}
			p, _ := present.AsFloat(lvl["pressure_hpa"])
			tKey, dpKey, tUnit := "temp_f", "dewpoint_f", "°F"
			if units == "metric" {
				tKey, dpKey, tUnit = "temp_c", "dewpoint_c", "°C"
			}
			tVal, _ := present.AsFloat(lvl[tKey])
			dpVal, _ := present.AsFloat(lvl[dpKey])
			wDir, _ := present.AsFloat(lvl["wind_dir_deg"])
			wKt, _ := present.AsFloat(lvl["wind_speed_kt"])
			addLine(box, fmt.Sprintf("%.0f hPa  T %.0f%s  Td %.0f%s  %03.0f° %.0f kt", p, tVal, tUnit, dpVal, tUnit, wDir, wKt), "tag")
			shown++
		}
	}

	actions := container.NewHBox()
	if skew := present.AsString(sounding["skewt_image_url"]); skew != "" {
		actions.Add(urlButton("Open Skew-T", skew))
	}
	if v.store != nil {
		actions.Add(newActionChip("DISMISS", func() { v.store.ClearSounding() }))
	}
	if len(actions.Objects) > 0 {
		box.Add(actions)
	}
	return newSection("wx.sounding", consoleCard("Upper-Air Sounding", "RAOB.CAPE", "kicker", colCyan, box))
}

// ClimateView renders the climate report and recent history.
type ClimateView struct {
	Root  fyne.CanvasObject
	body  *fyne.Container
	store *store.Store
}

// NewClimateView builds the climate page.
func NewClimateView() *ClimateView {
	return NewClimateViewWithStore(nil)
}

// NewClimateViewWithStore builds the climate page wired to range & sync controls.
func NewClimateViewWithStore(st *store.Store) *ClimateView {
	v := &ClimateView{body: container.NewVBox(), store: st}
	v.Root = sectionCard("wx.climate", "Climatological Observation Archive", "NOAA.NCEI", v.body)
	return v
}

// Refresh paints climate and history JSON.
func (v *ClimateView) Refresh(st *store.Store) {
	clearBox(v.body)
	if v.store != nil {
		rangeRow := container.NewHBox()
		for _, days := range []int{7, 14, 30} {
			d := days
			p := newModePill(fmt.Sprintf("%dD", d), func() { v.store.SetHistoryDays(d) })
			p.Active = st.HistoryDays == d
			rangeRow.Add(p)
		}
		rangeRow.Add(newActionChip("SYNC", func() {
			v.store.RefreshClimate()
			v.store.RefreshHistory()
		}))
		v.body.Add(rangeRow)
	}
	if st.ClimateError != "" {
		addLine(v.body, st.ClimateError, "alert")
	}
	if st.HistoryError != "" {
		addLine(v.body, st.HistoryError, "alert")
	}
	report := present.Map(present.Map(st.Climate)["climate"])
	if len(report) > 0 {
		normalsBox := container.NewVBox()
		place := present.AsString(report["station_name"])
		if place == "" {
			place = present.AsString(report["location"])
		}
		if place == "" {
			place = present.AsString(present.Map(st.Climate)["location"])
		}
		addLine(normalsBox, strings.ToUpper(place), "kicker")
		var meta []string
		if period := present.AsString(report["normals_period"]); period != "" {
			meta = append(meta, "Normals "+period)
		}
		if st.Units == "metric" {
			if elev, ok := present.AsFloat(report["elevation_m"]); ok && elev > 0 {
				meta = append(meta, fmt.Sprintf("Elev %.0f m", elev))
			}
		} else if elev, ok := present.AsFloat(report["elevation_ft"]); ok && elev > 0 {
			meta = append(meta, fmt.Sprintf("Elev %.0f ft", elev))
		}
		if len(meta) > 0 {
			addLine(normalsBox, strings.Join(meta, "  ·  "), "tag")
		}
		normals := present.Map(report["today_normals"])
		high, highOK, low, lowOK, unit := normalPair(normals, st.Units)
		if highOK && lowOK {
			addLine(normalsBox, fmt.Sprintf("Normal high %.0f%s   low %.0f%s", high, unit, low, unit), "")
		} else if highOK {
			addLine(normalsBox, fmt.Sprintf("Normal high %.0f%s", high, unit), "")
		}
		if st.Units == "metric" {
			if mean, ok := present.AsFloat(normals["normal_mean_c"]); ok && mean != 0 {
				addLine(normalsBox, fmt.Sprintf("Normal mean %.1f°C", mean), "muted")
			}
		} else if mean, ok := present.AsFloat(normals["normal_mean_f"]); ok && mean != 0 {
			addLine(normalsBox, fmt.Sprintf("Normal mean %.1f°F", mean), "muted")
		}

		records := present.Map(report["records"])
		recHigh := present.Map(records["record_high"])
		recLow := present.Map(records["record_low"])
		coldHigh := present.Map(records["coldest_high"])
		warmLow := present.Map(records["warmest_low"])
		recPrecip := present.Map(records["record_precip"])
		if st.Units == "metric" {
			addRecord(normalsBox, "Record high", recHigh["value_c"], "°C", recHigh)
			addRecord(normalsBox, "Record low", recLow["value_c"], "°C", recLow)
			addRecord(normalsBox, "Coldest high", coldHigh["value_c"], "°C", coldHigh)
			addRecord(normalsBox, "Warmest low", warmLow["value_c"], "°C", warmLow)
			addPrecipRecord(normalsBox, "Max precip", recPrecip["value_mm"], " mm", recPrecip)
		} else {
			addRecord(normalsBox, "Record high", recHigh["value_f"], "°F", recHigh)
			addRecord(normalsBox, "Record low", recLow["value_f"], "°F", recLow)
			addRecord(normalsBox, "Coldest high", coldHigh["value_f"], "°F", coldHigh)
			addRecord(normalsBox, "Warmest low", warmLow["value_f"], "°F", warmLow)
			addPrecipRecord(normalsBox, "Max precip", recPrecip["value_in"], " in", recPrecip)
		}
		if por := present.AsString(records["period_of_record"]); por != "" {
			years, _ := present.AsFloat(records["total_years_sampled"])
			if years > 0 {
				addLine(normalsBox, fmt.Sprintf("Archive: %s (%.0f years)", por, years), "tag")
			} else {
				addLine(normalsBox, "Archive: "+por, "tag")
			}
		}
		if summary := present.AsString(present.Map(report["departure"])["summary"]); summary != "" {
			addLine(normalsBox, summary, "watch")
		}
		if monthly := present.Map(report["monthly_normals"]); len(monthly) > 0 {
			mName := present.AsString(monthly["month_name"])
			if st.Units == "metric" {
				mh, _ := present.AsFloat(monthly["normal_avg_high_c"])
				ml, _ := present.AsFloat(monthly["normal_avg_low_c"])
				mp, _ := present.AsFloat(monthly["normal_total_precip_mm"])
				addLine(normalsBox, fmt.Sprintf("%s Normals: Avg H %.1f°C · L %.1f°C · Precip %.1f mm", mName, mh, ml, mp), "kicker")
			} else {
				mh, _ := present.AsFloat(monthly["normal_avg_high_f"])
				ml, _ := present.AsFloat(monthly["normal_avg_low_f"])
				mp, _ := present.AsFloat(monthly["normal_total_precip_in"])
				addLine(normalsBox, fmt.Sprintf("%s Normals: Avg H %.1f°F · L %.1f°F · Precip %.2f in", mName, mh, ml, mp), "kicker")
			}
		}
		v.body.Add(glassRow(colCyan, normalsBox))
	}
	history := st.History
	days := present.Slice(present.Map(history)["days"])
	if n, ok := present.AsFloat(present.Map(present.Map(history)["summary"])["days_count"]); ok && n != 0 {
		addLine(v.body, fmt.Sprintf("History %.0f days", n), "kicker")
	}
	if len(report) == 0 && len(days) == 0 {
		addLine(v.body, "Climate loads when this page is open.", "muted")
	}
	limit := len(days)
	if limit > 30 {
		limit = 30
	}
	for _, item := range days[:limit] {
		day := present.Map(item)
		if day == nil {
			continue
		}
		var temps []string
		unit, punit := "°F", "in"
		hiKey, loKey, pKey := "temperature_max_f", "temperature_min_f", "precipitation_in"
		if st.Units == "metric" {
			unit, punit = "°C", "mm"
			hiKey, loKey, pKey = "temperature_max_c", "temperature_min_c", "precipitation_mm"
		}
		if hi, ok := present.AsFloat(day[hiKey]); ok {
			temps = append(temps, fmt.Sprintf("H %.0f%s", hi, unit))
		}
		if lo, ok := present.AsFloat(day[loKey]); ok {
			temps = append(temps, fmt.Sprintf("L %.0f%s", lo, unit))
		}
		if precip, ok := present.AsFloat(day[pKey]); ok {
			temps = append(temps, fmt.Sprintf("%.2f %s", precip, punit))
		}
		v.body.Add(glassRow(colCyan, line(strings.TrimSpace(present.AsString(day["date"])+"  "+strings.Join(temps, "  ")), "muted")))
	}
}

// TropicsView renders the tropical tracker.
type TropicsView struct {
	Root  fyne.CanvasObject
	body  *fyne.Container
	store *store.Store
}

// NewTropicsView builds the tropics page.
func NewTropicsView() *TropicsView {
	return NewTropicsViewWithStore(nil)
}

// NewTropicsViewWithStore builds the tropics page wired to store jump/refresh actions.
func NewTropicsViewWithStore(st *store.Store) *TropicsView {
	v := &TropicsView{body: container.NewVBox(), store: st}
	v.Root = sectionCard("wx.tropics", "NOAA National Hurricane Center · Tropical Tracker", "NHC.TROPICS", v.body)
	return v
}

// Refresh paints tropics JSON.
func (v *TropicsView) Refresh(st *store.Store) {
	clearBox(v.body)
	if v.store != nil {
		v.body.Add(container.NewHBox(newActionChip("SCAN BASINS", func() { v.store.RefreshTropics("") })))
	}
	if st.TropicsError != "" {
		addLine(v.body, st.TropicsError, "alert")
	}
	report := present.Map(present.Map(st.Tropics)["tropics"])
	if len(report) == 0 {
		addLine(v.body, "Scanning Atlantic and Pacific basins…", "muted")
		return
	}
	count := 0
	if n, ok := present.AsFloat(report["total_active"]); ok {
		count = int(n)
	}
	text := "ALL BASINS QUIET · NO ACTIVE CYCLONES"
	role := "ok"
	if count > 0 {
		text = fmt.Sprintf("%d ACTIVE TROPICAL CYCLONE", count)
		if count != 1 {
			text += "S"
		}
		role = "watch"
	}
	v.body.Add(statusBadge(text, role))
	for _, item := range present.Slice(report["storms"]) {
		storm := present.Map(item)
		if storm == nil {
			continue
		}
		windKey, unit := "wind_speed_mph", "mph"
		moveKey := "movement_speed_mph"
		if st.Units == "metric" {
			windKey, unit = "wind_speed_kmh", "km/h"
			moveKey = "movement_speed_kmh"
		}
		windText := ""
		if wind, ok := present.AsFloat(storm[windKey]); ok {
			windText = fmt.Sprintf(" %.0f %s", wind, unit)
		}
		name := present.AsString(storm["name"])
		if name == "" {
			name = "Storm"
		}
		moveStr := present.AsString(storm["movement_compass"])
		if mspd, ok := present.AsFloat(storm[moveKey]); ok && mspd > 0 {
			moveStr = fmt.Sprintf("%s %.0f %s", moveStr, mspd, unit)
		}
		stormBox := container.NewVBox(
			line(strings.TrimSpace(fmt.Sprintf("%s  %s%s %s", name, present.AsString(storm["category_label"]), windText, moveStr)), "kicker"),
		)
		addLine(stormBox, present.AsString(storm["headline"]), "muted")

		var tiles []fyne.CanvasObject
		if pmb, ok := present.AsFloat(storm["pressure_mb"]); ok && pmb > 0 {
			pText := fmt.Sprintf("%.0f mb", pmb)
			if pinhg, ok := present.AsFloat(storm["pressure_inhg"]); ok && pinhg > 0 {
				pText = fmt.Sprintf("%.0f mb (%.2f inHg)", pmb, pinhg)
			}
			tiles = append(tiles, metricTile("Min Pressure", pText))
		}
		if locTxt := present.AsString(storm["location_text"]); locTxt != "" {
			tiles = append(tiles, metricTile("Position", locTxt))
		}
		if st.Units == "metric" {
			if dkm, ok := present.AsFloat(storm["distance_km"]); ok && dkm > 0 {
				tiles = append(tiles, metricTile("Distance", fmt.Sprintf("%.0f km", dkm)))
			}
		} else if dmi, ok := present.AsFloat(storm["distance_miles"]); ok && dmi > 0 {
			tiles = append(tiles, metricTile("Distance", fmt.Sprintf("%.0f mi", dmi)))
		}
		if len(tiles) > 0 {
			stormBox.Add(container.NewGridWithColumns(2, tiles...))
		}
		if prox := present.AsString(storm["proximity_text"]); prox != "" {
			addLine(stormBox, "Proximity: "+prox, "muted")
		}
		if adv := present.AsString(storm["advisory_number"]); adv != "" {
			addLine(stormBox, "Advisory "+adv+"  "+present.AsString(storm["advisory_time"]), "tag")
		}
		if ww := present.Slice(storm["watches_warnings"]); len(ww) > 0 {
			var list []string
			for _, w := range ww {
				if s := present.AsString(w); s != "" {
					list = append(list, s)
				}
			}
			if len(list) > 0 {
				addLine(stormBox, "Watches/Warnings: "+strings.Join(list, " · "), "alert")
			}
		}

		actions := container.NewHBox()
		lat, latOK := present.AsFloat(storm["latitude"])
		lon, lonOK := present.AsFloat(storm["longitude"])
		if latOK && lonOK && (lat != 0 || lon != 0) && v.store != nil {
			la, lo := lat, lon
			actions.Add(widget.NewButton("Open on radar", func() { v.store.ChaseToRadar(la, lo) }))
		}
		if u := present.AsString(storm["public_advisory_url"]); u != "" {
			actions.Add(urlButton("Advisory", u))
		}
		if u := present.AsString(storm["forecast_discussion_url"]); u != "" {
			actions.Add(urlButton("Discussion", u))
		}
		if u := present.AsString(storm["graphics_url"]); u != "" {
			actions.Add(urlButton("Cone Graphics", u))
		}
		if len(actions.Objects) > 0 {
			stormBox.Add(actions)
		}
		v.body.Add(glassRow(colAmber, stormBox))
	}
	for _, item := range present.Slice(report["disturbances"]) {
		dist := present.Map(item)
		if dist == nil {
			continue
		}
		name := present.AsString(dist["name"])
		if name == "" {
			name = "Disturbance"
		}
		basin := present.AsString(dist["basin"])
		dBox := container.NewVBox(
			line(strings.TrimSpace(fmt.Sprintf("%s  48h %s%%  7d %s%%  %s", name, chance(dist["chance_48h"]), chance(dist["chance_7d"]), basin)), "muted"),
		)
		if summary := present.AsString(dist["summary"]); summary != "" {
			addLine(dBox, summary, "tag")
		}
		v.body.Add(glassRow(colCyan, dBox))
	}
	links := container.NewHBox()
	if u := present.AsString(report["atlantic_outlook_url"]); u != "" {
		links.Add(urlButton("Atlantic Outlook", u))
	}
	if u := present.AsString(report["pacific_outlook_url"]); u != "" {
		links.Add(urlButton("Pacific Outlook", u))
	}
	if len(links.Objects) > 0 {
		v.body.Add(links)
	}
}

// GridView is the favorites grid.
type GridView struct {
	Root   fyne.CanvasObject
	Name   *widget.Entry
	Value  *widget.Entry
	AddBtn *widget.Button
	body   *fyne.Container
	store  *store.Store
}

// NewGridView builds the pinned-location grid.
func NewGridView(st *store.Store) *GridView {
	v := &GridView{store: st, body: container.NewVBox()}
	v.Name = widget.NewEntry()
	v.Name.SetPlaceHolder("Name")
	v.Value = widget.NewEntry()
	v.Value.SetPlaceHolder("City, ST or zip")
	v.AddBtn = widget.NewButton("Add", v.Add)
	form := container.NewBorder(nil, nil, v.Name, newSection("wx.grid.add", v.AddBtn), v.Value)
	addCard := consoleCard("Pinned Locations · Command Grid", "GRID.OPS", "kicker", colCyan, form)
	inner := container.NewVBox(addCard, v.body)
	v.Root = newSection("wx.grid", inner)
	return v
}

// Add pins the entry text and reloads the grid while the desk is open.
func (v *GridView) Add() {
	name := strings.TrimSpace(v.Name.Text)
	value := strings.TrimSpace(v.Value.Text)
	if value == "" {
		return
	}
	if name == "" {
		name = value
	}
	v.store.AddFavorite(name, value)
	v.Name.SetText("")
	v.Value.SetText("")
	if v.store.IsDeskOpen() {
		v.store.RefreshGrid()
	}
}

// Refresh paints favorite cards from CLI JSON.
func (v *GridView) Refresh(st *store.Store) {
	cards := append([]store.GridCard(nil), st.GridCards...)
	if len(cards) == 0 {
		for _, fav := range st.Favorites {
			key := fav.Value
			if key == "" {
				key = fav.Name
			}
			name := fav.Name
			if name == "" {
				name = key
			}
			cards = append(cards, store.GridCard{LocationKey: key, DisplayName: name})
		}
	}
	v.body.Objects = nil
	if len(cards) == 0 {
		v.body.Add(line("No pinned locations yet.", "muted"))
		v.body.Refresh()
		return
	}
	objs := make([]fyne.CanvasObject, 0, len(cards))
	for _, cardData := range cards {
		objs = append(objs, v.card(st, cardData))
	}
	cols := 3
	if len(objs) < cols {
		cols = len(objs)
	}
	v.body.Add(container.NewGridWithColumns(cols, objs...))
	v.body.Refresh()
}

func (v *GridView) card(st *store.Store, cardData store.GridCard) fyne.CanvasObject {
	box := container.NewVBox()
	name := cardData.DisplayName
	if name == "" {
		name = cardData.LocationKey
	}
	header := container.NewHBox()
	if pip := present.PipKind(cardData.Payload); pip != "" {
		c := colAmber
		if pip == "warning" {
			c = colRed
		}
		header.Add(container.NewCenter(statusDot(c, 8)))
	}
	header.Add(line(name, "place"))
	box.Add(header)
	switch {
	case cardData.Loading:
		addLine(box, "Loading…", "muted")
	case cardData.Error != "":
		addLine(box, cardData.Error, "alert")
	case cardData.Payload != nil:
		cond := present.Conditions(cardData.Payload)
		box.Add(container.NewHBox(
			skyMark(present.AsString(cond["condition_code"])),
			line(present.DisplayTemp(cardData.Payload, st.Units), "temp"),
		))
		addLine(box, present.AsString(cond["description"]), "muted")
		var meta []string
		if hum, ok := present.AsFloat(cond["humidity_pct"]); ok {
			meta = append(meta, fmt.Sprintf("RH %.0f%%", hum))
		}
		if st.Units == "metric" {
			if w, ok := present.AsFloat(cond["wind_kph"]); ok {
				meta = append(meta, fmt.Sprintf("%.0f km/h %s", w, present.AsString(cond["wind_direction"])))
			}
		} else if w, ok := present.AsFloat(cond["wind_mph"]); ok {
			meta = append(meta, fmt.Sprintf("%.0f mph %s", w, present.AsString(cond["wind_direction"])))
		}
		if len(meta) > 0 {
			addLine(box, strings.TrimSpace(strings.Join(meta, "  ·  ")), "tag")
		}
		if alerts := present.AlertMaps(cardData.Payload); len(alerts) > 0 {
			role := "watch"
			if present.IsWarning(alerts[0]) {
				role = "alert"
			}
			addLine(box, fmt.Sprintf("%d Alert: %s", len(alerts), present.AsString(alerts[0]["event"])), role)
		}
	}
	key := cardData.LocationKey
	if key == "" {
		key = name
	}
	actions := container.NewHBox(
		newActionChip("OPEN", func() { v.store.SelectLocation(key) }),
		newActionChip("REMOVE", func() { v.store.RemoveFavorite(key) }),
	)
	box.Add(actions)
	return consoleCard("Pinned Station", "GRID", "kicker", colCyan, box)
}

func urlButton(label, raw string) fyne.CanvasObject {
	return widget.NewButton(label, func() {
		u, err := url.Parse(raw)
		if err != nil || fyne.CurrentApp() == nil {
			return
		}
		_ = fyne.CurrentApp().OpenURL(u)
	})
}

func shortDate(raw string) string {
	if len(raw) >= 10 {
		return raw[:10]
	}
	return raw
}

func orDash(text string) string {
	if strings.TrimSpace(text) == "" {
		return "—"
	}
	return text
}

func pct(v any) string {
	f, ok := present.AsFloat(v)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%.0f%%", f)
}

func whole(v any) string {
	if v == nil {
		return "0"
	}
	if f, ok := present.AsFloat(v); ok {
		return fmt.Sprintf("%.0f", f)
	}
	return present.AsString(v)
}

func chance(v any) string {
	if v == nil {
		return "—"
	}
	if f, ok := present.AsFloat(v); ok {
		return fmt.Sprintf("%.0f", f)
	}
	text := present.AsString(v)
	if text == "" {
		return "—"
	}
	return text
}

func normalPair(normals map[string]any, units string) (high float64, highOK bool, low float64, lowOK bool, unit string) {
	if units == "metric" {
		high, highOK = present.AsFloat(normals["normal_high_c"])
		low, lowOK = present.AsFloat(normals["normal_low_c"])
		return high, highOK, low, lowOK, "°C"
	}
	high, highOK = present.AsFloat(normals["normal_high_f"])
	low, lowOK = present.AsFloat(normals["normal_low_f"])
	return high, highOK, low, lowOK, "°F"
}

func addRecord(body *fyne.Container, label string, value any, unit string, record map[string]any) {
	f, ok := present.AsFloat(value)
	if !ok {
		return
	}
	years := yearList(record)
	text := fmt.Sprintf("%s %.0f%s", label, f, unit)
	if years != "" {
		text += " " + years
	}
	addLine(body, text, "")
}

func addPrecipRecord(body *fyne.Container, label string, value any, unit string, record map[string]any) {
	f, ok := present.AsFloat(value)
	if !ok {
		return
	}
	years := yearList(record)
	text := fmt.Sprintf("%s %.2f%s", label, f, unit)
	if years != "" {
		text += " " + years
	}
	addLine(body, text, "")
}

func yearList(record map[string]any) string {
	if record == nil {
		return ""
	}
	var parts []string
	switch years := record["years"].(type) {
	case []any:
		for _, year := range years {
			parts = append(parts, whole(year))
		}
	case []float64:
		for _, year := range years {
			parts = append(parts, fmt.Sprintf("%.0f", year))
		}
	case []int:
		for _, year := range years {
			parts = append(parts, fmt.Sprintf("%d", year))
		}
	case []string:
		parts = append(parts, years...)
	}
	if len(parts) == 0 {
		return ""
	}
	return "(" + strings.Join(parts, ", ") + ")"
}
