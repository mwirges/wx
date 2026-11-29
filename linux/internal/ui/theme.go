package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// Banner text sits on a solid red warning or an amber watch wash.
// RichText can only tint through the theme, so these names are desk-only.
const (
	colorBannerOnRed fyne.ThemeColorName = "wxBannerOnRed"
	colorBannerWatch fyne.ThemeColorName = "wxBannerWatch"
)

// Theme is the desk palette: dark field, cyan marks, steady hazard colors.
type Theme struct{ fyne.Theme }

// NewTheme returns the desk theme.
func NewTheme() fyne.Theme {
	return &Theme{Theme: theme.DefaultTheme()}
}

// Color overrides the tactical palette and leaves the rest of the default theme.
func (t *Theme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNameBackground, theme.ColorNameMenuBackground, theme.ColorNameOverlayBackground:
		return color.NRGBA{R: 0x05, G: 0x0A, B: 0x16, A: 0xFF}
	case theme.ColorNameHeaderBackground, theme.ColorNameInputBackground:
		return color.NRGBA{R: 0x08, G: 0x12, B: 0x24, A: 0xFF}
	case theme.ColorNameButton:
		return color.NRGBA{R: 0x0C, G: 0x18, B: 0x2E, A: 0xFF}
	case theme.ColorNameForeground:
		return color.NRGBA{R: 0xF3, G: 0xF8, B: 0xFF, A: 0xFF}
	case theme.ColorNamePrimary, theme.ColorNameFocus, theme.ColorNameHyperlink:
		return color.NRGBA{R: 0x38, G: 0xE1, B: 0xFF, A: 0xFF}
	case theme.ColorNameDisabled, theme.ColorNamePlaceHolder:
		return color.NRGBA{R: 0xB4, G: 0xC5, B: 0xDF, A: 0xFF}
	case theme.ColorNameError:
		return color.NRGBA{R: 0xFF, G: 0x3B, B: 0x56, A: 0xFF}
	case theme.ColorNameWarning:
		return color.NRGBA{R: 0xFF, G: 0x9F, B: 0x0A, A: 0xFF}
	case theme.ColorNameSuccess:
		return color.NRGBA{R: 0x30, G: 0xD1, B: 0x58, A: 0xFF}
	case theme.ColorNameSeparator, theme.ColorNameInputBorder:
		return color.NRGBA{R: 0x38, G: 0xE1, B: 0xFF, A: 0x42}
	case theme.ColorNameScrollBar:
		return color.NRGBA{R: 0x38, G: 0xE1, B: 0xFF, A: 0x88}
	case theme.ColorNameScrollBarBackground:
		return color.NRGBA{A: 0x00}
	case colorBannerOnRed:
		return color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	case colorBannerWatch:
		return color.NRGBA{R: 0xFF, G: 0x9F, B: 0x0A, A: 0xFF}
	default:
		return t.Theme.Color(name, theme.VariantDark)
	}
}

// Size keeps the desk dense. Fyne's default inner padding turns a tab row
// into a keypad and a scrollbar into a stripe.
func (t *Theme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNamePadding:
		return 3
	case theme.SizeNameInnerPadding:
		return 4
	case theme.SizeNameScrollBar:
		return 3
	case theme.SizeNameScrollBarSmall:
		return 2
	case theme.SizeNameText:
		return 12
	case theme.SizeNameHeadingText:
		return 42
	case theme.SizeNameCaptionText:
		return 11
	case theme.SizeNameInputRadius, theme.SizeNameSelectionRadius:
		return 12
	default:
		return t.Theme.Size(name)
	}
}

// Font preserves clean sans-serif for readable body/forecast text while
// telemetry roles in text.go opt into monospace explicitly.
func (t *Theme) Font(style fyne.TextStyle) fyne.Resource {
	return t.Theme.Font(style)
}
