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

// MarineOptions controls rendering of CO-OPS tide & NDBC buoy reports.
type MarineOptions struct {
	ForceJSON   bool
	ForcePretty bool
	Units       string
}

var (
	styleMarineTitle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	styleMarineSub   = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	styleMarineLabel = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	styleMarineVal   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("252"))
	styleMarineWarn  = lipgloss.NewStyle().Foreground(lipgloss.Color("208"))
)

// RenderMarine renders marine/tide telemetry to os.Stdout.
func RenderMarine(report *models.MarineReport, opts MarineOptions) error {
	return RenderMarineTo(os.Stdout, report, opts)
}

// RenderMarineTo renders marine/tide telemetry to w.
func RenderMarineTo(w io.Writer, report *models.MarineReport, opts MarineOptions) error {
	if report == nil {
		return fmt.Errorf("no marine telemetry available")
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
	fmt.Fprintln(w, styleMarineTitle.Render("NOAA Marine, Buoy & Tide Telemetry — "+loc))
	fmt.Fprintln(w)

	if report.Inland {
		fmt.Fprintln(w, "  "+styleMarineSub.Render(report.Message))
		return nil
	}

	metric := strings.EqualFold(opts.Units, "metric")

	if ts := report.TideStation; ts != nil {
		dist := fmt.Sprintf("%.1f mi", ts.DistanceMI)
		if metric {
			dist = fmt.Sprintf("%.1f km", ts.DistanceKM)
		}
		fmt.Fprintf(w, "  %s %s (%s) · %s\n",
			styleMarineLabel.Render("CO-OPS Tide Station:"),
			styleMarineVal.Render(ts.Name),
			ts.ID,
			styleMarineSub.Render(dist),
		)
		if ts.WaterLevelFT != nil {
			wl := fmt.Sprintf("%.2f ft", *ts.WaterLevelFT)
			if metric && ts.WaterLevelM != nil {
				wl = fmt.Sprintf("%.2f m", *ts.WaterLevelM)
			}
			fmt.Fprintf(w, "    Water Level (%s): %s\n", nonEmpty(ts.Datum, "MLLW"), styleMarineVal.Render(wl))
		}
		for _, ev := range ts.Predictions {
			ht := fmt.Sprintf("%.2f ft", ev.HeightFT)
			if metric {
				ht = fmt.Sprintf("%.2f m", ev.HeightM)
			}
			fmt.Fprintf(w, "    %-4s  %-18s  %s\n", ev.Type, ev.Time, styleMarineVal.Render(ht))
		}
		fmt.Fprintln(w)
	}

	if b := report.Buoy; b != nil {
		dist := fmt.Sprintf("%.1f mi", b.DistanceMI)
		if metric {
			dist = fmt.Sprintf("%.1f km", b.DistanceKM)
		}
		obsTime := ""
		if !b.ObservedAt.IsZero() {
			obsTime = " · " + b.ObservedAt.Local().Format("Mon 3:04 PM")
		}
		fmt.Fprintf(w, "  %s %s · %s%s\n",
			styleMarineLabel.Render("NDBC Buoy:"),
			styleMarineVal.Render(b.StationID),
			styleMarineSub.Render(dist),
			styleMarineSub.Render(obsTime),
		)
		if b.WaveHeightFT != nil {
			wv := fmt.Sprintf("%.1f ft", *b.WaveHeightFT)
			if metric && b.WaveHeightM != nil {
				wv = fmt.Sprintf("%.1f m", *b.WaveHeightM)
			}
			per := ""
			if b.DominantPeriodSec != nil {
				per = fmt.Sprintf(" @ %.0fs", *b.DominantPeriodSec)
			}
			fmt.Fprintf(w, "    Waves: %s%s\n", styleMarineVal.Render(wv), per)
		}
		if b.WindSpeedMPH != nil {
			wnd := fmt.Sprintf("%.0f mph", *b.WindSpeedMPH)
			if metric && b.WindSpeedKPH != nil {
				wnd = fmt.Sprintf("%.0f km/h", *b.WindSpeedKPH)
			}
			if b.WindSpeedKts != nil {
				wnd += fmt.Sprintf(" (%.0f kt)", *b.WindSpeedKts)
			}
			if b.WindDirDeg != nil {
				wnd += fmt.Sprintf(" %s", DegreesToCompass(*b.WindDirDeg))
			}
			fmt.Fprintf(w, "    Wind:  %s\n", styleMarineVal.Render(wnd))
		}
		if b.WaterTempF != nil || b.AirTempF != nil {
			var parts []string
			if b.WaterTempF != nil {
				if metric && b.WaterTempC != nil {
					parts = append(parts, fmt.Sprintf("Water %.1f°C", *b.WaterTempC))
				} else {
					parts = append(parts, fmt.Sprintf("Water %.1f°F", *b.WaterTempF))
				}
			}
			if b.AirTempF != nil {
				if metric && b.AirTempC != nil {
					parts = append(parts, fmt.Sprintf("Air %.1f°C", *b.AirTempC))
				} else {
					parts = append(parts, fmt.Sprintf("Air %.1f°F", *b.AirTempF))
				}
			}
			fmt.Fprintf(w, "    Temps: %s\n", styleMarineVal.Render(strings.Join(parts, " · ")))
		}
		if b.PressureHPA != nil {
			fmt.Fprintf(w, "    Pres:  %s\n", styleMarineVal.Render(fmt.Sprintf("%.1f hPa", *b.PressureHPA)))
		}
		fmt.Fprintln(w)
	}

	for _, warn := range report.Warnings {
		fmt.Fprintln(w, "  "+styleMarineWarn.Render("Note: "+warn))
	}
	return nil
}
