package output

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mwirges/wx/internal/models"
)

// WindowOptions controls rendering of outdoor activity window reports.
type WindowOptions struct {
	ForceJSON   bool
	ForcePretty bool
	Units       string
}

var (
	styleWinTitle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("75"))
	styleWinBest  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))
	styleWinGood  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220"))
	styleWinPoor  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("196"))
	styleWinLabel = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	styleWinVal   = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
)

// RenderWindow renders outdoor activity windows to os.Stdout.
func RenderWindow(report *models.WindowReport, opts WindowOptions) error {
	return RenderWindowTo(os.Stdout, report, opts)
}

// RenderWindowTo renders outdoor activity windows to w.
func RenderWindowTo(w io.Writer, report *models.WindowReport, opts WindowOptions) error {
	if report == nil {
		return fmt.Errorf("no outdoor window data")
	}
	if opts.ForceJSON || (!opts.ForcePretty && !writerIsTTY(w)) {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	}

	loc := report.Location
	if loc == "" {
		loc = fmt.Sprintf("%.2f°, %.2f°", report.Latitude, report.Longitude)
	}
	fmt.Fprintln(w, styleWinTitle.Render(fmt.Sprintf("Outdoor Activity Windows — %s (%s)", loc, strings.Title(report.Activity))))
	if report.Headline != "" {
		fmt.Fprintln(w, "  "+styleWinBest.Render(report.Headline))
	}
	fmt.Fprintln(w)

	if len(report.Windows) == 0 {
		fmt.Fprintln(w, "  "+styleWinLabel.Render("No upcoming hourly windows available."))
		return nil
	}

	metric := strings.EqualFold(opts.Units, "metric")
	for i, win := range report.Windows {
		scoreStyle := styleWinGood
		if win.Score >= 80 {
			scoreStyle = styleWinBest
		} else if win.Score < 50 {
			scoreStyle = styleWinPoor
		}
		timeStr := fmt.Sprintf("%s – %s", win.StartTime.Local().Format("Mon 3:04 PM"), win.EndTime.Local().Format("3:04 PM"))
		tempStr := fmt.Sprintf("%.0f°F", win.TempF)
		windStr := fmt.Sprintf("%.0f mph", win.WindMPH)
		if metric {
			tempStr = fmt.Sprintf("%.0f°C", win.TempC)
			windStr = fmt.Sprintf("%.0f km/h", win.WindKPH)
		}
		precipStr := fmt.Sprintf("%.0f%% precip", win.PrecipProb)
		if win.PrecipRateMMH > 0.2 {
			precipStr = fmt.Sprintf("%.1f mm/h", win.PrecipRateMMH)
		} else if win.PrecipProb < 15 {
			precipStr = "dry"
		}
		extras := ""
		if win.AQI != nil {
			extras += fmt.Sprintf(" · AQI %d", *win.AQI)
		}
		if win.IsGoldenHour {
			extras += " · Golden Hour"
		}
		fmt.Fprintf(w, "  %d. %s  %s  %s, %s, %s%s\n",
			i+1,
			styleWinVal.Render(timeStr),
			scoreStyle.Render(fmt.Sprintf("[%d/100 %s]", win.Score, win.Rating)),
			tempStr, windStr, precipStr, extras,
		)
		if len(win.Reasons) > 0 {
			fmt.Fprintln(w, "     "+styleWinLabel.Render(strings.Join(win.Reasons, " · ")))
		}
	}
	return nil
}
