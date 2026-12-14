package ui

import (
	"context"
	"fmt"
	"os/exec"
	"sync"
	"time"

	"fyne.io/fyne/v2"

	"github.com/mwirges/wx/linux/internal/present"
	"github.com/mwirges/wx/linux/internal/store"
	"github.com/mwirges/wx/linux/internal/tray"
)

// Shell is the desk process. The tray keeps refreshing after the window closes.
type Shell struct {
	App   fyne.App
	Store *store.Store
	Tray  *tray.Tray
	Desk  *Desk

	anchor   fyne.Window
	listenID int
	stop     chan struct{}
	stopOnce sync.Once
	loopStop chan struct{}
	mu       sync.Mutex
}

// NewShell builds a desk shell. Fetches run on the Fyne thread when they finish.
func NewShell(app fyne.App, backend store.Backend, prefs store.Preferences) *Shell {
	st := store.New(backend, prefs, false)
	st.Deliver = func(fn func()) { fyne.Do(fn) }
	st.Notify = sendDesktopNotification
	return &Shell{App: app, Store: st}
}

func sendDesktopNotification(title, body, urgency string) {
	if _, err := exec.LookPath("notify-send"); err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	args := []string{"-a", "wx"}
	if urgency != "" {
		args = append(args, "-u", urgency)
	}
	args = append(args, "-i", "wx", title, body)
	_ = exec.CommandContext(ctx, "notify-send", args...).Run()
}

// Start installs the tray, starts refresh timers, and optionally opens the desk.
// A missing StatusNotifier host does not stop the window.
func (s *Shell) Start(openDesk bool) {
	s.anchor = s.App.NewWindow("wx")
	s.Tray = tray.New(s.snapshot, s.onTray)
	s.listenID = s.Store.Subscribe(s.onStore)
	s.Tray.Install()
	s.stop = make(chan struct{})
	go s.tick(interval(s.Store.RefreshInterval), func() { fyne.Do(func() { s.Store.OnMenuTick() }) })
	go s.tick(interval(s.Store.RadarInterval), func() { fyne.Do(func() { s.Store.OnRadarTick() }) })
	s.Store.Refresh()
	if openDesk {
		s.ShowDesk()
		s.Store.RefreshDeskExtras()
	}
}

// ShowDesk presents the current window, or builds a new one.
func (s *Shell) ShowDesk() {
	if s.Desk != nil && s.Desk.Window != nil {
		s.Store.OpenDesk()
		s.Desk.Window.Show()
	} else {
		s.Desk = NewDesk(s.App, s.Store, s.forget)
	}
	if s.Store.NeedsRadarFetch() {
		s.Store.RefreshRadar()
	}
}

// Quit closes the desk, stops timers, and leaves the process.
func (s *Shell) Quit() {
	if s.Desk != nil {
		win := s.Desk.Window
		s.Desk.RequestClose()
		if win != nil {
			win.Close()
		}
	}
	s.Store.CloseDesk()
	s.stopLoop()
	if s.stop != nil {
		s.stopOnce.Do(func() { close(s.stop) })
	}
	if s.Tray != nil {
		s.Tray.Shutdown()
	}
	s.App.Quit()
}

func (s *Shell) forget() {
	s.Desk = nil
	s.stopLoop()
}

func (s *Shell) onStore(topic string) {
	switch topic {
	case "weather", "format", "favorites", "grid", "location", "units":
		if s.Tray != nil {
			s.Tray.Sync()
		}
	}
	if topic == "loop" || topic == "radar" || topic == "desk-closed" {
		s.syncLoop()
	}
}

func (s *Shell) onTray(action, target string) {
	fyne.Do(func() { s.handleTray(action, target) })
}

func (s *Shell) handleTray(action, target string) {
	switch action {
	case "quit":
		s.Quit()
	case "refresh":
		s.Store.RefreshActiveSurface()
	case "format":
		if target != "" {
			s.Store.SetMenuBarFormat(target)
		}
	case "location":
		if target != "" {
			s.Store.SelectLocation(target)
			s.ShowDesk()
		}
	case "grid":
		s.Store.SetTab("grid")
		s.ShowDesk()
	case "open-desk":
		s.ShowDesk()
	}
}

func (s *Shell) snapshot() tray.Snapshot {
	snap := s.Store.TrayStateSnapshot()
	cond := present.Conditions(snap.Payload)
	location := present.AsString(cond["location"])
	if location == "" {
		location = snap.Location
	}
	var favorites []map[string]any
	for _, fav := range snap.Favorites {
		favorites = append(favorites, map[string]any{"name": fav.Name, "value": fav.Value})
	}
	var cards []map[string]string
	if len(snap.GridCards) > 0 {
		for _, card := range snap.GridCards {
			name := card.DisplayName
			if name == "" {
				continue
			}
			target := card.LocationKey
			if target == "" {
				target = name
			}
			label := name
			if card.Payload != nil {
				temp := present.DisplayTemp(card.Payload, snap.Units)
				pip := present.PipGlyph(card.Payload)
				label = fmt.Sprintf("%s%s (%s)", pip, name, temp)
			} else if card.Loading {
				label = name + " (…)"
			}
			cards = append(cards, map[string]string{"label": label, "target": target})
		}
		if len(cards) == 0 {
			cards = nil
		}
	}
	return tray.Snapshot{
		Payload:   snap.Payload,
		Units:     snap.Units,
		Format:    snap.MenuBarFormat,
		Error:     snap.Error,
		Location:  location,
		Favorites: favorites,
		Cards:     cards,
	}
}

func (s *Shell) tick(every time.Duration, fn func()) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-ticker.C:
			fn()
		}
	}
}

func (s *Shell) syncLoop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	want := s.Store.ShouldLoop()
	if want && s.loopStop == nil {
		stop := make(chan struct{})
		s.loopStop = stop
		go s.loop(stop)
		return
	}
	if !want && s.loopStop != nil {
		close(s.loopStop)
		s.loopStop = nil
	}
}

func (s *Shell) loop(stop chan struct{}) {
	ticker := time.NewTicker(380 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			fyne.Do(func() {
				if !s.Store.ShouldLoop() {
					s.syncLoop()
					return
				}
				s.Store.AdvanceFrame()
			})
		}
	}
}

func (s *Shell) stopLoop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loopStop != nil {
		close(s.loopStop)
		s.loopStop = nil
	}
}

func interval(seconds float64) time.Duration {
	n := int(seconds)
	if n < 1 {
		n = 1
	}
	return time.Duration(n) * time.Second
}
