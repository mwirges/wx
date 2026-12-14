package output

import (
	"io"
	"os"

	"golang.org/x/term"

	"github.com/mwirges/wx/internal/models"
)

// RenderOptions controls output formatting.
type RenderOptions struct {
	ForceJSON    bool
	Units        string // "imperial" or "metric"
	ShowForecast bool
	ShowAlerts   bool
	ShowHourly   bool
	HourlyLimit  int    // Number of hours to display in hourly forecast (default: 24)
	Short        bool   // Single-line compact output
	Template     string // Go text/template string or @path/to/template
}

// RenderData holds all data to be rendered.
type RenderData struct {
	Conditions *models.CurrentConditions
	Forecast   *models.Forecast // nil if not requested
	Alerts     []models.Alert   // nil if not requested
	Freshness  Freshness
}

func writerIsTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

// Render dispatches to JSON, template, short, or pretty (TTY) output on os.Stdout.
func Render(data RenderData, opts RenderOptions) error {
	return RenderTo(os.Stdout, data, opts)
}

// RenderTo dispatches to JSON, template, short, or pretty (TTY) output on w.
func RenderTo(w io.Writer, data RenderData, opts RenderOptions) error {
	if w == nil {
		w = os.Stdout
	}
	if data.Conditions != nil && data.Freshness.ObservedAt.IsZero() && !data.Conditions.ObservedAt.IsZero() {
		data.Freshness.ObservedAt = data.Conditions.ObservedAt
	}
	if opts.ForceJSON {
		return renderJSONTo(w, data, opts)
	}
	if opts.Template != "" {
		return renderTemplateTo(w, data, opts)
	}
	if opts.Short {
		return renderShortTo(w, data, opts)
	}
	if !writerIsTTY(w) {
		return renderJSONTo(w, data, opts)
	}
	return renderPrettyTo(w, data, opts)
}
