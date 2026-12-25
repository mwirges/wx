package ui

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/driver/software"
	"fyne.io/fyne/v2/test"

	"github.com/mwirges/wx/linux/internal/fixture"
	"github.com/mwirges/wx/linux/internal/present"
	"github.com/mwirges/wx/linux/internal/store"
)

func testApp() fyne.App {
	application := test.NewApp()
	application.Settings().SetTheme(NewTheme())
	return application
}

func TestDeskMinimumIsSmallerThanTheOpenFrame(t *testing.T) {
	application := testApp()
	defer application.Quit()
	st := store.New(&fixture.Fake{}, nil, true)
	st.Payload = fixture.Payload
	desk := NewDesk(application, st, nil)
	defer desk.Window.Close()
	if _, isScroll := desk.Window.Content().(*container.Scroll); isScroll {
		t.Fatal("window content must not wrap toolbar/footer in an outer scroll")
	}
	min := desk.Window.Content().MinSize()
	if min.Width > deskMinSize.Width+8 || min.Height > deskMinSize.Height+8 {
		t.Fatalf("window minimum %v exceeds %v", min, deskMinSize)
	}
	if deskOpenSize.Width < 760 || deskOpenSize.Height < 640 {
		t.Fatalf("open size %v hides the side-by-side desk", deskOpenSize)
	}
	if deskOpenSize.Width > 1280 || deskOpenSize.Height > 860 {
		t.Fatalf("open size %v fills a 1440p panel", deskOpenSize)
	}
	if deskOpenSize.Width < min.Width || deskOpenSize.Height < min.Height {
		t.Fatalf("open size %v is below minimum %v", deskOpenSize, min)
	}
	// Toolbar and footer must fit inside deskOpenSize without clipping.
	body := desk.chrome.MinSize()
	if deskOpenSize.Width < body.Width || deskOpenSize.Height < body.Height {
		t.Fatalf("open size %v clips the desk %v", deskOpenSize, body)
	}
}

func TestDailySurfaceShowsCLIJSON(t *testing.T) {
	application := testApp()
	defer application.Quit()
	st := store.New(&fixture.Fake{}, nil, true)
	st.Payload = fixture.Payload
	desk := NewDesk(application, st, nil)
	defer desk.Window.Close()
	if !st.DeskOpen {
		t.Fatal("desk did not open")
	}
	obs := desk.SectionText("wx.observation")
	for _, want := range []string{"FORT WAYNE, IN", "72°", "Partly Cloudy", "12 mph NW"} {
		if !contains(obs, want) {
			t.Fatalf("observation %q missing %q", obs, want)
		}
	}
	if contains(obs, "2026-10-04T15:00:00Z") {
		t.Fatalf("observation still shows the raw stamp: %q", obs)
	}
	if contains(obs, "↘") {
		t.Fatalf("observation wind arrow did not render as text: %q", obs)
	}
	now := desk.SectionText("wx.nowcast")
	for _, want := range []string{"ALL CLEAR // DRY", "Dry next 6h", "LIQUID TOTAL", "15-MINUTE INTENSITY TIMELINE"} {
		if !contains(now, want) {
			t.Fatalf("nowcast %q missing %q", now, want)
		}
	}
	if alerts := desk.SectionText("wx.alerts"); !contains(alerts, "SEVERE THUNDERSTORM WARNING") {
		t.Fatalf("alerts %q", alerts)
	}
	if hours := desk.SectionText("wx.hourly.strip"); !contains(hours, "72°") {
		t.Fatalf("hours %q", hours)
	}
	days := desk.SectionText("wx.days")
	for _, want := range []string{"This Afternoon", "Partly Sunny", "74°"} {
		if !contains(days, want) {
			t.Fatalf("days %q missing %q", days, want)
		}
	}
}

func TestAlertBannerPinsWarningsAboveEveryTab(t *testing.T) {
	application := testApp()
	defer application.Quit()
	st := store.New(&fixture.Fake{}, nil, true)
	st.Payload = map[string]any{
		"conditions": fixture.Payload["conditions"],
		"alerts": []any{
			map[string]any{"event": "Wind Advisory", "severity": "Minor", "headline": "Breezy", "area": "Allen, IN"},
			map[string]any{"event": "Flood Watch", "severity": "Moderate", "headline": "Flooding possible", "expires": "2026-10-18T22:15:00Z", "description": "Rises on the Maumee"},
			map[string]any{"event": "Tornado Warning", "severity": "Severe", "headline": "Storm near New Haven", "expires": "2026-10-18T22:30:00Z"},
		},
	}
	desk := NewDesk(application, st, nil)
	defer desk.Window.Close()

	expiry := "EXPIRES " + strings.ToUpper(present.BannerExpiry("2026-10-18T22:30:00Z"))
	banner := desk.SectionText("wx.alert.banner")
	for _, want := range []string{"TORNADO WARNING", "+1 more", expiry} {
		if !contains(banner, want) {
			t.Fatalf("banner %q missing %q", banner, want)
		}
	}
	if contains(banner, "ADVISORY") || contains(banner, "FLOOD WATCH") {
		t.Fatalf("banner promoted a lower alert: %q", banner)
	}
	if desk.banner.kind != present.BannerWarning {
		t.Fatalf("kind %q", desk.banner.kind)
	}
	if color.NRGBAModel.Convert(desk.banner.bg.FillColor) != color.NRGBAModel.Convert(colRed) {
		t.Fatalf("warning wash %v", desk.banner.bg.FillColor)
	}
	if findID(desk.Find("wx.alerts"), "wx.alert.banner") != nil {
		t.Fatal("banner is inside the scrolling alerts card")
	}
	alerts := desk.SectionText("wx.alerts")
	for _, want := range []string{"TORNADO WARNING", "FLOOD WATCH", "WIND ADVISORY"} {
		if !contains(alerts, want) {
			t.Fatalf("alerts %q missing %q", alerts, want)
		}
	}
	if n := countBadges(desk.Find("wx.alerts")); n != 3 {
		t.Fatalf("condition badges %d", n)
	}
	if !desk.Surfaces[0].alertPulse.live || !desk.banner.pulse.live {
		t.Fatal("alert lamps are steady")
	}
	canvas := software.NewCanvas()
	canvas.SetPadded(false)
	canvas.SetContent(desk.Window.Content())
	canvas.Resize(fyne.NewSize(940, 760))
	if desk.banner.event.Size().Width < 160 {
		t.Fatalf("event label collapsed: %v", desk.banner.event.Size())
	}
	if desk.banner.extra.Size().Width < 40 || desk.banner.expiry.Size().Width < 80 {
		t.Fatalf("expiry %v extra %v", desk.banner.expiry.Size(), desk.banner.extra.Size())
	}

	desk.TapMode("radar")
	if desk.Visible() != "radar" {
		t.Fatalf("tab %s", desk.Visible())
	}
	if !contains(desk.SectionText("wx.alert.banner"), "TORNADO WARNING") {
		t.Fatal("radar tab hid the banner")
	}

	st.Payload = fixture.Quiet
	desk.Refresh()
	if strings.TrimSpace(desk.SectionText("wx.alert.banner")) != "" || desk.banner.section.Visible() {
		t.Fatalf("quiet banner %q visible=%v", desk.SectionText("wx.alert.banner"), desk.banner.section.Visible())
	}

	st.Payload = fixture.Watch
	desk.Refresh()
	watch := desk.SectionText("wx.alert.banner")
	if !contains(watch, "FLOOD WATCH") || contains(watch, "+") {
		t.Fatalf("watch banner %q", watch)
	}
	if desk.banner.kind != present.BannerWatch || desk.banner.bg.StrokeWidth != 1.5 {
		t.Fatalf("watch style kind=%s stroke=%v", desk.banner.kind, desk.banner.bg.StrokeWidth)
	}
	if got := color.NRGBAModel.Convert(desk.banner.bg.FillColor).(color.NRGBA); got != withAlpha(colAmber, 0x29) {
		t.Fatalf("watch wash %v", got)
	}
}

func countBadges(o fyne.CanvasObject) int {
	n := 0
	walk(o, func(c fyne.CanvasObject) {
		if _, ok := c.(*conditionBadge); ok {
			n++
		}
	})
	return n
}

func TestNowcastTimelineShowsTheClock(t *testing.T) {
	application := testApp()
	defer application.Quit()
	intervals := make([]any, 8)
	for i := range intervals {
		intervals[i] = map[string]any{
			"start_time": "2026-10-04T15:00:00Z",
			"phase":      "none",
		}
		if i > 0 {
			intervals[i] = map[string]any{
				"start_time": "2026-10-04T16:00:00Z",
				"phase":      "none",
			}
		}
	}
	intervals[7] = map[string]any{"start_time": "2026-10-04T18:00:00Z", "phase": "none"}
	st := store.New(&fixture.Fake{}, nil, true)
	st.Payload = map[string]any{
		"conditions": map[string]any{
			"location":      "Fort Wayne, IN",
			"temperature_f": 70.0,
			"nowcast": map[string]any{
				"headline":      "Dry next 6h",
				"summary":       "Dry",
				"primary_phase": "none",
				"intervals":     intervals,
			},
		},
	}
	desk := NewDesk(application, st, nil)
	defer desk.Window.Close()
	text := desk.SectionText("wx.nowcast")
	for _, item := range []map[string]any{
		intervals[0].(map[string]any),
		intervals[7].(map[string]any),
	} {
		stamp := present.ClockLabel(item)
		if stamp == "" || !contains(text, stamp) {
			t.Fatalf("timeline %q missing %q", text, stamp)
		}
	}
}

func TestClosingWindowStopsRadarAndReleasesIt(t *testing.T) {
	application := testApp()
	defer application.Quit()
	backend := &fixture.Fake{}
	st := store.New(backend, nil, true)
	st.Payload = fixture.Payload
	closed := 0
	desk := NewDesk(application, st, func() { closed++ })
	st.RefreshRadar()
	st.LoopPlaying = true
	if len(st.RadarFrames) == 0 {
		t.Fatal("no radar frames")
	}
	desk.Window.Close()
	if closed != 1 {
		t.Fatalf("closed %d", closed)
	}
	if st.DeskOpen || st.LoopPlaying {
		t.Fatal("desk still open or looping")
	}
	if backend.Cancels() < 1 {
		t.Fatal("radar was not cancelled")
	}
	before := len(backend.Names())
	st.OnRadarTick()
	if len(backend.Names()) != before {
		t.Fatal("radar tick after close")
	}
}

func TestFormatDropdownChangesStatusLine(t *testing.T) {
	application := testApp()
	defer application.Quit()
	st := store.New(&fixture.Fake{}, nil, true)
	st.Payload = fixture.Payload
	desk := NewDesk(application, st, nil)
	defer desk.Window.Close()
	desk.Format.SetSelectedIndex(2)
	text := desk.SectionText("wx.status")
	if !contains(text, "🔴 [FWA] 72° ↘12mph") {
		t.Fatalf("tactical %q", text)
	}
	desk.Format.SetSelectedIndex(0)
	text = desk.SectionText("wx.status")
	if !contains(text, "🔴 72°") || contains(text, "[FWA]") {
		t.Fatalf("compact %q", text)
	}
}

func TestDualPanePutsRadarBesideTelemetryUntil760(t *testing.T) {
	application := testApp()
	defer application.Quit()
	st := store.New(&fixture.Fake{}, nil, true)
	pane := NewDualPane(NewDailySurface().Root, NewRadarPanel(st, nil).Root)
	pane.ApplyWidth(900)
	if !pane.Horizontal() {
		t.Fatal("900 was vertical")
	}
	pane.ApplyWidth(760)
	if !pane.Horizontal() {
		t.Fatal("760 was vertical")
	}
	pane.ApplyWidth(759)
	if pane.Horizontal() {
		t.Fatal("759 was horizontal")
	}
	if findID(pane, "wx.observation") == nil || findID(pane, "wx.radar") == nil {
		t.Fatal("dual pane lost a section")
	}
}

func TestDeskOpensOnTacticalWithObservationAndRadar(t *testing.T) {
	application := testApp()
	defer application.Quit()
	st := store.New(&fixture.Fake{}, nil, true)
	st.Payload = fixture.Payload
	desk := NewDesk(application, st, nil)
	defer desk.Window.Close()
	if st.Tab != "dual" || desk.Visible() != "dual" {
		t.Fatalf("tab %s visible %s", st.Tab, desk.Visible())
	}
	if obs := desk.SectionText("wx.observation"); !contains(obs, "FORT WAYNE, IN") {
		t.Fatalf("obs %q", obs)
	}
	if radar := desk.SectionText("wx.radar"); !contains(radar, "NO FRAME") {
		t.Fatalf("radar %q", radar)
	}
	desk.TapMode("weather")
	if desk.Visible() != "weather" {
		t.Fatalf("visible %s", desk.Visible())
	}
	if obs := desk.SectionText("wx.observation"); !contains(obs, "72°") {
		t.Fatalf("surface %q", obs)
	}
}

func TestRadarDisplaysCLIPNGAndExportCallsTheCLI(t *testing.T) {
	application := testApp()
	defer application.Quit()
	backend := &fixture.Fake{}
	st := store.New(backend, nil, true)
	st.OpenDesk()
	st.Location = "Fort Wayne, IN"
	raw, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	if err != nil {
		t.Fatal(err)
	}
	frames := store.DecodeFrames(map[string]any{"image_base64": base64.StdEncoding.EncodeToString(raw), "valid_time": "2026-10-04T15:00:00Z"})
	if len(frames) != 1 || string(frames[0].PNG) != string(raw) {
		t.Fatalf("frames %#v", frames)
	}
	st.RadarFrames = frames
	panel := NewRadarPanel(st, nil)
	panel.Refresh(st)
	if panel.Picture.Image == nil {
		t.Fatal("png was not shown")
	}
	if panel.Frame.Text != "LIVE" || panel.Note.Text != "" {
		t.Fatalf("frame %q note %q", panel.Frame.Text, panel.Note.Text)
	}
	matted, ok := panel.Picture.Image.(*image.NRGBA)
	if !ok || matted.Bounds().Dx() != 1 || matted.NRGBAAt(0, 0).A != 255 {
		t.Fatalf("picture %#v", panel.Picture.Image)
	}
	clear := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	clear.SetNRGBA(1, 0, color.NRGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, clear); err != nil {
		t.Fatal(err)
	}
	st.RadarFrames = []store.Frame{{PNG: buf.Bytes(), Label: "LIVE"}}
	panel.Refresh(st)
	shown, ok := panel.Picture.Image.(*image.NRGBA)
	if !ok || shown.NRGBAAt(0, 0).A != 255 || shown.NRGBAAt(1, 0).R != 255 {
		t.Fatalf("transparent frame stayed blank: %#v", panel.Picture.Image)
	}
	st.RadarFrames = []store.Frame{{PNG: []byte("hello"), Label: "LIVE"}}
	panel.Refresh(st)
	if !contains(panel.Note.Text, "not a PNG") || panel.Picture.Image != nil {
		t.Fatalf("bad png note %q image %#v", panel.Note.Text, panel.Picture.Image)
	}
	panel.SavePNG("/tmp/wx-linux-radar.png")
	panel.SaveGIF("/tmp/wx-linux-radar.gif")
	if names := backend.Names(); len(names) != 2 || names[0] != "export-png" || names[1] != "export-gif" {
		t.Fatalf("calls %v", names)
	}
	if _, err := os.Stat("/tmp/wx-linux-radar.png"); err == nil {
		t.Fatal("desk wrote the png")
	}
	if _, err := os.Stat("/tmp/wx-linux-radar.gif"); err == nil {
		t.Fatal("desk wrote the gif")
	}
}

func TestProductChangeRefetchesThroughTheCLI(t *testing.T) {
	application := testApp()
	defer application.Quit()
	backend := &fixture.Fake{}
	st := store.New(backend, nil, true)
	desk := NewDesk(application, st, nil)
	defer desk.Window.Close()
	desk.RadarPanels[0].Product.SetSelectedIndex(3)
	if st.RadarProduct != "echo-tops" {
		t.Fatalf("product %s", st.RadarProduct)
	}
	found := false
	for _, call := range backend.Calls {
		if call[0] == "radar" && call[2] == "echo-tops" {
			found = true
		}
	}
	if !found {
		t.Fatalf("calls %#v", backend.Calls)
	}
}

func TestOutlookChaseClimateTropicsAndGridRenderCLIJSON(t *testing.T) {
	application := testApp()
	defer application.Quit()
	backend := &fixture.Fake{}
	st := store.New(backend, nil, true)
	st.Payload = fixture.Payload
	st.Outlook = map[string]any{
		"location": "Fort Wayne, IN",
		"pattern_shift": map[string]any{
			"has_shift": true,
			"summary":   "Cooling into the 8-14 day",
		},
		"drought": map[string]any{"status": "No Drought", "target": "Oct 2026"},
		"outlooks": []any{
			map[string]any{
				"horizon":            "6-10 Day",
				"temp_category":      "Above",
				"temp_probability":   55.0,
				"precip_category":    "Below",
				"precip_probability": 40.0,
			},
		},
	}
	st.Chase = map[string]any{
		"total_clusters": 1.0,
		"total_alerts":   4.0,
		"clusters": []any{
			map[string]any{
				"name":           "Northern Indiana",
				"score":          80.0,
				"total_alerts":   4.0,
				"primary_hazard": "Severe Thunderstorm Warning",
				"nearest_radar":  "KIWX",
				"center_lat":     41.1,
				"center_lon":     -85.14,
			},
		},
		"spc": map[string]any{"day1": map[string]any{"category": map[string]any{"name": "Slight Risk"}}},
	}
	st.Climate = map[string]any{
		"climate": map[string]any{
			"station_name":   "Fort Wayne Intl",
			"normals_period": "1991–2020",
			"today_normals": map[string]any{
				"normal_high_f": 68.0, "normal_low_f": 46.0, "normal_high_c": 20.0, "normal_low_c": 8.0,
			},
			"records": map[string]any{
				"record_high": map[string]any{"value_f": 92.0, "value_c": 33.0, "years": []any{1954.0}},
				"record_low":  map[string]any{"value_f": 28.0, "value_c": -2.0, "years": []any{1981.0}},
			},
			"departure": map[string]any{"summary": "+5.2°F Above Normal"},
		},
	}
	st.History = map[string]any{
		"summary": map[string]any{"days_count": 2.0},
		"days": []any{
			map[string]any{
				"date": "2026-10-03", "temperature_max_f": 70.0, "temperature_min_f": 48.0, "precipitation_in": 0.1,
				"temperature_max_c": 21.0, "temperature_min_c": 9.0, "precipitation_mm": 2.5,
			},
		},
	}
	st.Tropics = map[string]any{
		"tropics": map[string]any{
			"total_active": 1.0,
			"storms": []any{
				map[string]any{
					"name": "Milton", "category_label": "Category 3", "wind_speed_mph": 120.0,
					"wind_speed_kmh": 193.0, "movement_compass": "NE", "headline": "Moving northeast",
				},
			},
			"disturbances": []any{map[string]any{"name": "AL91", "chance_48h": 20.0, "chance_7d": 40.0}},
		},
	}
	st.Favorites = []store.Favorite{{Name: "Home", Value: "Fort Wayne, IN"}}
	st.GridCards = []store.GridCard{{
		LocationKey: "Fort Wayne, IN", DisplayName: "Home", Payload: fixture.Payload,
	}}
	desk := NewDesk(application, st, nil)
	defer desk.Window.Close()

	outlook := desk.SectionText("wx.outlooks")
	for _, want := range []string{"Cooling into the 8-14 day", "6-10 Day", "Above 55%", "Drought: No Drought (Oct 2026)"} {
		if !contains(outlook, want) {
			t.Fatalf("outlook %q missing %q", outlook, want)
		}
	}
	chase := desk.SectionText("wx.chase")
	for _, want := range []string{"Northern Indiana", "SPC Day 1: Slight Risk", "KIWX"} {
		if !contains(chase, want) {
			t.Fatalf("chase %q missing %q", chase, want)
		}
	}
	button := findButton(desk.Chase.Root, "Open on radar")
	if button == nil {
		t.Fatal("missing chase button")
	}

	climate := desk.SectionText("wx.climate")
	for _, want := range []string{"FORT WAYNE INTL", "Normal high 68°F", "Record high 92°F", "+5.2°F Above Normal", "2026-10-03", "H 70°F"} {
		if !contains(climate, want) {
			t.Fatalf("climate %q missing %q", climate, want)
		}
	}
	tropics := desk.SectionText("wx.tropics")
	for _, want := range []string{"1 ACTIVE TROPICAL CYCLONE", "Milton", "120 mph", "AL91", "48h 20%"} {
		if !contains(tropics, want) {
			t.Fatalf("tropics %q missing %q", tropics, want)
		}
	}
	st.Units = "metric"
	desk.Tropics.Refresh(st)
	desk.Climate.Refresh(st)
	if tropics = desk.SectionText("wx.tropics"); !contains(tropics, "193 km/h") {
		t.Fatalf("metric tropics %q", tropics)
	}
	climate = desk.SectionText("wx.climate")
	if !contains(climate, "Normal high 20°C") || !contains(climate, "2.50 mm") {
		t.Fatalf("metric climate %q", climate)
	}

	button.OnTapped()
	if st.Tab != "radar" || st.RadarRadius != 250 || st.Location != "41.1000,-85.1400" {
		t.Fatalf("tab %s radius %v location %s", st.Tab, st.RadarRadius, st.Location)
	}
	if desk.Location.Text != "41.1000,-85.1400" {
		t.Fatalf("location entry did not update on chase: %q", desk.Location.Text)
	}
	if desk.Visible() != "radar" {
		t.Fatalf("visible %s", desk.Visible())
	}
	found := false
	for _, call := range backend.Calls {
		if call[0] == "radar" && call[3] == 250.0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("calls %#v", backend.Calls)
	}
	st.Units = "imperial"
	desk.Grid.Refresh(st)
	grid := desk.SectionText("wx.grid")
	if !contains(grid, "Home") || !contains(grid, "72°") {
		t.Fatalf("grid %q", grid)
	}
	desk.Grid.Name.SetText("Cabin")
	desk.Grid.Value.SetText("46803")
	desk.Grid.AddBtn.OnTapped()
	pinned := false
	for _, fav := range st.Favorites {
		if fav.Value == "46803" {
			pinned = true
		}
	}
	if !pinned {
		t.Fatalf("favorites %#v", st.Favorites)
	}
	hourly := false
	for _, call := range backend.Calls {
		if call[0] == "weather" && call[1] == "46803" && call[3] == false {
			hourly = true
		}
	}
	if !hourly {
		t.Fatalf("grid calls %#v", backend.Calls)
	}
}

func TestBootOpensDeskAndCloseStopsRadar(t *testing.T) {
	defer fixture.GuardHome(t)()
	application := testApp()
	dir := t.TempDir()
	binary := filepath.Join(dir, "wx")
	script := `#!/usr/bin/env python3
import json, sys
cmd = sys.argv[1] if len(sys.argv) > 1 and not sys.argv[1].startswith("-") else ""
if cmd == "radar":
    json.dump({"product":"composite-reflectivity","product_label":"Composite","location":"Stub","valid_time":"2026-10-04T15:00:00Z","image_base64":"","frames":[]}, sys.stdout)
elif cmd == "outlook":
    json.dump({"location":"Stub","fetched_at":"2026-10-04T15:00:00Z","outlooks":[],"pattern_shift":{"has_shift":False,"summary":""}}, sys.stdout)
elif cmd == "chase":
    json.dump({"generated_at":"2026-10-04T15:00:00Z","total_alerts":0,"total_clusters":0,"clusters":[]}, sys.stdout)
else:
    json.dump({"conditions":{"station":"KFWA","location":"Fort Wayne, IN","temperature_f":72,"description":"Fair","condition_code":"clear-day","nowcast":{"headline":"Dry next 6h","is_active_precip":False,"summary":"Dry","primary_phase":"none","intervals":[]}},"forecast":{"periods":[{"name":"Tonight","temperature_f":60,"short_description":"Clear"}],"hourly":[{"name":"4 PM","start_time":"2026-10-04T20:00:00Z","temperature_f":70}]},"alerts":[{"event":"Wind Advisory","severity":"Minor","headline":"Breezy"}]}, sys.stdout)
sys.exit(0)
`
	if err := os.WriteFile(binary, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WX_CONFIG", filepath.Join(dir, "config.json"))
	t.Setenv("WX_BINARY", binary)
	t.Setenv("WX_REFRESH_SECONDS", "3600")
	t.Setenv("WX_RADAR_REFRESH_SECONDS", "3600")
	shell := NewShell(application, newBootCLI(binary), newBootPrefs(filepath.Join(dir, "config.json")))
	shell.Store.Sync = true
	defer shell.Quit()
	shell.Start(true)
	if shell.Desk == nil {
		t.Fatal("desk did not open")
	}
	text := shell.Desk.SectionText("wx.status")
	if !contains(text, "🟠") {
		t.Fatalf("status %q", text)
	}
	if !shell.Store.DeskOpen {
		t.Fatal("store desk closed")
	}
	shell.Desk.Window.Close()
	if shell.Desk != nil {
		t.Fatal("window was kept")
	}
	if shell.Store.DeskOpen || shell.Store.LoopPlaying {
		t.Fatal("close did not stop the desk")
	}
}

func TestCityFieldStaysAboveTheRadarAndRadarFillsItsPane(t *testing.T) {
	application := testApp()
	defer application.Quit()
	st := store.New(&fixture.Fake{}, nil, true)
	st.Payload = fixture.Payload
	st.RadarFrames = []store.Frame{{PNG: solidPNG(t, 40, 30, color.NRGBA{R: 255, G: 32, B: 32, A: 255}), Label: "LIVE", Live: true}}
	desk := NewDesk(application, st, nil)
	defer desk.Window.Close()

	canvas := software.NewCanvas()
	canvas.SetPadded(false)
	canvas.SetContent(desk.Window.Content())
	canvas.Resize(fyne.NewSize(1080, 720))

	content := canvas.Content()
	locAt, locOK := originOf(content, desk.Location)
	if !locOK {
		t.Fatal("missing city field")
	}
	picture := desk.RadarPanels[0].Picture
	if picture.Size().Height < 360 {
		t.Fatalf("radar picture is a short strip: %v", picture.Size())
	}
	picAt, ok := originOf(content, picture)
	if !ok {
		t.Fatal("missing picture")
	}
	if picAt.Y < locAt.Y+desk.Location.Size().Height-1 {
		t.Fatalf("radar covers the city field: city %v radar %v", locAt, picAt)
	}
	img := canvas.Capture().(*image.NRGBA)
	red := 0
	bleed := 0
	for y := int(picAt.Y); y < int(picAt.Y+picture.Size().Height); y++ {
		for x := int(picAt.X); x < int(picAt.X+picture.Size().Width); x++ {
			if !image.Pt(x, y).In(img.Bounds()) {
				continue
			}
			c := img.NRGBAAt(x, y)
			if c.R > 200 && c.G < 80 && c.B < 80 {
				red++
			}
			if x < int(picAt.X)+12 && c.G > 180 && c.B > 180 && c.R < 120 {
				bleed++
			}
		}
	}
	if red < 80000 {
		t.Fatalf("radar pane stayed blank: %d red pixels, picture %v at %v", red, picture.Size(), picAt)
	}
	if bleed > 20 {
		t.Fatalf("left column cuts into the radar: %d pixels", bleed)
	}

	canvas.Resize(fyne.NewSize(720, 540))
	if picture.Size().Height < 160 || picture.Size().Width < 160 {
		t.Fatalf("narrow radar is a thumbnail: %v", picture.Size())
	}
}

func solidPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	drawFill(img, c)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func drawFill(img *image.NRGBA, c color.NRGBA) {
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			img.SetNRGBA(x, y, c)
		}
	}
}

func originOf(root, target fyne.CanvasObject) (fyne.Position, bool) {
	var found fyne.Position
	var ok bool
	var visit func(fyne.CanvasObject, fyne.Position)
	visit = func(o fyne.CanvasObject, at fyne.Position) {
		if o == nil || ok {
			return
		}
		at = at.Add(o.Position())
		if o == target {
			found = at
			ok = true
			return
		}
		switch w := o.(type) {
		case *fyne.Container:
			for _, child := range w.Objects {
				visit(child, at)
			}
		case *Section:
			visit(w.Obj, at)
		case *container.Scroll:
			visit(w.Content, at)
		case *container.Clip:
			visit(w.Content, at)
		case *container.Split:
			visit(w.Leading, at)
			visit(w.Trailing, at)
		case *DualPane:
			visit(w.split, at)
		case *chipSlot:
			visit(w.body, at)
		case *minClamp:
			visit(w.content, at)
		}
	}
	visit(root, fyne.NewPos(0, 0))
	return found, ok
}

func contains(text, needle string) bool {
	return strings.Contains(text, needle)
}

func TestFreshnessPillRefreshAndErrorWithStaleConditions(t *testing.T) {
	application := testApp()
	defer application.Quit()
	backend := &fixture.Fake{}
	st := store.New(backend, nil, true)
	st.Payload = fixture.Payload
	st.LastRefreshed = time.Now().Add(-2 * time.Minute)
	desk := NewDesk(application, st, nil)
	defer desk.Window.Close()

	fresh := desk.SectionText("wx.freshness")
	if !contains(fresh, "2m ago") {
		t.Fatalf("freshness %q missing 2m ago", fresh)
	}
	if got := color.NRGBAModel.Convert(desk.freshDot.FillColor).(color.NRGBA); got != colGreen {
		t.Fatalf("fresh dot color %v, want %v", got, colGreen)
	}

	// Stale conditions + error surfaces error in both freshness pill and observation.
	st.Error = "upstream timeout"
	desk.onStore("weather")
	fresh = desk.SectionText("wx.freshness")
	if !contains(fresh, "Error") {
		t.Fatalf("error freshness %q", fresh)
	}
	if got := color.NRGBAModel.Convert(desk.freshDot.FillColor).(color.NRGBA); got != colRed {
		t.Fatalf("error dot color %v, want %v", got, colRed)
	}
	obs := desk.SectionText("wx.observation")
	if !contains(obs, "upstream timeout") || !contains(obs, "FORT WAYNE, IN") {
		t.Fatalf("stale observation with error %q", obs)
	}

	// Refresh button and Ctrl+R / F5 call RefreshActiveSurface.
	beforeCalls := len(backend.Names())
	desk.RefreshBtn.OnTapped()
	if len(backend.Names()) <= beforeCalls {
		t.Fatal("RefreshBtn did not fetch")
	}
	beforeCalls = len(backend.Names())
	if sh, ok := desk.Window.Canvas().(interface{ TypedShortcut(fyne.Shortcut) }); ok {
		sh.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyR, Modifier: fyne.KeyModifierControl})
		if len(backend.Names()) <= beforeCalls {
			t.Fatal("Ctrl+R did not refresh active surface")
		}
	}
	beforeCalls = len(backend.Names())
	if onKey := desk.Window.Canvas().OnTypedKey(); onKey != nil {
		onKey(&fyne.KeyEvent{Name: fyne.KeyF5})
	}
	if len(backend.Names()) <= beforeCalls {
		t.Fatal("F5 did not refresh active surface")
	}
}

func TestDeskParityCardsAndEnrichments(t *testing.T) {
	application := testApp()
	defer application.Quit()
	st := store.New(&fixture.Fake{}, nil, true)
	st.Payload = map[string]any{
		"conditions": map[string]any{
			"station":        "KFWA",
			"observed_at":    "2026-10-04T15:00:00Z",
			"location":       "Fort Wayne, IN",
			"description":    "Partly Cloudy",
			"condition_code": "partly-cloudy-day",
			"temperature_f":  72.0,
			"temperature_c":  22.2,
			"dew_point_f":    58.0,
			"dew_point_c":    14.4,
			"wind_mph":       12.0,
			"wind_kph":       19.3,
			"wind_gust_mph":  24.0,
			"wind_gust_kph":  38.6,
			"wind_direction": "NW",
			"humidity_pct":   60.0,
		},
		"astronomy": map[string]any{
			"sunrise":               "2026-10-04T11:30:00Z",
			"sunset":                "2026-10-04T23:10:00Z",
			"solar_noon":            "2026-10-04T17:20:00Z",
			"day_length":            "11h 40m",
			"solar_elevation_deg":   34.5,
			"solar_azimuth_deg":     185.0,
			"current_period":        "Day",
			"moon_phase":            "Waxing Gibbous",
			"moon_illumination_pct": 78.0,
			"moon_age_days":         10.2,
		},
		"air_quality": map[string]any{
			"aqi":             112.0,
			"category":        "Unhealthy for Sensitive Groups",
			"uv_index":        6.5,
			"uv_category":     "High",
			"pm2_5":           40.2,
			"pm10":            55.0,
			"ozone":           95.0,
			"smoke_advisory":  "Elevated PM2.5 smoke particulates active.",
			"health_advisory": "Sensitive groups should reduce exertion.",
		},
		"outdoor_window": map[string]any{
			"start_time":         "2026-10-04T18:00:00Z",
			"end_time":           "2026-10-04T19:30:00Z",
			"duration_minutes":   90.0,
			"activity":           "general",
			"score":              86.0,
			"rating":             "Excellent",
			"temperature_f":      71.0,
			"wind_mph":           8.0,
			"precip_probability": 5.0,
			"is_golden_hour":     true,
			"summary":            "Comfortable temps and light winds.",
			"reasons":            []any{"Dry window", "Low humidity"},
		},
	}
	st.Briefing = map[string]any{
		"location": "Fort Wayne, IN",
		"wfo":      "IWX",
		"afd": map[string]any{
			"wfo":          "IWX",
			"key_messages": "Quiet mid-week pattern.",
			"synopsis":     "High pressure builds across the Great Lakes.",
			"forecaster":   "NWS IWX",
		},
		"hwo": map[string]any{
			"no_hazards": true,
		},
	}
	st.Chase = map[string]any{
		"total_clusters": 0.0,
		"total_alerts":   0.0,
		"clusters":       []any{},
		"spc": map[string]any{
			"day1": map[string]any{"category": map[string]any{"name": "Slight Risk"}, "tornado_prob": "5%", "tornado_sig": true},
			"day2": map[string]any{"category": map[string]any{"name": "Marginal Risk"}, "hail_prob": "15%"},
			"day3": map[string]any{"category": map[string]any{"name": "Marginal Risk"}, "severe_prob": "5%"},
			"active_mcds": []any{
				map[string]any{"name": "MD 1042", "title": "MD 1042 Concerning Severe Potential", "concerning": "Severe thunderstorm watch likely", "watch_probability": "80%"},
			},
			"active_watches": []any{
				map[string]any{"type": "Severe Thunderstorm Watch", "watch_number": 412.0, "headline": "Severe Thunderstorm Watch #412"},
			},
		},
	}
	st.Sounding = map[string]any{
		"sounding": map[string]any{
			"station_id":   "KILX",
			"station_name": "Lincoln, IL",
			"provider":     "NOAA/RAP",
			"indices": map[string]any{
				"sbcape_jkg":          2100.0,
				"mlcape_jkg":          1650.0,
				"bulk_shear_0_6km_kt": 45.0,
				"convective_risk":     "Moderate Instability",
			},
		},
	}
	st.Climate = map[string]any{
		"climate": map[string]any{
			"station_name": "Fort Wayne Intl",
			"today_normals": map[string]any{
				"normal_high_f": 68.0, "normal_low_f": 46.0, "normal_mean_f": 57.0,
			},
			"records": map[string]any{
				"record_high":  map[string]any{"value_f": 92.0, "years": []any{1954.0}},
				"record_low":   map[string]any{"value_f": 28.0, "years": []any{1981.0}},
				"coldest_high": map[string]any{"value_f": 41.0, "years": []any{1974.0}},
				"warmest_low":  map[string]any{"value_f": 69.0, "years": []any{2007.0}},
			},
			"monthly_normals": map[string]any{
				"month_name": "October", "normal_avg_high_f": 64.0, "normal_avg_low_f": 43.0, "normal_total_precip_in": 2.95,
			},
		},
	}
	st.Tropics = map[string]any{
		"tropics": map[string]any{
			"total_active": 1.0,
			"storms": []any{
				map[string]any{
					"name": "Milton", "category_label": "Category 3", "wind_speed_mph": 120.0,
					"pressure_mb": 948.0, "pressure_inhg": 27.99, "proximity_text": "210 mi SW of Tampa",
					"latitude": 25.5, "longitude": -84.2, "public_advisory_url": "https://nhc.noaa.gov/adv",
				},
			},
		},
	}

	desk := NewDesk(application, st, nil)
	defer desk.Window.Close()

	obs := desk.SectionText("wx.observation")
	for _, want := range []string{"DEW POINT", "58°", "WIND GUST", "24 mph"} {
		if !contains(obs, want) {
			t.Fatalf("obs %q missing %q", obs, want)
		}
	}
	ephem := desk.SectionText("wx.ephemeris")
	for _, want := range []string{"+34.5°", "11h 40m", "Waxing Gibbous", "78% illuminated"} {
		if !contains(ephem, want) {
			t.Fatalf("ephem %q missing %q", ephem, want)
		}
	}
	aqi := desk.SectionText("wx.aqi")
	for _, want := range []string{"112 / 500", "UV 6.5", "WILDFIRE SMOKE", "PM2.5", "40.2"} {
		if !contains(aqi, want) {
			t.Fatalf("aqi %q missing %q", aqi, want)
		}
	}
	win := desk.SectionText("wx.window")
	for _, want := range []string{"86/100", "EXCELLENT", "GOLDEN HOUR", "Comfortable temps"} {
		if !contains(win, want) {
			t.Fatalf("window %q missing %q", win, want)
		}
	}
	briefing := desk.SectionText("wx.briefing")
	for _, want := range []string{"WFO IWX", "Quiet mid-week pattern.", "No hazardous weather"} {
		if !contains(briefing, want) {
			t.Fatalf("briefing %q missing %q", briefing, want)
		}
	}
	chase := desk.SectionText("wx.chase")
	for _, want := range []string{"SPC Day 2: Marginal Risk", "SPC Day 3: Marginal Risk", "MD 1042", "Severe Thunderstorm Watch #412", "KILX", "2100 J/kg", "45 kt"} {
		if !contains(chase, want) {
			t.Fatalf("chase %q missing %q", chase, want)
		}
	}
	climate := desk.SectionText("wx.climate")
	for _, want := range []string{"Coldest high 41°F", "Warmest low 69°F", "October Normals"} {
		if !contains(climate, want) {
			t.Fatalf("climate %q missing %q", climate, want)
		}
	}
	tropics := desk.SectionText("wx.tropics")
	for _, want := range []string{"948 mb", "210 mi SW of Tampa", "Open on radar", "Advisory"} {
		if !contains(tropics, want) {
			t.Fatalf("tropics %q missing %q", tropics, want)
		}
	}
}

func TestRadarTopicUpdateAndLegendControls(t *testing.T) {
	application := testApp()
	defer application.Quit()
	st := store.New(&fixture.Fake{}, nil, true)
	png1 := solidPNG(t, 20, 20, color.NRGBA{R: 255, A: 255})
	png2 := solidPNG(t, 20, 20, color.NRGBA{G: 255, A: 255})
	st.RadarFrames = []store.Frame{
		{ValidTime: "2026-10-04T14:50:00Z", PNG: png1, Label: "F1"},
		{ValidTime: "2026-10-04T15:00:00Z", PNG: png2, Label: "LIVE", Live: true},
	}
	st.FrameIndex = 0
	desk := NewDesk(application, st, nil)
	defer desk.Window.Close()

	radarText := desk.SectionText("wx.radar")
	if !contains(radarText, "dBZ") || desk.RadarPanels[0].liveChip.Text != "LIVE" {
		t.Fatalf("radar controls/legend missing: text=%q live=%q", radarText, desk.RadarPanels[0].liveChip.Text)
	}
	if desk.RadarPanels[0].Frame.Text != "F1" || desk.RadarPanels[0].Timestamp.Text == "" {
		t.Fatalf("frame %q timestamp %q", desk.RadarPanels[0].Frame.Text, desk.RadarPanels[0].Timestamp.Text)
	}

	// JumpToLive switches to last frame via liveChip tap.
	desk.RadarPanels[0].liveChip.Tapped(&fyne.PointEvent{})
	if st.FrameIndex != 1 || desk.RadarPanels[0].Frame.Text != "LIVE" {
		t.Fatalf("jump to live failed: idx=%d label=%q", st.FrameIndex, desk.RadarPanels[0].Frame.Text)
	}

	// Popup clamp stays inside canvas bounds.
	pos := clampPopupPos(fyne.NewPos(920, 740), fyne.NewSize(180, 200), fyne.NewSize(940, 760))
	if pos.X+180 > 940 || pos.Y+200 > 760 {
		t.Fatalf("popup not clamped: %v", pos)
	}
}

func TestFeelsLikeTileLabel(t *testing.T) {
	if got := feelsLikeTileLabel(map[string]any{"temperature_c": -3.0, "wind_chill_c": -11.0}); got != "Wind Chill" {
		t.Fatalf("got %q, want Wind Chill", got)
	}
	if got := feelsLikeTileLabel(map[string]any{"temperature_c": 32.0, "heat_index_c": 39.0}); got != "Heat Index" {
		t.Fatalf("got %q, want Heat Index", got)
	}
	if got := feelsLikeTileLabel(map[string]any{"temperature_c": 18.0, "feels_like_c": 18.0}); got != "Feels" {
		t.Fatalf("got %q, want Feels", got)
	}
}
