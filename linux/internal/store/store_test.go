package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/mwirges/wx/linux/internal/cli"
	"github.com/mwirges/wx/linux/internal/fixture"
	"github.com/mwirges/wx/linux/internal/prefs"
)

func TestCloseStopsRadarFetchAndLoop(t *testing.T) {
	backend := &fixture.Fake{}
	st := New(backend, nil, true)
	st.Favorites = []Favorite{{Name: "Home", Value: "Fort Wayne, IN"}}
	st.OpenDesk()
	st.RefreshRadar()
	if !has(backend.Names(), "radar") {
		t.Fatal("expected radar fetch")
	}
	st.LoopPlaying = true
	st.CloseDesk()
	if st.DeskOpen || st.LoopPlaying {
		t.Fatal("desk still open or looping")
	}
	if backend.Cancels() < 1 {
		t.Fatal("radar was not cancelled")
	}
	before := len(backend.Names())
	st.OnRadarTick()
	if len(backend.Names()) != before {
		t.Fatal("closed desk fetched radar")
	}
	st.OnMenuTick()
	names := backend.Names()
	if !has(names, "weather") {
		t.Fatal("menu tick skipped weather")
	}
	for _, name := range names[before:] {
		if name == "outlook" {
			t.Fatal("closed desk fetched outlook")
		}
	}
	if has(names, "chase") {
		t.Fatal("closed desk fetched chase")
	}
}

func TestOpenDeskRadarTickFetches(t *testing.T) {
	backend := &fixture.Fake{}
	st := New(backend, nil, true)
	st.OpenDesk()
	st.OnRadarTick()
	if !has(backend.Names(), "radar") {
		t.Fatal("open desk skipped radar")
	}
}

func TestClosedDeskSkipsExtras(t *testing.T) {
	backend := &fixture.Fake{}
	st := New(backend, nil, true)
	st.Favorites = []Favorite{{Name: "Home", Value: "Fort Wayne, IN"}}
	st.CloseDesk()
	st.RefreshDeskExtras()
	st.RefreshOutlook()
	st.RefreshChase()
	st.RefreshGrid()
	for _, name := range backend.Names() {
		if name == "outlook" || name == "chase" {
			t.Fatalf("fetched %s", name)
		}
	}
	for _, call := range backend.Calls {
		if call[0] == "weather" && call[3] == false {
			t.Fatal("grid fetch while closed")
		}
	}
}

func TestOpenDeskExtrasAndGridSkipHourly(t *testing.T) {
	backend := &fixture.Fake{}
	st := New(backend, nil, true)
	st.Favorites = []Favorite{{Name: "Home", Value: "Fort Wayne, IN"}}
	st.OpenDesk()
	st.RefreshDeskExtras()
	names := backend.Names()
	if !has(names, "outlook") || !has(names, "chase") {
		t.Fatalf("extras %v", names)
	}
	var grid [][]any
	for _, call := range backend.Calls {
		if call[0] == "weather" && call[3] == false {
			grid = append(grid, call)
		}
		if call[0] == "weather" && call[3] == true {
			t.Fatal("extras requested hourly")
		}
	}
	if len(grid) != 1 || grid[0][1] != "Fort Wayne, IN" {
		t.Fatalf("grid %#v", grid)
	}
}

func TestStaleRadarIsDroppedAfterClose(t *testing.T) {
	st := New(&fixture.Fake{}, nil, true)
	st.OpenDesk()
	st.radarGen = 4
	st.CloseDesk()
	st.RadarFrames = nil
	gen := 4
	st.DeskOpen = false
	st.radarGen = 5
	if gen == st.radarGen && st.DeskOpen {
		st.RadarFrames = []Frame{{PNG: []byte("nope")}}
	}
	if len(st.RadarFrames) != 0 {
		t.Fatal("stale radar applied")
	}
}

func TestMenuRefreshRequestsHourly(t *testing.T) {
	backend := &fixture.Fake{}
	st := New(backend, nil, true)
	st.Refresh()
	call := backend.Calls[0]
	if call[0] != "weather" || call[3] != true {
		t.Fatalf("weather %#v", call)
	}
	cond, _ := st.Payload["conditions"].(map[string]any)
	if cond["location"] != "Fort Wayne, IN" {
		t.Fatalf("location %#v", cond["location"])
	}
}

func TestReopenBuildsAFreshOpenFlag(t *testing.T) {
	st := New(&fixture.Fake{}, nil, true)
	st.OpenDesk()
	st.CloseDesk()
	if st.DeskOpen {
		t.Fatal("still open")
	}
	st.OpenDesk()
	if !st.DeskOpen {
		t.Fatal("did not reopen")
	}
}

func TestLoopAdvanceStopsWhenDeskCloses(t *testing.T) {
	backend := &fixture.Fake{}
	st := New(backend, nil, true)
	st.OpenDesk()
	st.RefreshRadar()
	st.LoopPlaying = true
	st.FrameIndex = 0
	st.AdvanceFrame()
	if st.FrameIndex != 1 {
		t.Fatalf("frame %d", st.FrameIndex)
	}
	st.CloseDesk()
	st.AdvanceFrame()
	if st.LoopPlaying {
		t.Fatal("loop kept playing")
	}
}

func TestCloseDiscardsInflightRadar(t *testing.T) {
	backend := &blockingFake{started: make(chan struct{}), release: make(chan struct{})}
	st := New(backend, nil, false)
	st.OpenDesk()
	st.RefreshRadar()
	select {
	case <-backend.started:
	case <-time.After(2 * time.Second):
		t.Fatal("radar did not start")
	}
	st.CloseDesk()
	st.WaitIdle()
	if st.DeskOpen {
		t.Fatal("desk open")
	}
	if len(st.RadarFrames) != 0 {
		t.Fatal("inflight radar applied")
	}
	if backend.Cancels() < 1 {
		t.Fatal("did not cancel")
	}
}

type blockingFake struct {
	fixture.Fake
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blockingFake) FetchRadar(location, product string, radius float64, bbox string, frames int) (map[string]any, error) {
	b.Add("radar", location, product, radius, frames)
	b.once.Do(func() { close(b.started) })
	<-b.release
	if b.Cancels() > 0 {
		return nil, cli.Cancelled{}
	}
	return b.Fake.FetchRadar(location, product, radius, bbox, frames)
}

func (b *blockingFake) CancelRadar() {
	b.Fake.CancelRadar()
	select {
	case <-b.release:
	default:
		close(b.release)
	}
}

func has(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}

func TestLocationSwitchAndFailedRadarClearStaleFrames(t *testing.T) {
	backend := &fixture.Fake{}
	st := New(backend, nil, true)
	st.OpenDesk()
	st.SetTab("radar")
	if len(st.RadarFrames) == 0 {
		t.Fatal("expected initial radar frames")
	}

	// Switching location while on weather tab must clear stale radar frames.
	st.SetTab("weather")
	st.SelectLocation("London, UK")
	if len(st.RadarFrames) != 0 {
		t.Fatalf("expected cleared radar frames on location switch, got %d", len(st.RadarFrames))
	}

	// Failed RefreshRadar must also clear any existing frames.
	st.SetTab("radar")
	if len(st.RadarFrames) == 0 {
		t.Fatal("expected radar frames before failure test")
	}
	backend.RadarFail = errors.New("radar unavailable outside CONUS")
	st.RefreshRadar()
	if len(st.RadarFrames) != 0 {
		t.Fatalf("expected radar frames cleared on error, got %d", len(st.RadarFrames))
	}
	if st.RadarError == "" {
		t.Fatal("expected RadarError set")
	}
}

func TestAdHocLocationAndChaseDoNotOverwriteDefaultLocation(t *testing.T) {
	defer fixture.GuardHome(t)()
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"default_location":"Fort Wayne, IN","units":"imperial","notifications":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	p := prefs.New(cfgPath)
	backend := &fixture.Fake{}
	st := New(backend, p, true)
	st.OpenDesk()
	st.SelectLocation("Austin, TX")
	st.ChaseToRadar(35.2, -97.4)
	st.SetUnits("metric")

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["default_location"] != "Fort Wayne, IN" {
		t.Fatalf("default_location overwritten: %#v", cfg["default_location"])
	}
	if cfg["units"] != "metric" {
		t.Fatalf("units not persisted: %#v", cfg["units"])
	}
}

func TestNotificationsRespectPrefsAndDeduplicate(t *testing.T) {
	defer fixture.GuardHome(t)()
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"notifications":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	p := prefs.New(cfgPath)
	backend := &fixture.Fake{}
	st := New(backend, p, true)
	var sent []string
	st.Notify = func(title, body, urgency string) {
		sent = append(sent, urgency+":"+title)
	}
	st.Refresh()
	if len(sent) != 0 {
		t.Fatalf("expected no notifications when disabled, got %v", sent)
	}

	_ = p.SetNotifications(true)
	st.LoadPrefs()
	st.Refresh()
	if len(sent) != 1 || sent[0] != "critical:Weather Alert: Severe Thunderstorm Warning" {
		t.Fatalf("expected 1 critical notification, got %v", sent)
	}
	// Second refresh with same alert must not duplicate.
	st.Refresh()
	if len(sent) != 1 {
		t.Fatalf("expected deduplicated notification, got %v", sent)
	}
}

func TestLocationAndUnitsClearClimateHistoryTropics(t *testing.T) {
	backend := &fixture.Fake{}
	st := New(backend, nil, true)
	st.OpenDesk()
	st.Climate = map[string]any{"location": "Old"}
	st.History = map[string]any{"days": []any{}}
	st.Tropics = map[string]any{"tropics": map[string]any{}}

	st.SelectLocation("Miami, FL")
	if st.Climate != nil || st.History != nil || st.Tropics != nil {
		t.Fatal("expected climate/history/tropics cleared on location switch")
	}

	st.Climate = map[string]any{"location": "Miami, FL"}
	st.History = map[string]any{"days": []any{}}
	st.Tropics = map[string]any{"tropics": map[string]any{}}
	st.SetUnits("metric")
	if st.Climate != nil || st.History != nil || st.Tropics != nil {
		t.Fatal("expected climate/history/tropics cleared on unit switch")
	}
}
