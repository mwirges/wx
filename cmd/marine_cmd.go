package cmd

import (
	"context"
	"strconv"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/marine"
	"github.com/mwirges/wx/internal/output"
)

func marineCommand() *cli.Command {
	return &cli.Command{
		Name:    "marine",
		Aliases: []string{"tides", "tide", "buoy"},
		Usage:   "NOAA CO-OPS tide predictions and NDBC buoy marine observations",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "location",
				Aliases: []string{"l"},
				Usage:   "zip, 'City, ST', lat,lon, or blank to use config/auto-detect",
			},
			&cli.Float64Flag{
				Name:    "radius",
				Aliases: []string{"r"},
				Value:   150,
				Usage:   "search radius in kilometers for nearest station/buoy (default 150)",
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
		Action: runMarine,
	}
}

func runMarine(c *cli.Context) error {
	ctx, cancel := context.WithTimeout(commandContext(c), 25*time.Second)
	defer cancel()

	cfg, cfgLoaded := loadConfigSafe()
	trailing, pos := parseSubcommandArgs(c)

	forceJSON := argBool(c, trailing, "json")
	noCache := argBool(c, trailing, "no-cache")
	radius := c.Float64("radius")
	if v, ok := trailing["radius"]; ok {
		if parsed, err := strconv.ParseFloat(v, 64); err == nil {
			radius = parsed
		}
	}
	locInput := argLocation(c, trailing, pos, cfg)
	resolvedInput := cfg.ResolveLocation(locInput)

	ch := initCache(noCache)
	loc, err := location.Resolve(ctx, resolvedInput, ch)
	if err != nil {
		return err
	}

	persistRecent(cfgLoaded, loc.DisplayName)

	units := argUnits(c, trailing, cfg, resolvedInput, locInput, loc.DisplayName)

	report, err := marine.Fetch(ctx, loc.Lat, loc.Lon, loc.DisplayName, radius, ch)
	if err != nil {
		return err
	}

	return output.RenderMarineTo(commandWriter(c), report, output.MarineOptions{
		ForceJSON: forceJSON,
		Units:     units,
	})
}
