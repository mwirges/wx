package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/mwirges/wx/internal/briefing"
	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/models"
	"github.com/mwirges/wx/internal/output"
)

func briefingCommand() *cli.Command {
	return &cli.Command{
		Name:    "briefing",
		Aliases: []string{"afd", "hwo", "discussion"},
		Usage:   "NWS WFO Area Forecast Discussion (AFD) and Hazardous Weather Outlook (HWO)",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "location",
				Aliases: []string{"l"},
				Usage:   "zip, 'City, ST', lat,lon, or blank to use config/auto-detect",
			},
			&cli.BoolFlag{
				Name:  "afd",
				Usage: "fetch only the Area Forecast Discussion (AFD)",
			},
			&cli.BoolFlag{
				Name:  "hwo",
				Usage: "fetch only the Hazardous Weather Outlook (HWO)",
			},
			&cli.BoolFlag{
				Name:  "raw",
				Usage: "include raw NWS discussion text",
			},
			&cli.BoolFlag{
				Name:    "json",
				Aliases: []string{"j"},
				Usage:   "force JSON output",
			},
			&cli.BoolFlag{
				Name:  "no-cache",
				Usage: "bypass the local cache",
			},
		},
		Action: runBriefing,
	}
}

func runBriefing(c *cli.Context) error {
	ctx, cancel := context.WithTimeout(commandContext(c), 25*time.Second)
	defer cancel()

	cfg, cfgLoaded := loadConfigSafe()
	trailing, pos := parseSubcommandArgs(c)

	forceJSON := argBool(c, trailing, "json")
	noCache := argBool(c, trailing, "no-cache")
	onlyAFD := argBool(c, trailing, "afd")
	onlyHWO := argBool(c, trailing, "hwo")
	showRaw := argBool(c, trailing, "raw")

	locInput := argLocation(c, trailing, pos, cfg)

	ch := initCache(noCache)
	loc, err := location.Resolve(ctx, cfg.ResolveLocation(locInput), ch)
	if err != nil {
		return err
	}
	if loc.CountryCode != "" && loc.CountryCode != "US" {
		return fmt.Errorf("NWS WFO briefings are only available for US locations (detected: %s)", loc.CountryCode)
	}

	persistRecent(cfgLoaded, loc.DisplayName)

	opts := briefing.Options{
		IncludeAFD: onlyAFD || !onlyHWO,
		IncludeHWO: onlyHWO || !onlyAFD,
		IncludeRaw: showRaw,
	}
	if onlyAFD && onlyHWO {
		opts.IncludeAFD = true
		opts.IncludeHWO = true
	}

	payload, err := fetchBriefingPayload(ctx, loc, ch, opts)
	if err != nil {
		return err
	}

	return output.RenderBriefingTo(commandWriter(c), payload, output.BriefingOptions{
		ForceJSON: forceJSON,
		ShowRaw:   showRaw,
	})
}

func fetchBriefingPayload(ctx context.Context, loc location.Location, ch *cache.Cache, opts briefing.Options) (*models.BriefingPayload, error) {
	return briefing.Fetch(ctx, loc.Lat, loc.Lon, loc.DisplayName, ch, opts)
}
