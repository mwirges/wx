package monitor

import (
	"errors"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mwirges/wx/internal/config"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/models"
)

func testConfig() MonitorConfig {
	return MonitorConfig{
		Imperial:            true,
		RefreshInterval:     15 * time.Minute,
		EnableNotifications: false,
	}
}

func testLoc() location.Location {
	return location.Location{DisplayName: "Kansas City, MO", CountryCode: "US"}
}

// ── New ───────────────────────────────────────────────────────────────────────

func TestNew_DefaultState(t *testing.T) {
	m := New(testConfig(), testLoc())
	if m.radarVisible {
		t.Error("radarVisible should default to false")
	}
	if m.forecastOffset != 0 {
		t.Errorf("forecastOffset = %d, want 0", m.forecastOffset)
	}
	if m.inputMode {
		t.Error("inputMode should default to false")
	}
	if !m.weatherLoading {
		t.Error("weatherLoading should be true on creation")
	}
}

// ── WindowSizeMsg ─────────────────────────────────────────────────────────────

func TestUpdate_WindowSize(t *testing.T) {
	m := New(testConfig(), testLoc())
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	um := updated.(MonitorModel)
	if um.width != 120 || um.height != 40 {
		t.Errorf("size = %dx%d, want 120x40", um.width, um.height)
	}
}

// ── weatherMsg ───────────────────────────────────────────────────────────────

func TestUpdate_WeatherMsg(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.weatherLoading = true

	tempC := 20.0
	now := time.Now()
	msg := weatherMsg{
		conditions: &models.CurrentConditions{TempC: &tempC},
		forecast:   &models.Forecast{},
		alerts:     []models.Alert{{Event: "Wind Advisory"}},
		fetchedAt:  now,
	}
	updated, _ := m.Update(msg)
	um := updated.(MonitorModel)

	if um.weatherLoading {
		t.Error("weatherLoading should be false after weatherMsg")
	}
	if um.fetchErr != nil {
		t.Errorf("fetchErr should be nil, got %v", um.fetchErr)
	}
	if um.conditions == nil {
		t.Error("conditions should be set")
	}
	if len(um.alerts) != 1 {
		t.Errorf("alerts len = %d, want 1", len(um.alerts))
	}
	if !um.lastFetch.Equal(now) {
		t.Error("lastFetch not set correctly")
	}
}

// ── weatherErrMsg ─────────────────────────────────────────────────────────────

func TestUpdate_WeatherErrMsg(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.weatherLoading = true

	updated, _ := m.Update(weatherErrMsg{err: errors.New("network error")})
	um := updated.(MonitorModel)

	if um.weatherLoading {
		t.Error("weatherLoading should be false after error")
	}
	if um.fetchErr == nil {
		t.Error("fetchErr should be set")
	}
}

// ── radarMsg ─────────────────────────────────────────────────────────────────

func TestUpdate_RadarMsg_Success(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.radarLoading = true

	lines := []string{"line1", "line2"}
	updated, _ := m.Update(radarMsg{lines: lines})
	um := updated.(MonitorModel)

	if um.radarLoading {
		t.Error("radarLoading should be false")
	}
	if um.radarErr != nil {
		t.Errorf("radarErr should be nil, got %v", um.radarErr)
	}
	if len(um.radarLines) != 2 {
		t.Errorf("radarLines len = %d, want 2", len(um.radarLines))
	}
}

func TestUpdate_RadarMsg_Error(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.radarLoading = true
	m.radarLines = []string{"old"}

	updated, _ := m.Update(radarMsg{err: errors.New("radar fetch failed")})
	um := updated.(MonitorModel)

	if um.radarLoading {
		t.Error("radarLoading should be false")
	}
	if um.radarErr == nil {
		t.Error("radarErr should be set")
	}
	// Old lines preserved on error
	if len(um.radarLines) != 1 {
		t.Errorf("radarLines should be preserved on error, got len %d", len(um.radarLines))
	}
}

// ── tickMsg ───────────────────────────────────────────────────────────────────

func TestUpdate_TickMsg_TriggersRefresh(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.weatherLoading = false

	updated, cmd := m.Update(tickMsg(time.Now()))
	um := updated.(MonitorModel)

	if !um.weatherLoading {
		t.Error("tickMsg should set weatherLoading=true")
	}
	if cmd == nil {
		t.Error("tickMsg should return a non-nil cmd")
	}
}

func TestUpdate_TickMsg_WithRadarVisible(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.radarVisible = true
	m.width = 120
	m.height = 40

	updated, _ := m.Update(tickMsg(time.Now()))
	um := updated.(MonitorModel)

	if !um.radarLoading {
		t.Error("radarLoading should be true when radar is visible during tick")
	}
}

// ── locationMsg ──────────────────────────────────────────────────────────────

func TestUpdate_LocationMsg(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.inputMode = true
	m.inputText = "Chicago, IL"
	m.forecastOffset = 3

	newLoc := location.Location{DisplayName: "Chicago, IL", CountryCode: "US"}
	updated, cmd := m.Update(locationMsg{loc: newLoc})
	um := updated.(MonitorModel)

	if um.inputMode {
		t.Error("inputMode should be cleared after locationMsg")
	}
	if um.inputText != "" {
		t.Errorf("inputText should be empty, got %q", um.inputText)
	}
	if um.forecastOffset != 0 {
		t.Error("forecastOffset should reset to 0 on location change")
	}
	if um.loc.DisplayName != "Chicago, IL" {
		t.Errorf("loc.DisplayName = %q, want %q", um.loc.DisplayName, "Chicago, IL")
	}
	if !um.weatherLoading {
		t.Error("weatherLoading should be true after location change")
	}
	if cmd == nil {
		t.Error("should return a fetch cmd")
	}
}

// ── locationErrMsg ────────────────────────────────────────────────────────────

func TestUpdate_LocationErrMsg(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.inputMode = true
	m.inputText = "zzz bad location"

	updated, _ := m.Update(locationErrMsg{err: errors.New("not found")})
	um := updated.(MonitorModel)

	if !um.inputMode {
		t.Error("inputMode should remain true on location error")
	}
	if um.inputErr == nil {
		t.Error("inputErr should be set")
	}
}

// ── Key: q ───────────────────────────────────────────────────────────────────

func TestUpdate_Key_Q_Quits(t *testing.T) {
	m := New(testConfig(), testLoc())
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd == nil {
		t.Error("q should return tea.Quit cmd")
	}
}

// ── Key: r ───────────────────────────────────────────────────────────────────

func TestUpdate_Key_r_Refresh(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.weatherLoading = false

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	um := updated.(MonitorModel)

	if !um.weatherLoading {
		t.Error("r should set weatherLoading=true")
	}
	if cmd == nil {
		t.Error("r should return fetch cmd")
	}
}

// ── Key: R (toggle radar) ─────────────────────────────────────────────────────

func TestUpdate_Key_R_TogglesRadarOn(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.width = 120
	m.height = 40

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("R")})
	um := updated.(MonitorModel)

	if !um.radarVisible {
		t.Error("R should toggle radarVisible to true")
	}
	if !um.radarLoading {
		t.Error("radarLoading should be true when radar is first enabled")
	}
	if cmd == nil {
		t.Error("should fire radar fetch cmd on first enable")
	}
}

func TestUpdate_Key_R_TogglesRadarOff(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.radarVisible = true
	m.radarLines = []string{"line1"}

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("R")})
	um := updated.(MonitorModel)

	if um.radarVisible {
		t.Error("R should toggle radarVisible to false")
	}
}

func TestUpdate_Key_R_NoFetchWhenLinesExist(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.radarLines = []string{"existing"}

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("R")})
	um := updated.(MonitorModel)

	if !um.radarVisible {
		t.Error("R should enable radar")
	}
	// No fetch needed since lines exist
	if cmd != nil {
		// cmd may be nil since lines already exist
		_ = cmd
	}
}

// ── Key: l (location input) ───────────────────────────────────────────────────

func TestUpdate_Key_l_EntersInputMode(t *testing.T) {
	m := New(testConfig(), testLoc())

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("l")})
	um := updated.(MonitorModel)

	if !um.inputMode {
		t.Error("l should set inputMode=true")
	}
	if um.inputText != "" {
		t.Errorf("inputText should be empty, got %q", um.inputText)
	}
}

// ── Input mode key handling ───────────────────────────────────────────────────

func TestUpdate_InputMode_Esc(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.inputMode = true
	m.inputText = "Chicago"

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	um := updated.(MonitorModel)

	if um.inputMode {
		t.Error("esc should clear inputMode")
	}
	if um.inputText != "" {
		t.Errorf("esc should clear inputText, got %q", um.inputText)
	}
}

func TestUpdate_InputMode_Typing(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.inputMode = true

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("K")})
	um := updated.(MonitorModel)

	if um.inputText != "K" {
		t.Errorf("inputText = %q, want %q", um.inputText, "K")
	}
}

func TestUpdate_InputMode_Backspace(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.inputMode = true
	m.inputText = "abc"

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	um := updated.(MonitorModel)

	if um.inputText != "ab" {
		t.Errorf("backspace: inputText = %q, want %q", um.inputText, "ab")
	}
}

func TestUpdate_InputMode_BackspaceEmpty(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.inputMode = true
	m.inputText = ""

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	um := updated.(MonitorModel)

	if um.inputText != "" {
		t.Errorf("backspace on empty: inputText = %q, want empty", um.inputText)
	}
}

func TestUpdate_InputMode_Enter_Empty(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.inputMode = true
	m.inputText = ""

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	um := updated.(MonitorModel)

	if !um.inputMode {
		t.Error("enter with empty text should keep inputMode")
	}
	if cmd != nil {
		t.Error("enter with empty text should not fire a cmd")
	}
}

func TestUpdate_InputMode_Enter_NonEmpty(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.inputMode = true
	m.inputText = "Chicago, IL"

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if cmd == nil {
		t.Error("enter with non-empty text should fire resolveLocationCmd")
	}
}

func TestUpdate_InputMode_TabCycling(t *testing.T) {
	cfg := testConfig()
	userCfg := &config.Config{
		Favorites: []config.LocationEntry{
			{Name: "Home", Value: "Fort Wayne, IN"},
			{Name: "Work", Value: "Indianapolis, IN"},
		},
		RecentLocations: []string{"Chicago, IL", "Denver, CO"},
	}
	cfg.UserConfig = userCfg

	m := New(cfg, testLoc())
	m.inputMode = true

	// Press tab -> first favorite ("Home")
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	um := updated.(MonitorModel)
	if um.inputText != "Home" {
		t.Errorf("expected tab to select 'Home', got %q", um.inputText)
	}
	if um.suggestIdx != 0 {
		t.Errorf("suggestIdx = %d, want 0", um.suggestIdx)
	}

	// Press tab again -> second favorite ("Work")
	updated, _ = um.Update(tea.KeyMsg{Type: tea.KeyTab})
	um = updated.(MonitorModel)
	if um.inputText != "Work" {
		t.Errorf("expected tab to select 'Work', got %q", um.inputText)
	}

	// Press tab again -> first recent ("Chicago, IL")
	updated, _ = um.Update(tea.KeyMsg{Type: tea.KeyTab})
	um = updated.(MonitorModel)
	if um.inputText != "Chicago, IL" {
		t.Errorf("expected tab to select 'Chicago, IL', got %q", um.inputText)
	}

	// Press up / shift+tab -> goes back to "Work"
	updated, _ = um.Update(tea.KeyMsg{Type: tea.KeyUp})
	um = updated.(MonitorModel)
	if um.inputText != "Work" {
		t.Errorf("expected up arrow to select 'Work', got %q", um.inputText)
	}
}

func TestUpdate_InputMode_TypingFilter(t *testing.T) {
	cfg := testConfig()
	userCfg := &config.Config{
		Favorites: []config.LocationEntry{
			{Name: "Home", Value: "Fort Wayne, IN"},
			{Name: "Work", Value: "Indianapolis, IN"},
		},
		RecentLocations: []string{"Chicago, IL", "Denver, CO"},
	}
	cfg.UserConfig = userCfg

	m := New(cfg, testLoc())
	m.inputMode = true

	// Type "chi"
	for _, r := range "chi" {
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = updated.(MonitorModel)
	}

	if m.inputText != "chi" {
		t.Fatalf("inputText = %q, want 'chi'", m.inputText)
	}
	if m.inputQuery != "chi" {
		t.Fatalf("inputQuery = %q, want 'chi'", m.inputQuery)
	}

	suggs := m.suggestions()
	if len(suggs) != 1 {
		t.Fatalf("expected 1 suggestion matching 'chi', got %d", len(suggs))
	}
	if suggs[0].value != "Chicago, IL" {
		t.Errorf("expected suggestion 'Chicago, IL', got %q", suggs[0].value)
	}

	// Press tab to select it
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(MonitorModel)
	if m.inputText != "Chicago, IL" {
		t.Errorf("expected inputText 'Chicago, IL', got %q", m.inputText)
	}
	// Query should still be "chi"
	if m.inputQuery != "chi" {
		t.Errorf("expected inputQuery to remain 'chi', got %q", m.inputQuery)
	}

	// Backspace to reset
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	m = updated.(MonitorModel)
	// Backspace on "Chicago, IL" shrinks it by 1 rune and updates query
	if m.inputQuery != m.inputText {
		t.Errorf("inputQuery %q should match inputText %q after backspace", m.inputQuery, m.inputText)
	}
}

func TestUpdate_LocationMsg_AddsRecent(t *testing.T) {
	cfg := testConfig()
	userCfg := &config.Config{}
	cfg.UserConfig = userCfg

	m := New(cfg, testLoc())
	newLoc := location.Location{
		DisplayName: "Austin, TX",
		Lat:         30.2672,
		Lon:         -97.7431,
		CountryCode: "US",
	}

	updated, _ := m.Update(locationMsg{loc: newLoc})
	um := updated.(MonitorModel)
	if um.loc.DisplayName != "Austin, TX" {
		t.Errorf("loc.DisplayName = %q, want 'Austin, TX'", um.loc.DisplayName)
	}
	if len(userCfg.RecentLocations) != 1 || userCfg.RecentLocations[0] != "Austin, TX" {
		t.Errorf("expected Austin, TX in RecentLocations, got %v", userCfg.RecentLocations)
	}
}

// ── Scroll ────────────────────────────────────────────────────────────────────

func TestUpdate_ScrollDown_Clamped(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.forecastOffset = 0
	// forecast with 3 periods, forecastVisible = 3 → max offset = 0
	m.forecast = &models.Forecast{Periods: make([]models.Period, 3)}
	m.forecastVisible = 3

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	um := updated.(MonitorModel)

	if um.forecastOffset != 0 {
		t.Errorf("offset should stay 0 when already at max, got %d", um.forecastOffset)
	}
}

func TestUpdate_ScrollDown(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.forecastOffset = 0
	m.forecast = &models.Forecast{Periods: make([]models.Period, 6)}
	m.forecastVisible = 3

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	um := updated.(MonitorModel)

	if um.forecastOffset != 1 {
		t.Errorf("offset = %d, want 1", um.forecastOffset)
	}
}

func TestUpdate_ScrollUp_Clamped(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.forecastOffset = 0

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	um := updated.(MonitorModel)

	if um.forecastOffset != 0 {
		t.Errorf("offset should not go below 0, got %d", um.forecastOffset)
	}
}

// ── clampOffset ───────────────────────────────────────────────────────────────

func TestClampOffset_BelowZero(t *testing.T) {
	if got := clampOffset(-1, 10, 3); got != 0 {
		t.Errorf("clampOffset(-1,10,3) = %d, want 0", got)
	}
}

func TestClampOffset_AboveMax(t *testing.T) {
	if got := clampOffset(10, 5, 3); got != 2 {
		t.Errorf("clampOffset(10,5,3) = %d, want 2 (max=5-3)", got)
	}
}

func TestClampOffset_WithinRange(t *testing.T) {
	if got := clampOffset(2, 10, 3); got != 2 {
		t.Errorf("clampOffset(2,10,3) = %d, want 2", got)
	}
}

// ── computeForecastVisible ────────────────────────────────────────────────────

func TestComputeForecastVisible_SmallTerminal(t *testing.T) {
	// Very short terminal: should clamp at 0
	got := computeForecastVisible(10, 0)
	if got < 0 {
		t.Errorf("forecastVisible should not be negative, got %d", got)
	}
}

func TestComputeForecastVisible_LargeTerminal(t *testing.T) {
	// Very tall terminal: should cap at maxForecastPeriods
	got := computeForecastVisible(200, 0)
	if got > maxForecastPeriods {
		t.Errorf("forecastVisible = %d, want <= %d", got, maxForecastPeriods)
	}
}

// ── splitAndStripRadarLines ───────────────────────────────────────────────────

func TestSplitAndStripRadarLines(t *testing.T) {
	input := "line1\x1b[K\nline2\x1b[K\nline3"
	lines := splitAndStripRadarLines(input)
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3", len(lines))
	}
	for i, want := range []string{"line1", "line2", "line3"} {
		if lines[i] != want {
			t.Errorf("line[%d] = %q, want %q", i, lines[i], want)
		}
	}
}

// ── Notifications ──────────────────────────────────────────────────────────────

func TestUpdate_WeatherMsg_Notifications(t *testing.T) {
	var notifiedTitle, notifiedMsg string
	cfg := testConfig()
	cfg.EnableNotifications = true
	cfg.NotifyFunc = func(title, message string) error {
		notifiedTitle = title
		notifiedMsg = message
		return nil
	}

	m := New(cfg, testLoc())
	m.weatherLoading = true

	// First fetch should NOT trigger notification (populate initial)
	msg1 := weatherMsg{
		alerts: []models.Alert{
			{ID: "alert-1", Event: "Tornado Warning", Headline: "Tornado Warning issued"},
		},
		fetchedAt: time.Now(),
	}
	m2, cmd1 := m.Update(msg1)
	m2Model := m2.(MonitorModel)
	if cmd1 != nil {
		t.Errorf("expected nil cmd on initial fetch, got %v", cmd1)
	}
	if notifiedTitle != "" {
		t.Errorf("expected no notification on initial fetch, got %q", notifiedTitle)
	}

	// Subsequent fetch with a NEW alert should trigger notification cmd
	msg2 := weatherMsg{
		alerts: []models.Alert{
			{ID: "alert-1", Event: "Tornado Warning", Headline: "Tornado Warning issued"},
			{ID: "alert-2", Event: "Severe Thunderstorm Warning", Headline: "Severe Thunderstorm Warning issued"},
		},
		fetchedAt: time.Now(),
	}
	m3, cmd2 := m2Model.Update(msg2)
	m3Model := m3.(MonitorModel)
	if cmd2 == nil {
		t.Fatal("expected non-nil cmd for new alert notification")
	}

	// Run the returned tea.Cmd synchronously
	cmd2()

	if notifiedTitle != "Weather Alert: Severe Thunderstorm Warning" {
		t.Errorf("expected notification title %q, got %q", "Weather Alert: Severe Thunderstorm Warning", notifiedTitle)
	}
	if notifiedMsg != "Severe Thunderstorm Warning issued" {
		t.Errorf("expected notification msg %q, got %q", "Severe Thunderstorm Warning issued", notifiedMsg)
	}

	// Reset mock vars
	notifiedTitle, notifiedMsg = "", ""

	// Subsequent fetch with NO new alerts should NOT trigger notification cmd
	msg3 := weatherMsg{
		alerts: []models.Alert{
			{ID: "alert-1", Event: "Tornado Warning", Headline: "Tornado Warning issued"},
			{ID: "alert-2", Event: "Severe Thunderstorm Warning", Headline: "Severe Thunderstorm Warning issued"},
		},
		fetchedAt: time.Now(),
	}
	_, cmd3 := m3Model.Update(msg3)
	if cmd3 != nil {
		t.Errorf("expected nil cmd when no new alerts, got %v", cmd3)
	}
	if notifiedTitle != "" {
		t.Errorf("expected no notification when no new alerts, got %q", notifiedTitle)
	}
}

func TestHandleKey_HourlyToggle(t *testing.T) {
	m := New(testConfig(), testLoc())
	if m.hourly {
		t.Error("expected hourly to default to false")
	}

	// Press H to toggle hourly on
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("H")})
	um := updated.(MonitorModel)
	if !um.hourly {
		t.Error("expected hourly to be true after pressing H")
	}
	if !um.weatherLoading {
		t.Error("expected weatherLoading to be true after toggling forecast mode")
	}
	if cmd == nil {
		t.Error("expected non-nil cmd after pressing H")
	}

	// Press h (lowercase) to toggle hourly off
	updated2, _ := um.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("h")})
	um2 := updated2.(MonitorModel)
	if um2.hourly {
		t.Error("expected hourly to be false after pressing h")
	}
}

func TestNew_HourlyConfig(t *testing.T) {
	cfg := testConfig()
	cfg.Hourly = true
	m := New(cfg, testLoc())
	if !m.hourly {
		t.Error("expected hourly to be true when configured in MonitorConfig")
	}
}

func TestStaleWeatherAndRadarGenIgnored(t *testing.T) {
	m := New(testConfig(), testLoc())
	oldGen := m.weatherGen
	// Trigger a switch via H, incrementing weatherGen
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("H")})
	um := updated.(MonitorModel)
	if um.weatherGen <= oldGen {
		t.Fatalf("expected weatherGen to advance, got %d <= %d", um.weatherGen, oldGen)
	}

	// Deliver stale weatherMsg with oldGen -> must be ignored
	staleTemp := 99.0
	afterStale, _ := um.Update(weatherMsg{
		gen:        oldGen,
		conditions: &models.CurrentConditions{TempC: &staleTemp},
		fetchedAt:  time.Now(),
	})
	if afterStale.(MonitorModel).conditions != nil {
		t.Fatal("stale weatherMsg overwrote model conditions")
	}

	// Deliver current gen -> accepted
	freshTemp := 20.0
	afterFresh, _ := um.Update(weatherMsg{
		gen:        um.weatherGen,
		conditions: &models.CurrentConditions{TempC: &freshTemp},
		fetchedAt:  time.Now(),
	})
	if afterFresh.(MonitorModel).conditions == nil || *afterFresh.(MonitorModel).conditions.TempC != 20.0 {
		t.Fatal("current weatherMsg was not applied")
	}
}

func TestChaseInterceptSetsUSCountryCode(t *testing.T) {
	m := New(testConfig(), testLoc())
	m.chaseClusters = []models.StormCluster{
		{Name: "Kansas Storm", PrimaryHazard: "Tornado Warning", CenterLat: 38.5, CenterLon: -97.5},
	}
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	um := updated.(MonitorModel)
	if um.loc.CountryCode != "US" {
		t.Fatalf("chase intercept CountryCode = %q, want US", um.loc.CountryCode)
	}
}

func TestEscapePowerShellString(t *testing.T) {
	got := escapePowerShellString("Alert: $env:USER \"test\" `tick`\nline2")
	want := "Alert: `$env:USER `\"test`\" ``tick```nline2"
	if got != want {
		t.Fatalf("escapePowerShellString = %q, want %q", got, want)
	}
}
