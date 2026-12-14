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

// BriefingOptions controls rendering of NWS WFO AFD/HWO briefings.
type BriefingOptions struct {
	ForceJSON   bool
	ForcePretty bool
	ShowRaw     bool
}

var (
	styleBriefingTitle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("75"))
	styleBriefingSub     = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	styleBriefingSection = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220"))
	styleBriefingText    = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	styleBriefingWarn    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("208"))
	styleBriefingOK      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))
)

// RenderBriefing renders WFO AFD and HWO briefing data to os.Stdout.
func RenderBriefing(payload *models.BriefingPayload, opts BriefingOptions) error {
	return RenderBriefingTo(os.Stdout, payload, opts)
}

// RenderBriefingTo renders WFO AFD and HWO briefing data to w.
func RenderBriefingTo(w io.Writer, payload *models.BriefingPayload, opts BriefingOptions) error {
	if payload == nil {
		return fmt.Errorf("no briefing data")
	}
	if opts.ForceJSON || (!opts.ForcePretty && !writerIsTTY(w)) {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(payload)
	}

	locLabel := payload.Location
	if locLabel == "" {
		locLabel = fmt.Sprintf("%.2f°, %.2f°", payload.Latitude, payload.Longitude)
	}
	fmt.Fprintln(w, styleBriefingTitle.Render(fmt.Sprintf("NWS WFO Briefing — %s (WFO %s)", locLabel, payload.WFO)))
	fmt.Fprintln(w)

	if payload.HWO != nil {
		h := payload.HWO
		issued := ""
		if !h.IssuedAt.IsZero() {
			issued = " · " + h.IssuedAt.Local().Format("Mon Jan 2, 3:04 PM")
		}
		fmt.Fprintln(w, styleBriefingTitle.Render("Hazardous Weather Outlook (HWO)"+issued))
		if h.NoHazards {
			fmt.Fprintln(w, "  "+styleBriefingOK.Render("No hazardous weather expected."))
		}
		renderBriefingBlock(w, "Day 1", h.Day1)
		renderBriefingBlock(w, "Days 2–7", h.Days2To7)
		renderBriefingBlock(w, "Spotter Info", h.Spotter)
		if opts.ShowRaw && h.RawText != "" {
			renderBriefingBlock(w, "Raw HWO", h.RawText)
		}
		fmt.Fprintln(w)
	}

	if payload.AFD != nil {
		a := payload.AFD
		issued := ""
		if !a.IssuedAt.IsZero() {
			issued = " · " + a.IssuedAt.Local().Format("Mon Jan 2, 3:04 PM")
		}
		fmt.Fprintln(w, styleBriefingTitle.Render("Area Forecast Discussion (AFD)"+issued))
		renderBriefingBlock(w, "Key Messages", a.KeyMessages)
		renderBriefingBlock(w, "Synopsis", a.Synopsis)
		renderBriefingBlock(w, "Short Term", a.ShortTerm)
		renderBriefingBlock(w, "Long Term", a.LongTerm)
		renderBriefingBlock(w, "Aviation", a.Aviation)
		renderBriefingBlock(w, "Spotter Info", a.Spotter)
		if a.KeyMessages == "" && a.Synopsis == "" && a.ShortTerm == "" && a.LongTerm == "" && len(a.Sections) > 0 {
			for _, sec := range a.Sections {
				renderBriefingBlock(w, sec.Name, sec.Body)
			}
		}
		if a.Forecaster != "" {
			fmt.Fprintln(w, "  "+styleBriefingSub.Render("Forecaster: "+a.Forecaster))
		}
		if opts.ShowRaw && a.RawText != "" {
			renderBriefingBlock(w, "Raw AFD", a.RawText)
		}
		fmt.Fprintln(w)
	}

	for _, warn := range payload.Warnings {
		fmt.Fprintln(w, "  "+styleBriefingWarn.Render("Note: "+warn))
	}
	return nil
}

func renderBriefingBlock(w io.Writer, title, body string) {
	body = strings.TrimSpace(body)
	if body == "" {
		return
	}
	fmt.Fprintln(w, "  "+styleBriefingSection.Render(title))
	for _, para := range strings.Split(body, "\n\n") {
		para = strings.TrimSpace(para)
		if para != "" {
			fmt.Fprintln(w, "    "+styleBriefingText.Render(para))
		}
	}
}
