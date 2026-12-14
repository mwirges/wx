package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/mwirges/wx/internal/briefing"
	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/cpc"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/models"
	"github.com/mwirges/wx/internal/output"
	"github.com/mwirges/wx/internal/spc"
)

func outlookCommand() *cli.Command {
	return &cli.Command{
		Name:    "outlook",
		Aliases: []string{"cpc", "pattern"},
		Usage:   "long-range NOAA Climate Prediction Center & SPC convective outlooks",
		Description: "Fetches official NOAA Climate Prediction Center (CPC) probabilistic outlooks for 6–10\n" +
			"and 8–14 day horizons, and Storm Prediction Center (SPC) convective severe storm outlooks,\n" +
			"mesoscale discussions, and severe watches.",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "location",
				Aliases: []string{"l"},
				Usage:   "zip, 'City, ST', lat,lon, or blank for auto-detect",
			},
			&cli.BoolFlag{
				Name:    "spc",
				Aliases: []string{"s"},
				Usage:   "fetch official Storm Prediction Center (SPC) Day 1-3 convective severe weather outlooks & MCDs",
			},
			&cli.BoolFlag{
				Name:  "cpc",
				Usage: "force NOAA CPC 6-10 / 8-14 day pattern shift outlooks",
			},
			&cli.BoolFlag{
				Name:    "all",
				Aliases: []string{"a"},
				Usage:   "render both CPC long-range outlooks and SPC severe convective outlooks",
			},
			&cli.BoolFlag{
				Name:  "afd",
				Usage: "include local NWS WFO Area Forecast Discussion (AFD) & Hazardous Weather Outlook (HWO)",
			},
			&cli.BoolFlag{
				Name:    "json",
				Aliases: []string{"j"},
				Usage:   "output outlook data as structured JSON",
			},
			&cli.BoolFlag{
				Name:  "no-cache",
				Usage: "bypass local cache and fetch fresh data from NOAA",
			},
		},
		Action: outlookAction,
	}
}

func spcCommand() *cli.Command {
	return &cli.Command{
		Name:    "spc",
		Aliases: []string{"convective", "mcd", "stormoutlook"},
		Usage:   "official Storm Prediction Center (SPC) convective outlooks, mesoscale discussions, and severe watches",
		Description: "Fetches official NOAA Storm Prediction Center (SPC) Day 1, 2, and 3 categorical convective risk\n" +
			"areas (TSTM, MRGL, SLGT, ENH, MDT, HIGH), probabilistic tornado/hail/wind threats,\n" +
			"active Mesoscale Discussions (MCD), and active severe watches.",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "location",
				Aliases: []string{"l"},
				Usage:   "zip, 'City, ST', lat,lon, or blank for auto-detect",
			},
			&cli.BoolFlag{
				Name:    "json",
				Aliases: []string{"j"},
				Usage:   "output SPC data as structured JSON",
			},
			&cli.BoolFlag{
				Name:  "no-cache",
				Usage: "bypass local cache and fetch fresh data from NOAA",
			},
		},
		Action: func(c *cli.Context) error {
			return runSPC(c)
		},
	}
}

func outlookAction(c *cli.Context) error {
	trailing, _ := parseSubcommandArgs(c)
	wantAll := argBool(c, trailing, "all")
	wantSPC := argBool(c, trailing, "spc")
	wantCPC := argBool(c, trailing, "cpc")
	wantAFD := argBool(c, trailing, "afd")

	// Standalone --afd (without --all, --spc, or --cpc) runs the WFO briefing directly.
	if wantAFD && !wantAll && !wantSPC && !wantCPC {
		return runBriefing(c)
	}

	// Combined output (e.g. --all or multiple flags)
	if wantAll || (wantAFD && (wantSPC || wantCPC)) || (wantSPC && wantCPC) {
		return runCombinedOutlook(c, wantAll || wantSPC, wantAll || wantCPC, wantAFD)
	}

	if wantSPC {
		return runSPC(c)
	}
	return runCPC(c)
}

func runCombinedOutlook(c *cli.Context, includeSPC, includeCPC, includeAFD bool) error {
	ctx, cancel, loc, ch, forceJSON, err := resolveOutlookContext(c, "SPC/CPC")
	if err != nil {
		return err
	}
	defer cancel()

	var (
		spcPayload      *models.SPCPayload
		cpcPayload      *models.CPCPayload
		briefingPayload *models.BriefingPayload
	)
	if includeSPC {
		spcPayload, err = spc.FetchSPCOutlooks(ctx, loc, ch)
		if err != nil {
			return fmt.Errorf("fetching SPC outlooks: %w", err)
		}
	}
	if includeCPC {
		cpcPayload, err = cpc.NewClient().FetchOutlooks(ctx, loc, ch)
		if err != nil {
			return fmt.Errorf("fetching CPC outlooks: %w", err)
		}
	}
	if includeAFD {
		briefingPayload, err = briefing.Fetch(ctx, loc.Lat, loc.Lon, loc.DisplayName, ch, briefing.Options{
			IncludeAFD: true,
			IncludeHWO: true,
		})
		if err != nil {
			return fmt.Errorf("fetching WFO briefing: %w", err)
		}
	}

	w := commandWriter(c)
	if forceJSON || !writerIsTTY(w) {
		combined := struct {
			Location string                  `json:"location,omitempty"`
			SPC      *models.SPCPayload      `json:"spc,omitempty"`
			CPC      *models.CPCPayload      `json:"cpc,omitempty"`
			Briefing *models.BriefingPayload `json:"briefing,omitempty"`
		}{
			Location: loc.DisplayName,
			SPC:      spcPayload,
			CPC:      cpcPayload,
			Briefing: briefingPayload,
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(combined)
	}

	if spcPayload != nil {
		if err := output.RenderSPCTo(w, spcPayload, output.SPCOptions{ForcePretty: true}); err != nil {
			return err
		}
	}
	if cpcPayload != nil {
		if spcPayload != nil {
			fmt.Fprintln(w)
		}
		if err := output.RenderCPCTo(w, cpcPayload, output.CPCOptions{ForcePretty: true}); err != nil {
			return err
		}
	}
	if briefingPayload != nil {
		if spcPayload != nil || cpcPayload != nil {
			fmt.Fprintln(w)
		}
		if err := output.RenderBriefingTo(w, briefingPayload, output.BriefingOptions{ForcePretty: true}); err != nil {
			return err
		}
	}
	return nil
}

func resolveOutlookContext(c *cli.Context, kind string) (context.Context, context.CancelFunc, location.Location, *cache.Cache, bool, error) {
	ctx, cancel := context.WithTimeout(commandContext(c), 20*time.Second)
	cfg, cfgLoaded := loadConfigSafe()
	trailing, pos := parseSubcommandArgs(c)

	var ch *cache.Cache
	if argBool(c, trailing, "no-cache") {
		ch = cache.NewNoOp()
	} else {
		var err error
		ch, err = cache.New()
		if err != nil {
			ch = cache.NewNoOp()
		}
	}

	locInput := argLocation(c, trailing, pos, cfg)
	resolvedInput := cfg.ResolveLocation(locInput)
	loc, err := location.Resolve(ctx, resolvedInput, ch)
	if err != nil {
		cancel()
		return nil, nil, location.Location{}, nil, false, err
	}
	if loc.CountryCode != "US" {
		cancel()
		return nil, nil, location.Location{}, nil, false, fmt.Errorf("NOAA %s outlooks are only available for US locations (detected: %s)", kind, loc.CountryCode)
	}
	persistRecent(cfgLoaded, loc.DisplayName)
	return ctx, cancel, loc, ch, argBool(c, trailing, "json"), nil
}

func runOutlookAll(c *cli.Context) error {
	ctx, cancel, loc, ch, forceJSON, err := resolveOutlookContext(c, "SPC/CPC")
	if err != nil {
		return err
	}
	defer cancel()

	spcPayload, err := spc.FetchSPCOutlooks(ctx, loc, ch)
	if err != nil {
		return fmt.Errorf("fetching SPC outlooks: %w", err)
	}
	cpcPayload, err := cpc.NewClient().FetchOutlooks(ctx, loc, ch)
	if err != nil {
		return fmt.Errorf("fetching CPC outlooks: %w", err)
	}

	w := commandWriter(c)
	if forceJSON || !writerIsTTY(w) {
		combined := struct {
			Location string             `json:"location"`
			SPC      *models.SPCPayload `json:"spc"`
			CPC      *models.CPCPayload `json:"cpc"`
		}{
			Location: loc.DisplayName,
			SPC:      spcPayload,
			CPC:      cpcPayload,
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(combined)
	}

	if err := output.RenderSPCTo(w, spcPayload, output.SPCOptions{ForcePretty: true}); err != nil {
		return err
	}
	fmt.Fprintln(w)
	return output.RenderCPCTo(w, cpcPayload, output.CPCOptions{ForcePretty: true})
}

func runCPC(c *cli.Context) error {
	ctx, cancel, loc, ch, forceJSON, err := resolveOutlookContext(c, "CPC")
	if err != nil {
		return err
	}
	defer cancel()

	payload, err := cpc.NewClient().FetchOutlooks(ctx, loc, ch)
	if err != nil {
		return fmt.Errorf("fetching CPC outlooks: %w", err)
	}

	return output.RenderCPCTo(commandWriter(c), payload, output.CPCOptions{
		ForceJSON: forceJSON,
	})
}

func runSPC(c *cli.Context) error {
	ctx, cancel, loc, ch, forceJSON, err := resolveOutlookContext(c, "SPC")
	if err != nil {
		return err
	}
	defer cancel()

	payload, err := spc.FetchSPCOutlooks(ctx, loc, ch)
	if err != nil {
		return fmt.Errorf("fetching SPC outlooks: %w", err)
	}

	return output.RenderSPCTo(commandWriter(c), payload, output.SPCOptions{
		ForceJSON: forceJSON,
	})
}
