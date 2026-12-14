package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/history"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/output"
)

func historyCommand() *cli.Command {
	return &cli.Command{
		Name:    "history",
		Aliases: []string{"hist"},
		Usage:   "display historical weather observations and trends",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "location",
				Aliases: []string{"l"},
				Usage:   "zip, 'City, ST', lat,lon, or blank to use config/auto-detect",
			},
			&cli.IntFlag{
				Name:    "days",
				Aliases: []string{"d"},
				Value:   7,
				Usage:   "number of past days to display (1–90, default: 7)",
			},
			&cli.StringFlag{
				Name:    "units",
				Aliases: []string{"u"},
				Value:   "imperial",
				Usage:   "temperature/wind units: imperial or metric",
			},
			&cli.BoolFlag{
				Name:  "no-cache",
				Usage: "bypass the local cache",
			},
			&cli.BoolFlag{
				Name:    "json",
				Aliases: []string{"j"},
				Usage:   "force JSON output",
			},
		},
		Action: runHistory,
	}
}

func runHistory(c *cli.Context) error {
	ctx, cancel := context.WithTimeout(commandContext(c), 20*time.Second)
	defer cancel()

	cfg, cfgLoaded := loadConfigSafe()
	trailing, pos := parseSubcommandArgs(c)

	days := argInt(c, trailing, "days", 7)
	forceJSON := argBool(c, trailing, "json")
	noCache := argBool(c, trailing, "no-cache")

	// Build cache
	var ch *cache.Cache
	if noCache {
		ch = cache.NewNoOp()
	} else {
		var err error
		ch, err = cache.New()
		if err != nil {
			return fmt.Errorf("cache init: %w", err)
		}
	}

	// Location resolution
	locInput := argLocation(c, trailing, pos, cfg)
	resolvedInput := cfg.ResolveLocation(locInput)

	loc, err := location.Resolve(ctx, resolvedInput, ch)
	if err != nil {
		return err
	}

	persistRecent(cfgLoaded, loc.DisplayName)
	units := argUnits(c, trailing, cfg, resolvedInput, locInput, loc.DisplayName)

	hist, err := history.Fetch(ctx, loc.Lat, loc.Lon, days, ch)
	if err != nil {
		return fmt.Errorf("fetch history: %w", err)
	}

	if loc.DisplayName != "" {
		hist.Location = loc.DisplayName
	} else if loc.City != "" {
		if loc.State != "" {
			hist.Location = fmt.Sprintf("%s, %s", loc.City, loc.State)
		} else {
			hist.Location = loc.City
		}
	}

	return output.RenderHistoryTo(commandWriter(c), hist, output.HistoryOptions{
		ForceJSON: forceJSON,
		Units:     units,
	})
}
