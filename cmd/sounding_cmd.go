package cmd

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/models"
	"github.com/mwirges/wx/internal/output"
	"github.com/mwirges/wx/internal/sounding"
)

func soundingCommand() *cli.Command {
	return &cli.Command{
		Name:    "sounding",
		Aliases: []string{"cape", "instability"},
		Usage:   "display upper-air atmospheric sounding, convective instability (CAPE/CIN), and vertical wind shear",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "location",
				Aliases: []string{"l"},
				Usage:   "zip, 'City, ST', lat,lon, or blank to use config/auto-detect",
			},
			&cli.StringFlag{
				Name:    "station",
				Aliases: []string{"s"},
				Usage:   "force specific NOAA upper-air radiosonde station (e.g. OUN, ILX, DVN, ILN, DTX)",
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
			&cli.BoolFlag{
				Name:  "force-pretty",
				Usage: "force pretty TTY output even when piped",
			},
		},
		Action: runSounding,
	}
}

func runSounding(c *cli.Context) error {
	ctx, cancel := context.WithTimeout(commandContext(c), 25*time.Second)
	defer cancel()

	cfg, cfgLoaded := loadConfigSafe()
	trailing, pos := parseSubcommandArgs(c)

	forceJSON := argBool(c, trailing, "json")
	forceStation := argString(c, trailing, "station")
	noCache := argBool(c, trailing, "no-cache")
	forcePretty := argBool(c, trailing, "force-pretty")

	locInput := argString(c, trailing, "location")
	if locInput == "" && len(pos) > 0 {
		locInput = strings.Join(pos, " ")
	}
	if locInput == "" && forceStation == "" {
		locInput = cfg.DefaultLocation
	}
	resolvedInput := cfg.ResolveLocation(locInput)

	var ch *cache.Cache
	if noCache {
		ch = cache.NewNoOp()
	} else {
		var err error
		ch, err = cache.New()
		if err != nil {
			ch = cache.NewNoOp()
		}
	}

	var lat, lon float64
	var displayName string

	if locInput != "" || forceStation == "" {
		loc, err := location.Resolve(ctx, resolvedInput, ch)
		if err != nil {
			return fmt.Errorf("resolve location: %w", err)
		}
		lat = loc.Lat
		lon = loc.Lon
		displayName = loc.DisplayName
		persistRecent(cfgLoaded, displayName)
	}

	// If station forced and location is empty, lookup station lat/lon
	if forceStation != "" && locInput == "" {
		stnID := strings.ToUpper(strings.TrimSpace(forceStation))
		if s, ok := sounding.FindStationByID(stnID); ok {
			lat = s.Lat
			lon = s.Lon
			displayName = fmt.Sprintf("%s, %s", s.Name, s.State)
		}
	}

	units := argUnits(c, trailing, cfg, resolvedInput, locInput, displayName)

	report, err := sounding.Fetch(ctx, lat, lon, displayName, forceStation, ch)
	if err != nil {
		return fmt.Errorf("sounding fetch: %w", err)
	}

	payload := &models.SoundingPayload{
		Location: report.Location,
		Sounding: report,
	}

	return output.RenderSoundingTo(commandWriter(c), payload, output.SoundingOptions{
		ForceJSON:   forceJSON,
		ForcePretty: forcePretty,
		Units:       units,
	})
}
