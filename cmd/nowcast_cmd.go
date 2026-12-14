package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/models"
	"github.com/mwirges/wx/internal/nowcast"
	"github.com/mwirges/wx/internal/output"
)

func nowcastCommand() *cli.Command {
	return &cli.Command{
		Name:    "nowcast",
		Aliases: []string{"precip", "rain", "qpf"},
		Usage:   "display quantitative precipitation nowcast, rain timeline, and onset countdown",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "location",
				Aliases: []string{"l"},
				Usage:   "zip, 'City, ST', lat,lon, or blank to use config/auto-detect",
			},
			&cli.StringFlag{
				Name:    "units",
				Aliases: []string{"u"},
				Usage:   "units: imperial or metric",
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
		Action: runNowcast,
	}
}

func runNowcast(c *cli.Context) error {
	ctx, cancel := context.WithTimeout(commandContext(c), 20*time.Second)
	defer cancel()

	cfg, cfgLoaded := loadConfigSafe()
	trailing, pos := parseSubcommandArgs(c)
	forceJSON := argBool(c, trailing, "json")
	noCache := argBool(c, trailing, "no-cache")

	ch := initCache(noCache)

	locInput := argLocation(c, trailing, pos, cfg)
	resolvedInput := cfg.ResolveLocation(locInput)

	loc, err := location.Resolve(ctx, resolvedInput, ch)
	if err != nil {
		return err
	}

	persistRecent(cfgLoaded, loc.DisplayName)

	units := argUnits(c, trailing, cfg, resolvedInput, locInput, loc.DisplayName)

	nc, err := nowcast.Fetch(ctx, loc.Lat, loc.Lon, loc.DisplayName, ch)
	if err != nil {
		return fmt.Errorf("fetching nowcast: %w", err)
	}

	payload := &models.NowcastPayload{
		Location: loc.DisplayName,
		Nowcast:  nc,
	}

	return output.RenderNowcastTo(commandWriter(c), payload, output.NowcastOptions{
		ForceJSON: forceJSON,
		Units:     units,
	})
}
