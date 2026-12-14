package ui

import (
	"image/color"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/mwirges/wx/linux/internal/present"
	"github.com/mwirges/wx/linux/internal/store"
)

var tabOrder = []struct{ id, title string }{
	{"dual", "TACTICAL"},
	{"weather", "SURFACE"},
	{"radar", "RADAR"},
	{"outlooks", "CPC OUTLOOKS"},
	{"chase", "STORM CHASE"},
	{"climate", "CLIMATE"},
	{"tropics", "TROPICS"},
	{"grid", "GRID"},
}

// Desk is the desk window. Closing it stops radar fetch and the loop.
type Desk struct {
	Window      fyne.Window
	Format      *widget.Select
	Units       *widget.Select
	Status      *widget.Label
	Location    *widget.Entry
	RefreshBtn  *widget.Button
	Surfaces    []*DailySurface
	RadarPanels []*RadarPanel
	Dual        *DualPane
	Outlook     *OutlookView
	Chase       *ChaseView
	Climate     *ClimateView
	Tropics     *TropicsView
	Grid        *GridView

	store        *store.Store
	pages        map[string]fyne.CanvasObject
	tabScrolls   map[string]fyne.CanvasObject
	modes        map[string]*modePill
	unitsChip    *unitSegment
	formatChip   *menuChip
	freshDot     *canvas.Circle
	freshLine    *widget.RichText
	freshStroke  *canvas.Rectangle
	secText      *canvas.Text
	atmo         *atmosphereCanvas
	banner       *alertBanner
	pageSlot     *fyne.Container
	chrome       fyne.CanvasObject
	root         fyne.CanvasObject
	visible      string
	lastStoreLoc string
	building     bool
	done         bool
	listenID     int
	onClosed     func()
}

// NewDesk opens a desk window and paints the current store. It does not fetch.
func NewDesk(app fyne.App, st *store.Store, onClosed func()) *Desk {
	d := &Desk{
		store:      st,
		onClosed:   onClosed,
		pages:      map[string]fyne.CanvasObject{},
		tabScrolls: map[string]fyne.CanvasObject{},
		modes:      map[string]*modePill{},
	}
	st.OpenDesk()
	d.Window = app.NewWindow("wx")
	d.build()
	d.Window.SetContent(d.root)
	d.bindShortcuts()
	// Resize after the content exists. Fyne will not shrink a window below
	// that content's minimum, so the minimum has to be deskMinSize.
	d.Window.Resize(deskOpenSize)
	d.Window.SetCloseIntercept(func() { d.Window.Close() })
	d.Window.SetOnClosed(func() { d.RequestClose() })
	d.listenID = st.Subscribe(d.onStore)
	d.Refresh()
	d.Window.Show()
	return d
}

func (d *Desk) bindShortcuts() {
	if d.Window == nil || d.Window.Canvas() == nil {
		return
	}
	c := d.Window.Canvas()
	c.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyR, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) {
		d.store.RefreshActiveSurface()
	})
	c.SetOnTypedKey(func(ev *fyne.KeyEvent) {
		if ev != nil && ev.Name == fyne.KeyF5 {
			d.store.RefreshActiveSurface()
		}
	})
}

// Visible is the page name on screen.
func (d *Desk) Visible() string { return d.visible }

// Find returns a named section from any page, including pages that are not visible.
func (d *Desk) Find(id string) fyne.CanvasObject {
	for _, tab := range tabOrder {
		if found := findID(d.pages[tab.id], id); found != nil {
			return found
		}
	}
	return findID(d.root, id)
}

// SectionText is the text inside a named section.
func (d *Desk) SectionText(id string) string {
	return collectText(d.Find(id))
}

// TapMode switches pages the way the mode button does.
func (d *Desk) TapMode(tab string) {
	d.store.SetTab(tab)
}

// RequestClose stops radar and the loop, then tells the shell the window is gone.
// A second call does nothing. The tray refresh is left running.
func (d *Desk) RequestClose() {
	if d.done {
		return
	}
	d.done = true
	stopAlertMotion()
	d.store.Unsubscribe(d.listenID)
	d.store.CloseDesk()
	if d.onClosed != nil {
		cb := d.onClosed
		d.onClosed = nil
		cb()
	}
}

// Refresh paints every page from the store.
func (d *Desk) Refresh() {
	if d.Surfaces == nil {
		return
	}
	d.building = true
	defer func() { d.building = false }()
	for _, surface := range d.Surfaces {
		surface.Refresh(d.store)
	}
	for _, panel := range d.RadarPanels {
		panel.Refresh(d.store)
	}
	d.Outlook.Refresh(d.store)
	d.Chase.Refresh(d.store)
	d.Climate.Refresh(d.store)
	d.Tropics.Refresh(d.store)
	d.Grid.Refresh(d.store)
	if d.banner != nil {
		d.banner.paint(d.store.Payload)
	}
	if d.atmo != nil {
		d.atmo.SetRegime(resolveAtmosphereRegime(d.store.Payload, d.store.Nowcast()))
	}
	d.syncHeader()
	d.syncLocationField()
	d.showTab(d.store.Tab)
	d.bindAlertMotion()
	if d.Window != nil && d.Window.Canvas().Size().Width > 1 {
		d.Dual.ApplyWidth(d.Window.Canvas().Size().Width)
	}
}

func (d *Desk) syncHeader() {
	text := present.StatusText(d.store.Payload, d.store.Units, d.store.MenuBarFormat, d.store.Error)
	d.Status.SetText(strings.TrimSpace(text))
	d.syncFreshness()
	d.syncRefreshControl()
	if label := deskFormatLabel(d.store.MenuBarFormat); d.Format.Selected != label {
		d.Format.SetSelected(label)
	}
	unitsLabel := "°F"
	if d.store.Units == "metric" {
		unitsLabel = "°C"
	}
	if d.Units.Selected != unitsLabel {
		d.Units.SetSelected(unitsLabel)
	}
	if d.unitsChip != nil {
		d.unitsChip.Refresh()
	}
	if d.formatChip != nil {
		d.formatChip.Refresh()
	}
}

func (d *Desk) syncFreshness() {
	label, dotCol := freshnessState(d.store, time.Now())
	setRich(d.freshLine, label)
	if d.freshDot != nil && d.freshDot.FillColor != dotCol {
		d.freshDot.FillColor = dotCol
		d.freshDot.Refresh()
	}
	if d.freshStroke != nil {
		stroke := withAlpha(dotCol, 0x58)
		if d.freshStroke.StrokeColor != stroke {
			d.freshStroke.StrokeColor = stroke
			d.freshStroke.Refresh()
		}
	}
}

func (d *Desk) syncRefreshControl() {
	if d.RefreshBtn == nil {
		return
	}
	loading := d.store.Loading || d.store.RadarLoading
	if loading {
		if d.RefreshBtn.Text != "Syncing…" {
			d.RefreshBtn.SetText("Syncing…")
		}
	} else {
		if d.RefreshBtn.Text != "Refresh" {
			d.RefreshBtn.SetText("Refresh")
		}
	}
}

func (d *Desk) syncLocationField() {
	if d.Location == nil {
		return
	}
	if d.store.Location != "" && d.store.Location != d.lastStoreLoc {
		d.lastStoreLoc = d.store.Location
		if d.Location.Text != d.store.Location {
			d.Location.SetText(d.store.Location)
		}
		return
	}
	place := present.AsString(present.Conditions(d.store.Payload)["location"])
	if strings.TrimSpace(d.Location.Text) == "" && place != "" && place != "AUTO" {
		d.Location.SetText(place)
	}
}

func (d *Desk) visibleRadarPanel() *RadarPanel {
	if len(d.RadarPanels) < 2 {
		return nil
	}
	if d.visible == "radar" {
		return d.RadarPanels[1]
	}
	return d.RadarPanels[0]
}

func (d *Desk) onStore(topic string) {
	if d.done {
		return
	}
	switch topic {
	case "radar-frame":
		// Hot path: 380ms loop advances only update the visible radar frame.
		if panel := d.visibleRadarPanel(); panel != nil {
			panel.UpdateFrame(d.store)
		}
	case "loop":
		if panel := d.visibleRadarPanel(); panel != nil {
			panel.SyncLoop(d.store)
		}
	case "radar", "radar-loading":
		if panel := d.visibleRadarPanel(); panel != nil {
			panel.Refresh(d.store)
		}
		d.syncRefreshControl()
	case "tab":
		d.showTab(d.store.Tab)
		d.bindAlertMotion()
	case "location":
		d.syncLocationField()
		d.syncHeader()
		if panel := d.visibleRadarPanel(); panel != nil {
			panel.Refresh(d.store)
		}
	case "format":
		d.building = true
		d.syncHeader()
		d.building = false
	case "units":
		d.building = true
		d.syncHeader()
		d.building = false
		for _, surface := range d.Surfaces {
			surface.Refresh(d.store)
		}
	case "loading":
		d.syncRefreshControl()
		d.syncFreshness()
	case "weather", "window":
		d.building = true
		for _, surface := range d.Surfaces {
			surface.Refresh(d.store)
		}
		if d.banner != nil {
			d.banner.paint(d.store.Payload)
		}
		if d.atmo != nil {
			d.atmo.SetRegime(resolveAtmosphereRegime(d.store.Payload, d.store.Nowcast()))
		}
		d.syncHeader()
		d.syncLocationField()
		d.building = false
		d.bindAlertMotion()
	case "outlook", "briefing":
		if d.Outlook != nil {
			d.Outlook.Refresh(d.store)
		}
	case "chase", "sounding":
		if d.Chase != nil {
			d.Chase.Refresh(d.store)
		}
	case "climate", "history":
		if d.Climate != nil {
			d.Climate.Refresh(d.store)
		}
	case "tropics":
		if d.Tropics != nil {
			d.Tropics.Refresh(d.store)
		}
	case "grid", "favorites":
		if d.Grid != nil {
			d.Grid.Refresh(d.store)
		}
	case "desk-opened", "desk-closed":
		d.bindAlertMotion()
	default:
		d.Refresh()
	}
}

func (d *Desk) build() {
	d.building = true
	defer func() { d.building = false }()
	d.Location = widget.NewEntry()
	d.Location.SetPlaceHolder("City, ST  or  zip")
	d.Location.SetText(d.store.Location)
	d.lastStoreLoc = d.store.Location
	d.Location.OnSubmitted = func(text string) { d.store.SelectLocation(text) }

	d.Format = widget.NewSelect(formatLabels(), nil)
	d.Format.SetSelected(deskFormatLabel(d.store.MenuBarFormat))
	d.Format.OnChanged = d.onFormat

	d.Units = widget.NewSelect([]string{"°F", "°C"}, nil)
	if d.store.Units == "metric" {
		d.Units.SetSelected("°C")
	} else {
		d.Units.SetSelected("°F")
	}
	d.Units.OnChanged = d.onUnits

	// The selects stay off the row. Fyne's closed menu is wider than this
	// column, and it was painting through the city field. The chips call
	// the same selects, which the tests still drive.
	d.unitsChip = newUnitSegment(d.Units)
	d.formatChip = newMenuChip("TRAY:", d.Format, strings.ToUpper)
	d.RefreshBtn = widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), func() {
		d.store.RefreshActiveSurface()
	})
	d.RefreshBtn.Importance = widget.LowImportance
	d.Status = widget.NewLabel("")
	d.Status.Alignment = fyne.TextAlignCenter
	d.Status.Wrapping = fyne.TextWrapOff
	d.Status.Truncation = fyne.TextTruncateEllipsis
	d.Status.Importance = widget.LowImportance
	d.Status.TextStyle = fyne.TextStyle{Monospace: true}
	d.Status.SizeName = theme.SizeNameCaptionText

	d.Surfaces = []*DailySurface{NewDailySurfaceWithStore(d.store), NewDailySurfaceWithStore(d.store)}
	d.RadarPanels = []*RadarPanel{NewRadarPanel(d.store, d.Window), NewRadarPanel(d.store, d.Window)}
	d.Dual = NewDualPane(d.Surfaces[0].Root, d.RadarPanels[0].Root)
	d.Outlook = NewOutlookViewWithStore(d.store)
	d.Chase = NewChaseView(d.store)
	d.Climate = NewClimateViewWithStore(d.store)
	d.Tropics = NewTropicsViewWithStore(d.store)
	d.Grid = NewGridView(d.store)
	d.pages["dual"] = d.Dual
	d.pages["weather"] = d.Surfaces[1].Root
	d.pages["radar"] = d.RadarPanels[1].Root
	d.pages["outlooks"] = d.Outlook.Root
	d.pages["chase"] = d.Chase.Root
	d.pages["climate"] = d.Climate.Root
	d.pages["tropics"] = d.Tropics.Root
	d.pages["grid"] = d.Grid.Root

	var modes []fyne.CanvasObject
	for _, tab := range tabOrder {
		name := tab.id
		pill := newModePill(tab.title, func() { d.store.SetTab(name) })
		d.modes[name] = pill
		modes = append(modes, pill)
	}
	modeBar := container.NewHScroll(container.NewGridWithColumns(8, modes...))
	modeBar.SetMinSize(fyne.NewSize(200, 32))

	brandText := canvas.NewText("WX.DESK", colGold)
	brandText.TextSize = 10
	brandText.TextStyle = fyne.TextStyle{Bold: true, Monospace: true}
	brandBG := canvas.NewRectangle(withAlpha(colGold, 0x1A))
	brandBG.CornerRadius = 11
	brandBG.StrokeColor = withAlpha(colGold, 0x52)
	brandBG.StrokeWidth = 1
	brand := container.NewStack(brandBG, container.New(&insetLayout{h: 9, v: 4}, container.NewHBox(container.NewCenter(statusDot(colGreen, 6)), brandText)))

	d.freshDot = canvas.NewCircle(colGreen)
	dotBox := container.NewGridWrap(fyne.NewSize(6, 6), d.freshDot)
	d.freshLine = line("—", "sync")
	d.freshLine.Wrapping = fyne.TextWrapOff
	d.freshStroke = canvas.NewRectangle(withAlpha(colChassis, 0xBA))
	d.freshStroke.CornerRadius = 13
	d.freshStroke.StrokeColor = withAlpha(colGreen, 0x58)
	d.freshStroke.StrokeWidth = 1
	freshPill := newSection("wx.freshness", container.NewStack(d.freshStroke, container.New(&insetLayout{h: 9, v: 4}, container.NewHBox(container.NewCenter(dotBox), d.freshLine))))

	rightTools := container.NewHBox(freshPill, d.unitsChip, d.formatChip, d.RefreshBtn)
	top := container.NewBorder(nil, nil, brand, rightTools, d.Location)
	bandBG := canvas.NewRectangle(withAlpha(colChassis, 0xD8))
	band := container.NewStack(bandBG, container.New(&insetLayout{h: 10, v: 4}, container.NewVBox(top, modeDock(modeBar))))

	mark := canvas.NewText("NOAA.NWS SENSOR ARRAY · GRID 1KM", colMuted)
	mark.TextSize = 10
	mark.TextStyle = fyne.TextStyle{Monospace: true}
	d.secText = canvas.NewText("SEC.01 · TACTICAL", colCyan)
	d.secText.TextSize = 10
	d.secText.TextStyle = fyne.TextStyle{Bold: true, Monospace: true}
	footBG := canvas.NewRectangle(withAlpha(colChassis, 0xC8))
	footer := container.NewStack(footBG, container.New(&insetLayout{h: 10, v: 3},
		container.NewBorder(nil, nil, mark, d.secText, newSection("wx.status", d.Status)),
	))

	d.pageSlot = container.NewStack()
	d.banner = newAlertBanner()
	d.showTab(d.store.Tab)
	// Toolbar + banner (top) and footer (bottom) stay pinned; only tab content
	// inside d.pageSlot scrolls.
	d.chrome = container.NewBorder(
		container.NewVBox(band, hairline(withAlpha(colCyan, 0x42)), d.banner.section),
		container.NewVBox(hairline(withAlpha(colCyan, 0x38)), footer),
		nil, nil, container.New(&insetLayout{h: 8, v: 4}, d.pageSlot),
	)
	d.atmo = newAtmosphereCanvas()
	body := container.NewStack(d.atmo, d.chrome)
	d.root = newMinClamp(body, deskMinSize)
}

type minClamp struct {
	widget.BaseWidget
	content fyne.CanvasObject
	min     fyne.Size
}

func newMinClamp(content fyne.CanvasObject, min fyne.Size) *minClamp {
	m := &minClamp{content: content, min: min}
	m.ExtendBaseWidget(m)
	return m
}

func (m *minClamp) CreateRenderer() fyne.WidgetRenderer {
	return &minClampRenderer{clamp: m}
}

type minClampRenderer struct {
	clamp *minClamp
}

func (r *minClampRenderer) Layout(size fyne.Size) {
	if r.clamp.content != nil {
		r.clamp.content.Move(fyne.NewPos(0, 0))
		r.clamp.content.Resize(size)
	}
}

func (r *minClampRenderer) MinSize() fyne.Size { return r.clamp.min }

func (r *minClampRenderer) Refresh() {
	if r.clamp.content != nil {
		r.clamp.content.Refresh()
	}
}

func (r *minClampRenderer) Objects() []fyne.CanvasObject {
	if r.clamp.content == nil {
		return nil
	}
	return []fyne.CanvasObject{r.clamp.content}
}

func (r *minClampRenderer) Destroy() {}

// deskOpenSize matches the Mac desk's ideal frame: wide enough for radar
// beside the readout, short of filling a 1440p panel.
var deskOpenSize = fyne.NewSize(940, 760)

// deskMinSize is the smallest frame. Content below this scrolls inside tab panes.
var deskMinSize = fyne.NewSize(480, 360)

// bindAlertMotion keeps the condition-badge strobe and the header lamp
// running ONLY for the currently visible surface while the desk is open.
func (d *Desk) bindAlertMotion() {
	if d.done || !d.store.IsDeskOpen() {
		setRowMotion(nil)
		return
	}
	var surface *DailySurface
	switch d.visible {
	case "dual":
		if len(d.Surfaces) > 0 {
			surface = d.Surfaces[0]
		}
	case "weather":
		if len(d.Surfaces) > 1 {
			surface = d.Surfaces[1]
		}
	}
	if surface == nil {
		setRowMotion(nil)
		return
	}
	var objs []fyne.CanvasObject
	if surface.alertPulse != nil && surface.alertPulse.live {
		objs = append(objs, surface.alertPulse)
	}
	walk(surface.alerts, func(c fyne.CanvasObject) {
		if badge, ok := c.(*conditionBadge); ok {
			objs = append(objs, badge)
		}
	})
	setRowMotion(objs)
}

func (d *Desk) showTab(tab string) {
	page, ok := d.pages[tab]
	if !ok {
		tab = "dual"
		page = d.pages[tab]
	}
	changed := d.visible != tab
	d.visible = tab
	d.markTab(tab)
	if !changed && len(d.pageSlot.Objects) > 0 {
		return
	}
	shown := page
	if tab != "dual" && tab != "radar" {
		if cached, ok := d.tabScrolls[tab]; ok {
			shown = cached
		} else {
			sc := container.NewVScroll(page)
			d.tabScrolls[tab] = sc
			shown = sc
		}
	}
	d.pageSlot.Objects = []fyne.CanvasObject{shown}
	d.pageSlot.Refresh()
	if changed && (tab == "dual" || tab == "radar") {
		if panel := d.visibleRadarPanel(); panel != nil {
			panel.Refresh(d.store)
		}
	}
}

func (d *Desk) markTab(tab string) {
	for id, pill := range d.modes {
		pill.Active = id == tab
		pill.Refresh()
	}
	if d.secText != nil {
		d.secText.Text = "SEC.01 · " + tabTitle(tab)
		d.secText.Refresh()
	}
}

func tabTitle(id string) string {
	for _, tab := range tabOrder {
		if tab.id == id {
			return tab.title
		}
	}
	return "TACTICAL"
}

func (d *Desk) onFormat(label string) {
	if d.building {
		return
	}
	for _, item := range deskFormats {
		if item.label == label {
			d.store.SetMenuBarFormat(item.key)
			return
		}
	}
}

func (d *Desk) onUnits(label string) {
	if d.building {
		return
	}
	units := "imperial"
	if label == "°C" {
		units = "metric"
	}
	if units != d.store.Units {
		d.store.SetUnits(units)
	}
}

// Desk select titles stay short. The tray keeps the long examples in FormatLabels,
// which ellipsize to "Standard (..." in this control.
var deskFormats = []struct{ key, label string }{
	{"compact", "Compact"},
	{"standard", "Standard"},
	{"tactical", "Tactical"},
}

func deskFormatLabel(key string) string {
	for _, item := range deskFormats {
		if item.key == key {
			return item.label
		}
	}
	return "Standard"
}

func freshnessState(st *store.Store, now time.Time) (string, color.NRGBA) {
	if st == nil {
		return "—", colAmber
	}
	if st.Error != "" {
		if !st.LastRefreshed.IsZero() {
			return "Error · " + store.FormatRelativeAge(st.LastRefreshed, now), colRed
		}
		return "Error", colRed
	}
	if !st.LastRefreshed.IsZero() {
		age := now.Sub(st.LastRefreshed)
		text := store.FormatRelativeAge(st.LastRefreshed, now)
		switch {
		case age >= 60*time.Minute:
			return text, colRed
		case age >= 15*time.Minute:
			return text, colAmber
		default:
			return text, colGreen
		}
	}
	if raw := present.AsString(present.Conditions(st.Payload)["observed_at"]); raw != "" {
		if t, ok := present.ParseISO(raw); ok {
			age := now.Sub(t)
			text := store.FormatRelativeAge(t, now)
			switch {
			case age >= 60*time.Minute:
				return text, colRed
			case age >= 15*time.Minute:
				return text, colAmber
			default:
				return text, colGreen
			}
		}
	}
	return "—", colAmber
}

func formatLabels() []string {
	out := make([]string, len(deskFormats))
	for i, item := range deskFormats {
		out[i] = item.label
	}
	return out
}
