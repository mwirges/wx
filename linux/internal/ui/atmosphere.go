package ui

import (
	"image"
	"image/color"
	"math"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/widget"

	"github.com/mwirges/wx/linux/internal/present"
)

// atmosphereRegime mirrors WxAtmosphereRegime on macOS/iOS so the Linux desk
// casts the same weather-reactive blooms behind translucent glass cards.
type atmosphereRegime int

const (
	regimeClearDay atmosphereRegime = iota
	regimeRain
	regimeSevere
	regimeGoldenHour
	regimeOrbitalNight
)

func resolveAtmosphereRegime(payload, nowcast map[string]any) atmosphereRegime {
	for _, alert := range present.AlertMaps(payload) {
		if present.IsWarning(alert) {
			return regimeSevere
		}
	}
	cond := present.Conditions(payload)
	code := strings.ToLower(present.AsString(cond["condition_code"]))
	if strings.Contains(code, "thunder") || strings.Contains(code, "storm") {
		return regimeSevere
	}
	if present.AsBool(nowcast["is_active_precip"]) ||
		strings.Contains(code, "rain") ||
		strings.Contains(code, "snow") ||
		strings.Contains(code, "sleet") {
		return regimeRain
	}
	if astro := present.Map(cond["astronomy"]); len(astro) > 0 {
		if present.AsBool(astro["is_polar_night"]) {
			return regimeOrbitalNight
		}
		if elev, ok := present.AsFloat(astro["solar_elevation_deg"]); ok {
			if elev < -2.0 {
				return regimeOrbitalNight
			}
			if elev <= 8.0 {
				return regimeGoldenHour
			}
			return regimeClearDay
		}
		period := strings.ToLower(present.AsString(astro["current_period"]))
		if strings.Contains(period, "golden") {
			return regimeGoldenHour
		}
		if strings.Contains(period, "night") || strings.Contains(period, "twilight") || strings.Contains(period, "blue") {
			return regimeOrbitalNight
		}
	}
	if strings.Contains(code, "night") {
		return regimeOrbitalNight
	}
	return regimeClearDay
}

type bloomSpec struct {
	cx, cy, radius float64
	col            color.NRGBA
	strength       float64
}

type regimePalette struct {
	top, bottom color.NRGBA
	blooms      [2]bloomSpec
}

var regimePalettes = map[atmosphereRegime]regimePalette{
	regimeClearDay: {
		top:    color.NRGBA{R: 0x05, G: 0x0B, B: 0x18, A: 0xFF},
		bottom: color.NRGBA{R: 0x07, G: 0x10, B: 0x20, A: 0xFF},
		blooms: [2]bloomSpec{
			{cx: 0.18, cy: 0.14, radius: 0.62, col: color.NRGBA{R: 0x26, G: 0xA8, B: 0xE8, A: 0xFF}, strength: 0.28},
			{cx: 0.84, cy: 0.80, radius: 0.58, col: color.NRGBA{R: 0x28, G: 0x62, B: 0xCC, A: 0xFF}, strength: 0.22},
		},
	},
	regimeRain: {
		top:    color.NRGBA{R: 0x04, G: 0x09, B: 0x15, A: 0xFF},
		bottom: color.NRGBA{R: 0x07, G: 0x12, B: 0x24, A: 0xFF},
		blooms: [2]bloomSpec{
			{cx: 0.20, cy: 0.16, radius: 0.65, col: color.NRGBA{R: 0x38, G: 0xE1, B: 0xFF, A: 0xFF}, strength: 0.26},
			{cx: 0.78, cy: 0.72, radius: 0.60, col: color.NRGBA{R: 0x4C, G: 0x6E, B: 0xE6, A: 0xFF}, strength: 0.24},
		},
	},
	regimeSevere: {
		top:    color.NRGBA{R: 0x09, G: 0x06, B: 0x12, A: 0xFF},
		bottom: color.NRGBA{R: 0x08, G: 0x0D, B: 0x1E, A: 0xFF},
		blooms: [2]bloomSpec{
			{cx: 0.22, cy: 0.14, radius: 0.62, col: color.NRGBA{R: 0xFF, G: 0x3B, B: 0x56, A: 0xFF}, strength: 0.26},
			{cx: 0.82, cy: 0.76, radius: 0.58, col: color.NRGBA{R: 0xF5, G: 0xA6, B: 0x23, A: 0xFF}, strength: 0.16},
		},
	},
	regimeGoldenHour: {
		top:    color.NRGBA{R: 0x08, G: 0x0B, B: 0x18, A: 0xFF},
		bottom: color.NRGBA{R: 0x0A, G: 0x12, B: 0x22, A: 0xFF},
		blooms: [2]bloomSpec{
			{cx: 0.20, cy: 0.16, radius: 0.64, col: color.NRGBA{R: 0xF5, G: 0xA6, B: 0x23, A: 0xFF}, strength: 0.26},
			{cx: 0.82, cy: 0.78, radius: 0.60, col: color.NRGBA{R: 0x38, G: 0xB6, B: 0xFF, A: 0xFF}, strength: 0.18},
		},
	},
	regimeOrbitalNight: {
		top:    color.NRGBA{R: 0x04, G: 0x07, B: 0x12, A: 0xFF},
		bottom: color.NRGBA{R: 0x07, G: 0x0E, B: 0x20, A: 0xFF},
		blooms: [2]bloomSpec{
			{cx: 0.22, cy: 0.16, radius: 0.62, col: color.NRGBA{R: 0x7A, G: 0x8E, B: 0xF2, A: 0xFF}, strength: 0.22},
			{cx: 0.80, cy: 0.78, radius: 0.58, col: color.NRGBA{R: 0x38, G: 0xE1, B: 0xFF, A: 0xFF}, strength: 0.16},
		},
	},
}

var (
	atmoCacheMu sync.Mutex
	atmoCache   = map[atmosphereRegime]*image.NRGBA{}
)

func renderAtmosphere(regime atmosphereRegime) *image.NRGBA {
	atmoCacheMu.Lock()
	if img, ok := atmoCache[regime]; ok {
		atmoCacheMu.Unlock()
		return img
	}
	atmoCacheMu.Unlock()

	pal, ok := regimePalettes[regime]
	if !ok {
		pal = regimePalettes[regimeClearDay]
	}
	const w, h = 160, 96
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		ty := float64(y) / float64(h-1)
		baseR := float64(pal.top.R) + ty*(float64(pal.bottom.R)-float64(pal.top.R))
		baseG := float64(pal.top.G) + ty*(float64(pal.bottom.G)-float64(pal.top.G))
		baseB := float64(pal.top.B) + ty*(float64(pal.bottom.B)-float64(pal.top.B))
		for x := 0; x < w; x++ {
			tx := float64(x) / float64(w-1)
			r, g, b := baseR, baseG, baseB
			for _, bl := range pal.blooms {
				dx := (tx - bl.cx)
				dy := (ty - bl.cy) * 0.75
				dist := math.Sqrt(dx*dx+dy*dy) / bl.radius
				if dist < 1.0 {
					wgt := (1.0 - dist) * (1.0 - dist) * bl.strength
					r += (float64(bl.col.R) - r) * wgt
					g += (float64(bl.col.G) - g) * wgt
					b += (float64(bl.col.B) - b) * wgt
				}
			}
			img.SetNRGBA(x, y, color.NRGBA{
				R: clampByte(r),
				G: clampByte(g),
				B: clampByte(b),
				A: 0xFF,
			})
		}
	}

	atmoCacheMu.Lock()
	atmoCache[regime] = img
	atmoCacheMu.Unlock()
	return img
}

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}

// atmosphereCanvas renders the cached smooth weather bloom stretched behind the desk.
type atmosphereCanvas struct {
	widget.BaseWidget
	regime atmosphereRegime
	img    *canvas.Image
}

func newAtmosphereCanvas() *atmosphereCanvas {
	a := &atmosphereCanvas{regime: regimeClearDay}
	a.img = canvas.NewImageFromImage(renderAtmosphere(a.regime))
	a.img.FillMode = canvas.ImageFillStretch
	a.img.ScaleMode = canvas.ImageScaleSmooth
	a.ExtendBaseWidget(a)
	return a
}

func (a *atmosphereCanvas) SetRegime(regime atmosphereRegime) {
	if a == nil || a.regime == regime {
		return
	}
	a.regime = regime
	if a.img != nil {
		a.img.Image = renderAtmosphere(regime)
		a.img.Refresh()
	}
}

func (a *atmosphereCanvas) CreateRenderer() fyne.WidgetRenderer {
	return &atmoRenderer{img: a.img}
}

type atmoRenderer struct {
	img *canvas.Image
}

func (r *atmoRenderer) Layout(size fyne.Size) {
	r.img.Move(fyne.NewPos(0, 0))
	r.img.Resize(size)
}

func (r *atmoRenderer) MinSize() fyne.Size { return fyne.NewSize(0, 0) }

func (r *atmoRenderer) Refresh() { r.img.Refresh() }

func (r *atmoRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.img} }

func (r *atmoRenderer) Destroy() {}
