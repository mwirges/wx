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

// FloodOptions controls rendering of NWPS river/flood gauge reports.
type FloodOptions struct {
	ForceJSON   bool
	ForcePretty bool
	Units       string
}

var (
	styleFloodTitle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("75"))
	styleFloodSub   = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	styleFloodNone  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))
	styleFloodAct   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220"))
	styleFloodWarn  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("208"))
	styleFloodCrit  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("196"))
)

// RenderFlood renders river/flood gauge telemetry to os.Stdout.
func RenderFlood(report *models.FloodReport, opts FloodOptions) error {
	return RenderFloodTo(os.Stdout, report, opts)
}

// RenderFloodTo renders river/flood gauge telemetry to w.
func RenderFloodTo(w io.Writer, report *models.FloodReport, opts FloodOptions) error {
	if report == nil {
		return fmt.Errorf("no flood gauge data")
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
	fmt.Fprintln(w, styleFloodTitle.Render(fmt.Sprintf("NOAA NWPS River & Flood Gauges — %s", loc)))
	fmt.Fprintf(w, "  %s %s  %s %.0f km\n\n",
		styleFloodSub.Render("Highest Category:"), formatFloodCategory(report.HighestCategory),
		styleFloodSub.Render("Search Radius:"), report.RadiusKM,
	)

	if len(report.Gauges) == 0 {
		fmt.Fprintln(w, "  "+styleFloodSub.Render("No NWPS river gauges reporting within search radius."))
		return nil
	}

	metric := strings.EqualFold(opts.Units, "metric")
	for _, g := range report.Gauges {
		dist := fmt.Sprintf("%.1f mi", g.DistanceMI)
		if metric {
			dist = fmt.Sprintf("%.1f km", g.DistanceKM)
		}
		fmt.Fprintf(w, "  %s (%s) · %s\n", styleFloodTitle.Render(g.Name), g.ID, styleFloodSub.Render(dist))

		obs := "—"
		if g.ObservedStage != nil {
			obs = fmt.Sprintf("%.2f %s", *g.ObservedStage, nonEmpty(g.ObservedStageUnit, "ft"))
			if g.ObservedFlow != nil {
				obs += fmt.Sprintf(" (%.2f %s)", *g.ObservedFlow, nonEmpty(g.ObservedFlowUnit, "kcfs"))
			}
		}
		fcst := "—"
		if g.ForecastPeakStage != nil {
			fcst = fmt.Sprintf("%.2f %s", *g.ForecastPeakStage, nonEmpty(g.ForecastPeakUnit, "ft"))
			if g.ForecastPeakTime != nil {
				fcst += " @ " + g.ForecastPeakTime.Local().Format("Mon 3:04 PM")
			}
		}
		fmt.Fprintf(w, "    Observed: %s [%s]  ·  Forecast Peak: %s [%s]\n",
			obs, formatFloodCategory(g.ObservedCategory),
			fcst, formatFloodCategory(g.ForecastCategory),
		)

		var cats []string
		if g.Thresholds.Action != nil {
			cats = append(cats, fmt.Sprintf("Act %.1f", *g.Thresholds.Action))
		}
		if g.Thresholds.Minor != nil {
			cats = append(cats, fmt.Sprintf("Min %.1f", *g.Thresholds.Minor))
		}
		if g.Thresholds.Moderate != nil {
			cats = append(cats, fmt.Sprintf("Mod %.1f", *g.Thresholds.Moderate))
		}
		if g.Thresholds.Major != nil {
			cats = append(cats, fmt.Sprintf("Maj %.1f", *g.Thresholds.Major))
		}
		if len(cats) > 0 {
			fmt.Fprintln(w, "    "+styleFloodSub.Render("Thresholds ("+nonEmpty(g.Thresholds.StageUnit, "ft")+"): "+strings.Join(cats, " / ")))
		}
	}
	return nil
}

func formatFloodCategory(cat string) string {
	switch cat {
	case "Major":
		return styleFloodCrit.Render("MAJOR")
	case "Moderate":
		return styleFloodCrit.Render("MODERATE")
	case "Minor":
		return styleFloodWarn.Render("MINOR")
	case "Action":
		return styleFloodAct.Render("ACTION")
	default:
		return styleFloodNone.Render("NONE")
	}
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
