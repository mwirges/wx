package cmd

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/mwirges/wx/internal/briefing"
	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/config"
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

	forceJSON := c.Bool("json")
	noCache := c.Bool("no-cache")
	onlyAFD := c.Bool("afd")
	onlyHWO := c.Bool("hwo")
	showRaw := c.Bool("raw")

	locInput := c.String("location")
	var locParts []string
	args := c.Args().Slice()
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--location" || arg == "-l":
			if i+1 < len(args) {
				locParts = append(locParts, args[i+1])
				i++
			}
		case strings.HasPrefix(arg, "--location="):
			locParts = append(locParts, strings.TrimPrefix(arg, "--location="))
		case arg == "--json" || arg == "-j":
			forceJSON = true
		case arg == "--no-cache":
			noCache = true
		case arg == "--afd":
			onlyAFD = true
		case arg == "--hwo":
			onlyHWO = true
		case arg == "--raw":
			showRaw = true
		case !strings.HasPrefix(arg, "-"):
			locParts = append(locParts, arg)
		}
	}
	if locInput == "" && len(locParts) > 0 {
		locInput = strings.Join(locParts, " ")
	}
	if locInput == "" {
		locInput = cfg.DefaultLocation
	}

	ch := initCache(noCache)
	loc, err := location.Resolve(ctx, cfg.ResolveLocation(locInput), ch)
	if err != nil {
		return err
	}
	if loc.CountryCode != "" && loc.CountryCode != "US" {
		return fmt.Errorf("NWS WFO briefings are only available for US locations (detected: %s)", loc.CountryCode)
	}

	if cfgLoaded && loc.DisplayName != "" {
		if cfg.AddRecent(loc.DisplayName) {
			if cfgPath, pathErr := config.Path(); pathErr == nil {
				_ = config.Save(cfgPath, cfg)
			}
		}
	}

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

	return output.RenderBriefing(payload, output.BriefingOptions{
		ForceJSON: forceJSON,
		ShowRaw:   showRaw,
	})
}

func fetchBriefingPayload(ctx context.Context, loc location.Location, ch *cache.Cache, opts briefing.Options) (*models.BriefingPayload, error) {
	return briefing.Fetch(ctx, loc.Lat, loc.Lon, loc.DisplayName, ch, opts)
}
