// Package store fetches through the wx CLI and keeps the desk model.
// Views stay dumb. Closing the desk stops radar, the loop, and desk-only fetches.
package store

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mwirges/wx/linux/internal/cli"
	"github.com/mwirges/wx/linux/internal/present"
)

// RadarTabs are the surfaces that show the radar picture.
var RadarTabs = map[string]bool{"dual": true, "radar": true}

var radarMatteField = color.NRGBA{R: 0x06, G: 0x0A, B: 0x14, A: 0xFF}

// Backend is the wx CLI. The store does not fetch weather itself.
type Backend interface {
	FetchWeather(location, units string, hourly bool) (map[string]any, error)
	FetchRadar(location, product string, radius float64, bbox string, frames int) (map[string]any, error)
	CancelRadar()
	ExportPNG(path, location, product string, radius float64) (string, error)
	ExportGIF(path, location, product string, radius float64, frames int) (string, error)
	FetchOutlook(location string) (map[string]any, error)
	FetchChase() (map[string]any, error)
	FetchClimate(location, units string) (map[string]any, error)
	FetchHistory(location, units string, days int) (map[string]any, error)
	FetchTropics(location, units, storm string) (map[string]any, error)
	FetchBriefing(location string) (map[string]any, error)
	FetchSounding(location, units, station string) (map[string]any, error)
	FetchWindow(location, units, activity string) (map[string]any, error)
}

// Preferences is the desk config file.
type Preferences interface {
	Load() map[string]any
	SetMenuBarFormat(string) error
	SetLocationAndUnits(location, units string) error
	AddRecent(string) error
	AddFavorite(name, value string) error
	RemoveFavorite(string) error
}

// Frame is one PNG the CLI already composited, plus an optional pre-decoded image.
type Frame struct {
	ValidTime string
	PNG       []byte
	Image     *image.NRGBA
	Label     string
	Live      bool
}

// GridCard is one pinned location.
type GridCard struct {
	LocationKey string
	DisplayName string
	Payload     map[string]any
	Loading     bool
	Error       string
}

// Favorite is a pinned name and place.
type Favorite struct {
	Name  string
	Value string
}

// TrayState is a mutex-protected immutable snapshot for the status tray.
type TrayState struct {
	Payload       map[string]any
	Units         string
	MenuBarFormat string
	Error         string
	Location      string
	Favorites     []Favorite
	GridCards     []GridCard
}

// Store is the desk model.
type Store struct {
	backend Backend
	prefs   Preferences
	Sync    bool
	Deliver func(func())
	Notify  func(title, body, urgency string)

	Payload         map[string]any
	NowcastPayload  map[string]any
	Outlook         map[string]any
	Chase           map[string]any
	Climate         map[string]any
	History         map[string]any
	Tropics         map[string]any
	Briefing        map[string]any
	Sounding        map[string]any
	WindowPayload   map[string]any
	Radar           map[string]any
	RadarFrames     []Frame
	FrameIndex      int
	LoopPlaying     bool
	RadarLoading    bool
	RadarError      string
	Loading         bool
	Error           string
	OutlookError    string
	ChaseError      string
	ClimateError    string
	HistoryError    string
	TropicsError    string
	BriefingError   string
	BriefingLoading bool
	SoundingError   string
	SoundingLoading bool
	WindowError     string
	WindowLoading   bool
	WindowActivity  string
	Location        string
	Units           string
	MenuBarFormat   string
	Notifications   bool
	Favorites       []Favorite
	Recents         []string
	GridCards       []GridCard
	Tab             string
	DeskOpen        bool
	RadarProduct    string
	RadarRadius     float64
	HistoryDays     int
	LastRefreshed   time.Time
	RefreshInterval float64
	RadarInterval   float64

	wxGen          int
	radarGen       int
	notifiedAlerts map[string]bool
	listeners      []listener
	nextID         int
	wg             sync.WaitGroup
	mu             sync.Mutex
}

type listener struct {
	id int
	fn func(string)
}

// New builds a store. prefs may be nil. sync runs fetches on the caller.
func New(backend Backend, prefs Preferences, sync bool) *Store {
	s := &Store{
		backend:         backend,
		prefs:           prefs,
		Sync:            sync,
		Units:           "imperial",
		MenuBarFormat:   "standard",
		WindowActivity:  "general",
		Tab:             "dual",
		RadarProduct:    "composite-reflectivity",
		RadarRadius:     200,
		HistoryDays:     14,
		RefreshInterval: envSeconds("WX_REFRESH_SECONDS", 5*60),
		RadarInterval:   envSeconds("WX_RADAR_REFRESH_SECONDS", 2*60),
	}
	if prefs != nil {
		s.LoadPrefs()
	}
	return s
}

// Subscribe registers fn and returns an id for Unsubscribe.
func (s *Store) Subscribe(fn func(string)) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	id := s.nextID
	s.listeners = append(s.listeners, listener{id: id, fn: fn})
	return id
}

// Unsubscribe removes a listener.
func (s *Store) Unsubscribe(id int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.listeners[:0]
	for _, ln := range s.listeners {
		if ln.id != id {
			kept = append(kept, ln)
		}
	}
	s.listeners = kept
}

func (s *Store) emit(topic string) {
	s.mu.Lock()
	ls := append([]listener(nil), s.listeners...)
	s.mu.Unlock()
	for _, ln := range ls {
		ln.fn(topic)
	}
}

// TrayStateSnapshot returns a consistent copy of tray-visible fields under s.mu.
func (s *Store) TrayStateSnapshot() TrayState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return TrayState{
		Payload:       s.Payload,
		Units:         s.Units,
		MenuBarFormat: s.MenuBarFormat,
		Error:         s.Error,
		Location:      s.Location,
		Favorites:     append([]Favorite(nil), s.Favorites...),
		GridCards:     append([]GridCard(nil), s.GridCards...),
	}
}

// IsDeskOpen reports whether the desk window is open.
func (s *Store) IsDeskOpen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.DeskOpen
}

// ShouldLoop reports whether radar frame playback should run.
func (s *Store) ShouldLoop() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.LoopPlaying && s.DeskOpen && len(s.RadarFrames) > 1
}

// CurrentTab returns the active tab id.
func (s *Store) CurrentTab() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Tab
}

// NeedsRadarFetch reports whether radar has no frames and is not already loading.
func (s *Store) NeedsRadarFetch() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.DeskOpen && RadarTabs[s.Tab] && len(s.RadarFrames) == 0 && !s.RadarLoading
}

// LoadPrefs copies desk fields out of the config file.
func (s *Store) LoadPrefs() {
	if s.prefs == nil {
		return
	}
	cfg := s.prefs.Load()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Location = present.AsString(cfg["default_location"])
	units := strings.TrimSpace(present.AsString(cfg["units"]))
	if units == "metric" {
		s.Units = "metric"
	} else {
		s.Units = "imperial"
	}
	format := strings.ToLower(strings.TrimSpace(present.AsString(cfg["menu_bar_format"])))
	if format != "compact" && format != "standard" && format != "tactical" {
		format = "standard"
	}
	s.MenuBarFormat = format
	if notif, ok := cfg["notifications"].(bool); ok {
		s.Notifications = notif
	} else {
		s.Notifications = false
	}
	s.Favorites = favoritesFrom(cfg["favorites"])
	s.Recents = recentsFrom(cfg["recent_locations"])
}

// SetMenuBarFormat stores compact, standard, or tactical.
func (s *Store) SetMenuBarFormat(format string) {
	if format != "compact" && format != "standard" && format != "tactical" {
		return
	}
	s.mu.Lock()
	if format == s.MenuBarFormat {
		s.mu.Unlock()
		return
	}
	s.MenuBarFormat = format
	s.mu.Unlock()
	if s.prefs != nil {
		_ = s.prefs.SetMenuBarFormat(format)
	}
	s.emit("format")
}

// SetUnits saves the unit system and refetches. It never overwrites default_location.
func (s *Store) SetUnits(units string) {
	normalized := "imperial"
	if units == "metric" {
		normalized = "metric"
	}
	s.mu.Lock()
	s.Units = normalized
	s.wxGen++
	s.NowcastPayload = nil
	s.Climate = nil
	s.ClimateError = ""
	s.History = nil
	s.HistoryError = ""
	s.Tropics = nil
	s.TropicsError = ""
	s.Sounding = nil
	s.SoundingError = ""
	s.WindowPayload = nil
	s.WindowError = ""
	deskOpen := s.DeskOpen
	tab := s.Tab
	hasFavs := len(s.Favorites) > 0
	s.mu.Unlock()

	if s.prefs != nil {
		// Pass empty location so default_location is preserved.
		_ = s.prefs.SetLocationAndUnits("", normalized)
	}
	s.emit("units")
	s.Refresh()
	if deskOpen {
		if tab == "climate" {
			s.RefreshClimate()
			s.RefreshHistory()
		}
		if tab == "tropics" {
			s.RefreshTropics("")
		}
		if tab == "grid" || hasFavs {
			s.RefreshGrid()
		}
	}
}

// SelectLocation switches the place, refetches, and continues desk work while the window is open.
// Ad-hoc searches do not overwrite default_location in config.json.
func (s *Store) SelectLocation(location string) {
	s.selectLocation(location, true)
}

func (s *Store) selectLocation(location string, addRecent bool) {
	clean := strings.TrimSpace(location)
	if clean == "" {
		return
	}
	s.mu.Lock()
	s.Location = clean
	s.wxGen++
	s.radarGen++
	s.Radar = nil
	s.RadarFrames = nil
	s.FrameIndex = 0
	s.LoopPlaying = false
	s.RadarLoading = false
	s.RadarError = ""
	s.NowcastPayload = nil
	s.Outlook = nil
	s.OutlookError = ""
	s.Climate = nil
	s.ClimateError = ""
	s.History = nil
	s.HistoryError = ""
	s.Tropics = nil
	s.TropicsError = ""
	s.Briefing = nil
	s.BriefingError = ""
	s.Sounding = nil
	s.SoundingError = ""
	s.WindowPayload = nil
	s.WindowError = ""
	s.notifiedAlerts = nil
	deskOpen := s.DeskOpen
	tab := s.Tab
	s.mu.Unlock()

	if s.backend != nil {
		s.backend.CancelRadar()
	}
	if addRecent && s.prefs != nil {
		_ = s.prefs.AddRecent(clean)
		if cfg := s.prefs.Load(); cfg != nil {
			if recents := recentsFrom(cfg["recent_locations"]); recents != nil {
				s.mu.Lock()
				s.Recents = recents
				s.mu.Unlock()
			}
		}
	}
	s.emit("location")
	s.emit("radar")
	s.emit("loop")
	s.Refresh()
	if deskOpen {
		s.RefreshDeskExtras()
		if RadarTabs[tab] {
			s.RefreshRadar()
		}
		if tab == "outlooks" {
			s.RefreshBriefing()
		}
		if tab == "climate" {
			s.RefreshClimate()
			s.RefreshHistory()
		}
		if tab == "tropics" {
			s.RefreshTropics("")
		}
	}
}

// AddFavorite pins a place.
func (s *Store) AddFavorite(name, value string) {
	if s.prefs != nil {
		_ = s.prefs.AddFavorite(name, value)
		s.LoadPrefs()
	} else {
		s.mu.Lock()
		s.Favorites = append(s.Favorites, Favorite{Name: strings.TrimSpace(name), Value: strings.TrimSpace(value)})
		s.mu.Unlock()
	}
	s.emit("favorites")
}

// RemoveFavorite drops a pin by name or value.
func (s *Store) RemoveFavorite(nameOrValue string) {
	if s.prefs != nil {
		_ = s.prefs.RemoveFavorite(nameOrValue)
		s.LoadPrefs()
	} else {
		key := strings.ToLower(strings.TrimSpace(nameOrValue))
		s.mu.Lock()
		kept := make([]Favorite, 0, len(s.Favorites))
		for _, fav := range s.Favorites {
			if strings.ToLower(fav.Name) == key || strings.ToLower(fav.Value) == key {
				continue
			}
			kept = append(kept, fav)
		}
		s.Favorites = kept
		s.mu.Unlock()
	}
	s.emit("favorites")
}

// OpenDesk marks the window open.
func (s *Store) OpenDesk() {
	s.mu.Lock()
	s.DeskOpen = true
	s.mu.Unlock()
	s.emit("desk-opened")
}

// CloseDesk matches the Mac window close. The menu-bar refresh keeps running.
// Radar fetch, the loop, and desk-only outlook, chase, and grid work stop.
func (s *Store) CloseDesk() {
	s.mu.Lock()
	s.DeskOpen = false
	s.LoopPlaying = false
	s.RadarLoading = false
	s.radarGen++
	s.mu.Unlock()
	if s.backend != nil {
		s.backend.CancelRadar()
	}
	s.emit("desk-closed")
}

// SetTab switches pages and fetches that page's JSON while the desk is open.
func (s *Store) SetTab(tab string) {
	s.mu.Lock()
	s.Tab = tab
	deskOpen := s.DeskOpen
	needRadar := RadarTabs[tab] && len(s.RadarFrames) == 0 && !s.RadarLoading
	needOutlook := tab == "outlooks" && s.Outlook == nil
	needBriefing := tab == "outlooks" && s.Briefing == nil && !s.BriefingLoading
	needChase := tab == "chase" && s.Chase == nil
	needClimate := tab == "climate" && s.Climate == nil
	needHistory := tab == "climate" && s.History == nil
	needTropics := tab == "tropics" && s.Tropics == nil
	needGrid := tab == "grid" && len(s.GridCards) == 0
	s.mu.Unlock()

	s.emit("tab")
	if !deskOpen {
		return
	}
	if needRadar {
		s.RefreshRadar()
	}
	if needOutlook {
		s.RefreshOutlook()
	}
	if needBriefing {
		s.RefreshBriefing()
	}
	if needChase {
		s.RefreshChase()
	}
	if needClimate {
		s.RefreshClimate()
	}
	if needHistory {
		s.RefreshHistory()
	}
	if needTropics {
		s.RefreshTropics("")
	}
	if needGrid {
		s.RefreshGrid()
	}
}

// OnMenuTick is the tray timer. It keeps running while the desk is closed.
func (s *Store) OnMenuTick() {
	s.Refresh()
	s.RefreshDeskExtras()
}

// OnRadarTick fetches only while the desk window is open.
func (s *Store) OnRadarTick() {
	if s.IsDeskOpen() {
		s.RefreshRadar()
	}
}

// RefreshDeskExtras loads outlook, chase, and the favorites grid.
func (s *Store) RefreshDeskExtras() {
	s.mu.Lock()
	deskOpen := s.DeskOpen
	hasFavs := len(s.Favorites) > 0
	s.mu.Unlock()
	if !deskOpen {
		return
	}
	s.RefreshOutlook()
	s.RefreshChase()
	if hasFavs {
		s.RefreshGrid()
	}
}

// RefreshActiveSurface refreshes core weather and the currently visible desk tab.
func (s *Store) RefreshActiveSurface() {
	s.Refresh()
	s.mu.Lock()
	deskOpen := s.DeskOpen
	tab := s.Tab
	s.mu.Unlock()
	if !deskOpen {
		return
	}
	switch tab {
	case "dual":
		s.RefreshRadar()
	case "weather":
		// Weather + nowcast/astro/aqi/window are refreshed by s.Refresh().
	case "radar":
		s.RefreshRadar()
	case "outlooks":
		s.RefreshOutlook()
		s.RefreshBriefing()
	case "chase":
		s.RefreshChase()
	case "climate":
		s.RefreshClimate()
		s.RefreshHistory()
	case "tropics":
		s.RefreshTropics("")
	case "grid":
		s.RefreshGrid()
	}
}

// Refresh loads the observation, forecast, alerts, and hourly strip.
func (s *Store) Refresh() {
	s.mu.Lock()
	s.Loading = true
	gen := s.wxGen
	loc := strings.TrimSpace(s.Location)
	units := s.Units
	s.mu.Unlock()
	s.emit("loading")

	s.spawn(func() {
		payload, err := s.backend.FetchWeather(loc, units, true)
		s.deliver(func() {
			s.mu.Lock()
			if gen != s.wxGen {
				s.mu.Unlock()
				return
			}
			s.Loading = false
			var toNotify []pendingNotification
			if err != nil {
				s.Error = err.Error()
			} else {
				s.Error = ""
				s.Payload = payload
				s.LastRefreshed = time.Now()
				toNotify = s.collectNotificationsLocked(payload)
			}
			notifyFn := s.Notify
			s.mu.Unlock()

			s.emit("weather")
			if notifyFn != nil && len(toNotify) > 0 {
				for _, n := range toNotify {
					item := n
					s.spawn(func() {
						notifyFn(item.title, item.body, item.urgency)
					})
				}
			}
		})
	})
}

type pendingNotification struct {
	title   string
	body    string
	urgency string
}

func (s *Store) collectNotificationsLocked(payload map[string]any) []pendingNotification {
	if !s.Notifications || s.Notify == nil {
		return nil
	}
	alerts := present.AlertMaps(payload)
	if s.notifiedAlerts == nil {
		s.notifiedAlerts = map[string]bool{}
	}
	seen := make(map[string]bool, len(alerts))
	var out []pendingNotification
	place := present.AsString(present.Conditions(payload)["location"])
	for _, alert := range alerts {
		event := present.AsString(alert["event"])
		headline := present.AsString(alert["headline"])
		expires := present.AsString(alert["expires"])
		key := event + "|" + headline + "|" + expires
		seen[key] = true
		if s.notifiedAlerts[key] {
			continue
		}
		urgency := "normal"
		if present.IsWarning(alert) {
			urgency = "critical"
		}
		title := "Weather Alert"
		if event != "" {
			title = "Weather Alert: " + event
		}
		body := headline
		if body == "" {
			body = present.AsString(alert["description"])
		}
		if place != "" && body != "" {
			body = place + " — " + body
		} else if body == "" {
			body = place
		}
		out = append(out, pendingNotification{title: title, body: body, urgency: urgency})
	}
	s.notifiedAlerts = seen
	return out
}

// RefreshRadar loads PNG frames from wx radar --json.
func (s *Store) RefreshRadar() {
	s.mu.Lock()
	if !s.DeskOpen {
		s.mu.Unlock()
		return
	}
	s.RadarLoading = true
	s.RadarError = ""
	s.radarGen++
	gen := s.radarGen
	loc := strings.TrimSpace(s.Location)
	product := s.RadarProduct
	radius := s.RadarRadius
	s.mu.Unlock()
	s.emit("radar-loading")

	s.spawn(func() {
		payload, err := s.backend.FetchRadar(loc, product, radius, "", 8)
		if cli.IsCancel(err) {
			payload, err = nil, nil
		}
		var frames []Frame
		if err == nil && payload != nil {
			frames = DecodeFrames(payload)
		}
		s.deliver(func() {
			s.mu.Lock()
			stale := gen != s.radarGen || !s.DeskOpen
			if stale {
				s.RadarLoading = false
				s.mu.Unlock()
				return
			}
			s.RadarLoading = false
			if err != nil {
				s.Radar = nil
				s.RadarFrames = nil
				s.FrameIndex = 0
				s.LoopPlaying = false
				s.RadarError = err.Error()
				s.mu.Unlock()
				s.emit("radar")
				s.emit("loop")
				return
			}
			if payload == nil {
				s.mu.Unlock()
				return
			}
			s.Radar = payload
			s.RadarFrames = frames
			if len(s.RadarFrames) > 0 {
				s.FrameIndex = len(s.RadarFrames) - 1
				s.RadarError = ""
			} else {
				s.FrameIndex = 0
				s.LoopPlaying = false
				s.RadarError = "Failed to decode radar frame telemetry"
			}
			s.mu.Unlock()
			s.emit("radar")
			s.emit("loop")
		})
	})
}

// RefreshOutlook loads CPC JSON.
func (s *Store) RefreshOutlook() {
	s.fetchExtra("outlook", func(b Backend, loc, units string) (map[string]any, error) {
		return b.FetchOutlook(loc)
	})
}

// RefreshChase loads storm-chase clusters.
func (s *Store) RefreshChase() {
	s.fetchExtra("chase", func(b Backend, loc, units string) (map[string]any, error) {
		return b.FetchChase()
	})
}

// RefreshClimate loads the climate report.
func (s *Store) RefreshClimate() {
	s.fetchExtra("climate", func(b Backend, loc, units string) (map[string]any, error) {
		return b.FetchClimate(loc, units)
	})
}

// RefreshHistory loads the recent daily history.
func (s *Store) RefreshHistory() {
	s.mu.Lock()
	days := s.HistoryDays
	s.mu.Unlock()
	s.fetchExtra("history", func(b Backend, loc, units string) (map[string]any, error) {
		return b.FetchHistory(loc, units, days)
	})
}

// SetHistoryDays updates the history window and refreshes history.
func (s *Store) SetHistoryDays(days int) {
	if days <= 0 {
		days = 14
	}
	s.mu.Lock()
	if s.HistoryDays == days {
		s.mu.Unlock()
		return
	}
	s.HistoryDays = days
	deskOpen := s.DeskOpen
	s.mu.Unlock()
	if deskOpen {
		s.RefreshHistory()
	}
}

// RefreshTropics loads the tropical tracker. storm may be empty.
func (s *Store) RefreshTropics(storm string) {
	s.fetchExtra("tropics", func(b Backend, loc, units string) (map[string]any, error) {
		return b.FetchTropics(loc, units, storm)
	})
}

// RefreshBriefing loads NWS WFO AFD/HWO briefing JSON.
func (s *Store) RefreshBriefing() {
	s.mu.Lock()
	if !s.DeskOpen {
		s.mu.Unlock()
		return
	}
	s.BriefingLoading = true
	s.BriefingError = ""
	gen := s.wxGen
	loc := strings.TrimSpace(s.Location)
	s.mu.Unlock()
	s.emit("briefing")

	s.spawn(func() {
		payload, err := s.backend.FetchBriefing(loc)
		s.deliver(func() {
			s.mu.Lock()
			if gen != s.wxGen || !s.DeskOpen {
				s.BriefingLoading = false
				s.mu.Unlock()
				return
			}
			s.BriefingLoading = false
			if err != nil {
				s.BriefingError = err.Error()
			} else {
				s.BriefingError = ""
				s.Briefing = payload
			}
			s.mu.Unlock()
			s.emit("briefing")
		})
	})
}

// RefreshSounding loads upper-air sounding JSON for station or location.
func (s *Store) RefreshSounding(station string) {
	s.mu.Lock()
	if !s.DeskOpen {
		s.mu.Unlock()
		return
	}
	s.SoundingLoading = true
	s.SoundingError = ""
	gen := s.wxGen
	loc := strings.TrimSpace(s.Location)
	units := s.Units
	s.mu.Unlock()
	s.emit("sounding")

	s.spawn(func() {
		payload, err := s.backend.FetchSounding(loc, units, station)
		s.deliver(func() {
			s.mu.Lock()
			if gen != s.wxGen || !s.DeskOpen {
				s.SoundingLoading = false
				s.mu.Unlock()
				return
			}
			s.SoundingLoading = false
			if err != nil {
				s.SoundingError = err.Error()
			} else {
				s.SoundingError = ""
				s.Sounding = payload
			}
			s.mu.Unlock()
			s.emit("sounding")
		})
	})
}

// ClearSounding clears the displayed sounding card.
func (s *Store) ClearSounding() {
	s.mu.Lock()
	s.Sounding = nil
	s.SoundingError = ""
	s.mu.Unlock()
	s.emit("sounding")
}

// RefreshWindow loads ranked outdoor windows for the chosen activity.
func (s *Store) RefreshWindow(activity string) {
	act := strings.TrimSpace(activity)
	if act == "" {
		act = "general"
	}
	s.mu.Lock()
	s.WindowActivity = act
	if !s.DeskOpen {
		s.mu.Unlock()
		return
	}
	s.WindowLoading = true
	s.WindowError = ""
	gen := s.wxGen
	loc := strings.TrimSpace(s.Location)
	units := s.Units
	s.mu.Unlock()
	s.emit("window")

	s.spawn(func() {
		payload, err := s.backend.FetchWindow(loc, units, act)
		s.deliver(func() {
			s.mu.Lock()
			if gen != s.wxGen || !s.DeskOpen {
				s.WindowLoading = false
				s.mu.Unlock()
				return
			}
			s.WindowLoading = false
			if err != nil {
				s.WindowError = err.Error()
			} else {
				s.WindowError = ""
				s.WindowPayload = payload
			}
			s.mu.Unlock()
			s.emit("window")
		})
	})
}

// RefreshGrid loads each favorite without the hourly strip.
func (s *Store) RefreshGrid() {
	s.mu.Lock()
	if !s.DeskOpen {
		s.mu.Unlock()
		return
	}
	favs := append([]Favorite(nil), s.Favorites...)
	if len(favs) == 0 {
		s.GridCards = nil
		s.mu.Unlock()
		s.emit("grid")
		return
	}
	gen := s.wxGen
	units := s.Units
	cards := make([]GridCard, 0, len(favs))
	for _, fav := range favs {
		key := fav.Value
		if key == "" {
			key = fav.Name
		}
		name := fav.Name
		if name == "" {
			name = key
		}
		cards = append(cards, GridCard{LocationKey: key, DisplayName: name, Loading: true})
	}
	s.GridCards = cards
	s.mu.Unlock()
	s.emit("grid")

	s.spawn(func() {
		updated := make([]GridCard, len(cards))
		copy(updated, cards)
		for i, card := range cards {
			payload, err := s.backend.FetchWeather(card.LocationKey, units, false)
			updated[i].Loading = false
			if err != nil {
				updated[i].Error = err.Error()
			} else {
				updated[i].Payload = payload
			}
		}
		s.deliver(func() {
			s.mu.Lock()
			if !s.DeskOpen || gen != s.wxGen {
				s.mu.Unlock()
				return
			}
			s.GridCards = updated
			s.mu.Unlock()
			s.emit("grid")
		})
	})
}

// ToggleLoop starts or stops the frame cycle. A closed desk stays stopped.
func (s *Store) ToggleLoop() {
	s.mu.Lock()
	if !s.DeskOpen {
		s.LoopPlaying = false
		s.mu.Unlock()
		s.emit("loop")
		return
	}
	s.LoopPlaying = !s.LoopPlaying
	s.mu.Unlock()
	s.emit("loop")
}

// StopLoop halts the animation.
func (s *Store) StopLoop() {
	s.mu.Lock()
	s.LoopPlaying = false
	s.mu.Unlock()
	s.emit("loop")
}

// StepFrame moves one frame and stops the loop.
func (s *Store) StepFrame(delta int) {
	s.mu.Lock()
	s.LoopPlaying = false
	if len(s.RadarFrames) == 0 {
		s.mu.Unlock()
		s.emit("loop")
		return
	}
	n := len(s.RadarFrames)
	s.FrameIndex = (s.FrameIndex + delta) % n
	if s.FrameIndex < 0 {
		s.FrameIndex += n
	}
	s.mu.Unlock()
	s.emit("loop")
	s.emit("radar-frame")
}

// JumpToLive stops playback and selects the latest radar frame.
func (s *Store) JumpToLive() {
	s.mu.Lock()
	s.LoopPlaying = false
	if len(s.RadarFrames) == 0 {
		s.mu.Unlock()
		s.emit("loop")
		return
	}
	s.FrameIndex = len(s.RadarFrames) - 1
	s.mu.Unlock()
	s.emit("loop")
	s.emit("radar-frame")
}

// AdvanceFrame steps the loop forward. A closed desk stops it.
func (s *Store) AdvanceFrame() {
	s.mu.Lock()
	if !s.LoopPlaying || !s.DeskOpen || len(s.RadarFrames) < 2 {
		s.LoopPlaying = false
		s.mu.Unlock()
		s.emit("loop")
		return
	}
	s.FrameIndex = (s.FrameIndex + 1) % len(s.RadarFrames)
	s.mu.Unlock()
	s.emit("radar-frame")
}

// CurrentFrame is the PNG on screen.
func (s *Store) CurrentFrame() *Frame {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.RadarFrames) == 0 {
		return nil
	}
	idx := s.FrameIndex
	if idx < 0 {
		idx = 0
	}
	if idx >= len(s.RadarFrames) {
		idx = len(s.RadarFrames) - 1
	}
	frame := s.RadarFrames[idx]
	return &frame
}

// SetRadarProduct updates the active radar product and refreshes if desk is open.
func (s *Store) SetRadarProduct(product string) {
	s.mu.Lock()
	if product == "" || product == s.RadarProduct {
		s.mu.Unlock()
		return
	}
	s.RadarProduct = product
	deskOpen := s.DeskOpen
	s.mu.Unlock()
	if deskOpen {
		s.RefreshRadar()
	}
}

// SetRadarRadius updates the active radar radius and refreshes if desk is open.
func (s *Store) SetRadarRadius(radius float64) {
	s.mu.Lock()
	if radius <= 0 || radius == s.RadarRadius {
		s.mu.Unlock()
		return
	}
	s.RadarRadius = radius
	deskOpen := s.DeskOpen
	s.mu.Unlock()
	if deskOpen {
		s.RefreshRadar()
	}
}

// ExportPNG asks the CLI to write a PNG.
func (s *Store) ExportPNG(path string) (string, error) {
	s.mu.Lock()
	loc := strings.TrimSpace(s.Location)
	product := s.RadarProduct
	radius := s.RadarRadius
	s.mu.Unlock()
	return s.backend.ExportPNG(path, loc, product, radius)
}

// ExportPNGAsync runs wx radar --save off the UI thread and delivers the result.
func (s *Store) ExportPNGAsync(path string, done func(string, error)) {
	s.mu.Lock()
	loc := strings.TrimSpace(s.Location)
	product := s.RadarProduct
	radius := s.RadarRadius
	s.mu.Unlock()
	s.spawn(func() {
		note, err := s.backend.ExportPNG(path, loc, product, radius)
		s.deliver(func() {
			if done != nil {
				done(note, err)
			}
		})
	})
}

// ExportGIF asks the CLI to write a GIF. The desk does not composite frames.
func (s *Store) ExportGIF(path string) (string, error) {
	s.mu.Lock()
	loc := strings.TrimSpace(s.Location)
	product := s.RadarProduct
	radius := s.RadarRadius
	frames := len(s.RadarFrames)
	s.mu.Unlock()
	if frames < 2 {
		frames = 8
	}
	return s.backend.ExportGIF(path, loc, product, radius, frames)
}

// ExportGIFAsync runs wx radar --save-gif off the UI thread and delivers the result.
func (s *Store) ExportGIFAsync(path string, done func(string, error)) {
	s.mu.Lock()
	loc := strings.TrimSpace(s.Location)
	product := s.RadarProduct
	radius := s.RadarRadius
	frames := len(s.RadarFrames)
	s.mu.Unlock()
	if frames < 2 {
		frames = 8
	}
	s.spawn(func() {
		note, err := s.backend.ExportGIF(path, loc, product, radius, frames)
		s.deliver(func() {
			if done != nil {
				done(note, err)
			}
		})
	})
}

// ChaseToRadar centers the radar on a cluster without modifying default_location or recents.
func (s *Store) ChaseToRadar(lat, lon float64) {
	s.mu.Lock()
	s.RadarRadius = 250
	s.Tab = "radar"
	s.mu.Unlock()
	s.emit("tab")
	coord := strconv.FormatFloat(lat, 'f', 4, 64) + "," + strconv.FormatFloat(lon, 'f', 4, 64)
	s.selectLocation(coord, false)
}

// Nowcast returns the nowcast object from the CLI JSON.
func (s *Store) Nowcast() map[string]any {
	s.mu.Lock()
	payload := s.Payload
	separate := s.NowcastPayload
	s.mu.Unlock()
	return present.NowcastOf(payload, separate)
}

// WaitIdle waits for asynchronous fetches started by this store.
func (s *Store) WaitIdle() { s.wg.Wait() }

func (s *Store) fetchExtra(attr string, call func(Backend, string, string) (map[string]any, error)) {
	s.mu.Lock()
	if !s.DeskOpen {
		s.mu.Unlock()
		return
	}
	gen := s.wxGen
	loc := strings.TrimSpace(s.Location)
	units := s.Units
	s.mu.Unlock()

	s.spawn(func() {
		payload, err := call(s.backend, loc, units)
		s.deliver(func() {
			s.mu.Lock()
			if !s.DeskOpen || gen != s.wxGen {
				s.mu.Unlock()
				return
			}
			if err != nil {
				s.setExtraError(attr, err.Error())
			} else {
				s.setExtraError(attr, "")
				s.setExtra(attr, payload)
			}
			s.mu.Unlock()
			s.emit(attr)
		})
	})
}

func (s *Store) setExtra(attr string, payload map[string]any) {
	switch attr {
	case "outlook":
		s.Outlook = payload
	case "chase":
		s.Chase = payload
	case "climate":
		s.Climate = payload
	case "history":
		s.History = payload
	case "tropics":
		s.Tropics = payload
	}
}

func (s *Store) setExtraError(attr, msg string) {
	switch attr {
	case "outlook":
		s.OutlookError = msg
	case "chase":
		s.ChaseError = msg
	case "climate":
		s.ClimateError = msg
	case "history":
		s.HistoryError = msg
	case "tropics":
		s.TropicsError = msg
	}
}

func (s *Store) spawn(fn func()) {
	if s.Sync {
		fn()
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		fn()
	}()
}

func (s *Store) deliver(fn func()) {
	if s.Sync || s.Deliver == nil {
		fn()
		return
	}
	s.Deliver(fn)
}

// DecodeFrames reads PNG bytes from radar JSON and pre-decodes/mattes valid PNGs.
func DecodeFrames(payload map[string]any) []Frame {
	if payload == nil {
		return nil
	}
	if raw, ok := payload["frames"].([]any); ok && len(raw) > 0 {
		frames := make([]Frame, 0, len(raw))
		for idx, item := range raw {
			frame, ok := item.(map[string]any)
			if !ok {
				continue
			}
			blob := decodeB64(present.AsString(frame["image_base64"]))
			if len(blob) == 0 {
				continue
			}
			valid := present.AsString(frame["valid_time"])
			if valid == "" {
				valid = present.AsString(payload["valid_time"])
			}
			live := idx == len(raw)-1
			label := "F" + strconv.Itoa(idx+1)
			if live {
				label = "LIVE"
			}
			frames = append(frames, Frame{
				ValidTime: valid,
				PNG:       blob,
				Image:     decodeAndMattePNG(blob),
				Label:     label,
				Live:      live,
			})
		}
		return frames
	}
	blob := decodeB64(present.AsString(payload["image_base64"]))
	if len(blob) == 0 {
		return nil
	}
	return []Frame{{
		ValidTime: present.AsString(payload["valid_time"]),
		PNG:       blob,
		Image:     decodeAndMattePNG(blob),
		Label:     "LIVE",
		Live:      true,
	}}
}

func decodeAndMattePNG(blob []byte) *image.NRGBA {
	if len(blob) < 8 || !bytes.Equal(blob[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return nil
	}
	src, err := png.Decode(bytes.NewReader(blob))
	if err != nil {
		return nil
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(radarMatteField), image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	return dst
}

func decodeB64(text string) []byte {
	if text == "" {
		return nil
	}
	blob, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return nil
	}
	return blob
}

func favoritesFrom(v any) []Favorite {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]Favorite, 0, len(raw))
	for _, item := range raw {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, Favorite{Name: present.AsString(entry["name"]), Value: present.AsString(entry["value"])})
	}
	return out
}

func recentsFrom(v any) []string {
	switch raw := v.(type) {
	case []string:
		return append([]string{}, raw...)
	case []any:
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			out = append(out, present.AsString(item))
		}
		return out
	default:
		return nil
	}
}

func envSeconds(name string, fallback float64) float64 {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

// FormatRelativeAge formats a past timestamp as "just now", "2m ago", "1h ago", or "2d ago".
func FormatRelativeAge(t time.Time, now time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := now.Sub(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}
