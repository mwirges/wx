package cmd

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/mwirges/wx/internal/flood"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/output"
)

func floodCommand() *cli.Command {
	return &cli.Command{
		Name:    "flood",
		Aliases: []string{"river", "gauges"},
		Usage:   "NOAA NWPS nearby river gauges, observed stages, and flood forecasts",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "location",
				Aliases: []string{"l"},
				Usage:   "zip, 'City, ST', lat,lon, or blank to use config/auto-detect",
			},
			&cli.Float64Flag{
				Name:    "radius",
				Aliases: []string{"r"},
				Value:   80,
				Usage:   "search radius in kilometers (default 80)",
			},
			&cli.IntFlag{
				Name:  "limit",
				Value: 8,
				Usage: "maximum number of gauges to display (default 8)",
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
		Action: runFlood,
	}
}

func runFlood(c *cli.Context) error {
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
	limit := argInt(c, trailing, "limit", 8)
	locInput := argLocation(c, trailing, pos, cfg)
	resolvedInput := cfg.ResolveLocation(locInput)

	ch := initCache(noCache)
	loc, err := location.Resolve(ctx, resolvedInput, ch)
	if err != nil {
		return err
	}
	if loc.CountryCode != "" && loc.CountryCode != "US" {
		return fmt.Errorf("NOAA NWPS river/flood gauges are only available for US locations (detected: %s)", loc.CountryCode)
	}

	persistRecent(cfgLoaded, loc.DisplayName)

	units := argUnits(c, trailing, cfg, resolvedInput, locInput, loc.DisplayName)

	report, err := flood.Fetch(ctx, loc.Lat, loc.Lon, loc.DisplayName, radius, limit, ch)
	if err != nil {
		return err
	}

	return output.RenderFloodTo(commandWriter(c), report, output.FloodOptions{
		ForceJSON: forceJSON,
		Units:     units,
	})
}
