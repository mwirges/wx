package cmd

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/mwirges/wx/internal/config"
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

	forceJSON := c.Bool("json")
	noCache := c.Bool("no-cache")
	radius := c.Float64("radius")
	unitsRaw := c.String("units")
	unitsExplicit := c.IsSet("units")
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
		case arg == "--radius" || arg == "-r":
			if i+1 < len(args) {
				if v, err := strconv.ParseFloat(args[i+1], 64); err == nil {
					radius = v
				}
				i++
			}
		case strings.HasPrefix(arg, "--radius="):
			if v, err := strconv.ParseFloat(strings.TrimPrefix(arg, "--radius="), 64); err == nil {
				radius = v
			}
		case arg == "--units" || arg == "-u":
			if i+1 < len(args) {
				unitsRaw = args[i+1]
				unitsExplicit = true
				i++
			}
		case strings.HasPrefix(arg, "--units="):
			unitsRaw = strings.TrimPrefix(arg, "--units=")
			unitsExplicit = true
		case arg == "--json" || arg == "-j":
			forceJSON = true
		case arg == "--no-cache":
			noCache = true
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
	resolvedInput := cfg.ResolveLocation(locInput)

	ch := initCache(noCache)
	loc, err := location.Resolve(ctx, resolvedInput, ch)
	if err != nil {
		return err
	}

	if cfgLoaded && loc.DisplayName != "" {
		if cfg.AddRecent(loc.DisplayName) {
			if cfgPath, pathErr := config.Path(); pathErr == nil {
				_ = config.Save(cfgPath, cfg)
			}
		}
	}

	units := cfg.GetEffectiveUnits(resolvedInput, locInput, loc.DisplayName)
	if unitsExplicit && unitsRaw != "" {
		units = unitsRaw
	}
	if units == "" {
		units = "imperial"
	}

	report, err := marine.Fetch(ctx, loc.Lat, loc.Lon, loc.DisplayName, radius, ch)
	if err != nil {
		return err
	}

	return output.RenderMarine(report, output.MarineOptions{
		ForceJSON: forceJSON,
		Units:     units,
	})
}
