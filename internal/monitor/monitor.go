// Package monitor provides a full-screen live weather TUI using bubbletea.
package monitor

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mwirges/wx/internal/airquality"
	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/chase"
	"github.com/mwirges/wx/internal/climate"
	"github.com/mwirges/wx/internal/config"
	"github.com/mwirges/wx/internal/cpc"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/models"
	"github.com/mwirges/wx/internal/nowcast"
	"github.com/mwirges/wx/internal/provider"
	"github.com/mwirges/wx/internal/radar"
)

// ── Messages ──────────────────────────────────────────────────────────────────

type tickMsg time.Time

type weatherMsg struct {
	gen           uint64
	conditions    *models.CurrentConditions
	forecast      *models.Forecast
	alerts        []models.Alert
	cpcShift      *models.CPCPatternShift
	chaseClusters []models.StormCluster
	fetchedAt     time.Time
}

type radarMsg struct {
	gen   uint64
	lines []string
	err   error
}

type locationMsg struct {
	loc location.Location
}

type weatherErrMsg struct {
	gen uint64
	err error
}
type locationErrMsg struct{ err error }

type requestTracker struct {
	mu            sync.Mutex
	weatherCancel context.CancelFunc
	radarCancel   context.CancelFunc
}

func (rt *requestTracker) startWeather(timeout time.Duration) (context.Context, context.CancelFunc) {
	if rt == nil {
		return context.WithTimeout(context.Background(), timeout)
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.weatherCancel != nil {
		rt.weatherCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	rt.weatherCancel = cancel
	return ctx, cancel
}

func (rt *requestTracker) startRadar(timeout time.Duration) (context.Context, context.CancelFunc) {
	if rt == nil {
		return context.WithTimeout(context.Background(), timeout)
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.radarCancel != nil {
		rt.radarCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	rt.radarCancel = cancel
	return ctx, cancel
}

func (rt *requestTracker) cancelAll() {
	if rt == nil {
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.weatherCancel != nil {
		rt.weatherCancel()
		rt.weatherCancel = nil
	}
	if rt.radarCancel != nil {
		rt.radarCancel()
		rt.radarCancel = nil
	}
}

// ── Config ────────────────────────────────────────────────────────────────────

// MonitorConfig holds immutable configuration for the monitor TUI.
type MonitorConfig struct {
	WeatherProv         provider.WeatherProvider
	RadarProv           radar.Provider
	Cache               *cache.Cache
	Imperial            bool
	RefreshInterval     time.Duration
	EnableNotifications bool
	NotifyFunc          func(title, message string) error
	Hourly              bool
	UserConfig          *config.Config
}

// ── Model ─────────────────────────────────────────────────────────────────────

// MonitorModel is the bubbletea model for the live weather monitor.
type MonitorModel struct {
	cfg MonitorConfig

	// terminal dimensions
	width, height int

	// weather data
	conditions *models.CurrentConditions
	forecast   *models.Forecast
	alerts     []models.Alert
	lastFetch  time.Time
	fetchErr   error
	hourly     bool

	// synoptic & chase signals
	cpcShift      *models.CPCPatternShift
	chaseClusters []models.StormCluster
	clusterIdx    int

	// radar
	radarVisible bool
	radarLines   []string
	radarErr     error

	// location
	loc        location.Location
	inputMode  bool
	inputText  string
	inputQuery string
	inputErr   error
	suggestIdx int

	// forecast scroll
	forecastOffset  int
	forecastVisible int

	// loading flags
	weatherLoading bool
	radarLoading   bool

	// request generation & cancellation
	weatherGen uint64
	radarGen   uint64
	tracker    *requestTracker

	quitting bool

	// notified alerts tracking
	notifiedAlerts map[string]bool
}

// New creates the initial MonitorModel.
func New(cfg MonitorConfig, loc location.Location) MonitorModel {
	if cfg.NotifyFunc == nil {
		cfg.NotifyFunc = notify
	}
	return MonitorModel{
		cfg:            cfg,
		loc:            loc,
		hourly:         cfg.Hourly,
		weatherLoading: true,
		weatherGen:     1,
		tracker:        &requestTracker{},
		suggestIdx:     -1,
		notifiedAlerts: make(map[string]bool),
	}
}

func (m *MonitorModel) beginWeatherFetch() tea.Cmd {
	m.weatherGen++
	m.weatherLoading = true
	ctx, cancel := m.tracker.startWeather(30 * time.Second)
	return fetchWeatherCmdWithCtx(ctx, cancel, m.weatherGen, m.cfg, m.loc, m.hourly)
}

func (m *MonitorModel) beginRadarFetch() tea.Cmd {
	m.radarGen++
	m.radarLoading = true
	ctx, cancel := m.tracker.startRadar(30 * time.Second)
	return fetchRadarCmdWithCtx(ctx, cancel, m.radarGen, m.cfg, m.loc, m.width, m.height)
}

// ── Init ──────────────────────────────────────────────────────────────────────

func (m MonitorModel) Init() tea.Cmd {
	gen := m.weatherGen
	if gen == 0 {
		gen = 1
	}
	ctx, cancel := m.tracker.startWeather(30 * time.Second)
	return tea.Batch(
		fetchWeatherCmdWithCtx(ctx, cancel, gen, m.cfg, m.loc, m.hourly),
		tickCmd(m.cfg.RefreshInterval),
	)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (m MonitorModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.forecastVisible = computeForecastVisible(m.height, alertCount(m.alerts)+m.signalCount())
		m.forecastOffset = clampOffset(m.forecastOffset, forecastLen(m.forecast), m.forecastVisible)
		return m, nil

	case tickMsg:
		cmds := []tea.Cmd{
			m.beginWeatherFetch(),
			tickCmd(m.cfg.RefreshInterval),
		}
		if m.radarVisible {
			cmds = append(cmds, m.beginRadarFetch())
		}
		return m, tea.Batch(cmds...)

	case weatherMsg:
		if msg.gen != 0 && m.weatherGen != 0 && msg.gen != m.weatherGen {
			return m, nil
		}
		m.weatherLoading = false
		m.fetchErr = nil
		m.conditions = msg.conditions
		m.forecast = msg.forecast

		var notifyCmds []tea.Cmd
		// Handle desktop notifications for new alerts
		if m.cfg.EnableNotifications {
			if m.lastFetch.IsZero() {
				// Initialize notifiedAlerts with current alerts to prevent startup noise
				for _, a := range msg.alerts {
					id := alertUniqueID(a)
					m.notifiedAlerts[id] = true
				}
			} else {
				newNotified := make(map[string]bool)
				for _, a := range msg.alerts {
					id := alertUniqueID(a)
					if !m.notifiedAlerts[id] {
						title := fmt.Sprintf("Weather Alert: %s", a.Event)
						message := a.Headline
						notifyCmds = append(notifyCmds, triggerNotificationCmd(m.cfg.NotifyFunc, title, message))
					}
					newNotified[id] = true
				}
				m.notifiedAlerts = newNotified
			}
		}

		m.alerts = msg.alerts
		m.cpcShift = msg.cpcShift
		m.chaseClusters = msg.chaseClusters
		m.lastFetch = msg.fetchedAt
		m.forecastVisible = computeForecastVisible(m.height, alertCount(m.alerts)+m.signalCount())
		m.forecastOffset = clampOffset(m.forecastOffset, forecastLen(m.forecast), m.forecastVisible)
		return m, batchCmds(notifyCmds)

	case weatherErrMsg:
		if msg.gen != 0 && m.weatherGen != 0 && msg.gen != m.weatherGen {
			return m, nil
		}
		m.weatherLoading = false
		m.fetchErr = msg.err
		return m, nil

	case radarMsg:
		if msg.gen != 0 && m.radarGen != 0 && msg.gen != m.radarGen {
			return m, nil
		}
		m.radarLoading = false
		if msg.err != nil {
			m.radarErr = msg.err
		} else {
			m.radarErr = nil
			m.radarLines = msg.lines
		}
		return m, nil

	case locationMsg:
		m.loc = msg.loc
		m.inputMode = false
		m.inputText = ""
		m.inputQuery = ""
		m.inputErr = nil
		m.suggestIdx = -1
		m.forecastOffset = 0
		m.radarLines = nil
		m.radarErr = nil
		if m.cfg.UserConfig != nil && msg.loc.DisplayName != "" {
			m.cfg.UserConfig.AddRecent(msg.loc.DisplayName)
		}
		cmds := []tea.Cmd{m.beginWeatherFetch()}
		if m.radarVisible {
			cmds = append(cmds, m.beginRadarFetch())
		}
		return m, tea.Batch(cmds...)

	case locationErrMsg:
		m.inputErr = msg.err
		return m, nil

	case tea.KeyMsg:
		if m.inputMode {
			return m.handleInputKey(msg)
		}
		return m.handleKey(msg)
	}

	return m, nil
}

func (m MonitorModel) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		m.quitting = true
		m.tracker.cancelAll()
		return m, tea.Quit

	case "r":
		cmds := []tea.Cmd{m.beginWeatherFetch()}
		if m.radarVisible {
			cmds = append(cmds, m.beginRadarFetch())
		}
		return m, tea.Batch(cmds...)

	case "H", "h":
		m.hourly = !m.hourly
		m.forecastOffset = 0
		return m, m.beginWeatherFetch()

	case "R":
		m.radarVisible = !m.radarVisible
		if m.radarVisible && len(m.radarLines) == 0 {
			return m, m.beginRadarFetch()
		}
		return m, nil

	case "l":
		m.inputMode = true
		m.inputText = ""
		m.inputQuery = ""
		m.inputErr = nil
		m.suggestIdx = -1
		return m, nil

	case "s":
		if len(m.chaseClusters) > 0 {
			m.clusterIdx = (m.clusterIdx + 1) % len(m.chaseClusters)
			target := m.chaseClusters[m.clusterIdx]
			cc := ""
			if location.IsUSCoords(target.CenterLat, target.CenterLon) {
				cc = "US"
			}
			m.loc = location.Location{
				Lat:         target.CenterLat,
				Lon:         target.CenterLon,
				DisplayName: fmt.Sprintf("%s (%s)", target.Name, target.PrimaryHazard),
				CountryCode: cc,
			}
			m.forecastOffset = 0
			m.radarLines = nil
			m.radarErr = nil
			m.radarVisible = true
			return m, tea.Batch(
				m.beginWeatherFetch(),
				m.beginRadarFetch(),
			)
		}
		return m, nil

	case "up", "k":
		if m.forecastOffset > 0 {
			m.forecastOffset--
		}
		return m, nil

	case "down", "j":
		max := forecastLen(m.forecast) - m.forecastVisible
		if max < 0 {
			max = 0
		}
		if m.forecastOffset < max {
			m.forecastOffset++
		}
		return m, nil
	}

	return m, nil
}

type locationSuggestion struct {
	label string
	value string
}

func (m MonitorModel) suggestions() []locationSuggestion {
	if m.cfg.UserConfig == nil {
		return nil
	}
	var results []locationSuggestion
	seen := make(map[string]bool)

	q := strings.ToLower(strings.TrimSpace(m.inputQuery))

	// Favorites first
	for _, f := range m.cfg.UserConfig.Favorites {
		fVal := f.Value
		if fVal == "" {
			fVal = f.Name
		}
		if q == "" || strings.Contains(strings.ToLower(f.Name), q) || strings.Contains(strings.ToLower(fVal), q) {
			results = append(results, locationSuggestion{
				label: "★ " + f.Name,
				value: f.Name,
			})
			seen[strings.ToLower(f.Name)] = true
			seen[strings.ToLower(fVal)] = true
		}
	}

	// Recents next
	for _, r := range m.cfg.UserConfig.RecentLocations {
		if seen[strings.ToLower(r)] {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(r), q) {
			results = append(results, locationSuggestion{
				label: "◷ " + r,
				value: r,
			})
			seen[strings.ToLower(r)] = true
		}
	}

	return results
}

func (m MonitorModel) handleInputKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.inputMode = false
		m.inputText = ""
		m.inputQuery = ""
		m.inputErr = nil
		m.suggestIdx = -1
		return m, nil

	case "enter":
		if strings.TrimSpace(m.inputText) == "" {
			return m, nil
		}
		return m, resolveLocationCmd(m.cfg.Cache, m.inputText)

	case "tab", "down":
		suggs := m.suggestions()
		if len(suggs) > 0 {
			m.suggestIdx = (m.suggestIdx + 1) % len(suggs)
			m.inputText = suggs[m.suggestIdx].value
		}
		return m, nil

	case "shift+tab", "up":
		suggs := m.suggestions()
		if len(suggs) > 0 {
			m.suggestIdx--
			if m.suggestIdx < 0 {
				m.suggestIdx = len(suggs) - 1
			}
			m.inputText = suggs[m.suggestIdx].value
		}
		return m, nil

	case "backspace":
		m.suggestIdx = -1
		if len(m.inputText) > 0 {
			runes := []rune(m.inputText)
			m.inputText = string(runes[:len(runes)-1])
		}
		m.inputQuery = m.inputText
		return m, nil

	default:
		if len(msg.Runes) > 0 {
			m.suggestIdx = -1
			m.inputText += string(msg.Runes)
			m.inputQuery = m.inputText
		}
		return m, nil
	}
}

// ── Async commands ────────────────────────────────────────────────────────────

func fetchWeatherCmd(cfg MonitorConfig, loc location.Location, hourly bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		return fetchWeatherCmdWithCtx(ctx, cancel, 0, cfg, loc, hourly)()
	}
}

func fetchWeatherCmdWithCtx(ctx context.Context, cancel context.CancelFunc, gen uint64, cfg MonitorConfig, loc location.Location, hourly bool) tea.Cmd {
	return func() tea.Msg {
		if cancel != nil {
			defer cancel()
		}

		prov := cfg.WeatherProv
		if prov == nil || !prov.Supports(loc) {
			if p, err := provider.ForLocation(loc); err == nil {
				prov = p
			}
		}

		fetchCore := func(p provider.WeatherProvider) (*models.CurrentConditions, *models.Forecast, []models.Alert, error, error) {
			var (
				cond    *models.CurrentConditions
				fc      *models.Forecast
				alerts  []models.Alert
				condErr error
				fcErr   error
				wg      sync.WaitGroup
			)
			wg.Add(3)
			go func() {
				defer wg.Done()
				cond, condErr = p.CurrentConditions(ctx, loc, cfg.Cache)
			}()
			go func() {
				defer wg.Done()
				fc, fcErr = p.Forecast(ctx, loc, hourly, cfg.Cache)
			}()
			go func() {
				defer wg.Done()
				alerts, _ = p.Alerts(ctx, loc, cfg.Cache)
			}()
			wg.Wait()
			return cond, fc, alerts, condErr, fcErr
		}

		var (
			cond          *models.CurrentConditions
			fc            *models.Forecast
			alerts        []models.Alert
			cpcShift      *models.CPCPatternShift
			chaseClusters []models.StormCluster
			condErr       error
			fcErr         error
			wg            sync.WaitGroup
		)

		if prov != nil {
			wg.Add(1)
			go func() {
				defer wg.Done()
				cond, fc, alerts, condErr, fcErr = fetchCore(prov)
				if condErr != nil {
					if fb, fbErr := provider.FallbackForLocation(loc, prov.Name()); fbErr == nil {
						cond, fc, alerts, condErr, fcErr = fetchCore(fb)
					}
				} else if fcErr != nil {
					if fb, fbErr := provider.FallbackForLocation(loc, prov.Name()); fbErr == nil {
						if fbFc, fbFErr := fb.Forecast(ctx, loc, hourly, cfg.Cache); fbFErr == nil {
							fc = fbFc
						}
					}
				}
			}()

			if loc.CountryCode == "US" {
				wg.Add(1)
				go func() {
					defer wg.Done()
					cpcOut, err := cpc.NewClient().FetchOutlooks(ctx, loc, cfg.Cache)
					if err == nil && cpcOut != nil && cpcOut.PatternShift.HasShift {
						cpcShift = &cpcOut.PatternShift
					}
				}()

				wg.Add(1)
				go func() {
					defer wg.Done()
					chaseOut, err := chase.FetchClusters(ctx, cfg.Cache)
					if err == nil && chaseOut != nil && len(chaseOut.Clusters) > 0 {
						chaseClusters = chaseOut.Clusters
					}
				}()
			}

			var aq *models.AirQuality
			wg.Add(1)
			go func() {
				defer wg.Done()
				aq, _ = airquality.Fetch(ctx, loc.Lat, loc.Lon, cfg.Cache)
			}()

			var nc *models.Nowcast
			wg.Add(1)
			go func() {
				defer wg.Done()
				nc, _ = nowcast.Fetch(ctx, loc.Lat, loc.Lon, loc.DisplayName, cfg.Cache)
			}()

			var cl *models.ClimateReport
			if loc.CountryCode == "US" {
				wg.Add(1)
				go func() {
					defer wg.Done()
					cl, _ = climate.Fetch(ctx, loc.Lat, loc.Lon, loc.DisplayName, nil, time.Time{}, cfg.Cache)
				}()
			}

			wg.Wait()
			if cond != nil {
				if aq != nil {
					cond.AirQuality = aq
				}
				if nc != nil {
					cond.Nowcast = nc
				}
				if cl != nil {
					if cl.TodayNormals.NormalHighF != 0 || cl.TodayNormals.NormalLowF != 0 {
						cl.Departure = climate.ComputeDeparture(cl.TodayNormals, cond)
					}
					cond.Climate = cl
				}
			}
		} else {
			condErr = fmt.Errorf("no weather provider available for location")
		}

		if condErr != nil {
			return weatherErrMsg{gen: gen, err: condErr}
		}
		return weatherMsg{
			gen:           gen,
			conditions:    cond,
			forecast:      fc,
			alerts:        alerts,
			cpcShift:      cpcShift,
			chaseClusters: chaseClusters,
			fetchedAt:     time.Now(),
		}
	}
}

func fetchRadarCmd(cfg MonitorConfig, loc location.Location, termW, termH int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		return fetchRadarCmdWithCtx(ctx, cancel, 0, cfg, loc, termW, termH)()
	}
}

func fetchRadarCmdWithCtx(ctx context.Context, cancel context.CancelFunc, gen uint64, cfg MonitorConfig, loc location.Location, termW, termH int) tea.Cmd {
	return func() tea.Msg {
		if cancel != nil {
			defer cancel()
		}
		rp := cfg.RadarProv
		if rp == nil || !rp.Supports(loc) {
			if p, err := radar.ForLocation(loc); err == nil {
				rp = p
			} else {
				return radarMsg{gen: gen, err: nil, lines: nil}
			}
		}

		radarW := splitRadarWidth(termW)
		radarH := termH - headerLines - helpBarLines
		if radarW < 10 || radarH < 5 {
			return radarMsg{gen: gen, err: nil, lines: nil}
		}

		opts := radar.DefaultOptions()
		frame, err := rp.CurrentFrame(ctx, loc, opts, cfg.Cache)
		if err != nil {
			return radarMsg{gen: gen, err: err}
		}

		var sb strings.Builder
		renderOpts := radar.RenderOptions{
			TermWidth:  radarW,
			TermHeight: radarH,
			Mode:       radar.TermHalfBlock, // inline image protocols don't work in a split TUI layout
		}
		if err := radar.RenderFrame(&sb, frame, loc.DisplayName, renderOpts); err != nil {
			return radarMsg{gen: gen, err: err}
		}

		lines := splitAndStripRadarLines(sb.String())
		return radarMsg{gen: gen, lines: lines}
	}
}

func resolveLocationCmd(ch *cache.Cache, input string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		resolved := input
		if cfg, err := config.Load(); err == nil {
			resolved = cfg.ResolveLocation(input)
		}
		loc, err := location.Resolve(ctx, resolved, ch)
		if err != nil {
			return locationErrMsg{err}
		}
		if loc.DisplayName != "" {
			_ = config.RecordRecent(loc.DisplayName)
		}
		return locationMsg{loc}
	}
}

func tickCmd(interval time.Duration) tea.Cmd {
	return tea.Tick(interval, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func forecastLen(fc *models.Forecast) int {
	if fc == nil {
		return 0
	}
	return len(fc.Periods)
}

func (m MonitorModel) signalCount() int {
	n := 0
	if m.cpcShift != nil && m.cpcShift.HasShift {
		n++
	}
	if len(m.chaseClusters) > 0 {
		n++
	}
	return n
}

func alertCount(alerts []models.Alert) int {
	n := len(alerts)
	if n > maxAlertLines {
		return maxAlertLines
	}
	return n
}

// clampOffset ensures offset stays within valid range.
func clampOffset(offset, total, visible int) int {
	max := total - visible
	if max < 0 {
		max = 0
	}
	if offset > max {
		return max
	}
	if offset < 0 {
		return 0
	}
	return offset
}

// splitAndStripRadarLines splits radar output on newlines and strips
// the trailing \x1b[K (erase to end of line) that RenderFrame appends.
func splitAndStripRadarLines(s string) []string {
	raw := strings.Split(s, "\n")
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		out = append(out, strings.TrimSuffix(line, "\x1b[K"))
	}
	return out
}

// computeForecastVisible returns how many forecast periods fit given the
// terminal height, after reserving space for chrome and the conditions block.
func computeForecastVisible(termH, numAlerts int) int {
	reserved := headerLines + helpBarLines + conditionsBlockLines + numAlerts + 3 // spacers + forecast header
	available := termH - reserved
	if available < 0 {
		return 0
	}
	if available > maxForecastPeriods {
		return maxForecastPeriods
	}
	return available
}

// alertUniqueID returns a unique identifier for an alert, falling back to a hash of its fields if ID is empty.
func alertUniqueID(a models.Alert) string {
	if a.ID != "" {
		return a.ID
	}
	return fmt.Sprintf("%s-%s-%d", a.Event, a.Severity, a.Effective.Unix())
}

// triggerNotificationCmd returns a tea.Cmd that triggers the notification function.
func triggerNotificationCmd(notifyFunc func(string, string) error, title, message string) tea.Cmd {
	return func() tea.Msg {
		_ = notifyFunc(title, message)
		return nil
	}
}

// batchCmds is a helper to combine a slice of tea.Cmd. If empty, returns nil. If length 1, returns that command directly to make testing easier.
func batchCmds(cmds []tea.Cmd) tea.Cmd {
	if len(cmds) == 0 {
		return nil
	}
	if len(cmds) == 1 {
		return cmds[0]
	}
	return tea.Batch(cmds...)
}
