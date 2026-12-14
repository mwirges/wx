package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/mwirges/wx/internal/airquality"
	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/models"
	"github.com/mwirges/wx/internal/output"
)

func aqiCommand() *cli.Command {
	return &cli.Command{
		Name:    "aqi",
		Aliases: []string{"air", "airquality", "smoke"},
		Usage:   "display air quality index (AQI), smoke plume particulates, and EPA health advisories",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "location",
				Aliases: []string{"l"},
				Usage:   "zip, 'City, ST', lat,lon, or blank to use config/auto-detect",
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
		Action: runAQI,
	}
}

func runAQI(c *cli.Context) error {
	ctx, cancel := context.WithTimeout(commandContext(c), 20*time.Second)
	defer cancel()

	cfg, cfgLoaded := loadConfigSafe()
	trailing, pos := parseSubcommandArgs(c)

	forceJSON := argBool(c, trailing, "json")
	noCache := argBool(c, trailing, "no-cache")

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

	locInput := argLocation(c, trailing, pos, cfg)
	resolvedInput := cfg.ResolveLocation(locInput)

	loc, err := location.Resolve(ctx, resolvedInput, ch)
	if err != nil {
		return err
	}

	persistRecent(cfgLoaded, loc.DisplayName)

	aq, err := airquality.Fetch(ctx, loc.Lat, loc.Lon, ch)
	if err != nil {
		return fmt.Errorf("fetching air quality: %w", err)
	}

	payload := &models.AirQualityPayload{
		Location:   loc.DisplayName,
		Latitude:   loc.Lat,
		Longitude:  loc.Lon,
		FetchedAt:  time.Now().UTC(),
		AirQuality: aq,
	}

	if aq != nil {
		if aq.AQI != nil {
			payload.HealthAdvisory = models.EPAHealthAdvisory(*aq.AQI)
		}
		if aq.PM25 != nil {
			payload.SmokeAdvisory = models.SmokeAdvisory(*aq.PM25)
		}
	}

	return output.RenderAQITo(commandWriter(c), payload, output.AQIOptions{
		ForceJSON: forceJSON,
	})
}
